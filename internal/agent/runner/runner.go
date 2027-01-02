// Package runner wires sub-agent execution: it builds the per-role tool
// registries, resolves provider/model/timeout/iteration budgets, assembles
// the sub-agent system prompt, and constructs the top-level DelegateTool that
// the planner uses to spawn sub-agents.
//
// This is a composition layer over the agent loop (internal/agent), the
// tool registry (internal/tools), role profiles (internal/subagent),
// config, memory, and prompts. It also provides the SubAgentRoleResolver
// adapter that bridges subagent's RoleRegistry to the
// tools.RoleResolver interface, so the tools package never needs to import
// subagent directly.
//
// The package is split by concern: this file holds the delegate entry point
// (DelegateToolOpts/NewDelegateTool); task_runner.go the per-dispatch task
// runner construction, with task_runner_opts.go the shared option state,
// dispatch_route.go the provider/model chain, dispatch_acp.go the external
// backend path, dispatch_id.go the dispatch identity, dispatch_bridge.go the
// supervision bridge, dispatch_run.go the loop sequence, supervised_start.go
// the supervised start gate, and revert.go the rollback substrate;
// registry.go the per-role tool registry; subagent_prompt.go
// the system prompt; scope.go the scope tree; budget.go the timeout and
// iteration/turn adapters; usage.go the trace facts; confinement.go the
// jail/egress posture; delegate_roles.go role discovery; retained_context.go
// the trace substrate binding; checkpoint.go and
// role_resolver.go their own adapters.
package runner

import (
	"context"
	"log/slog"
	"os"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/goatherd-runtime/sandbox/confinement"
	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/coop"
	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/providerhealth"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/tools"
)

