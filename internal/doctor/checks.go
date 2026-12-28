package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	shepherdtrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/goatherd-runtime/sandbox/confinement"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/jail"
	"github.com/goatherdai/yaah/internal/janitor"
	"github.com/goatherdai/yaah/internal/termcolor"
	"github.com/goatherdai/yaah/internal/tracestore"
	"github.com/goatherdai/yaah/internal/update"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// Check represents a single diagnostic result.
type Check struct {
	Label  string
	Detail string
	Status string // "OK", "WARN", "FAIL"
}

// Options holds configuration for RunChecks. Provides explicit state
// that was previously passed via package-level globals.
type Options struct {
	DirectiveOverrides []string
}

// useColor is the doctor's view of the shared ANSI decision. It is a function
// rather than an init-time variable so a per-command environment change (or a
// test) is honored on every call.
func useColor() bool { return termcolor.Enabled(os.Stdout) }

// RunChecks executes all diagnostic checks and returns the results.
func RunChecks(opts Options) []Check {
	cfg, cfgErr := config.Load()
	cfgPath, pathErr := config.ConfigPath()

	return []Check{
		CheckConfigFile(cfgPath, cfg, cfgErr, pathErr),
		CheckOldConfig(cfgPath),
		CheckProvider(cfg, cfgErr),
		CheckModel(cfg, cfgErr),
		CheckSubAgents(cfg, cfgErr),
		CheckSupervisor(cfg, cfgErr),
		CheckContainment(cfg, cfgErr),
		CheckDispatchWorld(cfg, cfgErr),
		CheckWorkUnitRepos(cfg, cfgErr),
		CheckWorkspace(cfg, cfgErr),
		CheckFallback(cfg, cfgErr),
		CheckQualityGates(cfg, cfgErr),
		CheckDirectives(cfg, cfgErr, opts.DirectiveOverrides),
		CheckPipeline(cfg, cfgErr),
		CheckGoatherd(cfg, cfgErr),
		CheckOTel(cfg, cfgErr),
		CheckHomeWritable(),
		CheckPlatform(),
		CheckPendingUpdate(),
		CheckEditor(cfg),
	}
}

// AllOK returns true if all checks have status "OK".
func AllOK(checks []Check) bool {
	for _, c := range checks {
		if c.Status != "OK" {
			return false
		}
	}
	return true
}

// CheckConfigFile checks the configuration file existence and validity.
func CheckConfigFile(path string, cfg *config.Config, cfgErr, pathErr error) Check {
	if pathErr != nil {
		return Check{Label: "Config path", Status: "FAIL", Detail: pathErr.Error()}
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return Check{
			Label:  "Config file",
			Detail: fmt.Sprintf("not found at %s — using built-in defaults", path),
			Status: "WARN",
		}
	}
	if cfgErr != nil {
		return Check{Label: "Config file", Status: "FAIL", Detail: cfgErr.Error()}
	}
	detail := fmt.Sprintf("%s (model: %s, %d provider(s))", path, cfg.Agent.Default.Model, len(cfg.Providers))
	return Check{Label: "Config file", Status: "OK", Detail: detail}
}

