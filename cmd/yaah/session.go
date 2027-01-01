package yaah

// UI Driver Pattern
//
// To attach a new UI to a session:
//
//  1. Create a chan control.Msg and call sess.SetCtrlCh(ch).
//     This wires todos and status messages to your channel.
//
//  2. Implement agent.View (HandleEvent) and call sess.SetView(your view).
//     Events: TokenDelta, Thinking, Flush, ToolStart, ToolEnd,
//             SubAgentStart, SubAgentEnd, Wake, Done.
//
//  3. Read from the control channel in a goroutine and dispatch
//     CtrlStatus, CtrlError, CtrlQuestion, CtrlApproval,
//     CtrlModelList, CtrlTodos, CtrlContextInfo, CtrlDone.
//
//  4. Call sess.Start() once the view and control channel are installed.
//     It re-arms durable watches; an interactive driver may also call
//     sess.SetWakeTurnRequester(sess.StartWakeTurn) to let a watch start a
//     turn while the session is idle. Headless drivers leave the requester
//     unset, so a wake queues as a follow-up.
//
//  5. Call sess.RunPrompt(ctx, text) for each turn.
//     ctx cancellation aborts the in-flight agent loop.
//
// See: terminalView (REPL), agentViewFwd (Bubble Tea TUI).

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/goatherd-runtime/sandbox/egress"
	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/agent/runner"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/agent/supervision"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/mcp"
	"github.com/goatherdai/yaah/internal/memory"
	processpkg "github.com/goatherdai/yaah/internal/process"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
	"github.com/goatherdai/yaah/internal/wake"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// Session is the stable contract between UI drivers and the shared

// agent session. Any driver (TUI, REPL, web, gRPC) should depend only
// on this interface, not on *agentSession directly.
type Session interface {
	RunPrompt(ctx context.Context, prompt string) (string, bool, error)
	// Compact reports whether compaction started; false means a prompt
	// run holds the session's run gate.
	Compact() bool
	// Steer queues a mid-turn steering message, reporting whether it was
	// enqueued: a full queue drops it (the drop is reported to the operator).
	Steer(string) bool
	// FollowUp queues a follow-up, reporting whether it was enqueued; a full
	// queue drops it.
	FollowUp(string) bool
	SetView(agent.View)
	// Start completes construction after the driver has installed its
	// view/control surface: it re-arms persisted watches. Safe to call more
	// than once; every driver calls it exactly once.
	Start()
	// SetWakeTurnRequester installs the driver's policy for a watch that
	// fires while the session is idle. The digest text is the model-facing
	// prompt; the summary is the compact fired-predicate line a driver can
	// surface to the user (the ACP server sends it in the yaah/wake
	// notification so a client need not render the whole digest).
	// Returning true means the driver started a turn for it; false queues
	// the digest as a follow-up. Headless drivers leave it unset.
	SetWakeTurnRequester(func(text, summary string) bool)
	// StartWakeTurn is the session-backed requester interactive drivers
	// install. It claims the run gate and runs the wake prompt on its own
	// goroutine, reporting false when a turn already holds the gate.
	// The summary is accepted for seam parity and unused: the turn's
	// prompt is the digest.
	StartWakeTurn(text, summary string) bool
	// IdleWakeTurnsEnabled reports whether the configured policy allows a
	// watch to start a turn while the session is idle.
	IdleWakeTurnsEnabled() bool
	SetCtrlCh(chan<- control.Msg)
	SetApproveFn(func(name, args string) bool)
	// SetModel re-points the session's routing; the bool reports whether
	// the switch landed (a provider that is undefined or unconstructible
	// leaves the session untouched — SetModel's refuse-and-warn guard).
	// contextWindow is the provider-reported window for the pick, or 0.
	SetModel(providerName, modelName string, contextWindow int) bool
	ProviderName() string
	ModelName() string
	Mode() string
	// IsReadOnly reports the session's mode axis: whether this session
	// may mutate the workspace. Independent of the persona.
	IsReadOnly() bool
	// SetReadOnly switches the mode axis; effective at the next loop
	// build.
	SetReadOnly(readOnly bool)
	// ApprovalMode reports the session's approval axis
	// ("allow"/"ask"/"deny").
	ApprovalMode() string
	// SetApprovalMode switches the approval axis; an invalid value is
	// refused with an error.
	SetApprovalMode(mode string) error
	// PersonaName reports the persona the session runs as; the web
	// switch notice names it.
	PersonaName() string
	// SetPersona switches the persona the session runs as; effective at
	// the next loop build. An invalid name is refused with an error.
	SetPersona(name string) error
	MCPInfos() []mcp.ServerInfo
	// WorldStatus reports the session's workspace and dispatch-world
	// posture for display. The zero value means it was never derived;
	// surfaces hide the World section in that case.
	WorldStatus() worldinfo.Status
	Close()
}

