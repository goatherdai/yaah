package dispatch

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// sessionContainerFallback runs a report dispatch in the container session
// itself when a sibling world is unavailable or policy-refused. It records the
// degradation on the root owner path and carries it into the report, so the
// trace and the orchestrator both see the weaker world.
func sessionContainerFallback(
	ctx context.Context,
	rt RetainedRuntime,
	prompt string,
	subParams jobs.SubAgentParams,
	budget time.Duration,
	requested subagent.WorldKind,
	reason string,
) (retainedRunResult, error) {
	if requested == "" {
		requested = subagent.WorldAuto
	}
	// The session container is the fallback world: the attempt runs in it, not
	// in a world of its own, and that is a fact the retry policy needs whether
	// the body succeeds or fails (yaah-dgkh review).
	fallback := func(r retainedRunResult) retainedRunResult {
		r.SessionFallback = true
		r.Stage = RetainedStageBody
		return r
	}
	recordWorldFact(ctx, rt.ScopeManager, rt.RootScopeID, subagent.WorldResolution{
		Requested: requested,
		Resolved:  subagent.WorldShared,
		Degraded:  true,
		Reason:    reason,
	})
	// The body runs in the session container, not in the worktree the
	// step-down may have named, so the dispatch event carries shared.
	recordDispatchWorld(ctx, subagent.WorldResolution{
		Requested: requested,
		Resolved:  subagent.WorldShared,
		Degraded:  true,
		Reason:    reason,
	})
	runCtx := ctx
	if budget = remainingAllowance(ctx, budget); budget > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, budget)
		defer cancel()
	}
	// Which deadline governs this run, so a parent deadline (or a provider's own
	// per-request timeout) is not misreported as role-budget exhaustion — the
	// same bookkeeping the retained body does (yaah-dgkh review).
	budgetDeadline := time.Now().Add(budget)
	parentDeadline, parentHasDeadline := ctx.Deadline()
	budgetGoverns := budget > 0 && (!parentHasDeadline || !parentDeadline.Before(budgetDeadline))
	// The world this dispatch runs in is the session container itself, and
	// it already exists: the child starts here, so the stuck-child deadline
	// may start counting (yaah-95ri.2).
	NotifySubAgentReady(runCtx)
	// The fallback still runs the same guarded child; its refusals must reach
	// the envelope like any other lane's (yaah-938), and so must the
	// supervisor's interventions on it (yaah-vaxv).
	var denials []jobs.SubAgentDenial
	runCtx = jobs.WithSubAgentDenials(runCtx, &denials)
	var interventions []jobs.SubAgentIntervention
	runCtx = jobs.WithSubAgentInterventions(runCtx, &interventions)
	// The runner reports its typed stop through the same sink the retained body
	// and the direct shared runner install, so a report the provider cut at its
	// output token limit — or one that ended on a turn/iteration budget — is
	// classified as a fragment here too instead of being stamped completed on the
	// one report path that had no body sink of its own (yaah-tv32).
	var stop jobs.SubAgentStop
	runCtx = jobs.WithSubAgentStop(runCtx, &stop)
	result, err := rt.Runner(runCtx, prompt, subParams)
	runErr := runCtx.Err()
	// The stop reason is read the way the retained body reads it: the runner's
	// typed stop wins over the error's shape (a budget end can surface as a nil
	// error), and the error's own shape names the budget or parent deadline that
	// actually fired. Both return paths below carry it — the dispatch boundary
	// classifies a successful run from this string alone, and the error's shape
	// still decides an error's class (yaah-tv32).
	stopReason := retainedStopReason(&stop, err, classifyRetainedBodyFailure(err, budget, runErr, ctx.Err(), budgetGoverns))
	warnings := append(denialWarnings(denials), interventionWarnings(interventions)...)
	if err != nil {
		return fallback(retainedRunResult{Warnings: warnings, StopReason: stopReason}), err
	}
	return fallback(retainedRunResult{Report: retainedNote(result, "dispatch world degraded: "+reason), Warnings: warnings, StopReason: stopReason}), nil
}

