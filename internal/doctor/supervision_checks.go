package doctor

import (
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// CheckSupervisor reports the supervisor posture (yaah-0nbb, design §4.9):
// the policy mode and what that mode is configured with, plus the two
// dispatch-path switches. Mode validity is guaranteed at load
// (validateSupervisorPolicy refuses unknown modes and a headless policy
// without policy_model), so this check surfaces the effective posture and
// flags the one combination startup also warns about: require_reversible
// without an explicit supervisor.enabled has no supervised dispatch to
// narrow, so it is inert.
func CheckSupervisor(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Supervisor", Status: "WARN", Detail: "config not loaded"}
	}
	sup := cfg.Agent.Default.Supervisor
	mode := sup.PolicyMode()
	parts := []string{"policy: " + mode}
	switch mode {
	case config.SupervisorPolicyHeadless:
		parts = append(parts,
			"model → "+sup.PolicyModelName(),
			"interval → "+sup.TickInterval().String(),
			"trigger → "+sup.TriggerMode())
		actions, explicit := sup.ActionMask()
		if explicit && len(actions) == 0 {
			parts = append(parts, "actions → all masked (explicit empty list)")
		} else {
			parts = append(parts, "actions → "+strings.Join(actions, ", "))
		}
		parts = append(parts, fmt.Sprintf("cooldown_ticks → %d", sup.CooldownTicks()))
		if max := sup.MaxInterventions(); max > 0 {
			parts = append(parts, fmt.Sprintf("max_interventions → %d", max))
		}
	case config.SupervisorPolicyAgent:
		parts = append(parts, "the dispatching agent runs the loop (supervise tool)")
		// The masked state matters in agent mode too — the tool's batch reads
		// the same actions key — and it is the one tuning state an operator
		// would not guess from "policy: agent", so it is the one worth the
		// detail line here.
		if actions, explicit := sup.ActionMask(); explicit && len(actions) == 0 {
			parts = append(parts, "actions → all masked (explicit empty list)")
		}
	default:
		if sup.EngineEnabled() {
			parts = append(parts, "rules engine: on")
		} else {
			parts = append(parts, "rules engine: off")
		}
	}
	status := "OK"
	if sup.RequireReversible && !sup.DispatchSupervised() {
		status = "WARN"
		parts = append(parts, "require_reversible is set but supervisor.enabled is not explicitly true — no supervised dispatch to narrow, so it has no effect")
	}
	return Check{Label: "Supervisor", Status: status, Detail: strings.Join(parts, " · ")}
}

// CheckSubAgents reports the sub-agent provider/model configuration.
func CheckSubAgents(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Sub-agents", Status: "WARN", Detail: "config not loaded"}
	}
	sc := cfg.Agent.SubAgent
	providerName := sc.Provider
	model := sc.Model
	if model == "" {
		model = cfg.Agent.Default.Model
	}
	if providerName == "" {
		providerName = resolveProviderName(cfg)
		return Check{
			Label:  "Sub-agents",
			Status: "OK",
			Detail: fmt.Sprintf("enabled — inherit planner model (%s / %s, max depth 1, max concurrency %d)", providerName, model, sc.MaxConcurrency),
		}
	}
	if _, ok := cfg.Providers[providerName]; !ok {
		return Check{
			Label:  "Sub-agents",
			Status: "WARN",
			Detail: fmt.Sprintf("provider %q not found for sub-agents — falling back to planner (%s / %s)", sc.Provider, providerName, model),
		}
	}
	// The provider name existing is not enough: an unresolved credential
	// silently re-routes every sub-agent dispatch onto the planner's
	// provider (resolveSubAgent warns at startup). Say it here too, before
	// a wave of dispatches discovers it.
	if p := cfg.Providers[providerName]; config.Resolve(p).Auth != "oauth" && !p.HasCredential() {
		return Check{
			Label:  "Sub-agents",
			Status: "WARN",
			Detail: fmt.Sprintf("provider %q has no usable credential — sub-agent dispatches will inherit the planner provider (%s / %s)", sc.Provider, resolveProviderName(cfg), model),
		}
	}
	return Check{
		Label:  "Sub-agents",
		Status: "OK",
		Detail: fmt.Sprintf("enabled — %s / %s, max depth 1, max concurrency %d", providerName, model, sc.MaxConcurrency),
	}
}

