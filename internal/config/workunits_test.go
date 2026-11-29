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

func TestLoadWorkUnitsReposAndDiscover(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	content := `
agents:
  default:
    work_units:
      enabled: true
      discover: true
      repos:
        backend: ../backend
      units:
        - api
        - name: ui
          repo: backend
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	wu := cfg.Agent.Default.WorkUnits
	if !wu.Enabled || !wu.Discover {
		t.Fatalf("work units flags = %+v", wu)
	}
	if wu.Repos["backend"] != "../backend" {
		t.Errorf("repos = %v", wu.Repos)
	}
	want := []WorkUnitSpec{{Name: "api"}, {Name: "ui", Repo: "backend"}}
	if len(wu.Units) != len(want) || wu.Units[0] != want[0] || wu.Units[1] != want[1] {
		t.Errorf("units = %+v, want %+v", wu.Units, want)
	}
	if err := Validate(cfg); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

func TestLoadWorkUnitsRejectsUnknownField(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	content := `
agents:
  default:
    work_units:
      units:
        - name: api
          rp: backend
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "unknown work unit field") {
		t.Fatalf("Load = %v, want unknown field error", err)
	}
}

func TestValidateWorkUnitsDiscoveredRepoReference(t *testing.T) {
	// A discovered repo name cannot be known at config-load time; validation
	// must leave it to RepoForUnit at session wiring.
	wu := WorkUnitsConfig{
		Root: DefaultWorkUnitsRoot,
		Units: []WorkUnitSpec{
			{Name: "api", Repo: "discovered-name"},
		},
		Discover: true,
	}
	if errs := validateWorkUnits(wu); len(errs) != 0 {
		t.Fatalf("validateWorkUnits = %v", errs)
	}
}

func TestValidateWorkUnitsRepoKeys(t *testing.T) {
	for _, tc := range []struct {
		name  string
		repos map[string]string
	}{
		{"empty key", map[string]string{"": "/repo"}},
		{"empty path", map[string]string{"backend": ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errs := validateWorkUnits(WorkUnitsConfig{Root: DefaultWorkUnitsRoot, Repos: tc.repos})
			if len(errs) != 1 || !strings.Contains(errs[0], "must not be empty") {
				t.Fatalf("validateWorkUnits = %v", errs)
			}
		})
	}
}

func TestValidateWorkUnitsNames(t *testing.T) {
	for _, tc := range []struct {
		name    string
		units   []WorkUnitSpec
		wantErr string
	}{
		{"distinct", []WorkUnitSpec{{Name: "alpha"}, {Name: "beta"}}, ""},
		{"empty name", []WorkUnitSpec{{Name: ""}}, "must not be empty"},
		{"duplicate", []WorkUnitSpec{{Name: "alpha"}, {Name: "alpha"}}, "duplicate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errs := validateWorkUnits(WorkUnitsConfig{Root: DefaultWorkUnitsRoot, Units: tc.units})
			if tc.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("validateWorkUnits = %v", errs)
				}
				return
			}
			if len(errs) != 1 || !strings.Contains(errs[0], tc.wantErr) {
				t.Fatalf("validateWorkUnits = %v, want %q", errs, tc.wantErr)
			}
		})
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
