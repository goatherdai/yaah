package services

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/acp"
	"github.com/goatherdai/yaah/internal/jsonrpc"
)

// helperArgs is the argument vector that re-executes this test binary as a
// scripted ACP sidecar: it answers initialize and session/new, drops
// notifications, and exits cleanly when stdin reaches EOF — the same
// lifecycle contract as `yaah acp serve`.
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
			// stdin EOF is the shutdown signal; exit cleanly.
			return
		}
		switch msg.Method {
		case "initialize":
			result, _ := json.Marshal(acp.InitializeResult{
				ProtocolVersion: acp.ProtocolVersion,
				AgentInfo: acp.ImplementationInfo{
					Name:    "yaah",
					Version: "test",
				},
			})
			_ = writer.WriteMessage(jsonrpc.Message{JSONRPC: jsonrpc.Version, ID: msg.ID, Result: result})
		case "session/new":
			result, _ := json.Marshal(map[string]any{"sessionId": "sess-fake"})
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
	params, err := json.Marshal(acp.SessionNewParams{Cwd: dir})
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
	if d := time.Since(start); d > shutdownTimeout {
		t.Fatalf("Stop took %s; graceful EOF shutdown was expected", d)
	}
	if svc.Running("ws-1") {
		t.Fatal("sidecar still registered after Stop")
	}
	if err := svc.Stop("ws-1"); err == nil {
		t.Fatal("double Stop succeeded")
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
	if acp.ProtocolVersion != 1 {
		t.Fatalf("acp.ProtocolVersion = %d, want 1", acp.ProtocolVersion)
	}
	if jsonrpc.Version != "2.0" {
		t.Fatalf("jsonrpc.Version = %q, want 2.0", jsonrpc.Version)
	}
}

// Keep exec referenced even if platform files change shape.
var _ = exec.Command
