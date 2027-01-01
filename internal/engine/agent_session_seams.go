// agent_session_seams.go holds the small session-owned seams the composition
// root and the engine's own teardown drive that are not part of the Session
// contract: installing the control surface the question/approval bridges ride,
// attributing background sub-agent usage to the session's counters, and the
// memory-hygiene sweep close() runs.

package engine

import (
	"context"
	"log/slog"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/types"
)

// Cfg returns the session's construction-frozen configuration. It is the
// accessor the composition root and the UI drivers use now that the concrete
// session type lives in this package with unexported fields.
func (s *AgentSession) Cfg() *config.Config { return s.cfg }

// Cwd returns the session's working directory.
func (s *AgentSession) Cwd() string { return s.cwd }

// DB returns the session's memory store (nil on hand-built test sessions).
func (s *AgentSession) DB() *memory.DB { return s.db }

// SetPromptSurface records the control surface the question and approval
// bridges ride (installControlBridges). The continue ask reuses it so every
// prompt shares one transport: on web that is the teardown-aware sseSurface,
// whose gone channel releases a parked continue wait the instant the stream
// disconnects (Robin, yaah-3p8y). The driver installs it before any run can
// start.
func (s *AgentSession) SetPromptSurface(surface control.Surface) {
	s.mu.Lock()
	s.promptSurface = surface
	s.mu.Unlock()
}

// PromptSurface returns the control surface the question and approval bridges
// ride (the continue ask shares it). Nil until SetPromptSurface is called. It
// is the read side of the seam the installer writes, so the composition
// root's tests can assert what the installer recorded without reaching into
// the session's unexported fields.
func (s *AgentSession) PromptSurface() control.Surface {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.promptSurface
}

// ApproveCallFn returns the installed call-id-aware approval bridge, or nil
// when none is installed. It is the read side of SetApproveCallFn, which the
// composition root's control bridge installer wires.
func (s *AgentSession) ApproveCallFn() func(ctx context.Context, callID, name, args string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.approveCallFn
}

// WaitForRunGate waits — bounded — until no turn holds the run gate. It is
// the exported seam drivers and tests use to observe a run's completion
// without parking on the gate itself.
func (s *AgentSession) WaitForRunGate(timeout time.Duration) bool {
	return s.waitForRunGate(timeout)
}

// RunInFlight reports whether a run currently holds the session's run
// cancellation. beginRun publishes it synchronously, before the run's
// goroutine executes the turn, so a driver's stop (HaltCurrentRun) is never
// a no-op for a turn that has started.
func (s *AgentSession) RunInFlight() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.runCancel != nil
}

// AddBackgroundUsage attributes background sub-agent usage to the session total
// and to the session's sub-agent counter (session-scoped, so never lost across
// turns/runs) so orchestrator and sub-agent spend are separately reportable.
// The live hook attributes each dispatch incrementally while it runs; the
// completion hook covers any unreported remainder.
func (s *AgentSession) AddBackgroundUsage(u types.Usage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.totalUsage.Accumulate(u)
	s.subUsage.Accumulate(u)
	s.flushUsage()
	// Publish when idle directly; while a foreground run is active, combine its
	// committed and pending stream snapshots with the new background share.
	if !s.runInFlight {
		s.PublishUsageLocked()
	} else if s.runningUsage != nil {
		s.PublishLiveUsageLocked(s.runningUsage(), s.pendingStreamUsage)
	}
}

// roleDirsOrNil returns the process-wide union of role search directories the
// composition root owns — every session's contributions land in it, which is
// why the union cannot live on one session — or nil when the session was built
// without the hook.
func (s *AgentSession) roleDirsOrNil() []string {
	if s.roleDirs == nil {
		return nil
	}
	return s.roleDirs()
}

// pruneMemoryAtClose runs the memory-hygiene staleness sweep on the session
// teardown path. It deliberately does NOT prune session-scoped atoms by
// session: yaah sessions are resumable, so a session's working context may be
// recalled again later. The sweep is age-based (30-day floor) and never
// touches an accessed atom, so a close cannot race an in-flight consolidation
// or destroy recall a resume might want. Best-effort: a failed sweep is
// logged and the close continues.
func pruneMemoryAtClose(db *memory.DB) {
	if db == nil {
		return
	}
	if n, err := db.PruneStaleCompaction(time.Now().Add(-memory.StaleAge)); err != nil {
		slog.Warn("session: prune stale compaction memory failed", "err", err)
	} else if n > 0 {
		slog.Debug("session: pruned stale compaction memory", "deleted", n)
	}
}