// resolveDispatchWorld applies the dispatch-world ladder
// (docs/goatherd-parity.md) to one dispatch. It is pure over the runtime's
// config and this host's capabilities: it provisions nothing, so a refusal
// costs a failed call rather than a stranded world.
func resolveDispatchWorld(rt RetainedRuntime, role string, report bool) (subagent.WorldResolution, error) {
	requested := strings.TrimSpace(rt.World)
	if rt.WorldForRole != nil {
		if w := strings.TrimSpace(rt.WorldForRole(role)); w != "" {
			requested = w
		}
	}

	lane := "proposal"
	if report {
		lane = "report"
	}

	// A host-session container proposal settles onto the host git tree. A
	// container-session proposal settles into the session container; its
	// manifest is session-lifetime (see the session-target decision in
	// docs/goatherd-parity.md). Both lanes get a sibling world when the setup
	// is wired.
	containerSession := rt.DispatchWorlds != nil && rt.DispatchWorlds.SessionSandbox != nil

	// The availability record — the reason strings, the retain rule, and the
	// jail capability — comes from internal/worldinfo, so a dispatch resolves
	// against exactly the record every display surface and doctor describe.
	// Only the wiring facts are this file's business: a per-dispatch container
	// is created only where the session wired the setup, i.e. on a Linux host
	// with workspace.containerd.image on session or dispatch config.
	av := worldinfo.AvailabilityFor(worldinfo.ContainerSetup{
		Offered: rt.ContainerWorlds,
		Retains: rt.DispatchWorlds != nil,
		Session: containerSession,
	}, worldinfo.JailAvailable())

	grants := dispatchGrants(rt, role)
	res, err := subagent.ResolveWorld(subagent.WorldRequest{
		Requested:         requested,
		Lane:              lane,
		Retained:          !report,
		Containment:       rt.Containment,
		Network:           rt.Network,
		RestrictiveGrants: len(grants) > 0,
	}, av)
	if err != nil {
		return res, err
	}
	if rt.WorkUnitID != "" && strings.EqualFold(fmt.Sprint(res.Resolved), "container") {
		return res, fmt.Errorf("container world is not available with work unit %s: its source is a linked worktree", rt.WorkUnitID)
	}
	return res, nil
}

// recordDispatchWorld publishes the resolved world to the run context so the
// start/end notifier reports the same world the dispatch actually got. The
// write happens before the child body starts and before the runner fires the
// start notifier, so a live view never sees an unresolved dispatch.
func recordDispatchWorld(ctx context.Context, res subagent.WorldResolution) {
	WriteSubAgentWorld(ctx, SubAgentWorld{
		Resolved: string(res.Resolved),
		Degraded: res.Degraded,
		Reason:   res.Reason,
	})
}

// recordWorldFact appends the resolved world to the dispatch's scope, so a
// degraded dispatch is legible in the trace after the fact — the same channel
// confinement uses. A failure to record is advisory: the run already happened.
func recordWorldFact(ctx context.Context, mgr *goatherd.ScopeManager, scopeID string, res subagent.WorldResolution) {
	if mgr == nil || scopeID == "" {
		return
	}
	scope, ok := mgr.Get(scopeID)
	if !ok {
		return
	}
	if _, err := scope.AppendFact(ctx, "yaah.subagent.world.v1", "world", worldFactPayload(res)); err != nil {
		slog.Debug("world fact: append failed", "scope", scope.ID(), "err", err)
	}
}

// worldFactPayload is the recorded shape of a dispatch-world resolution. Kept
// separate so the ledger and a test can pin the same key set.
func worldFactPayload(res subagent.WorldResolution) map[string]any {
	return map[string]any{
		"requested": string(res.Requested),
		"resolved":  string(res.Resolved),
		"degraded":  res.Degraded,
		"reason":    res.Reason,
	}
}
