package config

import (
	"fmt"
	"net"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// schemaMaxIterations is the hard ceiling on sub-agent iterations: the most
// the delegate tool schema accepts per call. It mirrors
// agent/budget.SchemaMaxIterations so validation can reject a configured
// floor the schema could never satisfy. Config keeps its own copy because a
// leaf must not import the agent namespace for one number;
// TestSchemaMaxIterationsMatchesBudget pins the two together, so a change on
// either side that is not mirrored fails the build instead of letting config
// accept a floor the schema rejects (yaah-jft9).
const schemaMaxIterations = 100

// ValidationError collects one or more configuration problems. The error
// message joins them with "; " so a single fail-fast message reaches the
// user at startup.
//
// Validate returns ValidationError as a value (not a pointer). Callers
// matching with errors.As must target the value form:
//
//	var ve config.ValidationError
//	errors.As(err, &ve)
type ValidationError struct {
	Errors []string
}

func (e ValidationError) Error() string {
	if len(e.Errors) == 1 {
		return e.Errors[0]
	}
	return fmt.Sprintf("%d config errors: %s", len(e.Errors), strings.Join(e.Errors, "; "))
}

// Validate checks the config for structural problems that would cause
// runtime failures. It returns nil when the config is usable, or a
// ValidationError listing every problem found.
//
// This is a fail-fast guard: misconfigurations surface here at startup
// rather than as cryptic errors during the first agent prompt. The
// `yaah doctor` command performs deeper diagnostics; Validate covers
// only the essentials that would brick a session.
func Validate(cfg *Config) error {
	if cfg == nil {
		return ValidationError{Errors: []string{"config is nil"}}
	}

	var errs []string

	// The review panel is either the three-specialty topology or the shipped
	// five-pass topology (three specialties plus two repeat samples). Zero is
	// the "unset" value that lets the tool's own default apply.
	switch cfg.Review.PassesPerRound {
	case 0, 3, 5:
	default:
		errs = append(errs, fmt.Sprintf(
			"review.passes_per_round %d is invalid (must be 3 or 5)",
			cfg.Review.PassesPerRound))
	}

	// Approval mode must be one of the known values.
	switch cfg.Agent.Default.Approval {
	case "", "allow", "ask", "deny":
	default:
		errs = append(errs, fmt.Sprintf(
			"agents.default.approval %q is invalid (must be allow, ask, or deny)",
			cfg.Agent.Default.Approval))
	}

	// Evidence guard: a halt below the nudge threshold is unreachable.
	guardNudge := cfg.Agent.Default.EvidenceGuardNudge
	if guardNudge == 0 {
		guardNudge = 6
	}
	if cfg.Agent.Default.EvidenceGuardNudge < 0 && cfg.Agent.Default.EvidenceGuardHalt > 0 {
		errs = append(errs, "agents.default.evidence_guard_halt is unreachable while evidence_guard_nudge is negative (disabled)")
	}
	if guardNudge > 0 && cfg.Agent.Default.EvidenceGuardHalt > 0 &&
		cfg.Agent.Default.EvidenceGuardHalt < guardNudge {
		errs = append(errs, "agents.default.evidence_guard_halt must be 0 (off) or at least evidence_guard_nudge")
	}

	// MCP approval policy follows the same enum.
	switch cfg.Agent.Default.MCPApproval {
	case "", "allow", "ask", "deny":
	default:
		errs = append(errs, fmt.Sprintf(
			"agents.default.mcp_approval %q is invalid (must be allow, ask, or deny)",
			cfg.Agent.Default.MCPApproval))
	}

	// Session mode axis: the default mutability of new sessions.
	switch cfg.Agent.Default.Mode {
	case "", "full", "read-only":
	default:
		errs = append(errs, fmt.Sprintf(
			"agents.default.mode %q is invalid (must be full or read-only)",
			cfg.Agent.Default.Mode))
	}

	errs = append(errs, validateWorkUnits(cfg.Agent.Default.WorkUnits)...)

	// Compaction threshold must be in [0, 1]. Zero means "use default"
	// and is accepted; only negative values or values > 1 are rejected.
	if t := cfg.Agent.Default.CompactionThreshold; t < 0 || t > 1 {
		errs = append(errs, fmt.Sprintf(
			"agents.default.compaction_threshold %f is out of range (must be 0–1)",
			t))
	}
	if t := cfg.Agent.Default.RawCompactionThreshold; t < 0 || t > 1 {
		errs = append(errs, fmt.Sprintf(
			"agents.default.raw_compaction_threshold %f is out of range (must be 0–1)",
			t))
	}

	// Soft-prune pressure fraction is a share of the context window. Zero
	// means "use the default" and a negative value explicitly disables the
	// gate, so neither is out of range; a fraction above 1 names a payload
	// larger than the window, which no request can reach.
	if f := cfg.Agent.Default.PrunePressureFraction; f > 1 {
		errs = append(errs, fmt.Sprintf(
			"agents.default.prune_pressure_fraction %f is out of range (must be 0–1, or negative to disable the gate)",
			f))
	}

	// The pruner runs after compaction in the pipeline, so a fraction at or
	// above the compaction threshold means compaction reclaims the window
	// first and soft-prune never fires at all. That is the dead-knob failure
	// this knob exists to prevent, so it is refused at startup rather than
	// documented and forgotten. The check is against the EFFECTIVE threshold
	// (0 means the 0.5 default), so a caller who raises compaction_threshold
	// gets the correspondingly higher ceiling. A caller who wants no pruning
	// says so explicitly with a negative value.
	if f := cfg.Agent.Default.PrunePressureFraction; f > 0 {
		threshold := cfg.Agent.Default.CompactionThreshold
		if threshold <= 0 {
			threshold = 0.5
		}
		if f >= threshold {
			errs = append(errs, fmt.Sprintf(
				"agents.default.prune_pressure_fraction %f must be below agents.default.compaction_threshold %f: compaction runs first and reclaims the window, so soft-prune would never fire (set a negative value to disable soft-prune explicitly)",
				f, threshold))
		}
	}

	// Context window must be non-negative. Zero means "use model default"
	// at the provider level; only negative values are rejected.
	if cfg.Agent.Default.ContextWindow < 0 {
		errs = append(errs, fmt.Sprintf(
			"agents.default.context_window %d is negative",
			cfg.Agent.Default.ContextWindow))
	}

	// Max iterations must be non-negative. Zero means "use default";
	// only negative values are rejected.
	if cfg.Agent.Default.MaxLoopCycles < 0 {
		errs = append(errs, "agents.default.max_iterations is negative")
	}

	// Estimate factor must be non-negative. Zero means "use default";
	// only negative values are rejected.
	if cfg.Agent.Default.EstimateFactor < 0 {
		errs = append(errs, "agents.default.estimate_factor is negative")
	}

	// Fallback provider, if configured, must exist in the providers map.
	if cfg.Agent.Fallback.Provider != "" {
		if _, ok := cfg.Providers[cfg.Agent.Fallback.Provider]; !ok {
			errs = append(errs, fmt.Sprintf(
				"agents.fallback.provider %q is not defined in providers",
				cfg.Agent.Fallback.Provider))
		}
	}

	// Sub-agent provider, if configured, must exist in the providers map.
	if cfg.Agent.SubAgent.Provider != "" {
		if _, ok := cfg.Providers[cfg.Agent.SubAgent.Provider]; !ok {
			errs = append(errs, fmt.Sprintf(
				"agents.subagent.provider %q is not defined in providers",
				cfg.Agent.SubAgent.Provider))
		}
	}

	// Containment must be a known placement; an unknown value would otherwise
	// silently mean "off" (unconfined), which is the wrong failure direction.
	switch strings.ToLower(strings.TrimSpace(cfg.Agent.SubAgent.Containment)) {
	case "", "off", "none", "advisory", "auto", "paddock", "jail":
	default:
		errs = append(errs, fmt.Sprintf(
			"agents.subagent.containment %q is not one of: off (or none), advisory, auto, paddock (or jail)",
			cfg.Agent.SubAgent.Containment))
	}

	// Egress (Plan 7 Phase 3): the mode must be known, and hosts are only
	// meaningful for "broker" — naming hosts under another mode would look like
	// a policy that is not in effect.
	switch strings.ToLower(strings.TrimSpace(cfg.Agent.SubAgent.Network)) {
	case "", "allow_all", "deny_all", "broker":
	default:
		errs = append(errs, fmt.Sprintf(
			"agents.subagent.network %q is not one of: allow_all, deny_all, broker",
			cfg.Agent.SubAgent.Network))
	}
	if hosts := cfg.Agent.SubAgent.NetworkHosts; len(hosts) > 0 {
		if m := strings.ToLower(strings.TrimSpace(cfg.Agent.SubAgent.Network)); m != "broker" {
			errs = append(errs, "agents.subagent.network_hosts is set but network is not \"broker\" — the allowlist would have no effect")
		}
		for i, h := range hosts {
			switch {
			case strings.TrimSpace(h) == "":
				errs = append(errs, fmt.Sprintf("agents.subagent.network_hosts[%d] is empty", i))
			case strings.ContainsAny(h, "*?/"):
				// The broker matches EXACT host names, so a pattern would be a
				// silent no-op — the failure mode where a rule looks present and
				// admits nothing.
				errs = append(errs, fmt.Sprintf(
					"agents.subagent.network_hosts[%d] %q looks like a pattern; the allowlist matches exact host names only (e.g. api.example.com)", i, h))
			}
		}
	}

	// Mode selects the dispatch lane; an unknown value must not silently pick
	// one (the default is retained).
	switch strings.ToLower(strings.TrimSpace(cfg.Agent.SubAgent.Mode)) {
	case "", "retained", "shared":
	default:
		errs = append(errs, fmt.Sprintf(
			"agents.subagent.mode %q is not one of: retained, shared",
			cfg.Agent.SubAgent.Mode))
	}

	// World selects the dispatch world (yaah-ihfh.3). An unknown value must
	// not silently resolve to the host lane.
	switch strings.ToLower(strings.TrimSpace(cfg.Agent.SubAgent.World)) {
	case "", "auto", "worktree", "container":
	default:
		errs = append(errs, fmt.Sprintf(
			"agents.subagent.world %q is not one of: auto, worktree, container",
			cfg.Agent.SubAgent.World))
	}
	errs = append(errs, validateGrantSet("agents.subagent.grants", cfg.Agent.SubAgent.Grants)...)
	errs = append(errs, validateRetry("agents.subagent.retry", cfg.Agent.SubAgent.Retry)...)
	for role, rc := range cfg.Agent.SubAgent.Roles {
		errs = append(errs, validateGrantSet("agents.subagent.roles."+role+".grants", rc.Grants)...)
		if rc.Retry != nil {
			errs = append(errs, validateRetry("agents.subagent.roles."+role+".retry", *rc.Retry)...)
		}
		switch strings.ToLower(strings.TrimSpace(rc.World)) {
		case "", "auto", "worktree", "container":
		default:
			errs = append(errs, fmt.Sprintf(
				"agents.subagent.roles.%s.world %q is not one of: auto, worktree, container",
				role, rc.World))
		}
		backend := strings.ToLower(strings.TrimSpace(rc.Backend))
		switch backend {
		case "", "loop", "acp":
		default:
			errs = append(errs, fmt.Sprintf(
				"agents.subagent.roles.%s.backend %q is not one of: loop, acp",
				role, rc.Backend))
		}
		if backend == "acp" {
			if strings.TrimSpace(rc.ACPAgent) == "" {
				errs = append(errs, fmt.Sprintf(
					"agents.subagent.roles.%s: backend acp requires acp_agent", role))
			} else if _, ok := cfg.Agent.SubAgent.ACPAgents[rc.ACPAgent]; !ok {
				errs = append(errs, fmt.Sprintf(
					"agents.subagent.roles.%s.acp_agent %q is not declared in agents.subagent.acp_agents",
					role, rc.ACPAgent))
			}
			switch strings.ToLower(strings.TrimSpace(rc.World)) {
			case "worktree", "container":
				errs = append(errs, fmt.Sprintf(
					"agents.subagent.roles.%s: an acp backend cannot use world %q (no isolated workspace or proposal lane)",
					role, rc.World))
			}
		}
	}
	for name, agentCfg := range cfg.Agent.SubAgent.ACPAgents {
		if strings.TrimSpace(agentCfg.Command) == "" {
			errs = append(errs, fmt.Sprintf(
				"agents.subagent.acp_agents.%s.command is required", name))
		}
		if agentCfg.Cwd != "" && !filepath.IsAbs(agentCfg.Cwd) {
			errs = append(errs, fmt.Sprintf(
				"agents.subagent.acp_agents.%s.cwd must be absolute", name))
		}
		for _, entry := range agentCfg.Env {
			key, _, ok := strings.Cut(entry, "=")
			if !ok || key == "" {
				errs = append(errs, fmt.Sprintf(
					"agents.subagent.acp_agents.%s.env entry %q must be KEY=VALUE", name, entry))
			}
		}
	}

	// Sub-agent budget floors must be sane: non-negative, not above the
	// matching max in the same role config, and satisfiable within the
	// schema hard ceiling (subagent-turn-budget-floors §4.6).
	if cfg.Agent.SubAgent.DefaultMinToolTurns < 0 {
		errs = append(errs, "agents.subagent.default_min_turns must not be negative")
	}
	if cfg.Agent.SubAgent.DefaultMinToolTurns >= schemaMaxIterations {
		errs = append(errs, fmt.Sprintf(
			"agents.subagent.default_min_turns %d is unsatisfiable (hard ceiling %d)",
			cfg.Agent.SubAgent.DefaultMinToolTurns, schemaMaxIterations))
	}
	for role, rc := range cfg.Agent.SubAgent.Roles {
		if rc.MinToolTurns < 0 {
			errs = append(errs, fmt.Sprintf(
				"agents.subagent.roles.%s.min_turns must not be negative", role))
		}
		if rc.MinLoopCycles < 0 {
			errs = append(errs, fmt.Sprintf(
				"agents.subagent.roles.%s.min_iterations must not be negative", role))
		}
		if rc.MaxToolTurns > 0 && rc.MinToolTurns > rc.MaxToolTurns {
			errs = append(errs, fmt.Sprintf(
				"agents.subagent.roles.%s.min_turns %d exceeds max_turns %d",
				role, rc.MinToolTurns, rc.MaxToolTurns))
		}
		if rc.MaxLoopCycles > 0 && rc.MinLoopCycles > rc.MaxLoopCycles {
			errs = append(errs, fmt.Sprintf(
				"agents.subagent.roles.%s.min_iterations %d exceeds max_iterations %d",
				role, rc.MinLoopCycles, rc.MaxLoopCycles))
		}
		if rc.MinToolTurns >= schemaMaxIterations {
			errs = append(errs, fmt.Sprintf(
				"agents.subagent.roles.%s.min_turns %d is unsatisfiable (hard ceiling %d)",
				role, rc.MinToolTurns, schemaMaxIterations))
		}
	}

	// Quality gate validator roles must be non-empty strings.
	for role, validators := range cfg.Agent.QualityGates {
		if len(validators) == 0 {
			errs = append(errs, fmt.Sprintf(
				"agents.quality_gates.%s has no validator roles",
				role))
		}
	}

	// Workspace deny patterns must be valid filepath.Match globs — a
	// malformed pattern would otherwise fail open at match time and
	// leave the files the operator meant to protect accessible.
	for i, pattern := range cfg.Agent.Default.WorkspaceDenyPatterns {
		if _, err := filepath.Match(pattern, "probe"); err != nil {
			errs = append(errs, fmt.Sprintf(
				"agents.default.workspace_deny_patterns[%d] %q is not a valid glob pattern",
				i, pattern))
		}
	}

	// Workspace backend selection and its containerd settings.
	errs = append(errs, validateWorkspace(&cfg.Workspace, runtime.GOOS)...)
	errs = append(errs, validateSupervisor(cfg.Agent.Default)...)

	// MCP server configs: transport must be stdio or http.
	for name, srv := range cfg.MCPServers {
		switch srv.Transport {
		case "", "stdio", "http":
		default:
			errs = append(errs, fmt.Sprintf(
				"mcp_servers.%s.transport %q is invalid (must be stdio or http)",
				name, srv.Transport))
		}
		// Note: we do NOT hard-fail on missing command/url here. A
		// degenerate MCP entry (e.g. a placeholder) is a no-op at load
		// time; hard-failing would block session startup for configs
		// that previously started fine. The MCP loader handles this
		// with a clearer error when the server is actually used.
	}

	if len(errs) == 0 {
		return nil
	}
	return ValidationError{Errors: errs}
}

// validateWorkspace checks the workspace stanza's obligations (the
// isolated-workspace plan §1.1). goos is a parameter rather than a direct
// runtime.GOOS read so the platform rule is testable from any OS.
//
// An empty backend is accepted: Load normalizes it to the local default, and
// a hand-built Config that skipped Load defaults the same way at use time.
func validateWorkspace(w *WorkspaceConfig, goos string) []string {
	var errs []string

	switch w.Backend {
	case "", BackendLocal, BackendContainerd, BackendRemote, "yate":
	default:
		errs = append(errs, fmt.Sprintf(
			"workspace.backend %q is invalid (must be %s, %s or %s)",
			w.Backend, BackendLocal, BackendContainerd, BackendRemote))
	}

	// A hand-built Config (skipping Load's normalizeWorkspace) may still carry
	// the documented alias.
	if w.Backend == BackendRemote || w.Backend == "yate" {
		return append(errs, validateRemoteWorkspace(w)...)
	}

	if w.Backend == BackendContainerd {
		// The containerd backend needs a containerd daemon, which does not run
		// off-Linux. WSL2 qualifies exactly when yaah itself runs inside it
		// (GOOS=linux); a Windows-native yaah.exe cannot select this backend,
		// so the refusal keys on the client's platform, not on daemon presence.
		// Refuse at load, not at the first tool call mid-task.
		if goos != "linux" {
			errs = append(errs, fmt.Sprintf(
				"workspace.backend %q requires a Linux containerd daemon; %s cannot run one (native Linux or WSL2 required)",
				BackendContainerd, goos))
		}

		// A sandbox with no base filesystem has nothing to run.
		if w.Containerd.Image == "" {
			errs = append(errs, "workspace.containerd.image is required when workspace.backend is containerd")
		}
	} else if w.Containerd.Image == "" {
		// A local session ignores the stanza unless an image is set. When one
		// is, report-lane dispatches get per-dispatch container worlds
		// (yaah-ihfh.3), so the settings those containers would consume are
		// validated too. The platform rule is not applied: the session itself
		// runs on the host, and the dispatch lane is simply unavailable
		// off-Linux.
		return errs
	}

	// An empty fifo_dir survives load only when the yaah home did not
	// resolve absolutely (normalizeWorkspace refuses to inject a relative
	// default). Empty means the adapter's own root-only default — the
	// exact condition the fifo_dir default exists to avoid — so refuse it
	// here with the cause and both fixes named. Wiring validates before
	// the first sandbox starts, so this lands at session start, ahead of
	// the FIFO creation it would otherwise break at.
	if w.Containerd.FIFODir == "" {
		errs = append(errs, "workspace.containerd.fifo_dir is empty: the yaah home did not resolve to an absolute path; set an absolute $YAAH_HOME or an explicit workspace.containerd.fifo_dir")
	}

	// The FIFO directory is created client-side relative to the process
	// cwd if relative, which would scatter the task/exec FIFOs wherever
	// yaah happened to start; the socket address carries no such trap.
	if w.Containerd.FIFODir != "" && !filepath.IsAbs(w.Containerd.FIFODir) {
		errs = append(errs, fmt.Sprintf(
			"workspace.containerd.fifo_dir %q must be an absolute path", w.Containerd.FIFODir))
	}

	// The containment root must be an absolute path inside the sandbox —
	// a POSIX path, evaluated with the path package rather than filepath,
	// whose host-OS semantics would reject "/workspace" on Windows. The
	// workspace surface is POSIX by construction (workspace_sandbox.go uses
	// path.Join). "/" would silently scope the whole container — the
	// workspace surface exists to avoid exactly that — and a relative root
	// cannot resolve in-band.
	if w.Root == "" {
		errs = append(errs, "workspace.root is required when a container sandbox is configured (default: /workspace)")
	} else {
		// Clean first: the sandbox collapses aliases such as "//" or "/a/.."
		// when it resolves the workdir, so the rule must judge the value the
		// container will actually use, not the literal one.
		cleaned := path.Clean(w.Root)
		if !path.IsAbs(cleaned) {
			errs = append(errs, fmt.Sprintf("workspace.root %q must be an absolute path inside the sandbox", w.Root))
		}
		if cleaned == "/" {
			errs = append(errs, fmt.Sprintf("workspace.root %q would scope the whole container; choose a dedicated root (default: /workspace)", w.Root))
		}
	}

	return errs
}

// validateGrantSet checks one declared grant set: world-relative, clean,
// disjoint roots with a known access mode. Disjointness is enforced here
// because the jail's writable-root rules are additive — a read-only root
// nested inside a read-write root would be silently writable.
func validateGrantSet(key string, grants []GrantConfig) []string {
	var errs []string
	type norm struct {
		path string
		idx  int
	}
	var seen []norm

	for i, g := range grants {
		raw := strings.TrimSpace(g.Path)
		rel := strings.ReplaceAll(raw, "\\", "/")
		clean := path.Clean(rel)
		switch {
		case raw == "":
			errs = append(errs, fmt.Sprintf("%s[%d].path is required", key, i))
			continue
		case path.IsAbs(clean), rel != clean, clean == ".", clean == "..", strings.HasPrefix(clean, "../"):
			errs = append(errs, fmt.Sprintf("%s[%d].path %q must be a clean world-relative path", key, i, raw))
			continue
		}

		access := strings.ToLower(strings.TrimSpace(g.Access))
		if access != "readonly" && access != "readwrite" {
			errs = append(errs, fmt.Sprintf("%s[%d].access %q is not one of: readonly, readwrite", key, i, g.Access))
		}

		for _, prev := range seen {
			if clean == prev.path || strings.HasPrefix(clean, prev.path+"/") || strings.HasPrefix(prev.path, clean+"/") {
				errs = append(errs, fmt.Sprintf("%s[%d].path %q overlaps %s[%d].path %q — roots must be disjoint", key, i, clean, key, prev.idx, prev.path))
			}
		}
		seen = append(seen, norm{path: clean, idx: i})
	}
	return errs
}

// validateRetry checks one dispatch-retry stanza (yaah-dgkh). A retry policy
// that cannot be honored is refused at load rather than discovered as a
// dispatch that quietly never retried: a negative attempt count is a typo, and
// a negative wait is meaningless. 0 attempts is legal and means off — the same
// as 1 — because the decision doc's config shape spells it that way.
//
// The failure classes in `only` are NOT validated here: the taxonomy belongs to
// the dispatch core (internal/dispatch), which filters an unknown class out —
// a typo makes the policy narrower, never wider, so it cannot turn into an
// unintended retry.
func validateRetry(key string, r RetryConfig) []string {
	var errs []string
	if r.MaxAttempts < 0 {
		errs = append(errs, fmt.Sprintf(
			"%s.max_attempts %d must not be negative (0 and 1 both disable retry)", key, r.MaxAttempts))
	}
	if r.BackoffSecs < 0 {
		errs = append(errs, fmt.Sprintf("%s.backoff_secs must not be negative", key))
	}
	if r.MaxElapsedSeconds < 0 {
		errs = append(errs, fmt.Sprintf("%s.max_elapsed_seconds must not be negative", key))
	}
	return errs
}

// validateRemoteWorkspace checks workspace.backend: remote. Unlike raw
// containerd, it is valid on every client OS because the client never touches
// a containerd socket — it speaks yate's closed protocol to a Linux service.
func validateRemoteWorkspace(w *WorkspaceConfig) []string {
	var errs []string
	y := w.Yate

	// Containment root: absolute POSIX, never the whole container filesystem.
	if w.Root == "" {
		errs = append(errs, "workspace.root is required when workspace.backend is remote (default: /workspace)")
	} else {
		cleaned := path.Clean(w.Root)
		if !path.IsAbs(cleaned) {
			errs = append(errs, fmt.Sprintf("workspace.root %q must be an absolute path inside the remote workspace", w.Root))
		}
		if cleaned == "/" {
			errs = append(errs, fmt.Sprintf("workspace.root %q would scope the whole container; choose a dedicated root (default: /workspace)", w.Root))
		}
	}

	// Endpoint: either a local Unix socket or a loopback TCP address (the
	// latter is reached over an SSH port-forward into the VM).
	if y.UnixSocket != "" && y.Address != "" {
		errs = append(errs, "workspace.yate: set either address or unix_socket, not both")
	}
	if y.UnixSocket != "" {
		if !filepath.IsAbs(y.UnixSocket) {
			errs = append(errs, "workspace.yate.unix_socket must be an absolute path")
		}
	} else {
		if y.Address == "" {
			errs = append(errs, "workspace.yate.address is required when workspace.backend is remote (host:port of a local tunnel or loopback listener)")
		} else {
			host, port, err := net.SplitHostPort(y.Address)
			if err != nil || port == "" {
				errs = append(errs, fmt.Sprintf("workspace.yate.address %q must be host:port", y.Address))
			} else {
				ip := net.ParseIP(host)
				isLoopback := host == "localhost" || (ip != nil && ip.IsLoopback())
				if !isLoopback {
					// yate serve binds loopback only; non-loopback config here is a
					// misconfiguration that could point at an untrusted network peer.
					errs = append(errs, fmt.Sprintf("workspace.yate.address host %q must be loopback (reach yate via an SSH port-forward)", host))
				}
			}
		}
	}

	// Peer authentication: Unix sockets carry SO_PEERCRED identity; TCP needs
	// mTLS or an explicit insecure-loopback dev opt-in. Mirrors `yate serve`.
	if y.UnixSocket == "" {
		hasAnyCert := y.Cert != "" || y.Key != "" || y.CACert != ""
		hasFullMTLS := y.Cert != "" && y.Key != "" && y.CACert != ""
		if hasAnyCert && !hasFullMTLS {
			errs = append(errs, "workspace.yate: ca_cert, cert and key must all be set together for mTLS")
		} else if !hasFullMTLS && !y.InsecureLoopback {
			errs = append(errs, "workspace.yate: TCP remote workspace requires mTLS (ca_cert, cert, key) or insecure_loopback: true for local dev")
		}
	}

	// Pinned image digest: a client never supplies an image reference on Open,
	// only a sha256 digest the service attests against.
	if !validPinnedImageDigest(y.ImageDigest) {
		errs = append(errs, "workspace.yate.image_digest is required and must be a pinned sha256:<64 lowercase hex> digest")
	}

	if t := strings.TrimSpace(y.Timeout); t != "" {
		if d, err := time.ParseDuration(t); err != nil || d <= 0 || d > 24*time.Hour {
			errs = append(errs, "workspace.yate.timeout must be a positive Go duration of at most 24h (for example 10m)")
		}
	}
	return errs
}

func validPinnedImageDigest(s string) bool {
	const prefix = "sha256:"
	if !strings.HasPrefix(s, prefix) || len(s) != len(prefix)+64 {
		return false
	}
	for _, r := range s[len(prefix):] {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}