// Compile-time check: agentSession satisfies Session.
var _ Session = (*agentSession)(nil)

// agentSession holds the long-lived infrastructure shared across REPL and
// one-shot prompts. Building it once avoids re-opening the database,
// re-spawning MCP servers, and re-discovering skills on every turn.
type agentSession struct {
	cfg *config.Config
	// permRules is the session's live view of the global permission
	// ruleset (agents.default.permissions): seeded from cfg at
	// construction and refreshed from ConfigPath() at each run boundary
	// when the file changed — the RoleWatcher contract applied to the
	// permissions stanza. Nil on hand-built test sessions, whose builders
	// fall back to the frozen cfg value. Exactly one stanza reloads;
	// everything else in cfg stays construction-frozen.
	permRules *permissionRulesCache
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
	deepGate     *deepSleepGate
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
	// The field's type is the narrow rulesService rather than the concrete
	// *supervision.Service because teardown needs exactly one method from it
	// (Close), and the ORDER that Close runs in relative to the supervise
	// tool's release is the thing worth testing: a fake closer lets a test
	// pin it with an ordered log (session_supervise_teardown_test.go).
	supervisor rulesService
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

	view   agent.View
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

	// pendingEvents buffers session-scoped events for views whose
	// HandleEvent cannot safely run outside a prompt (the REPL and ACP
	// connection writers). Each event keeps the view it was produced for, so
	// an ACP session switch cannot replay another session's completion into
	// the new connection. Bounded so a view that never runs again cannot
	// retain results forever.
	pendingEvents []pendingSessionEvent
	// evictedStarts records sub-agent IDs whose buffered start was dropped by
	// the cap; their later end is dropped too instead of rendering an
	// unmatched completion.
	evictedStarts map[string]bool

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
}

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

// workspaceSandboxDestroyTimeout bounds the sandbox teardown in close() so
// a wedged containerd daemon cannot hang session shutdown.
const workspaceSandboxDestroyTimeout = 30 * time.Second

// close is the single teardown every exit path funnels through: the driver's
// deferred close, the MCP/HTTP serve shutdown, the ACP session lifecycle, and
// the termination-signal funnel CloseOnInterrupt installs. The body runs at
// most once (shutdownOnce) so a second caller — a signal racing the deferred
// close — cannot tear down channels twice or write the session row against a
// store the first close already shut; the row write is additionally
// idempotent at the store (memory.DB.EndSession is monotonic).
func (s *agentSession) close() {
	// closed is re-stored on every call: a wake goroutine spawned just before
	// the first close must observe it even when this call is the second.
	s.closed.Store(true)
	s.shutdownOnce.Do(s.shutdown)
}

