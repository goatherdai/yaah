package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// contextProbeProvider holds the second LLM call open so the test can prove
// the first call's exact occupancy reached ctrl before the whole Run returned.
// Its first response requests the echo tool registered below.
type contextProbeProvider struct {
	mu       sync.Mutex
	calls    int
	probed   chan struct{}
	release  chan struct{}
	midRun   []control.ContextInfo
	midUsage []control.UsageInfo
	ctrl     <-chan control.Msg
}

func (p *contextProbeProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	p.mu.Lock()
	p.calls++
	call := p.calls
	p.mu.Unlock()
	if call == 1 {
		return &types.ChatResponse{
			Choices: []types.Choice{{
				Message: types.Message{Role: "assistant", ToolCalls: []types.ToolCall{{
					ID: "call-1", Type: "function",
					Function: types.ToolCallFn{Name: "echo", Arguments: `{"text":"hi"}`},
				}}},
				FinishReason: "tool_calls",
			}},
			Usage: types.Usage{
				PromptTokens: 10, CachedPromptTokens: 90,
				CompletionTokens: 5, TotalTokens: 15,
			},
		}, nil
	}

	// The first call has returned to the loop, but the Run is still blocked
	// here. Only a live observation can have published its ContextInfo.
	p.mu.Lock()
	for {
		select {
		case msg := <-p.ctrl:
			switch m := msg.(type) {
			case *control.ContextInfo:
				p.midRun = append(p.midRun, *m)
			case *control.UsageInfo:
				p.midUsage = append(p.midUsage, *m)
			}
		default:
			// Close only after the drain: the test uses this as the handshake
			// that all mid-run control messages have been collected.
			close(p.probed)
			p.mu.Unlock()
			select {
			case <-p.release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return &types.ChatResponse{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "done"},
					FinishReason: "stop",
				}},
				Usage: types.Usage{PromptTokens: 120, CompletionTokens: 5, TotalTokens: 125},
			}, nil
		}
	}
}

func newContextProbeSession(ctrl chan control.Msg, provider agent.Provider) *AgentSession {
	cfg := &config.Config{}
	cfg.Agent.Default.ContextWindow = 1000
	s := &AgentSession{
		cfg:                cfg,
		provider:           provider,
		modelName:          "context-probe-model",
		modelContextWindow: 1000,
		ctrlCh:             ctrl,
		toolReg:            tools.NewEmptyRegistry(),
		approvalMode:       "allow",
	}
	s.toolReg.Register(&echoTool{})
	return s
}

func TestRunPromptPublishesExactContextInfoBeforeRunReturns(t *testing.T) {
	ctrl := make(chan control.Msg, 16)
	provider := &contextProbeProvider{
		probed:  make(chan struct{}),
		release: make(chan struct{}),
		ctrl:    ctrl,
	}
	s := newContextProbeSession(ctrl, provider)

	done := make(chan error, 1)
	go func() {
		_, _, err := s.RunPrompt(context.Background(), "hello")
		done <- err
	}()

	select {
	case <-provider.probed:
	case <-time.After(5 * time.Second):
		t.Fatal("second LLM call never reached the mid-run probe")
	}
	provider.mu.Lock()
	midRun := append([]control.ContextInfo(nil), provider.midRun...)
	provider.mu.Unlock()
	if len(midRun) == 0 {
		close(provider.release)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		t.Fatal("no ContextInfo reached ctrl while the Run was still in flight")
	}
	first := midRun[0]
	if first.LastPromptTokens != 10 || first.LastPromptTokensInclusive != 100 || first.Window != 1000 {
		t.Errorf("live ContextInfo = %+v, want prompt 10 / inclusive 100 / window 1000", first)
	}
	if first.Tokens != 0 {
		t.Errorf("live ContextInfo Tokens = %d, want no estimated live usage", first.Tokens)
	}
	provider.mu.Lock()
	midUsage := append([]control.UsageInfo(nil), provider.midUsage...)
	provider.mu.Unlock()
	if len(midUsage) == 0 {
		close(provider.release)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		t.Fatal("no UsageInfo reached ctrl while the Run was still in flight")
	}
	live := midUsage[0]
	if live.Agent.PromptTokens != 10 || live.Agent.PromptTokensInclusive != 100 ||
		live.Agent.CachedTokens != 90 || live.Agent.CompletionTokens != 5 ||
		live.Agent.TotalTokens != 15 {
		t.Errorf("live Agent usage = %+v, want prompt 10 inclusive 100 cached 90 completion 5 total 15", live.Agent)
	}
	if live.Sub.TotalTokens != 0 {
		t.Errorf("live Sub usage = %+v, want zero", live.Sub)
	}

	close(provider.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunPrompt: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunPrompt did not return after releasing the provider")
	}
}

