package agent

import (
	"context"
	"errors"
	"time"

	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/agent/llm"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/providerhealth"
	"github.com/goatherdai/yaah/internal/providers"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/types"
)

// Option configures a Loop via the functional options pattern.
type Option func(*Loop)

// NewLoop creates a Loop with the required provider and registry,
// applying any optional configuration. This replaces the 30+ field
// struct literal previously duplicated across the CLI entrypoints
// (wiring.go, serve.go, tui.go).
func NewLoop(provider Provider, registry ToolRegistry, opts ...Option) *Loop {
	return newLoop(provider, registry, opts...)
}

// newLoop is the single validating constructor behind NewLoop,
// LoopBuilder.Build, and NewSubAgentLoop. It applies every option, finalizes
// the immutable defaults (finding F2/F9), and records the validation verdict
// so Run refuses an invalid assembly rather than lazily repairing it.
func newLoop(provider Provider, registry ToolRegistry, opts ...Option) *Loop {
	l := &Loop{
		Provider: provider,
		Registry: normalizeRegistry(registry),
	}
	for _, opt := range opts {
		opt(l)
	}
	l.applyAssemblyDefaults()
	l.validationErr = l.Validate()
	return l
}

// Validate checks the assembled Loop invariants. A non-empty Config.Model is
// required: the engine no longer silently selects a vendor default model.
func (l *Loop) Validate() error {
	if l.Config.Model == "" {
		return errors.New("agent: Loop requires Config.Model (no vendor model default is selected)")
	}
	return nil
}

// defaultMaxLoopCycles is the assembly default for LoopConfig.MaxLoopCycles.
const defaultMaxLoopCycles = 50

