package agent

import (
	"context"

	"go.opentelemetry.io/otel/trace"

	"github.com/goatherdai/yaah/internal/agent/llm"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/providerhealth"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/types"
)

// testLoopModel is the explicit model every white-box test loop carries when
// the test did not supply one. The engine no longer selects a vendor default
// model, so assembly validation requires a non-empty Config.Model.
const testLoopModel = "test-model"

// loopSpec mirrors Loop's assembly fields so white-box tests can keep a concise
// literal while still constructing through the single validated constructor
// (yaah-82w6 item D). It is test-only: production code has no second
// construction path or post-construction mutation.
type loopSpec struct {
	Config LoopConfig
	State  LoopState

	Provider Provider
	Registry ToolRegistry
	View     View

	BeforeViewEvents func()

	pipelineOverride *pipeline.Pipeline

	LLM     *llm.Client
	Breaker *providerhealth.Registry

	CompactProvider  Provider
	FallbackProvider Provider
	FallbackModel    string

	Persister *SessionPersister
	Hooks     *HookEmitter

	FollowUps <-chan string
	Steer     <-chan string

	SteerQueue    *promptqueue.Queue
	FollowUpQueue *promptqueue.Queue

	OnUsage        func(types.Usage)
	OnContextUsage func(types.Usage)
	OnStreamUsage  func(types.Usage)
	OnTitle        func(title string, updatedAt int64)
	OnSubUsage     func(types.Usage)

	ConsolidateFn func(ctx context.Context, kind string)

	BackgroundJobs *jobs.BackgroundJobs

	ApproveFn            func(name, args string) bool
	ApproveCallFn        func(ctx context.Context, callID, name, args string) bool
	ContinueAfterMaxIter func() bool
	ConflictTracker      toolcontract.ConflictDetector
	CtxMgr               *ContextManager

	toolConcurrency *pipeline.ToolConcurrencyMiddleware
	subAgentSem     chan struct{}

	roles *subagent.RoleRegistry
}

// newTestLoopFromSpec builds a Loop through the production validating
// constructor, applying the test's assembly literal as an option.
func newTestLoopFromSpec(s loopSpec) *Loop {
	return buildTestLoopFromSpec(s, true)
}

// newTestLoopWithoutModel builds a Loop from a spec without supplying a test
// model, for tests that assert behavior of an unset Config.Model (e.g.
// providerError's label degradation).
func newTestLoopWithoutModel(s loopSpec) *Loop {
	return buildTestLoopFromSpec(s, false)
}

func buildTestLoopFromSpec(s loopSpec, fillModel bool) *Loop {
	opts := []Option{func(l *Loop) {
		l.Config = s.Config
		l.State = s.State
		l.View = s.View
		l.BeforeViewEvents = s.BeforeViewEvents
		l.pipelineOverride = s.pipelineOverride
		l.LLM = s.LLM
		l.Breaker = s.Breaker
		l.CompactProvider = s.CompactProvider
		l.FallbackProvider = s.FallbackProvider
		l.FallbackModel = s.FallbackModel
		l.Persister = s.Persister
		l.Hooks = s.Hooks
		l.FollowUps = s.FollowUps
		l.Steer = s.Steer
		l.SteerQueue = s.SteerQueue
		l.FollowUpQueue = s.FollowUpQueue
		l.OnUsage = s.OnUsage
		l.OnContextUsage = s.OnContextUsage
		l.OnStreamUsage = s.OnStreamUsage
		l.OnTitle = s.OnTitle
		l.OnSubUsage = s.OnSubUsage
		l.ConsolidateFn = s.ConsolidateFn
		l.BackgroundJobs = s.BackgroundJobs
		l.ApproveFn = s.ApproveFn
		l.ApproveCallFn = s.ApproveCallFn
		l.ContinueAfterMaxIter = s.ContinueAfterMaxIter
		l.ConflictTracker = s.ConflictTracker
		l.CtxMgr = s.CtxMgr
		l.toolConcurrency = s.toolConcurrency
		l.subAgentSem = s.subAgentSem
		l.roles = s.roles
		if fillModel && l.Config.Model == "" {
			l.Config.Model = testLoopModel
		}
	}}
	return NewLoop(s.Provider, s.Registry, opts...)
}

// Test-only shims for single-shot white-box tests: each call binds a fresh
// per-run state, matching the old Loop-shaped methods the tests were written
// against. Production code has no such Loop methods — the per-run state owns
// them. Stateful tests use an explicit runState instead.
func (l *Loop) buildPipeline() *pipeline.Pipeline { return l.newRunState().buildPipeline() }

func (l *Loop) toPipelineConfig() pipeline.PipelineConfig { return l.newRunState().toPipelineConfig() }

func (l *Loop) buildToolsForLevel() []types.ToolDef { return l.newRunState().buildToolsForLevel() }

func (l *Loop) buildTurnRequest(ctx context.Context, iter int, messages []types.Message, pipe *pipeline.Pipeline, turnSpan trace.Span) (*pipeline.Step, types.ChatRequest, error) {
	return l.newRunState().buildTurnRequest(ctx, iter, messages, pipe, turnSpan)
}

func (l *Loop) executeToolPhase(turnCtx context.Context, iter int, msg types.Message, messages *[]types.Message, step **pipeline.Step, pipe *pipeline.Pipeline, turnSpan trace.Span) error {
	return l.newRunState().executeToolPhase(turnCtx, iter, msg, messages, step, pipe, turnSpan)
}

func (l *Loop) newDispatch(idx int, call types.ToolCall) *toolDispatch {
	return l.newRunState().newDispatch(idx, call)
}