// DelegateToolOpts carries everything NewDelegateTool needs. A struct beats a
// 20-parameter constructor: new sub-agent knobs no longer grow the
// signature, and call sites read as keyed literals (finding C3).
type DelegateToolOpts struct {
	Provider     agent.Provider
	ProviderName string
	// Breaker is shared with the parent loop and every sibling dispatch.
	Breaker          *providerhealth.Registry
	SystemPrompt     string
	ModelName        string
	DB               *memory.DB
	SessionID        string
	SubAgentProvider agent.Provider
	SubAgentModel    string
	SubCfg           config.SubAgentConfig
	RoleNames        []string
	// RoleRegistry is the SESSION's role registry (yaah-1000), built by the
	// composition root from that session's own role search directories plus
	// the built-in role files. Every role lookup on the dispatch path —
	// profile, guidance, timeout, schema descriptions — reads it; the
	// process-wide default registry is never consulted, so sessions cannot
	// leak roles or personas into each other's dispatches.
	RoleRegistry     *subagent.RoleRegistry
	OtelEnabled      bool
	OtelVerbose      bool
	Tracker          *tools.ConflictTracker
	EstimateFactor   float64
	SubContextWindow int
	OutputLimit      int
	ProviderMap      map[string]config.Provider
	Defaults         config.Defaults

	// ToolSpillDir is where oversized sub-agent tool results spill to
	// disk. The composition root passes the same directory it injected
	// into the parent loop's LoopConfig so both share one spill home.
	ToolSpillDir string

	PathValidator *tools.PathValidator

	// Workspace, when non-nil, is the isolated session's sandbox
	// workspace: sub-agents inherit it (plan §1.3, decision D2) so their
	// tools run inside the session's container instead of on the host.
	// Mutually exclusive with PathValidator — the wiring installs
	// exactly one substrate per session.
	Workspace tools.Workspace

	// WorkspaceRoot is the session workspace root on the host: the containment
	// root when one is configured, the session cwd otherwise. It is handed to
	// the delegate tool so every dispatch prompt can be rewritten from the
	// parent's absolute spelling to a repo-relative one — a sub-agent's file
	// tools are rooted at its dispatch world, not at the session. Empty leaves
	// prompts untouched.
	WorkspaceRoot string

	// RootScopeID is the session's goatherd root scope (goatherd-adoption
	// plan D1): sub-agent scopes fork from it, so the supervisor's scope
	// tree mirrors the dispatch tree. Empty when tracing is off or the
	// root could not be created — the runner then falls back to a flat
	// per-dispatch scope, the pre-plan behaviour.
	RootScopeID string

	// Runs is the session's supervision run registry (adoption plan A2):
	// the runner registers each dispatch's steering channel under its
	// scope ID so supervisor inject reaches the loop. Nil when tracing
	// is off.
	Runs *supervision.Registry

	// ScopeManager is the session's scope registry (plan 07, H4):
	// sub-agent scopes fork through it. Nil when tracing is off.
	ScopeManager *goatherd.ScopeManager

	// MaxDispatchScopes caps concurrently ACTIVE dispatch scopes; 0 =
	// jobs.DefaultMaxDispatchScopes (yaah-95ri.4).
	MaxDispatchScopes int

	// ResumedScopes is the scope-ID set startup recovery re-admitted from
	// the trace (yaah-95ri.7). They hold no loop in this process, so the
	// dispatch cap must not count them (jobs.DispatchScopeCount) — dead
	// work from a crashed run must never refuse a live dispatch. Nil when
	// no recovery adopted anything.
	ResumedScopes map[string]bool

	// TraceStore is the session's Goatherd trace store (plan 07, H4):
	// the sub-agent loops' goatherd_trace middleware writes through it.
	// Nil when tracing is off.
	TraceStore pipeline.TraceSink

	// Transcripts reads a durable attempt transcript back by fact id, which is
	// what a continue_from dispatch reseeds from (yaah-szyp). It is the concrete
	// store reader, separate from TraceStore above because the sink can only
	// append: reading a transcript needs the store's read API. Nil leaves
	// continue_from refused with its own message.
	Transcripts dispatch.TranscriptSource

	// TraceProfile renders the sub-agent trace profile a failed dispatch's
	// error is enriched with, reading the same trace store as TraceStore and
	// Transcripts. Injected from the composition root because opening and
	// reading the store is the composition root's responsibility — the runner
	// never opens one itself (yaah-jft9). Nil leaves the error unenriched.
	TraceProfile func(ctx context.Context, sessionID string) string

	// GuardCheck is the supervision service's blocking pre-dispatch
	// check (adoption plan B2), passed through to every sub-agent loop's
	// pipeline: a non-empty reason denies the tool call before
	// execution. Nil when tracing is off or the guard is disabled.
	GuardCheck func(ownerID, toolName, argsJSON string) string

	// ShellGuardDenyRec, when non-nil, records a refusal the dispatching
	// role's own allowlist made, so the per-role deny path is as legible
	// on the supervision status and trace surfaces as the global
	// guard's. Nil records nothing; every verdict is unchanged.
	ShellGuardDenyRec supervision.DenyRecorder

	// CaptureLost, when non-nil, is told about a sub-agent call whose
	// trace capture could not be written: the sub-agent loop's
	// goatherd_trace middleware reports the loss and the supervision
	// service re-classifies the call conservatively (a write whose
	// file_existed never landed must not pass silently). Nil — tracing
	// off, or supervision off — reports nothing.
	CaptureLost func(ownerID, toolName string)

	// ResolveProviderByName translates a configured provider name into a
	// live agent.Provider. Injected from the cmd layer because provider
	// construction (makeProvider) belongs with the rest of the CLI wiring.
	ResolveProviderByName func(map[string]config.Provider, string) agent.Provider

	// ResolveTaskRunner resolves a backend/agent name to a sub-agent runner.
	// Injected from the composition root; nil leaves only the in-process loop.
	ResolveTaskRunner func(backend, agent string) tools.TaskRunner

	// Retain enables the retained-run lane for delegate (Plan 7 Phase 2):
	// each dispatch runs in an isolated worktree and returns a sealed proposal
	// the orchestrator settles. RetainedRepoPath / RetainedWorktreeRoot /
	// RetainedBootstrap are resolved from the retained_* config keys — they
	// provision the worktree.
	Retain               bool
	RetainedRepoPath     string
	RetainedWorktreeRoot string
	RetainedBootstrap    string

	// WorkUnitID and its paths bind the retained lane to the isolated root
	// worktree of a work unit. When set, they override the session's
	// retained_* values: sub-agent scopes fork from the work unit's root
	// scope, proposals are cut from its worktree, and runner defaults resolve
	// against it instead of the process cwd.
	WorkUnitID           string
	WorkUnitRepoPath     string
	WorkUnitWorktreeRoot string
	WorkUnitRootScopeID  string

	// WorkUnits, when non-nil, holds every work unit provisioned for the
	// session. NewDelegateTool builds a retained runtime for each unit and
	// installs it on the manager, so a dispatch's work_unit argument can
	// select a different root without rebuilding the tool.
	WorkUnits *dispatch.WorkUnitManager

	// SubNetwork is the egress posture for confined dispatches (Plan 7 Phase 3),
	// lowered from agents.subagent.network with the session broker's port (see
	// SubAgentNetworkPolicy). The zero value means allow_all — the config
	// default; the composition root passes an explicit policy either way.
	SubNetwork confinement.NetworkPolicy

	// Supervised runs dispatch through the supervised path (design §4.2,
	// yaah-ugtl): a shared-lane dispatch is upgraded to the report lane so it
	// is revertable by construction, and the runner refuses to start a
	// dispatch whose pre-run capture failed. False (the default) is the
	// historical behavior.
	Supervised bool

	// RequireReversible refuses a supervised dispatch whose workspace this
	// dispatch cannot roll back (supervisor.require_reversible). Only ever
	// narrows a supervised dispatch; with supervision off nothing reads it.
	RequireReversible bool

	// DispatchWorlds is the per-dispatch container setup (yaah-ihfh.3). Non-nil
	// only in a host session that can offer a container world: the retained
	// runtime then creates one per report dispatch, and the runner runs the
	// sub-agent's tools inside it. Nil leaves every dispatch on the worktree
	// (or the session's own substrate).
	DispatchWorlds *dispatch.DispatchWorlds

	// SuperviseRun is host-side supervision's start seam (yaah-0nbb, design
	// §4.8): headless mode's composition root supplies it, and the runner calls
	// it once per dispatch when the supervision bridge is live and the
	// supervised start gate has passed. Nil — the default, and what policy none
	// and policy agent get — means nothing host-side watches the dispatch.
	SuperviseRun SuperviseRunHook

	// CoopBus, when non-nil, is the session's worker-to-worker relay
	// (yaah-cny5): every dispatch whose role names `relay` joins it and can
	// coordinate with the other workers of this session. The composition root
	// leaves it nil — NewDelegateTool creates one per session when
	// agents.subagent.coop is on — and a test injects it to drive the arm
	// without config. Nil WITH coop off is the default posture: no relay at
	// all.
	CoopBus *coop.Bus
}

