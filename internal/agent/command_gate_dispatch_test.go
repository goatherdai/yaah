package agent

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/process"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

type commandGateDispatchWorkspace struct {
	tools.Workspace
	mu       sync.Mutex
	requests []tools.ExecRequest
}

func (w *commandGateDispatchWorkspace) Shell() (string, string) { return "sh", "-c" }

func (w *commandGateDispatchWorkspace) Exec(_ context.Context, req tools.ExecRequest) (tools.ExecResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.requests = append(w.requests, req)
	return tools.ExecResult{Stdout: "ok\n"}, nil
}

func (w *commandGateDispatchWorkspace) callCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.requests)
}

func newCommandGateDispatchLoop(ws *commandGateDispatchWorkspace, mode string, subagent bool) *Loop {
	reg := tools.NewEmptyRegistry()
	// Production wraps shell tools for conflict recording; authorization must
	// see through that wrapper to the same command assessment Execute enforces.
	reg.Register(tools.NewRecordingTool(&tools.BashTool{WS: ws}, nil))
	l := newTestLoopFromSpec(loopSpec{
		Registry: reg,
		Config: LoopConfig{
			ApprovalMode: mode,
			ToolsLevel:   FullTools,
			IsSubAgent:   subagent,
			SessionID:    "command-gate-dispatch-test",
		},
	})
	return l
}

func commandGateMessage(id, args string) types.Message {
	return types.AssistantMsg("", []types.ToolCall{{
		ID:       id,
		Type:     "function",
		Function: types.ToolCallFn{Name: "bash", Arguments: args},
	}})
}

func runCommandGateDispatch(l *Loop, msg types.Message, step *pipeline.Step) []types.Message {
	var messages []types.Message
	ctx := withToolCallScope(context.Background(), "command-gate-turn")
	if err := l.executeToolPhase(ctx, 1, msg, &messages, &step, pipeline.NewPipeline(), trace.Span(nil)); err != nil {
		return []types.Message{{Role: "tool", Content: "phase error: " + err.Error()}}
	}
	return messages
}

func TestCommandGateApprovalGrantReachesDispatch(t *testing.T) {
	ws := &commandGateDispatchWorkspace{}
	l := newCommandGateDispatchLoop(ws, "ask", false)
	args := `{"command":"echo $(id) # ` + strings.Repeat("x", 140) + `","timeout":120}`
	approvals := 0
	approvedArgs := ""
	l.ApproveFn = func(name, args string) bool {
		approvals++
		approvedArgs = args
		return true
	}
	msg := commandGateMessage("call-1", args)
	step := &pipeline.Step{}
	if _, err := l.buildPipeline().RunPostModel(context.Background(), &msg, step); err != nil {
		t.Fatalf("PostModel: %v", err)
	}
	if approvals != 1 {
		t.Fatalf("approvals = %d, want 1 under approval: ask", approvals)
	}
	if approvedArgs != args {
		t.Fatalf("approval received abbreviated args %q, want exact raw payload %q", approvedArgs, args)
	}
	if len(msg.ToolCalls) != 1 {
		t.Fatal("approved uncertain call was stripped")
	}

	messages := runCommandGateDispatch(l, msg, step)
	if got := ws.callCount(); got != 1 {
		t.Fatalf("workspace executions = %d, want 1; results: %+v", got, messages)
	}
	if len(messages) != 1 || strings.Contains(messages[0].Content, "error:") {
		t.Fatalf("approved call results = %+v", messages)
	}
}

func TestCommandGateApprovalCallFnReceivesExactRawArgs(t *testing.T) {
	ws := &commandGateDispatchWorkspace{}
	l := newCommandGateDispatchLoop(ws, "ask", false)
	args := `{"command":"echo $(id) # ` + strings.Repeat("y", 140) + `"}`
	called := false
	l.ApproveCallFn = func(ctx context.Context, callID, name, gotArgs string) bool {
		called = true
		if !toolcontract.HumanOnlyFromContext(ctx) {
			t.Error("call callback lost the human-only marker")
		}
		if callID != "call-raw" || name != "bash" || gotArgs != args {
			t.Errorf("callback identity = (%q, %q, %q), want exact raw call", callID, name, gotArgs)
		}
		return true
	}
	msg := commandGateMessage("call-raw", args)
	if _, err := l.buildPipeline().RunPostModel(context.Background(), &msg, &pipeline.Step{}); err != nil {
		t.Fatalf("PostModel: %v", err)
	}
	if !called {
		t.Fatal("ApproveCallFn was not consulted for uncertain command under allow")
	}
}

func TestCommandGateExplicitAllowBypassesBashUncertainty(t *testing.T) {
	ws := &commandGateDispatchWorkspace{}
	l := newCommandGateDispatchLoop(ws, "allow", false)
	approvals := 0
	l.ApproveCallFn = func(ctx context.Context, callID, name, args string) bool {
		approvals++
		return false
	}
	msg := commandGateMessage("call-1", `{"command":"export PATH=\"$HOME/bin:$PATH\"; echo $(id)"}`)
	step := &pipeline.Step{}
	if _, err := l.buildPipeline().RunPostModel(context.Background(), &msg, step); err != nil {
		t.Fatalf("PostModel: %v", err)
	}
	if approvals != 0 {
		t.Fatalf("approval callback consulted %d times under approval: allow, want 0", approvals)
	}
	if len(msg.ToolCalls) != 1 {
		t.Fatal("explicit-allow uncertain call was stripped")
	}
	messages := runCommandGateDispatch(l, msg, step)
	if got := ws.callCount(); got != 1 {
		t.Fatalf("workspace executions = %d, want 1; results: %+v", got, messages)
	}
	if len(messages) != 1 || strings.Contains(messages[0].Content, "error:") {
		t.Fatalf("explicit-allow call results = %+v", messages)
	}
}

