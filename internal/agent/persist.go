package agent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"time"

	agentcontext "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/types"
)

// SessionPersister writes conversation messages to a SQLite database.
// No-op when DB is nil. Errors are logged to stderr but never returned,
// so the agent loop continues even if the database is unavailable.
type SessionPersister struct {
	db        *memory.DB
	debouncer *memory.DebouncedWriter
	sessionID string
	msgIdx    int

	// archive is the store slice the compaction archive needs (yaah-mxly).
	// Nil is the normal production state: archiveDropped then addresses db
	// directly. It exists so a test can substitute a failing store and pin the
	// fail-safe — archiving replay history must never block a rollover.
	archive transcriptArchiveStore

	// deleteMessages overrides the rebase delete for tests (yaah-mxly). Nil
	// in production: Rebase calls db.DeleteMessagesFrom. It exists so a test
	// can fail the delete while the old-row read still succeeds, pinning that
	// the archive is written only AFTER the delete commits — a failed delete
	// keeps the existing rows and must not also archive a duplicate copy.
	deleteMessages func(sessionID string, n int) error

	// Cross-link IDs for the current interaction: traceID joins a message
	// row to its OTel span tree, turnID to the Goatherd turn facts. Both
	// empty when OTel is disabled / before the first Run of a prompt.
	traceID string
	turnID  string

	// toolResultIdx records the index each tool result was persisted at
	// this run, keyed by tool_call_id. It closes the debounce window the
	// DB-backed HasToolResult guard leaves open: writeMsg is debounced, so
	// two results for the same call persisted inside the flush window both
	// see an empty DB and both pass — bricking the transcript (providers
	// reject a second result for one tool_use). The in-memory map is the
	// authoritative current-run check; the DB query stays as the cross-run
	// fallback.
	toolResultIdx map[string]int

	// KnownTitle mirrors the persisted session title (empty = untitled).
	// Seeded from the store at build time; the first user message that
	// derives a title transitions it — the store's TouchSession adopts
	// the same value on its debounced flush, so the notification may
	// land one beat ahead of the row.
	KnownTitle string
	// OnTitle fires at most once per untitled session, when the title
	// transitions from empty. Callers publish events.TitleSetEvent so
	// clients display live session names.
	OnTitle func(title string, updatedAt int64)
}

// transcriptArchiveStore is the slice of the store the compaction archive
// needs: the rollover generation counter, the archive write, and retention
// pruning. *memory.DB is the production implementation; the interface exists
// only so the fail-safe can be pinned with a store that refuses.
type transcriptArchiveStore interface {
	MaxTranscriptGen(sessionID string) (int, error)
	ArchiveMessages(sessionID string, gen int, msgs []memory.Message) error
	PruneTranscriptArchive(sessionID string, maxRows int) error
}

// transcriptArchiveRowCap bounds a session's compaction archive in rows.
// Retention parity (yaah-mxly): the live TUI bounds retained scrollback at
// compactionRetentionItems (2000) display items, and the archive has to be
// bounded for the same reason — a long session must not grow its store
// without end. A display item is usually a pair of rows (the assistant call
// and its tool result), so 4000 rows is the same window in row terms. Whole
// rollovers are pruned, oldest first (PruneTranscriptArchive).
const transcriptArchiveRowCap = 4000

// NewSessionPersister creates a SessionPersister. Pass nil for db to
// disable persistence entirely.
func NewSessionPersister(db *memory.DB, debouncer *memory.DebouncedWriter, sessionID string) *SessionPersister {
	return &SessionPersister{
		db:        db,
		debouncer: debouncer,
		sessionID: sessionID,
	}
}

// SetTurnContext records the cross-link IDs stamped onto every message
// persisted until the next call. Called by the loop once per Run.
func (p *SessionPersister) SetTurnContext(traceID, turnID string) {
	p.traceID = traceID
	p.turnID = turnID
}