// applyAssemblyDefaults materializes the immutable defaults and eagerly creates
// every collaborator at assembly time, so Config and collaborators are final
// once the Loop is assembled and no Run ever lazily creates or repairs them.
func (l *Loop) applyAssemblyDefaults() {
	if l.State.CompactionBudgetMultiplier <= 0 {
		l.State.CompactionBudgetMultiplier = 1.0
	}
	if l.Config.MaxLoopCycles <= 0 {
		l.Config.MaxLoopCycles = defaultMaxLoopCycles
	}
	if l.Config.WrapUpThreshold == 0 {
		l.Config.WrapUpThreshold = 1
	}
	if l.Config.RetryBackoff <= 0 {
		l.Config.RetryBackoff = time.Second
	}
	if l.Config.LoopDetectCount <= 0 {
		l.Config.LoopDetectCount = 5
	}
	if l.Config.LoopDetectWindow <= 0 {
		l.Config.LoopDetectWindow = 10
	}
	if l.Hooks == nil {
		l.Hooks = events.NewHookEmitter("", l.Config.SessionID)
	}
	if l.Persister == nil {
		l.Persister = NewSessionPersister(nil, nil, l.Config.SessionID)
	}
	if l.CtxMgr == nil {
		l.CtxMgr = NewContextManager(l.Provider, l.Config.Model)
	}
	if l.CtxMgr.Provider == nil {
		l.CtxMgr.Provider = l.Provider
	}
	if l.CtxMgr.CompactProvider == nil {
		l.CtxMgr.CompactProvider = l.CompactProvider
	}
	if l.CtxMgr.Model == "" {
		l.CtxMgr.Model = l.Config.Model
	}
	if l.CtxMgr.CompactModel == "" {
		l.CtxMgr.CompactModel = l.Config.CompactModel
	}
	if l.CtxMgr.CompactMaxMessages == 0 {
		l.CtxMgr.CompactMaxMessages = l.Config.CompactMaxMessages
	}
	l.CtxMgr.State = &l.State
	l.CtxMgr.OnMessagesReplaced = l.rebasePersistence
	l.CtxMgr.ContextWindow = l.Config.ContextWindow
	l.CtxMgr.CompactionThreshold = l.Config.CompactionThreshold
	l.CtxMgr.RawCompactionThreshold = l.Config.RawCompactionThreshold
	l.CtxMgr.EstimateFactor = l.Config.EstimateFactor
	l.CtxMgr.SystemPrompt = l.Config.SystemPrompt
	l.CtxMgr.SessionID = l.Config.SessionID
	l.CtxMgr.OtelEnabled = l.Config.OtelEnabled
	l.CtxMgr.SpillDir = l.Config.ToolSpillDir
	l.CtxMgr.DB = l.Persister.DB()
	if l.CtxMgr.ReasoningProtectTurns <= 0 {
		l.CtxMgr.ReasoningProtectTurns = 2
	}
	// Wire compaction functions so ContextManager can satisfy the
	// pipeline.Compactor interface and handle chunked fallback. Both
	// paths run against an isolated state view and return the compacted
	// slice — the loop's message state has a single writer (B6).
	l.CtxMgr.compactFn = l.compactMessagesIsolated
	l.CtxMgr.EnsurePruner()

	if l.Config.MaxToolConcurrency > 0 && l.toolConcurrency == nil {
		l.toolConcurrency = pipeline.NewToolConcurrencyMiddleware(l.Config.MaxToolConcurrency)
	}
	if l.Config.MaxSubAgentConcurrency > 0 && l.subAgentSem == nil {
		l.subAgentSem = make(chan struct{}, l.Config.MaxSubAgentConcurrency)
	}

	// Create the LLM client eagerly at assembly. The per-run binding only
	// rebinds its broker-dependent callbacks (OnToken/OnThinking/
	// OnStreamUsage); no Run ever constructs or repairs the client.
	if l.LLM == nil {
		l.LLM = &llm.Client{
			Provider:             l.Provider,
			FallbackProvider:     l.FallbackProvider,
			Breaker:              l.Breaker,
			ProviderName:         l.Config.ProviderName,
			FallbackProviderName: l.Config.FallbackProviderName,
			Model:                l.Config.Model,
			FallbackModel:        l.FallbackModel,
			MaxRetries:           l.Config.MaxRetries,
			RetryBackoff:         l.Config.RetryBackoff,
			ContextWindow:        l.Config.ContextWindow,
			SessionID:            l.Config.SessionID,
			// The two seams the LLM client must not own itself: the provider
			// context key and the tool-layer heartbeat are injected here, so
			// internal/agent/llm imports neither package (yaah-9RCG).
			SessionIDFn:    providers.WithSessionID,
			Heartbeat:      l.Heartbeat,
			Compact:        l.llmCompact,
			Trim:           l.llmTrim,
			StripReasoning: l.StripAllReasoning,
			// The swap trim replaces the replayed history wholesale, so it
			// must go through the same persistence rebase compaction uses:
			// otherwise the discarded rows survive in the DB and a resumed
			// session reloads the foreign history the trim just dropped.
			OnMessagesReplaced: l.rebasePersistence,
			// The request alone cannot name the operator's current request
			// once the loop appends a transient wrap-up/budget notice; the
			// canonical history can (yaah-1109 review).
			CanonicalMessages: l.canonicalMessages,
			OtelEnabled:       l.Config.OtelEnabled,
			OtelVerbose:       l.Config.OtelVerbose,
		}
	}
	// Every path that hands back a client must carry the injected seams, not
	// just the fresh-construction one: a nil SessionIDFn silently drops
	// provider session affinity, a nil Heartbeat drops liveness pings
	// (yaah-9RCG review), and nil persistence/canonical-history seams leave a
	// swap trim desynced from the stored transcript (yaah-1109 review).
	if l.LLM != nil {
		if l.LLM.Breaker == nil {
			l.LLM.Breaker = l.Breaker
		}
		if l.LLM.SessionIDFn == nil {
			l.LLM.SessionIDFn = providers.WithSessionID
		}
		if l.LLM.Heartbeat == nil {
			l.LLM.Heartbeat = l.Heartbeat
		}
		if l.LLM.OnMessagesReplaced == nil {
			l.LLM.OnMessagesReplaced = l.rebasePersistence
		}
		if l.LLM.CanonicalMessages == nil {
			l.LLM.CanonicalMessages = l.canonicalMessages
		}
	}
}

// withBreaker is an assembly option for the session-shared provider-health
// registry (formerly LoopBuilder.Build's post-construction loop.Breaker =).
func assemblyWithBreaker(b *providerhealth.Registry) Option {
	return func(l *Loop) { l.Breaker = b }
}

// withRoleRegistry is an assembly option for the session's own role registry
// (yaah-1000), session state rather than a tuning knob (formerly assigned
// after construction by LoopBuilder.Build).
func assemblyWithRoleRegistry(r *subagent.RoleRegistry) Option {
	return func(l *Loop) { l.roles = r }
}

// withConsolidateFn is an assembly option for the consolidate nudge's
// dispatcher (formerly assigned after construction by LoopBuilder.Build so
// buildPipeline reads it lazily at Run).
func assemblyWithConsolidateFn(fn func(ctx context.Context, kind string)) Option {
	return func(l *Loop) { l.ConsolidateFn = fn }
}

// WithModel sets the model name.
func WithModel(model string) Option {
	return func(l *Loop) { l.Config.Model = model }
}

