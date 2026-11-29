// Package pipeline — soft-prune core.
//
// Pruner reclaims context from stale tool-result messages without an LLM
// summarization call. It is a pure policy + state component: it decides
// which tool results are safe to elide (Mark), and produces a copy of the
// message list with those results stubbed (Filter). The originals are
// never mutated — only the ephemeral provider request sees stubs.
//
// The algorithm is a Go port of kilocode's compaction.ts prune pass,
// adapted to yaah's flat []types.Message list and ToolCallID keying.
package pipeline

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"

	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/textclip"
	"github.com/goatherdai/yaah/internal/types"
)

const (
	defaultPruneProtectTokens = 20000
	defaultPruneMinReclaim    = 500
	defaultPruneMinTurns      = 2

	// defaultPrunePressureFraction is the share of the context window the
	// request payload must reach before soft-prune is considered at all.
	// See PruneConfig.PressureFraction and Mark's pressure gate.
	defaultPrunePressureFraction = 0.35

	// pruneMinResultTokens is the smallest tool result worth pruning. Below
	// this a notice plus an excerpt costs nearly as much as the original, and
	// stubbing it only forces a refetch for a small file or grep hit.
	pruneMinResultTokens = 300

	// Excerpt bounds for a shrunk result: whole head/tail lines when the
	// result has enough lines, capped in bytes so one giant line cannot
	// defeat the bound.
	pruneHeadLines = 20
	pruneTailLines = 10
	pruneHeadBytes = 600
	pruneTailBytes = 300

	// pruneInlineMaxBytes is the knee for the byte-shaped path. It matches
	// the smallest result the pruner bothers reclaiming (pruneMinResultTokens
	// at four bytes per token): below it, a notice plus a refetch costs more
	// than the bytes saved, so the result is inlined whole (yaah-pnv1).
	pruneInlineMaxBytes = pruneMinResultTokens * 4
)

// PruneConfig tunes soft-prune behaviour. The shipped policy is enumerated
// here rather than restated as prose, and
// TestPruneDefaultsMatchDocumentedPolicy fails if this list and the constants
// drift apart:
//
//   - ProtectTokens 20000: the most recent 20000 tokens of tool output are
//     never stubbed. Earlier windows (40k/20k, then 12k/4k, then a 2k protect
//     with a 200-token reclaim floor) either never fired in practice or
//     stubbed results the model had not read yet.
//   - MinReclaim 500: commits only when it reclaims more than 500 tokens
//     net of the excerpt that replaces each result.
//   - MinTurns 2: the last 2 turns are always kept, counted as user messages
//     OR assistant messages with tool calls, so single-prompt
//     multi-iteration sessions are handled correctly.
//   - PressureFraction 0.35: nothing is pruned until the payload reaches 0.35
//     of the context window (see Mark), so a session that is comfortably
//     inside its window never pays for a prune it does not need.
//   - ProtectedTools: the "skill" and "delegate" results are never pruned.
type PruneConfig struct {
	ProtectTokens  int             // tokens of recent tool output shielded from pruning
	MinReclaim     int             // minimum net reclaim required to commit a prune
	MinTurns       int             // number of recent turns (user msgs or assistant+tool_calls) always kept
	ProtectedTools map[string]bool // tool names whose results are never pruned

	// ContextWindow is the provider context window in tokens. It arms the
	// pressure gate in Mark: while the request payload is below
	// ContextWindow*PressureFraction, no candidate is selected at all. 0
	// disables the gate entirely — the pre-yaah-waxn.3 behaviour, where
	// MinReclaim alone decided whether a prune committed. Callers that do
	// not know the window (most tests, one-shot helpers) keep working
	// unchanged.
	ContextWindow int

	// PressureFraction is the share of ContextWindow the payload must reach
	// before pruning is considered. 0 means the default
	// (defaultPrunePressureFraction); a negative value disables the gate
	// explicitly, which is how a caller says "decide on MinReclaim alone"
	// whatever the window is.
	PressureFraction float64

	// SpillDir, when non-empty, is where a pruned result's FULL text is
	// spilled before its excerpt replaces it in the provider request. The
	// excerpt notice then names that file, so the elided middle has a
	// first-class read path (the read tool with offset/limit) instead of
	// being unreachable (yaah-vw1v). Empty means no spill: the notice then
	// says the dropped text is not stored, rather than leaving a reader to
	// hunt for a file nobody wrote.
	SpillDir string
}

