package engine

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/mcp"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// backgroundJobDrainTimeout bounds how long close() waits for cancelled
// background sub-agents to finish before destroying the session sandbox
// anyway. Generous: cancellation propagates through the tool call in
// flight, and the alternative is racing a live sub-agent with backend
// teardown. A session whose drainTimeout field is set uses that instead
// — the test seam, session-owned per the no-globals convention.
const backgroundJobDrainTimeout = 30 * time.Second

// backgroundProcessCloseTimeout bounds how long the teardown gives background
// processes to exit after being asked to terminate, before they are hard-killed
// (process.Manager.Close adds a short bounded settle on top). A session whose
// procCloseTimeout field is set uses that instead — the test seam,
// session-owned per the no-globals convention.
const backgroundProcessCloseTimeout = 5 * time.Second

// WorkspaceSandboxDestroyTimeout bounds the sandbox teardown in close() so
// a wedged containerd daemon cannot hang session shutdown.
const WorkspaceSandboxDestroyTimeout = 30 * time.Second

// close is the single teardown every exit path funnels through: the driver's
// deferred close, the MCP/HTTP serve shutdown, the ACP session lifecycle, and
// the termination-signal funnel CloseOnInterrupt installs. The body runs at
// most once (shutdownOnce) so a second caller — a signal racing the deferred
// close — cannot tear down channels twice or write the session row against a
// store the first close already shut; the row write is additionally
// idempotent at the store (memory.DB.EndSession is monotonic).
func (s *AgentSession) close() {
	// closed is re-stored on every call: a wake goroutine spawned just before
	// the first close must observe it even when this call is the second.
	s.closed.Store(true)
	s.shutdownOnce.Do(s.shutdown)
}