// CheckDispatchWorld reports the dispatch-world resolution (yaah-ihfh.3):
// which world a retained dispatch will get, and whether the configured world
// is reachable here. A `container` request on a build without the lane is a
// FAIL before the first dispatch, not a surprise mid-run.
func CheckDispatchWorld(cfg *config.Config, cfgErr error, roles *subagent.RoleRegistry) Check {
	if cfgErr != nil {
		return Check{Label: "Dispatch world", Status: "WARN", Detail: "config not loaded"}
	}
	sc := cfg.Agent.SubAgent
	isolated := cfg.Workspace.Backend == config.BackendContainerd
	shared := worldinfo.Mode(cfg) == "shared"
	requested := worldinfo.RequestedWorld(cfg)

	// The raw ladder and the host availability live in worldinfo, so doctor,
	// the session banner, and the per-dispatch resolver cannot drift. Role
	// overrides still resolve here against the same availability: only the
	// session default has a session-level summary.
	av := worldinfo.Availability(cfg, isolated)
	resolve := func(world string, grants []config.GrantConfig, lane string, retained bool) (subagent.WorldResolution, error) {
		return subagent.ResolveWorld(subagent.WorldRequest{
			Requested:         world,
			Lane:              lane,
			Retained:          retained,
			Containment:       sc.Containment,
			Network:           sc.Network,
			RestrictiveGrants: len(grants) > 0,
		}, av)
	}
	describe := func(res subagent.WorldResolution) string {
		out := string(res.Resolved)
		if res.Degraded {
			out += " (degraded: " + res.Reason + ")"
		}
		return out
	}

	if shared {
		if requested == "container" {
			return Check{Label: "Dispatch world", Status: "FAIL", Detail: "mode: shared has no dispatch world — container is unreachable"}
		}
		return Check{Label: "Dispatch world", Status: "OK", Detail: "shared lane — no dispatch world (mode: shared)"}
	}

	res := worldinfo.Resolve(cfg, isolated)
	proposal, perr := res.Proposal, res.ProposalErr
	report, rerr := res.Report, res.ReportErr

	var detail string
	switch requested {
	case "container":
		if perr != nil {
			return Check{Label: "Dispatch world", Status: "FAIL", Detail: perr.Error()}
		}
		if rerr != nil {
			return Check{Label: "Dispatch world", Status: "FAIL", Detail: rerr.Error()}
		}
		detail = "container for every dispatch"
	case "worktree":
		if perr != nil {
			return Check{Label: "Dispatch world", Status: "FAIL", Detail: perr.Error()}
		}
		if rerr != nil {
			// A container session has no host worktree: neither lane can
			// resolve one.
			return Check{Label: "Dispatch world", Status: "FAIL", Detail: rerr.Error()}
		}
		detail = "worktree for every dispatch"
	default: // auto
		if perr != nil {
			return Check{Label: "Dispatch world", Status: "FAIL", Detail: perr.Error()}
		}
		detail = "auto → proposal " + describe(proposal)
		if rerr != nil {
			detail += "; report " + rerr.Error()
		} else {
			detail += "; report " + describe(report)
		}
	}

	// Per-role overrides are part of the effective configuration. Resolving
	// only the session default let a role-level `world: container` report
	// healthy and then fail closed at dispatch.
	var roleErrs []string
	checked := 0
	for role, rc := range sc.Roles {
		if strings.TrimSpace(rc.World) == "" && len(rc.Grants) == 0 {
			continue
		}
		lane := roles.DispatchLaneFor(subagent.SubAgentRole(role))
		// A shared-lane role has no world at all; its world/grants override
		// is inert in the runtime (delegate skips world resolution), so
		// checking it here would produce a false failure.
		if lane == subagent.LaneShared {
			continue
		}
		checked++
		roleWorld := rc.World
		if strings.TrimSpace(roleWorld) == "" {
			roleWorld = requested
		}
		grants := rc.Grants
		if len(grants) == 0 {
			grants = sc.Grants
		}
		roleProposal, err := resolve(roleWorld, grants, "proposal", true)
		if err != nil {
			roleErrs = append(roleErrs, fmt.Sprintf("role %s: %v", role, err))
			continue
		}
		roleReport, err := resolve(roleWorld, grants, "report", false)
		if err != nil {
			roleErrs = append(roleErrs, fmt.Sprintf("role %s: %v", role, err))
			continue
		}
		detail += fmt.Sprintf("; role %s: proposal %s, report %s", role, describe(roleProposal), describe(roleReport))
	}
	if len(roleErrs) > 0 {
		return Check{Label: "Dispatch world", Status: "FAIL", Detail: detail + "; role overrides: " + strings.Join(roleErrs, "; ")}
	}
	if checked > 0 {
		detail += fmt.Sprintf("; %d role override(s) checked", checked)
	}
	return Check{Label: "Dispatch world", Status: "OK", Detail: detail}
}
