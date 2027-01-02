package agent

import (
	"sync/atomic"

	"github.com/goatherdai/yaah/internal/agent/llm"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/pubsub"
	"github.com/goatherdai/yaah/internal/types"
)

// runState holds the per-run mutable state of one Loop.Run invocation. A fresh
// runState is created inside Run (finding F2/F9), so a reused Loop never lazily
// repairs or replaces collaborators and every Run gets its own event
// generation (finding A4). The Loop itself is immutable assembly; runState
// embeds it so promoted Loop fields/methods stay reachable.
type runState struct {
	*Loop

	broker     *pubsub.Broker[Event]
	brokerView *BrokerView
	// brokerClosed is true once publishDone closed the broker. It is
	// unsynchronized BY DESIGN: Runs on one Loop must be sequential —
	// concurrent Runs on a single Loop are not supported. Each Run now owns its
	// own runState, so this marks retirement of THIS generation's broker.
	brokerClosed bool

	// traceMw is the pipeline's goatherd trace middleware (nil when tracing is
	// off), hung on the run state by buildPipeline. Dispatch writes each call's
	// trace declaration through it the moment the call starts, so the trace
	// records intent before outcome (yaah-4nsi). Set before any run goroutine
	// starts and read by them.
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

	toolIDGen atomic.Int64

	// subAgentIDGen assigns each spawned sub-agent a unique identifier
	// ("sa-N"), independent of tool-execution IDs, so views can correlate
	// a sub-agent's start/end/result across events and with its tool call.
	subAgentIDGen atomic.Int64
}

// newRunState assembles the per-run state for one Run and binds the Loop's
// collaborators to this Run's event generation.
func (l *Loop) newRunState() *runState {
	return l.newRunStateWithView(l.View)
}

// newRunStateWithView is newRunState with an explicit view, letting ForceCompact
// bind a view-less run state (no broker/forwarder goroutine) without mutating
// the immutable Loop.View.
func (l *Loop) newRunStateWithView(view View) *runState {
	r := &runState{Loop: l}
	// Create the event broker for this Run. publishDone closes the broker at
	// the end of every Run; a reused Loop re-arms eventing here instead of
	// silently dropping events on later Runs (finding A4).
	if view != nil {
		r.broker = pubsub.NewBroker[Event]()
		r.brokerView = NewBrokerViewWithSync(r.broker, view, l.BeforeViewEvents)
	}
	r.bind(view)
	return r
}

// bind re-points the Loop's run-scoped callbacks at this Run's event
// generation. The collaborators themselves (LLM, CtxMgr, Hooks, Persister,
// concurrency gates) were created eagerly by the constructor; this never
// creates or repairs them, it only rebinds their per-run callbacks.
func (r *runState) bind(view View) {
	l := r.Loop
	// Compaction cards ride the live broker: rebind per Run (like the
	// title hook below) so a reused Loop's context manager never
	// publishes into a closed generation. Before yaah-8jou.6 the field
	// was only set in tests, so no compaction event ever reached a view.
	if l.CtxMgr != nil {
		l.CtxMgr.Broker = r.broker
		l.CtxMgr.State = &l.State
		l.CtxMgr.OnMessagesReplaced = l.rebasePersistence
		// Wire compaction functions so ContextManager can satisfy the
		// pipeline.Compactor interface and handle chunked fallback. Both
		// paths run against an isolated state view and return the compacted
		// slice — the loop's message state has a single writer (B6).
		l.CtxMgr.compactFn = l.compactMessagesIsolated
	}
	// Title notifications ride the live broker: the persister fires the
	// hook during a prompt Run, when this loop's broker exists, so
	// rebinding per Run (like publishTokenDelta) always targets the
	// current generation.
	if l.Persister != nil && view != nil {
		l.Persister.OnTitle = func(title string, updatedAt int64) {
			r.publishTitle(title, updatedAt)
			if l.OnTitle != nil {
				l.OnTitle(title, updatedAt)
			}
		}
	}
	if l.LLM != nil {
		var onToken llm.TokenCallback
		var onThinking llm.ThinkingCallback
		if r.broker != nil {
			onToken = r.publishTokenDelta
			onThinking = r.publishThinking
		}
		// Rebind the streaming callbacks to the current broker — closures
		// captured by a previous Run reference a closed broker.
		l.LLM.OnToken = onToken
		l.LLM.OnThinking = onThinking
		// Rebind the observation seam on every Run, including an injected
		// client. A method value follows the current loop fields; when no
		// observer is installed, detach it so a previous generation cannot
		// report into a retired control channel.
		if l.OnContextUsage != nil || l.OnStreamUsage != nil {
			l.LLM.OnStreamUsage = l.observeStreamUsage
		} else {
			l.LLM.OnStreamUsage = nil
		}
	}
}

// publishTokenDelta and publishThinking are method values so rebinding
// across broker generations always targets the live broker field.
func (r *runState) publishTokenDelta(token string) {
	if r.broker != nil {
		r.broker.Publish(&TokenDeltaEvent{Text: token})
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
func (r *runState) publishTitle(title string, updatedAt int64) {
	if r.broker != nil {
		r.broker.PublishMustDeliver(&TitleSetEvent{Title: title, UpdatedAt: updatedAt})
	}
}

func (r *runState) publishThinking(text string) {
	if r.broker != nil {
		r.broker.Publish(&ThinkingEvent{Text: text})
	}
}