// Persist writes a single message to the database.
func (p *SessionPersister) Persist(msg types.Message) {
	if p.db == nil {
		return
	}
	isToolResult := msg.Role == "tool" && msg.ToolCallID != ""
	if isToolResult {
		if _, dup := p.toolResultIdx[msg.ToolCallID]; dup {
			return
		}
		if exists, err := p.db.HasToolResult(p.sessionID, msg.ToolCallID); err == nil && exists {
			// A tool result for a call this session already answered. The
			// duplicate is a re-execution artifact; persisting it would make
			// the transcript unreplayable (providers reject a second result
			// for one tool call). Skip without advancing the cursor so the
			// next message lands on this index and the transcript stays
			// contiguous.
			return
		}
	}
	m := p.newMessage(msg, p.msgIdx)
	// Title transition, mirroring the store's one-shot rule (user-role
	// messages only, while the title column is empty). Fires here — during
	// the prompt Run, while the loop's broker exists — even though the
	// store row lands on the debouncer's flush.
	if msg.Role == "user" && p.KnownTitle == "" {
		if title := memory.DeriveSessionTitle(m.Content); title != "" {
			p.KnownTitle = title
			if p.OnTitle != nil {
				p.OnTitle(title, m.Timestamp)
			}
		}
	}
	if err := p.writeMsg(m); err != nil {
		fmt.Fprintf(os.Stderr, "warning: db persist: %v\n", err)
		// Fail-safe for a cursor left behind the store (an interrupted or
		// overlapping run). Retrying the same occupied index would fail for
		// every later message too, silently freezing the transcript, so
		// resync to the persisted tail and retry once.
		next, rerr := p.db.MaxMessageIdx(p.sessionID)
		if rerr != nil || next < p.msgIdx {
			return
		}
		p.msgIdx = next + 1
		m = p.newMessage(msg, p.msgIdx)
		if err := p.writeMsg(m); err != nil {
			fmt.Fprintf(os.Stderr, "warning: db persist after resync: %v\n", err)
			return
		}
	}
	if isToolResult {
		if p.toolResultIdx == nil {
			p.toolResultIdx = make(map[string]int)
		}
		p.toolResultIdx[msg.ToolCallID] = p.msgIdx
	}
	p.msgIdx++
}

// newMessage projects a conversation message onto a store row at idx. Kept
// separate from Persist so the stale-cursor recovery can rebuild the row
// (the deterministic ID and position both depend on the index).
func (p *SessionPersister) newMessage(msg types.Message, idx int) memory.Message {
	m := projectRow(msg)
	m.ID = messageID(p.sessionID, idx, msg.Role, m.Content, msg.ReasoningContent, m.ToolName, msg.ToolCallID, m.ToolCalls, m.Parts)
	m.SessionID = p.sessionID
	m.Idx = idx
	m.Timestamp = time.Now().Unix()
	m.TraceID = p.traceID
	m.TurnID = p.turnID
	return m
}

// projectRow renders one conversation message as the store row the persister
// writes for it, minus the position- and run-stamped fields (id, idx, ts,
// trace_id, turn_id). It is the ONE projection: the writer (newMessage) and
// the compaction archive's row matching (splitDropped) both go through it, so
// the two sides of a rebase comparison are DB-shaped in exactly the same way.
// The load-bearing case is the empty-content substitution below — an
// in-memory assistant row that carried only tool calls has empty content
// while its stored row carries the synthetic carrier, and comparing the raw
// message against the row would never match.
func projectRow(msg types.Message) memory.Message {
	content := msg.Content
	if content == "" {
		content = agentcontext.SyntheticToolCarrier(msg.ToolCalls)
	}
	toolCallsJSON := ""
	if len(msg.ToolCalls) > 0 {
		data, _ := json.Marshal(msg.ToolCalls)
		toolCallsJSON = string(data)
	}
	toolName := ""
	if msg.Role == "tool" {
		toolName = msg.Name
	}
	partsJSON := ""
	if len(msg.Parts) > 0 {
		if data, err := json.Marshal(msg.Parts); err == nil {
			partsJSON = string(data)
		}
	}
	return memory.Message{
		Role:               msg.Role,
		Content:            content,
		ReasoningContent:   msg.ReasoningContent,
		ReasoningSignature: msg.ReasoningSignature,
		ToolName:           toolName,
		ToolCallID:         msg.ToolCallID,
		ToolCalls:          toolCallsJSON,
		// Multimodal membership: the parts ride the row so a resume
		// restores the real payloads, not the [image: …] transcript
		// placeholders (review round 1). Only user rows ever carry
		// them; a marshal failure degrades to text-only rather than
		// failing the whole persist.
		Parts: partsJSON,
		// Tool result outcome and timing: the persisted status a replay reads
		// instead of inferring failure from the result text (yaah-77f1), and
		// the measured duration it renders. Only tool rows carry them; an
		// empty outcome / zero duration means "not recorded".
		Outcome:    string(msg.Outcome),
		DurationMs: msg.Duration.Milliseconds(),
	}
}

// Flush drains any debounced writes.
func (p *SessionPersister) Flush() {
	if p.debouncer != nil {
		p.debouncer.Flush()
	}
}

