package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/agent/llm"
	"github.com/goatherdai/yaah/internal/errorclassify"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/providers"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// fakeProvider implements Provider for testing.
type fakeProvider struct {
	responses []*types.ChatResponse
	index     int
	requests  []types.ChatRequest
	// retry testing
	failCount int
	maxFails  int
	failErr   error
}

func (f *fakeProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	if f.failCount < f.maxFails {
		f.failCount++
		return nil, f.failErr
	}
	f.requests = append(f.requests, req)
	if f.index >= len(f.responses) {
		return &types.ChatResponse{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "done"},
				FinishReason: "stop",
			}},
			Usage: types.Usage{TotalTokens: 10},
		}, nil
	}
	resp := f.responses[f.index]
	f.index++
	return resp, nil
}

// fakeStreamProvider implements StreamProvider for testing.
type fakeStreamProvider struct {
	chunks  []providers.StreamChunk
	closeCh chan struct{}
	// retry testing
	failCount int
	maxFails  int
	failErr   error
}

func (f *fakeStreamProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	return &types.ChatResponse{Choices: []types.Choice{{Message: types.Message{Content: "ok"}}}}, nil
}

func (f *fakeStreamProvider) SendStream(ctx context.Context, req types.ChatRequest) (<-chan providers.StreamChunk, <-chan error) {
	chunks := make(chan providers.StreamChunk)
	errs := make(chan error, 1)

	go func() {
		defer close(chunks)
		defer close(errs)

		if f.failCount < f.maxFails {
			f.failCount++
			errs <- f.failErr
			return
		}

		for _, c := range f.chunks {
			select {
			case chunks <- c:
			case <-ctx.Done():
				return
			case <-f.closeCh:
				return
			}
		}
	}()
	return chunks, errs
}

// fakeTool is a configurable tool for testing.
type fakeTool struct {
	name       string
	result     string
	err        error
	delay      time.Duration
	callCnt    *int
	mu         *sync.Mutex
	concurrent *atomic.Int32
	maxSeen    *atomic.Int32
}

func (t *fakeTool) Name() string        { return t.name }
func (t *fakeTool) Description() string { return "fake test tool" }
func (t *fakeTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{}}`)
}

func (t *fakeTool) Execute(ctx context.Context, args string) (string, error) {
	if t.concurrent != nil {
		cur := t.concurrent.Add(1)
		if t.maxSeen != nil {
			for {
				old := t.maxSeen.Load()
				if cur <= old || t.maxSeen.CompareAndSwap(old, cur) {
					break
				}
			}
		}
		defer t.concurrent.Add(-1)
	}
	if t.delay > 0 {
		select {
		case <-time.After(t.delay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if t.mu != nil {
		t.mu.Lock()
		if t.callCnt != nil {
			*t.callCnt++
		}
		t.mu.Unlock()
	}
	if t.err != nil {
		return "", t.err
	}
	return t.result, nil
}

func TestLoop_plainTextResponse(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "Hello! How can I help?"},
				FinishReason: "stop",
			}},
		}},
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "You are helpful.",
		MaxLoopCycles: 10}, Provider: fp,
		Registry: reg,
	})

	resp, err := loop.Run(context.Background(), "Hi")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	if resp != "Hello! How can I help?" {
		t.Errorf("response = %q", resp)
	}
	if len(fp.requests) != 1 {
		t.Errorf("expected 1 request, got %d", len(fp.requests))
	}
}

// TestLoop_followupChannelInjects verifies that messages placed on the
// FollowUps channel before Run() starts are drained by the pipeline
// middleware and included in the first request.
func TestLoop_followupChannelInjects(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "Got it."},
				FinishReason: "stop",
			}},
		}},
	}

	followupCh := make(chan string, 4)
	followupCh <- "queued follow-up message"

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{
		Provider:  fp,
		Registry:  reg,
		FollowUps: followupCh,
		Config: LoopConfig{
			SystemPrompt:  "You are helpful.",
			MaxLoopCycles: 10,
		},
	})

	resp, err := loop.Run(context.Background(), "Hi")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}
	if resp != "Got it." {
		t.Errorf("response = %q", resp)
	}
	if len(fp.requests) != 1 {
		t.Fatalf("expected 1 request, got %d", len(fp.requests))
	}

	// The follow-up should be present in the messages sent to the provider.
	found := false
	for _, m := range fp.requests[0].Messages {
		if strings.Contains(m.Content, "queued follow-up message") {
			found = true
			break
		}
	}
	if !found {
		t.Error("follow-up message not found in provider request")
	}
}

// TestLoop_steerChannelInjects verifies that messages placed on the
// Steer channel are drained before the next provider call and prefixed
// with the [STEER] marker so the model can recognise them.
func TestLoop_steerChannelInjects(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "Steered."},
				FinishReason: "stop",
			}},
		}},
	}

	steerCh := make(chan string, 4)
	steerCh <- "urgent new instruction"

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "You are helpful.",
		MaxLoopCycles: 10}, Provider: fp,
		Registry: reg,

		Steer: steerCh,
	})

	resp, err := loop.Run(context.Background(), "Hi")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}
	if resp != "Steered." {
		t.Errorf("response = %q", resp)
	}

	found := false
	for _, m := range fp.requests[0].Messages {
		if strings.Contains(m.Content, "[STEER]") && strings.Contains(m.Content, "urgent new instruction") {
			found = true
			break
		}
	}
	if !found {
		t.Error("[STEER] message with body not found in provider request")
	}
}

func TestLoop_toolCalling(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				// First response: model wants to call a tool
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_1",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "read",
								Arguments: `{"path":"/tmp/nonexistent"}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				// Second response: model summarizes tool output
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "The file doesn't exist."},
					FinishReason: "stop",
				}},
			},
		},
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "You are helpful.",
		MaxLoopCycles: 10}, Provider: fp,
		Registry: reg,
	})

	resp, err := loop.Run(context.Background(), "Read /tmp/nonexistent")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	if resp != "The file doesn't exist." {
		t.Errorf("response = %q", resp)
	}
	// Should have made 2 requests (tool call + follow-up)
	if len(fp.requests) != 2 {
		t.Errorf("expected 2 requests, got %d", len(fp.requests))
	}
}