// shutdown is the teardown body; callers must go through close.
func (s *AgentSession) shutdown() {
	ctx := context.Background()
	// The session row is written FIRST, before anything in this function can
	// block. Teardown is bounded but not short — three drains of up to 30s
	// each, plus the background-process close (5s of grace and a 2s settle:
	// backgroundProcessCloseTimeout) — and the termination-signal funnel races
	// it, so a row written at
	// the end is a row that a second Ctrl-C, a terminal close or a hang can
	// turn back into ended_at = 0 (the reported bug shape). Ended_at, the
	// usage attribution and the evidence `yaah sessions list` and a resume
	// read are durable from the first moment of teardown; later usage flushes
	// keep updating the same row monotonically, which is why one early write
	// is enough.
	if s.db != nil {
		if err := EndSessionRow(s.db, s.sessionID, time.Now().Unix(), s.totalUsage, s.subUsage); err != nil {
			slog.Warn("session left unclosed in the store", "session", s.sessionID, "err", err)
		}
	}
	// Signal wake delivery that the session is going away before anything
	// blocks in teardown. A watch poller may be mid-delivery on followupCh;
	// closeCh is what unblocks that send, and wakeCancel stops a turn that
	// already started, even before it publishes runCancel.
	s.closeOnce.Do(func() {
		if s.closeCh != nil {
			close(s.closeCh)
		}
	})
	if s.wakeCancel != nil {
		s.wakeCancel()
	}
	// Stop the watch pollers before the follow-up channel and workspace go
	// away: a still-armed command or file predicate would otherwise touch a
	// destroyed sandbox.
	if s.wakeMgr != nil {
		s.wakeMgr.Close()
	}
	// A watch can start its own turn. Cancel it (once it has published its
	// cancel func) and join the run gate — bounded — before the workspace
	// substrate below is destroyed: a wake mid-Exec must not still hold the
	// sandbox its owner is tearing down. The join waits out the unwind of
	// whatever the cancel reached. It does not stop a RunPrompt that is
	// still queued on the gate: nothing cancels that caller's context, and
	// RunPrompt does not check s.closed, so one can take the gate after the
	// join samples it (yaah-l025).
	s.mu.RLock()
	cancelRun := s.runCancel
	s.mu.RUnlock()
	if cancelRun != nil {
		// Teardown is not a user stop: the plain-canceled cause keeps
		// this run out of the interrupted classification.
		cancelRun(context.Canceled)
	}
	joined := s.waitForRunGate(backgroundJobDrainTimeout)
	if !joined {
		slog.Warn("a wake-initiated turn is still running; continuing session teardown", "after", backgroundJobDrainTimeout)
	}
	// Close the hook emitter only after the manager and the run gate are
	// quiescent. If the gate timed out, a late wait_for can still emit; the
	// emitter is deliberately left open (the process exit reaps it) rather
	// than re-opened after Close.
	if joined && s.wakeHooks != nil {
		s.wakeHooks.Close()
	}
	// The supervise tool (yaah-fy28) releases the rules engine's routing BEFORE
	// the rules service closes. An armed batch is that service pointed at a batch
	// no call will ever tick again, so its remaining firings would queue and then
	// drop past the batch's queue cap instead of being delivered. Releasing first
	// puts the service back on direct delivery for the firings its own Close still
	// makes — the same reason a tick reporting Done releases it mid-session. The
	// tool refuses later calls once closed, so a wake turn racing teardown cannot
	// re-arm it.
	//
	// The ordering is pinned by TestSessionTeardownReleasesSuperviseBeforeRulesClose
	// (session_supervise_teardown_test.go): it runs this teardown with a registry
	// holding an armed tool and a rules service that records its Close, so moving
	// this block after the Close below, or losing either type-switch branch, fails.
	if s.toolReg != nil {
		// A type switch, not a checked assertion: the assertion form cannot tell
		// "no supervise tool in this session" (nil — policy none, or the degraded
		// no-snapshot-source path) from "the name is registered behind something
		// else" (a wrapper, a rename), and silently skipping Close in the second
		// case would leave the arbiter armed into shutdown (review L3-r2).
		switch st := s.toolReg.Get("supervise").(type) {
		case nil:
			// Not registered — nothing to close.
		case *tools.SuperviseTool:
			st.Close()
		default:
			slog.Warn("session teardown: the supervise registry entry has an unexpected type; its Close was skipped", "type", fmt.Sprintf("%T", st))
		}
	}
	// The headless supervision loop (yaah-0nbb) is armed as the SAME arbiter:
	// while it runs, the rules engine's firings queue into its batch instead of
	// being delivered. Stop and JOIN it here — before the service closes below
	// and at the same point as the supervise tool's release, for the same
	// reason: a loop still armed into Close would swallow the drain's last
	// firings. Stop also releases the arbiter, so the service's own Close sees
	// direct delivery.
	if s.headless != nil {
		s.headless.Close()
	}
	// The advisory rules service drains INTO the registry below: stop it
	// first and join its drain goroutine, so no delivery is mid-flight
	// when the registry entries it addresses start going away.
	if s.supervisor != nil {
		s.supervisor.Close()
	}
	// The reaper closes unconditionally (yaah-95ri.6): it runs whether or
	// not the supervisor engine is enabled, so nesting its shutdown under
	// the supervisor guard leaked the goroutine on engine-less sessions.
	if s.reaper != nil {
		s.reaper.Close()
	}
	// Role hot-reload watcher (W6): stop the scan loop and join it,
	// before the background-jobs drain. The ordering is deliberate and
	// harmless where it overlaps: the registry swap is atomic, dispatch
	// resolves the role profile at dispatch time (so a reload landing
	// while jobs drain cannot change what an in-flight dispatch sees),
	// and closing first guarantees that no swap happens once teardown has
	// started mutating the session's other resources.
	if s.roleWatcher != nil {
		s.roleWatcher.Close()
	}
	// The root's registry entry goes before its channel closes: the
	// registry sends under its lock, so an unregister that returns
	// guarantees no later send — and a send on a closed channel panics.
	if s.rootScopeID != "" && s.runs != nil {
		s.runs.Unregister(s.rootScopeID)
	}
	if s.steerCh != nil {
		close(s.steerCh)
	}
	// Cancel any still-running background sub-agents, unblock their result
	// deliveries, and WAIT (bounded) for their goroutines to finish: a job
	// mid-Exec through the sandbox workspace must not still be running
	// when the session sandbox is destroyed below. Close() alone only
	// cancels — it never joins — which is a use-after-destroy race, not a
	// quiesced teardown.
	drainTimeout := s.drainTimeout
	if drainTimeout == 0 {
		drainTimeout = backgroundJobDrainTimeout
	}
	drained := true
	if s.backgroundJobs != nil {
		if !s.backgroundJobs.CloseAndWait(drainTimeout) {
			drained = false
			slog.Warn("background sub-agent(s) still finishing; continuing session teardown", "after", drainTimeout)
		}
	}
	// Background processes (yaah-i1c1) stop here. After the drain: a run or
	// a sub-agent are the only things that start one, and both are quiesced
	// by now, so the set cannot grow past this point — the manager refuses
	// new starts. Before the workspace sandbox is destroyed below, so
	// nothing keeps writing into a workspace that is being torn down.
	if s.procMgr != nil {
		procCloseTimeout := s.procCloseTimeout
		if procCloseTimeout == 0 {
			procCloseTimeout = backgroundProcessCloseTimeout
		}
		procCtx, cancelProcClose := context.WithTimeout(ctx, procCloseTimeout)
		report := s.procMgr.Close(procCtx)
		cancelProcClose()
		if len(report.Unconfirmed) > 0 {
			slog.Warn("background process(es) could not be confirmed stopped", "count", len(report.Unconfirmed), "processes", strings.Join(report.Unconfirmed, ", "))
		}
	}
	// The egress broker stops AFTER the drain, not before: Stop() waits for its
	// accepted connections, and a background jailed sub-agent can still be
	// mid-tunnel through it — stopping first would both block shutdown and pull
	// the broker out from under a job that has not been cancelled yet.
	if s.egressBroker != nil {
		s.egressBroker.Stop()
	}
	// PruneTerminal on close (adoption plan R2): merged and discarded
	// children accumulate over a long session; their trace records
	// survive either way, so the in-memory registry shrinks here.
	// Runs AFTER the background-jobs drain — the jobs share this
	// manager, and the registry must not mutate under their forks and
	// checkpoints. The warn-only orphans are untouchable by it —
	// recovery detached their sandboxes, and pruning never destroys
	// anything.
	if s.scopes != nil {
		s.scopes.PruneTerminal()
	}
	// followupCh stays open permanently: a finishing job and a wake digest
	// both race teardown with a send, and closeCh (closed above) is the
	// signal that unblocks them. Closing the channel would make that race a
	// panic for no benefit — the channel is freed with the session.
	// Destroy the isolated workspace sandbox only after the sub-agents are
	// cancelled and can no longer dispatch tools into it. Bounded, so a
	// wedged daemon cannot hang close(); a teardown failure warns rather
	// than aborts close() — the rest of the session still needs tearing
	// down, and the warning names the container that may still be running.
	if s.sessionSandbox != nil {
		destroyCtx, cancelDestroy := context.WithTimeout(ctx, WorkspaceSandboxDestroyTimeout)
		defer cancelDestroy()
		if err := s.sessionSandbox.Destroy(destroyCtx); err != nil {
			slog.Warn("workspace sandbox teardown failed", "err", err)
		}
	}
	// Goatherd infrastructure (plan 07, H2): a clean exit closes the trace
	// store and its bus — store first, then the bus — instead of leaving
	// both to whatever the process exit does to them. Warn-only, like the
	// rest of this path. Gated on the drain: a background job that
	// outlived CloseAndWait shares this store, and closing it under a
	// live writer turns the job's final writes into corruption-shaped
	// failures — worse than an unclosed store the process exit reaps, so
	// the infrastructure stays open with a warning instead.
	if s.traceStore != nil || s.traceBus != nil {
		if !drained {
			slog.Warn("goatherd trace store left open — a background job outlived the drain and still writes it")
		} else {
			CloseGoatherdInfrastructure(pipeline.TraceSinkOf(s.traceStore), s.traceBus)
			s.traceStore, s.traceBus = nil, nil
		}
	}
	// The row write above already made the exit durable; the view is told
	// here only so a live consumer clears its status line.
	s.mu.RLock()
	ch := s.ctrlCh
	s.mu.RUnlock()
	if ch != nil {
		// Non-blocking, per sendCtrlLocked's contract: a full or abandoned
		// control channel must never block teardown.
		select {
		case ch <- &control.Done{}:
		default:
		}
	}
	if s.otelShutdown != nil {
		s.otelShutdown(ctx)
	}
	if s.db != nil {
		// Memory hygiene (docs/compaction-as-sleep.md §8): run the age-based
		// staleness sweep. Sessions are resumable, so session-scoped atoms
		// are intentionally NOT pruned here — only old, never-accessed
		// compaction atoms go, whatever scope they carry.
		pruneMemoryAtClose(s.db)
		s.db.Close()
	}
	for _, c := range s.mcpClients {
		c.Close()
	}
}

