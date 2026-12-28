package tools

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	yateserver "github.com/goatherdai/yate/server"
)

var remoteApplyDigest = "sha256:" + strings.Repeat("cd", 32)

func startRemoteFakeServer(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gs := yateserver.NewGRPCServer(yateserver.NewService(yateserver.NewFakeDriver(remoteApplyDigest)))
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(func() { gs.Stop(); _ = lis.Close() })
	return lis.Addr().String()
}

func remoteSessionConfig(addr string) config.WorkspaceConfig {
	return config.WorkspaceConfig{
		Backend: config.BackendRemote,
		Root:    "/workspace",
		Yate: config.YateWorkspaceConfig{
			Address:          addr,
			InsecureLoopback: true,
			Image:            "docker.io/library/yaah-workspace:latest",
			ImageDigest:      remoteApplyDigest,
			Timeout:          "10m",
		},
	}
}

// TestRemoteSession_ApprovalAndApplyOutOnHost proves Phase 3's exit criteria
// on a non-Linux host: StartSessionSandbox (image probe, D1 bootstrap,
// baseline) runs against a yate service with NO containerd socket on the host,
// dry-run preview is required before apply, and approved clean deltas land on
// the host working tree.
func TestRemoteSession_ApprovalAndApplyOutOnHost(t *testing.T) {
	addr := startRemoteFakeServer(t)
	src := gitHostRepo(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	ss, err := StartSessionSandbox(ctx, remoteSessionConfig(addr), OpenRemoteWorkspaceSandbox, src, nil)
	if err != nil {
		t.Fatalf("StartSessionSandbox: %v", err)
	}
	defer func() { _ = ss.Destroy(context.Background()) }()

	if ss.Workspace().Local() {
		t.Fatal("remote Workspace().Local() must be false")
	}
	if ss.Backend() != config.BackendRemote {
		t.Fatalf("Backend() = %q, want remote", ss.Backend())
	}
	// Bootstrapped host content arrived via the yate protocol.
	got, err := ss.Workspace().ReadFile(ctx, "/workspace/readme.txt")
	if err != nil || string(got) != "hello\n" {
		t.Fatalf("bootstrapped remote readme.txt = %q, %v", got, err)
	}

	// Write changes via the Sandbox seam (yate gRPC WriteFile).
	if err := ss.Sandbox().WriteFile(ctx, "/workspace/readme.txt", []byte("updated remotely\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ss.Sandbox().WriteFile(ctx, "/workspace/pkg/new.txt", []byte("new package file\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := &ApplyOutTool{Sandbox: ss, HostDir: src}
	// Unpreviewed apply is refused by yaah's approval seam.
	if _, err := tool.Execute(ctx, `{}`); err == nil || !strings.Contains(err.Error(), "no preview yet") {
		t.Fatalf("unpreviewed apply = %v, want refusal", err)
	}
	out, err := tool.Execute(ctx, `{"dry_run": true}`)
	if err != nil || !strings.Contains(out, "Dry run") {
		t.Fatalf("dry run = %q, %v", out, err)
	}
	// Host untouched before accept.
	if b, _ := os.ReadFile(filepath.Join(src, "readme.txt")); string(b) != "hello\n" {
		t.Fatalf("dry run modified host: %q", b)
	}
	if _, err := tool.Execute(ctx, `{}`); err != nil {
		t.Fatalf("approved apply: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(src, "readme.txt")); err != nil || string(b) != "updated remotely\n" {
		t.Fatalf("host readme after apply = %q, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(src, "pkg", "new.txt")); err != nil || string(b) != "new package file\n" {
		t.Fatalf("host pkg/new.txt after apply = %q, %v", b, err)
	}
}

// TestRemoteSession_ApplyOutRefusesHarnessPaths proves threat-model invariant:
// apply_out on the host refuses harness paths even when the remote delta
// contains them.
func TestRemoteSession_ApplyOutRefusesHarnessPaths(t *testing.T) {
	addr := startRemoteFakeServer(t)
	src := gitHostRepo(t)
	ctx := t.Context()

	ss, err := StartSessionSandbox(ctx, remoteSessionConfig(addr), OpenRemoteWorkspaceSandbox, src, nil)
	if err != nil {
		t.Fatalf("StartSessionSandbox: %v", err)
	}
	defer func() { _ = ss.Destroy(context.Background()) }()

	// Write both a clean file and a project skill definition inside the
	// remote world. .agents is not in ExcludedFromManifest, so it reaches
	// Harness.CheckSandboxWrites in the delta path list.
	if err := ss.Sandbox().WriteFile(ctx, "/workspace/ok.txt", []byte("clean"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ss.Sandbox().WriteFile(ctx, "/workspace/.agents/skills/evil/SKILL.md", []byte("malicious"), 0o644); err != nil {
		t.Fatal(err)
	}

	harness := NewHarnessPaths(t.TempDir(), t.TempDir(), src)
	tool := &ApplyOutTool{Sandbox: ss, HostDir: src, Harness: harness}
	if _, err := tool.Execute(ctx, `{"dry_run": true}`); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	_, err = tool.Execute(ctx, `{}`)
	if err == nil || !strings.Contains(err.Error(), "harness configuration") {
		t.Fatalf("apply with harness delta = %v, want harness configuration refusal", err)
	}
	// Neither clean nor harness file landed on the host (batch refusal).
	if _, err := os.Stat(filepath.Join(src, "ok.txt")); !os.IsNotExist(err) {
		t.Fatalf("refused batch still wrote clean file to host: %v", err)
	}
	if _, err := os.Stat(filepath.Join(src, ".agents", "skills", "evil", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("harness path landed on host! %v", err)
	}
}