func TestLoop_hitsMaxLoopCycles(t *testing.T) {
	// Model keeps calling tools forever
	fp := &fakeProvider{}
	for i := 0; i < 20; i++ {
		fp.responses = append(fp.responses, &types.ChatResponse{
			Choices: []types.Choice{{
				Message: types.Message{
					Role: "assistant",
					ToolCalls: []types.ToolCall{{
						ID:   "call_loop",
						Type: "function",
						Function: types.ToolCallFn{
							Name:      "read",
							Arguments: `{"path":"/dev/null"}`,
						},
					}},
				},
				FinishReason: "tool_calls",
			}},
		})
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Provider: fp,
		Registry: reg,
		Config: LoopConfig{
			SystemPrompt:  "You are helpful.",
			MaxLoopCycles: 3,
		},
	})

	_, err := loop.Run(context.Background(), "loop forever")
	if err == nil {
		t.Fatal("expected error for max iterations")
	}
	if len(fp.requests) > 3 {
		t.Errorf("expected at most 3 requests, got %d", len(fp.requests))
	}
}

// --- Test: Tool result truncation ---

func TestLoop_toolResultTruncation(t *testing.T) {
	longText := strings.Repeat("x", 100000)

	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_1",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "echo",
								Arguments: `{}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "got it"},
					FinishReason: "stop",
				}},
			},
		},
	}

	reg := tools.NewRegistry()
	// Add a tool that returns a long result
	reg.Register(&fakeTool{name: "echo", result: longText})
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 5, ToolSpillDir: t.TempDir(), ApprovalMode: "allow"}, Provider: fp,
		Registry: reg,
	})

	_, err := loop.Run(context.Background(), "test")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	if len(fp.requests) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(fp.requests))
	}

	// The tool result sent back to the model should be truncated
	lastUserMsg := fp.requests[1].Messages
	var toolResult string
	for _, m := range lastUserMsg {
		if m.Role == "tool" {
			toolResult = m.Content
			break
		}
	}

	if len(toolResult) >= len(longText) {
		t.Errorf("tool result not truncated: len=%d", len(toolResult))
	}
	if !strings.Contains(toolResult, "[output truncated at") {
		t.Errorf("truncation marker missing from tool result: %q", toolResult[len(toolResult)-200:])
	}
}

func TestLoop_toolResultNotTruncatedWithinLimits(t *testing.T) {
	shortText := strings.Repeat("x", 10000)

	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_1",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "echo",
								Arguments: `{}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "got it"},
					FinishReason: "stop",
				}},
			},
		},
	}

	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "echo", result: shortText})
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 5, ApprovalMode: "allow"}, Provider: fp,
		Registry: reg,
	})

	_, err := loop.Run(context.Background(), "test")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	lastUserMsg := fp.requests[1].Messages
	var toolResult string
	for _, m := range lastUserMsg {
		if m.Role == "tool" {
			toolResult = m.Content
			break
		}
	}

	if len(toolResult) != len(shortText) {
		t.Errorf("tool result should not be truncated for small output within limits: len=%d", len(toolResult))
	}
}

// --- Test: Parallel tool execution ---

