package doctor

import (
	"net"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
	yateserver "github.com/goatherdai/yate/server"
)

func TestCheckWorkspaceRemoteYate(t *testing.T) {
	digest := "sha256:" + strings.Repeat("cd", 32)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gs := yateserver.NewGRPCServer(yateserver.NewService(yateserver.NewFakeDriver(digest)))
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(func() { gs.Stop(); _ = lis.Close() })

	baseCfg := func() *config.Config {
		return &config.Config{Workspace: config.WorkspaceConfig{
			Backend: config.BackendRemote,
			Root:    "/workspace",
			Yate: config.YateWorkspaceConfig{
				Address:          lis.Addr().String(),
				InsecureLoopback: true,
				Image:            "docker.io/library/yaah-workspace:latest",
				ImageDigest:      digest,
				Timeout:          "10m",
			},
		}}
	}

	t.Run("ok", func(t *testing.T) {
		c := CheckWorkspace(baseCfg(), nil)
		if c.Status != "OK" || !strings.Contains(c.Detail, "ContainContained") {
			t.Fatalf("CheckWorkspace = %+v, want OK with ContainContained", c)
		}
	})
	t.Run("image digest mismatch fails", func(t *testing.T) {
		cfg := baseCfg()
		cfg.Workspace.Yate.ImageDigest = "sha256:" + strings.Repeat("ff", 32)
		c := CheckWorkspace(cfg, nil)
		if c.Status != "FAIL" {
			t.Fatalf("CheckWorkspace on wrong digest = %+v, want FAIL", c)
		}
	})
	t.Run("unreachable endpoint fails", func(t *testing.T) {
		closed, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := closed.Addr().String()
		_ = closed.Close()
		cfg := baseCfg()
		cfg.Workspace.Yate.Address = addr
		c := CheckWorkspace(cfg, nil)
		if c.Status != "FAIL" {
			t.Fatalf("CheckWorkspace on closed port = %+v, want FAIL", c)
		}
	})
	t.Run("config errors reported without dialing", func(t *testing.T) {
		cfg := baseCfg()
		cfg.Workspace.Yate.Address = "0.0.0.0:9999"
		c := CheckWorkspace(cfg, nil)
		if c.Status != "FAIL" || !strings.Contains(c.Detail, "loopback") {
			t.Fatalf("CheckWorkspace config error = %+v", c)
		}
	})
}
