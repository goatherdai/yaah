package agent

import (
	"context"
	"slices"
	"strings"

	"github.com/goatherdai/yaah/internal/agent/llm"
	"github.com/goatherdai/yaah/internal/types"
)

// buildToolsForLevel selects tool definitions based on ToolsLevel config,
// then intersects the advertised set with the session persona's tools
// list (yaah-21uk.12): the level strips first, the persona narrows
// second, and an empty persona list narrows nothing — today's surface
// exactly. Narrowing lives here, at loop build, so a mid-session persona
// switch re-narrows on the next run without registry surgery.
func (l *runState) buildToolsForLevel() []types.ToolDef {
	var defs []types.ToolDef
	switch l.Config.ToolsLevel {
	case ReadOnlyTools:
		defs = l.readOnlyTools()
	default:
		defs = l.buildToolDefs()
	}
	return narrowToPersonaTools(defs, l.Config.PersonaTools)
}

// narrowToPersonaTools intersects the advertised set with the persona's
// tools list. Narrow-only by construction — a persona can shrink the
// surface, never grow it — and names compare trimmed, mirroring the
// belt's normalization, so a padded role-file entry still matches its
// clean twin.
func narrowToPersonaTools(defs []types.ToolDef, personaTools []string) []types.ToolDef {
	if len(personaTools) == 0 {
		return defs
	}
	var out []types.ToolDef
	for _, d := range defs {
		if personaToolAllows(personaTools, d.Function.Name) {
			out = append(out, d)
		}
	}
	return out
}

// personaToolAllows reports whether name is in the persona's tools list,
// trimming both sides. An empty list means no narrowing; callers decide.
func personaToolAllows(personaTools []string, name string) bool {
	for _, n := range personaTools {
		if strings.TrimSpace(n) == strings.TrimSpace(name) {
			return true
		}
	}
	return false
}

// readOnlyToolNames is the plan-mode surface — the inspection set: the tools
// that look at a workspace instead of changing it. Shell, edit, write, patch,
// delete, replace, and delegation are absent, so a plan-mode turn cannot
// mutate the workspace or widen its own authority.
//
// Three admitted entries are not literally read-only:
//
//   - "plan" writes a PLAN.md under .agents/plans/ — the artifact plan mode
//     exists to produce. It is the plan tool, not plan mode.
//   - "staticcheck" only analyzes and reports; it rewrites nothing.
//   - "git" is admitted as a name but inspected per call. This map sees names
//     only, so a mutating subcommand (add, commit, push, pull, `branch -D`)
//     would slip past a name check; the approval gate closes that hole by
//     hard-denying any call the git tool classifies dangerous while
//     ToolsLevel is ReadOnlyTools (see Authorize). Mutating git is denied
//     in plan mode, never offered for approval.
var readOnlyToolNames = map[string]bool{
	"read":        true,
	"grep":        true,
	"glob":        true,
	"ls":          true,
	"file_info":   true,
	"go_outline":  true,
	"calculate":   true,
	"diff":        true,
	"question":    true,
	"git":         true,
	"staticcheck": true,
	"plan":        true,
}