func TestLoop_loopDetection(t *testing.T) {
	// Test that loop detection works in middleware mode.
	// If the model keeps calling the same tool with the same result,
	// it should eventually halt.
	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_1",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "echo",
								Arguments: `{}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_2",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "echo",
								Arguments: `{}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_3",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "echo",
								Arguments: `{}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_4",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "echo",
								Arguments: `{}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_5",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "echo",
								Arguments: `{}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "done"},
					FinishReason: "stop",
				}},
			},
		},
	}

	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "echo", result: "same result"})
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles:    10,
		LoopDetectCount:  3,
		LoopDetectWindow: 5, ApprovalMode: "allow"}, Provider: fp,
		Registry: reg,
	})

	_, err := loop.Run(context.Background(), "test")
	if err == nil {
		t.Fatal("expected error for loop detection")
	}
	if !strings.Contains(err.Error(), "loop detected") {
		t.Errorf("expected loop detection error, got: %v", err)
	}
}

func TestLoop_noFalsePositiveOnDifferentArgs(t *testing.T) {
	// Test that loop detection does NOT trigger when the same tool returns
	// identical results for different arguments (e.g. writing different files).
	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:       "call_1",
							Type:     "function",
							Function: types.ToolCallFn{Name: "write", Arguments: `{"path":"/tmp/a.go","content":"aaa"}`},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:       "call_2",
							Type:     "function",
							Function: types.ToolCallFn{Name: "write", Arguments: `{"path":"/tmp/b.go","content":"bbb"}`},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:       "call_3",
							Type:     "function",
							Function: types.ToolCallFn{Name: "write", Arguments: `{"path":"/tmp/c.go","content":"ccc"}`},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:       "call_4",
							Type:     "function",
							Function: types.ToolCallFn{Name: "write", Arguments: `{"path":"/tmp/d.go","content":"ddd"}`},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:       "call_5",
							Type:     "function",
							Function: types.ToolCallFn{Name: "write", Arguments: `{"path":"/tmp/e.go","content":"eee"}`},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "done"},
					FinishReason: "stop",
				}},
			},
		},
	}

	// All writes return the same success message — but with different args.
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "write", result: "File written successfully"})
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles:    10,
		LoopDetectCount:  3,
		LoopDetectWindow: 5, ApprovalMode: "allow"}, Provider: fp,
		Registry: reg,
	})

	resp, err := loop.Run(context.Background(), "write five files")
	if err != nil {
		t.Fatalf("loop detection false positive: different args should not trigger loop: %v", err)
	}
	if resp != "done" {
		t.Errorf("expected 'done', got %q", resp)
	}
}

func TestLoop_parallelToolExecution(t *testing.T) {
	var mu sync.Mutex
	var cnt int

	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{
							{
								ID: "call_1", Type: "function",
								Function: types.ToolCallFn{Name: "slow1", Arguments: `{}`},
							},
							{
								ID: "call_2", Type: "function",
								Function: types.ToolCallFn{Name: "slow2", Arguments: `{}`},
							},
						},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "both done"},
					FinishReason: "stop",
				}},
			},
		},
	}

	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "slow1", result: "result1", delay: 100 * time.Millisecond, callCnt: &cnt, mu: &mu})
	reg.Register(&fakeTool{name: "slow2", result: "result2", delay: 100 * time.Millisecond, callCnt: &cnt, mu: &mu})
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 5, ApprovalMode: "allow"}, Provider: fp,
		Registry: reg,
	})

	start := time.Now()
	_, err := loop.Run(context.Background(), "test")
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Both tools should have been called
	if cnt != 2 {
		t.Errorf("expected 2 tool calls, got %d", cnt)
	}

	// Parallel execution should be faster than sequential (2 * 100ms = 200ms)
	// Allow some overhead but must be under 180ms
	if elapsed > 180*time.Millisecond {
		t.Errorf("tools executed sequentially? elapsed=%v, expected < 180ms (parallel)", elapsed)
	}

	// Verify tool results are in correct order (call_1 result, then call_2 result)
	msgs := fp.requests[1].Messages
	var toolResults []string
	for _, m := range msgs {
		if m.Role == "tool" {
			toolResults = append(toolResults, m.Content)
		}
	}
	if len(toolResults) != 2 {
		t.Fatalf("expected 2 tool results, got %d", len(toolResults))
	}
	if toolResults[0] != "result1" || toolResults[1] != "result2" {
		t.Errorf("tool result order wrong: %v", toolResults)
	}
}

// --- Test: MaxToolConcurrency cap is enforced via tool_concurrency middleware ---

func TestLoop_toolConcurrencyCapEnforced(t *testing.T) {
	var concurrent atomic.Int32
	var maxSeen atomic.Int32

	const numTools = 6
	const cap = 2
	const toolDelay = 60 * time.Millisecond

	calls := make([]types.ToolCall, numTools)
	for i := range calls {
		calls[i] = types.ToolCall{
			ID:       "call_" + string(rune('1'+i)),
			Type:     "function",
			Function: types.ToolCallFn{Name: "slow", Arguments: fmt.Sprintf(`{"i":%d}`, i)},
		}
	}

	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", ToolCalls: calls},
				FinishReason: "tool_calls",
			}}},
			{Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "all done"},
				FinishReason: "stop",
			}}},
		},
	}

	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "slow", result: "ok", delay: toolDelay, concurrent: &concurrent, maxSeen: &maxSeen})

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles:      5,
		MaxToolConcurrency: cap, ApprovalMode: "allow"}, Provider: fp,
		Registry: reg,
	})

	if _, err := loop.Run(context.Background(), "fan out"); err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	if got := maxSeen.Load(); got > cap {
		t.Errorf("observed %d concurrent tool goroutines, cap was %d", got, cap)
	}
	if got := maxSeen.Load(); got < cap {
		t.Errorf("expected the cap (%d) to be reached, but only saw %d concurrent", cap, got)
	}
}

// --- Test: Retry with backoff ---

func TestLoop_retryOnError(t *testing.T) {
	fp := &fakeProvider{
		maxFails: 2,
		failErr:  errors.New("temporary failure"),
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "success after retries"},
				FinishReason: "stop",
			}},
		}},
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 5,
		MaxRetries:    3}, Provider: fp,
		Registry: reg,
	})

	resp, err := loop.Run(context.Background(), "test")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	if resp != "success after retries" {
		t.Errorf("response = %q", resp)
	}
	if fp.failCount != 2 {
		t.Errorf("expected 2 failures before success, got %d", fp.failCount)
	}
}

func TestLoop_retryExceedsMax(t *testing.T) {
	fp := &fakeProvider{
		maxFails: 5,
		failErr:  errors.New("persistent failure"),
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 5,
		MaxRetries:    2}, Provider: fp,
		Registry: reg,
	})

	_, err := loop.Run(context.Background(), "test")
	if err == nil {
		t.Fatal("expected error when retries exhausted")
	}
	if !strings.Contains(err.Error(), "persistent failure") {
		t.Errorf("error = %v", err)
	}
}

// --- Test: Token usage tracking ---

func TestLoop_tokenUsageTracking(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "Hello"},
					FinishReason: "stop",
				}},
				Usage: types.Usage{PromptTokens: 50, CompletionTokens: 30, TotalTokens: 80},
			},
		},
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 5, ApprovalMode: "allow"}, Provider: fp,
		Registry: reg,
	})

	_, err := loop.Run(context.Background(), "test")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	if loop.State.TotalTokens.PromptTokens != 50 {
		t.Errorf("PromptTokens = %d, want 50", loop.State.TotalTokens.PromptTokens)
	}
	if loop.State.TotalTokens.CompletionTokens != 30 {
		t.Errorf("CompletionTokens = %d, want 30", loop.State.TotalTokens.CompletionTokens)
	}
	if loop.State.TotalTokens.TotalTokens != 80 {
		t.Errorf("TotalTokens = %d, want 80", loop.State.TotalTokens.TotalTokens)
	}
}

// Recovery usage counts toward totals without replacing the context
// occupancy derived from the final attempt.
func TestLoop_addRecoveryUsagePreservesContextOccupancy(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{})
	loop.State.LastPromptTokens = 500
	loop.State.LastCachedPromptTokens = 100

	loop.addRecoveryUsage(types.Usage{
		PromptTokens:       1000,
		CompletionTokens:   2000,
		TotalTokens:        3000,
		CachedPromptTokens: 400,
		CompletionTokensDetails: &types.CompletionTokensDetails{
			ReasoningTokens: 1800,
		},
	})

	if got := loop.State.TotalTokens.TotalTokens; got != 3000 {
		t.Errorf("TotalTokens = %d, want 3000", got)
	}
	if got := loop.State.TotalReasoningTokens; got != 1800 {
		t.Errorf("TotalReasoningTokens = %d, want 1800", got)
	}
	// Usage.Accumulate folds the delta's completion details into the
	// aggregate too — the detail the old helper discarded.
	if d := loop.State.TotalTokens.CompletionTokensDetails; d == nil || d.ReasoningTokens != 1800 {
		t.Errorf("TotalTokens.CompletionTokensDetails = %+v, want ReasoningTokens 1800", d)
	}
	if loop.State.LastPromptTokens != 500 {
		t.Errorf("LastPromptTokens = %d, want 500 (final attempt occupancy)", loop.State.LastPromptTokens)
	}
	if loop.State.LastCachedPromptTokens != 100 {
		t.Errorf("LastCachedPromptTokens = %d, want 100 (final attempt occupancy)", loop.State.LastCachedPromptTokens)
	}
}

// A failed call accounts for both the exhausted recovery attempt and the
// final failing attempt, without replacing context occupancy.
func TestLoop_foldFailedCallUsageCountsBothAttempts(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{})
	loop.State.LastPromptTokens = 500

	loop.foldFailedCallUsage(llm.CallResult{
		RecoveryUsage: types.Usage{PromptTokens: 100, CompletionTokens: 200, TotalTokens: 300},
		Usage:         types.Usage{PromptTokens: 110, CompletionTokens: 210, TotalTokens: 320},
	})

	if got := loop.State.TotalTokens.PromptTokens; got != 210 {
		t.Errorf("PromptTokens = %d, want 210", got)
	}
	if got := loop.State.TotalTokens.CompletionTokens; got != 410 {
		t.Errorf("CompletionTokens = %d, want 410", got)
	}
	if got := loop.State.TotalTokens.TotalTokens; got != 620 {
		t.Errorf("TotalTokens = %d, want 620", got)
	}
	if loop.State.LastPromptTokens != 500 {
		t.Errorf("LastPromptTokens = %d, want 500 (no successful attempt to replace it)", loop.State.LastPromptTokens)
	}
}

// --- Test: Context window management ---

func TestLoop_contextWindowTrimming(t *testing.T) {
	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 1,
		ContextWindow: 10000}, Provider: &fakeProvider{},
		Registry: reg,
	})

	loop.State.Messages = []types.Message{
		types.SystemMsg("test prompt that is fairly long and takes up some token space"),
	}
	for i := 0; i < 40; i++ {
		loop.State.Messages = append(loop.State.Messages, types.UserMsg("message number "+strings.Repeat("x", 200)))
		loop.State.Messages = append(loop.State.Messages, types.AssistantMsg("response number "+strings.Repeat("y", 200), nil))
	}

	beforeTokens := agentctx.PreflightTokens(loop.State.Messages, nil, agentctx.DefaultEstimateFactor)

	_, err := loop.Run(context.Background(), "new message")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	afterTokens := agentctx.PreflightTokens(loop.State.Messages, nil, agentctx.DefaultEstimateFactor)
	// Token-budgeted compaction must reduce the conversation when it exceeds
	// the preserve budget (2500 tokens for a 10k window).
	if afterTokens >= beforeTokens {
		t.Errorf("compaction did not reduce tokens: before=%d after=%d", beforeTokens, afterTokens)
	}
	// LLM compaction keeps sysMsg + summary + token-budget recent messages + assistant response
	if len(loop.State.Messages) < 5 {
		t.Errorf("expected some messages preserved, got %d", len(loop.State.Messages))
	}
}

// --- Test: Thinking/reasoning wiring ---

func TestLoop_thinkingViaBroker(t *testing.T) {
	var thinkingText string
	var mu sync.Mutex

	bsp := &fakeStreamProvider{
		chunks: []providers.StreamChunk{
			{Choices: []providers.StreamChoice{{Delta: providers.StreamDelta{ReasoningContent: "Let me think"}}}},
			{Choices: []providers.StreamChoice{{Delta: providers.StreamDelta{ReasoningContent: " about this..."}}}},
			{Choices: []providers.StreamChoice{{Delta: providers.StreamDelta{Content: "The answer is 42."}, FinishReason: strPtr("stop")}}},
		},
	}

	thinkingView := &thinkingView{fn: func(evt Event) {
		if te, ok := evt.(*ThinkingEvent); ok {
			mu.Lock()
			thinkingText += te.Text
			mu.Unlock()
		}
	}}
	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 5}, Provider: bsp,
		Registry: reg,

		View: thinkingView,
	})

	resp, err := loop.Run(context.Background(), "question")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	mu.Lock()
	if thinkingText != "Let me think about this..." {
		t.Errorf("thinking text = %q, want 'Let me think about this...'", thinkingText)
	}
	mu.Unlock()

	if resp != "The answer is 42." {
		t.Errorf("response = %q", resp)
	}
}

// thinkingView is a minimal View for capturing thinking events in tests.
type thinkingView struct {
	fn func(Event)
}

func (tv *thinkingView) HandleEvent(evt Event) { tv.fn(evt) }

func strPtr(s string) *string { return &s }

// --- Test: Session persistence ---

func TestLoop_persistMessageNilDB(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SessionID: "test"}})
	loop.persistMessage(types.Message{Role: "user", Content: "hello"})
	// Should not panic
}

func TestLoop_persistMessageToDB(t *testing.T) {
	tmp := t.TempDir()
	db, err := memory.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("Open() error: %v", err)
	}
	defer db.Close()

	db.CreateSession(memory.Session{
		ID: "sess-1", StartedAt: time.Now().Unix(), CWD: "/tmp", Model: "test",
	})

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SessionID: "sess-1"}, Persister: NewSessionPersister(db, nil, "sess-1")})
	loop.persistMessage(types.Message{Role: "system", Content: "you are a bot"})
	loop.persistMessage(types.Message{Role: "user", Content: "hello"})

	msgs, err := db.GetMessages("sess-1")
	if err != nil {
		t.Fatalf("GetMessages() error: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}
	if msgs[0].Role != "system" || msgs[0].Content != "you are a bot" {
		t.Errorf("msg[0] = role=%s content=%s", msgs[0].Role, msgs[0].Content)
	}
	if msgs[1].Role != "user" || msgs[1].Content != "hello" {
		t.Errorf("msg[1] = role=%s content=%s", msgs[1].Role, msgs[1].Content)
	}
	if msgs[0].Idx != 0 {
		t.Errorf("msg[0].Idx = %d, want 0", msgs[0].Idx)
	}
	if msgs[1].Idx != 1 {
		t.Errorf("msg[1].Idx = %d, want 1", msgs[1].Idx)
	}
}

func TestLoop_persistMessageWithToolCall(t *testing.T) {
	tmp := t.TempDir()
	db, err := memory.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("Open() error: %v", err)
	}
	defer db.Close()

	db.CreateSession(memory.Session{
		ID: "sess-1", StartedAt: time.Now().Unix(), CWD: "/tmp", Model: "test",
	})

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SessionID: "sess-1"}, Persister: NewSessionPersister(db, nil, "sess-1")})
	assistantMsg := types.Message{
		Role: "assistant",
		ToolCalls: []types.ToolCall{{
			ID:   "call_abc",
			Type: "function",
			Function: types.ToolCallFn{
				Name:      "read",
				Arguments: `{"filePath":"/tmp/foo"}`,
			},
		}},
	}
	loop.persistMessage(assistantMsg)

	toolMsg := types.ToolResultMsg("call_abc", "read", "file contents here")
	loop.persistMessage(toolMsg)

	msgs, err := db.GetMessages("sess-1")
	if err != nil {
		t.Fatalf("GetMessages() error: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}

	// Assistant message should have serialized tool calls
	if msgs[0].Role != "assistant" {
		t.Errorf("msg[0].Role = %s, want assistant", msgs[0].Role)
	}
	if msgs[0].ToolCalls == "" {
		t.Error("msg[0].ToolCalls should not be empty")
	}
	if !strings.Contains(msgs[0].ToolCalls, "call_abc") {
		t.Errorf("ToolCalls should contain call_abc: %s", msgs[0].ToolCalls)
	}

	// Tool message should have ToolCallID and ToolName
	if msgs[1].Role != "tool" {
		t.Errorf("msg[1].Role = %s, want tool", msgs[1].Role)
	}
	if msgs[1].ToolCallID != "call_abc" {
		t.Errorf("msg[1].ToolCallID = %s, want call_abc", msgs[1].ToolCallID)
	}
	if msgs[1].ToolName != "read" {
		t.Errorf("msg[1].ToolName = %s, want read", msgs[1].ToolName)
	}
	if msgs[1].Content != "file contents here" {
		t.Errorf("msg[1].Content = %s, want file contents here", msgs[1].Content)
	}
}

func TestLoop_sessionPersistenceAcrossRunCalls(t *testing.T) {
	tmp := t.TempDir()
	db, err := memory.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("Open() error: %v", err)
	}
	defer db.Close()

	sessionID := "sess-persist"
	db.CreateSession(memory.Session{
		ID: sessionID, StartedAt: time.Now().Unix(), CWD: "/tmp", Model: "test",
	})

	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "Hello from first run"},
				FinishReason: "stop",
			}},
		}},
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "You are a test bot.",
		SessionID: sessionID,

		MaxLoopCycles: 5}, Provider: fp,
		Registry: reg,

		Persister: NewSessionPersister(db, nil, sessionID),
	})

	resp, err := loop.Run(context.Background(), "first message")
	if err != nil {
		t.Fatalf("first Run() error: %v", err)
	}
	if resp != "Hello from first run" {
		t.Errorf("first response = %q", resp)
	}

	msgs, err := db.GetMessages(sessionID)
	if err != nil {
		t.Fatalf("GetMessages() error: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages (system + user + assistant), got %d: %+v", len(msgs), msgs)
	}
	if msgs[0].Role != "system" {
		t.Errorf("msg[0].Role = %s, want system", msgs[0].Role)
	}
	if msgs[1].Role != "user" || msgs[1].Content != "first message" {
		t.Errorf("msg[1] = role=%s content=%s", msgs[1].Role, msgs[1].Content)
	}
	if msgs[2].Role != "assistant" || msgs[2].Content != "Hello from first run" {
		t.Errorf("msg[2] = role=%s content=%s", msgs[2].Role, msgs[2].Content)
	}
}

func TestLoop_runStampsTraceIDOnPersistedMessages(t *testing.T) {
	tp := sdktrace.NewTracerProvider()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(prev)
		_ = tp.Shutdown(context.Background())
	})

	tmp := t.TempDir()
	db, err := memory.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("Open() error: %v", err)
	}
	defer db.Close()

	sessionID := "sess-trace"
	db.CreateSession(memory.Session{
		ID: sessionID, StartedAt: time.Now().Unix(), CWD: "/tmp", Model: "test",
	})

	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "traced answer"},
				FinishReason: "stop",
			}},
		}},
	}

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{
		SystemPrompt:  "You are a test bot.",
		SessionID:     sessionID,
		MaxLoopCycles: 5,
		OtelEnabled:   true,
	}, Provider: fp,
		Registry:  tools.NewRegistry(),
		Persister: NewSessionPersister(db, nil, sessionID),
	})

	if _, err := loop.Run(context.Background(), "trace me"); err != nil {
		t.Fatalf("Run() error: %v", err)
	}
	loop.Persister.Flush()

	msgs, err := db.GetMessages(sessionID)
	if err != nil {
		t.Fatalf("GetMessages() error: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(msgs))
	}
	for i, m := range msgs {
		if m.TraceID == "" {
			t.Errorf("msgs[%d] (%s) has empty trace_id; SetTurnContext ran before StartPrompt", i, m.Role)
		}
	}
	if msgs[1].TurnID == "" || msgs[1].TurnID != msgs[2].TurnID {
		t.Errorf("user/assistant turn_id mismatch: %q vs %q", msgs[1].TurnID, msgs[2].TurnID)
	}
}

func TestLoop_sessionPersistenceWithToolCalls(t *testing.T) {
	tmp := t.TempDir()
	db, err := memory.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("Open() error: %v", err)
	}
	defer db.Close()

	sessionID := "sess-tools"
	db.CreateSession(memory.Session{
		ID: sessionID, StartedAt: time.Now().Unix(), CWD: "/tmp", Model: "test",
	})

	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_read",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "read",
								Arguments: `{"filePath":"/tmp/test.txt"}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
			},
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "File read successfully"},
					FinishReason: "stop",
				}},
			},
		},
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "You are a test bot.",
		SessionID: sessionID,

		MaxLoopCycles: 5}, Provider: fp,
		Registry: reg,

		Persister: NewSessionPersister(db, nil, sessionID),
	})

	resp, err := loop.Run(context.Background(), "read /tmp/test.txt")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}
	if resp != "File read successfully" {
		t.Errorf("response = %q", resp)
	}

	msgs, err := db.GetMessages(sessionID)
	if err != nil {
		t.Fatalf("GetMessages() error: %v", err)
	}
	// Expected: system, user, assistant(tool_calls), tool(result), assistant(final)
	if len(msgs) != 5 {
		t.Fatalf("expected 5 messages, got %d", len(msgs))
	}

	// Check message sequence
	roles := []string{"system", "user", "assistant", "tool", "assistant"}
	for i, want := range roles {
		if msgs[i].Role != want {
			t.Errorf("msg[%d].Role = %s, want %s", i, msgs[i].Role, want)
		}
	}

	// Tool message should have tool_call_id
	if msgs[3].ToolCallID != "call_read" {
		t.Errorf("tool msg ToolCallID = %s, want call_read", msgs[3].ToolCallID)
	}
	if msgs[3].ToolName != "read" {
		t.Errorf("tool msg ToolName = %s, want read", msgs[3].ToolName)
	}

	// Assistant message with tool calls should have serialized ToolCalls
	if msgs[2].ToolCalls == "" {
		t.Error("assistant msg with tool calls has empty ToolCalls")
	}
	if !strings.Contains(msgs[2].ToolCalls, "call_read") {
		t.Errorf("ToolCalls missing call_read: %s", msgs[2].ToolCalls)
	}
}

