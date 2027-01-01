package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/goatherd-runtime/sandbox/egress"
	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/agent/runner"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/mcp"
	"github.com/goatherdai/yaah/internal/memory"
	processpkg "github.com/goatherdai/yaah/internal/process"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/termcolor"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
	"github.com/goatherdai/yaah/internal/wake"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// AgentSession holds the long-lived infrastructure shared across REPL and
// one-shot prompts. Building it once avoids re-opening the database,
// re-spawning MCP servers, and re-discovering skills on every turn.
type AgentSession struct {
	cfg *config.Config
	// permRules is the session's live view of the global permission
	// ruleset (agents.default.permissions): seeded from cfg at
	// construction and refreshed from ConfigPath() at each run boundary
	// when the file changed — the RoleWatcher contract applied to the
	// permissions stanza. Nil on hand-built test sessions, whose builders
	// fall back to the frozen cfg value. Exactly one stanza reloads;
	// everything else in cfg stays construction-frozen.
	permRules *PermissionRulesCache
	// opts snapshots the CLI-flag inputs used at construction time so
	// later per-turn helpers (approval resolution) never read globals.
	opts         SessionOptions
	provider     agent.Provider
	providerName string
	modelName    string
	// modelContextWindow is the context window the provider reported for
	// the current model during /models discovery (0 when it reported none).
	// It wins over a stale pinned-catalog family guess when the loop builder
	// resolves the window, while the config cap still wins over it.
	// Guarded by mu; set on every successful model switch.
	modelContextWindow int
	// persona is the session's resolved orchestrator persona (yaah-21uk
	// D4). Its Body binds into the system prompt (yaah-21uk.6) and its
	// budget fields bound every loop the session builds (yaah-21uk.8,
	// resolveOrchestratorBudget). The zero persona — hand-built test
	// sessions — resolves today's limits unchanged. Mutable since the
	// mid-session switch (yaah-21uk.12, the reversal recorded on
	// yaah-21uk.2): SetPersona re-resolves it under the session lock;
	// role reloads still only refresh the registry for new sessions.
	// Guarded by mu, like the mode.
	persona subagent.Persona
	// readOnly is the session's MODE axis: whether this session may
	// mutate the workspace (read-only vs full). It is independent of the
	// persona — any persona can run in either mode — set from
	// agents.default.mode at construction and switchable mid-session
	// (ACP session/set_mode and the mode config option). The loop's tool
	// gate, the regime directive, and the ACP mode word all derive from
	// it. Guarded by mu, like the persona.
	readOnly bool
	// switched records that this session has changed persona since it
	// started (SetPersona). It gates the directive's supersession line:
	// a fresh session's first build has no earlier persona in the
	// conversation, so telling the model one existed would be false
	// history and pure token cost. Guarded by mu.
	switched bool
	// approvalMode is the session's APPROVAL axis: "allow", "ask" or
	// "deny" — the posture dangerous calls meet. Resolved once at
	// construction (the approval resolution chain) and carried here so
	// every loop build reads the session's current value instead of
	// re-resolving the snapshot inputs; the ACP approval config option
	// writes it mid-session. Guarded by mu.
	approvalMode string
	// reasoningEffort is the session's reasoning-effort selection
	// ("" / "low" / "medium" / "high"): the reasoning_effort knob the
	// OpenAI-compatible lowering emits on every request. Empty leaves
	// the field off the wire (the provider's default). The ACP reasoning
	// config option writes it mid-session; effective at the next loop
	// build. Not persisted: a resumed session re-advertises the default.
	// Guarded by mu.
	reasoningEffort string
	// clientSystemPrompt is the client-supplied system prompt fragment
	// (ACP session/new/load/resume systemPrompt, append mode): a
	// labeled section appended to the mode directive at every loop
	// build. Empty means the client sent none. Set at construction from
	// the ACP BuildOptions and switchable mid-session
	// (SetClientSystemPrompt); guarded by mu.
	clientSystemPrompt string
	// promptLayers retains the construction-time persona-independent
	// prompt layers (yaah-21uk.12): a persona switch rebinds only the
	// persona body and re-renders from them, so the memory snapshot and
	// the environment stay byte-frozen across switches. Zero Identity
	// means the session never captured them (hand-built test sessions)
	// and a switch cannot rebuild the prompt. Immutable after wiring.
	promptLayers prompts.Layers
	// promptMemory is the MemoryGuidance the construction-time memory
	// guidance block rendered from; a prompt rebuild reuses it so the
	// block stays byte-identical. Immutable after wiring.
	promptMemory prompts.MemoryGuidance
	// promptGuidance is the tool-guidance suffix appendToolGuidance added
	// to mainPrompt at construction; a mid-session persona switch re-applies
	// it over the rebuilt base so no guidance block is lost.
	promptGuidance string
	systemPrompt   string
	// mainPrompt is systemPrompt plus the default-agent directives
	// injected after the identity block. Only the top-level loop sees
	// it; sub-agents receive systemPrompt as their base so default
	// directives never leak into child prompts.
	mainPrompt string
	// identityEnd is the identity anchor BuildMarked computed for
	// systemPrompt: the byte offset just past the identity block, where
	// the per-run mode directive injects. Zero means the session was
	// built without an anchor (tests); injection then falls back to
	// locating the embedded identity, or appending at the end when there
	// is none.
	identityEnd int
	toolReg     *tools.Registry
	db          *memory.DB
	mcpClients  []mcp.MCPClient
	mcpInfos    []mcp.ServerInfo
	// deepGate is the light/deep sleep policy, created once per session so
	// its every-Nth cadence spans prompt runs instead of resetting each turn.
	deepGate     *DeepSleepGate
	deepGateOnce sync.Once
	// mcpToolNames lists tool names registered from MCP servers so the
	// loop can apply the mcp_approval policy to them (remote tools
	// cannot implement tools.DangerClassifier).
	mcpToolNames map[string]bool
	procMgr      *processpkg.Manager
	// runMu serializes prompt runs. buildLoop snapshots s.messages/msgIdx
	// at run start and the post-run swap writes them back, so two
	// overlapping runs would each branch from a stale transcript and
	// persist onto the same message indices (losing the in-flight turn
	// and wedging the store). One prompt at a time per session.
	runMu     sync.Mutex
	messages  []types.Message
	sessionID string
	msgIdx    int
	// previousSummary is the resumed session's persisted anchored summary,
	// seeded into the loop's state so the next compaction updates it
	// (yaah-an55). Empty for a fresh session.
	previousSummary string
	// turnBudgetExhausted mirrors the last Run's soft tool-turn cap
	// outcome (tool-stripped final answer or hard iteration limit) so
	// the ACP server can report max_turn_requests instead of end_turn.
	turnBudgetExhausted bool
	// lastFinishReason mirrors the provider's canonical finish reason
	// for the last Run so the ACP server can report max_tokens for a
	// response cut at the output-token budget ("length").
	lastFinishReason string
	// titlePublished tracks the persisted session title (empty until the
	// first user message derives one). Cached across prompt runs so the
	// store's one-shot title adoption is known without re-reading; built
	// runs seed the persister's KnownTitle from it and the persist hook
	// updates it. Guarded by mu.
	titlePublished string
	otelShutdown   func(context.Context) error
	tracker        *tools.ConflictTracker

	// backgroundJobs manages background sub-agents for this session:
	// owns their session-rooted contexts, tracks them for status/cancel,
	// attributes their usage to totalUsage, and delivers results as
	// follow-ups. Cancelled at session close.
	backgroundJobs *jobs.BackgroundJobs

	// drainTimeout overrides backgroundJobDrainTimeout when set — the
	// session-owned seam the close tests use; zero means the default.
	drainTimeout time.Duration
	// procCloseTimeout overrides backgroundProcessCloseTimeout when set —
	// the session-owned seam the close tests use; zero means the default.
	procCloseTimeout time.Duration

	// sessionSandbox owns the isolated workspace backend's lifecycle, when
	// workspace.backend is containerd: the sandbox was constructed, image-
	// probed (D5), and created once at session start, and close() destroys
	// it. Nil in local mode.
	sessionSandbox *tools.SessionSandbox

	// worldStatus is the session-level workspace/dispatch-world posture,
	// derived once by the wiring after the containment switch. Read by every
	// UI driver through WorldStatus; the zero value means it was never
	// populated (surfaces hide the section).
	worldStatus worldinfo.Status

	// rootScopeID is the session's goatherd root scope (adoption plan
	// A2): registered in the run registry against steerCh, so supervisor
	// inject into the root steers the session itself. close() unregisters
	// it BEFORE closing steerCh — a registry send must never land on a
	// closed channel. Empty when tracing is off.
	rootScopeID string

	// runs is the session's supervision run registry (adoption plan A2),
	// injected by the wiring, session-owned per the repo's no-globals
	// convention; the root scope registers here, and it is the D2
	// bridge the scope_ops tool — and the B1 rules engine — deliver
	// through. close() unregisters the root BEFORE closing steerCh — a
	// registry send must never land on a closed channel. Nil when
	// tracing is off.
	runs *supervision.Registry

	// supervisor is the session's advisory rules service (adoption plan
	// B1): it drains the kernel supervisor's interventions into runs.
	// Nil when tracing is off or the engine is disabled in config.
	// Closed FIRST in teardown — a drain mid-delivery must finish
	// before the registry it delivers through goes away.
	//
	// The field's type is the narrow RulesService rather than the concrete
	// *supervision.Service because teardown needs exactly one method from it
	// (Close), and the ORDER that Close runs in relative to the supervise
	// tool's release is the thing worth testing: a fake closer lets a test
	// pin it with an ordered log (session_supervise_teardown_test.go).
	supervisor RulesService
	reaper     *supervision.Reaper // stale dispatch-scope sweeper (yaah-95ri.4)

	// headless is the session's host-side supervision loop (yaah-0nbb, design
	// §4.8): non-nil only under supervisor.policy: headless. While it runs it
	// holds the SAME rules arbiter the `supervise` tool would, which is why
	// teardown stops and joins it before the rules service closes.
	headless *supervision.HeadlessHost

	// roleWatcher polls the role search paths and reloads the default
	// registry on raw file edits (W6). Closed with the reaper in teardown,
	// before the background-jobs drain. Nil only on the (warned)
	// watcher-construction failure path.
	roleWatcher *runner.RoleWatcher

	// egressBroker is the session's sub-agent egress broker (Plan 7 Phase 3),
	// non-nil only when agents.subagent.network is "broker". close() stops it
	// after background sub-agents are drained — Stop waits for accepted
	// connections, so stopping before the drain would take the network away from
	// a job that has not been cancelled yet.
	egressBroker *egress.Broker

	// scopes is the session's scope manager (adoption plan R2): the
	// recovered-at-startup registry the wiring handed the session.
	// close() prunes its terminal scopes — merged and discarded
	// children accumulate over a long session, and the trace records
	// survive either way. Nil when tracing is off.
	scopes *goatherd.ScopeManager

	// traceStore and traceBus are the session's goatherd infrastructure
	// (plan 07, H2): the store and bus the wiring created and the
	// session closes on a clean exit — store first, then the bus, only
	// when the background-job drain succeeded, warn-only like the rest
	// of the clean-exit path. Nil when tracing is off.
	traceStore *kerneltrace.SQLiteTraceStore
	traceBus   *kerneltrace.EffectBus

	// runCancel is the session-owned cancellation for the currently
	// running prompt (adoption plan A3): the target of
	// HaltCurrentRun — the root-halt bridge. It is a cause-carrying
	// cancel: a deliberate stop stamps agent.ErrRunHalted onto the run
	// context so the loop classifies the run as interrupted rather than
	// failed. Nil between prompts.
	runCancel context.CancelCauseFunc
	// runCtx is the in-flight run's cancellable context, published for seams
	// that can raise a prompt of their own — the path validator's AskFn asks for
	// out-of-workspace access from inside a tool call — but are not handed the
	// run context. Nil when no run is active.
	runCtx context.Context
	// runInFlight is true while any foreground run is executing — interactive
	// RunPrompt or headless serve/ACP. Background-job usage joins that run's
	// live publish through runningUsage when set.
	runInFlight bool
	// runningUsage snapshots the active interactive loop's committed totals
	// so a background completion mid-run can publish a consistent split with
	// the foreground work still in flight. Nil outside an interactive run.
	runningUsage func() types.Usage
	// pendingStreamUsage is the latest uncommitted usage snapshot from that
	// loop's active stream. It is guarded by mu and cleared at every commit.
	pendingStreamUsage types.Usage

	cwd string

	// events buffers session-scoped events for views whose HandleEvent
	// cannot safely run outside a prompt; see EventBuffer.
	events EventBuffer
	ctrlCh chan<- control.Msg
	// promptSurface is the control surface the question/approval bridges
	// ride (installControlBridges). The continue ask reuses it so every
	// prompt shares one transport: on web that is the teardown-aware
	// sseSurface, whose gone channel releases a parked continue wait the
	// instant the stream disconnects (Robin, yaah-3p8y). Nil when no
	// bridges were installed; runPrompt falls back to the raw channel.
	promptSurface control.Surface
	approveFn     func(name, args string) bool
	// approveCallFn is the call-id-aware approval bridge (ACP). When
	// set it takes precedence over approveFn.
	approveCallFn func(ctx context.Context, callID, name, args string) bool
	mu            sync.RWMutex

	stdinMu sync.Mutex // serialises stdin reads for approve/prompt fallbacks

	steerCh    chan string
	followupCh chan string
	// steerQueue and followUpQueue hold addressable user-typed input. The
	// channels above remain the internal producers' path. queueMu serializes
	// mutations across both queues, including the remove/requeue pair in a move.
	steerQueue    *promptqueue.Queue
	followUpQueue *promptqueue.Queue
	queueMu       sync.Mutex
	// wakeMgr owns the session's armed watches (internal/wake). It is
	// created during wiring and closed first in close(): its pollers must
	// stop before the follow-up channel they deliver through goes away.
	wakeMgr *wake.Manager
	// wakeHooks is the session-scoped JSONL emitter for wait/watch lifecycle
	// events. It is closed in close, after the manager stops emitting.
	wakeHooks *events.HookEmitter
	// wakeTurnRequester is the driver's policy for a watch that fires while
	// the session is idle. It is installed by interactive drivers after
	// their view exists; nil means queue the digest as a follow-up. It
	// receives the model-facing digest text and the compact
	// fired-predicate summary. Guarded by mu.
	wakeTurnRequester func(text, summary string) bool
	// startOnce runs the deferred start work (watch rehydration) once.
	startOnce sync.Once
	// closed is set at the start of teardown so a wake goroutine spawned just
	// before it cannot start a new turn while the workspace is destroyed.
	closed atomic.Bool
	// closeCh unblocks wake delivery during teardown. followupCh is never
	// closed: senders race teardown (background deliveries and wake
	// digests), and a send on a closed channel panics. closeCh is the
	// session-is-gone signal every sender selects on.
	closeCh   chan struct{}
	closeOnce sync.Once
	// shutdownOnce runs the teardown body exactly once. close() is reachable
	// from a driver's deferred close, the serve shutdown, the ACP session
	// lifecycle and the termination-signal funnel at the same time; tearing
	// down twice closes channels twice (a panic) or writes the session row
	// against a store the first close already shut.
	shutdownOnce sync.Once
	// wakeCtx scopes harness-initiated turns. close() cancels it before
	// joining the run gate, so a wake turn is cancellable even in the window
	// before runPromptLocked publishes runCancel.
	wakeCtx    context.Context
	wakeCancel context.CancelFunc
	totalUsage types.Usage
	// The flush* fields are the last values written to the session row by the
	// incremental usage flush. The flush is monotonic: a snapshot that arrives
	// out of order (concurrent tool goroutines) or computed from a narrower view
	// (the per-call hook's before-run + running) can never overwrite a larger,
	// already-flushed total.
	flushIn, flushOut, flushCached, flushReasoning        int
	flushSubIn, flushSubOut                               int
	flushInInclusive, flushSubInInclusive, flushSubCached int
	// subUsage attributes the sub-agent share of totalUsage: blocking
	// dispatches fold it into the loop totals (agent_dispatch) and fire
	// the loop's OnSubUsage here; background dispatches report through
	// the jobs manager's session-scoped OnUsage. totalUsage includes
	// sub-agent spend; orchestrator spend = totalUsage - subUsage.
	subUsage types.Usage

	// Compact/fallback providers resolved once per session and reused
	// across turns — resolving them per prompt constructed fresh HTTP
	// clients every turn (review B15). auxResolved guards lazy fill;
	// SetModel invalidates the cache so a provider switch re-resolves.
	compactProvider  agent.Provider
	compactModel     string
	fallbackProvider agent.Provider
	fallbackModel    string
	fallbackName     string
	auxResolved      bool

	// roleDirs is this SESSION's role search path (project dirs walked up
	// from the session's cwd, then ~/.agents/roles) — the same list the
	// session's registry was built from, carried as a hook so the reload
	// rebuilds over it. Nil means no directories beyond the built-in role
	// files.
	roleDirs func() []string
	// roleRegistry is this session's own role registry (yaah-1000): built by
	// the composition root from roleDirs plus the built-in role files,
	// shared by pointer with the runner and the role tool, and rebuilt IN
	// PLACE by ReloadRoles so every holder sees the change. Nil on
	// hand-built test sessions, whose ReloadRoles reports the missing
	// registry rather than touching the process-wide default.
	roleRegistry *subagent.RoleRegistry
	// workflowRun is the composition root's workflow launch path: the CLI's
	// own run implementation behind the process-wide single-flight gate.
	// LaunchWorkflow owns the guards and the async report; this hook owns the
	// gate and the run. Nil means workflow launch is not wired in.
	workflowRun WorkflowRunFunc
}

