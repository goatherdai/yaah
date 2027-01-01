package yaah

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/goatherdai/goatherd-runtime/sandbox/confinement"
	"github.com/goatherdai/goatherd-runtime/sandbox/egress"

	"github.com/goatherdai/yaah/internal/agent/runner"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/agent/supervision"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/cwdpath"
	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/memory"
)

func newAgentSession() (*agentSession, error) {
	return newAgentSessionWithOptions(sessionOptionsFromFlags(), false, false)
}

// defaultWorkspaceDenyPatterns blocks common secret files inside the
// workspace when agents.default.workspace_deny_patterns is unset
// (review finding S6). An explicit config list overrides this; an
// explicit empty list disables deny patterns entirely.
var defaultWorkspaceDenyPatterns = []string{
	".env",
	".env.*",
	"*.pem",
	"*.key",
	"id_rsa*",
	"id_ed25519*",
	"id_ecdsa*",
}

// workspaceSandboxStartTimeout bounds the isolated workspace's startup —
// the D5 image probe (its own throwaway sandbox), the session sandbox's
// Create, the D1 copy-in (one backend exec per file), and the baseline
// capture/rebind — so a wedged containerd daemon fails the session at
// startup instead of hanging it. Generous: a first-run image pull and a
// large working tree both happen inside this window.
const workspaceSandboxStartTimeout = 15 * time.Minute

// toolSpillDir is the single source for the tool-result spill directory.
// Both the parent loop (build_loop.go) and every sub-agent loop inherit
// it so oversized tool results land in one place. Sub-agents receive it
// via DelegateToolOpts.ToolSpillDir — internal/agent never reads config
// paths directly (finding C4).
func toolSpillDir() string {
	return filepath.Join(config.HomeDir(), "truncated")
}

// rolefileDirsMu guards the accumulated rolefile search directories.
// rebuildDefaultRoleRegistry appends a session's dirs and rebuilds the
// process-wide role registry as their union, so a later session build
// atomically swaps in a registry that still carries every dir earlier
// sessions contributed (multi-session ACP; a plain
// SetDefaultRoleRegistry per build would silently replace the old one).
var (
	rolefileDirsMu sync.Mutex
	rolefileDirs   []string
)

// rebuildDefaultRoleRegistry accumulates the session's rolefile search
// directories and rebuilds the process-wide role registry as built-ins
// plus the union of every directory seen so far, then swaps that in as
// the default.
func rebuildDefaultRoleRegistry(cwd string) {
	rolefileDirsMu.Lock()
	for _, dir := range runner.RoleSearchPaths(cwd) {
		dup := false
		for _, seen := range rolefileDirs {
			if seen == dir {
				dup = true
				break
			}
		}
		if !dup {
			rolefileDirs = append(rolefileDirs, dir)
		}
	}
	dirs := make([]string, len(rolefileDirs))
	copy(dirs, rolefileDirs)
	rolefileDirsMu.Unlock()

	// Same tolerance as the original per-build loader and the hot-reload
	// path: unreadable/on-missing dirs are skipped.
	reg := subagent.NewRoleRegistry()
	if files := runner.BuiltinRoleFiles(); files != nil {
		_ = reg.LoadBytes(files)
	}
	for _, dir := range dirs {
		// LoadDir itself tolerates missing dirs; other read errors are
		// skipped, as in the original per-build loader.
		_ = reg.LoadDir(dir)
	}
	subagent.SetDefaultRoleRegistry(reg)
}

// roleDirsUnion returns a copy of the accumulated union of every role
// search directory contributed so far, in contribution order.
func roleDirsUnion() []string {
	rolefileDirsMu.Lock()
	defer rolefileDirsMu.Unlock()
	dirs := make([]string, len(rolefileDirs))
	copy(dirs, rolefileDirs)
	return dirs
}

// unionRoleResolver rebuilds the process-wide role registry from built-ins
// plus the accumulated union of role directories instead of the dirs its
// caller passes. The registry is deliberately a cross-session union
// (rebuildDefaultRoleRegistry above): a reload from one session's
// search paths alone would evict every other session's contributions —
// a plain swap the accumulator comment calls out as the exact hazard.
// Raw user edits and role-tool mutations must therefore converge on the
// union too, so the role tool and the hot-reload watcher (both wired with
// this resolver) and the /reload-roles command (same helper directly)
// cannot shrink or ping-pong the registry; the second parameter is
// accepted for the tools.RoleResolver shape and documented unused.
type unionRoleResolver struct {
	runner.SubAgentRoleResolver
}