// DefaultPruneConfig returns the recommended defaults.
func DefaultPruneConfig() PruneConfig {
	return PruneConfig{
		ProtectTokens: defaultPruneProtectTokens,
		MinReclaim:    defaultPruneMinReclaim,
		MinTurns:      defaultPruneMinTurns,
		// PressureFraction reports the recommended value rather than 0: this
		// function promises the concrete defaults, and 0 is the "apply the
		// default" sentinel, not a policy. ContextWindow stays 0 — the window
		// is not knowable here, and 0 keeps the gate opt-in for callers that
		// never learn it.
		PressureFraction: defaultPrunePressureFraction,
		ProtectedTools:   map[string]bool{"skill": true, "delegate": true},
	}
}

// PruneStats reports the outcome of a Mark call and a snapshot via Stats.
// Per-call fields describe the most recent Mark; Cum* fields survive Reset.
type PruneStats struct {
	Reason           string // "post_tool" | "post_compaction" | "payload_limit"
	Candidates       int    // tool messages considered beyond the protect window
	Marked           int    // tool messages added to the pruned set this call
	ReclaimedTokens  int    // tokens estimated reclaimed this call, net of excerpt cost
	ProtectedSkipped int    // candidates skipped due to ProtectedTools
	Committed        bool   // false if ReclaimedTokens <= MinReclaim
	TotalMarked      int    // current size of the pruned set (live)
	CumMarked        int    // total ever marked (survives Reset)
	CumReclaimed     int    // total ever reclaimed (survives Reset)

	// Pressure decision (yaah-waxn.3): PayloadTokens is the estimated size of
	// the message list this Mark was asked about, PressureLimit the threshold
	// it was compared against (0 = gate disabled), and BelowPressure whether
	// the gate declined the pass before selecting any candidate. Together they
	// answer "why did nothing happen" for a trace, which Candidates alone
	// cannot.
	PayloadTokens int
	PressureLimit int
	BelowPressure bool
}

// Pruner tracks which tool-result messages have been soft-pruned.
// Safe for concurrent use: Mark, Filter, Reset, Stats, and IsPruned all
// serialize on a mutex, mirroring how Compactor state is shared.
type Pruner struct {
	mu           sync.Mutex
	cfg          PruneConfig
	pruned       map[string]bool   // keyed by tool-call ID
	previews     map[string]string // cached replacement text, keyed by tool-call ID
	last         PruneStats        // most recent Mark snapshot
	cumMarked    int               // survives Reset
	cumReclaimed int               // survives Reset
}

// NewPruner constructs a Pruner, applying defaults for any zero/negative
// config fields.
func NewPruner(cfg PruneConfig) *Pruner {
	if cfg.ProtectTokens <= 0 {
		cfg.ProtectTokens = defaultPruneProtectTokens
	}
	if cfg.MinReclaim <= 0 {
		cfg.MinReclaim = defaultPruneMinReclaim
	}
	if cfg.MinTurns <= 0 {
		cfg.MinTurns = defaultPruneMinTurns
	}
	if cfg.PressureFraction == 0 {
		cfg.PressureFraction = defaultPrunePressureFraction
	}
	if cfg.ProtectedTools == nil {
		cfg.ProtectedTools = map[string]bool{"skill": true, "delegate": true}
	}
	return &Pruner{
		cfg:      cfg,
		pruned:   make(map[string]bool),
		previews: make(map[string]string),
	}
}

// SetSpillDir points the pruner at the directory its full-text spills go to.
// An empty dir disables spilling: the prune notice then states that the elided
// text was not stored instead of naming a file nobody wrote.
func (p *Pruner) SetSpillDir(dir string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg.SpillDir = dir
}