// DB returns the underlying database, or nil if persistence is disabled.
func (p *SessionPersister) DB() *memory.DB {
	return p.db
}

// MsgIdx returns the next message index for DB inserts.
func (p *SessionPersister) MsgIdx() int {
	return p.msgIdx
}

// SetMsgIdx sets the message index (used when resuming a session or
// starting a run). A snapshot can be left behind the store by an
// interrupted or overlapping run; reconcile upward against the persisted
// tail so this run appends after it instead of colliding on every write.
func (p *SessionPersister) SetMsgIdx(idx int) {
	if p.db != nil {
		if next, err := p.db.MaxMessageIdx(p.sessionID); err == nil && next >= idx {
			idx = next + 1
		}
	}
	p.msgIdx = idx
}

// TruncateFrom deletes persisted rows at idx >= n and resets the cursor
// to n. Used by turn restore so rolled-back messages cannot resurrect
// when the session resumes (review finding B7).
//
// Fail-safe: when the delete fails the cursor is NOT reset. Orphaned
// rows at idx >= n remain, and resetting the cursor onto them would make
// the next append write rows that collide with the stale ones (duplicate
// idx values / resurrection on resume) — corrupting rather than
// degrading the session. Leaving the cursor past the orphans keeps
// persistence consistent; the stale rows stay until a later successful
// truncation or rebase removes them.
func (p *SessionPersister) TruncateFrom(n int) {
	if p.db == nil {
		p.msgIdx = n
		p.dropToolResultsFrom(n)
		return
	}
	// Flush pending debounced writes before the delete: tool results are
	// buffered, so rows for the truncated turn could otherwise land after the
	// delete at idx >= n and resurrect messages the truncation just removed.
	p.Flush()
	if err := p.db.DeleteMessagesFrom(p.sessionID, n); err != nil {
		fmt.Fprintf(os.Stderr, "warning: truncate persisted messages failed (cursor left at %d): %v\n", p.msgIdx, err)
		return
	}
	p.msgIdx = n
	p.dropToolResultsFrom(n)
}

// dropToolResultsFrom forgets tool results persisted at idx >= n so a
// truncated turn that is re-executed can re-persist its results instead of
// being falsely skipped as duplicates by the in-memory guard.
func (p *SessionPersister) dropToolResultsFrom(n int) {
	for id, idx := range p.toolResultIdx {
		if idx >= n {
			delete(p.toolResultIdx, id)
		}
	}
}

// Rebase resynchronizes persistence after the conversation was replaced
// wholesale (compaction): pending debounced writes are flushed, all of
// the session's rows are deleted, and the new baseline is re-persisted
// from idx 0. Without this the cursor pointed past the shortened slice
// and tail persistence silently no-opped (review finding B7). Message
// IDs are deterministic, so re-persisting an unchanged prefix is
// idempotent in principle — the delete keeps positions unambiguous.
//
// The rows the baseline no longer contains are first copied to the
// session's transcript archive (yaah-mxly): the re-base is lossy for the
// MODEL on purpose — the kept tail IS the next prompt — but a live session
// keeps its scrollback across a rollover, and a resumed one restored only the
// post-rollover baseline. Archiving is display-only and best-effort; see
// archiveDropped.
//
// Known limitation: TruncateFrom (turn restore) does not touch the archive,
// so history dropped by a rollover stays archived even when a later undo
// rewinds the conversation past it. Undo is a correction of the live turn, not
// a claim about what the transcript showed; deleting archived rollovers would
// make an undo silently rewrite scrollback a user already saw.
//
// Serialization invariant (yaah-dspn): the snapshot/delete/archive/re-persist
// below are separate statements with no transaction of their own. They are
// safe because both rebase callers — context rollover and the LLM's
// overflow-recovery trim (llm.Client.OnMessagesReplaced) — run inside a prompt
// run that holds the session's run gate (runMu); manual :compact TryLocks it
// too. So within a process rebases are serialized and a concurrent writer
// cannot slip between GetMessages and DeleteMessagesFrom, nor can two
// compactions compute the same archive generation. Any new rebase caller must
// uphold the same gate. Cross-process compaction of the SAME session is not a
// supported flow; the archive is display-only and best-effort, so even an
// unsynchronized writer would degrade to truncated resume scrollback, not lose
// conversation data. A broad transaction is therefore deliberately not added;
// the run gate is the guard.
func (p *SessionPersister) Rebase(msgs []types.Message) {
	if p.db == nil {
		p.msgIdx = len(msgs)
		return
	}
	p.Flush()
	// Snapshot the rows the rebase will drop BEFORE the delete, but write the
	// archive only AFTER the delete commits: a failed delete keeps the existing
	// rows (the fail-safe below), and archiving a copy of rows that are still
	// live would render the dropped prefix twice on every resume (Robin,
	// yaah-mxly).
	old, oldErr := p.db.GetMessages(p.sessionID)
	del := p.deleteMessages
	if del == nil {
		del = p.db.DeleteMessagesFrom
	}
	if err := del(p.sessionID, 0); err != nil {
		// Fail-safe: re-persisting over rows the delete failed to remove
		// would create duplicate idx values with conflicting content.
		// Keep the existing rows and cursor instead — the pre-compaction
		// history stays persisted and new messages append past it. No archive
		// generation is written, so the kept rows are not also duplicated.
		fmt.Fprintf(os.Stderr, "warning: rebase persisted messages failed (keeping existing rows): %v\n", err)
		return
	}
	if oldErr != nil {
		fmt.Fprintf(os.Stderr, "warning: compaction archive skipped, cannot read pre-rebase messages: %v\n", oldErr)
	} else {
		p.archiveDropped(msgs, old)
	}
	p.msgIdx = 0
	p.toolResultIdx = nil
	for _, m := range msgs {
		p.Persist(m)
	}
}

