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

// helperArgs is the argument vector that re-executes this test binary as a
// scripted ACP sidecar: it answers initialize and session/new, drops
// notifications, and exits cleanly when stdin reaches EOF — the same
// lifecycle contract as `yaah acp serve`. GO_WANT_SIDECAR_MODE selects
// failure shapes: "hang" ignores EOF (kill-fallback path), "die" exits
// mid-call (failPending path), "race" answers then exits (response/EOF
// race).
func helperArgs(t *testing.T) []string {
	t.Helper()
	return []string{"-test.run=TestHelperSidecar", "--"}
}

// startFake registers GO_WANT_SIDECAR_HELPER=1 in this process's
// environment so the spawned helper runs its body instead of the suite.
func startFake(t *testing.T, svc *WorkspaceService) {
	t.Helper()
	t.Setenv("GO_WANT_SIDECAR_HELPER", "1")
	svc.setSpawnArgs(helperArgs(t))
}

// fakeSidecarBin returns this test binary's path; combined with
// helperArgs and the env flag it acts as the fake sidecar.
func fakeSidecarBin(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("test executable: %v", err)
	}
	return exe
}

// TestHelperSidecar is the helper process body; it is skipped in normal
// runs and only executes under GO_WANT_SIDECAR_HELPER=1.
func TestHelperSidecar(t *testing.T) {
	if os.Getenv("GO_WANT_SIDECAR_HELPER") != "1" {
		t.Skip("helper process")
	}
	reader := jsonrpc.NewNewlineReader(os.Stdin)
	writer := jsonrpc.NewNewlineWriter(os.Stdout)
	for {
		msg, err := reader.ReadMessage()
		if err != nil {
			// stdin EOF is the shutdown signal; exit cleanly and
			// bypass the test framework, whose PASS line would
			// otherwise land on the JSON-RPC stdout stream.
			// Hang mode deliberately ignores EOF so Stop's kill
			// fallback is exercised. Sleep rather than use an empty
			// select: this helper no longer links the engine graph,
			// so a no-case select trips Go's deadlock detector before
			// Stop reaches its kill path.
			if os.Getenv("GO_WANT_SIDECAR_MODE") == "hang" {
				for {
					time.Sleep(time.Second)
				}
			}
			os.Exit(0)
		}
		switch msg.Method {
		case "yaah/die":
			// Exit without answering: the pending call must be
			// failed by the stream-EOF path (failPending).
			os.Exit(0)
		case "yaah/race":
			// Answer, then exit immediately: the response and the
			// EOF race on the parent's read loop.
			result, _ := json.Marshal(map[string]any{"ok": true})
			_ = writer.WriteMessage(jsonrpc.Message{JSONRPC: jsonrpc.Version, ID: msg.ID, Result: result})
			os.Exit(0)
		case "initialize":
			if path := os.Getenv("GO_WANT_INIT_FILE"); path != "" {
				_ = os.WriteFile(path, msg.Params, 0o600)
			}
			if path := os.Getenv("GO_WANT_ENV_FILE"); path != "" {
				encoded, _ := json.Marshal(os.Environ())
				_ = os.WriteFile(path, encoded, 0o600)
			}
			result, _ := json.Marshal(wire.InitializeResult{
				ProtocolVersion: wire.ProtocolVersion,
				AgentInfo: wire.ImplementationInfo{
					Name:    "yaah",
					Version: "test",
				},
			})
			_ = writer.WriteMessage(jsonrpc.Message{JSONRPC: jsonrpc.Version, ID: msg.ID, Result: result})
			if os.Getenv("GO_WANT_SIDECAR_MODE") == "ask" {
				// Server-initiated request: the client must answer it with
				// the same raw JSON-RPC id.
				params, _ := json.Marshal(map[string]any{
					"sessionId": "sess-ask",
					"toolCall":  map[string]any{"toolCallId": "tc1", "title": "bash"},
					"options": []map[string]any{
						{"optionId": "allow_once", "name": "Allow", "kind": "allow_once"},
					},
				})
				_ = writer.WriteMessage(jsonrpc.Message{
					JSONRPC: jsonrpc.Version,
					ID:      json.RawMessage("42"),
					Method:  "session/request_permission",
					Params:  params,
				})
				for {
					// The initialized notification may still be in flight;
					// wait for the response to our request (id + no method).
					resp, err := reader.ReadMessage()
					if err != nil || (len(resp.ID) > 0 && resp.Method == "") {
						if err == nil {
							raw, _ := json.Marshal(resp)
							if path := os.Getenv("GO_WANT_RESPONSE_FILE"); path != "" {
								_ = os.WriteFile(path, raw, 0o600)
							}
						}
						break
					}
				}
				os.Exit(0)
			}
		case "session/new":
			result, _ := json.Marshal(map[string]any{"sessionId": "sess-fake"})
			_ = writer.WriteMessage(jsonrpc.Message{JSONRPC: jsonrpc.Version, ID: msg.ID, Result: result})
		case "session/list":
			result, _ := json.Marshal(map[string]any{
				"sessions": []map[string]any{{"sessionId": "sess-1", "title": "first"}},
			})
			_ = writer.WriteMessage(jsonrpc.Message{JSONRPC: jsonrpc.Version, ID: msg.ID, Result: result})
		case "yaah/push":
			// Notification trigger: push a notification back at the
			// client, the way session/update and yaah/wake arrive.
			_ = writer.WriteMessage(jsonrpc.NewNotification("yaah/test-notify", nil))
		default:
			// Notifications and unknown methods: drop, like a tolerant peer.
		}
	}
}