func TestRunPromptPublishesCacheOnlyContextInfoBeforeRunReturns(t *testing.T) {
	ctrl := make(chan control.Msg, 16)
	provider := &contextProbeProvider{
		probed:  make(chan struct{}),
		release: make(chan struct{}),
		ctrl:    ctrl,
	}
	s := newContextProbeSession(ctrl, &cacheOnlyContextProvider{inner: provider})

	done := make(chan error, 1)
	go func() {
		_, _, err := s.RunPrompt(context.Background(), "hello")
		done <- err
	}()

	select {
	case <-provider.probed:
	case <-time.After(5 * time.Second):
		t.Fatal("second LLM call never reached the mid-run probe")
	}
	provider.mu.Lock()
	midRun := append([]control.ContextInfo(nil), provider.midRun...)
	provider.mu.Unlock()
	if len(midRun) == 0 {
		close(provider.release)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		t.Fatal("no cache-only ContextInfo reached ctrl while the Run was still in flight")
	}
	first := midRun[0]
	if first.LastPromptTokens != 0 || first.LastPromptTokensInclusive != 90 || first.Window != 1000 {
		t.Errorf("cache-only live ContextInfo = %+v, want prompt 0 / inclusive 90 / window 1000", first)
	}
	if first.Tokens != 0 {
		t.Errorf("cache-only live ContextInfo Tokens = %d, want no estimated live usage", first.Tokens)
	}

	close(provider.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunPrompt: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunPrompt did not return after releasing the provider")
	}
}

func TestRunPromptSkipsLiveContextInfoWithoutExactPromptCount(t *testing.T) {
	ctrl := make(chan control.Msg, 16)
	provider := &contextProbeProvider{
		probed:  make(chan struct{}),
		release: make(chan struct{}),
		ctrl:    ctrl,
	}
	// Replace every response's usage with an output-only report: there is no
	// exact prompt occupancy to publish, so only the estimated end-of-run
	// fallback may follow once the Run returns.
	s := newContextProbeSession(ctrl, &outputOnlyContextProvider{inner: provider})

	done := make(chan error, 1)
	go func() {
		_, _, err := s.RunPrompt(context.Background(), "hello")
		done <- err
	}()
	select {
	case <-provider.probed:
	case <-time.After(5 * time.Second):
		t.Fatal("second LLM call never reached the mid-run probe")
	}
	provider.mu.Lock()
	midRun := len(provider.midRun)
	provider.mu.Unlock()
	if midRun != 0 {
		t.Errorf("live ContextInfo messages = %d, want 0 without an exact prompt count", midRun)
	}
	close(provider.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunPrompt: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunPrompt did not return")
	}

	// The end-of-run fallback is still allowed, but neither it nor any earlier
	// message may claim an exact provider prompt count.
	for {
		select {
		case msg := <-ctrl:
			if info, ok := msg.(*control.ContextInfo); ok &&
				(info.LastPromptTokens != 0 || info.LastPromptTokensInclusive != 0) {
				t.Errorf("ContextInfo claimed exact occupancy without a provider prompt count: %+v", info)
			}
		default:
			return
		}
	}
}

// cacheOnlyContextProvider reports a fully cache-served Anthropic-shaped
// prompt: no uncached input or cache creation, only cache reads.
type cacheOnlyContextProvider struct {
	inner *contextProbeProvider
}

