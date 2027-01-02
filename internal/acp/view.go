package acp

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/compactiontext"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/toolfmt"
	"github.com/goatherdai/yaah/internal/types"
)

// View translates agent events into ACP session/update payloads.
// Tool calls are delivered as an ACP tool_call at creation (status
// in_progress — dispatch executes immediately after publish) and a
// tool_call_update at completion, correlated by correlateID: the event's
// session-unique Key, except that a call announced by a permission request
// keeps the provider call id its client row was created under.
type View struct {
	mu sync.Mutex
	// announced holds tool call ids already sent as tool_call by a
	// permission request. Their execution update must use
	// tool_call_update instead of creating the call again.
	announced map[string]bool
	// compaction records whether the client advertised
	// clientCapabilities.session.compaction (set at prompt start from
	// the server's stored caps).
	compaction bool
	// notices records whether the client advertised
	// clientCapabilities.session.notices (RFD): live notices replace
	// the plain-message fallback for fire-and-forget prose.
	notices bool
	// compactionNext allocates agent-owned compaction ids supplied by
	// the server from a session-lifetime counter (a fresh view is built
	// per prompt turn; the id namespace must not reset). Nil unless
	// compaction is enabled.
	compactionNext func() string
	// compactionOpen holds the id of the started-but-not-yet-finished
	// compaction, if any, so the done event patches the card the start
	// event created.
	compactionOpen map[string]string
	// escalationSeq allocates client-visible ids for escalation rows when
	// no session-lifetime allocator is wired (tests/direct use).
	escalationSeq atomic.Int64
	// escalationNext, when set, allocates session-scoped escalation ids.
	escalationNext func() string
	// fallbackAgents correlates sub-agent start/end events that lack an id.
	fallbackAgents map[string][]string
	fallbackSeq    atomic.Int64
	// roleRegistry resolves sub-agent role display labels (nil = role id).
	roleRegistry *subagent.RoleRegistry
}

// NewView creates a View ready to translate agent events.
func NewView() *View {
	return &View{
		announced:      make(map[string]bool),
		compactionOpen: make(map[string]string),
		fallbackAgents: make(map[string][]string),
	}
}

// SetRoleRegistry installs the registry sub-agent role labels resolve
// against (nil resolves the role identifier fallback).
func (v *View) SetRoleRegistry(reg *subagent.RoleRegistry) {
	v.mu.Lock()
	v.roleRegistry = reg
	v.mu.Unlock()
}

// roleRegistrySnapshot reads the installed role registry under the lock.
func (v *View) roleRegistrySnapshot() *subagent.RoleRegistry {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.roleRegistry
}

// EnableCompaction turns on ID-addressed compaction updates using next
// as the id allocator. The server calls it when the prompt's
// connection advertised the session.compaction capability.
func (v *View) EnableCompaction(next func() string) {
	v.mu.Lock()
	v.compaction = true
	v.compactionNext = next
	v.mu.Unlock()
}

// EnableNotices turns on the live `notice` session update (RFD). The
// server calls it when the connection advertised session.notices.
func (v *View) EnableNotices() {
	v.mu.Lock()
	v.notices = true
	v.mu.Unlock()
}

func (v *View) noticesEnabled() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.notices
}

// EnableEscalations wires a session-lifetime escalation id allocator.
func (v *View) EnableEscalations(next func() string) {
	v.mu.Lock()
	v.escalationNext = next
	v.mu.Unlock()
}

func (v *View) escalationID() string {
	v.mu.Lock()
	next := v.escalationNext
	v.mu.Unlock()
	if next != nil {
		return next()
	}
	return "escalation-" + strconv.FormatInt(v.escalationSeq.Add(1), 10)
}

func (v *View) compactionEnabled() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.compaction
}

// currentCompactionID returns the id of the open compaction, or a
// freshly allocated one when the done event arrives with no recorded
// start (e.g. a compaction that began before the prompt turn).
func (v *View) currentCompactionID(sessionID string) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if id, ok := v.compactionOpen[sessionID]; ok {
		delete(v.compactionOpen, sessionID)
		return id
	}
	return v.compactionNext()
}