func TestWorkspaceService_handshakeAndShutdown(t *testing.T) {
	svc := NewWorkspaceService(nil)
	startFake(t, svc)
	t.Cleanup(svc.StopAll)

	ctx := context.Background()
	dir := t.TempDir()
	if err := svc.Start(ctx, "ws-1", dir, fakeSidecarBin(t)); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !svc.Running("ws-1") {
		t.Fatal("sidecar not running after Start")
	}

	// Duplicate workspace ID must be refused.
	if err := svc.Start(ctx, "ws-1", dir, fakeSidecarBin(t)); err == nil {
		t.Fatal("duplicate Start succeeded")
	}

	// A session/new round-trip through the pending-call machinery.
	params, err := json.Marshal(wire.SessionNewParams{Cwd: dir})
	if err != nil {
		t.Fatalf("marshal session/new: %v", err)
	}
	callCtx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	resp, err := svc.Call(callCtx, "ws-1", "session/new", params)
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	var sn struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(resp.Result, &sn); err != nil {
		t.Fatalf("decode session/new: %v", err)
	}
	if sn.SessionID != "sess-fake" {
		t.Fatalf("sessionId = %q, want sess-fake", sn.SessionID)
	}

	// Graceful stop: stdin EOF must terminate the helper without a kill.
	start := time.Now()
	if err := svc.Stop("ws-1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if d := time.Since(start); d > defaultShutdown {
		t.Fatalf("Stop took %s; graceful EOF shutdown was expected", d)
	}
	if svc.Running("ws-1") {
		t.Fatal("sidecar still registered after Stop")
	}
	if err := svc.Stop("ws-1"); err == nil {
		t.Fatal("double Stop succeeded")
	}
}

func TestWorkspaceService_injectsEnvironmentOverrides(t *testing.T) {
	t.Setenv("DESKTOP_TEST_OVERRIDE", "parent-value")
	t.Setenv("DESKTOP_TEST_INHERIT", "inherited-value")
	envPath := filepath.Join(t.TempDir(), "environment.json")
	t.Setenv("GO_WANT_ENV_FILE", envPath)
	svc := NewWorkspaceService(nil)
	startFake(t, svc)
	t.Cleanup(svc.StopAll)
	svc.SetEnvironmentResolver(func() (map[string]string, error) {
		return map[string]string{"DESKTOP_TEST_OVERRIDE": "child-value"}, nil
	})
	if err := svc.Start(context.Background(), "ws-env", t.TempDir(), fakeSidecarBin(t)); err != nil {
		t.Fatalf("Start: %v", err)
	}
	data, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	var env []string
	if err := json.Unmarshal(data, &env); err != nil {
		t.Fatal(err)
	}
	var overrides int
	for _, entry := range env {
		switch entry {
		case "DESKTOP_TEST_OVERRIDE=child-value":
			overrides++
		case "DESKTOP_TEST_OVERRIDE=parent-value":
			t.Fatal("sidecar retained the overridden parent environment entry")
		}
	}
	if overrides != 1 {
		t.Fatalf("override entries = %d, want 1", overrides)
	}
	if !strings.Contains(strings.Join(env, "\n"), "DESKTOP_TEST_INHERIT=inherited-value") {
		t.Fatal("sidecar did not inherit the parent environment")
	}
}