// NewDelegateTool builds the planner's DelegateTool: it resolves the advertised
// role names/descriptions and returns a DelegateTool whose Runner is a
// makeTaskRunner closure bounded to one level of nesting.
func NewDelegateTool(opts DelegateToolOpts) *tools.DelegateTool {
	// The coop relay (yaah-cny5): one bus per session, owned here, created only
	// when the session asked for the arm. A per-call bus would give each
	// dispatch an empty relay, which is the one thing a relay cannot be.
	coopBus := opts.CoopBus
	if coopBus == nil && opts.SubCfg.Coop {
		coopBus = coop.NewBus()
	}
	// Shared mode has no retained runtimes to route to; installing the
	// manager there would make every delegate call fail in selectWorkUnit.
	if !opts.Retain {
		opts.WorkUnits = nil
	}
	// Sub-agent spawning depth is hard-coded at 1: the top-level agent
	// can spawn one level of sub-agents; sub-agents cannot spawn further
	// sub-agents (remainingDepth reaches 0).
	depth := 1
	defaults := opts.Defaults
	rootScopeID := opts.RootScopeID
	repoPath := opts.RetainedRepoPath
	worktreeRoot := opts.RetainedWorktreeRoot
	if opts.WorkUnitID != "" {
		defaults.RetainedRepoPath = opts.WorkUnitRepoPath
		defaults.RetainedWorktreeRoot = opts.WorkUnitWorktreeRoot
		rootScopeID = opts.WorkUnitRootScopeID
		repoPath = opts.WorkUnitRepoPath
		worktreeRoot = opts.WorkUnitWorktreeRoot
	}
	runnerOpts := taskRunnerOpts{
		provider:              opts.Provider,
		providerName:          opts.ProviderName,
		breaker:               opts.Breaker,
		systemPrompt:          opts.SystemPrompt,
		modelName:             opts.ModelName,
		db:                    opts.DB,
		parentSession:         opts.SessionID,
		subCfg:                opts.SubCfg,
		coop:                  coopBus,
		subNetwork:            opts.SubNetwork,
		subAgentProvider:      opts.SubAgentProvider,
		subAgentModel:         opts.SubAgentModel,
		OtelEnabled:           opts.OtelEnabled,
		OtelVerbose:           opts.OtelVerbose,
		tracker:               opts.Tracker,
		estimateFactor:        opts.EstimateFactor,
		subContextWindow:      opts.SubContextWindow,
		outputLimit:           opts.OutputLimit,
		providerMap:           opts.ProviderMap,
		defaults:              defaults,
		toolSpillDir:          opts.ToolSpillDir,
		pathValidator:         opts.PathValidator,
		workspace:             opts.Workspace,
		rootScopeID:           rootScopeID,
		runs:                  opts.Runs,
		scopeManager:          opts.ScopeManager,
		maxDispatchScopes:     opts.MaxDispatchScopes,
		resumedScopes:         opts.ResumedScopes,
		traceStore:            opts.TraceStore,
		traceProfile:          opts.TraceProfile,
		guardCheck:            opts.GuardCheck,
		guardDenyRec:          opts.ShellGuardDenyRec,
		captureLost:           opts.CaptureLost,
		resolveProviderByName: opts.ResolveProviderByName,
		resolveTaskRunner:     opts.ResolveTaskRunner,
		requireReversible:     opts.RequireReversible,
		superviseRun:          opts.SuperviseRun,
		workUnitRuntime: func(id string) (string, config.Defaults, bool) {
			if opts.WorkUnits == nil {
				return "", config.Defaults{}, false
			}
			unit, err := opts.WorkUnits.Lookup(id)
			if err != nil || unit == nil {
				return "", config.Defaults{}, false
			}
			unitDefaults := defaults
			unitDefaults.RetainedRepoPath = unit.Unit.RootWorktree
			unitDefaults.RetainedWorktreeRoot = unit.Unit.WorktreeRoot
			return unit.RootScopeID, unitDefaults, true
		},
	}
	// roles is the session's own role registry, the one every role lookup on
	// the dispatch path reads (yaah-1000). Assigned after the literal so the
	// option set still reads as one block; immutable from here on.
	runnerOpts.roles = opts.RoleRegistry
	runnerFn := makeTaskRunner(runnerOpts, depth)

	// Runner-side lifecycle events (yaah-waxn.10): the closure above reports
	// model/usage/world through context-installed sinks when its caller is a
	// reporter — the loop's setupSubAgent and the background Launch both mark
	// their contexts — so the decorator emits only for callers that take the
	// runner directly (review_panel passes, a proposal continue/fork): one
	// rt-N start/end pair through the late-bound session sink. The decorated
	// closure is what every holder sees — the tool, the retained runtime the
	// proposal tool re-runs through, and anything wired from tool.Runner.
	runnerEvents := &jobs.RunnerEventSink{}
	runnerFn = decorateRunnerEvents(runnerFn, runnerEvents)

	tool := &tools.DelegateTool{
		Runner:           runnerFn,
		RunnerEvents:     runnerEvents,
		ResolveTimeout:   subAgentTimeoutResolver(opts.RoleRegistry, opts.SubCfg),
		Delegatable:      opts.RoleRegistry.DelegatableRole,
		RoleNames:        opts.RoleNames,
		RoleDescriptions: RoleDescriptionsFor(opts.RoleRegistry, opts.RoleNames),
		Tracker:          opts.Tracker,
		Supervised:       opts.Supervised,
		WorkspaceRoot:    opts.WorkspaceRoot,
		WorkUnitID:       opts.WorkUnitID,
		WorkUnits:        opts.WorkUnits,
		// The tool enforces the half of supervisor.require_reversible the
		// runner cannot see: the per-call `revertable: false` opt-out
		// (yaah-ugtl review, finding M2). Same value, one wiring site.
		RequireReversible: opts.RequireReversible,
	}
	// The relay's transcript has to be readable after the run, so the tool —
	// the handle the composition root already holds — is where the bus is
	// recorded. Off the arm the accessor answers nil, which is the honest
	// answer: there was no relay to measure (yaah-cny5).
	tool.SetCoopBus(coopBus)
	// Retained mode (Plan 7 Phase 2): route delegate through the
	// retained-run lane. It needs a scope manager and a root scope to fork from;
	// without them the tool stays on the direct lane rather than failing each
	// dispatch.
	if opts.Retain && opts.ScopeManager != nil && rootScopeID != "" {
		// One proposal registry per constructed runtime, so isolation is a
		// property of construction: any composition path that builds the tool
		// gets its own registry, and startRetainedRun refuses one without it
		// (yaah-yox). The caller hands this same registry to ProposalTool.
		//
		// Container proposals persist their manifest and host basis under
		// <repo>/.yaah/proposals. Rehydrate this session's entries so a
		// restart does not strand a sealed proposal; bad artifacts are
		// reported and skipped rather than guessed at.
		if repoPath == "" {
			repoPath, _ = os.Getwd()
		}
		proposals, warnings := dispatch.LoadProposalRegistry(repoPath, opts.ScopeManager, rootScopeID, opts.SessionID)
		for _, warning := range warnings {
			slog.Warn("proposal rehydration", "warning", warning)
		}
		tool.Retained = &tools.RetainedRuntime{
			Runner:            runnerFn,
			RepoPath:          repoPath,
			WorkUnitID:        opts.WorkUnitID,
			ScopeManager:      opts.ScopeManager,
			MaxDispatchScopes: opts.MaxDispatchScopes,
			ResumedScopes:     opts.ResumedScopes,
			RootScopeID:       rootScopeID,
			SessionID:         opts.SessionID,
			WorktreeRoot:      worktreeRoot,
			WorktreeBootstrap: opts.RetainedBootstrap,
			Proposals:         proposals,
			Transcripts:       opts.Transcripts,
			RoleRegistry:      opts.RoleRegistry,
			World:             opts.SubCfg.World,
			WorldForRole: func(role string) string {
				if rc, ok := opts.SubCfg.Roles[role]; ok {
					return rc.World
				}
				return ""
			},
			Containment:  opts.SubCfg.Containment,
			Network:      opts.SubCfg.Network,
			NetworkHosts: append([]string(nil), opts.SubCfg.NetworkHosts...),
			Grants:       opts.SubCfg.Grants,
			GrantsForRole: func(role string) []config.GrantConfig {
				if rc, ok := opts.SubCfg.Roles[role]; ok {
					return rc.Grants
				}
				return nil
			},
			// The dispatch-boundary retry policy (yaah-dgkh): the global
			// stanza, unless the role declares its own — an override replaces
			// the whole policy rather than merging into it, so a role can
			// switch retry off under a global `max_attempts: 3`.
			Retry: opts.SubCfg.Retry,
			RetryForRole: func(role string) (config.RetryConfig, bool) {
				if rc, ok := opts.SubCfg.Roles[role]; ok && rc.Retry != nil {
					return *rc.Retry, true
				}
				return config.RetryConfig{}, false
			},
			// A per-dispatch container world is offerable only where the
			// composition root wired its setup; the ladder then decides per
			// lane what may actually use it (yaah-ihfh.3).
			ContainerWorlds: opts.DispatchWorlds != nil,
			DispatchWorlds:  opts.DispatchWorlds,
		}
		// Before the runtime is copied into the dispatch paths: every copy
		// must share one in-flight live set (yaah-95ri.6).
		tool.Retained.EnsureInFlight()
		// One runtime per work unit, sharing the in-flight live set. The
		// default runtime above is the single-unit fallback and the first
		// registered unit uses the same paths.
		if opts.WorkUnits != nil {
			for _, unit := range opts.WorkUnits.List() {
				if unit.Unit.RootWorktree == "" {
					continue // unit info not supplied by this composition root
				}
				runtime := *tool.Retained
				runtime.RepoPath = unit.Unit.RootWorktree
				runtime.WorktreeRoot = unit.Unit.WorktreeRoot
				runtime.RootScopeID = unit.RootScopeID
				runtime.WorkUnitID = unit.UnitID
				runtime.Proposals = unit.Proposals
				if err := opts.WorkUnits.SetRuntime(unit.UnitID, &runtime); err != nil {
					slog.Warn("work unit runtime registration", "unit", unit.UnitID, "err", err)
				}
			}
		}
	}
	return tool
}
