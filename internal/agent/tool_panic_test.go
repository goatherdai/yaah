package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// tool_panic_test.go — a tool that panics on the dispatch goroutine
// (yaah-77f1.2).

// panickingTool fails by unwinding its goroutine, the shape a nil
// dereference inside a tool implementation takes.
type panickingTool struct{ calls atomic.Int32 }

func (p *panickingTool) Name() string            { return "boom" }
func (p *panickingTool) Description() string     { return "panics on purpose" }
func (p *panickingTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (p *panickingTool) Execute(context.Context, string) (string, error) {
	p.calls.Add(1)
	panic("boom: tool blew up")
}

// TestToolPanicBecomesAnErrorEnd pins the recovery on the tool path: a panic
// inside a tool must not take the process — and with it the run's unflushed
// rows — down. The recover sits where it has to, on the dispatch goroutine
// around the one call that executes third-party code, and converts the panic
// into the same shape a returned error produces: the existing error path then
// publishes the end event, persists the row with status error, and the loop
// carries on to the next turn.
func TestToolPanicBecomesAnErrorEnd(t *testing.T) {
	const sessionID = "sess-panic"
	boom := &panickingTool{}
	reg := tools.NewRegistry()
	reg.Register(boom)

	view := &recordingView{}
	loop := newTestLoopFromSpec(loopSpec{
		Config: LoopConfig{SystemPrompt: "test", MaxLoopCycles: 5, SessionID: sessionID, ApprovalMode: "allow"},
		Provider: &fakeProvider{responses: []*types.ChatResponse{
			{Choices: []types.Choice{{
				Message: types.Message{Role: "assistant", ToolCalls: []types.ToolCall{{
					ID:       "call_1",
					Type:     "function",
					Function: types.ToolCallFn{Name: "boom", Arguments: `{}`},
				}}},
				FinishReason: "tool_calls",
			}}},
			{Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "carried on after the panic"},
				FinishReason: "stop",
			}}},
		}},
		Registry:  reg,
		View:      view,
		Persister: NewSessionPersister(newPersistTestDB(t, sessionID), nil, sessionID),
		Hooks:     &HookEmitter{},
	})

	response, err := loop.Run(context.Background(), "run the panicking tool")
	if err != nil {
		t.Fatalf("Run returned an error: %v (a panicking tool must not fail the run)", err)
	}
	// The loop survived and produced the next turn's answer: a panic that
	// escaped the tool would have ended the process here.
	if response != "carried on after the panic" {
		t.Errorf("response = %q, want the turn after the panic", response)
	}
	if got := boom.calls.Load(); got != 1 {
		t.Errorf("tool ran %d time(s), want 1", got)
	}

	var starts []*ToolStartEvent
	var ends []*ToolEndEvent
	for _, ev := range view.eventsOfType() {
		switch e := ev.(type) {
		case *ToolStartEvent:
			starts = append(starts, e)
		case *ToolEndEvent:
			ends = append(ends, e)
		}
	}
	if len(starts) != 1 || len(ends) != 1 {
		t.Fatalf("%d start(s) and %d end(s), want one of each", len(starts), len(ends))
	}
	end := ends[0]
	if starts[0].Key != end.Key || end.Key == "" {
		t.Fatalf("start key %q != end key %q", starts[0].Key, end.Key)
	}
	if end.Outcome != types.ToolOutcomeError {
		t.Errorf("end outcome = %q, want %q", end.Outcome, types.ToolOutcomeError)
	}
	if !strings.Contains(end.Error, "tool panicked") || !strings.Contains(end.Error, "tool blew up") {
		t.Errorf("end error = %q, want the panic reported as a tool error", end.Error)
	}
	// The same shape a returned error produces (agent_dispatch.go's error
	// branch): the model sees an `error: ...` result, not a silent success.
	if !strings.HasPrefix(end.Result, "error: tool panicked") {
		t.Errorf("end result = %q, want an `error: ` prefixed tool error", end.Result)
	}

	// The row is persisted, not lost with the panic: a resume must show the
	// failed call rather than an interrupted one.
	rows, rowErr := loop.Persister.DB().GetMessages(sessionID)
	if rowErr != nil {
		t.Fatalf("GetMessages: %v", rowErr)
	}
	var (
		gotOutcome, gotContent string
		found                  bool
	)
	for _, r := range rows {
		if r.ToolCallID == "call_1" {
			gotOutcome, gotContent, found = r.Outcome, r.Content, true
		}
	}
	if !found {
		t.Fatal("no result row persisted for call_1")
	}
	if gotOutcome != string(types.ToolOutcomeError) {
		t.Errorf("persisted outcome = %q, want %q", gotOutcome, types.ToolOutcomeError)
	}
	if !strings.Contains(gotContent, "tool panicked") {
		t.Errorf("persisted content = %q, want the panic reported", gotContent)
	}
}