// SetPressure points the pruner at the context window it has to stay inside.
// It mirrors SetSpillDir: a pruner attached before the window is known (the
// Loop learns it from config) still receives it, so EnsurePruner pushes it on
// every call rather than only at construction.
//
// window 0 disables the pressure gate; fraction 0 takes the default and a
// negative fraction disables the gate explicitly (see PruneConfig).
func (p *Pruner) SetPressure(window int, fraction float64) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg.ContextWindow = window
	if fraction == 0 {
		fraction = defaultPrunePressureFraction
	}
	p.cfg.PressureFraction = fraction
}

// estimateToolTokens returns a cheap token estimate for a tool-result
// message: content length / 4 with a 10-token floor. Tool-result messages
// carry no ToolCalls, so only Content is counted.
func estimateToolTokens(m types.Message) int {
	t := len(m.Content) / 4
	if t < 10 {
		t = 10
	}
	return t
}

// estimateTextTokens is the same /4 heuristic without the 10-token floor,
// used to subtract an excerpt's cost from the reclaim estimate.
func estimateTextTokens(s string) int {
	return len(s) / 4
}

type pruneCandidate struct {
	id      string
	name    string
	content string
	raw     int    // tokens this result contributes beyond the protect window
	reclaim int    // raw minus the replacement's own cost
	preview string // cached replacement, built once before commit
}

// estimateRecoveryClause is the stand-in recovery clause used when costing a
// candidate excerpt. The committed clause names absolute spill and pager paths,
// which the prune cannot know before it writes them, so the estimate is built
// from the REAL renderer with deliberately over-long representative paths: a
// copy hand-written here would silently stop being conservative the day the
// clause's wording grows, and TestEstimateRecoveryClauseCoversRealClause pins
// the estimate against a realistic committed clause.
var estimateRecoveryClause = agentctx.RecoveryClause(
	"/tmp/estimating-a-spill-path/deeply/nested/representative/scratch/directory/1795639718490606315-prune.txt",
	"/tmp/estimating-a-spill-path/1795639718490606315-prune.txt.wrapped",
)

