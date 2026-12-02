package config

// ui_test.go — the `ui:` stanza (yaah-t1m8): the persisted zoom level's
// decode, the node-splice writer that keeps the rest of the file intact, and
// the atomic commit that keeps a half-written config off the disk.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLoad_UIZoom pins the decode: the shipped default when the key is absent
// (0 is the real "output" rung, so it cannot double as "unset"), every rung
// spelled explicitly, and the two edge shapes a hand-edited file produces — an
// empty `ui:` stanza, and a value that is not a number.
func TestLoad_UIZoom(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		want    int
		wantErr bool
	}{
		{"no file keys takes the shipped default", "editor: vim\n", 1, false},
		{"empty file takes the shipped default", "", 1, false},
		{"empty ui stanza keeps the default", "ui:\n", 1, false},
		{"output rung", "ui:\n  zoom: 0\n", 0, false},
		{"summary rung", "ui:\n  zoom: 1\n", 1, false},
		{"detail rung", "ui:\n  zoom: 2\n", 2, false},
		{"full rung", "ui:\n  zoom: 3\n", 3, false},
		{"top rung", "ui:\n  zoom: 4\n", 4, false},
		// Out-of-range decodes verbatim; the TUI's resolver clamps it
		// (colors.ClampLevel) because the ladder's bounds are the TUI's.
		{"out of range decodes verbatim", "ui:\n  zoom: 9\n", 9, false},
		// A mistyped integer is a parse error like any other in this file
		// (agents.default.max_iterations: lots behaves the same), not a
		// silently ignored display preference.
		{"a non-integer is a parse error", "ui:\n  zoom: lots\n", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("YAAH_HOME", home)
			if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(tt.file), 0o644); err != nil {
				t.Fatalf("write config: %v", err)
			}

			cfg, err := Load()
			if tt.wantErr {
				if err == nil {
					t.Fatal("Load of a non-integer ui.zoom should error, not silently ignore the key")
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.UI.Zoom != tt.want {
				t.Errorf("UI.Zoom = %d, want %d", cfg.UI.Zoom, tt.want)
			}
		})
	}
}

// scafoldWithUI is a config file with the shapes the writer must not disturb:
// a leading comment, comments beside keys, a nested comment, and an unrelated
// top-level key after `ui:`.
const uiWriterFixture = `# leading comment — keep me
providers:
  ollama:
    name: Ollama    # local endpoint
    base_url: http://localhost:11434/v1
agents:
  default:
    model: ollama/llama3
ui:
  zoom: 1           # transcript detail
theme: light
`