// ReloadRoles rebuilds from built-ins plus the accumulated union, ignoring
// the passed searchDirs (see the type comment for why that is correct here
// and wrong anywhere else).
func (unionRoleResolver) ReloadRoles(builtinFiles map[string][]byte, _ []string) error {
	return subagent.ReloadDefaultRoles(subagent.ReloadDefaultRolesOptions{
		BuiltinFiles: builtinFiles,
		SearchDirs:   roleDirsUnion(),
	})
}

// canonicalStoredCwd normalizes a session's working directory before it
// is persisted: the same canonicalization (absolute, symlink-resolved)
// the engine-level session registry and its filters apply, so stored
// rows and their filters always agree. Best-effort — an unresolvable
// path is stored as given rather than failing session creation.
func canonicalStoredCwd(cwd string) string {
	return cwdpath.CanonicalStored(cwd)
}

// newAgentSessionWithOptions creates an agent session. All CLI-flag and
// embedding inputs arrive via opts — no hidden package state. When
// skipMCP is true, MCP server subprocesses are not started (they consume
// CPU and make tview input sluggish on Windows). When skipOtel is true,
// OTel exporters are not initialised.
//
// The body is the seven construction stages in order (wiring_stages.go:
// loadConfig, buildWorkspace, buildToolRegistry, buildContainment,
// buildMCPSkills, buildLoopInfra, assemble) plus the startup ownership guard
// that releases a partially-built session. Every resource a stage acquires is returned to this
// function rather than cleaned up inside the stage, so the guard can close it
// no matter which later stage failed.
func newAgentSessionWithOptions(opts SessionOptions, skipMCP, skipOtel bool) (*agentSession, error) {
	lc, err := loadConfig(opts, skipOtel)
	if err != nil {
		return nil, err
	}

	// Startup ownership: every resource the stages below create is ours until
	// the returned session takes it over. Any error return must close what was
	// opened — a failed startup that leaves OTel exporters, MCP subprocesses,
	// or a SQLite handle alive accumulates across startup retries.
	// sessionHandedOff flips only on the success path; the closer below runs
	// on every other return.
	//
	// The stage results are declared here (not at their call sites) so the
	// guard can close a partially-built session no matter which later stage
	// failed: a stage assigns its result before it returns, error or not. Each
	// holder carries one startup resource the guard must release —
	// supervisorSvc (adoption plan B1) owns a drain goroutine and a bus
	// subscription, egressBroker (Plan 7 Phase 3) owns a listener and a
	// goroutine, and db is the SQLite handle.
	var (
		ws         *workspaceStage
		toolsStage *toolRegistryStage
		mcpStage   *mcpSkillsStage
		loopStage  *loopInfraStage
	)
	sessionHandedOff := false
	defer func() {
		if sessionHandedOff {
			return
		}
		if loopStage != nil && loopStage.supervisorSvc != nil {
			loopStage.supervisorSvc.Close()
		}
		// The reaper closes unconditionally (yaah-95ri.6): it runs whether
		// or not the supervisor engine started, so nesting its shutdown
		// under the service guard leaked the goroutine on engine-less
		// sessions.
		if loopStage != nil && loopStage.reaper != nil {
			loopStage.reaper.Close()
		}
		// The role watcher's Close is idempotent and joined, so a
		// handed-off session closing it again is safe.
		if loopStage != nil && loopStage.roleWatcher != nil {
			loopStage.roleWatcher.Close()
		}
		if loopStage != nil && loopStage.egressBroker != nil {
			loopStage.egressBroker.Stop()
		}
		if lc.otelShutdown != nil {
			lc.otelShutdown(context.Background())
		}
		if mcpStage != nil {
			for _, c := range mcpStage.mcpClients {
				c.Close()
			}
		}
		if toolsStage != nil && toolsStage.db != nil {
			toolsStage.db.Close()
		}
	}()

	ws, err = buildWorkspace(lc.cfg, opts)
	if err != nil {
		return nil, err
	}
	// Session store (yaah-21uk.9): opened before the persona resolves,
	// so a resumed session can read its stored persona name — the
	// resolution has to exist before buildToolRegistry shapes the belt
	// from it, and the open is what makes the read possible that early.
	// Same warn-and-continue posture the open had inside
	// buildToolRegistry: a store that will not open only disables
	// persistence, so the nil store hands every reader its degradation
	// path (config-default persona, no transcript persistence).
	store, dberr := memory.OpenDefault()
	if dberr != nil {
		slog.Warn("db open failed, persistence disabled", "err", dberr)
		store = nil
	}
	// The store counts embed failures through its own EmbedFailureRecorder
	// port; binding it to the telemetry counter is the composition root's
	// job, because internal/memory must not import internal/observability.
	// Nil-safe: with no store there is no port to bind.
	attachEmbedFailureRecorder(store)
	// Effective orchestrator persona (yaah-21uk D4): resolve the
	// session's persona against the registry buildWorkspace just
	// rebuilt — agents.default.agent on a fresh session, the stored
	// sessions.persona name on a resume (yaah-21uk.9: the persona is
	// selection state, so a config-default change never rewrites an
	// existing session). A configured-but-missing or delegate-only name
	// warns and falls back to the built-in "build" persona — OpenCode
	// semantics, never a session failure. buildMCPSkills binds the
	// resolved body into the system prompt (yaah-21uk.6); the build
	// persona's empty body leaves the prompt byte-identical, and a
	// resumed session discards the re-assembled prompt entirely — its
	// persisted SystemPrompt wins byte-for-byte, while the restored
	// persona drives the budget and belt seams. buildToolRegistry takes
	// the same persona and narrows the session's tool belt to its
	// tools (yaah-21uk.7).
	lc.persona = engine.ResolveSessionPersonaFor(store, opts.ResumeSessionID, lc.cfg)
	// The mode axis default (decouple plan Phase 1): read from
	// agents.default.mode, not the persona — read-only-ness is session
	// state, not a persona property.
	lc.readOnly = engine.ResolveReadOnlyMode(lc.cfg)
	// Persona routing (parity W1, yaah-21uk.15): the persona file's
	// provider/model override agents.default when set — including the
	// live provider instance, so resume re-derives routing from the
	// stored persona as well.
	route := engine.PersonaRouteFor(lc.cfg, lc.persona.Persona)
	if route.Provider != nil {
		lc.provider = route.Provider
		// The config default's provider already got this warning in
		// loadConfig; a persona that routes elsewhere needs its own, or a
		// caching-enabled session silently caches nothing on that provider.
		if route.ProviderName != engine.ResolveProviderName(lc.cfg) {
			engine.WarnPromptCachingNotOptedIn(lc.cfg, route.ProviderName, lc.provider)
		}
	}
	lc.providerName, lc.modelName = route.ProviderName, route.ModelName
	// Session model pick (parity W4): the creation-time resolution and
	// the picks a mid-session model or persona switch wrote all ride the
	// row; on a resume the stored pick overrides the re-derived routing
	// in full — provider, model, and the live provider instance. The
	// posture mirrors engine.PersonaRouteFor: an unusable pick provider (defined
	// in config but missing a key/URL, or dropped entirely) warns and
	// keeps the ROUTE's instance and names — never a nil main provider
	// with switched names — and a pre-W4 bare name is no pick at all.
	// Either way resume resolves a route exactly as today's config and
	// persona files imply.
	if opts.ResumeSessionID != "" {
		applyStoredModelPick(lc, route, store, opts.ResumeSessionID)
	}
	if toolsStage, err = buildToolRegistry(lc.cfg, opts, ws, lc.persona.Persona, store); err != nil {
		return nil, err
	}
	// The containment substrate comes after the registry and its gates: starting
	// a containerd sandbox is the one expensive, externally visible side effect
	// of a session build, so a failed registry or gate build must not create a
	// container only to destroy it. buildContainment installs exactly one
	// substrate and hands it to the registry.
	err = buildContainment(lc.cfg, opts, ws, toolsStage)
	// The sandbox startup bound lives exactly as long as the build did when
	// this was one function body, including the failing-startup path, where the
	// original's defer still cancelled it. Guarded: a (nil, err) return from a
	// stage must not panic here, and ws is non-nil on every path they return.
	if ws != nil {
		defer ws.cancelStart()
	}
	if err != nil {
		return nil, err
	}
	// Every error return below destroys the sandbox instead of leaking a
	// container for the lifetime of the daemon's namespace — bounded, like
	// every other teardown, so a wedged daemon cannot also hang a failed
	// startup on its way out. ws.teardownHandled stands the guard down once
	// the sandbox is destroyed by an error branch (assemble's SetWorkspace
	// gate) or handed to the session (success — close() destroys it), so no
	// error return leaks a container and one failure is never reported on two
	// channels.
	if ws.sessionSandbox != nil {
		defer func() {
			if !ws.teardownHandled {
				destroyCtx, cancelDestroy := context.WithTimeout(context.Background(), workspaceSandboxDestroyTimeout)
				defer cancelDestroy()
				if derr := ws.sessionSandbox.Destroy(destroyCtx); derr != nil {
					slog.Warn("workspace sandbox teardown after failed session start", "err", derr)
				}
			}
		}()
	}

	if mcpStage, err = buildMCPSkills(lc.cfg, opts, lc, ws, toolsStage, skipMCP); err != nil {
		return nil, err
	}
	if loopStage, err = buildLoopInfra(lc.cfg, opts, lc, ws, toolsStage, mcpStage); err != nil {
		return nil, err
	}
	sess, err := assemble(lc, opts, ws, toolsStage, mcpStage, loopStage)
	if err != nil {
		return nil, err
	}

	// The session owns everything created above from here: close() will
	// destroy the sandbox, and neither startup guard must touch the
	// session's resources again.
	ws.teardownHandled = true
	sessionHandedOff = true

	return sess, nil
}