// Mark walks messages backwards from the most recent, deciding which stale
// tool results beyond the protect window should be soft-pruned. It records
// their tool-call IDs and returns stats. It does NOT mutate messages.
//
// Walk rules (see plan §3, §6.1):
//   - The last MinTurns turns (counted by user messages OR assistant messages
//     with tool calls) are always protected.
//   - A non-index-0 system message terminates the walk (compaction summary
//     boundary — anything older is already summarized).
//   - Already-pruned tool messages are skipped. The walk does not terminate
//     here so that newer unpruned messages between the protected turn window
//     and the first pruned block are still considered. The system-message
//     boundary (compaction summary) is the walk's only hard termination
//     guarantee; without a prior compaction the walk scans to index 0.
//   - A candidate is only committed if net reclaim (after excerpt cost)
//     exceeds MinReclaim.
func (p *Pruner) Mark(messages []types.Message, reason string) PruneStats {
	p.mu.Lock()
	defer p.mu.Unlock()

	var stats PruneStats
	stats.Reason = reason
	if len(messages) == 0 {
		return p.finishStats(stats)
	}

	// Pressure gate (yaah-waxn.3). Soft-prune exists to keep the PROVIDER
	// REQUEST inside the context window, so it must not fire on a payload that
	// is comfortably inside it. Before this gate the only trigger was
	// MinReclaim — a policy threshold with no relation to how full the context
	// is — so a session at ~2.6% of a 200k window stubbed results the model had
	// not read yet, and the model refetched them.
	//
	// The gate deliberately sits BELOW the compaction threshold: compaction
	// defaults to 0.5 of the window and runs earlier in the pipeline, so a
	// prune armed at or above it would be reclaimed by compaction first and
	// never fire. 0.35 leaves the pruner a band of the window in which the
	// cheap excerpt reclaim, not a summarization call, does the work.
	//
	// Both halves are opt-in: no window means no gate (legacy behaviour), and a
	// negative fraction disables it explicitly. The payload estimate is the
	// same chars/4 heuristic the rest of the context layer uses, so the gate
	// costs one pass over the list and saves the candidate walk, the excerpt
	// rendering and every spill write when it declines.
	payload := 0
	for _, m := range messages {
		payload += agentctx.MessageTokens(m)
	}
	stats.PayloadTokens = payload
	if p.cfg.ContextWindow > 0 && p.cfg.PressureFraction > 0 {
		stats.PressureLimit = int(float64(p.cfg.ContextWindow) * p.cfg.PressureFraction)
	}
	if stats.PressureLimit > 0 && payload < stats.PressureLimit {
		stats.BelowPressure = true
		return p.finishStats(stats)
	}

	total := 0
	reclaim := 0
	turns := 0
	var candidates []pruneCandidate

	// Protect the newest completed tool-call batch unconditionally when it is
	// still the tail of the conversation. Without this floor the batch that
	// was just fetched can be reaped before the model has read it, which is
	// exactly the refetch loop yaah-e3qs reports. A user message after the
	// batch means the model already consumed it: the next turn has started,
	// so the batch is eligible again.
	lastBatch, lastUser := -1, -1
	for i := len(messages) - 1; i >= 0; i-- {
		if lastUser == -1 && messages[i].Role == "user" {
			lastUser = i
		}
		if lastBatch == -1 && messages[i].Role == "assistant" && len(messages[i].ToolCalls) > 0 {
			lastBatch = i
		}
		if lastUser != -1 && lastBatch != -1 {
			break
		}
	}
	protectFrom := -1
	if lastBatch > lastUser {
		protectFrom = lastBatch
	}

	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role == "user" || (m.Role == "assistant" && len(m.ToolCalls) > 0) {
			turns++
		}
		if turns < p.cfg.MinTurns {
			continue
		}
		if i > 0 && m.Role == "system" {
			break
		}
		if m.Role != "tool" {
			continue
		}
		if protectFrom >= 0 && i > protectFrom {
			continue
		}
		if m.ToolCallID == "" {
			continue
		}
		if p.pruned[m.ToolCallID] {
			continue
		}
		if p.cfg.ProtectedTools[m.Name] {
			stats.ProtectedSkipped++
			continue
		}
		est := estimateToolTokens(m)
		if est < pruneMinResultTokens {
			continue
		}
		if len(m.Content) <= pruneInlineMaxBytes {
			// A notice plus an inline-whole copy is larger than the original:
			// stubbing this result would reclaim nothing and lose no bytes.
			continue
		}
		prevTotal := total
		total += est
		if total <= p.cfg.ProtectTokens {
			continue
		}
		// Only count the portion that falls beyond the protect window.
		// The first result that straddles the boundary contributes just
		// its excess; every result after that contributes its full est.
		var reclaimable int
		if prevTotal >= p.cfg.ProtectTokens {
			reclaimable = est
		} else {
			reclaimable = total - p.cfg.ProtectTokens
		}
		reclaim += reclaimable
		candidates = append(candidates, pruneCandidate{
			id:      m.ToolCallID,
			name:    m.Name,
			content: m.Content,
			raw:     reclaimable,
		})
	}

	stats.Candidates = len(candidates)
	stats.ReclaimedTokens = reclaim

	if reclaim <= p.cfg.MinReclaim {
		return p.finishStats(stats)
	}

	// Build each excerpt once and charge its cost against the reclaim. The
	// replacement is no longer near-empty, so using the full original
	// estimate would overstate the saving and let MinReclaim commit a prune
	// that barely shrinks the turn.
	//
	// This pass costs the excerpt only — it writes nothing — so a prune that
	// is not committed leaves no orphan spill behind.
	calls := toolCallIndex(messages)
	actualReclaim := 0
	for i := range candidates {
		c := &candidates[i]
		call := calls[c.id]
		name := c.name
		if name == "" {
			name = call.Function.Name
		}
		c.preview = shrinkToolResult(c.content, name, call.Function.Arguments, estimateRecoveryClause)
		c.reclaim = c.raw - estimateTextTokens(c.preview)
		if c.reclaim < 0 {
			c.reclaim = 0
		}
		actualReclaim += c.reclaim
	}
	stats.ReclaimedTokens = actualReclaim

	if actualReclaim <= p.cfg.MinReclaim {
		return p.finishStats(stats)
	}

	// Committed: spill each result's full text and rebuild its excerpt with
	// the recovery clause naming that spill. Reclaim is recomputed from the
	// final excerpts so the clause's own cost is charged honestly (a longer
	// notice reclaims less, never more).
	actualReclaim = 0
	var spilled []string
	for i := range candidates {
		c := &candidates[i]
		call := calls[c.id]
		name := c.name
		if name == "" {
			name = call.Function.Name
		}
		var wrote []string
		c.preview, wrote = p.spillingPreview(c.content, name, call.Function.Arguments)
		spilled = append(spilled, wrote...)
		c.reclaim = c.raw - estimateTextTokens(c.preview)
		if c.reclaim < 0 {
			c.reclaim = 0
		}
		actualReclaim += c.reclaim
	}
	stats.ReclaimedTokens = actualReclaim

	// Re-check the floor against the honest recomputation. The estimate above is
	// derived from the real clause and is no shorter than it, so a commit that
	// passed the first gate should still pay here — but the clause's absolute
	// paths only exist once written, and a prune reported Committed with
	// ReclaimedTokens <= MinReclaim would be a prune that left the turn no
	// smaller. Withdrawing the spills keeps the promise that a prune which does
	// not commit leaves no orphan behind.
	if actualReclaim <= p.cfg.MinReclaim {
		withdrawSpills(spilled)
		return p.finishStats(stats)
	}

	for _, c := range candidates {
		p.pruned[c.id] = true
		p.previews[c.id] = c.preview
	}
	stats.Marked = len(candidates)
	stats.Committed = true

	p.cumMarked += len(candidates)
	p.cumReclaimed += actualReclaim
	return p.finishStats(stats)
}