// compactionCardBody renders the body the ID-addressed summary chunk
// carries for a completed compaction. Per the ACP spec a
// compaction_summary_chunk's content blocks ARE the compaction's summary
// (see CompactionSummaryChunk), so a pass that produced one streams that
// text verbatim — the stats line standing in for it was the bug
// (yaah-eb3l) — with the pass's own caveat note (e.g. a cooldown notice)
// riding after it rather than being dropped (yaah-2q0c). The start event
// already opened the card (start and done are a must-deliver pair), so a
// pass with no summary must still carry content to close it with: the
// shared honest done-line when the pass changed nothing (a skipped pass
// used to say "no summary produced", a state no producer reaches —
// yaah-2q0c), the honest failure note for the heuristic trim fallback, and
// the bare no-summary note only where a summarizing pass genuinely
// produced neither summary nor note.
func compactionCardBody(e *agent.CompactionDoneEvent) string {
	if e.OldMsgCount == 0 {
		// A pass that compacted nothing claims nothing — the shared ladder
		// line, even over a stray summary a confused producer attached
		// (the ladder itself rules OldMsgCount zero the winner, yaah-k1og).
		return e.HonestDoneLine()
	}
	if e.Summary == "" {
		if e.IneffectiveNote != "" {
			return e.IneffectiveNote
		}
		return control.NoSummaryText
	}
	// The summary verbatim, with the pass's own caveat note riding after
	// it rather than dropped (yaah-2q0c) — the shared leaf composes the
	// body so every surface renders the same shape.
	return compactiontext.After(e.Summary, e.IneffectiveNote)
}

// compactionFallbackBody renders the done event for a client without the
// compaction capability: one honest completion line (the shared event
// ladder, yaah-2q0c), then the compacted context as ordinary message
// output when the pass produced one. The pass's own caveat note (e.g. a
// cooldown notice) rides after the summary rather than being dropped —
// the same body the card path streams (yaah-2q0c). A note with no summary
// already IS the ladder line, so it is not appended again.
func compactionFallbackBody(e *agent.CompactionDoneEvent) string {
	body := "[" + e.HonestDoneLine() + "]"
	// Same skipped-pass guard as the card body: a pass that compacted
	// nothing claims nothing, so a stray summary rides only behind an
	// effective pass (yaah-k1og).
	if e.OldMsgCount != 0 {
		if tail := compactiontext.After(e.Summary, e.IneffectiveNote); tail != "" {
			body += "\n\n" + tail
		}
	}
	return body
}

// claimCompactionID allocates an id via next and records it as the
// session's open compaction.
func (v *View) claimCompactionID(sessionID string) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.compactionOpen[sessionID] = v.compactionNext()
	return v.compactionOpen[sessionID]
}

// Announce marks a tool call as already created by a permission
// request, so the execution event updates it instead of re-creating it.
func (v *View) Announce(callID string) {
	if callID == "" {
		return
	}
	v.mu.Lock()
	v.announced[callID] = true
	v.mu.Unlock()
}

func (v *View) wasAnnounced(callID string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.announced[callID]
}

// toolCallID renders the per-execution event ID as an ACP toolCallId.
func toolCallID(id int64) string { return "t" + strconv.FormatInt(id, 10) }

// toolCallIDFor renders the identifier a tool_call and its matching update are
// correlated by. The event's session-unique Key is authoritative: ID is the
// run's dispatch ordinal and restarts at 1 on every prompt, and a provider
// call id is no better — providers routinely regenerate "call_1" per response,
// so it repeats across prompts too. Both are therefore fallbacks for an event
// that carries no key, never a preference over it (yaah-77f1).
func toolCallIDFor(key, callID string, id int64) string {
	if key != "" {
		return key
	}
	if callID != "" {
		return callID
	}
	return toolCallID(id)
}

// correlateID picks the id a tool_call/tool_call_update pair is rendered
// under, and is the single place the announced-permission exception lives.
//
// Key is authoritative (toolCallIDFor) with one case that overrides it: the
// approval middleware runs before the dispatch emits its ToolStartEvent, so a
// permission request creates the client row under the provider call id before
// any Key exists — and ACP has no rename. Rendering the execution under Key
// instead would leave the pending row dangling and open a duplicate, so an
// announced call keeps the provider id for its whole lifecycle (start and end
// both, which is why the announcement is not cleared when the start consumes
// it). The announced set is per prompt turn, so the provider-id reuse it
// admits is bounded to calls that actually went through approval.
func (v *View) correlateID(key, callID string, id int64) string {
	if callID != "" && v.wasAnnounced(callID) {
		return callID
	}
	return toolCallIDFor(key, callID, id)
}