// CheckOldConfig checks if the config file uses the old format.
func CheckOldConfig(path string) Check {
	if path == "" {
		return Check{Label: "Config format", Status: "OK", Detail: "no config file"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Check{Label: "Config format", Status: "WARN", Detail: fmt.Sprintf("cannot read: %v", err)}
	}
	if config.HasOldConfig(data) {
		return Check{
			Label:  "Config format",
			Status: "WARN",
			Detail: "old-style config detected — rename 'default:' to 'agents: default:' and 'agent:' to 'agents:'",
		}
	}
	return Check{Label: "Config format", Status: "OK", Detail: "agents.* format"}
}

// CheckProvider checks the provider configuration.
func CheckProvider(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Providers", Status: "WARN", Detail: "config not loaded"}
	}
	if len(cfg.Providers) == 0 {
		return Check{Label: "Providers", Status: "FAIL", Detail: "no providers configured — add at least one provider in config.yaml"}
	}

	providerName := cfg.Agent.Default.Provider
	if providerName == "" {
		providerName = resolveProviderName(cfg)
	}

	if _, ok := cfg.Providers[providerName]; !ok {
		return Check{
			Label:  "Default provider",
			Status: "WARN",
			Detail: fmt.Sprintf("no provider key %q found — check default.provider or set a provider prefix on default.model", providerName),
		}
	}

	var issues []string
	for name, p := range cfg.Providers {
		r := config.Resolve(p)
		// OAuth credentials live in the token store (yaah login), not
		// in the config — nothing to resolve here.
		if r.Auth == "oauth" {
			continue
		}
		if p.HasCredential() {
			continue
		}
		// Name the referenced env var when one was: that is the
		// actionable form of the message.
		if strings.HasPrefix(p.APIKey, "${") && strings.HasSuffix(p.APIKey, "}") {
			envVar := p.APIKey[2 : len(p.APIKey)-1]
			issues = append(issues, fmt.Sprintf("%s: env var %s is empty or unset", name, envVar))
			continue
		}
		issues = append(issues, fmt.Sprintf("%s: no api_key resolves and the base URL is not a keyless local endpoint — this provider cannot authenticate", name))
	}

	if len(issues) > 0 {
		return Check{
			Label:  "Provider API keys",
			Status: "WARN",
			Detail: strings.Join(issues, "; "),
		}
	}

	return Check{Label: "Providers", Status: "OK", Detail: fmt.Sprintf("%d configured, default is %q", len(cfg.Providers), providerName)}
}

// CheckModel checks the default model configuration.
func CheckModel(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Default model", Status: "WARN", Detail: "config not loaded"}
	}
	if cfg.Agent.Default.Model == "" {
		return Check{Label: "Default model", Status: "FAIL", Detail: "default.model is not set"}
	}
	return Check{Label: "Default model", Status: "OK", Detail: cfg.Agent.Default.Model}
}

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
func CheckDispatchWorld(cfg *config.Config, cfgErr error) Check {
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
		lane := subagent.DispatchLaneFor(subagent.SubAgentRole(role))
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

// CheckContainment reports the sub-agent syscall-jail capability (Plan 7 Phase
// 3): whether a containment backend is available here (Landlock on Linux,
// winacl on Windows, Seatbelt on macOS), and how agents.subagent's
// mode + containment will use it. A `paddock` placement on a host with no
// backend fails closed, so it is surfaced as a FAIL rather than discovered at
// dispatch.
func CheckContainment(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Containment", Status: "WARN", Detail: "config not loaded"}
	}
	sc := cfg.Agent.SubAgent
	backend := jail.Backend()
	available := false
	backendDesc := "none (no paddock on this host)"
	if backend != nil {
		if ok, why := backend.Available(); ok {
			available = true
			if why != "" {
				backendDesc = why
			} else {
				backendDesc = "available"
			}
		} else if why != "" {
			backendDesc = "unusable — " + why
		} else {
			backendDesc = "unusable"
		}
	}
	// Network rules are a separate capability from the jail itself: Landlock ABI
	// 1-3 confines the filesystem and nothing else, so a restrictive egress
	// posture is a FAIL there rather than a claim of enforcement.
	netMode := confinement.NetMode(strings.ToLower(strings.TrimSpace(sc.Network)))
	if netMode == "" {
		netMode = confinement.NetAllowAll
	}
	netCapable := backend != nil && backend.SupportsNetwork(netMode)
	// A per-dispatch container enforces the network in its own netns. Doctor
	// must not FAIL a posture that the configured world actually provides.
	containerWorld := containerWorldsBothLanes(cfg)

	return containmentCheck(available, backendDesc, sc.Mode, sc.Containment, sc.Network, len(sc.NetworkHosts), netCapable, containerWorld)
}