// panicWith panics with whatever fn raises. It covers the panic values the
// recover must still catch: a nil panic (Go 1.21+ turns it into a non-nil
// *runtime.PanicNilError, so `recover() != nil` holds) and a panic raised
// from the tool's own deferred function (which replaces the original panic
// value; the message names the deferred one, and that is the honest report).
type panicWith struct {
	name  string
	fn    func()
	calls atomic.Int32
}

func (p *panicWith) Name() string            { return p.name }
func (p *panicWith) Description() string     { return "panics on purpose" }
func (p *panicWith) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (p *panicWith) Execute(context.Context, string) (string, error) {
	p.calls.Add(1)
	p.fn()
	return "unreachable", nil
}

func TestToolPanicVariantsBecomeErrorEnds(t *testing.T) {
	tests := []struct {
		name      string
		fn        func()
		wantInErr string
	}{
		{"nil panic", func() { panic(nil) }, "tool panicked"},
		{"panic in a deferred function", func() {
			defer func() { panic("in defer") }()
			panic("original")
		}, "in defer"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			const sessionID = "sess-panic-variant"
			tool := &panicWith{name: "boom", fn: tc.fn}
			reg := tools.NewRegistry()
			reg.Register(tool)
			view := &recordingView{}
			loop := newTestLoopFromSpec(loopSpec{
				Config: LoopConfig{SystemPrompt: "test", MaxLoopCycles: 5, SessionID: sessionID, ApprovalMode: "allow"},
				Provider: &fakeProvider{responses: []*types.ChatResponse{
					{Choices: []types.Choice{{
						Message: types.Message{Role: "assistant", ToolCalls: []types.ToolCall{{
							ID: "call_1", Type: "function",
							Function: types.ToolCallFn{Name: "boom", Arguments: `{}`},
						}}},
						FinishReason: "tool_calls",
					}}},
					{Choices: []types.Choice{{
						Message: types.Message{Role: "assistant", Content: "carried on"}, FinishReason: "stop",
					}}},
				}},
				Registry:  reg,
				View:      view,
				Persister: NewSessionPersister(newPersistTestDB(t, sessionID), nil, sessionID),
				Hooks:     &HookEmitter{},
			})
			response, err := loop.Run(context.Background(), "run the panicking tool")
			if err != nil {
				t.Fatalf("Run returned an error: %v (a panicking tool must not fail the run)", err)
			}
			if response != "carried on" {
				t.Errorf("response = %q, want the turn after the panic", response)
			}
			var ends []*ToolEndEvent
			for _, ev := range view.eventsOfType() {
				if e, ok := ev.(*ToolEndEvent); ok {
					ends = append(ends, e)
				}
			}
			if len(ends) != 1 {
				t.Fatalf("%d end(s), want one", len(ends))
			}
			if ends[0].Outcome != types.ToolOutcomeError {
				t.Errorf("end outcome = %q, want %q", ends[0].Outcome, types.ToolOutcomeError)
			}
			if !strings.Contains(ends[0].Error, tc.wantInErr) {
				t.Errorf("end error = %q, want it to contain %q", ends[0].Error, tc.wantInErr)
			}
		})
	}
}