// SendTo converts evt to an update and passes it to send, tagging it
// with the given session ID. Events with no ACP representation are
// dropped.
// isEditClassTool reports whether a tool name describes a file
// modification whose arguments the client can render as a diff.
func isEditClassTool(name string) bool {
	return name == "write" || name == "edit"
}

// SendTo converts evt to an update and passes it to send, tagging it
// with the given session ID. Events with no ACP representation are
// dropped.
func (v *View) SendTo(sessionID string, send updateSender, evt agent.Event) {
	switch e := evt.(type) {
	case *agent.TokenDeltaEvent:
		send(sessionID, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent(e.Text),
		})
	case *agent.ThinkingEvent:
		send(sessionID, ChunkUpdate{
			SessionUpdate: UpdateAgentThoughtChunk,
			Content:       textContent(e.Text),
		})
	case *agent.FlushEvent:
		// ACP streams a continuous markdown narrative; a flush only
		// separates logical segments for the REPL. Emit one newline so
		// segment boundaries do not glue words together.
		send(sessionID, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent("\n"),
		})
	case *agent.ToolStartEvent:
		callID := v.correlateID(e.Key, e.CallID, e.ID)
		updateKind := UpdateToolCall
		if v.wasAnnounced(callID) {
			updateKind = UpdateToolCallUpdate
		}
		call := ToolCallUpdate{
			SessionUpdate: updateKind,
			ToolCallID:    callID,
			Name:          e.Name,
			Kind:          toolKind(e.Name),
			Status:        StatusInProgress,
		}
		// The full arguments ride along as rawInput when they are valid
		// JSON (mirroring the session/load replay path in
		// session_lifecycle.go); invalid args leave rawInput unset. The
		// title is a short per-tool label derived from recognised
		// arguments, never a raw JSON dump — the ACP ecosystem contract
		// keeps input out of title.
		raw := e.RawArgs
		if raw == "" {
			raw = e.Args
		}
		if json.Valid([]byte(raw)) {
			call.RawInput = json.RawMessage(raw)
		}
		call.Title = toolTitle(e.Name, raw)
		// Jump-to-file location for file-modifying calls, available
		// while the tool is still running.
		if isEditClassTool(e.Name) {
			if locs, _ := diffWalker(e.Name, e.RawArgs); len(locs) > 0 {
				call.Locations = locs
			}
		}
		send(sessionID, call)
	case *agent.ToolEndEvent:
		callID := v.correlateID(e.Key, e.CallID, e.ID)
		// A cancelled call never ran: it is neither a failure nor a
		// completion. ACP's status enum has no value for that, so the view
		// sends the extension status instead of mislabelling the call, and
		// keeps the engine's explanation in the content (yaah-77f1.3).
		status := StatusCompleted
		if e.Outcome == types.ToolOutcomeCancelled {
			status = StatusCancelled
		}
		update := ToolCallUpdate{
			SessionUpdate: UpdateToolCallUpdate,
			ToolCallID:    callID,
			Status:        status,
			Content: []UpdateContent{{
				Type:    "content",
				Content: &ContentBlock{Type: "text", Text: e.Result},
			}},
		}
		// File-modifying calls surface their change as a diff block so
		// rendering clients (Zed) show a file diff instead of raw
		// arguments; the plain result text keeps its own block.
		if isEditClassTool(e.Name) && e.Error == "" && e.Outcome != types.ToolOutcomeCancelled {
			if locs, diffs := diffWalker(e.Name, e.RawArgs); len(diffs) > 0 {
				update.Locations = locs
				update.Content = append(diffs, update.Content...)
			}
		}
		if e.Error != "" && e.Outcome != types.ToolOutcomeCancelled {
			update.Status = StatusFailed
			update.Content = []UpdateContent{{
				Type:    "content",
				Content: &ContentBlock{Type: "text", Text: e.Error},
			}}
		}
		send(sessionID, update)
	case *agent.SubAgentStartEvent:
		label := toolfmt.SubagentRoleLabel(v.roleRegistrySnapshot(), e.Role)
		world := worldChunkSuffix(e.World, e.WorldDegraded, e.WorldReason)
		title := text("Sub-agent %s: %s", label, truncate(e.Prompt, 80))
		send(sessionID, ToolCallUpdate{
			SessionUpdate: UpdateToolCall,
			ToolCallID:    v.subAgentCallID(e.SubAgentID, e.Role, e.Prompt, false),
			Title:         title,
			Name:          "sub-agent",
			Kind:          KindOther,
			Status:        StatusInProgress,
			Content: []UpdateContent{{
				Type:    "content",
				Content: &ContentBlock{Type: "text", Text: text("role: %s\nmodel: %s\ntask: %s%s", label, e.Model, e.Prompt, world)},
			}},
		})
	case *agent.SubAgentModelEvent:
		// Intentionally ignored: ACP's sub-agent tool call reports its model
		// on start/end; a late correction to an in-progress call is not part
		// of the ACP update vocabulary.
	case *agent.SubAgentEndEvent:
		label := toolfmt.SubagentRoleLabel(v.roleRegistrySnapshot(), e.Role)
		status := StatusCompleted
		body := text("role: %s\nmodel: %s\nduration: %s", label, e.Model, e.Duration.Round(time.Millisecond))
		if e.Error != "" {
			status = StatusFailed
			body += "\nerror: " + e.Error
		} else if e.Result != "" {
			body += "\nresult:\n" + e.Result
		}
		body += worldChunkSuffix(e.World, e.WorldDegraded, e.WorldReason)
		send(sessionID, ToolCallUpdate{
			SessionUpdate: UpdateToolCallUpdate,
			ToolCallID:    v.subAgentCallID(e.SubAgentID, e.Role, e.Prompt, true),
			Title:         text("Sub-agent %s: %s", label, truncate(e.Prompt, 80)),
			Name:          "sub-agent",
			Kind:          KindOther,
			Status:        status,
			Content:       []UpdateContent{{Type: "content", Content: &ContentBlock{Type: "text", Text: body}}},
		})
	case *agent.EscalationEvent:
		id := v.escalationID()
		status := StatusCompleted
		switch strings.ToLower(strings.TrimSpace(e.Severity)) {
		case "blocker", "critical", "error", "fatal":
			status = StatusFailed
		}
		body := text("severity: %s\nrole: %s\nsummary: %s", e.Severity, e.SubAgentRole, e.Summary)
		if e.Detail != "" {
			body += "\ndetail:\n" + e.Detail
		}
		if e.Suggestion != "" {
			body += "\nsuggestion:\n" + e.Suggestion
		}
		send(sessionID, ToolCallUpdate{
			SessionUpdate: UpdateToolCall,
			ToolCallID:    id,
			Title:         text("ESCALATION [%s] %s: %s", e.Severity, e.SubAgentRole, truncate(e.Summary, 80)),
			Name:          "escalation",
			Kind:          KindThink,
			Status:        status,
			Content:       []UpdateContent{{Type: "content", Content: &ContentBlock{Type: "text", Text: body}}},
		})
	case *agent.CompactionStartedEvent:
		// The client negotiates session.compaction before ID-addressed
		// compaction updates may be sent; with the capability, the card
		// is an in_progress compaction_update, the details riding _meta;
		// without it, compaction surfaces as an ordinary message (the
		// spec's fallback rule).
		if v.compactionEnabled() {
			send(sessionID, CompactionUpdate{
				SessionUpdate: UpdateCompaction,
				CompactionID:  v.claimCompactionID(sessionID),
				Status:        CompactionInProgress,
				Summary:       []ContentBlock{textContent(control.CompactingNotice)},
				Meta: map[string]any{
					"beforeTokens": e.BeforeTokens,
					"targetTokens": e.TargetTokens,
					"reason":       e.Reason,
				},
			})
			break
		}
		if v.noticesEnabled() {
			// A notices-capable client gets the busy marker as a live
			// notice; the honest completion body still follows as an
			// ordinary message, because it is content, not a
			// fire-and-forget marker.
			send(sessionID, NoticeUpdate{
				SessionUpdate: UpdateNotice,
				Severity:      NoticeInfo,
				Title:         control.CompactingNotice,
			})
			break
		}
		send(sessionID, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent("[" + control.CompactingNotice + "]"),
		})
	case *agent.CompactionDoneEvent:
		// Capability-gated like the start event: with it, the real compacted
		// context streams as a summary chunk appended to the (patched)
		// compaction card, then a completed upsert carries the tally in
		// _meta. Fallback stays a plain text chunk: one honest completion
		// line, then the compacted context as ordinary output (yaah-28md).
		if v.compactionEnabled() {
			id := v.currentCompactionID(sessionID)
			meta := map[string]any{
				"beforeTokens":   e.BeforeTokens,
				"afterTokens":    e.AfterTokens,
				"savings":        e.SavingsPct, // fraction, not a percent
				"method":         e.Method,
				"elapsedSeconds": e.ElapsedSeconds,
				"oldMsgCount":    e.OldMsgCount,
				"keepMsgCount":   e.KeepMsgCount,
				"budget":         e.Budget,
			}
			if e.IneffectiveNote != "" {
				meta["note"] = e.IneffectiveNote
			}
			send(sessionID, CompactionSummaryChunk{
				SessionUpdate: UpdateCompactionSummaryChunk,
				CompactionID:  id,
				Content:       textContent(compactionCardBody(e)),
			})
			send(sessionID, CompactionUpdate{
				SessionUpdate: UpdateCompaction,
				CompactionID:  id,
				Status:        CompactionCompleted,
				Meta:          meta,
			})
			break
		}
		send(sessionID, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent(compactionFallbackBody(e)),
		})
	case *agent.TitleSetEvent:
		// Live session metadata: the persisted title transitioned from
		// empty. Part of the update stream (not capability-gated in v1),
		// matching what session/list would read back from the store.
		send(sessionID, SessionInfoUpdate{
			SessionUpdate: UpdateSessionInfo,
			Title:         e.Title,
			UpdatedAt:     time.Unix(e.UpdatedAt, 0).UTC().Format(time.RFC3339),
		})
	case *agent.AgentChangedEvent:
		// Persona marker, same plain-text shape as the other notices —
		// session start and mid-session switches (including the deprecated
		// mode aliases): the client's transcript records which persona the
		// session runs as and which regime it enforces. Only non-build
		// personas announce at start (yaah-21uk.10).
		send(sessionID, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent("[" + e.Notice() + "]"),
		})
	case *agent.ModeChangedEvent:
		// Mode marker, same plain-text transcript line as a persona
		// switch: the client records the regime switch in-band — the
		// config_option_update notification reaches only the axis state,
		// not the conversation.
		send(sessionID, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent("[" + e.Notice() + "]"),
		})
	case *agent.WakeEvent:
		// A watch fired between turns. ACP has no client-side prompt for
		// harness-initiated turns in v1, so the wake appears as one agent
		// message line; the injected prompt itself rides the next turn.
		line := strings.SplitN(e.Text, "\n", 2)[0]
		send(sessionID, ChunkUpdate{
			SessionUpdate: UpdateAgentMessageChunk,
			Content:       textContent("[" + line + "]"),
		})
	case *agent.SteerIngestedEvent:
		// Only addressable user input is echoed. Channel-sourced internal
		// producers have no id and never appeared as client-owned queue rows.
		sendQueuedEntries(sessionID, send, e.Entries, "steer")
	case *agent.FollowUpIngestedEvent:
		sendQueuedEntries(sessionID, send, e.Entries, "followup")
	case *agent.DoneEvent:
		// End-of-turn usage: the context occupancy mirrors the
		// control.ContextInfo path, and the _meta bag carries the
		// engine's cumulative token tally, finish reason, and response
		// model. The turn completion itself still rides the
		// session/prompt response stopReason, not DoneEvent. Cumulative
		// cost is not emitted: yaah has no pricing source outside the
		// TUI's estimate table, and a wrong cost renders worse than no
		// cost (the field is optional in the schema).
		used := e.LastPromptTokensInclusive
		if used == 0 {
			used = e.ContextTokens
		}
		size := e.ContextWindow
		if size <= 0 {
			size = used
		}
		send(sessionID, UsageUpdate{
			SessionUpdate: UpdateUsageUpdate,
			Used:          used,
			Size:          size,
			Meta:          usageMeta(e.Usage, e.FinishReason, e.ResponseModel),
		})
	default:
		return
	}
}

