package yaah

// compact_cmd.go implements the interactive :compact command and role
// hot-reload. The :compact command delegates to agent.Loop.ForceCompact,
// sharing the same cooldowns, adaptive budgets, chunked fallback, and
// events as the in-loop compactor.

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/runner"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/compactiontext"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/types"
)

// compactTimeout caps how long the :compact command waits for the
// compaction provider to respond. Prevents an unresponsive provider
// from blocking the interactive session indefinitely.
const compactTimeout = 5 * time.Minute

// estimateTokens approximates the token cost of a message slice using
// the same formula as agent.messageTokens: chars/4 for content,
// reasoning content, and tool-call arguments.
func estimateTokens(msgs []types.Message) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Content)/4 + len(m.ReasoningContent)/4
		for _, tc := range m.ToolCalls {
			n += len(tc.Function.Arguments)/4 + len(tc.Function.Name)/4
		}
	}
	return n
}

// compactContext runs the unified compaction path via a minimal agent.Loop.
// It constructs a loop with the session's provider and messages, then calls
// loop.ForceCompact() so compaction always runs (ForceCompact bypasses
// cooldowns and threshold guards for the explicit user request).
func (s *agentSession) compactContext() {
	s.mu.RLock()
	ch := s.ctrlCh
	s.mu.RUnlock()

	msg := func(text string) {
		if ch != nil {
			select {
			case ch <- &control.Status{Text: text}:
			default:
			}
		} else {
			fmt.Fprintf(os.Stderr, "  %s\n", DimErr(text))
		}
	}

	// Snapshot s.messages under the read lock: prompt runs swap the
	// slice under the write lock while this method runs.
	s.mu.RLock()
	msgs := s.messages
	s.mu.RUnlock()

	if len(msgs) <= 4 {
		msg("context is already small enough")
		return
	}

	window := s.cfg.Agent.Default.ContextWindow
	if window <= 0 {
		window = 1048576
	}

	estTokens := estimateTokens(msgs)

	msg(fmt.Sprintf("context: %d/%d tokens (%d%%) — compacting...", estTokens, window, estTokens*100/window))

	// Raise the surface's Compacting indicator for the whole pass and
	// restore it on every exit path below. ForceCompact's View-less loop
	// emits no surface events, so without this the only signal is the
	// ephemeral stats line above, which clears after a few seconds while
	// the provider call keeps running (yaah-uite).
	//
	// Bounded delivery, not the instant-drop default the one-shot notices
	// here use: start/finish is a stateful pair, and a silently dropped
	// finish would strand the gauge (Robin, yaah-uite). The TUI guards the
	// restore on its own state so a dropped start cannot pop an unrelated
	// overlay either.
	if ch != nil {
		sendCtrlMsg(ch, nil, &control.CompactionActivity{Active: true}, tuiSendTimeout)
		defer func() {
			// A finish that cannot deliver strands the gauge, so give a
			// transiently stalled control loop a second bounded window
			// before giving up (Robin round 2, yaah-uite). Two windows
			// cover a stall longer than any single send's bound; a loop
			// stalled past both is a dead UI, not a transient.
			if !sendCtrlMsg(ch, nil, &control.CompactionActivity{Active: false}, tuiSendTimeout) {
				sendCtrlMsg(ch, nil, &control.CompactionActivity{Active: false}, tuiSendTimeout)
			}
		}()
	}

	compactProvider, compactModel, fallbackProvider, fallbackModel, fallbackProviderName := s.auxProviders()

	b := s.loopBuilder(s.provider, s.modelName, compactProvider, compactModel, fallbackProvider, fallbackModel, fallbackProviderName)

	otelEnabled := s.cfg.Observability.Otel.Enabled
	loop := b.Build(agent.LoopBuildOptions{
		OtelEnabled: &otelEnabled,
		OtelVerbose: s.cfg.Observability.Otel.Verbose,
	})

	// ForceCompact bypasses cooldowns and threshold guards so the
	// user's explicit :compact request always runs. Use a finite
	// timeout so an unresponsive provider doesn't block indefinitely.
	ctx, cancel := context.WithTimeout(context.Background(), compactTimeout)
	defer cancel()
	res := loop.ForceCompact(ctx, 0.0)

	s.mu.Lock()
	s.messages = loop.State.Messages
	s.previousSummary = loop.State.PreviousSummary
	compacted := s.messages
	s.mu.Unlock()

	newEstimate := estimateTokens(compacted)

	if ch != nil {
		select {
		case ch <- &control.ContextInfo{
			Tokens:                    newEstimate,
			Window:                    window,
			LastPromptTokensInclusive: newEstimate,
		}:
		default:
		}
	}

	if res.Method == "" {
		// No pass ran (guards skipped it: too few messages, or the loop
		// already compacted this turn). Say so once.
		msg("no messages were compacted (context too small or compaction ineffective)")
		return
	}
	if res.Method == "skipped" {
		// The pass ran but the whole conversation fit the preserved tail:
		// nothing was summarized and history is unchanged. Rendering the
		// summary path here would claim "summarization failed", which the
		// pass did not.
		msg("nothing to compact — the conversation fits the preserved tail")
		return
	}

	// Render the outcome in the conversation stream (yaah-v378.5): the
	// user should be able to read what just replaced their context — or,
	// when the pass produced nothing, honestly why not. The summary is
	// display-only — it already lives in the system message. The card
	// keeps its trimmed shape for the TUI/web surfaces; the note rides
	// only the REPL stderr line below (yaah-qar8).
	if ch != nil {
		select {
		case ch <- &control.CompactionSummary{
			Summary: res.Summary,
			Method:  res.Method,
		}:
		default:
		}
		return
	}
	renderCompactOutcome(os.Stderr, res)
}