func TestCommandGateRestartConsentIncludesStoredCommand(t *testing.T) {
	for _, tc := range []struct {
		name    string
		command string
		mode    string
	}{
		{name: "uncertain command under allow", command: "sleep 30; echo $(id)", mode: "allow"},
		{name: "clean command under default ask", command: "sleep 30", mode: "ask"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mgr := process.NewManager()
			info, err := mgr.Start(tc.command, "consent-test")
			if err != nil {
				t.Fatalf("start stored process: %v", err)
			}
			t.Cleanup(func() {
				_ = mgr.Stop(info.ID)
				_ = mgr.Close(context.Background())
			})

			reg := tools.NewEmptyRegistry()
			reg.Register(tools.NewRecordingTool(&tools.BackgroundProcessTool{Manager: mgr}, nil))
			l := newTestLoopFromSpec(loopSpec{Registry: reg, Config: LoopConfig{ApprovalMode: tc.mode, ToolsLevel: FullTools}})
			rawArgs := `{"action":"restart","id":` + strconv.Quote(info.ID) + `}`
			var consent map[string]string
			l.ApproveCallFn = func(ctx context.Context, callID, name, args string) bool {
				if !toolcontract.HumanOnlyFromContext(ctx) {
					t.Error("restart callback lost the human-only marker")
				}
				if callID != "call-restart" || name != "background_process" {
					t.Errorf("callback identity = (%q, %q)", callID, name)
				}
				if err := json.Unmarshal([]byte(args), &consent); err != nil {
					t.Errorf("consent payload is not JSON: %v", err)
				}
				return false // deny; this test stops at informed consent, before dispatch
			}
			msg := types.AssistantMsg("", []types.ToolCall{{
				ID:       "call-restart",
				Type:     "function",
				Function: types.ToolCallFn{Name: "background_process", Arguments: rawArgs},
			}})
			step := &pipeline.Step{}
			if _, err := l.buildPipeline().RunPostModel(context.Background(), &msg, step); err != nil {
				t.Fatalf("PostModel: %v", err)
			}
			if consent["action"] != "restart" || consent["id"] != info.ID || consent["stored_command"] != info.Command {
				t.Fatalf("consent = %+v, want original call and stored command %q", consent, info.Command)
			}
			if grants := step.TakeApprovedCalls(); len(grants) != 0 {
				t.Fatalf("denied restart recorded grants: %+v", grants)
			}
		})
	}
}

func TestCommandGateGrantCannotBeReplayedWithDifferentArgs(t *testing.T) {
	ws := &commandGateDispatchWorkspace{}
	l := newCommandGateDispatchLoop(ws, "ask", false)
	l.ApproveFn = func(name, args string) bool { return true }
	msg := commandGateMessage("call-1", `{"command":"echo $(id)"}`)
	step := &pipeline.Step{}
	if _, err := l.buildPipeline().RunPostModel(context.Background(), &msg, step); err != nil {
		t.Fatalf("PostModel: %v", err)
	}

	// Keep the approved id but change the raw payload before dispatch. The
	// grant recorded for the original payload must not authorize this call.
	msg.ToolCalls[0].Function.Arguments = `{"command":"echo $(uname)"}`
	messages := runCommandGateDispatch(l, msg, step)
	if got := ws.callCount(); got != 0 {
		t.Fatalf("changed args executed %d time(s)", got)
	}
	if len(messages) != 1 || !strings.Contains(messages[0].Content, "exact call") {
		t.Fatalf("replay results = %+v, want exact-call refusal", messages)
	}
}

func TestCommandGateDirectAndSubAgentDispatchFailClosed(t *testing.T) {
	for _, subagent := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct orchestrator", true: "sub-agent"}[subagent], func(t *testing.T) {
			ws := &commandGateDispatchWorkspace{}
			l := newCommandGateDispatchLoop(ws, "ask", subagent)
			msg := commandGateMessage("call-1", `{"command":"echo $(id)"}`)
			messages := runCommandGateDispatch(l, msg, &pipeline.Step{})
			if got := ws.callCount(); got != 0 {
				t.Fatalf("ungranted call executed %d time(s)", got)
			}
			if len(messages) != 1 || messages[0].Outcome == types.ToolOutcomeOK {
				t.Fatalf("ungranted call results = %+v, want error", messages)
			}
		})
	}
}

func TestCommandGateCertainDenyStaysTerminalAfterApproval(t *testing.T) {
	ws := &commandGateDispatchWorkspace{}
	l := newCommandGateDispatchLoop(ws, "ask", false)
	l.ApproveFn = func(name, args string) bool { return true }
	msg := commandGateMessage("call-1", `{"command":"rm -rf /"}`)
	step := &pipeline.Step{}
	if _, err := l.buildPipeline().RunPostModel(context.Background(), &msg, step); err != nil {
		t.Fatalf("PostModel: %v", err)
	}
	messages := runCommandGateDispatch(l, msg, step)
	if got := ws.callCount(); got != 0 {
		t.Fatalf("certain deny executed %d time(s) after approval", got)
	}
	if len(messages) != 1 || !strings.Contains(messages[0].Content, "dangerous pattern") {
		t.Fatalf("certain deny results = %+v", messages)
	}
}