// archiveDropped copies the rows a rebase dropped into the session's
// transcript archive, as the next rollover generation. old is the row set
// snapshotted BEFORE the delete; the caller invokes this only after the delete
// commits, so a failed delete never leaves an archived duplicate of live rows.
//
// Best-effort by contract — it returns nothing and every failure is a
// warning. Compaction is the session's own recovery path; a store that will
// not take replay history must not stop the rollover that keeps the
// conversation inside its context window. A missing generation costs a
// resumed view its pre-rollover scrollback (today's behaviour); a blocked
// rebase loses the session.
func (p *SessionPersister) archiveDropped(baseline []types.Message, old []memory.Message) {
	if p.db == nil || len(old) == 0 {
		return
	}
	projected := make([]memory.Message, 0, len(baseline))
	for _, m := range baseline {
		projected = append(projected, projectRow(m))
	}
	dropped := splitDropped(old, projected)
	if len(dropped) == 0 {
		return
	}
	store := p.archive
	if store == nil {
		store = p.db
	}
	gen, err := store.MaxTranscriptGen(p.sessionID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: compaction archive skipped, cannot read generation: %v\n", err)
		return
	}
	if err := store.ArchiveMessages(p.sessionID, gen+1, dropped); err != nil {
		fmt.Fprintf(os.Stderr, "warning: compaction archive skipped (%d rows dropped): %v\n", len(dropped), err)
		return
	}
	if err := store.PruneTranscriptArchive(p.sessionID, transcriptArchiveRowCap); err != nil {
		fmt.Fprintf(os.Stderr, "warning: compaction archive prune failed: %v\n", err)
	}
}

// rowFingerprint is the content identity of a persisted row for rebase
// matching. Deliberately narrow: everything here is immutable conversation
// content, while idx is REUSED by a rebase (the baseline restarts at 0) and
// ts / id / trace_id / turn_id are run stamping. Including any of those would
// make every rollover look like a mismatch and archive nothing.
type rowFingerprint struct {
	role       string
	content    string
	reasoning  string
	toolName   string
	toolCallID string
	toolCalls  string
}

func fingerprint(m memory.Message) rowFingerprint {
	return rowFingerprint{
		role:       m.Role,
		content:    m.Content,
		reasoning:  m.ReasoningContent,
		toolName:   m.ToolName,
		toolCallID: m.ToolCallID,
		toolCalls:  m.ToolCalls,
	}
}