func TestLoop_sessionPersistenceMultipleTurns(t *testing.T) {
	tmp := t.TempDir()
	db, err := memory.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("Open() error: %v", err)
	}
	defer db.Close()

	sessionID := "sess-multi"
	db.CreateSession(memory.Session{
		ID: sessionID, StartedAt: time.Now().Unix(), CWD: "/tmp", Model: "test",
	})

	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{Choices: []types.Choice{{Message: types.Message{Role: "assistant", Content: "Turn 1 response"}, FinishReason: "stop"}}},
			{Choices: []types.Choice{{Message: types.Message{Role: "assistant", Content: "Turn 2 response"}, FinishReason: "stop"}}},
		},
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "You are a test bot.",
		SessionID: sessionID,

		MaxLoopCycles: 5}, Provider: fp,
		Registry: reg,

		Persister: NewSessionPersister(db, nil, sessionID),
	})

	// Run turn 1
	resp1, err := loop.Run(context.Background(), "turn 1")
	if err != nil {
		t.Fatalf("Run() turn 1 error: %v", err)
	}
	if resp1 != "Turn 1 response" {
		t.Errorf("response 1 = %q", resp1)
	}

	// Run turn 2 (Messages persists across runs)
	resp2, err := loop.Run(context.Background(), "turn 2")
	if err != nil {
		t.Fatalf("Run() turn 2 error: %v", err)
	}
	if resp2 != "Turn 2 response" {
		t.Errorf("response 2 = %q", resp2)
	}

	msgs, err := db.GetMessages(sessionID)
	if err != nil {
		t.Fatalf("GetMessages() error: %v", err)
	}
	// Expected: system, user1, assistant1, user2, assistant2 = 5 messages
	if len(msgs) != 5 {
		t.Fatalf("expected 5 messages, got %d", len(msgs))
	}
	expectedRoles := []string{"system", "user", "assistant", "user", "assistant"}
	for i, want := range expectedRoles {
		if msgs[i].Role != want {
			t.Errorf("msg[%d].Role = %s, want %s", i, msgs[i].Role, want)
		}
	}
	if msgs[4].Content != "Turn 2 response" {
		t.Errorf("last msg content = %q", msgs[4].Content)
	}
}