// finishStats closes out a Mark call: it mirrors the live and cumulative
// counters into the per-call snapshot and records it as p.last. Every return
// path goes through here so a new early exit (the pressure gate is one) cannot
// ship a snapshot whose totals disagree with the pruner's state.
func (p *Pruner) finishStats(stats PruneStats) PruneStats {
	stats.TotalMarked = len(p.pruned)
	stats.CumMarked = p.cumMarked
	stats.CumReclaimed = p.cumReclaimed
	p.last = stats
	return stats
}

// Filter returns a copy of messages with pruned tool-result Content
// replaced by a bounded excerpt. Role/Name/ToolCallID are preserved so
// tool_call_id linkage required by the Chat Completions wire format
// stays intact (the tool message is never removed). Fast path: when
// nothing is pruned, the input slice is returned unchanged (zero alloc).
//
// The original messages are not mutated: each element is copied by value
// (struct copy) and only the copy's Content string header is repointed.
func (p *Pruner) Filter(messages []types.Message) []types.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.pruned) == 0 {
		return messages
	}
	out := make([]types.Message, len(messages))
	var calls map[string]types.ToolCall
	for i, m := range messages {
		out[i] = m
		if m.Role != "tool" || m.ToolCallID == "" || !p.pruned[m.ToolCallID] {
			continue
		}
		if preview, ok := p.previews[m.ToolCallID]; ok {
			out[i].Content = preview
			continue
		}
		// Defensive fallback for state created before previews were cached
		// (or a zero-value Pruner). The hot path above never indexes calls.
		if calls == nil {
			calls = toolCallIndex(messages)
		}
		call := calls[m.ToolCallID]
		name := m.Name
		if name == "" {
			name = call.Function.Name
		}
		out[i].Content = shrinkToolResult(m.Content, name, call.Function.Arguments,
			agentctx.NoSpoolClause("the excerpt was rebuilt because its cached preview was missing"))
	}
	return out
}