func (s *AgentSession) Close() { s.close() }

// interruptExitCode is the conventional exit status for a process terminated
// by an interrupt (128 + SIGINT).
const interruptExitCode = 130

// CloseOnInterrupt funnels the process's termination signals through close(),
// and exits when one arrives.
//
// The drivers' `defer sess.close()` only runs when the driver returns. A
// signal — SIGINT in a cooked terminal (the REPL, a one-shot prompt),
// SIGTERM, or the console event Windows sends when a terminal window is
// closed — terminates the process where it stands, so the deferred close
// never runs and the session row keeps ended_at = 0 while the last prompt's
// session.end hook and updated_at are already on disk: a finished session
// listed as still open (yaah-cqxg). The funnels already present in serve and
// web are the same idea one layer up; this is the session-level one the
// interactive drivers need because they hold no signal context of their own.
//
// Idempotent and side-effect-free until a signal arrives. The returned stop
// uninstalls the handler (the drivers defer it so a normal return does not
// leave a goroutine armed at a session that is already closed).
func (s *AgentSession) CloseOnInterrupt() (stop func()) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	go handleTerminationSignal(sigs, s.close, os.Exit)
	return func() {
		signal.Stop(sigs)
		close(sigs)
	}
}

// handleTerminationSignal is the body of the termination funnel, extracted so
// a test can drive it with a channel instead of a real process signal. On the
// first signal it closes the session (making ended_at, usage and the
// transcript durable) and only then exits; a channel closed without a signal
// — the driver's stop — returns with nothing closed and no exit.
//
// Closing is not instant (the teardown drains bounded background work, up to a
// minute), so the first signal says what it is waiting for and a second signal
// exits immediately: signals must stay an escape hatch. The row write is the
// first thing teardown does, which is what keeps the second-signal path from
// losing ended_at.
func handleTerminationSignal(sigs <-chan os.Signal, closeFn func(), exitFn func(int)) {
	if _, ok := <-sigs; !ok {
		return
	}
	fmt.Fprintf(os.Stderr, "\ninterrupt: closing the session, this can take up to about a minute and a half; press Ctrl-C again to exit immediately\n")
	go func() {
		if _, ok := <-sigs; ok {
			exitFn(interruptExitCode)
		}
	}()
	closeFn()
	exitFn(interruptExitCode)
}

// Compact attempts :compact under the session's run gate. It refuses rather
// than blocking when a prompt run holds the gate, so synchronous frontends
// (web, ACP) never hang behind an in-flight turn. It reports whether
// compaction actually started.
func (s *AgentSession) Compact() bool {
	if !s.runMu.TryLock() {
		s.sendCtrl(&control.Status{Text: "cannot compact while a turn is running"})
		return false
	}
	defer s.runMu.Unlock()
	s.CompactContext()
	return true
}

// serialize runs fn while holding the session's run gate. Every operation
// that reads a snapshot of the transcript and writes it back — prompt runs
// (including headless ACP prompts) — must go through here: the loop
// builders snapshot s.messages/s.msgIdx at start and swap them back at the
// end, so interleaved work would each branch from a stale transcript and
// persist onto the same message indices. Compaction shares the same gate
// through Compact's TryLock.
func (s *AgentSession) serialize(fn func()) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	fn()
}

// flushUsage persists the session's running usage counters to state.db
// without ending the session. Caller must hold s.mu.
func (s *AgentSession) flushUsage() {
	s.flushUsageValues(
		s.totalUsage.PromptTokens, s.totalUsage.CompletionTokens,
		s.totalUsage.CachedPromptTokens, s.totalUsage.ReasoningTokens(),
		s.subUsage.PromptTokens, s.subUsage.CompletionTokens,
		PersistedInclusivePromptTokens(s.totalUsage), PersistedInclusivePromptTokens(s.subUsage),
		s.subUsage.CachedPromptTokens)
}

// seedRestoredUsage resumes the session's usage accounting from the persisted
// running totals: the visible counters and the flush baselines both restart
// where the prior process left off. Seeding the flush baselines matters as
// much as seeding the counters — flushUsageValues refuses to shrink a flushed
// total, and with zero baselines the guard would happily let the first flush
// of a resumed session overwrite the persisted totals with smaller values.
// Legacy rows have no persisted inclusive prompt shape; a zero-cache row's
// inclusive total is exactly its prompt tokens (both provider shapes agree
// when nothing was cached), while a row with cache reads stays -1 (unknown)
// rather than guessing OpenAI or Anthropic semantics.
func (s *AgentSession) seedRestoredUsage(u RestoredUsage) {
	tokensInInclusive := RestoredInclusivePromptTokens(u.TokensIn, u.TokensCached, u.TokensInInclusive)
	subTokensInInclusive := RestoredInclusivePromptTokens(u.SubTokensIn, u.SubTokensCached, u.SubTokensInInclusive)
	s.totalUsage = types.Usage{
		PromptTokens:               u.TokensIn,
		CompletionTokens:           u.TokensOut,
		CachedPromptTokens:         u.TokensCached,
		TotalTokens:                u.TokensIn + u.TokensOut,
		CacheInclusivePromptTokens: tokensInInclusive,
	}
	s.totalUsage.AddReasoningTokens(u.TokensReasoning)
	s.subUsage = types.Usage{
		PromptTokens:               u.SubTokensIn,
		CompletionTokens:           u.SubTokensOut,
		TotalTokens:                u.SubTokensIn + u.SubTokensOut,
		CachedPromptTokens:         u.SubTokensCached,
		CacheInclusivePromptTokens: subTokensInInclusive,
	}
	s.flushIn, s.flushOut, s.flushCached = u.TokensIn, u.TokensOut, u.TokensCached
	s.flushReasoning = u.TokensReasoning
	s.flushSubIn, s.flushSubOut = u.SubTokensIn, u.SubTokensOut
	s.flushInInclusive, s.flushSubInInclusive, s.flushSubCached = tokensInInclusive, subTokensInInclusive, u.SubTokensCached
}