// WithSystemPrompt sets the system prompt.
func WithSystemPrompt(prompt string) Option {
	return func(l *Loop) { l.Config.SystemPrompt = prompt }
}

// WithView sets the event view for TUI/REPL rendering.
func WithView(v View) Option {
	return func(l *Loop) { l.View = v }
}

// WithMessages sets the initial conversation history (for session resume).
func WithMessages(msgs []types.Message) Option {
	return func(l *Loop) { l.State.Messages = msgs }
}

// WithPreviousSummary seeds the loop state's anchored summary — the
// compaction input resume restores from the session row (yaah-an55).
func WithPreviousSummary(summary string) Option {
	return func(l *Loop) { l.State.PreviousSummary = summary }
}

// WithSessionID sets the session identifier.
func WithSessionID(id string) Option {
	return func(l *Loop) { l.Config.SessionID = id }
}

// WithPersister sets the session persister.
func WithPersister(p *SessionPersister) Option {
	return func(l *Loop) { l.Persister = p }
}

// WithTraceSink sets the trace-write seam directly, for callers that already
// hold it (the LoopBuilder's injected sink). The orchestrator pipeline writes
// session-context, assistant, and tool-output facts through it; a nil sink
// leaves the goatherd_trace slot a noop.
func WithTraceSink(sink TraceSink) Option {
	return func(l *Loop) { l.Config.TraceStore = sink }
}

// WithHooks sets the hook emitter.
func WithHooks(h *HookEmitter) Option {
	return func(l *Loop) { l.Hooks = h }
}

// WithFallback sets the fallback provider and model.
func WithFallback(provider Provider, model string) Option {
	return func(l *Loop) {
		l.FallbackProvider = provider
		l.FallbackModel = model
	}
}

// WithCompactProvider sets the compaction provider and model.
func WithCompactProvider(provider Provider, model string) Option {
	return func(l *Loop) {
		l.CompactProvider = provider
		l.Config.CompactModel = model
	}
}

// WithApprovalMode sets the tool approval mode.
func WithApprovalMode(mode string) Option {
	return func(l *Loop) { l.Config.ApprovalMode = mode }
}

// WithSampling sets the session's sampling overrides (parity W1.4):
// passed through to the provider request. nil leaves a field unset (the
// provider's default); an explicit 0 is a real setting on the wire.
func WithSampling(temperature, topP *float64) Option {
	return func(l *Loop) {
		l.Config.Temperature = temperature
		l.Config.TopP = topP
	}
}

// WithReasoningEffort sets the session's reasoning-effort selection
// (""/low/medium/high), lowered onto the wire as reasoning_effort. Empty
// leaves the field off (the provider's default).
func WithReasoningEffort(effort string) Option {
	return func(l *Loop) {
		l.Config.ReasoningEffort = effort
	}
}

// WithMCPApproval sets the approval policy for MCP-served tools and
// the set of names they registered under.
func WithMCPApproval(mode string, names map[string]bool) Option {
	return func(l *Loop) {
		l.Config.MCPApproval = mode
		l.Config.MCPToolNames = names
	}
}

// WithSavedAllow sets the persisted-"always" consultant (yaah-x6vi.6):
// consulted by the evaluator only to lift an ask — a deny from the ruleset
// or a posture is terminal and the consultant can never widen it. Nil (the
// default) means no store is wired and every ask routes to the bridge.
func WithSavedAllow(fn func(name, resource string) bool) Option {
	return func(l *Loop) { l.Config.SavedAllow = fn }
}

// WithSteer sets the mid-turn steering channel.
func WithSteer(ch <-chan string) Option {
	return func(l *Loop) { l.Steer = ch }
}

// WithFollowUps sets the follow-up message channel.
func WithFollowUps(ch <-chan string) Option {
	return func(l *Loop) { l.FollowUps = ch }
}

// WithSteerQueue sets the addressable user-typed steering queue.
func WithSteerQueue(q *promptqueue.Queue) Option {
	return func(l *Loop) { l.SteerQueue = q }
}

// WithFollowUpQueue sets the addressable user-typed follow-up queue.
func WithFollowUpQueue(q *promptqueue.Queue) Option {
	return func(l *Loop) { l.FollowUpQueue = q }
}

// WithBackgroundJobs attaches the session's background sub-agent manager
// so the loop can register its broker event hooks for background jobs at
// Run start.
func WithBackgroundJobs(mgr *jobs.BackgroundJobs) Option {
	return func(l *Loop) { l.BackgroundJobs = mgr }
}