// toolCallIndex maps tool-call ID to the assistant call that issued it, so a
// pruned result can name its tool and primary argument.
func toolCallIndex(messages []types.Message) map[string]types.ToolCall {
	calls := make(map[string]types.ToolCall)
	for _, m := range messages {
		for _, tc := range m.ToolCalls {
			calls[tc.ID] = tc
		}
	}
	return calls
}

const pruneNoticePrefix = "[output pruned — "

// spillingPreview spills content and renders the excerpt that replaces it,
// with the notice naming the spill. When no spill dir is configured, or the
// write fails, the notice says the dropped text is not stored — the two cases
// are never left ambiguous.
//
// The pager sibling is written here exactly as the loop-cap spill does it
// (internal/agent/agent_truncation.go): the notice tells the model to page the
// spill with offset/limit, and for a single-line blob that instruction is a
// dead end unless the derived `.wrapped` copy sits beside the raw bytes.
//
// It returns the files it wrote so a prune that turns out not to pay for itself
// can withdraw them (Mark's second gate).
func (p *Pruner) spillingPreview(content, toolName, rawArgs string) (preview string, spilled []string) {
	recovery := ""
	if p.cfg.SpillDir != "" {
		if path, err := agentctx.WriteSpool(p.cfg.SpillDir, "prune", []byte(content)); err == nil {
			spilled = append(spilled, path)
			wrapped, wrapErr := agentctx.SpoolPagerSibling(path, []byte(content), agentctx.SpoolPagerWidth)
			if wrapErr != nil {
				// The canonical spill is intact, so the notice stays truthful (it
				// names no pager copy), but a silently missing pager copy is
				// exactly the dead end this branch exists to close.
				slog.Debug("prune spill pager copy failed", "spill", path, "err", wrapErr)
			} else if wrapped != "" {
				spilled = append(spilled, wrapped)
			}
			agentctx.CleanTruncatedDir(p.cfg.SpillDir)
			recovery = agentctx.RecoveryClause(path, wrapped)
		} else {
			recovery = agentctx.NoSpoolClause("the spill write failed")
		}
	}
	if recovery == "" {
		recovery = agentctx.NoSpoolClause("no spill directory is configured for this session")
	}
	return shrinkToolResult(content, toolName, rawArgs, recovery), spilled
}

// withdrawSpills removes spill files written for a prune that did not commit.
// Best effort: a file that cannot be removed is a stray under the spill
// directory (CleanTruncatedDir reclaims it later), never a lost result.
func withdrawSpills(paths []string) {
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			slog.Debug("prune spill rollback failed", "path", path, "err", err)
		}
	}
}

// shrinkToolResult replaces a pruned tool result with a bounded excerpt plus
// enough identity (tool name, primary argument, original size) for the model
// to decide whether it needs the full result again. Keeping a head/tail
// excerpt avoids the old all-or-nothing stub, which discarded the very
// fragment most reads and greps are answered from.
//
// recovery names where the elided middle can be read (or states that it is
// gone). It is folded into the notice rather than into the excerpt, so the
// excerpt's head/tail markers stay small.
func shrinkToolResult(content, toolName, rawArgs, recovery string) string {
	notice := pruneNotice(len(content), toolName, primaryArgument(rawArgs), recovery)
	if content == "" {
		return notice + "\n(empty result)"
	}
	var b strings.Builder
	b.Grow(len(notice) + 1 + pruneHeadBytes + pruneTailBytes + 32)
	b.WriteString(notice)
	b.WriteByte('\n')
	b.WriteString(excerpt(content))
	return b.String()
}

// pruneNotice renders the notice that stands in for a pruned result. size,
// toolName and primary identify what was elided; recovery names where the
// elided bytes live (or states that nothing holds them). recovery ALWAYS comes
// from agentctx.RecoveryClause or agentctx.NoSpoolClause — never hand-rolled
// here — so the notice cannot promise a read path the session does not have.
func pruneNotice(size int, toolName, primary, recovery string) string {
	label := strings.TrimSpace(toolName)
	if label == "" {
		label = "tool"
	}
	if primary != "" {
		label += " " + primary
	}
	notice := pruneNoticePrefix + strconv.Itoa(size) + " bytes; " + label
	if recovery != "" {
		notice += "; " + recovery
	}
	return notice + "]"
}