func TestLoop_persistMessageNoDB(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SessionID: "test"}})
	loop.persistMessage(types.Message{Role: "user", Content: "hello"})
	// Should not panic with nil Persister
}

func TestLoop_persistMessageEmptyContent(t *testing.T) {
	tmp := t.TempDir()
	db, err := memory.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("Open() error: %v", err)
	}
	defer db.Close()

	db.CreateSession(memory.Session{
		ID: "sess-1", StartedAt: time.Now().Unix(), CWD: "/tmp", Model: "test",
	})

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SessionID: "sess-1"}, Persister: NewSessionPersister(db, nil, "sess-1")})
	assistantMsg := types.Message{
		Role:    "assistant",
		Content: "",
		ToolCalls: []types.ToolCall{{
			ID:   "call_1",
			Type: "function",
			Function: types.ToolCallFn{
				Name:      "bash",
				Arguments: `{"command":"ls"}`,
			},
		}},
	}
	loop.persistMessage(assistantMsg)

	msgs, err := db.GetMessages("sess-1")
	if err != nil {
		t.Fatalf("GetMessages() error: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("expected 1 message, got %d", len(msgs))
	}
	// Empty content with tool calls should have a synthetic content
	if msgs[0].Content == "" {
		t.Error("empty content with tool calls should produce synthetic content")
	}
	if !strings.Contains(msgs[0].Content, "[tool:bash]") {
		t.Errorf("synthetic content missing tool info: %q", msgs[0].Content)
	}
}