// containerWorldsBothLanes reports whether the configured world resolves to a
// per-dispatch container for both lanes and every role override. Both is
// deliberate: a posture that is only enforceable for a report, or for the
// session default while a role silently uses a worktree, is not a session-wide
// control.
func containerWorldsBothLanes(cfg *config.Config) bool {
	if cfg == nil {
		return false
	}
	if worldinfo.Mode(cfg) == "shared" {
		return false
	}
	sc := cfg.Agent.SubAgent
	av := worldinfo.Availability(cfg, cfg.Workspace.Backend == config.BackendContainerd)
	containment := worldinfo.Containment(cfg)
	network := worldinfo.Network(cfg)

	container := func(world string, grants []config.GrantConfig, lane string, retained bool) bool {
		if strings.TrimSpace(world) == "" {
			world = worldinfo.RequestedWorld(cfg)
		}
		res, err := subagent.ResolveWorld(subagent.WorldRequest{
			Requested:         world,
			Lane:              lane,
			Retained:          retained,
			Containment:       containment,
			Network:           network,
			RestrictiveGrants: len(grants) > 0,
		}, av)
		return err == nil && res.Resolved == subagent.WorldContainer
	}
	both := func(world string, grants []config.GrantConfig) bool {
		return container(world, grants, "proposal", true) && container(world, grants, "report", false)
	}

	if !both(sc.World, sc.Grants) {
		return false
	}
	for _, rc := range sc.Roles {
		world := rc.World
		grants := rc.Grants
		if len(grants) == 0 {
			grants = sc.Grants
		}
		if !both(world, grants) {
			return false
		}
	}
	return true
}

// containmentCheck is the pure decision behind CheckContainment, split out so
// the present-but-unusable backend case is testable (the jail selection gates
// every platform on Available, so Detect never returns one, but a future
// backend or a race could).
func containmentCheck(available bool, backendDesc, mode, containment, network string, hosts int, networkCapable, containerWorld bool) Check {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		m = "retained"
	}
	p := strings.ToLower(strings.TrimSpace(containment))
	if p == "" {
		// The config default: "auto" (Plan 7 Phase 3). Doctor reports the real
		// default, not a pre-flip "off".
		p = "auto"
	}
	n := strings.ToLower(strings.TrimSpace(network))
	if n == "" {
		n = "allow_all"
	}
	egress := "egress " + n
	if n == "broker" {
		egress += fmt.Sprintf(" (%d allowed host(s))", hosts)
	}
	detail := fmt.Sprintf("mode %s, placement %s, %s, backend %s", m, p, egress, backendDesc)
	if jailed(p, available) && n != "allow_all" {
		// The egress rule lives in the jail: without one there is nowhere to
		// put it, and the posture is a setting rather than a control.
		detail += " — enforced by the paddock"
	}
	if containerWorld && n != "allow_all" {
		detail += " — the container world enforces it in its own netns"
	}
	if n != "allow_all" && !networkCapable && !containerWorld {
		// The dispatch refuses (a policy that cannot be applied is not applied
		// quietly), so this is not a warning about a weak control: sub-agent
		// dispatches will not run at all. Split the cause: a host without a
		// usable backend names that, not a feature some backend lacks.
		cause := "no containment backend on this host, so nothing enforces network rules"
		if available {
			cause = "this host's containment paddock cannot enforce network rules (no network-rule support on this backend: Landlock needs ABI >= 4 on Linux, winacl has none)"
		}
		return Check{Label: "Containment", Status: "FAIL",
			Detail: detail + " — " + cause + ", and a restrictive egress posture is refused rather than run open; set network: allow_all or run where it can be enforced"}
	}

	switch p {
	case "paddock", "jail":
		if !available {
			if containerWorld {
				return Check{Label: "Containment", Status: "OK", Detail: detail + " — the container boundary satisfies paddock"}
			}
			return Check{Label: "Containment", Status: "FAIL", Detail: detail + " — placement=paddock fails closed with no usable backend; every dispatch would refuse"}
		}
		return Check{Label: "Containment", Status: "OK", Detail: detail + " — sub-agents run in the paddock"}
	case "auto":
		if available {
			return Check{Label: "Containment", Status: "OK", Detail: detail + " — sub-agents run in the paddock"}
		}
		if containerWorld {
			return Check{Label: "Containment", Status: "OK", Detail: detail + " — the container world supplies enforcement"}
		}
		return Check{Label: "Containment", Status: "WARN", Detail: detail + " — auto degrades visibly to advisory here"}
	default: // off / none / advisory
		// A restrictive egress posture with no jail to enforce it is refused at
		// dispatch, not quietly dropped — so this is a FAIL, not a warning about
		// a weak control: sub-agent dispatches will not run at all.
		if n != "allow_all" && !containerWorld {
			return Check{Label: "Containment", Status: "FAIL",
				Detail: detail + " — sub-agents run unconfined on the host and a restrictive egress posture is refused rather than run open; set containment: auto (or paddock) to enforce it, or network: allow_all"}
		}
		return Check{Label: "Containment", Status: "OK", Detail: detail + " — sub-agents run in the paddock or a container"}
	}
}

