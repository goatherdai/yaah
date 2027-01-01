package runner

// task_runner_opts.go holds the per-dispatch option state: the shared
// construction inputs every makeTaskRunner closure captures, and the
// shadow/merge helpers that derive one dispatch's copy from them.

import (
	"context"
	"time"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/goatherd-runtime/sandbox/confinement"
	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/coop"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/providerhealth"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/tools"
)

// taskRunnerOpts holds the shared state needed to build sub-agent loops.
// It is captured by every makeTaskRunner closure so nested sub-agents
// (planner -> worker) inherit the same provider, prompt base, and config.
type taskRunnerOpts struct {
	provider agent.Provider
	// providerName labels the planner's provider in sub-agent error
	// envelopes when no explicit sub-agent provider is configured.
	providerName  string
	breaker       *providerhealth.Registry
	systemPrompt  string
	modelName     string
	db            *memory.DB
	parentSession string
	subCfg        config.SubAgentConfig

	// roles is THIS SESSION's role registry (yaah-1000), built by the
	// composition root from the session's own role search directories plus
	// the built-in role files. Every role lookup on the dispatch path —
	// profile, guidance, timeout, schema descriptions — reads it; the
	// process-wide default registry is never consulted, so one session's
	// roles and personas cannot leak into another's dispatch. Immutable
	// shared state: the per-dispatch shadow copy (dispatchOpts) preserves
	// it untouched.
	roles *subagent.RoleRegistry

	// coop is the session's worker-to-worker relay for the CooperBench coop
	// arm (yaah-cny5), created by NewDelegateTool when
	// agents.subagent.coop is on. Nil — the default — means no relay exists
	// for this dispatch: a role that names `relay` gets nothing registered
	// and no address in its prompt, exactly the pre-cny5 posture.
	coop *coop.Bus

	// relayID is THIS dispatch's address on coop, minted (and joined) when
	// the dispatch starts on the coop arm and the role opted in. It is
	// per-dispatch state carried on the shadow copy, so the registry that
	// gets the relay tool and the prompt that names the address cannot
	// disagree. Empty when the dispatch is not on the relay.
	relayID string

	// subNetwork is the egress posture for confined dispatches (Plan 7 Phase 3),
	// lowered from agents.subagent.network with the session broker's port.
	//
	// The zero value means allow_all — the config default, and the behaviour of
	// every session before this key existed — and resolveSubAgentConfinement
	// normalizes it to an explicit allow_all rather than handing an empty mode to
	// the runtime (whose own zero policy fails closed to deny_all). A caller that
	// omits it therefore gets today's behaviour, not a dispatch that refuses
	// wherever the host cannot jail.
	subNetwork confinement.NetworkPolicy

	// subAgentProvider and subAgentModel override the planner's
	// provider/model for sub-agent loops. When nil/empty, sub-agents
	// inherit the planner's provider and model.
	subAgentProvider agent.Provider
	subAgentModel    string

	// OtelEnabled propagates OpenTelemetry tracing to sub-agent loops
	// so their tool calls appear as child spans in the trace waterfall.
	OtelEnabled bool

	// OtelVerbose propagates verbose trace recording to sub-agent loops
	// so their model content/reasoning is captured when the parent has
	// verbose tracing enabled.
	OtelVerbose bool

	// tracker records file operations from sub-agent write/edit/delete
	// tools so the parent agent can detect parallel-worker conflicts.
	tracker *tools.ConflictTracker

	// subContextWindow is the parent agent's context window halved for
	// sub-agent use, with a floor of 32000. Zero disables compaction.
	subContextWindow int

	// outputLimit caps the final synthesized sub-agent result in bytes.
	outputLimit int

	// estimateFactor is the preflight token estimate multiplier inherited
	// from the parent config.
	estimateFactor float64

	// providerMap is the full set of configured providers, needed for
	// per-role provider resolution by name. When nil/unset, per-role
	// provider overrides fall through to the global override.
	providerMap map[string]config.Provider

	// defaults carries the top-level agent defaults so sub-agent loops
	// inherit loop-detection thresholds, retry policies, compaction
	// tuning, and concurrency caps from the parent config.
	defaults config.Defaults

	// toolSpillDir is the directory where oversized sub-agent tool
	// results are spilled to disk. Injected from the composition root so
	// sub-agents inherit the parent's spill directory instead of reaching
	// into config for paths. Empty disables spilling.
	toolSpillDir string

	// pathValidator, when non-nil, confines the sub-agent's
	// file-accessing tools to the session workspace, matching the
	// parent session's --workspace policy.
	pathValidator *tools.PathValidator

	// workspace, when non-nil, is the isolated session's sandbox
	// workspace (plan §1.3, decision D2): every sub-agent inherits the
	// session's one sandbox instead of running host-side. Mutually
	// exclusive with pathValidator — the wiring installs exactly one
	// substrate per session.
	workspace tools.Workspace

	// rootScopeID is the session's goatherd root scope (adoption plan
	// D1): sub-agent scopes fork from it. Empty falls back to the legacy
	// flat per-dispatch scope.
	rootScopeID string

	// workUnitRuntime resolves a dispatch's work-unit root scope and the
	// path defaults it should use. Nil keeps the single-root behavior.
	workUnitRuntime func(string) (string, config.Defaults, bool)

	// runs is the session's supervision run registry (adoption plan A2),
	// injected by the wiring alongside the root scope — session-owned,
	// per the repo's no-globals convention. Nil when tracing is off:
	// dispatches then have no injectable bridge.
	runs *supervision.Registry

	// scopeManager is the session's scope registry (plan 07, H4),
	// injected by the wiring like the run registry — sub-agent scopes
	// fork through it without reaching through package globals. Nil
	// when tracing is off: dispatches then run without scopes.
	scopeManager *goatherd.ScopeManager

	// maxDispatchScopes caps concurrently active dispatch scopes; 0 =
	// jobs.DefaultMaxDispatchScopes (yaah-95ri.4).
	maxDispatchScopes int

	// resumedScopes is the set of scope IDs startup recovery re-admitted
	// from the trace (yaah-95ri.7). Nothing runs under them in this
	// process, so the dispatch cap must not count them — see
	// jobs.DispatchScopeCount. Nil when no recovery adopted anything.
	resumedScopes map[string]bool

	// traceStore is the session's Goatherd trace store (plan 07, H4),
	// injected alongside the manager: the sub-agent loops' goatherd_trace
	// middleware writes through it. Nil when tracing is off.
	traceStore pipeline.TraceSink

	// traceProfile renders the sub-agent trace profile a failed dispatch's
	// error is enriched with (subagentTraceProfile in cmd/yaah). Injected
	// alongside traceStore because reading the store is the composition
	// root's responsibility — the runner opens no store of its own. Nil
	// means no profile enrichment.
	traceProfile func(context.Context, string) string

	// guardCheck is the supervision service's blocking pre-dispatch
	// check (adoption plan B2), injected by the wiring: each sub-agent
	// loop's pipeline consults it before executing a tool call, and a
	// non-empty reason denies the call — sub-agent loops run at
	// ApprovalMode "allow", so this is the net their calls pass
	// through. Nil when tracing is off or the guard is disabled in
	// config; calls then dispatch unchanged.
	guardCheck func(ownerID, toolName, argsJSON string) string

	// guardDenyRec records a refusal the dispatching role's own
	// allow_commands list made, so a per-role deny is as legible on the
	// supervision status and trace surfaces as the global guard's. Nil
	// records nothing and changes no verdict.
	guardDenyRec supervision.DenyRecorder

	// captureLost is told about a sub-agent call whose trace capture could
	// not be written: the sub-agent pipeline's goatherd_trace middleware
	// reports the loss, and the supervision service still classifies the
	// call conservatively (a write whose file_existed never landed is the
	// "cannot say" case the advisory warns on). Nil — tracing off, or
	// supervision off — reports nothing.
	captureLost func(ownerID, toolName string)

	// resolveProviderByName resolves a configured provider by name. It
	// is injected from the cmd layer because provider construction
	// (makeProvider) is CLI wiring that does not belong here. May be nil;
	// a nil resolver means per-role provider overrides fall through to
	// the planner's provider.
	resolveProviderByName func(pmap map[string]config.Provider, name string) agent.Provider

	// resolveTaskRunner resolves a configured backend/agent name to a
	// sub-agent runner. Nil means only the in-process loop is available.
	resolveTaskRunner func(backend, agent string) tools.TaskRunner

	// now mints dispatch timestamps for the sub-agent trace ID. Nil means
	// time.Now; tests pin it to force two dispatches into the same clock
	// tick and prove the per-dispatch sequence keeps their scope keys
	// apart.
	now func() time.Time

	// requireReversible refuses a SUPERVISED dispatch whose workspace it
	// cannot roll back (supervisor.require_reversible, design §4.2): the
	// scope owns no isolated sandbox, so a revert would roll other
	// writers' work back or nothing at all. Whether a dispatch is
	// supervised is per-dispatch (tools.SupervisedDispatch on the dispatch
	// context); this flag is the session's demand, never a supervisor in
	// its own right — with supervision off nothing consults it.
	requireReversible bool

	// supervised is THIS dispatch's RESOLVED supervision posture: the
	// per-call `revertable` override over the session posture, resolved by
	// the dispatching tool and read off the dispatch context at the start
	// of the run. It is per-dispatch state rather than construction state
	// so a nested delegate tool can be handed the same answer the dispatch
	// that built it resolved (review M1) — the child of a supervised
	// dispatch is supervised, the child of an opted-out one is not.
	supervised bool

	// superviseRun is host-side supervision's start seam (yaah-0nbb, design
	// §4.8): called once per dispatch, after the bridge registered and the
	// supervised start gate passed, with the context the whole run sequence
	// shares. Its returned function is deferred, i.e. called when the dispatch
	// settles. Nil means the session runs no host-side supervision — policy
	// none and policy agent both leave it nil, agent mode driving its ticks from
	// the `supervise` tool instead.
	superviseRun SuperviseRunHook
}