// primaryArgument extracts the argument that best identifies a tool call for
// the stub. It prefers the common path/pattern/command keys and falls back to
// a compact rendering of the raw arguments.
func primaryArgument(rawArgs string) string {
	trimmed := strings.TrimSpace(rawArgs)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return ""
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(trimmed), &args); err == nil {
		for _, key := range []string{
			"filePath", "path", "pattern", "command", "query", "url", "name", "description",
		} {
			if v, ok := args[key].(string); ok && strings.TrimSpace(v) != "" {
				return truncateArgument(v)
			}
		}
	}
	return truncateArgument(strings.Join(strings.Fields(trimmed), " "))
}

func truncateArgument(s string) string {
	const max = 100
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "…"
}

// excerpt keeps the first pruneHeadLines and last pruneTailLines when the
// content has enough lines, otherwise a bounded head and tail slice. The
// byte caps keep a single huge line from defeating the bound. Edges cut by
// the byte caps are backed off to whole lines: a fragment at a cut boundary
// reads as a complete record, and half-cut identifiers pruned out of
// listings have burned real batch runs (yaah-was9.13).
func excerpt(content string) string {
	// Below the knee, the notice plus a refetch costs more than the bytes
	// reclaimed: keep the result whole (yaah-pnv1).
	if len(content) <= pruneInlineMaxBytes {
		return content
	}
	// Count newlines before splitting: a single huge line is common for
	// minified JSON and should not allocate a one-element line slice.
	if strings.Count(content, "\n") < pruneHeadLines+pruneTailLines+1 {
		if jsonExcerpt, ok := jsonElementExcerpt(content); ok {
			return jsonExcerpt
		}
		return byteExcerpt(content)
	}
	lines := strings.Split(content, "\n")
	joinedHead := strings.Join(lines[:pruneHeadLines], "\n")
	head := truncateAtRune(joinedHead, pruneHeadBytes)
	if len(head) < len(joinedHead) {
		head = trimToLastLine(head)
	}
	joinedTail := strings.Join(lines[len(lines)-pruneTailLines:], "\n")
	tail := tailAtRune(joinedTail, pruneTailBytes)
	if len(tail) < len(joinedTail) {
		tail = trimToFirstLine(tail)
	}
	omitted := len(lines) - countLines(head) - countLines(tail)
	return head + "\n[... " + strconv.Itoa(omitted) + " lines omitted ...]\n" + tail
}