// --- Test: Context-overflow auto-compact ---

func TestIsContextOverflowError(t *testing.T) {
	positives := []string{
		"context length exceeded",
		"too many tokens in the request",
		"reduce the length of your prompt",
		"maximum context window reached",
		"max tokens limit exceeded",
		"token limit reached",
		"prompt is too long for this model",
		"context window exceeded for model gpt-4o",
		"requested token count exceeds the maximum",
	}
	for _, msg := range positives {
		name := msg
		if len(name) > 30 {
			name = name[:27] + "..."
		}
		t.Run(name, func(t *testing.T) {
			if !errorclassify.IsContextOverflow(fmtErrorf(msg), errorclassify.ErrorMeta{}) {
				t.Errorf("expected true for: %q", msg)
			}
		})
	}

	negatives := []string{
		"rate limit exceeded",
		"authentication failed",
		"connection refused",
		"timeout",
		"",
	}
	for _, msg := range negatives {
		t.Run(msg, func(t *testing.T) {
			if errorclassify.IsContextOverflow(fmtErrorf(msg), errorclassify.ErrorMeta{}) {
				t.Errorf("expected false for: %q", msg)
			}
		})
	}
}

func TestLoop_autoCompactOnContextOverflow(t *testing.T) {
	fp := &fakeProvider{
		maxFails: 1,
		failErr:  fmtErrorf("context length exceeded: maximum tokens 4096"),
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "success after compact"},
				FinishReason: "stop",
			}},
		}},
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test prompt",
		MaxLoopCycles: 3,
		MaxRetries:    0, // No regular retries — auto-compact handles it
		ContextWindow: 1000,

		CompactModel: "test"}, Provider: fp,
		Registry: reg,

		CompactProvider: fp,
	})

	// Pre-populate with enough messages to need compaction
	loop.State.Messages = []types.Message{
		types.SystemMsg("test prompt"),
	}
	for i := 0; i < 20; i++ {
		loop.State.Messages = append(loop.State.Messages, types.UserMsg("message "+strings.Repeat("x", 80)))
		loop.State.Messages = append(loop.State.Messages, types.AssistantMsg("response "+strings.Repeat("y", 80), nil))
	}

	resp, err := loop.Run(context.Background(), "test")
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}
	if resp != "success after compact" {
		t.Errorf("response = %q", resp)
	}
	// Two LLM calls: first failed (context overflow), then compaction succeeded, then original call succeeded
	if fp.failCount != 1 {
		t.Errorf("expected 1 failure before success, got %d", fp.failCount)
	}
}