// WithUsageHooks sets the per-call usage observation hooks: onUsage fires
// with the loop's running totals after every LLM call (incremental
// persistence), onSubUsage fires when a blocking sub-agent dispatch's
// usage folds in (sub-agent attribution).
func WithUsageHooks(onUsage, onSubUsage func(types.Usage)) Option {
	return func(l *Loop) {
		l.OnUsage = onUsage
		l.OnSubUsage = onSubUsage
	}
}

// WithTitleHook sets the title-transition hook: it fires when the
// session's title transitions from empty (the first user message that
// derives one, mirroring the store's one-shot TouchSession rule).
func WithTitleHook(onTitle func(title string, updatedAt int64)) Option {
	return func(l *Loop) { l.OnTitle = onTitle }
}

// WithBeforeViewEvents sets the callback that runs on the BrokerView
// forwarder goroutine immediately before this Run's broker events begin.
func WithBeforeViewEvents(fn func()) Option {
	return func(l *Loop) { l.BeforeViewEvents = fn }
}

// WithContextUsageHook sets the exact provider-reported prompt-occupancy
// observer (read-only: never changes cumulative usage or the Last* state).
func WithContextUsageHook(fn func(types.Usage)) Option {
	return func(l *Loop) { l.OnContextUsage = fn }
}

// WithStreamUsageHook sets the in-flight streaming-call usage observer (not
// folded into loop totals).
func WithStreamUsageHook(fn func(types.Usage)) Option {
	return func(l *Loop) { l.OnStreamUsage = fn }
}

// WithApproveFn sets the plain approval handler.
func WithApproveFn(fn func(name, args string) bool) Option {
	return func(l *Loop) { l.ApproveFn = fn }
}

// WithSubAgentApprove sets the session's approval bridge for sub-agent
// permission requests.
func WithSubAgentApprove(fn jobs.SubAgentApproveFn) Option {
	return func(l *Loop) { l.SubAgentApprove = fn }
}

// WithApproveCallFn sets the call-aware approval handler (takes precedence
// over WithApproveFn).
func WithApproveCallFn(fn func(ctx context.Context, callID, name, args string) bool) Option {
	return func(l *Loop) { l.ApproveCallFn = fn }
}

// WithContinueAfterMaxIter sets the max-iteration continuation callback.
func WithContinueAfterMaxIter(fn func() bool) Option {
	return func(l *Loop) { l.ContinueAfterMaxIter = fn }
}

// WithConflictTracker sets the file conflict tracker.
func WithConflictTracker(t toolcontract.ConflictDetector) Option {
	return func(l *Loop) {
		if toolcontract.IsNil(t) {
			t = nil
		}
		l.ConflictTracker = t
	}
}

// WithToolsLevel sets the tool visibility level.
func WithToolsLevel(level ToolsLevel) Option {
	return func(l *Loop) { l.Config.ToolsLevel = level }
}

// WithPersonaTools narrows the advertised toolset to the session
// persona's tools list (yaah-21uk.12); an empty list narrows nothing.
func WithPersonaTools(names []string) Option {
	return func(l *Loop) { l.Config.PersonaTools = names }
}

// WithPermissionRulesets sets the merged permission ruleset (parity W5):
// global config rules first, persona rules appended after so the persona
// wins on overlap. Empty or nil leaves the gates exactly as before.
func WithPermissionRulesets(rules permissions.Rules) Option {
	return func(l *Loop) { l.Config.Permissions = rules }
}

// WithOtel enables OpenTelemetry tracing.
func WithOtel(enabled, verbose bool) Option {
	return func(l *Loop) {
		l.Config.OtelEnabled = enabled
		l.Config.OtelVerbose = verbose
	}
}

// WithSubAgentConcurrency sets the sub-agent concurrency cap and timeouts.
func WithSubAgentConcurrency(max int, stuckTimeout time.Duration, stuckTimeouts map[string]time.Duration) Option {
	return func(l *Loop) {
		l.Config.MaxSubAgentConcurrency = max
		l.Config.StuckChildTimeout = stuckTimeout
		l.Config.StuckChildTimeouts = stuckTimeouts
	}
}

