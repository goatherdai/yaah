package agent

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/agent/llm"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/providerhealth"
	"github.com/goatherdai/yaah/internal/pubsub"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/types"
)

// Provider is the interface for model backends.
type Provider = llm.Provider

// StreamProvider is a provider that supports streaming responses.
type StreamProvider = llm.StreamProvider

// CacheControlProvider is a provider that emits Anthropic-style
// cache_control breakpoints when the pipeline marks messages with them.
// Re-exported so session-level code asks the capability without importing
// the llm package; llm.CacheControlProvider carries the default-deny
// contract (a provider that does not implement it is NOT opted in).
type CacheControlProvider = llm.CacheControlProvider

// TraceSink is the pipeline's trace-write seam, re-exported so agent-level
// config surfaces (LoopConfig, LoopBuilder, the With* options) name the seam
// without importing the pipeline package for it. See pipeline.TraceSink.
type TraceSink = pipeline.TraceSink

// TraceSinkOf adapts a kernel trace store to the seam, nil-safely: a
// tracing-off session carries a nil store, and the seam must stay nil so the
// pipeline's goatherd_trace slot resolves to its noop instead of a live
// middleware over a nil handle. It is the agent-level name for
// pipeline.TraceSinkOf.
func TraceSinkOf(store *kerneltrace.SQLiteTraceStore) TraceSink {
	return pipeline.TraceSinkOf(store)
}

// ToolInfo is a legacy type preserved for external reference.
// New code should consume ToolStartEvent / ToolEndEvent via the Broker.
type ToolInfo struct {
	Name     string        // tool name
	Args     string        // abbreviated arguments
	Duration time.Duration // how long the tool took
	Result   string        // truncated tool result (only on second call)
	Error    string        // error message if the tool failed
}

// SubAgentInfo is a legacy type preserved for external reference.
// New code should consume SubAgentStartEvent / SubAgentEndEvent via the Broker.
type SubAgentInfo struct {
	Role     string        // worker, reviewer, planner, or custom
	Model    string        // model used by the sub-agent
	Prompt   string        // abbreviated task prompt
	Duration time.Duration // how long the sub-agent ran (0 on start)
	Error    string        // error or status message on completion
}

// ToolsLevel controls which tools the agent sees.
type ToolsLevel int

const (
	// FullTools is the default — all tools from the registry.
	FullTools ToolsLevel = iota
	// ReadOnlyTools (a historical name — read it as "inspection set") exposes
	// the inspection set only: read, grep, glob, ls, file_info, go_outline,
	// calculate, diff, question, git restricted to its inspection actions,
	// staticcheck, and the plan tool. It backs plan mode: the model is never
	// shown a mutating tool, the dispatch gate refuses any name outside the
	// set even if a provider/dialect recovers a call that was not advertised,
	// and the approval gate hard-denies a call that turns out to be dangerous
	// (git commit) instead of offering it for approval.
	ReadOnlyTools
)

// ToolResultMaxLen is a deprecated alias for context.DefaultTruncateMaxBytes.
// Use Loop.truncateToolResult() in agent_truncation.go for the line/byte
// dual-limit truncation.
const ToolResultMaxLen = agentctx.DefaultTruncateMaxBytes