// flushUsageValues writes the given usage counters to the session's
// row without ending the session. Caller must hold s.mu. Values may be
// computed (not read from the session's live totals) so the per-call
// hook can flush without clobbering concurrent background attribution.
// The flush is monotonic — only values that advance every counter past
// the last write are written; a stale or out-of-order snapshot (the
// OnSubUsage path fires after the fold already flushed, and concurrent
// tool goroutines can deliver snapshots late) is skipped rather than
// allowed to shrink the row. A failed flush is logged, not fatal:
// usage accounting must never take down a session.
func (s *AgentSession) flushUsageValues(tokensIn, tokensOut, tokensCached, tokensReasoning, subTokensIn, subTokensOut, tokensInInclusive, subTokensInInclusive, subTokensCached int) {
	if s.db == nil {
		return
	}
	if tokensIn < s.flushIn || tokensOut < s.flushOut || tokensCached < s.flushCached ||
		tokensReasoning < s.flushReasoning ||
		subTokensIn < s.flushSubIn || subTokensOut < s.flushSubOut ||
		tokensInInclusive < s.flushInInclusive || subTokensInInclusive < s.flushSubInInclusive ||
		subTokensCached < s.flushSubCached {
		return
	}
	s.flushIn, s.flushOut, s.flushCached = tokensIn, tokensOut, tokensCached
	s.flushReasoning = tokensReasoning
	s.flushSubIn, s.flushSubOut = subTokensIn, subTokensOut
	s.flushInInclusive, s.flushSubInInclusive, s.flushSubCached = tokensInInclusive, subTokensInInclusive, subTokensCached
	err := s.db.UpdateSessionUsage(s.sessionID, tokensIn, tokensOut, tokensCached, tokensReasoning, subTokensIn, subTokensOut, tokensInInclusive, subTokensInInclusive, subTokensCached)
	if err != nil {
		slog.Warn("session: usage flush failed", "err", err)
	}
}

// ToolReg returns the session's tool registry.
func (s *AgentSession) ToolReg() *tools.Registry { return s.toolReg }

// AgentSessionID returns the id of the underlying persisted
// conversation (the memory-DB session row). The ACP server exposes it
// as the ACP session id so a later session/load in a fresh process
// names the same conversation.
func (s *AgentSession) AgentSessionID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sessionID
}

// History returns a copy of the session's live conversation, used by
// the ACP server to replay the conversation on session/load. A copy:
// the loop mutates the backing slice during runs while the caller
// streams it after releasing the server lock.
func (s *AgentSession) History() []types.Message {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]types.Message, len(s.messages))
	copy(out, s.messages)
	return out
}

// DisplayHistory returns the session's scrollback as a resume should SHOW it:
// the pre-rollover generations the compaction archive kept, oldest first,
// followed by the live conversation history.
//
// This is deliberately NOT History(), which stays the model's context (and
// ACP's session/load replay): compaction is supposed to evict the pre-rollover
// messages from the prompt, and a resumed run must see exactly what an
// in-process rollover would have left it. Only the display wants them back.
//
// Cards land at their true positions with no extra work, because the archive
// stores the ROWS the rollover dropped — including the system carrier row that
// each accepted compaction installs. The TUI projection already renders a
// continuation notice / trim marker as a compaction card, so replaying the
// rows in order reproduces the live transcript: pre-rollover messages, card,
// preserved tail, next card, ... The newest rollover's card needs no archive
// row at all: it is the first system row of the live history (persisted in
// the baseline, or re-injected by restoreSession for a trim-marker rollover),
// which is why this function must NOT prepend a boundary carrier of its own —
// doing so would render that card twice.
//
// An empty archive (a session that never rolled over, one compacted before
// this table existed, or persistence disabled) returns exactly History().
func (s *AgentSession) DisplayHistory() []types.Message {
	current := s.History()
	s.mu.RLock()
	db, sessionID := s.db, s.sessionID
	s.mu.RUnlock()
	if db == nil || sessionID == "" {
		return current
	}
	rows, err := db.GetTranscriptArchive(sessionID)
	if err != nil {
		// Display-only: a store that will not answer degrades to the
		// post-rollover transcript rather than failing the resume.
		slog.Warn("session: read compaction archive failed", "err", err)
		return current
	}
	if len(rows) == 0 {
		return current
	}
	// The same row→message projection a resume uses, so an archived row and
	// the live rows it precedes are shaped identically (synthetic tool
	// carriers stripped, tool outcomes parsed).
	archived := RestoreMessages(rows)
	out := make([]types.Message, 0, len(archived)+len(current))
	out = append(out, archived...)
	return append(out, current...)
}

func (s *AgentSession) ProviderName() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.providerName
}
func (s *AgentSession) ModelName() string          { s.mu.RLock(); defer s.mu.RUnlock(); return s.modelName }
func (s *AgentSession) MCPInfos() []mcp.ServerInfo { return s.mcpInfos }

// WorldStatus returns the derived workspace/dispatch-world posture. It is
// immutable after session construction, so no lock is needed.
func (s *AgentSession) WorldStatus() worldinfo.Status { return s.worldStatus }

// Model reports the provider and model the session currently runs on.
// The ACP server reads it to publish the model picker's current value;
// it is the pair SetModel last installed.
func (s *AgentSession) Model() (provider, model string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.providerName, s.modelName
}

// TurnBudgetExhausted reports whether the last Run ended because a
// request budget ran out — the soft tool-turn cap stripped tools before
// the model finished, or the hard iteration limit was reached. ACP maps
// it to stopReason max_turn_requests so the client can offer a continue.
func (s *AgentSession) TurnBudgetExhausted() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.turnBudgetExhausted
}