// sendQueuedEntries echoes addressable user input in delivery order so the
// client can reconcile its queued row by id. Entry.Text is exactly as typed:
// in particular it never carries the model-facing "[STEER] " prefix.
//
// The id is the only filter. Ids are allocated solely for user-typed input;
// the harness's own follow-ups (wake digests, background results) arrive on
// the internal channel without one. The text is deliberately not inspected:
// a user may type something that looks like an internal marker, and it still
// has to echo, or their queued row would never settle.
func sendQueuedEntries(sessionID string, send updateSender, entries []promptqueue.Entry, kind string) {
	for _, entry := range entries {
		if entry.ID == "" {
			continue
		}
		send(sessionID, QueuedMessageUpdate{
			SessionUpdate: UpdateUserMessageChunk,
			Content:       textContent(entry.Text),
			Meta: map[string]any{
				"yaah": map[string]any{
					"queued": map[string]any{"id": entry.ID, "kind": kind},
				},
			},
		})
	}
}

// subAgentCallID keeps start/end correlated even when an event lacks an id.
// The counter prevents different fallback agents from sharing a row; the map
// ties the matching end event back to the start.
func (v *View) subAgentCallID(id, role, prompt string, end bool) string {
	if id != "" {
		return "subagent:" + id
	}
	key := role + "\x00" + prompt
	v.mu.Lock()
	defer v.mu.Unlock()
	if end {
		if pending := v.fallbackAgents[key]; len(pending) > 0 {
			id := pending[0]
			if len(pending) == 1 {
				delete(v.fallbackAgents, key)
			} else {
				v.fallbackAgents[key] = pending[1:]
			}
			return id
		}
	}
	generated := "subagent-fallback-" + strconv.FormatInt(v.fallbackSeq.Add(1), 10)
	if !end {
		v.fallbackAgents[key] = append(v.fallbackAgents[key], generated)
	}
	return generated
}

