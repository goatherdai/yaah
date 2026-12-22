package acp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/goatherdai/yaah/internal/toolcontract"
)

func humanOnlyApprovalContext() context.Context {
	return toolcontract.WithHumanOnly(context.Background(), true)
}

func humanOnlyTestServer() (*Server, *sessionState) {
	s := newRequestTestServer()
	st := &sessionState{id: "s"}
	s.sessions = map[string]*sessionState{"s": st}
	return s, st
}

func TestRequestPermissionHumanOnlySkipsRememberedAllow(t *testing.T) {
	s, st := humanOnlyTestServer()
	st.permAllow = map[string]bool{"bash": true}
	asked := false
	var options []PermissionOption
	c := requestTestConnection(s, func(req jsonrpc.Message) {
		if req.Method != "session/request_permission" {
			return
		}
		asked = true
		var params struct {
			Options []PermissionOption `json:"options"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			t.Errorf("decode permission request: %v", err)
		}
		options = params.Options
		s.resolvePending(requestReply(req.ID, `{"outcome":{"outcome":"selected","optionId":"allow-once"}}`))
	})
	if !s.requestPermission("s", "call-1", "bash", "echo $(id)", humanOnlyApprovalContext(), c) {
		t.Fatal("human-only allow-once answer was not honored")
	}
	if !asked {
		t.Fatal("remembered allow auto-approved a human-only call")
	}
	if len(options) != 2 || options[0].OptionID != "allow-once" || options[1].OptionID != "reject-once" {
		t.Fatalf("human-only options = %+v, want once-only menu", options)
	}
}

func TestRequestPermissionHumanOnlyNeverPersistsAllowAlways(t *testing.T) {
	s, st := humanOnlyTestServer()
	saveCalls := 0
	s.SaveApproval = func(cwd, tool, resource string) error {
		saveCalls++
		return nil
	}
	asked := 0
	c := requestTestConnection(s, func(req jsonrpc.Message) {
		if req.Method != "session/request_permission" {
			return
		}
		asked++
		// Deliberately answer with an option the once-only menu did not offer.
		s.resolvePending(requestReply(req.ID, `{"outcome":{"outcome":"selected","optionId":"allow-always"}}`))
	})
	for i := 0; i < 2; i++ {
		if !s.requestPermission("s", "call-1", "bash", "echo $(id)", humanOnlyApprovalContext(), c) {
			t.Fatal("allow-always should be downgraded to allow-once")
		}
	}
	if asked != 2 {
		t.Fatalf("client asks = %d, want 2; an allow was remembered", asked)
	}
	if len(st.permAllow) != 0 {
		t.Fatalf("human-only allow was remembered: %+v", st.permAllow)
	}
	if saveCalls != 0 {
		t.Fatalf("SaveApproval called %d times for human-only ask", saveCalls)
	}
}

func TestRequestPermissionHumanOnlyTitleIncludesFullRawArgs(t *testing.T) {
	s, _ := humanOnlyTestServer()
	args := `{"command":"echo $(id) # ` + strings.Repeat("z", 140) + `"}`
	title := ""
	c := requestTestConnection(s, func(req jsonrpc.Message) {
		if req.Method != "session/request_permission" {
			return
		}
		var params RequestPermissionParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			t.Errorf("decode permission request: %v", err)
		}
		title = params.ToolCall.Title
		s.resolvePending(requestReply(req.ID, `{"outcome":{"outcome":"selected","optionId":"allow-once"}}`))
	})
	if !s.requestPermission("s", "call-1", "bash", args, humanOnlyApprovalContext(), c) {
		t.Fatal("allow-once answer was not honored")
	}
	if want := "bash: " + args; title != want {
		t.Fatalf("permission title was truncated or rewritten:\n got %q\nwant %q", title, want)
	}
}

func TestRequestPermissionHumanOnlyRememberedDenyRemainsEffective(t *testing.T) {
	s, st := humanOnlyTestServer()
	st.permAllow = map[string]bool{"bash": true}
	st.permDeny = map[string]bool{"bash": true}
	// A nil connection would fail any prompt. The remembered deny must return
	// before that point even though the remembered allow is ignored.
	if s.requestPermission("s", "call-1", "bash", "echo $(id)", humanOnlyApprovalContext(), nil) {
		t.Fatal("remembered deny did not remain effective")
	}
}

func TestRequestPermissionHumanOnlyDoesNotRememberRejectAlways(t *testing.T) {
	s, st := humanOnlyTestServer()
	c := requestTestConnection(s, func(req jsonrpc.Message) {
		if req.Method != "session/request_permission" {
			return
		}
		s.resolvePending(requestReply(req.ID, `{"outcome":{"outcome":"selected","optionId":"reject-always"}}`))
	})
	if s.requestPermission("s", "call-1", "bash", "echo $(id)", humanOnlyApprovalContext(), c) {
		t.Fatal("reject-always answer allowed the call")
	}
	if len(st.permDeny) != 0 {
		t.Fatalf("once-only human-only rejection was remembered: %+v", st.permDeny)
	}
}