func TestLoop_autoCompactDoesNotTriggerOnNonContextError(t *testing.T) {
	var compactionCalls int
	reg := tools.NewRegistry()

	// Use a provider that returns a non-context error
	fp := &fakeProvider{
		maxFails: 3,
		failErr:  fmtErrorf("authentication failed"),
	}

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 3,
		MaxRetries:    2,
		ContextWindow: 1000}, Provider: fp,
		Registry: reg,
	})

	// Pre-populate so we can check if compaction was called
	loop.State.Messages = []types.Message{
		types.SystemMsg("test"),
	}
	for i := 0; i < 15; i++ {
		loop.State.Messages = append(loop.State.Messages, types.UserMsg("msg"))
	}
	_ = compactionCalls

	_, err := loop.Run(context.Background(), "test")
	if err == nil {
		t.Fatal("expected error on non-context failure")
	}
	if !strings.Contains(err.Error(), "authentication failed") {
		t.Errorf("expected auth error, got: %v", err)
	}
}

func TestLoop_autoCompactCapped(t *testing.T) {
	// Verify that auto-compact doesn't retry forever.
	// compactContext only compacts if len(rest) > 4, so after one compact
	// the second call should fall through to normal backoff.
	compactProvider := &fakeProvider{
		failCount: 0,
		maxFails:  0,
	}
	_ = compactProvider

	fp := &fakeProvider{
		maxFails: 10,
		failErr:  fmtErrorf("token limit exceeded"),
	}

	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 3,
		MaxRetries:    2,
		ContextWindow: 500,

		CompactModel:        "test",
		CompactionThreshold: 0.5}, Provider: fp,
		Registry: reg,

		CompactProvider: fp,
	})

	// Enough messages for one compact to help
	loop.State.Messages = []types.Message{
		types.SystemMsg("test"),
	}
	for i := 0; i < 30; i++ {
		loop.State.Messages = append(loop.State.Messages, types.UserMsg("message "+strings.Repeat("x", 50)))
	}

	_, err := loop.Run(context.Background(), "test")
	if err == nil {
		t.Fatal("expected eventual error")
	}
	// Should have attempted multiple compacts + normal retries
	if !strings.Contains(err.Error(), "token limit exceeded") {
		t.Errorf("expected token limit error, got: %v", err)
	}
}

func TestConflictDetection_ReportsConflictInConversation(t *testing.T) {
	tracker := &tools.ConflictTracker{}
	tracker.RecordChange(tools.FileRecord{DispatchID: "a", SubAgentLabel: "worker — Add login handler", FilePath: "/tmp/test.go", ToolName: "write", Known: true, AfterExists: true, AfterDigest: "one", AfterMode: "-rw-r--r--"})
	tracker.RecordChange(tools.FileRecord{DispatchID: "b", SubAgentLabel: "worker — Refactor auth", FilePath: "/tmp/test.go", ToolName: "edit", Known: true, AfterExists: true, AfterDigest: "two", AfterMode: "-rw-r--r--"})

	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_1",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "read",
								Arguments: `{"path":"/tmp/test.go"}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
				Usage: types.Usage{TotalTokens: 10},
			},
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "Resolved."},
					FinishReason: "stop",
				}},
				Usage: types.Usage{TotalTokens: 10},
			},
		},
	}

	reg := tools.NewEmptyRegistry()
	reg.Register(&fakeTool{name: "read", result: "file contents"})

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 10}, Provider: fp,
		Registry: reg,

		ConflictTracker: tracker,
	})

	_, err := loop.Run(context.Background(), "check for conflicts")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	found := false
	for _, msg := range loop.State.Messages {
		if strings.Contains(msg.Content, "CONFLICT:") {
			found = true
			if !strings.Contains(msg.Content, "worker — Add login handler") {
				t.Errorf("expected first worker label in conflict message")
			}
			if !strings.Contains(msg.Content, "worker — Refactor auth") {
				t.Errorf("expected second worker label in conflict message")
			}
			if !strings.Contains(msg.Content, "/tmp/test.go") {
				t.Errorf("expected file path in conflict message")
			}
			break
		}
	}
	if !found {
		t.Error("conflict message was not injected into conversation")
	}
}

func TestConflictDetection_NoConflictWhenTrackerEmpty(t *testing.T) {
	tracker := &tools.ConflictTracker{}

	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_1",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "read",
								Arguments: `{"path":"/tmp/test.go"}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
				Usage: types.Usage{TotalTokens: 10},
			},
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "done"},
					FinishReason: "stop",
				}},
				Usage: types.Usage{TotalTokens: 10},
			},
		},
	}

	reg := tools.NewEmptyRegistry()
	reg.Register(&fakeTool{name: "read", result: "file contents"})

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 10}, Provider: fp,
		Registry: reg,

		ConflictTracker: tracker,
	})

	_, err := loop.Run(context.Background(), "no conflicts here")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, msg := range loop.State.Messages {
		if strings.Contains(msg.Content, "CONFLICT:") {
			t.Error("unexpected conflict message when tracker is empty")
			break
		}
	}
}