// splitDropped returns the leading rows of old that rebasing to baseline
// removes — the pre-rollover scrollback — in the order they were persisted.
// It returns nil when the two sides do not line up, because archiving a
// guessed prefix is worse than archiving none: a wrong boundary duplicates
// rows a resume would then render twice.
//
// A rollover KEEPS A TAIL. Compaction re-installs a summary head and preserves
// the newest messages; a trim cuts the oldest and keeps the newest. So the
// dropped prefix is "everything before the preserved tail", and it is found by
// matching the baseline's preserved tail against the tail of what was stored.
// Three details make the match exact rather than approximate:
//
//   - Both sides are projected store rows (projectRow), so an in-memory
//     assistant row with empty content matches the stored row carrying the
//     synthetic tool carrier.
//   - The baseline's LEADING system rows are not part of the preserved tail.
//     The identity prompt, the rollover's continuation notice and the
//     re-injected active-task note are all installed BY the rebase; the
//     identity prompt and the notice replace their old counterparts rather
//     than preserve them (a kept tail may still begin with a prior rollover's
//     note, which is why the window is then EXTENDED backwards over leading
//     system rows instead of stopping short).
//   - The common leading system carriers (the identity prompt, and any
//     rollover notice the baseline re-installs verbatim) are stripped from the
//     dropped prefix: archiving a row the baseline still carries would only
//     duplicate it (the resume projection skips non-carrier system rows) — and
//     it would turn a rebase that dropped nothing but those carriers into a
//     spurious generation.
func splitDropped(old, baseline []memory.Message) []memory.Message {
	if len(old) == 0 || len(baseline) == 0 {
		return nil
	}
	start := 0
	for start < len(baseline) && baseline[start].Role == "system" {
		start++
	}
	if start == len(baseline) {
		// Nothing but system rows survived the rollover: there is no preserved
		// conversation tail to anchor a boundary on.
		return nil
	}
	kept := len(baseline) - start
	if !sameTail(old, baseline[start:]) {
		return nil
	}
	// Extend the kept window backwards over leading system rows the baseline
	// still carries. Without this the archived prefix would claim a row the
	// baseline keeps, and the same row would render twice on resume.
	for start > 0 && kept < len(old) && fingerprint(old[len(old)-kept-1]) == fingerprint(baseline[start-1]) {
		kept++
		start--
	}
	dropped := old[:len(old)-kept]
	// Strip the full common prefix of leading system rows shared by dropped
	// and baseline. A rollover can reinstate several identical leading
	// carriers (a repeated trim marker / identical summary) ahead of dropped
	// conversation rows; stripping only the first would leave the rest in
	// both the archived prefix and the live baseline, rendering the same
	// compaction card twice on resume (yaah-dspn).
	strip := 0
	for strip < len(dropped) && strip < len(baseline) &&
		dropped[strip].Role == "system" && baseline[strip].Role == "system" &&
		fingerprint(dropped[strip]) == fingerprint(baseline[strip]) {
		strip++
	}
	dropped = dropped[strip:]
	if len(dropped) == 0 {
		return nil
	}
	out := make([]memory.Message, len(dropped))
	copy(out, dropped)
	return out
}

// sameTail reports whether old ends with want, row for row.
func sameTail(old, want []memory.Message) bool {
	if len(want) > len(old) {
		return false
	}
	off := len(old) - len(want)
	for i := range want {
		if fingerprint(old[off+i]) != fingerprint(want[i]) {
			return false
		}
	}
	return true
}

// persistMessage persists a message through the Loop's persister.
// It is a thin convenience method so callers don't need to nil-check
// the persister before calling Persist.
func (l *Loop) persistMessage(msg types.Message) {
	if l.Persister == nil {
		return
	}
	l.Persister.Persist(msg)
}

// rebasePersistence resynchronizes the persisted session after
// compaction replaced the message list wholesale (review finding B7).
// Wired as ContextManager.OnMessagesReplaced.
func (l *Loop) rebasePersistence(msgs []types.Message) {
	if l.Persister == nil {
		return
	}
	l.Persister.Rebase(msgs)
}

func (p *SessionPersister) writeMsg(m memory.Message) error {
	if p.debouncer != nil {
		return p.debouncer.Update(context.Background(), m)
	}
	if p.db != nil {
		return p.db.AddMessage(m)
	}
	return nil
}

// messageID derives a stable, deterministic ID from all immutable persisted
// message fields. This makes persistence idempotent: the debounced writer
// coalesces a re-submitted message by ID, and the embedding goroutine targets
// a stable row. Position-keyed (session + idx) so identical content at
// different positions stays distinct; content-keyed (all remaining fields,
// including the multimodal parts) so a changed message at the same position
// gets a different fingerprint.
func messageID(sessionID string, idx int, role, content, reasoning, toolName, toolCallID, toolCalls, parts string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf(
		"%s\x00%d\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s",
		sessionID, idx, role, content, reasoning, toolName, toolCallID, toolCalls, parts,
	)))
	return hex.EncodeToString(sum[:])
}

// newTurnID returns a random 128-bit hex ID that identifies one
// prompt-to-answer interaction across OTel spans, persisted messages, and
// Goatherd turn facts.
func newTurnID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("turn-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}
