package services

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	if !bool(caps.Plan) {
		t.Fatalf("plan capability not advertised: %+v", caps)
	}
	if caps.Auth != nil {
		t.Fatalf("auth capabilities should stay unadvertised until the login bridge exists: %+v", caps)
	}
	if caps.Fs != nil || caps.Terminal {
		t.Fatalf("fs/terminal capabilities should stay unadvertised: %+v", caps)
	}
}

func TestNormalizeCommandPrompt(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prompt string
		want   string
	}{
		{name: "compact", prompt: ":compact", want: "/compact"},
		{name: "steer arguments", prompt: ":steer focus on tests", want: "/steer focus on tests"},
		{name: "skill", prompt: ":skill-one build it", want: "/skill-one build it"},
		{name: "slash unchanged", prompt: "/compact", want: "/compact"},
		{name: "prose unchanged", prompt: "time: now", want: "time: now"},
		{name: "emoticon unchanged", prompt: ":)", want: ":)"},
		{name: "numeric unchanged", prompt: ":3", want: ":3"},
		{name: "bare colon unchanged", prompt: ":", want: ":"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeCommandPrompt(tc.prompt); got != tc.want {
				t.Fatalf("normalizeCommandPrompt(%q) = %q, want %q", tc.prompt, got, tc.want)
			}
		})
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

	// A wake notification must carry the session id so the stream layer
	// routes it to the conversation instead of dropping it.
	wake := json.RawMessage(`{"sessionId":"s1","prompt":"watch fired: tests pass"}`)
	wev := NormalizeNotification("ws", jsonrpc.Message{Method: "yaah/wake", Params: wake})
	if wev.Type != "wake" || wev.SessionID != "s1" {
		t.Fatalf("wake event = %+v", wev)
	}
	if !strings.Contains(string(wev.Params), "watch fired") {
		t.Fatalf("wake digest not carried: %s", wev.Params)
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

// TestACPClient_realSidecarPrompt is an opt-in live smoke against a real
// yaah binary and the configured provider. It costs a few tokens and needs
// credentials, so it only runs with YAAH_LIVE_SMOKE=1 and YAAH_BIN set.
func TestACPClient_realSidecarPrompt(t *testing.T) {
	if os.Getenv("YAAH_LIVE_SMOKE") != "1" {
		t.Skip("set YAAH_LIVE_SMOKE=1 and YAAH_BIN for the live provider smoke")
	}
	bin := os.Getenv("YAAH_BIN")
	if bin == "" {
		t.Skip("YAAH_BIN not set")
	}
	cwd := os.Getenv("YAAH_LIVE_CWD")
	if cwd == "" {
		cwd = t.TempDir()
	}

	var mu sync.Mutex
	var text strings.Builder
	svc := NewWorkspaceService(func(workspaceID string, msg jsonrpc.Message) {
		ev := NormalizeNotification(workspaceID, msg)
		if ev.Type != "session_update" {
			return
		}
		var update struct {
			SessionUpdate string `json:"sessionUpdate"`
			Content       struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(ev.Update, &update) == nil && update.SessionUpdate == "agent_message_chunk" {
			mu.Lock()
			text.WriteString(update.Content.Text)
			mu.Unlock()
		}
	})
	t.Cleanup(svc.StopAll)
	if err := svc.Start(context.Background(), "ws-live", cwd, bin); err != nil {
		t.Fatalf("Start: %v", err)
	}
	client := NewACPClient(svc)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	created, err := client.SessionNew(ctx, "ws-live", cwd, nil)
	if err != nil {
		t.Fatalf("SessionNew: %v", err)
	}
	res, err := client.SessionPrompt(ctx, "ws-live", created.SessionID, "Reply with exactly YAAH_OK and nothing else.")
	if err != nil {
		t.Fatalf("SessionPrompt: %v", err)
	}
	if res.StopReason != "end_turn" {
		t.Fatalf("stopReason = %q, want end_turn", res.StopReason)
	}
	mu.Lock()
	got := text.String()
	mu.Unlock()
	if !strings.Contains(got, "YAAH_OK") {
		t.Fatalf("streamed assistant text = %q, want YAAH_OK", got)
	}
}