// TestSetUIZoom_PreservesTheRestOfTheFile is the node-splice property: writing
// one leaf key rewrites nothing else — not the other keys, not their order, and
// not the comments (including the one attached to the very value being
// replaced).
func TestSetUIZoom_PreservesTheRestOfTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(uiWriterFixture), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := SetUIZoom(path, 3); err != nil {
		t.Fatalf("SetUIZoom: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	got := string(data)
	for _, want := range []string{
		"# leading comment — keep me",
		"# local endpoint",
		"base_url: http://localhost:11434/v1",
		"model: ollama/llama3",
		"theme: light",
		"zoom: 3",
		"# transcript detail",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("written config lost %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "zoom: 1") {
		t.Errorf("written config still carries the old level:\n%s", got)
	}

	// Round trip through the loader: the file the writer produced is the file
	// the next launch reads.
	t.Setenv("YAAH_HOME", dir)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load of the written config: %v", err)
	}
	if cfg.UI.Zoom != 3 {
		t.Errorf("reloaded UI.Zoom = %d, want 3", cfg.UI.Zoom)
	}

	// Writing the same level again must not drift the file: the splice mutates
	// the existing node, so a repeated save is byte-identical.
	if err := SetUIZoom(path, 3); err != nil {
		t.Fatalf("second SetUIZoom: %v", err)
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config again: %v", err)
	}
	if string(again) != got {
		t.Errorf("a repeated save rewrote the file:\nfirst:\n%s\nsecond:\n%s", got, again)
	}
}

func TestSetUIZoom_CreatesTheStanza(t *testing.T) {
	t.Run("no ui stanza", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(path, []byte("editor: vim   # keep\n"), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		if err := SetUIZoom(path, 2); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		data, _ := os.ReadFile(path)
		got := string(data)
		if !strings.Contains(got, "ui:") || !strings.Contains(got, "zoom: 2") {
			t.Errorf("writer did not create the ui stanza:\n%s", got)
		}
		if !strings.Contains(got, "# keep") {
			t.Errorf("writer dropped an unrelated comment:\n%s", got)
		}
	})

	t.Run("empty ui stanza", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(path, []byte("ui: {}\n"), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		if err := SetUIZoom(path, 2); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		t.Setenv("YAAH_HOME", dir)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.UI.Zoom != 2 {
			t.Errorf("UI.Zoom = %d, want 2", cfg.UI.Zoom)
		}
	})

	t.Run("null ui stanza", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(path, []byte("ui:            # display prefs\n"), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		if err := SetUIZoom(path, 0); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		data, _ := os.ReadFile(path)
		got := string(data)
		if !strings.Contains(got, "# display prefs") {
			t.Errorf("writer dropped the ui key's comment:\n%s", got)
		}
		t.Setenv("YAAH_HOME", dir)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.UI.Zoom != 0 {
			t.Errorf("UI.Zoom = %d, want 0", cfg.UI.Zoom)
		}
	})

	t.Run("file does not exist", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "fresh")
		path := filepath.Join(dir, "config.yaml")
		if err := SetUIZoom(path, 4); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		t.Setenv("YAAH_HOME", dir)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.UI.Zoom != 4 {
			t.Errorf("UI.Zoom = %d, want 4", cfg.UI.Zoom)
		}
	})
}

func TestSetUIZoom_RefusesAShapeItCannotWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	fixture := "ui: 5\n"
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	err := SetUIZoom(path, 2)
	if err == nil {
		t.Fatal("SetUIZoom of a scalar `ui` should error, not overwrite the user's key")
	}
	if !strings.Contains(err.Error(), "not a mapping") {
		t.Errorf("error = %v, want it to name the mapping shape", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != fixture {
		t.Errorf("a refused write changed the file:\n%s", data)
	}
}

// TestSetUIZoom_NoPartialFile pins the atomic-commit property at THIS layer: a
// failure on either side of the marshal leaves the previous file exactly as it
// was (never truncated), and a failure before the temp file is even created
// leaves no stray config behind.
func TestSetUIZoom_NoPartialFile(t *testing.T) {
	t.Run("unparseable config is left untouched", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		broken := []byte("providers: [oops\n")
		if err := os.WriteFile(path, broken, 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}

		if err := SetUIZoom(path, 2); err == nil {
			t.Fatal("SetUIZoom of an unparseable config should error")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		if string(data) != string(broken) {
			t.Errorf("the failed write touched the file:\n%s", data)
		}
	})

	t.Run("an unreachable path leaves nothing behind", func(t *testing.T) {
		// The parent "directory" is a regular file, so the write cannot even
		// create its temp file: the target must not appear.
		dir := t.TempDir()
		blocker := filepath.Join(dir, "blocker")
		if err := os.WriteFile(blocker, []byte("not a directory\n"), 0o644); err != nil {
			t.Fatalf("write blocker: %v", err)
		}
		path := filepath.Join(blocker, "config.yaml")

		if err := SetUIZoom(path, 2); err == nil {
			t.Fatal("SetUIZoom below a regular file should error")
		}
		if _, err := os.Stat(path); err == nil {
			t.Errorf("a failed write left %s behind", path)
		}
		data, err := os.ReadFile(blocker)
		if err != nil {
			t.Fatalf("read blocker: %v", err)
		}
		if string(data) != "not a directory\n" {
			t.Errorf("the failed write modified the blocking file: %q", data)
		}
	})

	t.Run("no temp files survive a successful write", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		if err := SetUIZoom(path, 2); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir: %v", err)
		}
		for _, e := range entries {
			if e.Name() != "config.yaml" {
				t.Errorf("the atomic write left %q behind", e.Name())
			}
		}
	})
}