// jailed reports whether a placement puts sub-agents in a jail on this host.
func jailed(placement string, available bool) bool {
	switch placement {
	case "paddock", "jail":
		return available
	case "auto":
		return available
	default:
		return false
	}
}

// CheckWorkspace reports the workspace substrate the session will run on
// (the isolated-workspace plan §2.4): the configured backend, the sandbox
// image and containment root in isolated mode, and the backends this
// binary actually links. Until this check, whether isolation was active
// was discoverable only by reading a source comment.
//
// The check is deliberately config-level: the daemon and the image's D5
// contract are probed at session start (inside the startup bound), and a
// doctor run that booted throwaway containers would be a probe, not a
// diagnosis. The detail line names the libraries the binary really
// depends on — goatherd-runtime's sandbox/croft adapter for the isolated
// workspace, goatherd for supervision — so an "unknown backend" failure is
// diagnosable here, against what the binary provides. That failure now has
// a platform cause as well as a config one: the adapter registers no
// backend off-Linux, so a non-Linux binary genuinely cannot provide
// "containerd" whatever the config says.

// CheckWorkUnitRepos validates the repositories a work-unit session may
// target. It reports named-repo failures directly and counts discovered
// repos when discovery is enabled.
func CheckWorkUnitRepos(cfg *config.Config, cfgErr error) Check {
	const label = "Work-unit repos"
	if cfgErr != nil || cfg == nil {
		return Check{Label: label, Status: "WARN", Detail: "config not loaded"}
	}
	wu := cfg.Agent.Default.WorkUnits
	if !wu.Enabled && len(wu.Units) == 0 && len(wu.Repos) == 0 && !wu.Discover {
		return Check{Label: label, Status: "OK", Detail: "no work units configured"}
	}
	// Session wiring refuses canonical-ID collisions; preflight must agree.
	if err := dispatch.ValidateWorkUnitSpecs(wu.Units); err != nil {
		return Check{Label: label, Status: "FAIL", Detail: err.Error()}
	}
	base := cfg.Agent.Default.RetainedRepoPath
	if base == "" {
		wd, err := os.Getwd()
		if err != nil {
			return Check{Label: label, Status: "WARN", Detail: "cannot determine launch directory: " + err.Error()}
		}
		base = wd
	}
	// Use the same resolver as session wiring so a relative repo path, a
	// named repo, and discovery cannot disagree between doctor and runtime.
	repos, err := dispatch.ResolveRepos(base, cfg.Agent.Default.RetainedRepoPath, wu)
	if err != nil {
		status := "FAIL"
		if !wu.Enabled && len(wu.Units) == 0 {
			status = "WARN" // discovery-only config: diagnostic, not a failed session
		}
		return Check{Label: label, Status: status, Detail: err.Error()}
	}
	// Mirror the wiring gate: a requested work unit must resolve to a repo,
	// even when the launch directory itself is not a git worktree.
	if wu.Enabled || len(wu.Units) > 0 {
		specs := wu.Units
		if len(specs) == 0 {
			specs = []config.WorkUnitSpec{{}}
		}
		for _, spec := range specs {
			if _, err := repos.RepoForUnit(spec); err != nil {
				return Check{Label: label, Status: "FAIL", Detail: err.Error()}
			}
		}
	}
	names := make([]string, 0, len(repos.Named))
	for name := range repos.Named {
		names = append(names, name)
	}
	sort.Strings(names)
	available := len(names)
	if repos.Default != "" {
		counted := false
		for _, repo := range repos.Named {
			if repo == repos.Default {
				counted = true
				break
			}
		}
		if !counted {
			available++ // default/launch repo with no named entry
		}
	}
	detail := fmt.Sprintf("%d repo(s) available, default %s", available, repos.Default)
	if wu.Discover {
		detail += ", discovery enabled"
	}
	return Check{Label: label, Status: "OK", Detail: detail}
}