// RestoredUsage is the persisted running token totals for a session being
// resumed: the monotonic counters the usage flush maintains across runs. They
// seed both the resumed session's visible usage and its flush baselines, so a
// resume neither re-displays zero usage nor lets the first flush overwrite a
// larger already-flushed total with a smaller one. Inclusive totals are -1 on
// legacy rows, whose provider cache shapes cannot be reconstructed exactly.
type RestoredUsage struct {
	TokensIn     int
	TokensOut    int
	TokensCached int
	// TokensReasoning is the reasoning-token share of TokensOut; the
	// flush baseline resumes it alongside the others.
	TokensReasoning      int
	SubTokensIn          int
	SubTokensOut         int
	TokensInInclusive    int
	SubTokensInInclusive int
	SubTokensCached      int
}

// dimErr is the stderr dim wrapper the session's own notices print through —
// the engine-side counterpart of the CLI's DimErr, expressed on the shared
// termcolor decision so the session never reaches into the composition root's
// colour file.
func dimErr(s string) string {
	if !termcolor.Enabled(os.Stderr) {
		return s
	}
	return "\x1b[2m" + s + "\x1b[0m"
}

// Init carries every construction input of a session. It is exported and flat
// so the composition root builds a session without naming a single unexported
// field; the session's own state stays unexported behind the constructor.
// Fields with no entry in Init keep their zero value, exactly as an omitted
// field in the composition root's literal did.
type Init struct {
	// Cfg is the loaded configuration the session was built from.
	Cfg *config.Config
	// PermRules is the session's live view of the global permission ruleset;
	// nil on hand-built test sessions, whose builders fall back to the frozen
	// cfg value.
	PermRules *PermissionRulesCache
	// Opts snapshots the CLI-flag inputs used at construction time.
	Opts SessionOptions
	// Provider is the (already instrumented) main provider.
	Provider agent.Provider
	// ProviderName and ModelName are the resolved routing labels.
	ProviderName string
	ModelName    string
	// Persona is the resolved orchestrator persona.
	Persona subagent.Persona
	// ReadOnly is the session's mode axis at construction.
	ReadOnly bool
	// ApprovalMode is the resolved approval axis ("allow"/"ask"/"deny").
	ApprovalMode string
	// ClientSystemPrompt is the client-supplied prompt fragment, if any.
	ClientSystemPrompt string
	// PromptLayers are the construction-time persona-independent prompt
	// layers; PromptMemory and PromptGuidance are what the memory block and
	// the tool-guidance suffix rendered from.
	PromptLayers   prompts.Layers
	PromptMemory   prompts.MemoryGuidance
	PromptGuidance string
	// SystemPrompt is the base system prompt; MainPrompt is it plus the
	// default-agent directives, and IdentityEnd is the anchor offset the
	// per-run directive injects at.
	SystemPrompt string
	MainPrompt   string
	IdentityEnd  int
	// ToolReg, DB, ProcMgr and SessionSandbox are the session-owned
	// infrastructure the stages built.
	ToolReg        *tools.Registry
	DB             *memory.DB
	ProcMgr        *processpkg.Manager
	SessionSandbox *tools.SessionSandbox
	// MCPClients, MCPInfos and MCPToolNames are the MCP surface the stages
	// started.
	MCPClients   []mcp.MCPClient
	MCPInfos     []mcp.ServerInfo
	MCPToolNames map[string]bool
	// SessionID, Messages, MsgIdx and PreviousSummary are the resumed
	// transcript the loop the session builds starts from.
	SessionID       string
	Messages        []types.Message
	MsgIdx          int
	PreviousSummary string
	// OtelShutdown flushes the OpenTelemetry providers on a clean exit.
	OtelShutdown func(context.Context) error
	// Tracker, BackgroundJobs and WakeMgr/WakeHooks are the session-scoped
	// side services the wiring created.
	Tracker        *tools.ConflictTracker
	BackgroundJobs *jobs.BackgroundJobs
	WakeMgr        *wake.Manager
	WakeHooks      *events.HookEmitter
	// WorldStatus is the derived workspace/dispatch-world posture.
	WorldStatus worldinfo.Status
	// Cwd is the session's working directory.
	Cwd string
	// SteerCh and FollowupCh are the internal producers' queues; SteerQueue
	// and FollowUpQueue hold the addressable user-typed input.
	SteerCh       chan string
	FollowupCh    chan string
	SteerQueue    *promptqueue.Queue
	FollowUpQueue *promptqueue.Queue
	// RootScopeID and Runs are the session's supervision registration.
	RootScopeID string
	Runs        *supervision.Registry
	// Scopes, TraceStore and TraceBus are the goatherd infrastructure the
	// wiring opened.
	Scopes     *goatherd.ScopeManager
	TraceStore *kerneltrace.SQLiteTraceStore
	TraceBus   *kerneltrace.EffectBus
	// Supervisor is the advisory rules service (nil when tracing is off or
	// the engine is disabled), Reaper the stale dispatch-scope sweeper, and
	// Headless the host-side supervision loop.
	Supervisor RulesService
	Reaper     *supervision.Reaper
	Headless   *supervision.HeadlessHost
	// RoleWatcher polls the role search paths; EgressBroker is the sub-agent
	// egress broker, non-nil only under the broker policy.
	RoleWatcher  *runner.RoleWatcher
	EgressBroker *egress.Broker
	// Usage is the resumed session's persisted token accounting.
	Usage RestoredUsage
	// RoleDirs returns this session's role search directories — the list its
	// own role registry was built from, which the session's /reload-roles
	// rebuilds over (yaah-1000). Nil means no directories beyond the
	// built-in role files.
	RoleDirs func() []string
	// RoleRegistry is this session's own role registry (yaah-1000): the
	// registry the session's role tool, runner and /reload-roles path all
	// share by pointer, rebuilt IN PLACE on reload. Nil on hand-built test
	// sessions.
	RoleRegistry *subagent.RoleRegistry
	// WorkflowRun executes one resolved workflow document on the session's
	// behalf. Nil means workflow launch is not wired into this session.
	WorkflowRun WorkflowRunFunc
}