// LastFinishReason reports the provider's canonical finish reason for
// the last Run ("stop", "length", ...). ACP maps "length" to stopReason
// max_tokens so a truncated turn is not reported as a normal end.
func (s *AgentSession) LastFinishReason() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastFinishReason
}

// RunPrompt runs one prompt under a context the session owns: derived
// from the caller's, so the frontends' own cancels (the TUI's per-submit
// cancel, serve's signal context) compose with the session-held cancel
// that HaltCurrentRun can invoke — that is what supervisor halt on the
// root scope bridges to (adoption plan A3, gated by supervisor.halt_root).
// A prompt still queued on the run gate has no run for HaltCurrentRun to
// reach; only its caller's cancel can stop it before it starts
// (yaah-l2z1).
func (s *AgentSession) RunPrompt(ctx context.Context, prompt string) (string, bool, error) {
	return s.RunPromptWithParts(ctx, prompt, nil)
}

// RunPromptWithParts runs one turn whose user message carries multimodal
// parts (ACP image/audio prompt blocks). prompt stays the transcript text.
func (s *AgentSession) RunPromptWithParts(ctx context.Context, prompt string, parts []types.ContentPart) (string, bool, error) {
	var (
		response string
		streamed bool
		err      error
	)
	// Serialize prompts on this session. A second run that starts while one
	// is in flight would snapshot s.messages/msgIdx before the first run
	// commits its turn: the model would not see what the running turn did,
	// and both runs would write the same message indices. Queuing here makes
	// any stray concurrent submit start from the committed transcript.
	s.serialize(func() {
		response, streamed, err = s.runPromptLocked(ctx, prompt, parts)
	})
	return response, streamed, err
}

// beginRun derives the run context and publishes it as the session's
// in-flight run, which is what HaltCurrentRun cancels. The caller must
// hold the run gate and must call the returned release when the run ends.
func (s *AgentSession) beginRun(ctx context.Context) (context.Context, func()) {
	runCtx, cancel := context.WithCancelCause(ctx)
	s.mu.Lock()
	s.runCancel = cancel
	s.runCtx = runCtx
	s.runInFlight = true
	s.mu.Unlock()
	return runCtx, func() {
		s.mu.Lock()
		s.runCancel = nil
		s.runCtx = nil
		s.runInFlight = false
		s.mu.Unlock()
		// Release, not stop: a nil cause keeps this cleanup cancel out
		// of the halt classification.
		cancel(nil)
	}
}

// runPromptLocked runs one turn. The caller must hold the run gate (runMu).
func (s *AgentSession) runPromptLocked(ctx context.Context, prompt string, parts []types.ContentPart) (string, bool, error) {
	runCtx, release := s.beginRun(ctx)
	defer release()
	return s.runPrompt(runCtx, prompt, parts)
}

// Start completes session construction after the driver has installed its
// view and control surface. It rehydrates finished background jobs and
// re-arms persisted watches. Idempotent; every driver calls it once.
func (s *AgentSession) Start() {
	s.startOnce.Do(func() {
		// Announce a non-default persona once, at the point every driver
		// has installed its view (yaah-21uk.10). Before the wake check, so
		// sessions built without wake plumbing still announce.
		s.announcePersona()
		if s.closed.Load() {
			return
		}
		if s.backgroundJobs != nil {
			if err := s.backgroundJobs.Rehydrate(context.Background()); err != nil {
				slog.Warn("rehydrating background jobs failed", "err", err)
			}
		}
		if s.wakeMgr == nil {
			return
		}
		if err := s.wakeMgr.Rehydrate(context.Background()); err != nil {
			slog.Warn("re-arming watches failed", "err", err)
		}
	})
}

// IdleWakeTurnsEnabled reports whether the configured policy allows a watch
// to start a turn while the session is idle. A nil session config (tests,
// degenerate builds) defaults to enabled.
func (s *AgentSession) IdleWakeTurnsEnabled() bool {
	if s.cfg == nil {
		return true
	}
	return s.cfg.Agent.Default.IdleWakeTurnsEnabled()
}

// SetWakeTurnRequester installs the driver's idle-wake policy. The requester
// receives the model-facing digest text and the compact fired-predicate
// summary, and returns true when it started a turn for the digest, false when
// a turn already holds the gate (the session then queues the digest as a
// follow-up). A nil requester queues every wake.
func (s *AgentSession) SetWakeTurnRequester(fn func(text, summary string) bool) {
	s.mu.Lock()
	s.wakeTurnRequester = fn
	s.mu.Unlock()
}

// StartWakeTurn is the session-backed requester interactive drivers install.
// It claims the run gate without blocking and runs the wake prompt on its own
// goroutine, so the wake manager's delivery path never blocks on a turn.
// It reports false when a turn already holds the gate or the session is
// closing; the caller then queues the digest as a follow-up.
func (s *AgentSession) StartWakeTurn(text, summary string) bool {
	_ = summary // accepted for requester-seam parity; the turn prompt is the digest
	if s.closed.Load() {
		return false
	}
	if !s.runMu.TryLock() {
		return false
	}
	ctx := s.wakeCtx
	if ctx == nil {
		ctx = context.Background()
	}
	// Publish the run before it has a goroutine. The gate is already held
	// here, and a stop that lands before the goroutine is first scheduled
	// must still find a cancel to invoke — otherwise it would be a no-op and
	// the turn would run to completion against it (yaah-l2z1).
	runCtx, release := s.beginRun(ctx)
	go func() {
		defer s.runMu.Unlock()
		defer release()
		_, _, _ = s.runPrompt(runCtx, text, nil)
	}()
	return true
}

// deliverWake is the wake.Manager sink. It makes the wake visible to the
// view, then offers it to the driver's requester. If the driver declines (or
// none is installed), the digest is queued on the follow-up channel exactly
// like a completed background job's result, so a live turn drains it at its
// next boundary and a headless session delivers it with the next prompt.
func (s *AgentSession) deliverWake(text, summary string) {
	s.deliverWakeResult(text, summary)
}