func TestConflictDetection_TrackerClearedAfterIteration(t *testing.T) {
	tracker := &tools.ConflictTracker{}
	tracker.RecordChange(tools.FileRecord{DispatchID: "w1", SubAgentLabel: "w1", FilePath: "/a.go", ToolName: "write", Known: true, AfterExists: true, AfterDigest: "one", AfterMode: "-rw-r--r--"})
	tracker.RecordChange(tools.FileRecord{DispatchID: "w2", SubAgentLabel: "w2", FilePath: "/a.go", ToolName: "edit", Known: true, AfterExists: true, AfterDigest: "two", AfterMode: "-rw-r--r--"})

	fp := &fakeProvider{
		responses: []*types.ChatResponse{
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_1",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "read",
								Arguments: `{"path":"/a.go"}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
				Usage: types.Usage{TotalTokens: 10},
			},
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "first"},
					FinishReason: "stop",
				}},
				Usage: types.Usage{TotalTokens: 10},
			},
			{
				Choices: []types.Choice{{
					Message: types.Message{
						Role: "assistant",
						ToolCalls: []types.ToolCall{{
							ID:   "call_2",
							Type: "function",
							Function: types.ToolCallFn{
								Name:      "read",
								Arguments: `{"path":"/a.go"}`,
							},
						}},
					},
					FinishReason: "tool_calls",
				}},
				Usage: types.Usage{TotalTokens: 10},
			},
			{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "second"},
					FinishReason: "stop",
				}},
				Usage: types.Usage{TotalTokens: 10},
			},
		},
	}

	reg := tools.NewEmptyRegistry()
	reg.Register(&fakeTool{name: "read", result: "file contents"})

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test",
		MaxLoopCycles: 10}, Provider: fp,
		Registry: reg,

		ConflictTracker: tracker,
	})

	loop.Run(context.Background(), "first prompt")

	conflictCount := 0
	for _, msg := range loop.State.Messages {
		if strings.Contains(msg.Content, "CONFLICT:") {
			conflictCount++
		}
	}
	if conflictCount != 1 {
		t.Errorf("expected exactly 1 conflict message in first run, got %d", conflictCount)
	}
}

type fmtErrorf string

func (e fmtErrorf) Error() string { return string(e) }

// TestLoop_lastPromptTokensCacheInclusive: views show the cache-inclusive
// context size, while compaction can still subtract the cached subset to get
// the same effective (uncached) count for both provider shapes.
func TestLoop_lastPromptTokensCacheInclusive(t *testing.T) {
	t.Run("anthropic shape", func(t *testing.T) {
		loop := newTestLoopFromSpec(loopSpec{})
		loop.addUsage(types.Usage{PromptTokens: 10, CachedPromptTokens: 90, TotalTokens: 100})
		if loop.State.LastPromptTokens != 10 {
			t.Errorf("LastPromptTokens = %d, want raw 10", loop.State.LastPromptTokens)
		}
		if loop.State.LastPromptTokensInclusive != 100 {
			t.Errorf("LastPromptTokensInclusive = %d, want 100", loop.State.LastPromptTokensInclusive)
		}
		if loop.State.LastPromptIncludesCache {
			t.Error("Anthropic usage must not be marked cache-inclusive")
		}
		if loop.State.LastCachedPromptTokens != 90 {
			t.Errorf("LastCachedPromptTokens = %d, want 90", loop.State.LastCachedPromptTokens)
		}
	})

	t.Run("openai shape", func(t *testing.T) {
		loop := newTestLoopFromSpec(loopSpec{})
		loop.addUsage(types.Usage{
			PromptTokens:        100,
			CachedPromptTokens:  90,
			TotalTokens:         100,
			PromptIncludesCache: true,
		})
		if loop.State.LastPromptTokens != 100 {
			t.Errorf("LastPromptTokens = %d, want raw 100", loop.State.LastPromptTokens)
		}
		if loop.State.LastPromptTokensInclusive != 100 {
			t.Errorf("LastPromptTokensInclusive = %d, want 100", loop.State.LastPromptTokensInclusive)
		}
		if !loop.State.LastPromptIncludesCache {
			t.Error("OpenAI usage must be marked cache-inclusive")
		}
		if effective := loop.State.LastPromptTokens - loop.State.LastCachedPromptTokens; effective != 10 {
			t.Errorf("effective tokens = %d, want 10", effective)
		}
	})
}

// TestApplyDefaultsWiresContextManagerDB: compaction summaries are persisted
// through CtxMgr.DB. The streaming one-shot path created the manager before
// the DB was attached, so summaries were never written to state.db.
func TestApplyDefaultsWiresContextManagerDB(t *testing.T) {
	tmp := t.TempDir()
	db, err := memory.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	loop := newTestLoopFromSpec(loopSpec{
		Config:    LoopConfig{SessionID: "sess-1"},
		Persister: NewSessionPersister(db, nil, "sess-1"),
	})
	if loop.CtxMgr == nil || loop.CtxMgr.DB == nil {
		t.Fatal("constructor did not attach the session DB to the context manager")
	}
}

// TestLoop_FoldCompletionDetailsAcrossUsagePaths pins that every usage path
// folds CompletionTokensDetails into the aggregate the same way the
// reasoning ledger counts them: the normal per-call fold, the sub-agent
// fold, and the recovery fold (pinned above) must agree.
func TestLoop_FoldCompletionDetailsAcrossUsagePaths(t *testing.T) {
	tests := []struct {
		name string
		call func(l *Loop, u types.Usage)
	}{
		{"addUsageLocked", func(l *Loop, u types.Usage) { l.addUsageLocked(u) }},
		{"addSubAgentUsage", func(l *Loop, u types.Usage) { l.addSubAgentUsage(u) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := newTestLoopFromSpec(loopSpec{})
			tt.call(l, types.Usage{
				PromptTokens:     100,
				CompletionTokens: 50,
				TotalTokens:      150,
				CompletionTokensDetails: &types.CompletionTokensDetails{
					ReasoningTokens: 1800,
					AudioTokens:     2,
				},
			})
			if got := l.State.TotalReasoningTokens; got != 1800 {
				t.Errorf("TotalReasoningTokens = %d, want 1800", got)
			}
			d := l.State.TotalTokens.CompletionTokensDetails
			if d == nil || d.ReasoningTokens != 1800 || d.AudioTokens != 2 {
				t.Errorf("TotalTokens.CompletionTokensDetails = %+v, want reasoning 1800 and audio 2", d)
			}
		})
	}
}

// TestLoop_RunWithParts pins the multimodal turn path: RunWithParts
// appends a user row whose Parts carry the media (the provider request
// sees them) while the transcript text keeps the placeholder projection.
func TestLoop_RunWithParts(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "A one-pixel image."},
				FinishReason: "stop",
			}},
		}},
	}
	reg := tools.NewRegistry()
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "You are helpful.",
		MaxLoopCycles: 10}, Provider: fp,
		Registry: reg,
	})

	parts := []types.ContentPart{
		{Type: "text", Text: "describe this"},
		{Type: "image", Data: "AAAA", MimeType: "image/png"},
	}
	resp, err := loop.RunWithParts(context.Background(), "describe this\n[image: image/png]", parts)
	if err != nil {
		t.Fatalf("RunWithParts() error: %v", err)
	}
	if resp != "A one-pixel image." {
		t.Errorf("response = %q", resp)
	}
	if len(fp.requests) != 1 {
		t.Fatalf("expected 1 request, got %d", len(fp.requests))
	}
	msgs := fp.requests[0].Messages
	var user *types.Message
	for i := range msgs {
		if msgs[i].Role == "user" {
			user = &msgs[i]
		}
	}
	if user == nil {
		t.Fatal("no user message in the provider request")
	}
	if len(user.Parts) != 2 || user.Parts[1].Type != "image" || user.Parts[1].Data != "AAAA" {
		t.Errorf("user parts = %+v", user.Parts)
	}
	if user.Content != "describe this\n[image: image/png]" {
		t.Errorf("user transcript text = %q", user.Content)
	}
}
