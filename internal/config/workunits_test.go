package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkUnitsDefaults(t *testing.T) {
	cfg := defaultConfig()
	if cfg.Agent.Default.WorkUnits.Root != DefaultWorkUnitsRoot {
		t.Errorf("WorkUnits.Root = %q, want %q", cfg.Agent.Default.WorkUnits.Root, DefaultWorkUnitsRoot)
	}
	if cfg.Agent.Default.WorkUnits.Enabled {
		t.Error("WorkUnits.Enabled should be off by default")
	}
}

func TestLoadWorkUnits(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	content := `
agents:
  default:
    work_units:
      enabled: false
      root: "~/work-unit-roots"
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	want := filepath.Join(home, "work-unit-roots")
	if cfg.Agent.Default.WorkUnits.Root != want {
		t.Errorf("WorkUnits.Root = %q, want %q", cfg.Agent.Default.WorkUnits.Root, want)
	}

	// An unset root still normalizes to the built-in default.
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte("agents:\n  default:\n    work_units:\n      enabled: false\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Agent.Default.WorkUnits.Root != DefaultWorkUnitsRoot {
		t.Errorf("WorkUnits.Root = %q, want %q", cfg.Agent.Default.WorkUnits.Root, DefaultWorkUnitsRoot)
	}
}

func TestValidateWorkUnits(t *testing.T) {
	tests := []struct {
		name    string
		config  WorkUnitsConfig
		wantErr string
	}{
		{"default", WorkUnitsConfig{Root: DefaultWorkUnitsRoot}, ""},
		{"absolute root", WorkUnitsConfig{Root: filepath.Join(string(filepath.Separator), "tmp", "work-units")}, ""},
		{"blank root is defaulted on load, not rejected", WorkUnitsConfig{}, ""},
		{"filesystem root", WorkUnitsConfig{Root: string(filepath.Separator)}, "filesystem root"},
		{"escaping relative root", WorkUnitsConfig{Root: "../outside"}, "must stay inside the repository"},
		{"enabled is accepted now that the lane lands", WorkUnitsConfig{Root: DefaultWorkUnitsRoot, Enabled: true}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := defaultConfig()
			cfg.Agent.Default.WorkUnits = tt.config
			err := Validate(cfg)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}
