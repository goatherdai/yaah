package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// liveUsageProvider makes two model calls: the first asks to read a file and
// bills a cached prompt, the second waits for that first call's usage delta to
// reach the parent before answering. If the delta only arrived at run end the
// wait would time out, so the second call completing proves live reporting.
type liveUsageProvider struct {
	file       string
	firstDelta <-chan struct{}

	mu       sync.Mutex
	calls    int
	timedOut bool
}

func (p *liveUsageProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	p.mu.Lock()
	p.calls++
	call := p.calls
	p.mu.Unlock()

	if call == 1 {
		args, err := json.Marshal(map[string]string{"filePath": p.file})
		if err != nil {
			return nil, err
		}
		return &types.ChatResponse{
			Choices: []types.Choice{{
				Message: types.Message{
					Role: "assistant",
					ToolCalls: []types.ToolCall{{
						ID:       "c1",
						Type:     "function",
						Function: types.ToolCallFn{Name: "read", Arguments: string(args)},
					}},
				},
				FinishReason: "tool_calls",
			}},
			Usage: types.Usage{PromptTokens: 100, CachedPromptTokens: 90, CompletionTokens: 10, TotalTokens: 110},
		}, nil
	}

	select {
	case <-p.firstDelta:
	case <-time.After(2 * time.Second):
		p.mu.Lock()
		p.timedOut = true
		p.mu.Unlock()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &types.ChatResponse{
		Choices: []types.Choice{{
			Message:      types.Message{Role: "assistant", Content: "read it"},
			FinishReason: "stop",
		}},
		Usage: types.Usage{PromptTokens: 20, CompletionTokens: 5, TotalTokens: 25},
	}, nil
}

func (p *liveUsageProvider) timedOutBeforeSecondCall() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.timedOut
}

// TestSubAgentUsageReportedLiveBeforeNextModelCall pins the live usage path:
// the first model call's usage delta must reach the parent's observer before
// the sub-agent issues its next model call, and the deltas must sum to the
// run's exact total with no duplicate final report.
func TestSubAgentUsageReportedLiveBeforeNextModelCall(t *testing.T) {
	initTestRoles(t)

	file := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(file, []byte("hello\n"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	firstDelta := make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	var deltas []types.Usage
	run := jobs.SubAgentRun{UsageObserver: func(delta types.Usage) {
		mu.Lock()
		deltas = append(deltas, delta)
		mu.Unlock()
		once.Do(func() { close(firstDelta) })
	}}

	provider := &liveUsageProvider{file: file, firstDelta: firstDelta}
	opts := taskRunnerOpts{
		roles:        testRoles(),
		provider:     provider,
		systemPrompt: "BASE",
		modelName:    "test-model",
		subCfg:       config.SubAgentConfig{},
		defaults:     config.Defaults{},
	}

	if _, err := makeTaskRunner(opts, 0)(context.Background(), run, "read the note", tools.SubAgentParams{Role: "analyst"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if provider.timedOutBeforeSecondCall() {
		t.Fatal("second model call saw no usage delta within 2s; usage was not reported live")
	}

	mu.Lock()
	got := append([]types.Usage(nil), deltas...)
	mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("reported %d deltas, want 2: %+v", len(got), got)
	}
	first := got[0]
	if first.PromptTokens != 100 || first.CachedPromptTokens != 90 || first.CompletionTokens != 10 ||
		first.TotalTokens != 110 || first.InclusivePromptTokens() != 190 {
		t.Errorf("first delta = %+v (inclusive %d), want prompt 100 cached 90 completion 10 total 110 inclusive 190",
			first, first.InclusivePromptTokens())
	}
	second := got[1]
	if second.PromptTokens != 20 || second.CompletionTokens != 5 || second.TotalTokens != 25 ||
		second.InclusivePromptTokens() != 20 {
		t.Errorf("second delta = %+v (inclusive %d), want prompt 20 completion 5 total 25 inclusive 20",
			second, second.InclusivePromptTokens())
	}

	var sum types.Usage
	for _, d := range got {
		sum.Accumulate(d)
	}
	if sum.TotalTokens != 135 {
		t.Errorf("summed deltas total = %d, want 135 (a duplicate final report appears here)", sum.TotalTokens)
	}
}