func (p *cacheOnlyContextProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	resp, err := p.inner.Send(ctx, req)
	if err != nil || resp == nil {
		return resp, err
	}
	resp.Usage = types.Usage{
		PromptTokensDetails: &types.PromptTokensDetails{CachedTokens: 90},
		CompletionTokens:    5,
		TotalTokens:         5,
	}
	return resp, nil
}

// outputOnlyContextProvider removes prompt usage from every response while
// preserving the two-call probe shape.
type outputOnlyContextProvider struct {
	inner *contextProbeProvider
}

func (p *outputOnlyContextProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	resp, err := p.inner.Send(ctx, req)
	if err != nil || resp == nil {
		return resp, err
	}
	resp.Usage = types.Usage{CompletionTokens: 5, TotalTokens: 5}
	return resp, nil
}

// streamUsageProbeProvider emits prompt usage immediately, pauses mid-stream,
// and then finishes. It proves the cumulative split can publish before the
// streaming call — and therefore the whole run — has completed.
type streamUsageProbeProvider struct {
	started chan struct{}
	release chan struct{}
}

func (p *streamUsageProbeProvider) Send(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
	return nil, errors.New("streaming only")
}

func (p *streamUsageProbeProvider) SendStream(ctx context.Context, _ types.ChatRequest) (<-chan types.StreamChunk, <-chan error) {
	chunks := make(chan types.StreamChunk)
	errs := make(chan error, 1)
	go func() {
		defer close(chunks)
		defer close(errs)
		chunks <- types.StreamChunk{
			Usage: &types.Usage{
				PromptTokens: 40, CachedPromptTokens: 10,
				TotalTokens: 40,
			},
		}
		close(p.started)
		select {
		case <-p.release:
		case <-ctx.Done():
			return
		}
		finish := "stop"
		chunks <- types.StreamChunk{
			Choices: []types.StreamChoice{{
				Delta:        types.StreamDelta{Content: "ok"},
				FinishReason: &finish,
			}},
			Usage: &types.Usage{CompletionTokens: 5, TotalTokens: 5},
		}
	}()
	return chunks, errs
}

func TestRunPromptPublishesLiveUsageSplitWhileStreaming(t *testing.T) {
	ctrl := make(chan control.Msg, 64)
	provider := &streamUsageProbeProvider{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	s := newContextProbeSession(ctrl, provider)

	done := make(chan error, 1)
	go func() {
		_, _, err := s.RunPrompt(context.Background(), "hello")
		done <- err
	}()
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("stream provider never emitted its prompt usage chunk")
	}

	var live *control.UsageInfo
	deadline := time.After(5 * time.Second)
	for live == nil {
		select {
		case msg := <-ctrl:
			if usage, ok := msg.(*control.UsageInfo); ok {
				copied := *usage
				live = &copied
			}
		case <-deadline:
			close(provider.release)
			t.Fatal("no UsageInfo reached ctrl while the stream was paused")
		}
	}
	if live.Agent.PromptTokens != 40 || live.Agent.PromptTokensInclusive != 50 ||
		live.Agent.CachedTokens != 10 || live.Agent.CompletionTokens != 0 {
		t.Errorf("streaming live Agent usage = %+v, want prompt 40 inclusive 50 cached 10 completion 0", live.Agent)
	}

	close(provider.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunPrompt: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunPrompt did not return after releasing the stream")
	}
}