// AgentConfig holds the full set of tuning parameters typically derived
// from config.yaml. Use WithAgentConfig to apply them all at once.
type AgentConfig struct {
	// ProviderName labels the loop's provider in error envelopes. It is
	// resolved at wiring time and is not a config.Defaults knob.
	ProviderName string
	// FallbackProviderName labels the fallback provider in error
	// envelopes. Resolved at wiring time; empty means none.
	FallbackProviderName   string
	MaxLoopCycles          int
	MaxToolTurns           int
	MaxRetries             int
	RetryBackoffSecs       int
	ContextWindow          int
	CompactionThreshold    float64
	RawCompactionThreshold float64
	CompactMaxMessages     int
	EstimateFactor         float64
	QualityGates           map[string][]string
	LoopDetectCount        int
	LoopDetectWindow       int
	IntentSteerAfter       int
	IntentHaltAfter        int
	EvidenceGuardNudge     int
	EvidenceGuardHalt      int
	MaxToolConcurrency     int
	WrapUpThreshold        int
	MaxInlineToolsPerTurn  int
	PromptCaching          bool

	// Consolidation "nudge" cadence (docs/compaction-as-sleep.md §7):
	// fire the consolidate middleware every N turns or N tool results.
	// Both 0 = disabled.
	ConsolidateTurnsInterval int
	ConsolidateItersInterval int

	// ToolSpillDir is injected straight into LoopConfig.ToolSpillDir.
	ToolSpillDir          string
	ReasoningProtectTurns int
	ToolResultMaxLines    int
	ToolResultMaxBytes    int
	PruneProtectTokens    int
	PruneMinReclaim       int
	PruneMinTurns         int
	PrunePressureFraction float64
	JSONMode              bool

	// OpenTodos reports how many todo items are still non-terminal. When
	// non-nil and non-zero at a run's first request, the loop injects a
	// transient notice telling the model to finish or cancel them
	// (yaah-dax8). Nil means the session has no todo surface.
	OpenTodos func() int
}

// WithAgentConfig applies all tuning parameters from an AgentConfig.
// Zero values are left unset (the assembly constructor fills the defaults).
func WithAgentConfig(cfg AgentConfig) Option {
	return func(l *Loop) {
		l.Config.ProviderName = cfg.ProviderName
		l.Config.FallbackProviderName = cfg.FallbackProviderName
		l.Config.MaxLoopCycles = cfg.MaxLoopCycles
		l.Config.MaxToolTurns = cfg.MaxToolTurns
		l.Config.MaxRetries = cfg.MaxRetries
		if cfg.RetryBackoffSecs > 0 {
			l.Config.RetryBackoff = time.Duration(cfg.RetryBackoffSecs) * time.Second
		}
		l.Config.ContextWindow = cfg.ContextWindow
		l.Config.CompactionThreshold = cfg.CompactionThreshold
		l.Config.RawCompactionThreshold = cfg.RawCompactionThreshold
		l.Config.CompactMaxMessages = cfg.CompactMaxMessages
		l.Config.EstimateFactor = cfg.EstimateFactor
		l.Config.QualityGates = cfg.QualityGates
		l.Config.LoopDetectCount = cfg.LoopDetectCount
		l.Config.LoopDetectWindow = cfg.LoopDetectWindow
		l.Config.IntentSteerAfter = cfg.IntentSteerAfter
		l.Config.IntentHaltAfter = cfg.IntentHaltAfter
		l.Config.EvidenceGuardNudge = cfg.EvidenceGuardNudge
		l.Config.EvidenceGuardHalt = cfg.EvidenceGuardHalt
		l.Config.MaxToolConcurrency = cfg.MaxToolConcurrency
		l.Config.WrapUpThreshold = cfg.WrapUpThreshold
		l.Config.MaxInlineToolsPerTurn = cfg.MaxInlineToolsPerTurn
		l.Config.PromptCaching = cfg.PromptCaching
		l.Config.ConsolidateTurnsInterval = cfg.ConsolidateTurnsInterval
		l.Config.ConsolidateItersInterval = cfg.ConsolidateItersInterval
		l.Config.ToolSpillDir = cfg.ToolSpillDir
		l.Config.JSONMode = cfg.JSONMode
		if cfg.OpenTodos != nil {
			l.Config.OpenTodos = cfg.OpenTodos
		}
		if l.CtxMgr == nil {
			l.CtxMgr = &ContextManager{}
		}
		l.CtxMgr.ReasoningProtectTurns = cfg.ReasoningProtectTurns
		l.CtxMgr.ToolResultMaxLines = cfg.ToolResultMaxLines
		l.CtxMgr.ToolResultMaxBytes = cfg.ToolResultMaxBytes
		l.CtxMgr.PruneProtectTokens = cfg.PruneProtectTokens
		l.CtxMgr.PruneMinReclaim = cfg.PruneMinReclaim
		l.CtxMgr.PruneMinTurns = cfg.PruneMinTurns
		l.CtxMgr.PrunePressureFraction = cfg.PrunePressureFraction
		l.CtxMgr.SpillDir = cfg.ToolSpillDir
	}
}