// ViewWithWrite wraps View and sends session/update notifications
// for each event, tagging them with the active session ID.
type ViewWithWrite struct {
	av        *View
	send      updateSender
	sessionID string
}

// NewViewWithWrite creates an agent.View that forwards translated events
// to send as session/update payloads for sessionID.
func NewViewWithWrite(send updateSender, sessionID string) *ViewWithWrite {
	return &ViewWithWrite{
		av:        NewView(),
		send:      send,
		sessionID: sessionID,
	}
}

// HandleEvent implements agent.View.
func (v *ViewWithWrite) HandleEvent(evt agent.Event) {
	v.av.SendTo(v.sessionID, v.send, evt)
}

// SetRoleRegistry installs the registry sub-agent role labels resolve
// against on the wrapped view.
func (v *ViewWithWrite) SetRoleRegistry(reg *subagent.RoleRegistry) {
	v.av.SetRoleRegistry(reg)
}

// EnableCompaction turns on ID-addressed compaction updates using next
// as the id allocator (see View.EnableCompaction). The server calls it
// per prompt turn when the connection advertised session.compaction.
func (v *ViewWithWrite) EnableCompaction(next func() string) {
	v.av.EnableCompaction(next)
}

// EnableNotices turns on the live notice session update (see
// View.EnableNotices). The server calls it per prompt turn when the
// connection advertised session.notices.
func (v *ViewWithWrite) EnableNotices() {
	v.av.EnableNotices()
}

// EnableEscalations wires the session-scoped escalation id allocator.
func (v *ViewWithWrite) EnableEscalations(next func() string) {
	v.av.EnableEscalations(next)
}

// AcceptsEventsBetweenRuns reports whether the view is safe to receive
// agent events outside a prompt turn. Every write goes through the
// connection's mutex-serialized writer, so a between-run event (a
// background job completing, a watch firing, the startup persona
// announcement) is delivered directly instead of buffered for a run
// that may never come.
func (v *ViewWithWrite) AcceptsEventsBetweenRuns() bool {
	return true
}

// Announce marks a tool call as created by a permission request.
func (v *ViewWithWrite) Announce(callID string) {
	v.av.Announce(callID)
}

// compile-time check
var _ agent.View = (*ViewWithWrite)(nil)

// worldChunkSuffix renders the per-dispatch world for the sub-agent message
// chunk. Empty when unresolved; the label matches the REPL/TUI/web text.
func worldChunkSuffix(world string, degraded bool, reason string) string {
	label := toolfmt.SubagentWorldLabel(world, degraded, reason)
	if label == "" {
		return ""
	}
	return " · " + label
}