// deliverWakeResult reports whether the wake was accepted. A closed session
// drops it, and a dropped completion must stay undelivered in durable job
// records so a later resume re-announces it (review finding M1).
func (s *AgentSession) deliverWakeResult(text, summary string) bool {
	if s.closed.Load() {
		return false
	}
	s.DispatchEvent(&agent.WakeEvent{Text: text, Summary: summary})
	s.mu.RLock()
	request := s.wakeTurnRequester
	s.mu.RUnlock()
	if request != nil && request(text, summary) {
		return true
	}
	s.queueWakeFollowup(text)
	return true
}

// waitForRunGate waits — bounded — until no turn holds the run gate. It
// acquires and immediately releases the gate; the caller only needs to know
// that the in-flight turn has finished.
func (s *AgentSession) waitForRunGate(timeout time.Duration) bool {
	// Poll TryLock instead of parking a goroutine in Lock: a timed-out close
	// must not leak a waiter that holds the session alive until a wedged
	// turn finally ends.
	deadline := time.Now().Add(timeout)
	for {
		if s.runMu.TryLock() {
			s.runMu.Unlock()
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// queueWakeFollowup blocks until the message is queued or the session
// closes. A wake is never silently dropped: a full channel delays delivery
// rather than losing it, and teardown unblocks the send through closeCh.
func (s *AgentSession) queueWakeFollowup(text string) {
	if s.followupCh == nil {
		return
	}
	if s.closeCh == nil {
		return
	}
	select {
	case s.followupCh <- text:
	case <-s.closeCh:
	}
}

// HaltCurrentRun cancels the currently running prompt, if one is
// running — the supervisor's root-halt bridge (adoption plan A3) and the
// TUI's stop path. It is the session's ctrl-C equivalent: the run
// unwinds, the frontends keep their own cancel paths, and a session with
// no active run is a no-op. The cancellation carries agent.ErrRunHalted
// so the loop classifies the run as a deliberate stop: the partial answer
// is sealed with an interrupted marker and no error dialog follows.
func (s *AgentSession) HaltCurrentRun() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runCancel != nil {
		s.runCancel(agent.ErrRunHalted)
	}
}

// EnqueueSteer queues user-typed mid-turn steering input and returns its
// session-unique id. A full queue leaves the message unqueued.
func (s *AgentSession) EnqueueSteer(text string) (string, bool) {
	s.queueMu.Lock()
	defer s.queueMu.Unlock()
	if s.steerQueue == nil {
		return "", false
	}
	entry, ok := s.steerQueue.Enqueue(text)
	return entry.ID, ok
}

// EnqueueFollowUp queues user-typed follow-up input and returns its id.
func (s *AgentSession) EnqueueFollowUp(text string) (string, bool) {
	s.queueMu.Lock()
	defer s.queueMu.Unlock()
	if s.followUpQueue == nil {
		return "", false
	}
	entry, ok := s.followUpQueue.Enqueue(text)
	return entry.ID, ok
}

// Steer queues a mid-turn steering message and reports whether it was
// enqueued. A full queue drops the message; the drop is surfaced to the
// operator as a control status, and the false return lets a driver that echoes
// the steer as pending input skip the echo (a dropped message must not render
// as permanently queued).
func (s *AgentSession) Steer(text string) bool {
	_, ok := s.EnqueueSteer(text)
	if !ok {
		s.sendCtrl(&control.Status{Text: "steer queue full"})
	}
	return ok
}

// FollowUp queues a follow-up and reports whether it was enqueued (see
// Steer for the false case).
func (s *AgentSession) FollowUp(text string) bool {
	_, ok := s.EnqueueFollowUp(text)
	if !ok {
		s.sendCtrl(&control.Status{Text: "follow-up queue full"})
	}
	return ok
}

// Unqueue removes a still-queued entry from either user queue. It is valid
// while idle; false means the id is unknown or the loop already ingested it.
func (s *AgentSession) Unqueue(id string) (promptqueue.Entry, bool) {
	entry, _, ok := s.UnqueueKind(id)
	return entry, ok
}

// UnqueueKind is Unqueue with the source queue's kind for the ACP result. The
// kind and removal are one critical section, so a concurrent move cannot make
// the result describe the wrong queue.
func (s *AgentSession) UnqueueKind(id string) (promptqueue.Entry, string, bool) {
	s.queueMu.Lock()
	defer s.queueMu.Unlock()
	if s.steerQueue != nil {
		if entry, ok := s.steerQueue.Remove(id); ok {
			return entry, "steer", true
		}
	}
	if s.followUpQueue != nil {
		if entry, ok := s.followUpQueue.Remove(id); ok {
			return entry, "followup", true
		}
	}
	return promptqueue.Entry{}, "", false
}

// MoveQueued moves a still-queued entry to kind ("steer" or "followup"),
// preserving its id. moved reports whether it moved; when it did not, queued
// says whether the entry is still waiting — a full target leaves it exactly
// where it was, and a caller must not mistake that for delivery.
//
// All producers take queueMu, so the capacity check cannot be invalidated by
// another enqueue; drains only free capacity. If a drain runs between Remove
// and Requeue it misses the entry, which the next drain takes from the
// target — the entry is never delivered twice or dropped.
func (s *AgentSession) MoveQueued(id, kind string) (promptqueue.Entry, bool, bool) {
	var target *promptqueue.Queue
	switch kind {
	case "steer":
		target = s.steerQueue
	case "followup":
		target = s.followUpQueue
	default:
		return promptqueue.Entry{}, false, false
	}
	s.queueMu.Lock()
	defer s.queueMu.Unlock()
	if target == nil {
		return promptqueue.Entry{}, false, false
	}
	// An entry already in the target is a no-op success, even when that
	// queue is full: nothing has to be added, and a refusal here would read
	// as delivery.
	if entry, ok := target.Get(id); ok {
		return entry, true, true
	}
	for _, source := range []*promptqueue.Queue{s.steerQueue, s.followUpQueue} {
		if source == nil || source == target {
			continue
		}
		entry, ok := source.Get(id)
		if !ok {
			continue
		}
		// Check capacity before removal so a full target leaves the source
		// untouched, and report the entry as still queued.
		if target.Len() >= target.Cap() {
			return promptqueue.Entry{}, false, true
		}
		if _, ok := source.Remove(id); !ok {
			continue
		}
		if !target.Requeue(entry) {
			// Producers are serialized by queueMu and the capacity check above,
			// so this is only a defensive rollback; removal freed source space.
			source.Requeue(entry)
			return promptqueue.Entry{}, false, true
		}
		return entry, true, true
	}
	return promptqueue.Entry{}, false, false
}

func (s *AgentSession) sendCtrl(msg control.Msg) {
	s.mu.RLock()
	s.sendCtrlLocked(msg)
	s.mu.RUnlock()
}

// sendCtrlLocked delivers a control message without taking s.mu; the caller
// must already hold it. A nil or full control channel never blocks a run.
func (s *AgentSession) sendCtrlLocked(msg control.Msg) {
	ch := s.ctrlCh
	if ch == nil {
		return
	}
	select {
	case ch <- msg:
	default:
	}
}

// PublishUsageLocked emits the session-cumulative usage split to the control
// channel so a view can render orchestrator and sub-agent spend separately.
// The caller must hold s.mu; it reads totalUsage and subUsage.
func (s *AgentSession) PublishUsageLocked() {
	s.publishUsageSnapshotLocked(s.totalUsage)
}

// PublishLiveUsageLocked emits a split for an in-flight run without mutating
// the session totals. base is the authoritative pre-run/background total,
// running is the loop's committed total, and pending is an in-flight stream
// snapshot not yet folded into running. The caller must hold s.mu.
func (s *AgentSession) PublishLiveUsageLocked(running, pending types.Usage) {
	total := types.Usage{
		PromptTokens:               s.totalUsage.PromptTokens + running.PromptTokens + pending.PromptTokens,
		CompletionTokens:           s.totalUsage.CompletionTokens + running.CompletionTokens + pending.CompletionTokens,
		TotalTokens:                s.totalUsage.TotalTokens + running.TotalTokens + pending.TotalTokens,
		CachedPromptTokens:         s.totalUsage.CachedPromptTokens + running.CachedPromptTokens + pending.CachedPromptTokens,
		PromptIncludesCache:        s.totalUsage.PromptIncludesCache || running.PromptIncludesCache || pending.PromptIncludesCache,
		CacheInclusivePromptTokens: SumInclusivePromptTokens(s.totalUsage, running, pending),
	}
	s.publishUsageSnapshotLocked(total)
}

func (s *AgentSession) publishUsageSnapshotLocked(total types.Usage) {
	agent := total
	agent.CacheInclusivePromptTokens = types.UnknownPromptTokensInclusive
	if total.CacheInclusivePromptTokens >= 0 && s.subUsage.CacheInclusivePromptTokens >= 0 {
		agent.CacheInclusivePromptTokens = total.InclusivePromptTokens() - s.subUsage.InclusivePromptTokens()
		if agent.CacheInclusivePromptTokens < 0 {
			agent.CacheInclusivePromptTokens = 0
		}
	}
	agent.PromptTokens -= s.subUsage.PromptTokens
	agent.CompletionTokens -= s.subUsage.CompletionTokens
	agent.CachedPromptTokens -= s.subUsage.CachedPromptTokens
	agent.TotalTokens -= s.subUsage.TotalTokens
	if agent.PromptTokens < 0 {
		agent.PromptTokens = 0
	}
	if agent.CompletionTokens < 0 {
		agent.CompletionTokens = 0
	}
	if agent.CachedPromptTokens < 0 {
		agent.CachedPromptTokens = 0
	}
	if agent.TotalTokens < 0 {
		agent.TotalTokens = 0
	}
	s.sendCtrlLocked(&control.UsageInfo{
		Agent: control.Usage{
			PromptTokens:          agent.PromptTokens,
			PromptTokensInclusive: agent.InclusivePromptTokens(),
			CompletionTokens:      agent.CompletionTokens,
			TotalTokens:           agent.TotalTokens,
			CachedTokens:          agent.CachedPromptTokens,
		},
		Sub: control.Usage{
			PromptTokens:          s.subUsage.PromptTokens,
			PromptTokensInclusive: s.subUsage.InclusivePromptTokens(),
			CompletionTokens:      s.subUsage.CompletionTokens,
			TotalTokens:           s.subUsage.TotalTokens,
			CachedTokens:          s.subUsage.CachedPromptTokens,
		},
	})
}

func (s *AgentSession) SetView(v agent.View) {
	s.events.SetView(v)
}

// DispatchEvent delivers a session-scoped event through the session's event
// buffer.
func (s *AgentSession) DispatchEvent(evt agent.Event) {
	s.events.Dispatch(evt)
}

// deliverPendingEvents replays buffered events through the session's event
// buffer.
func (s *AgentSession) deliverPendingEvents() {
	s.events.Deliver()
}

func (s *AgentSession) SetCtrlCh(ch chan<- control.Msg) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ctrlCh = ch

	// A resumed session seeds its usage from the persisted totals, but those
	// only reach the view when a UsageInfo message is emitted — and before a
	// run completes nothing emits one. Publish the current split now that a
	// control channel is attached, so the info pane shows restored usage
	// instead of zero until the first run. During a run, include committed and
	// streaming foreground work so reattachment cannot publish a stale split.
	if s.runInFlight && s.runningUsage != nil {
		s.PublishLiveUsageLocked(s.runningUsage(), s.pendingStreamUsage)
	} else {
		s.PublishUsageLocked()
	}

	if tt := s.toolReg.Get("todowrite"); tt != nil {
		if ttp, ok := tt.(*tools.TodoWriteTool); ok {
			ttp.OnWrite = func() {
				ch <- &control.Todos{Items: ttp.Store.List()}
			}
			// Publish the stored list now that a control channel is
			// attached, so the pane shows it from the first frame — before
			// any todowrite call. A resumed session restores its own list
			// (the store's persister is session-scoped); a fresh one
			// attaches to an empty list and the pane stays collapsed
			// (yaah-dax8).
			s.sendCtrlLocked(&control.Todos{Items: ttp.Store.List()})
		}
	}
}

func (s *AgentSession) SetApproveFn(fn func(name, args string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.approveFn = fn
}

// SetApproveCallFn installs the call-id-aware approval bridge. It takes
// precedence over SetApproveFn; drivers that never need the provider
// tool_call id keep using SetApproveFn.
func (s *AgentSession) SetApproveCallFn(fn func(ctx context.Context, callID, name, args string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.approveCallFn = fn
}

// PromptWorkspaceAccess is the PathValidator's ask fallback: it routes
// out-of-workspace access decisions through the driver's approval UI
// when one is attached (TUI, web) and falls back to a stdin prompt
// otherwise. The terminal prompt lives here: the loop never touches the
// terminal (yaah-jft9), so the composition root owns every prompt.
func (s *AgentSession) PromptWorkspaceAccess(path, reason string) bool {
	s.mu.RLock()
	call := s.approveCallFn
	fn := s.approveFn
	runCtx := s.runCtx
	s.mu.RUnlock()
	if call != nil {
		// Call-id bridge (ACP). The ask carries no tool call, so the
		// empty id tells requestPermission to fall back to its
		// request-id identity and emit no tool_call row for it.
		//
		// The path-validator seam has no context of its own, but an access
		// prompt is always raised inside a tool call of the active run, so
		// chain that run's context: an abandoned turn must end the prompt
		// rather than wait out the permission timeout.
		ctx := runCtx
		if ctx == nil {
			ctx = context.Background()
		}
		return call(ctx, "", "workspace_access", fmt.Sprintf("%s (%s)", path, reason))
	}
	if fn != nil {
		return fn("workspace_access", fmt.Sprintf("%s (%s)", path, reason))
	}

	return s.promptStdinYes("Path %s is %s. Allow access? [y/N]: ", path, reason)
}

// promptStdinYes is the one stdin y/N prompt for approval decisions (tool
// approval and workspace-access asks) in cmd. format is the question
// body — two %s slots filled with label and detail — printed over the
// shared "  ⚠ " framing so the workspace-access and approval prompts
// keep one terminal shape. It locks stdinMu (which serialises stdin
// reads for approve/prompt fallbacks), refuses when stdin is not an
// interactive character device, and answers y/yes; a scanner error
// prints and denies.
func (s *AgentSession) promptStdinYes(format, label, detail string) bool {
	s.stdinMu.Lock()
	defer s.stdinMu.Unlock()

	fi, err := os.Stdin.Stat()
	if err != nil || (fi.Mode()&os.ModeCharDevice) == 0 {
		return false
	}

	fmt.Fprintf(os.Stderr, "\n  ⚠ "+format, label, detail)
	os.Stderr.Sync()

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 1024), 1024)
	if scanner.Scan() {
		input := strings.ToLower(strings.TrimSpace(scanner.Text()))
		return input == "y" || input == "yes"
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "  read error: %v\n", err)
	}
	return false
}

