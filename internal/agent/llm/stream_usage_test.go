package llm

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/types"
)

// observedUsageStreamProvider sends the sparse usage shapes real providers
// use: prompt usage before the content, then output usage on the finish chunk.
type observedUsageStreamProvider struct {
	chunks []types.StreamChunk
	// resume, when set, pauses the producer after its first chunk until the
	// test closes it. An observation received before then is necessarily live.
	resume chan struct{}
}

func (p *observedUsageStreamProvider) Send(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
	return nil, errors.New("streaming only")
}

func (p *observedUsageStreamProvider) SendStream(ctx context.Context, req types.ChatRequest) (<-chan types.StreamChunk, <-chan error) {
	chunks := make(chan types.StreamChunk)
	errs := make(chan error, 1)
	go func() {
		defer close(chunks)
		defer close(errs)
		for i, chunk := range p.chunks {
			select {
			case chunks <- chunk:
			case <-ctx.Done():
				return
			}
			if i == 0 && p.resume != nil {
				select {
				case <-p.resume:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return chunks, errs
}

func TestRunStreamObservesAggregateUsageAsChunksArrive(t *testing.T) {
	provider := &observedUsageStreamProvider{
		chunks: []types.StreamChunk{
			{Usage: &types.Usage{PromptTokens: 100, PromptTokensDetails: &types.PromptTokensDetails{CachedTokens: 60}}},
			{Choices: []types.StreamChoice{{Delta: types.StreamDelta{Content: "hello"}}}},
			{Choices: []types.StreamChoice{{
				Delta:        types.StreamDelta{},
				FinishReason: strPtr("stop"),
			}}, Usage: &types.Usage{CompletionTokens: 7, TotalTokens: 7}},
		},
		resume: make(chan struct{}),
	}
	client := newStreamingClient(provider)
	observed := make(chan types.Usage, 2)
	client.OnStreamUsage = func(u types.Usage) { observed <- u }
	type result struct {
		content string
		usage   types.Usage
		err     error
	}
	done := make(chan result, 1)
	go func() {
		msg, _, _, usage, err := client.runStream(context.Background(), provider, types.ChatRequest{Model: "test-model"})
		done <- result{content: msg.Content, usage: usage, err: err}
	}()

	var first types.Usage
	select {
	case first = <-observed:
	case <-time.After(5 * time.Second):
		t.Fatal("no usage observation while the provider was paused after its first chunk")
	}
	if first.PromptTokens != 100 || first.CompletionTokens != 0 {
		t.Errorf("first observation = %+v, want the early prompt-only aggregate", first)
	}
	select {
	case result := <-done:
		t.Fatalf("stream returned before its remaining chunks were released: %+v", result)
	default:
	}

	close(provider.resume)
	var second types.Usage
	select {
	case second = <-observed:
	case <-time.After(5 * time.Second):
		t.Fatal("no observation for the finish chunk's usage")
	}
	if second.PromptTokens != 100 || second.CompletionTokens != 7 {
		t.Errorf("second observation = %+v, want the aggregate after the output chunk", second)
	}
	select {
	case result := <-done:
		if result.err != nil {
			t.Fatalf("runStream: %v", result.err)
		}
		if result.content != "hello" {
			t.Errorf("content = %q, want hello", result.content)
		}
		returned := result.usage
		if returned.PromptTokens != 100 || returned.CompletionTokens != 7 || returned.TotalTokens != 7 {
			t.Errorf("returned usage = %+v, want 100 prompt / 7 completion / 7 total", returned)
		}
		if returned.InclusivePromptTokens() != 160 {
			t.Errorf("returned inclusive prompt = %d, want 160; observation changed the usage shape", returned.InclusivePromptTokens())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runStream did not return after the provider was released")
	}
	select {
	case extra := <-observed:
		t.Errorf("unexpected extra usage observation: %+v", extra)
	default:
	}
}

func TestRunStreamUsageObservationSkipsChunksWithoutUsage(t *testing.T) {
	provider := &observedUsageStreamProvider{chunks: []types.StreamChunk{
		{Choices: []types.StreamChoice{{Delta: types.StreamDelta{Content: "a"}}}},
		{Choices: []types.StreamChoice{{Delta: types.StreamDelta{Content: "b"}}}},
		{Choices: []types.StreamChoice{{
			Delta:        types.StreamDelta{},
			FinishReason: strPtr("stop"),
		}}},
	}}
	client := newStreamingClient(provider)
	calls := 0
	client.OnStreamUsage = func(types.Usage) { calls++ }

	if _, _, _, _, err := client.runStream(context.Background(), provider, types.ChatRequest{Model: "test-model"}); err != nil {
		t.Fatalf("runStream: %v", err)
	}
	if calls != 0 {
		t.Fatalf("OnStreamUsage calls = %d, want 0 for a stream without usage", calls)
	}
}