// shutdown is the teardown body; callers must go through close.
func (s *agentSession) shutdown() {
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
		if err := endSessionRow(s.db, s.sessionID, time.Now().Unix(), s.totalUsage, s.subUsage); err != nil {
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
		destroyCtx, cancelDestroy := context.WithTimeout(ctx, workspaceSandboxDestroyTimeout)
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
			closeGoatherdInfrastructure(pipeline.TraceSinkOf(s.traceStore), s.traceBus)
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

func (s *agentSession) Close() { s.close() }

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
func (s *agentSession) CloseOnInterrupt() (stop func()) {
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

// sessionEnder is the slice of the session store close() needs to make a
// session's end durable. *memory.DB is the production implementation; the
// interface is what lets a test drive the seam without a live store.
type sessionEnder interface {
	EndSession(id string, endedAt int64, tokensIn int, tokensOut int, tokensCached, tokensReasoning, subTokensIn, subTokensOut, tokensInInclusive, subTokensInInclusive, subTokensCached int) error
}

// rulesService is the slice of the session's advisory rules service that
// teardown needs: Close stops its drain goroutine and joins it.
//
// It is an interface for the same reason sessionEnder is one: the ORDER of
// teardown steps relative to the rules service's Close is load-bearing (the
// supervise tool must release the engine's routing back to direct delivery
// first, or the drain's remaining firings queue into a batch nothing ticks),
// and that ordering is only observable through a closer a test can watch.
// *supervision.Service is the production implementation.
type rulesService interface {
	Close()
}

// rulesServiceOf adapts the composition root's *supervision.Service to the
// teardown's narrow interface, mapping the typed nil a disabled engine produces
// to a nil interface. The mapping is load-bearing: a nil pointer stored in the
// interface is a NON-nil interface, so the teardown's `!= nil` guard would pass
// and Close would nil-panic on the way out of every tracing-off session.
func rulesServiceOf(svc *supervision.Service) rulesService {
	if svc == nil {
		return nil
	}
	return svc
}

// endSessionRow durably records the session's terminal row: ended_at plus the
// final prompt/completion, cache-hit, reasoning, and sub-agent attribution.
//
// It is a function of its own because the seam that failed is process exit,
// which no test can shell out to: this is the one write a session makes on its
// way out, so a test calls it twice and inspects the row. A failure is
// returned rather than logged here so the caller decides how loud to be
// (close warns on stderr).
func endSessionRow(db sessionEnder, id string, endedAt int64, total, sub types.Usage) error {
	if db == nil {
		return nil
	}
	err := db.EndSession(id, endedAt, total.PromptTokens, total.CompletionTokens,
		total.CachedPromptTokens, total.ReasoningTokens(), sub.PromptTokens, sub.CompletionTokens,
		persistedInclusivePromptTokens(total), persistedInclusivePromptTokens(sub), sub.CachedPromptTokens)
	if err != nil {
		return fmt.Errorf("end session %q: %w", id, err)
	}
	return nil
}

// Compact attempts :compact under the session's run gate. It refuses rather
// than blocking when a prompt run holds the gate, so synchronous frontends
// (web, ACP) never hang behind an in-flight turn. It reports whether
// compaction actually started.
func (s *agentSession) Compact() bool {
	if !s.runMu.TryLock() {
		s.sendCtrl(&control.Status{Text: "cannot compact while a turn is running"})
		return false
	}
	defer s.runMu.Unlock()
	s.compactContext()
	return true
}

// serialize runs fn while holding the session's run gate. Every operation
// that reads a snapshot of the transcript and writes it back — prompt runs
// (including headless ACP prompts) — must go through here: the loop
// builders snapshot s.messages/s.msgIdx at start and swap them back at the
// end, so interleaved work would each branch from a stale transcript and
// persist onto the same message indices. Compaction shares the same gate
// through Compact's TryLock.
func (s *agentSession) serialize(fn func()) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	fn()
}

func sumInclusivePromptTokens(usages ...types.Usage) int {
	total := 0
	for _, u := range usages {
		if u.CacheInclusivePromptTokens < 0 {
			return types.UnknownPromptTokensInclusive
		}
		total += u.InclusivePromptTokens()
	}
	return total
}

func persistedInclusivePromptTokens(u types.Usage) int {
	if u.CacheInclusivePromptTokens < 0 {
		return types.UnknownPromptTokensInclusive
	}
	return u.InclusivePromptTokens()
}

// flushUsage persists the session's running usage counters to state.db
// without ending the session. Caller must hold s.mu.
func (s *agentSession) flushUsage() {
	s.flushUsageValues(
		s.totalUsage.PromptTokens, s.totalUsage.CompletionTokens,
		s.totalUsage.CachedPromptTokens, s.totalUsage.ReasoningTokens(),
		s.subUsage.PromptTokens, s.subUsage.CompletionTokens,
		persistedInclusivePromptTokens(s.totalUsage), persistedInclusivePromptTokens(s.subUsage),
		s.subUsage.CachedPromptTokens)
}

// restoredInclusivePromptTokens resolves the cache-inclusive prompt total for
// a restored session row. A persisted total (>= 0) is authoritative. A legacy
// row (persisted -1) with no cache reads has an exact inclusive total in its
// prompt tokens under both provider shapes, so it is recovered rather than
// left unknown; a legacy row WITH cache reads could be either shape and is
// not guessed.
func restoredInclusivePromptTokens(promptTokens, cachedTokens, persisted int) int {
	if persisted >= 0 {
		return persisted
	}
	if cachedTokens == 0 {
		return promptTokens
	}
	return types.UnknownPromptTokensInclusive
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
func (s *agentSession) seedRestoredUsage(u restoredUsage) {
	tokensInInclusive := restoredInclusivePromptTokens(u.TokensIn, u.TokensCached, u.TokensInInclusive)
	subTokensInInclusive := restoredInclusivePromptTokens(u.SubTokensIn, u.SubTokensCached, u.SubTokensInInclusive)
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
func (s *agentSession) flushUsageValues(tokensIn, tokensOut, tokensCached, tokensReasoning, subTokensIn, subTokensOut, tokensInInclusive, subTokensInInclusive, subTokensCached int) {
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
func (s *agentSession) ToolReg() *tools.Registry { return s.toolReg }

// AgentSessionID returns the id of the underlying persisted
// conversation (the memory-DB session row). The ACP server exposes it
// as the ACP session id so a later session/load in a fresh process
// names the same conversation.
func (s *agentSession) AgentSessionID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sessionID
}

// History returns a copy of the session's live conversation, used by
// the ACP server to replay the conversation on session/load. A copy:
// the loop mutates the backing slice during runs while the caller
// streams it after releasing the server lock.
func (s *agentSession) History() []types.Message {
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
func (s *agentSession) DisplayHistory() []types.Message {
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
	archived := restoreMessages(rows)
	out := make([]types.Message, 0, len(archived)+len(current))
	out = append(out, archived...)
	return append(out, current...)
}

func (s *agentSession) ProviderName() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.providerName
}
func (s *agentSession) ModelName() string          { s.mu.RLock(); defer s.mu.RUnlock(); return s.modelName }
func (s *agentSession) MCPInfos() []mcp.ServerInfo { return s.mcpInfos }

// WorldStatus returns the derived workspace/dispatch-world posture. It is
// immutable after session construction, so no lock is needed.
func (s *agentSession) WorldStatus() worldinfo.Status { return s.worldStatus }

// Model reports the provider and model the session currently runs on.
// The ACP server reads it to publish the model picker's current value;
// it is the pair SetModel last installed.
func (s *agentSession) Model() (provider, model string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.providerName, s.modelName
}

// TurnBudgetExhausted reports whether the last Run ended because a
// request budget ran out — the soft tool-turn cap stripped tools before
// the model finished, or the hard iteration limit was reached. ACP maps
// it to stopReason max_turn_requests so the client can offer a continue.
func (s *agentSession) TurnBudgetExhausted() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.turnBudgetExhausted
}

// LastFinishReason reports the provider's canonical finish reason for
// the last Run ("stop", "length", ...). ACP maps "length" to stopReason
// max_tokens so a truncated turn is not reported as a normal end.
func (s *agentSession) LastFinishReason() string {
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
func (s *agentSession) RunPrompt(ctx context.Context, prompt string) (string, bool, error) {
	return s.RunPromptWithParts(ctx, prompt, nil)
}

// RunPromptWithParts runs one turn whose user message carries multimodal
// parts (ACP image/audio prompt blocks). prompt stays the transcript text.
func (s *agentSession) RunPromptWithParts(ctx context.Context, prompt string, parts []types.ContentPart) (string, bool, error) {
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
func (s *agentSession) beginRun(ctx context.Context) (context.Context, func()) {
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
func (s *agentSession) runPromptLocked(ctx context.Context, prompt string, parts []types.ContentPart) (string, bool, error) {
	runCtx, release := s.beginRun(ctx)
	defer release()
	return s.runPrompt(runCtx, prompt, parts)
}

// Start completes session construction after the driver has installed its
// view and control surface. It rehydrates finished background jobs and
// re-arms persisted watches. Idempotent; every driver calls it once.
func (s *agentSession) Start() {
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
func (s *agentSession) IdleWakeTurnsEnabled() bool {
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
func (s *agentSession) SetWakeTurnRequester(fn func(text, summary string) bool) {
	s.mu.Lock()
	s.wakeTurnRequester = fn
	s.mu.Unlock()
}

// StartWakeTurn is the session-backed requester interactive drivers install.
// It claims the run gate without blocking and runs the wake prompt on its own
// goroutine, so the wake manager's delivery path never blocks on a turn.
// It reports false when a turn already holds the gate or the session is
// closing; the caller then queues the digest as a follow-up.
func (s *agentSession) StartWakeTurn(text, summary string) bool {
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
func (s *agentSession) deliverWake(text, summary string) {
	s.deliverWakeResult(text, summary)
}

// deliverWakeResult reports whether the wake was accepted. A closed session
// drops it, and a dropped completion must stay undelivered in durable job
// records so a later resume re-announces it (review finding M1).
func (s *agentSession) deliverWakeResult(text, summary string) bool {
	if s.closed.Load() {
		return false
	}
	s.dispatchEvent(&agent.WakeEvent{Text: text, Summary: summary})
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
func (s *agentSession) waitForRunGate(timeout time.Duration) bool {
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
func (s *agentSession) queueWakeFollowup(text string) {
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
func (s *agentSession) HaltCurrentRun() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runCancel != nil {
		s.runCancel(agent.ErrRunHalted)
	}
}

// EnqueueSteer queues user-typed mid-turn steering input and returns its
// session-unique id. A full queue leaves the message unqueued.
func (s *agentSession) EnqueueSteer(text string) (string, bool) {
	s.queueMu.Lock()
	defer s.queueMu.Unlock()
	if s.steerQueue == nil {
		return "", false
	}
	entry, ok := s.steerQueue.Enqueue(text)
	return entry.ID, ok
}

// EnqueueFollowUp queues user-typed follow-up input and returns its id.
func (s *agentSession) EnqueueFollowUp(text string) (string, bool) {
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
func (s *agentSession) Steer(text string) bool {
	_, ok := s.EnqueueSteer(text)
	if !ok {
		s.sendCtrl(&control.Status{Text: "steer queue full"})
	}
	return ok
}

// FollowUp queues a follow-up and reports whether it was enqueued (see
// Steer for the false case).
func (s *agentSession) FollowUp(text string) bool {
	_, ok := s.EnqueueFollowUp(text)
	if !ok {
		s.sendCtrl(&control.Status{Text: "follow-up queue full"})
	}
	return ok
}

// Unqueue removes a still-queued entry from either user queue. It is valid
// while idle; false means the id is unknown or the loop already ingested it.
func (s *agentSession) Unqueue(id string) (promptqueue.Entry, bool) {
	entry, _, ok := s.UnqueueKind(id)
	return entry, ok
}

// UnqueueKind is Unqueue with the source queue's kind for the ACP result. The
// kind and removal are one critical section, so a concurrent move cannot make
// the result describe the wrong queue.
func (s *agentSession) UnqueueKind(id string) (promptqueue.Entry, string, bool) {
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
func (s *agentSession) MoveQueued(id, kind string) (promptqueue.Entry, bool, bool) {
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

func (s *agentSession) sendCtrl(msg control.Msg) {
	s.mu.RLock()
	s.sendCtrlLocked(msg)
	s.mu.RUnlock()
}

// sendCtrlLocked delivers a control message without taking s.mu; the caller
// must already hold it. A nil or full control channel never blocks a run.
func (s *agentSession) sendCtrlLocked(msg control.Msg) {
	ch := s.ctrlCh
	if ch == nil {
		return
	}
	select {
	case ch <- msg:
	default:
	}
}

// publishUsageLocked emits the session-cumulative usage split to the control
// channel so a view can render orchestrator and sub-agent spend separately.
// The caller must hold s.mu; it reads totalUsage and subUsage.
func (s *agentSession) publishUsageLocked() {
	s.publishUsageSnapshotLocked(s.totalUsage)
}

// publishLiveUsageLocked emits a split for an in-flight run without mutating
// the session totals. base is the authoritative pre-run/background total,
// running is the loop's committed total, and pending is an in-flight stream
// snapshot not yet folded into running. The caller must hold s.mu.
func (s *agentSession) publishLiveUsageLocked(running, pending types.Usage) {
	total := types.Usage{
		PromptTokens:               s.totalUsage.PromptTokens + running.PromptTokens + pending.PromptTokens,
		CompletionTokens:           s.totalUsage.CompletionTokens + running.CompletionTokens + pending.CompletionTokens,
		TotalTokens:                s.totalUsage.TotalTokens + running.TotalTokens + pending.TotalTokens,
		CachedPromptTokens:         s.totalUsage.CachedPromptTokens + running.CachedPromptTokens + pending.CachedPromptTokens,
		PromptIncludesCache:        s.totalUsage.PromptIncludesCache || running.PromptIncludesCache || pending.PromptIncludesCache,
		CacheInclusivePromptTokens: sumInclusivePromptTokens(s.totalUsage, running, pending),
	}
	s.publishUsageSnapshotLocked(total)
}

func (s *agentSession) publishUsageSnapshotLocked(total types.Usage) {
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

func (s *agentSession) SetView(v agent.View) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.view = v
}

// maxPendingSessionEvents bounds the between-run event buffer. A view that
// never starts another run (headless serve) must not retain result strings
// indefinitely.
const maxPendingSessionEvents = 64

// pendingSessionEvent pairs an event with the view that was current when it
// arrived. Unsafe views change between ACP prompts, so delivery must not use
// whatever view happens to be current at drain time.
type pendingSessionEvent struct {
	view agent.View
	evt  agent.Event
}

// dispatchEvent delivers a session-scoped event to the current view. Only
// views that marshal HandleEvent onto their own UI loop (or otherwise guard
// their output) accept events between runs; the rest are buffered until the
// next run's view forwarder drains them, so a background completion cannot
// interleave with the REPL prompt or an ACP connection write. Nil and Noop
// views drop the event.
func (s *agentSession) dispatchEvent(evt agent.Event) {
	s.mu.Lock()
	v := s.view
	if v == nil || isNoopView(v) {
		s.mu.Unlock()
		return
	}
	safe := false
	if sink, ok := v.(interface{ AcceptsEventsBetweenRuns() bool }); ok {
		safe = sink.AcceptsEventsBetweenRuns()
	}
	if !safe {
		if len(s.pendingEvents) >= maxPendingSessionEvents {
			s.evictOldestPendingLocked()
		}
		if end, ok := evt.(*agent.SubAgentEndEvent); ok && s.evictedStarts[end.SubAgentID] {
			delete(s.evictedStarts, end.SubAgentID)
			s.mu.Unlock()
			return
		}
		s.pendingEvents = append(s.pendingEvents, pendingSessionEvent{view: v, evt: evt})
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	v.HandleEvent(evt)
}

// evictOldestPendingLocked drops the oldest buffered event. When that event
// is a sub-agent start, its matching end is dropped too, so the cap cannot
// leave a completion without its start. Caller holds s.mu.
func (s *agentSession) evictOldestPendingLocked() {
	if len(s.pendingEvents) == 0 {
		return
	}
	first := s.pendingEvents[0]
	if start, ok := first.evt.(*agent.SubAgentStartEvent); ok {
		paired := false
		for i := 1; i < len(s.pendingEvents); i++ {
			end, ok := s.pendingEvents[i].evt.(*agent.SubAgentEndEvent)
			if ok && end.SubAgentID == start.SubAgentID && s.pendingEvents[i].view == first.view {
				s.pendingEvents = append(s.pendingEvents[:i], s.pendingEvents[i+1:]...)
				paired = true
				break
			}
		}
		if !paired {
			if s.evictedStarts == nil {
				s.evictedStarts = make(map[string]bool)
			}
			s.evictedStarts[start.SubAgentID] = true
		}
	}
	s.pendingEvents = s.pendingEvents[1:]
}

// isNoopView reports whether v discards events, so buffering them for a
// future run would only waste memory.
func isNoopView(v agent.View) bool {
	switch v.(type) {
	case agent.NoopView, *agent.NoopView:
		return true
	default:
		return false
	}
}

// deliverPendingEvents replays buffered events to the view that produced
// them. It runs on the run's BrokerView forwarder goroutine, before any live
// broker event, so the view still sees events from exactly one goroutine and
// start/end order is preserved.
func (s *agentSession) deliverPendingEvents() {
	s.mu.Lock()
	pending := s.pendingEvents
	s.pendingEvents = nil
	s.mu.Unlock()
	for _, p := range pending {
		if p.view != nil {
			p.view.HandleEvent(p.evt)
		}
	}
}

func (s *agentSession) SetCtrlCh(ch chan<- control.Msg) {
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
		s.publishLiveUsageLocked(s.runningUsage(), s.pendingStreamUsage)
	} else {
		s.publishUsageLocked()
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

func (s *agentSession) SetApproveFn(fn func(name, args string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.approveFn = fn
}

// SetApproveCallFn installs the call-id-aware approval bridge. It takes
// precedence over SetApproveFn; drivers that never need the provider
// tool_call id keep using SetApproveFn.
func (s *agentSession) SetApproveCallFn(fn func(ctx context.Context, callID, name, args string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.approveCallFn = fn
}

// promptWorkspaceAccess is the PathValidator's ask fallback: it routes
// out-of-workspace access decisions through the driver's approval UI
// when one is attached (TUI, web) and falls back to a stdin prompt
// otherwise. The terminal prompt lives here: the loop never touches the
// terminal (yaah-jft9), so the composition root owns every prompt.
func (s *agentSession) promptWorkspaceAccess(path, reason string) bool {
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

// stdinIsInteractive reports whether stdin is a character device, i.e. a
// terminal a person can answer on. Pipes, files and closed stdin are not:
// a headless run must not be offered a prompt, so its approval falls back
// to the loop's own no-surface denial (yaah-jft9).
func stdinIsInteractive() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// promptStdinYes is the one stdin y/N prompt for approval decisions (tool
// approval and workspace-access asks) in cmd. format is the question
// body — two %s slots filled with label and detail — printed over the
// shared "  ⚠ " framing so the workspace-access and approval prompts
// keep one terminal shape. It locks stdinMu (which serialises stdin
// reads for approve/prompt fallbacks), refuses when stdin is not an
// interactive character device, and answers y/yes; a scanner error
// prints and denies.
func (s *agentSession) promptStdinYes(format, label, detail string) bool {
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

// approveWithStdinFallback wraps the driver's approval handler, if any, so
// that a session without a control-plane UI can still approve
// interactively. The loop denies on its own when ApproveFn is nil and
// never reads the terminal (yaah-jft9); this is where the terminal prompt
// lives. It mirrors promptWorkspaceAccess: the attached handler wins,
// otherwise the stdin prompt runs under stdinMu.
func (s *agentSession) approveWithStdinFallback(fn func(name, args string) bool) func(name, args string) bool {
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
// instance builds outside the lock: engine.MakeProvider constructs an HTTP
// client (pure, no I/O) but must not sit on the session mutex. The bool
// reports whether the switch landed, so interactive surfaces (REPL
// /model) can confirm or refuse in user-visible words instead of
// relying on the log line. contextWindow is the window /models discovery
// reported for the pick (0 when none); it is stored for the loop builder
// and survives until the next switch.
func (s *agentSession) SetModel(providerName, modelName string, contextWindow int) bool {
	p, defined := s.cfg.Providers[providerName]
	var prov agent.Provider
	if defined {
		if pv, usable := engine.MakeProvider(providerName, p); usable {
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

// auxProviders returns the session-cached compact and fallback
// providers, resolving them on first use and again after a /model
// switch invalidates the cache (review B15).
func (s *agentSession) auxProviders() (compact agent.Provider, compactModel string, fb agent.Provider, fbModel, fbName string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.auxResolved {
		rawCompact, cm := engine.ResolveCompact(s.cfg)
		s.compactProvider = agent.ResolveCompactProvider(rawCompact, s.cfg.Observability.Otel.Verbose)
		s.compactModel = cm
		s.fallbackProvider, s.fallbackModel, s.fallbackName = engine.ResolveFallback(s.cfg)
		s.auxResolved = true
	}
	return s.compactProvider, s.compactModel, s.fallbackProvider, s.fallbackModel, s.fallbackName
}
