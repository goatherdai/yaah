package config

import (
	"strings"
	"testing"
)

var testYateDigest = "sha256:" + strings.Repeat("ab", 32)

func validRemoteWorkspace() WorkspaceConfig {
	return WorkspaceConfig{
		Backend: BackendRemote,
		Root:    "/workspace",
		Yate: YateWorkspaceConfig{
			Address:          "127.0.0.1:19249",
			InsecureLoopback: true,
			Image:            "docker.io/library/yaah-workspace:latest",
			ImageDigest:      testYateDigest,
			Timeout:          "10m",
		},
	}
}

func TestRemoteWorkspaceAllowedOffLinuxAndRawContainerdRefused(t *testing.T) {
	w := validRemoteWorkspace()
	for _, goos := range []string{"darwin", "linux", "windows"} {
		if errs := validateWorkspace(&w, goos); len(errs) != 0 {
			t.Errorf("remote workspace rejected on %s: %v", goos, errs)
		}
		// Raw containerd stays Linux-only.
		raw := WorkspaceConfig{
			Backend: BackendContainerd,
			Root:    "/workspace",
			Containerd: ContainerdWorkspaceConfig{
				Image:   "docker.io/library/yaah-workspace:latest",
				FIFODir: "/tmp/yate-fifo-test",
			},
		}
		errs := validateWorkspace(&raw, goos)
		if goos != "linux" && len(errs) == 0 {
			t.Errorf("raw containerd accepted on %s", goos)
		}
	}
}

func TestRemoteWorkspaceAliasAndEnvSubstitution(t *testing.T) {
	t.Setenv("YATE_TEST_ADDR", "127.0.0.1:19250")
	w := validRemoteWorkspace()
	w.Backend = "yate"
	w.Yate.Address = "${YATE_TEST_ADDR}"
	w.Yate.Timeout = ""
	normalizeWorkspace(&w)
	if w.Backend != BackendRemote {
		t.Fatalf("alias yate normalized to %q, want %q", w.Backend, BackendRemote)
	}
	if w.Yate.Address != "127.0.0.1:19250" || w.Yate.Timeout != "10m" {
		t.Fatalf("normalizeWorkspace produced address=%q timeout=%q", w.Yate.Address, w.Yate.Timeout)
	}
	if errs := validateWorkspace(&w, "darwin"); len(errs) != 0 {
		t.Fatalf("validateWorkspace after normalize: %v", errs)
	}
}

func TestValidateRemoteWorkspaceRejections(t *testing.T) {
	cases := []struct {
		name    string
		edit    func(*WorkspaceConfig)
		wantSub string
	}{
		{"non-loopback tcp", func(w *WorkspaceConfig) { w.Yate.Address = "0.0.0.0:9248" }, "loopback"},
		{"missing address", func(w *WorkspaceConfig) { w.Yate.Address = ""; w.Yate.UnixSocket = "" }, "address"},
		{"both address and socket", func(w *WorkspaceConfig) { w.Yate.UnixSocket = "/tmp/y.sock" }, "not both"},
		{"relative unix socket", func(w *WorkspaceConfig) { w.Yate = YateWorkspaceConfig{UnixSocket: "rel.sock"} }, "absolute"},
		{"no auth and not insecure", func(w *WorkspaceConfig) { w.Yate.InsecureLoopback = false }, "mTLS"},
		{"partial mtls certs", func(w *WorkspaceConfig) { w.Yate.CACert = "/tmp/ca.pem" }, "must all be set together"},
		{"full mtls ok", func(w *WorkspaceConfig) {
			w.Yate.InsecureLoopback = false
			w.Yate.CACert, w.Yate.Cert, w.Yate.Key = "/tmp/ca.pem", "/tmp/c.pem", "/tmp/k.pem"
		}, ""},
		{"unpinned image digest", func(w *WorkspaceConfig) { w.Yate.ImageDigest = "latest" }, "sha256"},
		{"missing image digest", func(w *WorkspaceConfig) { w.Yate.ImageDigest = "" }, "sha256"},
		{"uppercase digest", func(w *WorkspaceConfig) { w.Yate.ImageDigest = "sha256:" + strings.Repeat("AB", 32) }, "sha256"},
		{"bad timeout", func(w *WorkspaceConfig) { w.Yate.Timeout = "never" }, "timeout"},
		{"excessive timeout", func(w *WorkspaceConfig) { w.Yate.Timeout = "25h" }, "timeout"},
		{"root slash", func(w *WorkspaceConfig) { w.Root = "/" }, "whole container"},
		{"relative root", func(w *WorkspaceConfig) { w.Root = "rel" }, "absolute"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := validRemoteWorkspace()
			tc.edit(&w)
			errs := validateWorkspace(&w, "darwin")
			joined := strings.Join(errs, "; ")
			if tc.wantSub == "" {
				if len(errs) != 0 {
					t.Fatalf("expected valid remote config, got: %s", joined)
				}
				return
			}
			if !strings.Contains(joined, tc.wantSub) {
				t.Fatalf("errors %q do not mention %q", joined, tc.wantSub)
			}
		})
	}
}