func CheckWorkspace(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Workspace", Status: "WARN", Detail: "config not loaded"}
	}
	w := cfg.Workspace
	switch {
	case w.Backend == "" || w.Backend == config.BackendLocal:
		return Check{Label: "Workspace", Status: "OK", Detail: "local — tools run on the host filesystem"}
	case w.Backend == config.BackendContainerd:
		if runtime.GOOS != "linux" {
			// Session wiring refuses this via config.Validate (config.Load
			// itself does not validate), so doctor is where a non-Linux
			// user learns it before the first session start.
			return Check{
				Label:  "Workspace",
				Status: "FAIL",
				Detail: fmt.Sprintf("isolated mode needs a Linux containerd daemon; %s cannot run one (native Linux or WSL2 required)", runtime.GOOS),
			}
		}
		// The same rules the session enforces at startup: config.Validate
		// runs at wiring, not load, so a stanza that would fail the
		// session (no image, a relative or whole-container root) must not
		// read as healthy here. The workspace-prefixed errors are the
		// stanza's own; the platform rule above is doctor's, reported
		// once.
		var wsErrs []string
		if verr := config.Validate(cfg); verr != nil {
			var ve config.ValidationError
			if errors.As(verr, &ve) {
				for _, e := range ve.Errors {
					if strings.HasPrefix(e, "workspace.") {
						wsErrs = append(wsErrs, e)
					}
				}
			}
		}
		if len(wsErrs) > 0 {
			return Check{Label: "Workspace", Status: "FAIL", Detail: strings.Join(wsErrs, "; ")}
		}
		detail := fmt.Sprintf("isolated (containerd) — image %s, namespace %s, root %s", w.Containerd.Image, w.Containerd.Namespace, w.Root)
		if w.Containerd.Address != "" {
			detail += fmt.Sprintf(", socket %s", w.Containerd.Address)
		} else {
			detail += ", socket containerd default"
		}
		detail += "; sandbox library: goatherd-runtime sandbox/croft (containerd), supervision: goatherd (git); daemon and image contract probed at session start"
		return Check{Label: "Workspace", Status: "OK", Detail: detail}
	case w.Backend == config.BackendRemote:
		return checkRemoteWorkspace(cfg)
	default:
		return Check{Label: "Workspace", Status: "FAIL", Detail: fmt.Sprintf("unknown backend %q (valid: local, containerd, remote)", w.Backend)}
	}
}

// CheckFallback reports the fallback provider/model configuration.
func CheckFallback(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Fallback", Status: "WARN", Detail: "config not loaded"}
	}
	fc := cfg.Agent.Fallback
	if fc.Provider == "" {
		return Check{Label: "Fallback", Status: "OK", Detail: "not configured"}
	}
	if _, ok := cfg.Providers[fc.Provider]; !ok {
		return Check{
			Label:  "Fallback",
			Status: "WARN",
			Detail: fmt.Sprintf("provider %q not found for fallback (%s / %s)", fc.Provider, fc.Provider, fc.Model),
		}
	}
	return Check{
		Label:  "Fallback",
		Status: "OK",
		Detail: fmt.Sprintf("%s / %s", fc.Provider, fc.Model),
	}
}

// CheckQualityGates reports configured quality gate validators.
func CheckQualityGates(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Quality gates", Status: "WARN", Detail: "config not loaded"}
	}
	gates := cfg.Agent.QualityGates
	if len(gates) == 0 {
		return Check{Label: "Quality gates", Status: "OK", Detail: "not configured"}
	}
	var parts []string
	for role, validators := range gates {
		if len(validators) > 0 {
			parts = append(parts, fmt.Sprintf("%s→[%s]", role, strings.Join(validators, ",")))
		}
	}
	sort.Strings(parts)
	if len(parts) == 0 {
		return Check{Label: "Quality gates", Status: "OK", Detail: "configured but no active gates"}
	}
	return Check{Label: "Quality gates", Status: "OK", Detail: strings.Join(parts, ", ")}
}

// CheckDirectives reports active session directives from config.
func CheckDirectives(cfg *config.Config, cfgErr error, overrides []string) Check {
	if cfgErr != nil {
		return Check{Label: "Directives", Status: "WARN", Detail: "config not loaded"}
	}
	directives := cfg.Agent.Default.Directives
	cliCount := len(overrides)
	if len(directives) == 0 && cliCount == 0 {
		return Check{Label: "Directives", Status: "OK", Detail: "none configured"}
	}
	var detail string
	if cliCount > 0 && len(directives) > 0 {
		detail = fmt.Sprintf("%d from CLI, %d from config", cliCount, len(directives))
	} else if cliCount > 0 {
		detail = fmt.Sprintf("%d from CLI", cliCount)
	} else {
		detail = fmt.Sprintf("%d from config", len(directives))
	}
	return Check{Label: "Directives", Status: "OK", Detail: detail}
}