// NewAgentSession builds a session from its construction inputs and performs
// the post-construction wiring that needs no driver view: the close signal,
// the wake-manager callback, the background-job wake hook, and the restored
// usage seed. The wake engine is attached but not rehydrated here: durable
// watches are resumed by Start, after the driver has installed its view and
// its idle-wake policy. Rehydrating during construction would race both.
func NewAgentSession(init Init) *AgentSession {
	wakeCtx, wakeCancel := context.WithCancel(context.Background())
	s := &AgentSession{
		wakeCtx:            wakeCtx,
		wakeCancel:         wakeCancel,
		cfg:                init.Cfg,
		permRules:          init.PermRules,
		opts:               init.Opts,
		provider:           init.Provider,
		providerName:       init.ProviderName,
		modelName:          init.ModelName,
		persona:            init.Persona,
		readOnly:           init.ReadOnly,
		approvalMode:       init.ApprovalMode,
		clientSystemPrompt: init.ClientSystemPrompt,
		promptLayers:       init.PromptLayers,
		promptMemory:       init.PromptMemory,
		systemPrompt:       init.SystemPrompt,
		mainPrompt:         init.MainPrompt,
		promptGuidance:     init.PromptGuidance,
		identityEnd:        init.IdentityEnd,
		toolReg:            init.ToolReg,
		db:                 init.DB,
		mcpClients:         init.MCPClients,
		mcpInfos:           init.MCPInfos,
		mcpToolNames:       init.MCPToolNames,
		procMgr:            init.ProcMgr,
		sessionID:          init.SessionID,
		messages:           init.Messages,
		msgIdx:             init.MsgIdx,
		previousSummary:    init.PreviousSummary,
		otelShutdown:       init.OtelShutdown,
		tracker:            init.Tracker,
		backgroundJobs:     init.BackgroundJobs,
		wakeMgr:            init.WakeMgr,
		wakeHooks:          init.WakeHooks,
		sessionSandbox:     init.SessionSandbox,
		worldStatus:        init.WorldStatus,
		cwd:                init.Cwd,
		steerCh:            init.SteerCh,
		followupCh:         init.FollowupCh,
		steerQueue:         init.SteerQueue,
		followUpQueue:      init.FollowUpQueue,
		rootScopeID:        init.RootScopeID,
		runs:               init.Runs,
		scopes:             init.Scopes,
		traceStore:         init.TraceStore,
		traceBus:           init.TraceBus,
		supervisor:         init.Supervisor,
		reaper:             init.Reaper,
		headless:           init.Headless,
		roleWatcher:        init.RoleWatcher,
		egressBroker:       init.EgressBroker,
		roleDirs:           init.RoleDirs,
		roleRegistry:       init.RoleRegistry,
		workflowRun:        init.WorkflowRun,
		closeCh:            make(chan struct{}),
	}
	if s.wakeMgr != nil {
		s.wakeMgr.SetOnWake(s.deliverWake)
	}
	if s.backgroundJobs != nil {
		// A completed background delegate takes the same wake path as a fired
		// watch: typed event for the views, idle-turn request when allowed
		// (yaah-ul4w). The session renders the same completion envelope the
		// follow-up path would have delivered; Deliver skips its channel when
		// this hook is installed so the completion is not delivered twice.
		s.backgroundJobs.SetWakeHook(func(job jobs.BackgroundJobStatus, result string, err error) bool {
			data, mErr := json.Marshal(dispatch.BackgroundCompletionEnvelope(job, result, err))
			if mErr != nil {
				data = []byte(fmt.Sprintf(`{"status":"error","dispatch_id":%q,"error":%q}`, job.ID, mErr.Error()))
			}
			return s.deliverWakeResult(string(data), fmt.Sprintf("background job %s %s", job.ID, job.Status))
		})
	}
	s.seedRestoredUsage(init.Usage)
	return s
}
