package worldinfo

import (
	"testing"

	"github.com/goatherdai/yaah/internal/config"
)

func TestDeriveRemoteWorldStatus(t *testing.T) {
	cfg := &config.Config{
		Workspace: config.WorkspaceConfig{
			Backend: config.BackendRemote,
			Root:    "/workspace",
			Yate: config.YateWorkspaceConfig{
				Address:     "127.0.0.1:19249",
				Image:       "docker.io/library/yaah-workspace:latest",
				ImageDigest: "sha256:" + strings64(),
			},
		},
	}
	s := Derive(cfg, "", true)
	if s.Backend != config.BackendRemote || !s.Isolated || s.Root != "/workspace" {
		t.Fatalf("remote world status = %+v", s)
	}
	if s.Image != "docker.io/library/yaah-workspace:latest" {
		t.Fatalf("remote Image = %q", s.Image)
	}
	if s.EnforcementEvidence != "ContainContained" {
		t.Fatalf("EnforcementEvidence = %q, want ContainContained", s.EnforcementEvidence)
	}
	// Local default Status stays zero-compatible (EnforcementEvidence empty).
	local := Derive(&config.Config{}, "", false)
	if local.EnforcementEvidence != "" {
		t.Fatalf("local default EnforcementEvidence = %q, want empty", local.EnforcementEvidence)
	}
}

func strings64() string { return "abababababababababababababababababababababababababababababababab" }