// CheckPipeline reports the active middleware pipeline. The set is read
// from the pipeline package instead of maintaining a local copy that
// drifted out of sync (review B10e). The composition is fixed; only
// prompt_caching is conditional on its own knob.
func CheckPipeline(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Pipeline", Status: "WARN", Detail: "config not loaded"}
	}
	active := pipeline.ActiveOrchestratorNames(cfg.Agent.Default.PromptCaching)
	detail := fmt.Sprintf("%d middleware active: %s", len(active), strings.Join(active, " → "))
	return Check{Label: "Pipeline", Status: "OK", Detail: detail}
}

// CheckOTel checks OpenTelemetry configuration.
func CheckOTel(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Observability", Status: "WARN", Detail: "config not loaded"}
	}
	if !cfg.Observability.Otel.Enabled {
		return Check{Label: "Observability", Status: "OK", Detail: "OTel disabled"}
	}
	endpoint := cfg.Observability.Otel.Endpoint
	if ep := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"); ep != "" {
		endpoint = ep
	}
	if endpoint == "" {
		return Check{Label: "Observability", Status: "WARN", Detail: "OTel enabled but no endpoint set"}
	}
	parts := []string{fmt.Sprintf("endpoint → %s", endpoint)}
	if cfg.Observability.Otel.Verbose {
		parts = append(parts, "verbose")
	}
	if cfg.Observability.Otel.Traces {
		parts = append(parts, "traces: on")
	} else {
		parts = append(parts, "traces: off")
	}
	if cfg.Observability.Otel.Metrics {
		parts = append(parts, "metrics: on")
	}
	return Check{Label: "Observability", Status: "OK", Detail: strings.Join(parts, ", ")}
}

// CheckHomeWritable checks if the home directory is writable.
func CheckHomeWritable() Check {
	home := os.Getenv("YAAH_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return Check{Label: "Home directory", Status: "FAIL", Detail: err.Error()}
		}
		home = filepath.Join(userHome, ".yaah")
	}

	if err := os.MkdirAll(home, 0o755); err != nil {
		return Check{Label: "Home directory writable", Status: "FAIL", Detail: err.Error()}
	}

	testFile := filepath.Join(home, ".doctor-write-test")
	if err := os.WriteFile(testFile, []byte("ok"), 0o644); err != nil {
		return Check{Label: "Home directory writable", Status: "FAIL", Detail: err.Error()}
	}
	os.Remove(testFile)

	return Check{Label: "Home directory writable", Status: "OK", Detail: home}
}

// CheckPlatform checks the platform information.
func CheckPlatform() Check {
	return Check{
		Label:  "Platform",
		Status: "OK",
		Detail: fmt.Sprintf("%s/%s %s", runtime.GOOS, runtime.GOARCH, runtime.Version()),
	}
}

// CheckPendingUpdate reports a downloaded update that never reached the
// installed binary — normally a Windows swap blocked by another running
// yaah process holding the image open.
func CheckPendingUpdate() Check {
	const label = "Pending update"
	pending, ok := update.Pending()
	if !ok {
		return Check{Label: label, Status: "OK", Detail: "none"}
	}
	detail := pending.Path + " has not been applied"
	if pending.Log != "" {
		detail += " — " + firstLine(pending.Log)
	} else {
		detail += " — close other yaah processes and run 'yaah update'"
	}
	return Check{Label: label, Status: "WARN", Detail: detail}
}

// firstLine returns s up to its first newline.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// CheckEditor checks the editor configuration.
func CheckEditor(cfg *config.Config) Check {
	editor := config.ResolveEditor(cfg)

	// Determine the source for the detail line
	source := "default (vi)"
	if cfg != nil && cfg.Editor != "" {
		source = "config.yaml"
	} else if env := os.Getenv("EDITOR"); env != "" {
		source = "$EDITOR"
	} else if env := os.Getenv("VISUAL"); env != "" {
		source = "$VISUAL"
	}

	if editor == "vi" && source == "default (vi)" {
		return Check{
			Label:  "Editor",
			Detail: "not configured — set 'editor' in config.yaml or $EDITOR/$VISUAL (falling back to vi)",
			Status: "WARN",
		}
	}
	return Check{Label: "Editor", Status: "OK", Detail: fmt.Sprintf("%s (via %s)", editor, source)}
}