// supervisorSvcGuardCheck extracts the blocking pre-dispatch check
// (adoption plan B2) from the session's supervisor service. A nil
// service — tracing off, the engine disabled, or a startup that never
// reached the goatherd branch — means no guard: every sub-agent call
// dispatches, byte-identical to a tracing-off session.
func supervisorSvcGuardCheck(svc *supervision.Service) func(ownerID, toolName, argsJSON string) string {
	if svc == nil {
		return nil
	}
	return svc.GuardCheck()
}

// supervisorSvcCaptureLost extracts the lost-observation reporter from
// the session's supervisor service: a sub-agent call whose trace capture
// could not be written is reported to it, so the advisory rules still
// classify the call conservatively instead of falling silent. A nil
// service — tracing off, the engine disabled, or a startup that never
// reached the goatherd branch — yields nil, and the middleware reports
// nothing (the pre-reporter behavior).
func supervisorSvcCaptureLost(svc *supervision.Service) func(ownerID, toolName string) {
	if svc == nil {
		return nil
	}
	return svc.NoteLostCapture
}

// supervisorSvcShellAllowlistRec extracts the recorder that keeps a
// role-allowlist refusal legible (the role_shell_allowlist rule) from
// the session's supervisor service — the status firing and the trace
// fact the global guard's denials already get. A nil service — tracing
// off, or a startup that never reached the goatherd branch — yields a
// nil recorder: the refusal still denies, it simply leaves no detail
// behind, which is the pre-recorder wiring.
func supervisorSvcShellAllowlistRec(svc *supervision.Service) supervision.DenyRecorder {
	if svc == nil {
		return nil
	}
	return svc.ShellAllowlistDenyRecorder()
}

