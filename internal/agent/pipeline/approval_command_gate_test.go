package pipeline

import (
	"context"
	"testing"

	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/types"
)

func TestApprovalMiddlewareHumanOnlyAskRecordsExactGrant(t *testing.T) {
	const rawArgs = `{"command":"echo $(id)","timeout":120}`
	m := &ApprovalMiddleware{
		authorize: func(name, args string) Decision {
			return Decision{Gate: GateAsk, HumanOnly: true, GrantRequired: true}
		},
		approve: func(ctx context.Context, callID, name, args string) bool {
			if !toolcontract.HumanOnlyFromContext(ctx) {
				t.Error("approval callback did not receive the human-only marker")
			}
			if callID != "call-1" || name != "bash" || args != rawArgs {
				t.Errorf("approval identity = (%q, %q, %q), want exact raw call", callID, name, args)
			}
			return true
		},
		emitDeny: func(name, args, errMsg string) {},
	}
	msg := &types.Message{ToolCalls: []types.ToolCall{{
		ID: "call-1",
		Function: types.ToolCallFn{
			Name:      "bash",
			Arguments: rawArgs,
		},
	}}}
	step := &Step{}
	if _, err := m.PostModel(context.Background(), msg, step); err != nil {
		t.Fatal(err)
	}
	if len(msg.ToolCalls) != 1 {
		t.Fatal("approved human-only call was stripped")
	}
	grants := step.TakeApprovedCalls()
	if len(grants) != 1 {
		t.Fatalf("approved grants = %d, want 1", len(grants))
	}
	want := toolcontract.CallGrant{CallID: "call-1", Name: "bash", Args: rawArgs}
	if grants[0] != want {
		t.Errorf("grant = %+v, want %+v", grants[0], want)
	}
	if remaining := step.TakeApprovedCalls(); len(remaining) != 0 {
		t.Fatalf("grant was not consumed: %+v", remaining)
	}
}

func TestApprovalMiddlewareConsentArgsAreDisplayOnly(t *testing.T) {
	const rawArgs = `{"action":"restart","id":"proc-3"}`
	const consentArgs = `{"action":"restart","id":"proc-3","stored_command":"echo $(id)"}`
	m := &ApprovalMiddleware{
		authorize: func(name, args string) Decision {
			return Decision{Gate: GateAsk, HumanOnly: true, GrantRequired: true, ConsentArgs: consentArgs}
		},
		approve: func(ctx context.Context, callID, name, args string) bool {
			if args != consentArgs {
				t.Errorf("approval display args = %q, want stored-command consent %q", args, consentArgs)
			}
			return true
		},
		emitDeny: func(name, args, errMsg string) {},
	}
	msg := &types.Message{ToolCalls: []types.ToolCall{{
		ID:       "call-restart",
		Function: types.ToolCallFn{Name: "background_process", Arguments: rawArgs},
	}}}
	step := &Step{}
	if _, err := m.PostModel(context.Background(), msg, step); err != nil {
		t.Fatal(err)
	}
	grants := step.TakeApprovedCalls()
	if len(grants) != 1 {
		t.Fatalf("approved grants = %d, want 1", len(grants))
	}
	want := toolcontract.CallGrant{CallID: "call-restart", Name: "background_process", Args: rawArgs}
	if grants[0] != want {
		t.Errorf("grant = %+v, want original raw call %+v", grants[0], want)
	}
}

func TestApprovalMiddlewareDeniedAskRecordsNoGrant(t *testing.T) {
	m := &ApprovalMiddleware{
		authorize: func(name, args string) Decision {
			return Decision{Gate: GateAsk, HumanOnly: true, GrantRequired: true}
		},
		approve:  func(ctx context.Context, callID, name, args string) bool { return false },
		emitDeny: func(name, args, errMsg string) {},
	}
	msg := &types.Message{ToolCalls: []types.ToolCall{{
		ID:       "call-1",
		Function: types.ToolCallFn{Name: "bash", Arguments: `{"command":"echo $(id)"}`},
	}}}
	step := &Step{}
	if _, err := m.PostModel(context.Background(), msg, step); err != nil {
		t.Fatal(err)
	}
	if len(msg.ToolCalls) != 0 {
		t.Fatal("denied ask survived")
	}
	if grants := step.TakeApprovedCalls(); len(grants) != 0 {
		t.Fatalf("denied ask recorded grants: %+v", grants)
	}
}
