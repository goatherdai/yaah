package services

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/acp/wire"
	"github.com/goatherdai/yaah/internal/jsonrpc"
)

func TestHandshakeAdvertisesCapabilities(t *testing.T) {
	initFile := filepath.Join(t.TempDir(), "init.json")
	t.Setenv("GO_WANT_SIDECAR_HELPER", "1")
	t.Setenv("GO_WANT_INIT_FILE", initFile)

	svc := NewWorkspaceService(nil)
	svc.setSpawnArgs(helperArgs(t))
	t.Cleanup(svc.StopAll)
	if err := svc.Start(context.Background(), "ws-init", t.TempDir(), fakeSidecarBin(t)); err != nil {
		t.Fatalf("Start: %v", err)
	}

	raw, err := os.ReadFile(initFile)
	if err != nil {
		t.Fatalf("read captured initialize params: %v", err)
	}
	var params wire.InitializeParams
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatalf("decode initialize params: %v", err)
	}
	caps := params.ClientCapabilities
	if caps == nil || caps.Elicitation == nil || !bool(caps.Elicitation.Form) {
		t.Fatalf("elicitation.form not advertised: %+v", caps)
	}
	if caps.Session == nil || !bool(caps.Session.Compaction) {
		t.Fatalf("session.compaction not advertised: %+v", caps)
	}
	if caps.Auth == nil || !caps.Auth.Terminal {
		t.Fatalf("auth.terminal not advertised: %+v", caps)
	}
	if caps.Fs != nil || caps.Terminal {
		t.Fatalf("fs/terminal capabilities should stay unadvertised: %+v", caps)
	}
}

func TestACPClientTypedCalls(t *testing.T) {
	t.Setenv("GO_WANT_SIDECAR_HELPER", "1")
	svc := NewWorkspaceService(nil)
	svc.setSpawnArgs(helperArgs(t))
	t.Cleanup(svc.StopAll)
	if err := svc.Start(context.Background(), "ws-typed", t.TempDir(), fakeSidecarBin(t)); err != nil {
		t.Fatalf("Start: %v", err)
	}

	client := NewACPClient(svc)
	ctx := context.Background()
	created, err := client.SessionNew(ctx, "ws-typed", t.TempDir(), nil)
	if err != nil {
		t.Fatalf("SessionNew: %v", err)
	}
	if created.SessionID != "sess-fake" {
		t.Fatalf("SessionNew session id = %q", created.SessionID)
	}
	list, err := client.SessionList(ctx, "ws-typed", "", "")
	if err != nil {
		t.Fatalf("SessionList: %v", err)
	}
	if len(list.Sessions) != 1 || list.Sessions[0].SessionID != "sess-1" {
		t.Fatalf("SessionList = %+v", list)
	}
}

func TestServerRequestRoutingAndResponse(t *testing.T) {
	responseFile := filepath.Join(t.TempDir(), "response.json")
	t.Setenv("GO_WANT_SIDECAR_HELPER", "1")
	t.Setenv("GO_WANT_SIDECAR_MODE", "ask")
	t.Setenv("GO_WANT_RESPONSE_FILE", responseFile)

	svc := NewWorkspaceService(nil)
	svc.setSpawnArgs(helperArgs(t))
	client := NewACPClient(svc)
	got := make(chan PermissionRequest, 1)
	errs := make(chan error, 1)
	svc.SetRequestHandler(func(workspaceID string, msg jsonrpc.Message) {
		req, err := ParsePermissionRequest(msg)
		if err != nil {
			errs <- err
			return
		}
		got <- req
		if err := client.RespondPermission(workspaceID, msg.ID, req.Options[0].OptionID); err != nil {
			errs <- err
		}
	})
	t.Cleanup(svc.StopAll)
	if err := svc.Start(context.Background(), "ws-ask", t.TempDir(), fakeSidecarBin(t)); err != nil {
		t.Fatalf("Start: %v", err)
	}

	select {
	case req := <-got:
		if req.SessionID != "sess-ask" || len(req.Options) != 1 {
			t.Fatalf("permission request = %+v", req)
		}
	case err := <-errs:
		t.Fatalf("handler error: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("server request was not routed to the handler")
	}

	var raw []byte
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		raw, _ = os.ReadFile(responseFile)
		if len(raw) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(raw) == 0 {
		t.Fatal("sidecar never received the permission response")
	}
	var resp jsonrpc.Message
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if string(resp.ID) != "42" {
		t.Fatalf("response id = %s, want 42", resp.ID)
	}
	var result struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if result.Outcome.Outcome != "selected" || result.Outcome.OptionID != "allow_once" {
		t.Fatalf("permission result = %+v", result.Outcome)
	}
}

func TestNormalizeEvents(t *testing.T) {
	update := json.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hi"}}}`)
	ev := NormalizeNotification("ws", jsonrpc.Message{Method: "session/update", Params: update})
	if ev.Type != "session_update" || ev.SessionID != "s1" {
		t.Fatalf("notification event = %+v", ev)
	}
	if !strings.Contains(string(ev.Update), "agent_message_chunk") {
		t.Fatalf("update not carried: %s", ev.Update)
	}
	if ev.Params != nil {
		t.Fatalf("raw params should be replaced by typed update: %s", ev.Params)
	}

	req := jsonrpc.Message{
		JSONRPC: jsonrpc.Version,
		ID:      json.RawMessage("7"),
		Method:  "session/request_permission",
		Params:  json.RawMessage(`{"sessionId":"s2","options":[{"optionId":"allow_once","name":"Allow","kind":"allow_once"}]}`),
	}
	rev := NormalizeRequest("ws", req)
	if rev.Type != "permission_request" || rev.SessionID != "s2" || string(rev.RequestID) != "7" {
		t.Fatalf("request event = %+v", rev)
	}
}