// wireSubAgentNetwork lowers agents.subagent.network into the confinement policy
// a confined dispatch carries, starting the session's egress broker when the mode
// calls for one. The broker is returned so its owner can stop it; nil otherwise.
//
// The two restrictive modes are only meaningful with confinement: the rule lives
// in the jail, so a configuration that would not jail the dispatch is REFUSED at
// dispatch time (and reported by doctor) rather than silently dropped. Starting
// the broker here is unconditional so the port is known before any dispatch; the
// dispatch is where the contradiction is caught, with the config in hand.
func wireSubAgentNetwork(sc config.SubAgentConfig) (confinement.NetworkPolicy, *egress.Broker, error) {
	// The broker comes first: its port is what the policy pins to. The mapping
	// itself lives in the runner (one copy, next to the code that applies it).
	if !strings.EqualFold(strings.TrimSpace(sc.Network), "broker") {
		np, err := runner.SubAgentNetworkPolicy(sc.Network, 0)
		return np, nil, err
	}

	broker := egress.NewBroker(egress.AllowHosts(normalizeBrokerHosts(sc.NetworkHosts)...))
	port, err := broker.Start()
	if err != nil {
		return confinement.NetworkPolicy{}, nil, fmt.Errorf("agents.subagent.network: start the egress broker: %w", err)
	}
	np, err := runner.SubAgentNetworkPolicy(sc.Network, port)
	if err != nil {
		broker.Stop()
		return confinement.NetworkPolicy{}, nil, err
	}
	slog.Info("sub-agent egress broker started", "port", port, "allow_hosts", len(sc.NetworkHosts))
	return np, broker, nil
}

// normalizeBrokerHosts puts allowlist entries into the form the broker matches
// against (see egress.normalizeHost), so a padded, upper-cased or
// trailing-dot entry does exactly what it looks like. Without this an exact-host
// allowlist silently never matches.
func normalizeBrokerHosts(hosts []string) []string {
	return dispatch.NormalizeBrokerHosts(hosts)
}

// retainedLaneActive decides whether NewDelegateTool should build the retained
// runtime. A local session additionally needs a capturable root sandbox; a
// container session's root is pure-causal, and its report-lane siblings come
// from the session container, so retainCapable does not apply there.
func retainedLaneActive(mode string, retainCapable, containerSession bool) bool {
	if !retainedMode(mode) {
		return false
	}
	return containerSession || retainCapable
}

// retainedMode reports whether agents.subagent.mode selects the retained-run
// lane for delegate (Plan 7 Phase 2). The default (empty) is retained —
// the parity default; "shared" is the explicit opt-out.
func retainedMode(mode string) bool {
	return !strings.EqualFold(strings.TrimSpace(mode), "shared")
}
