package agent

import (
	"context"
	"testing"

	"github.com/goatherdai/yaah/internal/agent/llm"
	"github.com/goatherdai/yaah/internal/providers"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

func TestLoopContextUsageObservationDoesNotChangeCumulativeUsage(t *testing.T) {
	provider := &fakeStreamProvider{chunks: []providers.StreamChunk{
		{Usage: &types.Usage{PromptTokens: 10, CachedPromptTokens: 90}},
		{Choices: []providers.StreamChoice{{
			Delta:        providers.StreamDelta{Content: "answer"},
			FinishReason: strPtr("stop"),
		}}, Usage: &types.Usage{CompletionTokens: 5, TotalTokens: 5}},
	}}
	var observed []types.Usage
	loop := newTestLoopFromSpec(loopSpec{
		Config:   LoopConfig{SystemPrompt: "test", MaxLoopCycles: 5},
		Provider: provider,
		Registry: tools.NewEmptyRegistry(),
		View:     NoopView{},
		OnContextUsage: func(u types.Usage) {
			observed = append(observed, u)
		},
	})

	if _, err := loop.Run(context.Background(), "question"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(observed) < 2 {
		t.Fatalf("context observations = %d, want stream and final per-call reports", len(observed))
	}
	if observed[0].PromptTokens != 10 || observed[0].InclusivePromptTokens() != 100 {
		t.Errorf("stream observation = %+v, want exact prompt 10 and inclusive 100", observed[0])
	}
	last := observed[len(observed)-1]
	if last.PromptTokens != 10 || last.InclusivePromptTokens() != 100 || last.CompletionTokens != 5 {
		t.Errorf("final observation = %+v, want prompt 10 / inclusive 100 / completion 5", last)
	}
	if got := loop.State.TotalTokens.PromptTokens; got != 10 {
		t.Errorf("cumulative prompt = %d, want 10; stream observation double-counted", got)
	}
	if got := loop.State.TotalTokens.CompletionTokens; got != 5 {
		t.Errorf("cumulative completion = %d, want 5", got)
	}
	if got := loop.State.TotalTokens.TotalTokens; got != 5 {
		t.Errorf("cumulative total = %d, want 5", got)
	}
	if got := loop.State.TotalCachedPromptTokens; got != 90 {
		t.Errorf("cumulative cached prompt = %d, want 90", got)
	}
}

func TestLoopContextUsageObservesCacheOnlyStream(t *testing.T) {
	provider := &fakeStreamProvider{chunks: []providers.StreamChunk{
		{Usage: &types.Usage{
			PromptTokensDetails: &types.PromptTokensDetails{CachedTokens: 90},
		}},
		{Choices: []providers.StreamChoice{{
			Delta:        providers.StreamDelta{Content: "answer"},
			FinishReason: strPtr("stop"),
		}}, Usage: &types.Usage{CompletionTokens: 5, TotalTokens: 5}},
	}}
	var observed []types.Usage
	loop := newTestLoopFromSpec(loopSpec{
		Config:   LoopConfig{SystemPrompt: "test", MaxLoopCycles: 5},
		Provider: provider,
		Registry: tools.NewEmptyRegistry(),
		View:     NoopView{},
		OnContextUsage: func(u types.Usage) {
			observed = append(observed, u)
		},
	})

	if _, err := loop.Run(context.Background(), "question"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(observed) < 2 {
		t.Fatalf("context observations = %d, want stream and final per-call reports", len(observed))
	}
	first := observed[0]
	if first.PromptTokens != 0 || first.InclusivePromptTokens() != 90 || first.CompletionTokens != 0 {
		t.Errorf("cache-only stream observation = %+v, want prompt 0 / inclusive 90 / completion 0", first)
	}
	last := observed[len(observed)-1]
	if last.PromptTokens != 0 || last.InclusivePromptTokens() != 90 || last.CompletionTokens != 5 {
		t.Errorf("cache-only final observation = %+v, want prompt 0 / inclusive 90 / completion 5", last)
	}
	if got := loop.State.TotalTokens.PromptTokens; got != 0 {
		t.Errorf("cumulative prompt = %d, want 0", got)
	}
	if got := loop.State.TotalTokens.CompletionTokens; got != 5 {
		t.Errorf("cumulative completion = %d, want 5", got)
	}
	if got := loop.State.TotalTokens.TotalTokens; got != 5 {
		t.Errorf("cumulative total = %d, want 5", got)
	}
	if got := loop.State.TotalCachedPromptTokens; got != 90 {
		t.Errorf("cumulative cached prompt = %d, want 90", got)
	}
}

func TestLoopContextUsageObservesCacheOnlyPerCall(t *testing.T) {
	provider := &fakeProvider{responses: []*types.ChatResponse{{
		Choices: []types.Choice{{
			Message:      types.Message{Role: "assistant", Content: "answer"},
			FinishReason: "stop",
		}},
		Usage: types.Usage{
			PromptTokensDetails: &types.PromptTokensDetails{CachedTokens: 90},
			CompletionTokens:    5,
			TotalTokens:         5,
		},
	}}}
	var observed []types.Usage
	loop := newTestLoopFromSpec(loopSpec{
		Config:   LoopConfig{SystemPrompt: "test", MaxLoopCycles: 5},
		Provider: provider,
		Registry: tools.NewEmptyRegistry(),
		View:     NoopView{},
		OnContextUsage: func(u types.Usage) {
			observed = append(observed, u)
		},
	})

	if _, err := loop.Run(context.Background(), "question"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(observed) != 1 {
		t.Fatalf("context observations = %d, want one per-call report", len(observed))
	}
	got := observed[0]
	if got.PromptTokens != 0 || got.InclusivePromptTokens() != 90 || got.CompletionTokens != 5 {
		t.Errorf("cache-only per-call observation = %+v, want prompt 0 / inclusive 90 / completion 5", got)
	}
	if loop.State.LastPromptTokens != 0 || loop.State.LastPromptTokensInclusive != 90 {
		t.Errorf("last occupancy = %d/%d, want 0/90", loop.State.LastPromptTokens, loop.State.LastPromptTokensInclusive)
	}
	if loop.State.TotalTokens.PromptTokens != 0 || loop.State.TotalTokens.CompletionTokens != 5 ||
		loop.State.TotalTokens.TotalTokens != 5 || loop.State.TotalCachedPromptTokens != 90 {
		t.Errorf("cumulative usage changed by observation: %+v cached=%d", loop.State.TotalTokens, loop.State.TotalCachedPromptTokens)
	}
}

func TestLoopAddUsageReportsExactCacheInclusiveContext(t *testing.T) {
	tests := []struct {
		name          string
		usage         types.Usage
		wantPrompt    int
		wantInclusive int
	}{
		{
			name: "anthropic cache reads are added",
			usage: types.Usage{
				PromptTokens: 10, CachedPromptTokens: 90,
				CompletionTokens: 5, TotalTokens: 15,
			},
			wantPrompt: 10, wantInclusive: 100,
		},
		{
			name: "openai prompt already includes cache reads",
			usage: types.Usage{
				PromptTokens: 100, CachedPromptTokens: 90, PromptIncludesCache: true,
				CompletionTokens: 5, TotalTokens: 105,
			},
			wantPrompt: 100, wantInclusive: 100,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got *types.Usage
			loop := newTestLoopFromSpec(loopSpec{OnContextUsage: func(u types.Usage) {
				copy := u
				got = &copy
			}})
			loop.addUsage(tc.usage)
			if got == nil {
				t.Fatal("OnContextUsage did not fire")
			}
			if got.PromptTokens != tc.wantPrompt || got.InclusivePromptTokens() != tc.wantInclusive {
				t.Errorf("observed prompt/inclusive = %d/%d, want %d/%d",
					got.PromptTokens, got.InclusivePromptTokens(), tc.wantPrompt, tc.wantInclusive)
			}
			if loop.State.TotalTokens.PromptTokens != tc.usage.PromptTokens ||
				loop.State.TotalTokens.CompletionTokens != tc.usage.CompletionTokens ||
				loop.State.TotalTokens.TotalTokens != tc.usage.TotalTokens {
				t.Errorf("cumulative totals changed by observation: %+v", loop.State.TotalTokens)
			}
		})
	}
}

func TestLoopContextUsageSkipsCallsWithoutExactPromptCount(t *testing.T) {
	calls := 0
	loop := newTestLoopFromSpec(loopSpec{OnContextUsage: func(types.Usage) { calls++ }})
	loop.observeContextUsage(types.Usage{CompletionTokens: 5, TotalTokens: 5})
	loop.addUsage(types.Usage{CompletionTokens: 5, TotalTokens: 5})
	if calls != 0 {
		t.Fatalf("OnContextUsage calls = %d, want 0 without a provider prompt count", calls)
	}
	if loop.State.TotalTokens.CompletionTokens != 5 {
		t.Errorf("cumulative completion = %d, want 5; observation must not fold usage", loop.State.TotalTokens.CompletionTokens)
	}
}

func TestRunBindRebindsContextUsageForInjectedClient(t *testing.T) {
	client := &llm.Client{}
	loop := newTestLoopFromSpec(loopSpec{LLM: client})
	// Every Run binds a fresh per-run state; binding re-points the injected
	// client's broker/observer callbacks at that Run's generation.
	_ = loop.newRunState()
	if client.OnStreamUsage != nil {
		t.Fatal("unobserved loop retained a stream-usage callback")
	}

	calls, streamCalls := 0, 0
	loop.OnContextUsage = func(types.Usage) { calls++ }
	loop.OnStreamUsage = func(types.Usage) { streamCalls++ }
	_ = loop.newRunState()
	if client.OnStreamUsage == nil {
		t.Fatal("observed loop did not install the callback on its injected client")
	}
	client.OnStreamUsage(types.Usage{PromptTokens: 12})
	if calls != 1 || streamCalls != 1 {
		t.Fatalf("callback calls = context %d stream %d, want 1/1", calls, streamCalls)
	}

	loop.OnContextUsage = nil
	loop.OnStreamUsage = nil
	_ = loop.newRunState()
	if client.OnStreamUsage != nil {
		t.Fatal("clearing the observers left a stale callback on the reused client")
	}
}

func TestLoopStreamUsageObservationIsReadOnly(t *testing.T) {
	var observed types.Usage
	loop := newTestLoopFromSpec(loopSpec{OnStreamUsage: func(u types.Usage) { observed = u }})
	pending := types.Usage{PromptTokens: 40, CachedPromptTokens: 10, CompletionTokens: 2, TotalTokens: 42}
	loop.observeStreamUsage(pending)
	if observed.PromptTokens != 40 || observed.InclusivePromptTokens() != 50 {
		t.Errorf("stream observation = %+v, want prompt 40 / inclusive 50", observed)
	}
	if loop.State.TotalTokens.TotalTokens != 0 || loop.State.TotalTokens.PromptTokens != 0 {
		t.Errorf("stream observation changed loop totals: %+v", loop.State.TotalTokens)
	}
	if got := loop.RunningUsage(); got.TotalTokens != 0 {
		t.Errorf("RunningUsage = %+v, want zero before any commit", got)
	}
}

func TestLoopContextUsagePublishesLaterLowerOccupancy(t *testing.T) {
	var observed []types.Usage
	loop := newTestLoopFromSpec(loopSpec{OnContextUsage: func(u types.Usage) {
		observed = append(observed, u)
	}})

	// Model the post-compaction main-model accounting point without running
	// compaction: a later, smaller exact observation must be published, and
	// child folds on either side must not replace the parent's occupancy.
	loop.addUsage(types.Usage{PromptTokens: 800, CachedPromptTokens: 200, CompletionTokens: 10, TotalTokens: 810})
	loop.addSubAgentUsage(types.Usage{PromptTokens: 5000, CompletionTokens: 50, TotalTokens: 5050})
	loop.addUsage(types.Usage{PromptTokens: 100, CachedPromptTokens: 50, CompletionTokens: 5, TotalTokens: 105})
	loop.addSubAgentUsage(types.Usage{PromptTokens: 5000, CompletionTokens: 50, TotalTokens: 5050})

	if len(observed) != 2 {
		t.Fatalf("context observations = %d, want two main-model reports", len(observed))
	}
	if got := observed[0].InclusivePromptTokens(); got != 1000 {
		t.Errorf("first inclusive occupancy = %d, want 1000", got)
	}
	if got := observed[1].InclusivePromptTokens(); got != 150 {
		t.Errorf("later inclusive occupancy = %d, want 150", got)
	}
	if observed[1].InclusivePromptTokens() >= observed[0].InclusivePromptTokens() {
		t.Errorf("later occupancy was not published as lower: %+v", observed)
	}
	if loop.State.LastPromptTokens != 100 || loop.State.LastPromptTokensInclusive != 150 {
		t.Errorf("last occupancy = %d/%d, want 100/150", loop.State.LastPromptTokens, loop.State.LastPromptTokensInclusive)
	}
}

func TestLoopSubAgentUsageDoesNotReplaceParentContextObservation(t *testing.T) {
	calls := 0
	loop := newTestLoopFromSpec(loopSpec{OnContextUsage: func(types.Usage) { calls++ }})
	loop.addSubAgentUsage(types.Usage{PromptTokens: 500, CompletionTokens: 50, TotalTokens: 550})
	if calls != 0 {
		t.Fatalf("child usage produced %d parent context observations, want 0", calls)
	}
	if loop.State.LastPromptTokens != 0 || loop.State.LastPromptTokensInclusive != 0 {
		t.Errorf("child usage replaced parent occupancy: prompt=%d inclusive=%d",
			loop.State.LastPromptTokens, loop.State.LastPromptTokensInclusive)
	}
}