// Loop runs the agent conversation loop.
type Loop struct {
	Config LoopConfig
	State  LoopState

	Provider Provider
	Registry ToolRegistry
	// View receives agent events (tokens, thinking, flush, tool starts/ends,
	// sub-agent starts/ends, done). When set, the loop internally creates a
	// pubsub.Broker and BrokerView adapter; callers should NOT set Broker.
	View View

	// BeforeViewEvents, when set, runs on the BrokerView forwarder goroutine
	// immediately before it starts delivering this run's broker events. The
	// session uses it to replay events buffered while no broker was live, so
	// their order relative to live broker events is preserved without a
	// second goroutine calling View.HandleEvent.
	BeforeViewEvents func()

	broker     *pubsub.Broker[Event]
	brokerView *BrokerView
	// brokerClosed is true once publishDone closed the broker;
	// applyDefaults re-arms it on the next Run (finding A4). It is
	// unsynchronized BY DESIGN: Runs on one Loop must be sequential —
	// Run → publishDone sets it, the next Run's applyDefaults clears it.
	// Concurrent Runs on a single Loop are not supported.
	brokerClosed bool
	ctxMgrMu     sync.Mutex // guards lazy CtxMgr fills from concurrent tool goroutines

	// pipelineOverride, when non-nil, replaces the middleware pipeline
	// buildPipeline would otherwise assemble. Test-only seam: production
	// code leaves it nil and the loop always uses the fixed composition.
	pipelineOverride *pipeline.Pipeline

	LLM *llm.Client
	// Breaker is injected by the composition root and shared by every loop
	// using the same yaah home. Nil leaves directly-built test loops unchanged.
	Breaker *providerhealth.Registry

	CompactProvider  Provider
	FallbackProvider Provider
	FallbackModel    string

	Persister *SessionPersister
	Hooks     *HookEmitter

	FollowUps <-chan string
	Steer     <-chan string
	// SteerQueue and FollowUpQueue hold addressable user-typed input. The
	// channels above remain the internal producers' delivery path.
	SteerQueue    *promptqueue.Queue
	FollowUpQueue *promptqueue.Queue

	// OnUsage, when set, fires after every LLM call with the loop's
	// running usage totals (prompt/completion/total/cache). It is the
	// session's incremental-persistence seam: a session killed mid-run
	// (timeout, crash) still reports what it spent so far.
	OnUsage func(types.Usage)
	// OnContextUsage, when set, observes exact provider-reported prompt
	// occupancy. Streaming snapshots arrive while a call is in flight;
	// the final per-call value arrives from addUsage. It is read-only:
	// neither path changes cumulative usage or the Last* state.
	OnContextUsage func(types.Usage)
	// OnStreamUsage, when set, observes the aggregate usage reported for
	// the in-flight streaming call. The snapshot is not folded into loop
	// totals; addUsage remains the committed per-call record.
	OnStreamUsage func(types.Usage)
	// OnTitle, when set, fires when the session title transitions from
	// empty (the store's one-shot adoption of the first derived title).
	// The session-state bookkeeping seam: caches the title so later
	// prompt runs know the store already carries one.
	OnTitle func(title string, updatedAt int64)
	// OnSubUsage, when set, fires when a blocking sub-agent dispatch's
	// usage is folded into the loop's totals — the sub-agent
	// attribution seam, so orchestrator and sub-agent spend can be
	// reported separately (the fold into the parent total is
	// unchanged; this is an additional, read-only observation).
	OnSubUsage func(types.Usage)

	// ConsolidateFn, when set, is invoked by the consolidate middleware
	// when its cadence triggers (docs/compaction-as-sleep.md §7). It is
	// fire-and-forget: the loop continues immediately and the
	// consolidation runs out-of-band. kind names the product to
	// consolidate ("memory" in P0). Nil disables the nudge.
	//
	// P0 lands the seam only: no caller assigns this field yet, so the
	// nudge is inert by default even with the "consolidate" middleware
	// enabled. The consolidator sub-agent dispatch is wired in P1
	// (bead yaah-8sy).
	ConsolidateFn func(ctx context.Context, kind string)

	// BackgroundJobs, when set, is wired with the loop's broker callbacks
	// (SubAgentStart/End events) at Run start so background sub-agents
	// dispatching through the shared DelegateTool emit live UI events while a
	// loop is active. Usage attribution is session-scoped (on the manager)
	// so it survives across Runs; only the event hooks are loop-scoped.
	BackgroundJobs *jobs.BackgroundJobs

	ApproveFn func(name, args string) bool `json:"-"`
	// ApproveCallFn, when set, takes precedence over ApproveFn and also
	// receives the provider tool_call id, so a client bridge can
	// correlate its permission prompt with the call's later updates.
	ApproveCallFn        func(ctx context.Context, callID, name, args string) bool `json:"-"`
	ContinueAfterMaxIter func() bool                                               `json:"-"`
	ConflictTracker      toolcontract.ConflictDetector
	CtxMgr               *ContextManager

	toolConcurrency *pipeline.ToolConcurrencyMiddleware
	subAgentSem     chan struct{}

	// traceMw is the pipeline's goatherd trace middleware (nil when tracing is
	// off), hung on the loop by buildPipeline. Dispatch writes each call's
	// trace declaration through it the moment the call starts, so the trace
	// records intent before outcome (yaah-4nsi). Set before any run goroutine
	// starts and read by them, like toolConcurrency above.
	traceMw *pipeline.GoatherdTraceMiddleware

	// unslottedGates counts quality-gate validator dispatches that ran
	// without taking a sub-agent slot. The gate path acquires the
	// semaphore non-blockingly — a blocking acquire deadlocks at
	// MaxSubAgentConcurrency == 1, where the parent dispatch already
	// holds the only slot — so a validator can run outside the configured
	// cap. That trade (correctness over efficiency) is kept; the count
	// makes the oversubscription observable instead of invisible
	// (yaah-eyh).
	unslottedGates atomic.Int64

	toolDefsCache []types.ToolDef
	toolDefsGen   int

	// roles is the session's own role registry (yaah-1000), assigned by
	// LoopBuilder.Build (loop.roles = b.RoleRegistry), not by a With* option:
	// the quality-gate verdict check reads role
	// contracts from it instead of the process-wide default registry. Nil
	// resolves the zero profile (no verdict contract).
	roles *subagent.RoleRegistry

	usageMu   sync.Mutex
	toolIDGen atomic.Int64

	// subAgentIDGen assigns each spawned sub-agent a unique identifier
	// ("sa-N"), independent of tool-execution IDs, so views can correlate
	// a sub-agent's start/end/result across events and with its tool call.
	subAgentIDGen atomic.Int64
}