// ApproveWithStdinFallback wraps the driver's approval handler, if any, so
// that a session without a control-plane UI can still approve
// interactively. The loop denies on its own when ApproveFn is nil and
// never reads the terminal (yaah-jft9); this is where the terminal prompt
// lives. It mirrors PromptWorkspaceAccess: the attached handler wins,
// otherwise the stdin prompt runs under stdinMu.
func (s *AgentSession) ApproveWithStdinFallback(fn func(name, args string) bool) func(name, args string) bool {
	return func(name, args string) bool {
		if fn != nil {
			return fn(name, args)
		}
		return s.promptStdinYes("Approve %s(%s)? [y/N]: ", name, args)
	}
}

// SetModel switches the session's provider/model (parity W4). A provider
// the config does not define or cannot construct (missing key/URL) leaves
// the session entirely untouched with a warning: pairing the new names
// with the old instance would send the new model's requests to the old
// endpoint — the exact wrong-endpoint cross the resume reader refuses —
// so the guard is refuse-and-warn. Callers normally pass
// catalog-advertised pairs, which the model discovery only reports for
// constructible providers; the guard is the wrong-input backstop. The
// instance builds outside the lock: MakeProvider constructs an HTTP
// client (pure, no I/O) but must not sit on the session mutex. The bool
// reports whether the switch landed, so interactive surfaces (REPL
// /model) can confirm or refuse in user-visible words instead of
// relying on the log line. contextWindow is the window /models discovery
// reported for the pick (0 when none); it is stored for the loop builder
// and survives until the next switch.
func (s *AgentSession) SetModel(providerName, modelName string, contextWindow int) bool {
	p, defined := s.cfg.Providers[providerName]
	var prov agent.Provider
	if defined {
		if pv, usable := MakeProvider(providerName, p); usable {
			prov = pv
		}
	}
	if !defined || prov == nil {
		slog.Warn("session: model pick's provider is unusable; the session keeps its current routing",
			"provider", providerName, "model", modelName)
		return false
	}
	s.mu.Lock()
	s.provider = prov
	s.providerName = providerName
	s.modelName = modelName
	s.modelContextWindow = contextWindow
	s.auxResolved = false
	db, sessionID := s.db, s.sessionID
	s.mu.Unlock()
	// Persist the pick (parity W4) so a resume re-routes the session the
	// same way. Best-effort on the switch, mirroring SetPersona's: the
	// switch has already taken effect in this process and a store failure
	// must not be reported as a refused switch — the next resume falls
	// back to the routing chain instead.
	if db != nil && sessionID != "" {
		if err := db.SetSessionModel(sessionID, providerName, modelName); err != nil {
			slog.Warn("session: persisting model pick failed", "provider", providerName, "model", modelName, "err", err)
		}
	}
	return true
}

// AuxProviders returns the session-cached compact and fallback
// providers, resolving them on first use and again after a /model
// switch invalidates the cache (review B15).
func (s *AgentSession) AuxProviders() (compact agent.Provider, compactModel string, fb agent.Provider, fbModel, fbName string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.auxResolved {
		rawCompact, cm := ResolveCompact(s.cfg)
		s.compactProvider = agent.ResolveCompactProvider(rawCompact, s.cfg.Observability.Otel.Verbose)
		s.compactModel = cm
		s.fallbackProvider, s.fallbackModel, s.fallbackName = ResolveFallback(s.cfg)
		s.auxResolved = true
	}
	return s.compactProvider, s.compactModel, s.fallbackProvider, s.fallbackModel, s.fallbackName
}