// resolveProviderName extracts the provider name from the config.
// This is a helper function used by multiple check functions.
func resolveProviderName(cfg *config.Config) string {
	// 1. Explicit default.provider setting
	if cfg.Agent.Default.Provider != "" {
		if _, ok := cfg.Providers[cfg.Agent.Default.Provider]; ok {
			return cfg.Agent.Default.Provider
		}
	}
	// 2. Provider/model prefix in default.model
	if parts := strings.SplitN(cfg.Agent.Default.Model, "/", 2); len(parts) == 2 {
		if _, ok := cfg.Providers[parts[0]]; ok {
			return parts[0]
		}
	}
	// 3. First provider alphabetically
	names := make([]string, 0, len(cfg.Providers))
	for name := range cfg.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) > 0 {
		return names[0]
	}
	return "local"
}

// Color helper functions - these respect NO_COLOR environment variable

// CheckGoatherd reports the goatherd-tracing health (adoption plan
// R2): the store must open and a recovery must rebuild — and the
// recovery counts are the check's substance: scopes, roots, re-adopted
// worktrees, and the warn-only buckets (orphans, missing, unadopted)
// that surface leftover or lost work. Tracing is integral, so the
// resolved store path is always reported.
func CheckGoatherd(cfg *config.Config, cfgErr error) Check {
	const label = "Goatherd tracing"
	if cfgErr != nil || cfg == nil {
		return Check{Label: label, Status: "WARN", Detail: "config unavailable"}
	}
	traceCfg := cfg.Agent.Default.TraceStoreConfig()
	// Runtime creates the SQLite store's parent directory before opening
	// the store; the diagnostic must not fail a state the next session
	// start would auto-heal (R2 review). Server backends have no directory
	// to create.
	if traceCfg.IsSQLite() {
		traceDir := filepath.Dir(traceCfg.DSN)
		if err := os.MkdirAll(traceDir, 0o700); err != nil {
			return Check{Label: label, Status: "FAIL", Detail: "trace dir " + traceDir + ": " + err.Error()}
		}
	}
	store, err := tracestore.Open(traceCfg)
	if err != nil {
		return Check{Label: label, Status: "FAIL", Detail: "trace store " + traceCfg.Describe() + ": " + err.Error()}
	}
	defer store.Close(context.Background())
	repoPath := cfg.Agent.Default.RetainedRepoPath
	if repoPath == "" {
		repoPath, _ = os.Getwd()
	}
	if repoPath == "" {
		// The same condition runtime downgrades to a warning — the
		// row says the recovery was skipped, not that tracing broke.
		return Check{Label: label, Status: "WARN", Detail: "no repository resolved — recovery skipped"}
	}
	// adoptRoots: the doctor has no session, so the local-mode rule
	// applies; the throwaway registry is discarded either way and the
	// root counts do not depend on it.
	_, report, err := recovery.Recover(context.Background(), store, repoPath, true, nil)
	if err != nil {
		return Check{Label: label, Status: "FAIL", Detail: "recovery: " + err.Error()}
	}
	detail := fmt.Sprintf("recovery rebuilt %d scope(s) (%d root(s)), %d worktree(s) re-adopted",
		report.Scopes, report.Roots, len(report.Adopted))
	status := "OK"
	var warns []string
	if n := len(report.Orphans); n > 0 {
		warns = append(warns, fmt.Sprintf("%d orphaned worktree(s): %s", n, joinPaths(report.Orphans[0].Path, n)))
	}
	if n := len(report.Missing); n > 0 {
		warns = append(warns, fmt.Sprintf("%d missing worktree(s): %s", n, joinPaths(report.Missing[0].Path, n)))
	}
	if n := len(report.Unadopted); n > 0 {
		warns = append(warns, fmt.Sprintf("%d unadopted worktree(s): %s", n, joinPaths(report.Unadopted[0].Path, n)))
	}
	if n := len(report.Quarantined); n > 0 {
		q := report.Quarantined[0]
		loc := q.Owner
		if q.Path != "" {
			loc = q.Path
		}
		warns = append(warns, fmt.Sprintf("%d quarantined scope(s): %s — contradictory trace records; not recovered", n, joinPaths(loc, n)))
	}
	// The janitor classifies the same recovery report into reclaimable
	// residue (settled worktrees past teardown, scratch). It is
	// informational: the doctor never deletes, it just tells the operator
	// the sweep exists and what it would take. The configured age
	// threshold must match `janitor run`'s — the doctor and the command
	// must agree on what is reclaimable.
	age := time.Duration(0)
	if d := strings.TrimSpace(cfg.Agent.Default.Janitor.SettledWorktreeAge); d != "" {
		if parsed, perr := time.ParseDuration(d); perr == nil && parsed > 0 {
			age = parsed
		}
	}
	if n, totalBytes := janitorReclaimable(context.Background(), store, report, repoPath, age); n > 0 {
		warns = append(warns, fmt.Sprintf("%d reclaimable residue target(s) (%s): run `yaah janitor scan`", n, humanBytesDoctor(totalBytes)))
	}
	if len(warns) > 0 {
		status = "WARN"
		detail = detail + " — " + strings.Join(warns, "; ")
	}
	return Check{Label: label, Status: status, Detail: detail}
}

