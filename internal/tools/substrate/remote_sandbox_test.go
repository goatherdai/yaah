package substrate

import (
	"context"
	"errors"
	"net"
	"runtime"
	"strings"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/permissionplan"
	yateserver "github.com/goatherdai/yate/server"
)

var remoteTestImageDigest = "sha256:" + strings.Repeat("cd", 32)

func startFakeYate(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gs := yateserver.NewGRPCServer(yateserver.NewService(yateserver.NewFakeDriver(remoteTestImageDigest)))
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(func() { gs.Stop(); _ = lis.Close() })
	return lis.Addr().String()
}

func remoteTestWorkspace(addr string) config.WorkspaceConfig {
	return config.WorkspaceConfig{
		Backend: config.BackendRemote,
		Root:    "/workspace",
		Yate: config.YateWorkspaceConfig{
			Address:          addr,
			InsecureLoopback: true,
			Image:            "docker.io/library/yaah-workspace:latest",
			ImageDigest:      remoteTestImageDigest,
			Timeout:          "10m",
		},
	}
}

// TestOpenRemoteWorkspaceSandbox mirrors TestOpenContainerdWorkspaceSandbox:
// raw containerd refuses off-Linux while the remote opener is platform-neutral
// and produces an unprovisioned sandbox on macOS/Windows/Linux.
func TestOpenRemoteWorkspaceSandbox(t *testing.T) {
	w := remoteTestWorkspace("127.0.0.1:19249")
	sb, err := OpenRemoteWorkspaceSandbox(w)
	if err != nil {
		t.Fatalf("OpenRemoteWorkspaceSandbox on host OS: %v", err)
	}
	if sb.Backend() != config.BackendRemote {
		t.Fatalf("Backend() = %q, want %q", sb.Backend(), config.BackendRemote)
	}
	caps := sb.Capabilities()
	if caps.Containment != kerneltrace.ContainContained || !caps.Isolated {
		t.Fatalf("remote capabilities claim wrong containment: %+v", caps)
	}
	// Unprovisioned per Sandbox contract: Create is explicit.
	if _, err := sb.ReadFile(t.Context(), "/workspace/x"); err == nil {
		t.Fatal("ReadFile before Create unexpectedly succeeded")
	}
	// Raw containerd remains refused off-Linux (checked on the OS where run).
	if _, err := OpenContainerdWorkspaceSandbox(config.WorkspaceConfig{
		Backend:    config.BackendContainerd,
		Root:       "/workspace",
		Containerd: config.ContainerdWorkspaceConfig{Image: "img"},
	}); runtimeIsNotLinux() && err == nil {
		t.Fatal("raw containerd opener accepted off-Linux")
	}
}

func runtimeIsNotLinux() bool { return runtime.GOOS != "linux" }

func TestRemoteSandboxContractAgainstFakeYate(t *testing.T) {
	addr := startFakeYate(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	sb, err := OpenRemoteWorkspaceSandbox(remoteTestWorkspace(addr))
	if err != nil {
		t.Fatal(err)
	}
	if err := sb.Create(ctx, goatherdsandbox.SandboxSpec{Workdir: "/workspace"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = sb.Destroy(context.Background()) })

	if err := sb.WriteFile(ctx, "/workspace/src/hello.txt", []byte("remote body"), 0o640); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	got, err := sb.ReadFile(ctx, "/workspace/src/hello.txt")
	if err != nil || string(got) != "remote body" {
		t.Fatalf("ReadFile = %q, %v", got, err)
	}

	// Exec non-zero exit returns ExitCode, nil error (kernel Sandbox contract).
	res, err := sb.Exec(ctx, goatherdsandbox.ExecRequest{Command: "sh", Args: []string{"-c", "exit 9"}})
	if err != nil || res.ExitCode != 9 {
		t.Fatalf("Exec exit 9 = (%+v, %v)", res, err)
	}

	// Wrong image digest attestation fails Open at startup.
	badW := remoteTestWorkspace(addr)
	badW.Yate.ImageDigest = "sha256:" + strings.Repeat("ff", 32)
	badSB, err := OpenRemoteWorkspaceSandbox(badW)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = badSB.Destroy(context.Background()) }()
	if err := badSB.Create(ctx, goatherdsandbox.SandboxSpec{}); err == nil {
		t.Fatal("Create accepted a mismatched image digest attestation")
	}

	// Apply is explicitly unsupported before retained WorldLane.
	wsState, err := sb.Capture(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := sb.Apply(ctx, wsState); !errors.Is(err, goatherdsandbox.ErrUnsupported) {
		t.Fatalf("Apply err = %v, want ErrUnsupported", err)
	}
}

func TestCompileRemoteGrant(t *testing.T) {
	const ttl = 5 * time.Minute
	cases := []struct {
		name    string
		auth    permissionplan.Authority
		wantErr string
	}{
		{"whole workspace readwrite", permissionplan.Authority{
			Writes:      []permissionplan.WriteClause{{Root: "", Access: permissionplan.AccessReadWrite}},
			Network:     permissionplan.NetworkDenyAll,
			Containment: permissionplan.ContainmentJail,
		}, ""},
		{"subdir writes only", permissionplan.Authority{
			Writes: []permissionplan.WriteClause{
				{Root: "src", Access: permissionplan.AccessReadWrite},
				{Root: "docs", Access: permissionplan.AccessReadOnly},
			},
			Network: permissionplan.NetworkBroker, NetworkHosts: []string{"proxy.example.com"},
			Containment: permissionplan.ContainmentJail,
		}, ""},
		{"advisory refused", permissionplan.Authority{
			Writes:      []permissionplan.WriteClause{{Root: "src", Access: permissionplan.AccessReadWrite}},
			Containment: permissionplan.ContainmentAdvisory,
		}, "advisory"},
		{"unset access refused", permissionplan.Authority{
			Writes: []permissionplan.WriteClause{{Root: "src", Access: permissionplan.AccessUnset}},
		}, "access"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompileRemoteGrant("/workspace", tc.auth, remoteTestImageDigest, ttl, []string{"**/.yaah/**"})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("CompileRemoteGrant err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("CompileRemoteGrant: %v", err)
			}
		})
	}

	g, err := CompileRemoteGrant("/workspace", permissionplan.Authority{
		Writes:      []permissionplan.WriteClause{{Root: "", Access: permissionplan.AccessReadWrite}},
		Network:     permissionplan.NetworkDenyAll,
		Containment: permissionplan.ContainmentJail,
	}, remoteTestImageDigest, ttl, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.WritableRoots) != 1 || g.WritableRoots[0] != "/workspace" {
		t.Fatalf("whole-workspace grant writable roots = %v", g.WritableRoots)
	}
	sub, err := CompileRemoteGrant("/workspace", permissionplan.Authority{
		Writes: []permissionplan.WriteClause{
			{Root: "src", Access: permissionplan.AccessReadWrite},
			{Root: "docs", Access: permissionplan.AccessReadOnly},
		},
		Network:     permissionplan.NetworkDenyAll,
		Containment: permissionplan.ContainmentJail,
	}, remoteTestImageDigest, ttl, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(sub.WritableRoots) != 1 || sub.WritableRoots[0] != "/workspace/src" {
		t.Fatalf("subdir writable roots = %v", sub.WritableRoots)
	}
}