// LoopConfig holds immutable configuration set once before Run.
type LoopConfig struct {
	Model string
	// Temperature and TopP are the session's sampling overrides (parity
	// W1.4): passed through to the provider request verbatim. nil leaves
	// the field off the wire (the provider's default); an explicit 0 is
	// sent as 0.
	Temperature *float64
	TopP        *float64
	// ReasoningEffort is the session's reasoning-effort selection
	// (""/low/medium/high): lowered onto the OpenAI-compatible wire as
	// reasoning_effort. Empty leaves the field off (the provider's
	// default); the native Anthropic path has no equivalent mapping and
	// ignores it.
	ReasoningEffort string
	// ProviderName is the configured provider label (e.g. "zai") for
	// this loop. Used only for error attribution; empty means unknown.
	ProviderName string
	// FallbackProviderName labels the fallback provider in error
	// envelopes. Empty when no fallback is configured.
	FallbackProviderName   string
	MaxLoopCycles          int
	MaxToolTurns           int
	BudgetIterationsSource string // provenance of MaxLoopCycles ("call", "floor", ...); "" unknown
	BudgetTurnsSource      string // provenance of MaxToolTurns; "" unknown
	JSONMode               bool
	// PersonaTools narrows the advertised toolset to the session
	// persona's tools list (yaah-21uk.12): a non-empty list intersects
	// the level's surface — narrow-only, trimmed like the belt — and an
	// empty list narrows nothing. allowsTool enforces the same
	// intersection at execution time, so a synthesized call cannot reach
	// a tool the persona does not name.
	PersonaTools           []string
	ToolsLevel             ToolsLevel
	ContextWindow          int
	CompactionThreshold    float64
	RawCompactionThreshold float64
	CompactMaxMessages     int
	EstimateFactor         float64
	QualityGates           map[string][]string
	MaxRetries             int
	RetryBackoff           time.Duration
	LoopDetectCount        int
	LoopDetectWindow       int
	IntentSteerAfter       int
	IntentHaltAfter        int
	EvidenceGuardNudge     int
	EvidenceGuardHalt      int
	// ApprovalMode is the global `approval` posture: "allow", "ask" (the
	// config default), or "deny". It is derived into the approval posture
	// (posture.go) and resolved by the one authorization evaluator, so it
	// applies to dangerous calls and nothing else: ask routes them through the
	// approval bridge, deny refuses them outright, and allow suppresses that
	// veto without ever pre-approving a call.
	ApprovalMode string
	// SavedAllow reports one persisted "always" approval for (name,
	// resource): an answer the user gave at an earlier prompt, saved
	// project-scoped (yaah-x6vi.6). The evaluator consults it only to lift
	// an Ask — a Deny from the configured ruleset or a posture is terminal
	// and a saved row can never widen it. Nil means no store is wired and
	// every ask routes to the approval bridge.
	SavedAllow func(name, resource string) bool
	// MCPApproval gates tools served by MCP servers. Remote tools
	// cannot implement tools.DangerClassifier, so the evaluator applies
	// this policy to them instead: "ask" (default), "allow", "deny". It
	// is a ceiling the user ruleset may narrow but never widen — its deny
	// is final and its ask stands under an allow rule (review finding S3).
	MCPApproval string
	// MCPToolNames lists tool names registered from MCP servers so
	// classifyDanger can apply MCPApproval to them.
	MCPToolNames map[string]bool
	// Permissions is the merged permission ruleset (parity W5): the
	// global config rules first, the session persona's rules appended
	// after, so the persona wins on overlap (last-match-wins). The
	// Authorize decision path folds it together with the posture the call's
	// class derives (Stricter, Deny > Ask > Allow); admitTool enforces every
	// terminal verdict at dispatch, and refuses an ask on a sub-agent loop (a
	// dispatch has no approval bridge, so ask there would otherwise be a
	// silent allow). Nil or empty means no rules — behavior is exactly the
	// pre-W5 gates.
	Permissions permissions.Rules
	// ToolSpillDir is the directory where oversized tool results are
	// spilled to disk. Injected by the composition root (the yaah config
	// dir); empty disables spilling and the truncation hint carries no
	// file path.
	ToolSpillDir string

	// OpenTodos reports how many todo items are still non-terminal, read
	// at a run's first request: when it returns more than zero the loop
	// injects a transient notice telling the model to finish or cancel
	// them (yaah-dax8). Nil means the session has no todo surface.
	OpenTodos func() int

	WrapUpThreshold int
	// Turn checkpointing for sub-agent loops only.
	TurnCheckpointer      TurnCheckpointer
	TurnCheckpointEnabled bool
	TurnCheckpointMax     int
	// MaxTurnRestores caps turn-level checkpoint restores per Run so a
	// deterministically failing turn cannot rewind forever. Values <= 0
	// fall back to defaultMaxTurnRestores.
	MaxTurnRestores        int
	MaxInlineToolsPerTurn  int
	MaxToolConcurrency     int
	MaxSubAgentConcurrency int
	StuckChildTimeout      time.Duration
	StuckChildTimeouts     map[string]time.Duration
	PromptCaching          bool
	// Consolidation "nudge" cadence (docs/compaction-as-sleep.md §7):
	// fire the consolidate middleware every N turns or N tool results.
	// Both 0 = disabled.
	ConsolidateTurnsInterval int
	ConsolidateItersInterval int
	CompactModel             string
	SessionID                string
	OtelEnabled              bool
	OtelVerbose              bool
	SystemPrompt             string
	SystemPromptOverride     string
	// TraceCWD is the working directory recorded in the session-context
	// fact. Sub-agent loops set it to their dispatch workdir (or sandbox
	// workdir) so the trace names the tree the model actually saw, not the
	// orchestration process's cwd.
	TraceCWD string
	// RetainedContext, when set, is stamped onto every Goatherd fact group
	// for this loop. Sub-agents bind their transcript to the dispatch
	// substrate, containment, and role tool belt (yaah-o86).
	RetainedContext *kerneltrace.RetainedContext

	// IsSubAgent marks loops created by NewSubAgentLoop. Sub-agent loops
	// build the curated sub-agent middleware pipeline instead of the
	// orchestrator default.
	IsSubAgent bool

	// DestructiveGuard is the supervision service's blocking
	// pre-dispatch check (goatherd-adoption plan B2), plumbed through
	// from SubAgentConfig: the sub-agent pipeline consults it before a
	// tool call executes; a non-empty return denies the call. Nil (the
	// default) means no guard — tracing-off sessions dispatch
	// unchanged.
	DestructiveGuard func(ownerID, toolName, argsJSON string) string

	// ShellGuardAllow is the dispatching role's resolved shell-command
	// allowlist for the guard above, plumbed through from
	// SubAgentConfig. Nil inherits the global default the check
	// carries; an explicitly empty list denies every shell call.
	ShellGuardAllow []string

	// ShellGuardDenyRec, when non-nil, records a refusal the role's own
	// allowlist made, plumbed through from SubAgentConfig: the deny
	// stays legible on the supervision status and trace surfaces. Nil
	// records nothing and changes no verdict.
	ShellGuardDenyRec supervision.DenyRecorder

	// CaptureLost, when non-nil, is told about a tool call whose trace
	// observation could not be written, plumbed through from
	// SubAgentConfig: the sub-agent pipeline's goatherd_trace middleware
	// reports the loss so the supervision service can still classify the
	// call conservatively. Nil — the orchestrator's own loop, or no
	// supervision — reports nothing; a parent's rule firings are dropped
	// at the root scope by policy anyway.
	CaptureLost func(ownerID, toolName string)

	// TraceStore is the session's Goatherd trace sink (plan 07, H4),
	// plumbed through from SubAgentConfig: the sub-agent pipeline's
	// goatherd_trace middleware writes through it. Nil when tracing
	// is disabled. Typed as the pipeline seam so the loop config does
	// not name the kernel's concrete store.
	TraceStore TraceSink
}