func TestWorkspaceService_environmentResolverFailureAllowsRetry(t *testing.T) {
	svc := NewWorkspaceService(nil)
	startFake(t, svc)
	t.Cleanup(svc.StopAll)
	resolve := true
	svc.SetEnvironmentResolver(func() (map[string]string, error) {
		if resolve {
			return nil, os.ErrPermission
		}
		return nil, nil
	})
	dir := t.TempDir()
	if err := svc.Start(context.Background(), "ws-env-error", dir, fakeSidecarBin(t)); err == nil {
		t.Fatal("Start succeeded with a failing environment resolver")
	}
	resolve = false
	if err := svc.Start(context.Background(), "ws-env-error", dir, fakeSidecarBin(t)); err != nil {
		t.Fatalf("Start after resolver failure: %v", err)
	}
}

func TestWorkspaceService_notificationSink(t *testing.T) {
	// Notifications from the sidecar must reach the sink with the
	// workspace ID attached (the spike's stand-in for scoped Wails events).
	done := make(chan string, 1)
	svc := NewWorkspaceService(func(workspaceID string, msg jsonrpc.Message) {
		if msg.Method == "yaah/test-notify" {
			select {
			case done <- workspaceID:
			default:
			}
		}
	})
	startFake(t, svc)
	t.Cleanup(svc.StopAll)

	ctx := context.Background()
	if err := svc.Start(ctx, "ws-n", t.TempDir(), fakeSidecarBin(t)); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := svc.Notify("ws-n", "yaah/push", nil); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	select {
	case id := <-done:
		if id != "ws-n" {
			t.Fatalf("sink got workspace %q, want ws-n", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("notification never reached the sink")
	}
}

// TestWorkspaceService_realSidecar drives a real `yaah acp serve` binary
// through initialize and a stdin-EOF shutdown. Skipped unless YAAH_BIN
// points at a built binary; it stays on the initialize surface, so no
// session row is created in the user's state.db.
func TestWorkspaceService_realSidecar(t *testing.T) {
	bin := os.Getenv("YAAH_BIN")
	if bin == "" {
		t.Skip("YAAH_BIN not set; skipping real-sidecar integration")
	}
	svc := NewWorkspaceService(nil)
	t.Cleanup(svc.StopAll)

	ctx := context.Background()
	if err := svc.Start(ctx, "real-1", t.TempDir(), bin); err != nil {
		t.Fatalf("Start against real yaah: %v", err)
	}
	if err := svc.Stop("real-1"); err != nil {
		t.Fatalf("Stop against real yaah: %v", err)
	}
}

// TestWorkspaceService_callOnMissingWorkspace pins the error shape for
// calls and notifies against an unknown workspace.
func TestWorkspaceService_callOnMissingWorkspace(t *testing.T) {
	svc := NewWorkspaceService(nil)
	if _, err := svc.Call(context.Background(), "nope", "session/new", nil); err == nil {
		t.Fatal("Call on missing workspace succeeded")
	}
	if err := svc.Notify("nope", "session/cancel", nil); err == nil {
		t.Fatal("Notify on missing workspace succeeded")
	}
	if err := svc.Stop("nope"); err == nil {
		t.Fatal("Stop on missing workspace succeeded")
	}
}

// Compile-time proof that the desktop module shares the ACP wire types
// across the module boundary (the spike's core architectural claim):
// ProtocolVersion and the jsonrpc framing live in the root module's
// internal packages and are imported here.
func TestCrossModuleWireTypes(t *testing.T) {
	if wire.ProtocolVersion != 1 {
		t.Fatalf("wire.ProtocolVersion = %d, want 1", wire.ProtocolVersion)
	}
	if jsonrpc.Version != "2.0" {
		t.Fatalf("jsonrpc.Version = %q, want 2.0", jsonrpc.Version)
	}
}

// startMode starts a workspace whose helper behaves per mode: "hang"
// ignores stdin EOF (Stop must fall back to the kill), "die" exits
// mid-call (the pending call must be failed), "race" answers then exits
// (response and EOF collide on the read loop).
func startMode(t *testing.T, mode, workspaceID string) *WorkspaceService {
	t.Helper()
	t.Setenv("GO_WANT_SIDECAR_HELPER", "1")
	t.Setenv("GO_WANT_SIDECAR_MODE", mode)
	svc := NewWorkspaceService(nil)
	svc.setSpawnArgs(helperArgs(t))
	t.Cleanup(svc.StopAll)
	if err := svc.Start(context.Background(), workspaceID, t.TempDir(), fakeSidecarBin(t)); err != nil {
		t.Fatalf("Start (mode %s): %v", mode, err)
	}
	return svc
}

func TestWorkspaceService_stopKillsHungSidecar(t *testing.T) {
	svc := startMode(t, "hang", "ws-hang")
	svc.setShutdown(250 * time.Millisecond)
	if !svc.Running("ws-hang") {
		t.Fatal("sidecar not running before Stop")
	}
	err := svc.Stop("ws-hang")
	if err == nil {
		t.Fatal("Stop on a hung sidecar succeeded; want kill-fallback error")
	}
	if !strings.Contains(err.Error(), "killed") {
		t.Fatalf("Stop error = %v, want kill-fallback error", err)
	}
	if svc.Running("ws-hang") {
		t.Fatal("sidecar still registered after kill")
	}
}

func TestWorkspaceService_streamDeathFailsPendingCall(t *testing.T) {
	svc := startMode(t, "die", "ws-die")
	ctx, cancel := context.WithTimeout(context.Background(), handshakeTimeout)
	defer cancel()
	_, err := svc.Call(ctx, "ws-die", "yaah/die", nil)
	if err == nil {
		t.Fatal("call across a dying stream succeeded")
	}
	if !strings.Contains(err.Error(), "stream ended") {
		t.Fatalf("call error = %v, want stream-ended failure from failPending", err)
	}
	// The dead sidecar must not report running; waitDone closes just
	// after failPending, so poll rather than assert instantly.
	deadline := time.Now().Add(5 * time.Second)
	for svc.Running("ws-die") {
		if time.Now().After(deadline) {
			t.Fatal("Running reports true for a dead sidecar")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestWorkspaceService_restartAfterDeath(t *testing.T) {
	// A crashed sidecar leaves a stale map entry; Start under the same
	// workspace ID must reap it instead of wedging the workspace.
	svc := startMode(t, "die", "ws-restart")

	// Kill it mid-call and wait for the death to be observed.
	ctx, cancel := context.WithTimeout(context.Background(), handshakeTimeout)
	defer cancel()
	_, err := svc.Call(ctx, "ws-restart", "yaah/die", nil)
	if err == nil {
		t.Fatal("die call succeeded")
	}
	deadline := time.Now().Add(5 * time.Second)
	for svc.Running("ws-restart") {
		if time.Now().After(deadline) {
			t.Fatal("sidecar never died")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Restart under the same ID: the stale entry is reaped, the fresh
	// sidecar handshakes, and a clean Stop finishes.
	if err := svc.Start(context.Background(), "ws-restart", t.TempDir(), fakeSidecarBin(t)); err != nil {
		t.Fatalf("restart after death: %v", err)
	}
	if !svc.Running("ws-restart") {
		t.Fatal("restarted sidecar not running")
	}
	if err := svc.Stop("ws-restart"); err != nil {
		t.Fatalf("Stop after restart: %v", err)
	}
}

func TestWorkspaceService_responseThenEOFRace(t *testing.T) {
	// Regression: a response delivered immediately before EOF used to
	// deadlock failPending against the pending-call channel while
	// holding pendingMu, wedging Stop forever. With the non-blocking
	// send the call completes, the stream teardown proceeds, and Stop
	// finishes cleanly.
	svc := startMode(t, "race", "ws-race")
	ctx, cancel := context.WithTimeout(context.Background(), handshakeTimeout)
	defer cancel()
	resp, err := svc.Call(ctx, "ws-race", "yaah/race", nil)
	if err != nil {
		t.Fatalf("raced call: %v", err)
	}
	var payload struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(resp.Result, &payload); err != nil {
		t.Fatalf("decode raced response: %v", err)
	}
	if !payload.OK {
		t.Fatal("raced call lost its response")
	}
	if err := svc.Stop("ws-race"); err != nil {
		t.Fatalf("Stop after response/EOF race: %v", err)
	}
}
