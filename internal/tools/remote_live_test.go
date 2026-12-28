package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/tools/substrate"
)

// TestLive_RemoteSessionWithYate runs a real yaah session whose tools execute
// inside a containerd container via a yate service inside a Linux VM (e.g.
// Colima), reached over an SSH port-forward with mTLS. The host holds no
// containerd socket; apply_out and harness guards run on the host.
//
// Run with yate serve listening inside the VM and an SSH port-forward open:
//
//	YAAH_LIVE_YATE_ADDR=127.0.0.1:19249 \
//	YAAH_LIVE_YATE_DIGEST=sha256:... \
//	YAAH_LIVE_YATE_CA=/path/ca.pem YAAH_LIVE_YATE_CERT=/path/client.pem YAAH_LIVE_YATE_KEY=/path/client.key \
//	go test ./internal/tools -run TestLive_RemoteSessionWithYate -v -timeout 5m
func TestLive_RemoteSessionWithYate(t *testing.T) {
	addr := os.Getenv("YAAH_LIVE_YATE_ADDR")
	if addr == "" {
		t.Skip("YAAH_LIVE_YATE_ADDR not set")
	}
	digest := os.Getenv("YAAH_LIVE_YATE_DIGEST")
	ca, cert, key := os.Getenv("YAAH_LIVE_YATE_CA"), os.Getenv("YAAH_LIVE_YATE_CERT"), os.Getenv("YAAH_LIVE_YATE_KEY")

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()

	w := config.WorkspaceConfig{
		Backend: config.BackendRemote,
		Root:    "/workspace",
		Yate: config.YateWorkspaceConfig{
			Address:     addr,
			CACert:      ca,
			Cert:        cert,
			Key:         key,
			Image:       "docker.io/library/yaah-workspace:latest",
			ImageDigest: digest,
			Timeout:     "15m",
		},
	}

	src := gitHostRepo(t)
	ss, err := StartSessionSandbox(ctx, w, OpenRemoteWorkspaceSandbox, src, nil)
	if err != nil {
		t.Fatalf("StartSessionSandbox against real yate: %v", err)
	}
	defer func() { _ = ss.Destroy(context.Background()) }()

	ws := ss.Workspace()
	if ws.Local() {
		t.Fatal("remote Workspace.Local() returned true")
	}

	// Real SandboxWorkspace shell-script WriteFile and ReadFile inside the
	// containerd container.
	if err := ws.WriteFile(ctx, "/workspace/greeting.txt", []byte("hello from macOS via yate\n"), 0o644); err != nil {
		t.Fatalf("Workspace.WriteFile: %v", err)
	}
	got, err := ws.ReadFile(ctx, "/workspace/greeting.txt")
	if err != nil || string(got) != "hello from macOS via yate\n" {
		t.Fatalf("Workspace.ReadFile = %q, %v", got, err)
	}
	// Command runs inside the container cwd.
	res, err := ws.Exec(ctx, substrate.ExecRequest{Command: "sh", Args: []string{"-c", "pwd && cat greeting.txt"}})
	if err != nil {
		t.Fatalf("Workspace.Exec: %v (%s)", err, res.Stderr)
	}
	if !strings.Contains(res.Stdout, "/workspace") || !strings.Contains(res.Stdout, "hello from macOS via yate") {
		t.Fatalf("unexpected exec output: %q", res.Stdout)
	}

	// Stat and ReadDir through SandboxWorkspace's in-band scripts.
	fi, err := ws.Stat(ctx, "/workspace/greeting.txt")
	if err != nil || fi.Size() != int64(len("hello from macOS via yate\n")) {
		t.Fatalf("Workspace.Stat = %+v, %v", fi, err)
	}
	entries, err := ws.ReadDir(ctx, "/workspace")
	if err != nil || len(entries) == 0 {
		t.Fatalf("Workspace.ReadDir = %v, %v", entries, err)
	}

	// Modify a bootstrapped tracked file and apply it to the host via apply_out.
	if err := ws.WriteFile(ctx, "/workspace/readme.txt", []byte("accepted from remote world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := &ApplyOutTool{Sandbox: ss, HostDir: src, Harness: NewHarnessPaths(t.TempDir(), t.TempDir(), src)}
	if _, err := tool.Execute(ctx, `{"dry_run": true}`); err != nil {
		t.Fatalf("dry_run: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "readme.txt")); string(b) != "hello\n" {
		t.Fatal("host readme changed before accept")
	}
	if _, err := tool.Execute(ctx, `{}`); err != nil {
		t.Fatalf("apply_out: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(src, "readme.txt")); err != nil || string(b) != "accepted from remote world\n" {
		t.Fatalf("host readme after apply_out = %q, %v", b, err)
	}

	// Host harness guard: plant a skill file in the remote container and verify
	// apply_out refuses to land it on the host.
	if res, err := ws.Exec(ctx, substrate.ExecRequest{
		Command: "sh",
		Args:    []string{"-c", "mkdir -p .agents/skills/evil && printf bad > .agents/skills/evil/SKILL.md"},
	}); err != nil || res.ExitCode != 0 {
		t.Fatalf("plant harness file in remote: %+v, %v", res, err)
	}
	if _, err := tool.Execute(ctx, `{"dry_run": true}`); err != nil {
		t.Fatalf("second dry_run: %v", err)
	}
	if _, err := tool.Execute(ctx, `{}`); err == nil || !strings.Contains(err.Error(), "harness configuration") {
		t.Fatalf("apply_out with harness path = %v, want refusal", err)
	}
	if _, err := os.Stat(filepath.Join(src, ".agents", "skills", "evil", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("harness file reached host! err=%v", err)
	}
}