// LoopState holds mutable runtime state modified during Run.
type LoopState struct {
	Messages    []types.Message
	TotalTokens types.Usage
	// SubAgentTokens is the portion of TotalTokens folded in from child
	// dispatches. It is tracked separately so the loop's own usage can be
	// reported without double-counting nested delegates, and so child
	// totals never masquerade as the parent's current context occupancy.
	SubAgentTokens            types.Usage
	LastPromptTokens          int  // provider-shaped prompt tokens (compaction raw gate)
	LastPromptTokensInclusive int  // cache-inclusive prompt size (views)
	LastPromptIncludesCache   bool // raw prompt already contains cache reads
	LastCachedPromptTokens    int
	TotalReasoningTokens      int
	TotalCachedPromptTokens   int
	LastFinishReason          string
	LastResponseModel         string
	// TurnBudgetExhausted reports that the most recent Run ended because
	// the soft tool-turn cap (MaxToolTurns) had stripped tools: the final
	// text was produced without the ability to act, so it is a budget end
	// rather than a model-chosen finish. Consumers (ACP stopReason) use it
	// to tell a client the turn can be continued.
	TurnBudgetExhausted        bool
	PreviousSummary            string
	LastCompactionTokens       int
	IneffectiveCompactions     int
	CompactionForcedByOverflow bool
	CompactionBudgetMultiplier float64
	CompactionSavingsHistory   []float64

	// LastCompactionMethod/Summary record what the most recent pass
	// produced ("single", "chunked", or "trim", with the summary empty
	// for trim) so the manual :compact command can render the outcome.
	// LastCompactionNote carries the pass's ineffective note (summarization
	// failure, anti-thrash cooldown) when it produced one: ForceCompact's
	// View-less loop has no broker, so CompactionDoneEvent never reaches a
	// view and the manual command renders the note from state — with an
	// empty summary the note IS the honest done-line (yaah-qar8). All
	// three reset at the start of each pass.
	LastCompactionMethod  string
	LastCompactionSummary string
	LastCompactionNote    string

	// TurnCheckpoints holds the IDs of live turn checkpoints in creation
	// order. Only populated when turn checkpointing is active.
	TurnCheckpoints []string
	// TurnRestores counts turn-level checkpoint restores performed during
	// this Run (diagnostic for turn checkpointing).
	TurnRestores int
	// RestoredFrom is the checkpoint ID of the most recent turn restore.
	RestoredFrom string
}