// SuperviseRunHook starts host-side supervision for one dispatch and returns the
// function that stops it (yaah-0nbb). scopeID is the dispatch's supervision
// scope — the scope the bridge registered — so a caller that wants a per-scope
// bound has it without a second seam; the batch's membership stays the session's
// whole dispatched set either way.
type SuperviseRunHook func(ctx context.Context, scopeID string) (stop func())

// dispatchOpts returns the runtime options for one dispatch. A per-dispatch
// container world travels in the context (the retained lane owns the sandbox,
// the runner owns the registry), and it replaces the session's substrate for
// this dispatch: the workspace becomes the tools' world and the host path
// validator is dropped, because the two substrates must never race for a tool.
// Without one the captured options pass through unchanged.
func dispatchOpts(opts taskRunnerOpts, ctx context.Context) taskRunnerOpts {
	if ws := tools.DispatchWorkspace(ctx); ws != nil {
		opts.workspace = ws
		opts.pathValidator = nil
	}
	return opts
}

// withInheritedCeiling merges a role's own permission rules with the
// parent's inherited ceiling (parity W5.7): role rules first, ceiling
// appended after, so under last-match-wins the inherited deny wins on
// any overlap — a ceiling narrows a dispatch, never widens it. Either
// side may be empty; both empty returns nil.
func withInheritedCeiling(role, inherited permissions.Rules) permissions.Rules {
	if len(role) == 0 {
		return inherited
	}
	if len(inherited) == 0 {
		return role
	}
	out := make(permissions.Rules, 0, len(role)+len(inherited))
	out = append(out, role...)
	out = append(out, inherited...)
	return out
}