// InspectionSetNames returns the plan-mode inspection set in sorted order. It
// is the source internal/parity/doc_inventory_test.go uses to pin
// docs/features.md's Plan mode section to the code, so the prose inventory
// cannot drift from readOnlyToolNames.
func InspectionSetNames() []string {
	names := make([]string, 0, len(readOnlyToolNames))
	for name := range readOnlyToolNames {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (l *Loop) readOnlyTools() []types.ToolDef {
	if registryNil(l.Registry) {
		return nil
	}
	var defs []types.ToolDef
	for _, name := range l.Registry.List() {
		if !readOnlyToolNames[name] {
			continue
		}
		t := l.Registry.Get(name)
		if t == nil {
			continue
		}
		defs = append(defs, types.ToolDef{
			Type: "function",
			Function: types.ToolFn{
				Name:        t.Name(),
				Description: t.Description(),
				Parameters:  advertisedSchema(t),
			},
		})
	}
	return defs
}

// addUsage updates the Loop's token usage tracking from an LLM response.
// It is the single point where per-call usage lands: the running totals
// (including the cache-hit fold) and the OnUsage hook that lets the
// session persist usage incrementally — a session killed mid-run
// (timeout, crash) still reports what it spent.
func (l *Loop) addUsage(u types.Usage) {
	running := l.addUsageLocked(u)
	if l.OnUsage != nil {
		// Outside the usage lock: the hook writes to the session DB
		// and must not hold up LLM accounting. Out-of-order snapshots
		// across concurrent tool goroutines are handled downstream by
		// the session's monotonic flush.
		l.OnUsage(running)
	}
	l.observeContextUsage(u)
}

// addUsageLocked mutates the loop's running totals and returns the
// snapshot after this call. The shared fold is Usage.Accumulate; this
// helper owns the locking and the Last* context-occupancy policy.
func (l *Loop) addUsageLocked(u types.Usage) types.Usage {
	l.usageMu.Lock()
	defer l.usageMu.Unlock()
	l.State.TotalTokens.Accumulate(u)
	l.State.LastPromptTokens = u.PromptTokens
	l.State.LastPromptTokensInclusive = u.InclusivePromptTokens()
	l.State.LastPromptIncludesCache = u.PromptIncludesCache
	if d := u.CompletionTokensDetails; d != nil {
		l.State.TotalReasoningTokens += d.ReasoningTokens
	}
	if cached := u.CacheTokens(); cached > 0 {
		l.State.TotalCachedPromptTokens += cached
		l.State.LastCachedPromptTokens = cached
	} else {
		l.State.LastCachedPromptTokens = 0
	}
	return l.State.TotalTokens
}

// observeContextUsage publishes exact prompt occupancy without folding the
// observed usage into any total. In particular, stream snapshots are not a
// second spend record: addUsage remains the only per-call billing fold.
func (l *Loop) observeContextUsage(u types.Usage) {
	// A fully cache-served Anthropic prompt has no uncached input tokens,
	// but its cache reads still are exact prompt occupancy.
	if l.OnContextUsage == nil || u.InclusivePromptTokens() <= 0 {
		return
	}
	l.OnContextUsage(u)
}

// observeStreamUsage fans one in-flight provider usage snapshot out to the
// context and cumulative-split observers. It never mutates loop totals.
func (l *Loop) observeStreamUsage(u types.Usage) {
	l.observeContextUsage(u)
	if l.OnStreamUsage != nil {
		l.OnStreamUsage(u)
	}
}

// addSubAgentUsage folds a child dispatch's usage into the loop totals without
// touching LastPromptTokens/LastCachedPromptTokens: those describe the
// parent's current context occupancy, and replacing them with a child's
// cumulative spend would make compaction act on the wrong conversation.
// Usage.Accumulate owns the fold; this helper owns the locking, the SubAgent
// ledger, and the OnUsage callback.
func (l *Loop) addSubAgentUsage(u types.Usage) {
	l.usageMu.Lock()
	l.State.TotalTokens.Accumulate(u)
	l.State.SubAgentTokens.Accumulate(u)
	if d := u.CompletionTokensDetails; d != nil {
		l.State.TotalReasoningTokens += d.ReasoningTokens
	}
	if cached := u.CacheTokens(); cached > 0 {
		l.State.TotalCachedPromptTokens += cached
	}
	running := l.State.TotalTokens
	l.usageMu.Unlock()
	// Attribute the sub-agent share before the generic usage hook runs:
	// live consumers derive orchestrator spend as total minus sub, and
	// the current loop snapshot already contains this fold.
	if l.OnSubUsage != nil {
		l.OnSubUsage(u)
	}
	if l.OnUsage != nil {
		l.OnUsage(running)
	}
}

// addRecoveryUsage folds usage billed by an attempt that was replayed after
// output-budget exhaustion. It updates running totals but deliberately leaves
// LastPromptTokens/LastCachedPromptTokens alone: those describe the final,
// successful attempt's context occupancy, not the discarded attempt's prompt.
// Usage.Accumulate owns the fold; this helper owns the zero-spend guard, the
// locking, and the OnUsage callback.
func (l *Loop) addRecoveryUsage(u types.Usage) {
	if u.PromptTokens == 0 && u.CompletionTokens == 0 && u.TotalTokens == 0 {
		return
	}
	l.usageMu.Lock()
	l.State.TotalTokens.Accumulate(u)
	if d := u.CompletionTokensDetails; d != nil {
		l.State.TotalReasoningTokens += d.ReasoningTokens
	}
	if cached := u.CacheTokens(); cached > 0 {
		l.State.TotalCachedPromptTokens += cached
	}
	running := l.State.TotalTokens
	l.usageMu.Unlock()
	if l.OnUsage != nil {
		l.OnUsage(running)
	}
}

// foldFailedCallUsage accounts for spend from a failed LLM call without
// touching context occupancy. RecoveryUsage holds the first, budget-exhausted
// attempt; Usage holds the final failing attempt. Both are billable.
func (l *Loop) foldFailedCallUsage(result llm.CallResult) {
	l.addRecoveryUsage(result.RecoveryUsage)
	l.addRecoveryUsage(result.Usage)
}

// RunningUsage returns a locked snapshot of the loop's running usage totals.
// Live consumers combine it with their pre-run baseline while a run is in
// flight, before the run-end fold makes those totals authoritative.
func (l *Loop) RunningUsage() types.Usage {
	l.usageMu.Lock()
	defer l.usageMu.Unlock()
	return l.State.TotalTokens
}

// OwnUsage returns the loop's own model usage: totals minus the child usage
// folded into them. Recording this per dispatch keeps nested delegate spend
// from being counted once in the parent's fact and again in the child's.
func (l *Loop) OwnUsage() types.Usage {
	l.usageMu.Lock()
	defer l.usageMu.Unlock()
	own := types.Usage{
		PromptIncludesCache:        l.State.TotalTokens.PromptIncludesCache,
		PromptTokens:               l.State.TotalTokens.PromptTokens - l.State.SubAgentTokens.PromptTokens,
		CompletionTokens:           l.State.TotalTokens.CompletionTokens - l.State.SubAgentTokens.CompletionTokens,
		TotalTokens:                l.State.TotalTokens.TotalTokens - l.State.SubAgentTokens.TotalTokens,
		CachedPromptTokens:         l.State.TotalTokens.CachedPromptTokens - l.State.SubAgentTokens.CachedPromptTokens,
		CacheInclusivePromptTokens: l.State.TotalTokens.InclusivePromptTokens() - l.State.SubAgentTokens.InclusivePromptTokens(),
	}
	if own.PromptTokens < 0 {
		own.PromptTokens = 0
	}
	if own.CompletionTokens < 0 {
		own.CompletionTokens = 0
	}
	if own.TotalTokens < 0 {
		own.TotalTokens = 0
	}
	if own.CachedPromptTokens < 0 {
		own.CachedPromptTokens = 0
	}
	if own.CacheInclusivePromptTokens < 0 {
		own.CacheInclusivePromptTokens = 0
	}
	return own
}

// compactMessagesIsolated runs context compaction against an isolated
// LoopState view so overflow recovery triggered from inside LLM.Call —
// and the pipeline's compaction drains — never mutate the loop's live
// message state (single-writer invariant, review finding B6). The
// runMiddleware loop owns l.State.Messages and adopts the returned
// slice at its defined compaction point. Compaction bookkeeping
// (budget adaptation, ineffective-compaction counters, persistence
// rebasing via OnMessagesReplaced) is preserved across the isolation.
func (l *Loop) compactMessagesIsolated(ctx context.Context, messages []types.Message, threshold float64) []types.Message {
	saved := l.State
	isolated := saved
	isolated.Messages = messages
	l.State = isolated
	defer func() {
		adopted := l.State
		adopted.Messages = saved.Messages // caller owns the slice; it adopts the return value
		l.State = adopted
	}()
	l.compactContext(ctx, threshold)
	return l.State.Messages
}

// llmCompact satisfies the llm.Compactor interface. It runs compaction
// against an isolated state view and returns the compacted slice; it
// never writes l.State.Messages directly (B6).
func (l *Loop) llmCompact(ctx context.Context, messages []types.Message, threshold float64) []types.Message {
	// The provider's overflow verdict caused this pass — yaah's own token
	// bookkeeping did not (and may disagree, since the preserve tail can
	// clamp above a small window). Mark it so compactContext books the
	// pass as "overflow" instead of "threshold": an overflow-shaped
	// fallback must trim (the retry loop needs the message list to
	// shrink), while a threshold-shaped fits-the-tail pass books as
	// skipped (yaah-pcd2) and leaves the history verbatim.
	l.State.CompactionForcedByOverflow = true
	out := l.compactMessagesIsolated(ctx, messages, threshold)
	l.State.CompactionForcedByOverflow = false
	return out
}

// llmTrim reduces context deterministically by removing the oldest
// messages. It is used as a fallback when the LLM returns an empty
// stream, indicating the context is too large even for summarization.
// Like llmCompact it runs against an isolated state view (B6).
func (l *Loop) llmTrim(ctx context.Context, messages []types.Message) []types.Message {
	saved := l.State
	isolated := saved
	isolated.Messages = messages
	l.State = isolated
	defer func() {
		adopted := l.State
		adopted.Messages = saved.Messages
		l.State = adopted
	}()
	l.trimContext()
	return l.State.Messages
}
