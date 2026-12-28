package agent

import (
	"time"

	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/agent/llm"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/providers"
	"github.com/goatherdai/yaah/internal/pubsub"
	"github.com/goatherdai/yaah/internal/types"
)

// initMessages appends the user input to the conversation, persisting
// messages and emitting session-start hooks for new conversations. Parts
// (multimodal prompt members) attach to the user row when present; the
// text stays the transcript projection.
func (l *Loop) initMessages(userInput string, parts []types.ContentPart) {
	user := types.UserMsg(userInput)
	if len(parts) > 0 {
		user = types.UserMsgWithParts(userInput, parts)
	}
	if l.State.Messages != nil {
		l.State.Messages = append(l.State.Messages, user)
		l.Persister.Persist(l.State.Messages[len(l.State.Messages)-1])
	} else {
		l.State.Messages = []types.Message{
			types.SystemMsg(l.Config.SystemPrompt),
			user,
		}
		l.Hooks.Emit(HookEvent{
			Event: events.SessionStart,
			Model: l.Config.Model,
		})
		l.Persister.Persist(l.State.Messages[0])
		l.Persister.Persist(l.State.Messages[1])
	}
}

// ctxMgr returns the CtxMgr, creating one lazily if needed.
// This avoids nil panics when tests call context methods directly
// without going through Run → applyDefaults. It is called from
// concurrent tool goroutines (truncateToolResult), so the lazy fill
// is mutex-guarded.
func (l *Loop) ctxMgr() *ContextManager {
	l.ctxMgrMu.Lock()
	defer l.ctxMgrMu.Unlock()
	if l.CtxMgr == nil {
		var db *memory.DB
		if l.Persister != nil {
			db = l.Persister.DB()
		}
		l.CtxMgr = &ContextManager{
			ContextWindow:  l.Config.ContextWindow,
			EstimateFactor: l.Config.EstimateFactor,
			OtelEnabled:    l.Config.OtelEnabled,
			SystemPrompt:   l.Config.SystemPrompt,
			SessionID:      l.Config.SessionID,
			DB:             db,
			State:          &l.State,
			Broker:         l.broker,
		}
	}
	if l.CtxMgr.State == nil {
		l.CtxMgr.State = &l.State
	}
	if l.CtxMgr.OnMessagesReplaced == nil {
		l.CtxMgr.OnMessagesReplaced = l.rebasePersistence
	}
	if l.State.CompactionBudgetMultiplier <= 0 {
		l.State.CompactionBudgetMultiplier = 1.0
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
	if l.CtxMgr.ContextWindow == 0 {
		l.CtxMgr.ContextWindow = l.Config.ContextWindow
	}
	if l.CtxMgr.RawCompactionThreshold == 0 {
		l.CtxMgr.RawCompactionThreshold = l.Config.RawCompactionThreshold
	}
	if l.CtxMgr.CompactMaxMessages == 0 {
		l.CtxMgr.CompactMaxMessages = l.Config.CompactMaxMessages
	}
	if l.CtxMgr.SystemPrompt == "" {
		l.CtxMgr.SystemPrompt = l.Config.SystemPrompt
	}
	if l.CtxMgr.ReasoningProtectTurns <= 0 {
		l.CtxMgr.ReasoningProtectTurns = 2
	}
	l.CtxMgr.EnsurePruner()
	return l.CtxMgr
}

// applyDefaults sets default values for Loop fields.
func (l *Loop) applyDefaults() {
	if l.CtxMgr == nil {
		l.CtxMgr = NewContextManager(l.Provider, l.Config.Model)
	}
	l.CtxMgr.State = &l.State
	l.CtxMgr.OnMessagesReplaced = l.rebasePersistence
	l.CtxMgr.ContextWindow = l.Config.ContextWindow
	l.CtxMgr.CompactionThreshold = l.Config.CompactionThreshold
	l.CtxMgr.RawCompactionThreshold = l.Config.RawCompactionThreshold
	l.CtxMgr.EstimateFactor = l.Config.EstimateFactor
	l.CtxMgr.SystemPrompt = l.Config.SystemPrompt
	l.CtxMgr.CompactProvider = l.CompactProvider
	l.CtxMgr.CompactModel = l.Config.CompactModel
	l.CtxMgr.SessionID = l.Config.SessionID
	l.CtxMgr.OtelEnabled = l.Config.OtelEnabled
	l.CtxMgr.SpillDir = l.Config.ToolSpillDir
	if l.CtxMgr.ReasoningProtectTurns <= 0 {
		l.CtxMgr.ReasoningProtectTurns = 2
	}
	l.CtxMgr.EnsurePruner()

	// Wire compaction functions so ContextManager can satisfy the
	// pipeline.Compactor interface and handle chunked fallback. Both
	// paths run against an isolated state view and return the compacted
	// slice — the loop's message state has a single writer (B6).
	l.CtxMgr.compactFn = l.compactMessagesIsolated

	if l.State.CompactionBudgetMultiplier <= 0 {
		l.State.CompactionBudgetMultiplier = 1.0
	}
	if l.Config.MaxLoopCycles <= 0 {
		l.Config.MaxLoopCycles = 50
	}
	if l.Config.WrapUpThreshold == 0 {
		l.Config.WrapUpThreshold = 1
	}
	if l.Config.Model == "" {
		l.Config.Model = "deepseek-v4-pro"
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
	if l.Config.MaxToolConcurrency > 0 && l.toolConcurrency == nil {
		l.toolConcurrency = pipeline.NewToolConcurrencyMiddleware(l.Config.MaxToolConcurrency)
	}
	if l.Config.MaxSubAgentConcurrency > 0 && l.subAgentSem == nil {
		l.subAgentSem = make(chan struct{}, l.Config.MaxSubAgentConcurrency)
	}
	if l.Hooks == nil {
		l.Hooks = events.NewHookEmitter("", l.Config.SessionID)
	}
	if l.Persister == nil {
		l.Persister = NewSessionPersister(nil, nil, l.Config.SessionID)
	}
	// Attach the session DB after the default persister exists; creating the
	// manager earlier in this function would otherwise leave CtxMgr.DB nil.
	if l.CtxMgr != nil && l.Persister != nil {
		l.CtxMgr.DB = l.Persister.DB()
	}
	// (Re)create the event broker for this Run. publishDone closes the
	// broker at the end of every Run; a reused Loop re-arms eventing here
	// instead of silently dropping events on later Runs (finding A4).
	if l.View != nil && (l.broker == nil || l.brokerClosed) {
		l.broker = pubsub.NewBroker[Event]()
		l.brokerView = NewBrokerViewWithSync(l.broker, l.View, l.BeforeViewEvents)
		l.brokerClosed = false
	}
	// Compaction cards ride the live broker: rebind per Run (like the
	// title hook below) so a reused Loop's context manager never
	// publishes into a closed generation. Before yaah-8jou.6 the field
	// was only set in tests, so no compaction event ever reached a view.
	if l.CtxMgr != nil {
		l.CtxMgr.Broker = l.broker
	}
	// Title notifications ride the live broker: the persister fires the
	// hook during a prompt Run, when this loop's broker exists, so
	// rebinding per Run (like publishTokenDelta) always targets the
	// current generation.
	if l.Persister != nil && l.View != nil {
		l.Persister.OnTitle = func(title string, updatedAt int64) {
			l.publishTitle(title, updatedAt)
			if l.OnTitle != nil {
				l.OnTitle(title, updatedAt)
			}
		}
	}
	if l.LLM == nil {
		var onToken llm.TokenCallback
		var onThinking llm.ThinkingCallback
		if l.broker != nil {
			onToken = l.publishTokenDelta
			onThinking = l.publishThinking
		}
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
			Heartbeat:      jobs.SendHeartbeat,
			OnToken:        onToken,
			OnThinking:     onThinking,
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
	} else if l.broker != nil {
		// Rebind the streaming callbacks to the current broker — closures
		// captured by a previous Run reference a closed broker.
		l.LLM.OnToken = l.publishTokenDelta
		l.LLM.OnThinking = l.publishThinking
	}
	// Rebind the observation seam on every Run, including an injected client.
	// A method value follows the current loop fields; when no observer is
	// installed, detach it so a previous generation cannot report into a
	// retired control channel.
	if l.LLM != nil {
		if l.OnContextUsage != nil || l.OnStreamUsage != nil {
			l.LLM.OnStreamUsage = l.observeStreamUsage
		} else {
			l.LLM.OnStreamUsage = nil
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
			l.LLM.Heartbeat = jobs.SendHeartbeat
		}
		if l.LLM.OnMessagesReplaced == nil {
			l.LLM.OnMessagesReplaced = l.rebasePersistence
		}
		if l.LLM.CanonicalMessages == nil {
			l.LLM.CanonicalMessages = l.canonicalMessages
		}
	}
}

// canonicalMessages reports the loop's conversation history for the current
// turn. It is the request-transformation-free view: prepareRequestMessages
// prunes and repairs into a copy, and buildTurnRequest appends the transient
// wrap-up/budget notice there, so the request cannot say which user message is
// the operator's current ask (yaah-1109 review). A method value keeps the seam
// pointed at the live state across Runs.
func (l *Loop) canonicalMessages() []types.Message {
	return l.State.Messages
}

// publishTokenDelta and publishThinking are method values so rebinding
// across broker generations always targets the live l.broker field.
func (l *Loop) publishTokenDelta(token string) {
	if l.broker != nil {
		l.broker.Publish(&TokenDeltaEvent{Text: token})
	}
}

// publishTitle forwards a title transition (empty → first derived title)
// to the broker; the ACP view translates it into session_info_update.
//
// Must-deliver (yaah-8jou.6): the transition fires at most once per untitled
// session, so a lossy drop leaves the client naming that session nothing for
// the whole run. The fan-out costs at most the broker's 50ms budget and runs
// on the loop's own goroutine (Persister.Persist), which holds no lock a
// view's HandleEvent would need.
func (l *Loop) publishTitle(title string, updatedAt int64) {
	if l.broker != nil {
		l.broker.PublishMustDeliver(&TitleSetEvent{Title: title, UpdatedAt: updatedAt})
	}
}

func (l *Loop) publishThinking(text string) {
	if l.broker != nil {
		l.broker.Publish(&ThinkingEvent{Text: text})
	}
}