func TestPublishLiveUsageSnapshotSubtractsSubAgentShare(t *testing.T) {
	ctrl := make(chan control.Msg, 4)
	s := &AgentSession{
		ctrlCh: ctrl,
		totalUsage: types.Usage{
			PromptTokens: 100, CachedPromptTokens: 20,
			CompletionTokens: 10, TotalTokens: 110,
		},
		subUsage: types.Usage{
			PromptTokens: 40, CachedPromptTokens: 5,
			CompletionTokens: 4, TotalTokens: 44,
		},
	}
	running := types.Usage{
		PromptTokens: 60, CachedPromptTokens: 30,
		CompletionTokens: 6, TotalTokens: 66,
	}

	s.mu.Lock()
	s.PublishLiveUsageLocked(running, types.Usage{})
	s.mu.Unlock()
	got := (<-ctrl).(*control.UsageInfo)
	if got.Agent.PromptTokens != 120 || got.Agent.PromptTokensInclusive != 165 ||
		got.Agent.CachedTokens != 45 || got.Agent.CompletionTokens != 12 || got.Agent.TotalTokens != 132 {
		t.Errorf("live Agent split = %+v, want prompt 120 inclusive 165 cached 45 completion 12 total 132", got.Agent)
	}
	if got.Sub.PromptTokens != 40 || got.Sub.PromptTokensInclusive != 45 ||
		got.Sub.CachedTokens != 5 || got.Sub.CompletionTokens != 4 || got.Sub.TotalTokens != 44 {
		t.Errorf("live Sub split = %+v, want prompt 40 inclusive 45 cached 5 completion 4 total 44", got.Sub)
	}
	if s.totalUsage.PromptTokens != 100 || s.totalUsage.TotalTokens != 110 {
		t.Errorf("live publish mutated authoritative totals: %+v", s.totalUsage)
	}
}

func TestAddBackgroundUsageKeepsPendingStreamUsage(t *testing.T) {
	ctrl := make(chan control.Msg, 1)
	s := &AgentSession{
		ctrlCh:      ctrl,
		runInFlight: true,
		runningUsage: func() types.Usage {
			return types.Usage{}
		},
		pendingStreamUsage: types.Usage{PromptTokens: 40, CachedPromptTokens: 10, TotalTokens: 40},
	}

	s.AddBackgroundUsage(types.Usage{PromptTokens: 5, CompletionTokens: 1, TotalTokens: 6})

	got := (<-ctrl).(*control.UsageInfo)
	if got.Agent.PromptTokens != 40 || got.Agent.PromptTokensInclusive != 50 || got.Agent.TotalTokens != 40 {
		t.Errorf("Agent usage after background completion = %+v, want the pending stream's 40 prompt / 50 inclusive / 40 total", got.Agent)
	}
	if got.Sub.PromptTokens != 5 || got.Sub.CompletionTokens != 1 || got.Sub.TotalTokens != 6 {
		t.Errorf("Sub usage after background completion = %+v, want 5 prompt / 1 completion / 6 total", got.Sub)
	}
}

func TestPublishLiveUsageSnapshotCombinesMixedProviderShapes(t *testing.T) {
	ctrl := make(chan control.Msg, 1)
	s := &AgentSession{
		ctrlCh: ctrl,
		totalUsage: types.Usage{
			PromptTokens: 100, CachedPromptTokens: 90, PromptIncludesCache: true,
		},
	}

	s.mu.Lock()
	s.PublishLiveUsageLocked(types.Usage{PromptTokens: 10, CachedPromptTokens: 90}, types.Usage{})
	s.mu.Unlock()

	got := (<-ctrl).(*control.UsageInfo)
	if got.Agent.PromptTokens != 110 || got.Agent.CachedTokens != 180 || got.Agent.PromptTokensInclusive != 200 {
		t.Errorf("mixed-provider Agent usage = %+v, want prompt 110 cached 180 inclusive 200", got.Agent)
	}
}

func TestPublishUsageSnapshotOmitsUnknownRestoredInclusiveTotal(t *testing.T) {
	ctrl := make(chan control.Msg, 1)
	s := &AgentSession{
		ctrlCh: ctrl,
		totalUsage: types.Usage{
			PromptTokens: 100, CachedPromptTokens: 90,
			CacheInclusivePromptTokens: types.UnknownPromptTokensInclusive,
		},
	}

	s.mu.Lock()
	s.PublishUsageLocked()
	s.mu.Unlock()

	got := (<-ctrl).(*control.UsageInfo)
	if got.Agent.PromptTokensInclusive != 0 {
		t.Errorf("legacy Agent inclusive total = %d, want 0 so the desktop hides an unknown percentage", got.Agent.PromptTokensInclusive)
	}
}
