package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateDefault_writesConfigFile(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	err := CreateDefault()
	if err != nil {
		t.Fatalf("CreateDefault() error: %v", err)
	}

	// File should exist
	path := filepath.Join(tmp, "config.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("config file not created: %v", err)
	}

	// Should contain expected default values
	content := string(data)
	for _, want := range []string{
		"provider: deepseek",
		"model: deepseek-v4-pro",
		"max_iterations: 50",
		"approval: ask",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("config file missing %q\ngot:\n%s", want, content)
		}
	}
}

func TestCreateDefault_idempotentDoesNotOverwrite(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	// Create a custom config first
	custom := `
default:
  model: ollama/llama3
`
	path := filepath.Join(tmp, "config.yaml")
	if err := os.WriteFile(path, []byte(custom), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// CreateDefault should NOT overwrite
	err := CreateDefault()
	if err != nil {
		t.Fatalf("CreateDefault() error: %v", err)
	}

	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "ollama/llama3") {
		t.Errorf("CreateDefault overwrote existing config\ngot:\n%s", string(data))
	}
}

// TestCreateDefault_carriesTheUIScaffold pins the `ui:` block (yaah-t1m8): the
// TUI creates the key when the user first zooms, but the file a new user starts
// from has to name it, or the persisted level is a preference nobody
// discovers. A commented scaffold is the file's existing convention for
// optional sections, so the key is present as text and inert as YAML — which is
// also why the load below proves the DEFAULT rung, not the scaffold's number.
func TestCreateDefault_carriesTheUIScaffold(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	if err := CreateDefault(); err != nil {
		t.Fatalf("CreateDefault() error: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(tmp, "config.yaml"))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	content := string(data)
	for _, want := range []string{"# ui:", "zoom: 1", "0 output", "4 everything"} {
		if !strings.Contains(content, want) {
			t.Errorf("scaffold missing %q\ngot:\n%s", want, content)
		}
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load of the scaffold: %v", err)
	}
	if cfg.UI.Zoom != 1 {
		t.Errorf("UI.Zoom = %d, want the default 1", cfg.UI.Zoom)
	}
}