// renderCompactOutcome writes the manual pass's honest done-line and, when
// the pass produced one, the summary as the readable record of what
// replaced the context. The line selection follows the shared event
// ladder (agent.CompactionDoneEvent.HonestDoneLine, yaah-2q0c): when the
// pass produced no summary but carried a note, the note IS the line — no
// header, no suffix; the old compound line re-spelled the ladder's
// decision locally and drifted (yaah-qar8). OldMsgCount is not plumbed
// because every pass that reaches this block compacted at least one
// message — an empty oldMsgs books "skipped" (returned above) and a no-op
// trim still carries its note — so Summary/IneffectiveNote alone decide
// the fork, and every printed string is the shared leaf's.
func renderCompactOutcome(w io.Writer, res agent.CompactionResult) {
	block := (&control.CompactionSummary{Summary: res.Summary, Method: res.Method}).Header()
	switch {
	case res.Summary != "":
		fmt.Fprintf(w, "  %s\n  summary:\n%s\n", block, compactiontext.After(res.Summary, res.IneffectiveNote))
	case res.IneffectiveNote != "":
		fmt.Fprintf(w, "  %s\n", res.IneffectiveNote)
	default:
		fmt.Fprintf(w, "  %s%s\n", block, control.NoSummaryNote)
	}
}

// ReloadRoles is the exported seam the ACP /roles command drives; the
// REPL and TUI call reloadRoles directly.
func (s *agentSession) ReloadRoles() { s.reloadRoles() }

// reloadRoles hot-reloads the role registry from the session's role
// search paths (REPL /roles and /reload-roles). Dispatch surfaces read
// the live registry, so new sub-agent dispatches pick up the changes
// immediately — but the session's own persona does not: it was resolved
// once at construction (engine.ResolveSessionPersonaFor) and nothing re-resolves
// it mid-session. Persona changes therefore apply to NEW sessions only;
// the reload output reports the refreshed persona view and that rule so
// the user can see what the next session will pick up.
func (s *agentSession) reloadRoles() {
	s.mu.RLock()
	ch := s.ctrlCh
	s.mu.RUnlock()

	msg := func(text string) {
		if ch != nil {
			select {
			case ch <- &control.Status{Text: text}:
			default:
			}
		} else {
			fmt.Fprintf(os.Stderr, "  %s\n", DimErr(text))
		}
	}

	opts := subagent.ReloadDefaultRolesOptions{
		BuiltinFiles: runner.BuiltinRoleFiles(),
		// The process-wide registry is the union of every session's
		// contributions (see rebuildDefaultRoleRegistry): reloading from
		// this session's paths alone would evict the rest, so /reload-roles
		// rebuilds from the same union the other reload paths use.
		SearchDirs: roleDirsUnion(),
	}
	if err := subagent.ReloadDefaultRoles(opts); err != nil {
		msg(fmt.Sprintf("role reload failed: %v", err))
		return
	}

	reg := subagent.DefaultRegistry()
	roles := reg.Names()
	msg(fmt.Sprintf("reloaded %d roles (%d built-in + %d search dirs)", len(roles), len(opts.BuiltinFiles), len(opts.SearchDirs)))

	personas := make([]string, 0, 8)
	for _, p := range subagent.Personas() {
		personas = append(personas, p.Name)
	}
	msg(fmt.Sprintf("personas: %s — persona changes apply to new sessions; this session keeps its persona", strings.Join(personas, ", ")))
}