// jsonElementExcerpt bounds a single-line JSON document at top-level element
// boundaries instead of at raw bytes (yaah-pnv1). A fixed byte cut through a
// beads/GitHub list keeps broken `"id":...` fragments and splices in a plain
// text marker, so even the surviving elements cannot be parsed. Keeping whole
// elements on both sides of a JSON marker preserves the shape and the records
// the call was made for. Returns false for non-JSON, JSON that has no elidable
// top-level elements, or documents whose elements alone exceed the budget.
func jsonElementExcerpt(content string) (string, bool) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" || (trimmed[0] != '[' && trimmed[0] != '{') || !json.Valid([]byte(trimmed)) {
		return "", false
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	open, err := dec.Token()
	if err != nil {
		return "", false
	}
	isArray := open == json.Delim('[')
	var elements []string
	for dec.More() {
		if !isArray {
			keyToken, err := dec.Token()
			if err != nil {
				return "", false
			}
			key, ok := keyToken.(string)
			if !ok {
				return "", false
			}
			encodedKey, err := json.Marshal(key)
			if err != nil {
				return "", false
			}
			var value json.RawMessage
			if err := dec.Decode(&value); err != nil {
				return "", false
			}
			elements = append(elements, string(encodedKey)+":"+strings.TrimSpace(string(value)))
			continue
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return "", false
		}
		elements = append(elements, strings.TrimSpace(string(value)))
	}
	if _, err := dec.Token(); err != nil || len(elements) < 2 {
		return "", false
	}

	headCount, headBytes := 0, 0
	for _, element := range elements {
		if headBytes+len(element)+1 > pruneHeadBytes {
			break
		}
		headBytes += len(element) + 1
		headCount++
	}
	tailCount, tailBytes := 0, 0
	for i := len(elements) - 1; i >= headCount; i-- {
		element := elements[i]
		if tailBytes+len(element)+1 > pruneTailBytes {
			break
		}
		tailBytes += len(element) + 1
		tailCount++
	}
	if headCount == 0 || tailCount == 0 || headCount+tailCount >= len(elements) {
		return "", false
	}

	omitted := len(elements) - headCount - tailCount
	omittedBytes := len(trimmed) - headBytes - tailBytes
	if omittedBytes < 0 {
		omittedBytes = 0
	}
	markerText, _ := json.Marshal(fmt.Sprintf("[... %d elements, ~%d bytes omitted ...]", omitted, omittedBytes))
	marker := string(markerText)
	if !isArray {
		// A real field with the marker's name would create a duplicate key.
		markerKey := "__omitted__"
		for {
			collision := false
			for _, element := range elements {
				if strings.HasPrefix(element, `"`+markerKey+`"`) {
					collision = true
					break
				}
			}
			if !collision {
				break
			}
			markerKey += "_"
		}
		marker = `"` + markerKey + `":` + marker
	}
	head := strings.Join(elements[:headCount], ",")
	tail := strings.Join(elements[len(elements)-tailCount:], ",")
	openBrace, closeBrace := "[", "]"
	if !isArray {
		openBrace, closeBrace = "{", "}"
	}
	return openBrace + head + "," + marker + "," + tail + closeBrace, true
}

func byteExcerpt(content string) string {
	headLen, tailLen := pruneHeadBytes, pruneTailBytes
	if len(content) <= pruneHeadBytes+pruneTailBytes {
		// Few lines but still worth reclaiming: keep the first half and a
		// quarter from the end rather than paying for the whole result.
		headLen, tailLen = len(content)/2, len(content)/4
	}
	head := truncateAtRune(content, headLen)
	tail := tailAtRune(content, tailLen)
	// Line-align the cuts whenever the content has record structure to
	// preserve (yaah-was9.13). A single huge line keeps its rune-boundary
	// cut — there is no whole-line form to back off to.
	if len(content) > headLen {
		if idx := strings.LastIndexByte(head, '\n'); idx >= 0 {
			head = head[:idx]
		}
	}
	if len(content) > tailLen {
		if idx := strings.IndexByte(tail, '\n'); idx >= 0 {
			tail = tail[idx+1:]
		}
	}
	return head + "\n[... bytes omitted ...]\n" + tail
}

// trimToLastLine drops a partial trailing line, keeping only whole lines.
func trimToLastLine(s string) string {
	if idx := strings.LastIndexByte(s, '\n'); idx >= 0 {
		return s[:idx]
	}
	return ""
}

// trimToFirstLine drops a partial leading line, keeping only whole lines.
func trimToFirstLine(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return s[idx+1:]
	}
	return ""
}

// countLines counts the lines in a non-empty excerpt edge.
func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func truncateAtRune(s string, max int) string {
	kept, _ := textclip.Bytes(s, max)
	return kept
}

func tailAtRune(s string, max int) string {
	kept, _ := textclip.TailBytes(s, max)
	return kept
}

// Reset clears the pruned set so the fresh tail is re-evaluated from
// scratch (called after compaction rebuilds messages). Cumulative
// counters are preserved for observability continuity.
func (p *Pruner) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pruned = make(map[string]bool)
	p.previews = make(map[string]string)
}

// Stats returns a snapshot of the most recent Mark outcome with the live
// pruned-set size and cumulative counters.
func (p *Pruner) Stats() PruneStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.last
	s.TotalMarked = len(p.pruned)
	s.CumMarked = p.cumMarked
	s.CumReclaimed = p.cumReclaimed
	return s
}

// IsPruned reports whether the given tool-call ID has been soft-pruned.
func (p *Pruner) IsPruned(id string) bool {
	if id == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pruned[id]
}