// janitorReclaimable classifies the recovery report into reclaimable
// residue (settled worktrees past teardown + their scratch, and settled
// proposal artifact directories). The doctor never deletes: it reports the
// count and bytes so the operator knows the sweep is pending. Classification
// failure is non-fatal — the doctor's tracing row is about the store, not the
// janitor.
func janitorReclaimable(ctx context.Context, store *shepherdtrace.SQLiteTraceStore, report *recovery.Report, repoPath string, age time.Duration) (targets int, totalBytes int64) {
	defer func() {
		if r := recover(); r != nil {
			targets, totalBytes = 0, 0 // classification must never crash the doctor
		}
	}()
	// repoPath is the collector's target repository, needed for both the
	// registry liveness checks and the proposal-artifact scan. The caller
	// passes the resolved retained repo path so the scan runs even with an
	// empty Orphans bucket — a repo with only stranded settled worktrees or
	// proposal-artifact residue still has reclaimable residue the doctor must
	// surface. Fall back to a recorded repo from the report when the caller has
	// none.
	if repoPath == "" {
		for _, o := range report.Orphans {
			if o.Repo != "" {
				repoPath = o.Repo
				break
			}
		}
	}
	if repoPath == "" {
		for _, u := range report.Unadopted {
			if u.Repo != "" {
				repoPath = u.Repo
				break
			}
		}
	}
	if repoPath == "" {
		return 0, 0
	}
	collector := janitor.NewCollector(store, report, repoPath, janitor.SweepOptions{SettledWorktreeAge: age})
	found, err := collector.Targets(ctx)
	if err != nil {
		return 0, 0
	}
	var sum int64
	for _, t := range found {
		sum += t.Bytes
	}
	return len(found), sum
}

func humanBytesDoctor(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// joinPaths names the first path of a warn bucket and, when there are
// more, says so — the doctor row stays one line.
func joinPaths(first string, n int) string {
	if n > 1 {
		return fmt.Sprintf("%s (+%d more)", first, n-1)
	}
	return first
}

// StatusLabel returns the status string with appropriate color coding.
func StatusLabel(status string) string {
	if !useColor() {
		return status
	}
	switch status {
	case "OK":
		return "\x1b[32m" + status + "\x1b[0m"
	case "WARN":
		return "\x1b[33m" + status + "\x1b[0m"
	case "FAIL":
		return "\x1b[31m" + status + "\x1b[0m"
	}
	return status
}

// GreenText returns the string in green color.
func GreenText(s string) string {
	if !useColor() {
		return s
	}
	return "\x1b[32m" + s + "\x1b[0m"
}

// YellowText returns the string in yellow color.
func YellowText(s string) string {
	if !useColor() {
		return s
	}
	return "\x1b[33m" + s + "\x1b[0m"
}

// DimText returns the string in dimmed color.
func DimText(s string) string {
	if !useColor() {
		return s
	}
	return "\x1b[2m" + s + "\x1b[0m"
}
