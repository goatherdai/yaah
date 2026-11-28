package acp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/jsonrpc"
)

// TestRequestPermissionExternalAskIsPerRequest (yaah-mow8, review finding):
// an external ACP agent's ask arrives on the approval bridge with
// control.ExternalAgentAskCallID. It is per-request only: the session
// permission memory is neither consulted nor written, the decision menu
// offers no persistent option, and a client answering with an unoffered
// "always" id still grants or denies only the one request.
func TestRequestPermissionExternalAskIsPerRequest(t *testing.T) {
	type answer struct {
		optionID string
	}
	permissionAnswer := func(s *Server, a answer) func(jsonrpc.Message) {
		return func(req jsonrpc.Message) {
			s.resolvePending(requestReply(req.ID, `{"outcome":{"outcome":"selected","optionId":"`+a.optionID+`"}}`))
		}
	}

	newExternalServer := func() (*Server, *sessionState) {
		s := newRequestTestServer()
		st := &sessionState{id: "s"}
		s.sessions = map[string]*sessionState{"s": st}
		return s, st
	}

	// answered reports the client's answer for one external ask.
	ask := func(s *Server, onRequest func(jsonrpc.Message)) bool {
		c := requestTestConnection(s, onRequest)
		return s.requestPermission("s", control.ExternalAgentAskCallID, "bash", "ls", context.Background(), c)
	}

	t.Run("allow_always_grants_only_this_request", func(t *testing.T) {
		s, st := newExternalServer()
		if !ask(s, permissionAnswer(s, answer{optionID: "allow-always"})) {
			t.Fatal("external ask was not allowed")
		}
		if len(st.permAllow) != 0 {
			t.Fatalf("allow-always was remembered for an external ask: %v", st.permAllow)
		}
		// The second ask must reach the client again, not ride the memory.
		asked := false
		if !ask(s, func(req jsonrpc.Message) {
			asked = true
			s.resolvePending(requestReply(req.ID, `{"outcome":{"outcome":"selected","optionId":"allow-once"}}`))
		}) {
			t.Fatal("second external ask was not allowed")
		}
		if !asked {
			t.Fatal("second external ask was auto-answered from session memory")
		}
	})

	t.Run("reject_always_denies_only_this_request", func(t *testing.T) {
		s, st := newExternalServer()
		if ask(s, permissionAnswer(s, answer{optionID: "reject-always"})) {
			t.Fatal("external ask was allowed after reject-always")
		}
		if len(st.permDeny) != 0 {
			t.Fatalf("reject-always was remembered for an external ask: %v", st.permDeny)
		}
	})

	t.Run("memory_never_lifts_an_external_ask", func(t *testing.T) {
		s, st := newExternalServer()
		st.permAllow = map[string]bool{"bash": true}
		asked := false
		if !ask(s, func(req jsonrpc.Message) {
			asked = true
			s.resolvePending(requestReply(req.ID, `{"outcome":{"outcome":"selected","optionId":"allow-once"}}`))
		}) {
			t.Fatal("external ask was not allowed")
		}
		if !asked {
			t.Fatal("session memory lifted an external ask without asking the client")
		}
	})

	t.Run("decision_menu_offers_no_persistent_option", func(t *testing.T) {
		s, _ := newExternalServer()
		var gotOptions []PermissionOption
		if !ask(s, func(req jsonrpc.Message) {
			var params struct {
				Options []PermissionOption `json:"options"`
			}
			if err := json.Unmarshal(req.Params, &params); err != nil {
				t.Errorf("decode request params: %v", err)
			}
			gotOptions = params.Options
			s.resolvePending(requestReply(req.ID, `{"outcome":{"outcome":"selected","optionId":"allow-once"}}`))
		}) {
			t.Fatal("external ask was not allowed")
		}
		if len(gotOptions) != 2 {
			t.Fatalf("options = %+v, want exactly allow-once and reject-once", gotOptions)
		}
		for _, opt := range gotOptions {
			if opt.Kind == PermAllowAlways || opt.Kind == PermRejectAlways {
				t.Fatalf("persistent option offered for an external ask: %+v", gotOptions)
			}
		}
	})
}

// TestRequestPermissionNormalAskStillRemembers pins the contrast: a yaah
// tool ask with a real call id keeps its persistent semantics — the
// external carve-out must not have narrowed the in-house approval path.
func TestRequestPermissionNormalAskStillRemembers(t *testing.T) {
	s := newRequestTestServer()
	st := &sessionState{id: "s"}
	s.sessions = map[string]*sessionState{"s": st}
	c := requestTestConnection(s, func(req jsonrpc.Message) {
		s.resolvePending(requestReply(req.ID, `{"outcome":{"outcome":"selected","optionId":"allow-always"}}`))
	})
	if !s.requestPermission("s", "call_1", "bash", "ls", context.Background(), c) {
		t.Fatal("ask was not allowed")
	}
	if !st.permAllow["bash"] {
		t.Fatal("allow-always was not remembered for a normal tool ask")
	}
}
