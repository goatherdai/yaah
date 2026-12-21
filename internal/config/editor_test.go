package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// TestLoadFromBytesMatchesLoad pins that the data-oriented loader the desktop
// config editor validates candidates with returns the same Config as Load does
// for both the missing-file defaults and a populated file.
func TestLoadFromBytesMatchesLoad(t *testing.T) {
	t.Run("missing file defaults", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("YAAH_HOME", home)

		fromFile, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		fromBytes, err := LoadFromBytes(nil)
		if err != nil {
			t.Fatalf("LoadFromBytes: %v", err)
		}
		if !reflect.DeepEqual(fromFile, fromBytes) {
			t.Errorf("LoadFromBytes defaults differ from Load:\nfile:  %+v\nbytes: %+v", fromFile, fromBytes)
		}
	})

	t.Run("populated config", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("YAAH_HOME", home)
		data := []byte(`theme: light
providers:
  deepseek:
    name: DeepSeek
    base_url: https://api.deepseek.com/v1
    api_key: test-key
    reasoning_replay: auto
agents:
  default:
    provider: deepseek
    model: deepseek-v4-pro
    compaction_model: deepseek-v4-flash
    max_iterations: 25
    approval: ask
    mcp_approval: deny
    mode: read-only
    context_window: 8192
mcp_servers:
  filesystem:
    command: npx
    args:
      - -y
      - "@modelcontextprotocol/server-filesystem"
      - /tmp
    transport: stdio
`)
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), data, 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}

		fromFile, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		fromBytes, err := LoadFromBytes(data)
		if err != nil {
			t.Fatalf("LoadFromBytes: %v", err)
		}
		if !reflect.DeepEqual(fromFile, fromBytes) {
			t.Errorf("LoadFromBytes differs from Load:\nfile:  %+v\nbytes: %+v", fromFile, fromBytes)
		}
	})
}

func TestLoadFromBytesRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{"malformed yaml", "agents: [unclosed\n", "cannot parse config"},
		{"negative intent steer", "agents:\n  default:\n    intent_steer_after: -1\n", "must not be negative"},
		{"halt below steer", "agents:\n  default:\n    intent_steer_after: 5\n    intent_halt_after: 4\n", "must be greater"},
		{"invalid reasoning replay", "providers:\n  p:\n    reasoning_replay: sideways\n", "reasoning_replay"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadFromBytes([]byte(tt.data))
			if err == nil {
				t.Fatalf("LoadFromBytes(%q) succeeded, want error containing %q", tt.data, tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestWriteConfigNodeAtomicExported(t *testing.T) {
	t.Run("writes config contents", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		doc, err := readConfigNode(path)
		if err != nil {
			t.Fatalf("readConfigNode: %v", err)
		}
		if err := WriteConfigNodeAtomic(path, doc); err != nil {
			t.Fatalf("WriteConfigNodeAtomic: %v", err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		if len(data) == 0 {
			t.Fatal("WriteConfigNodeAtomic wrote an empty config")
		}
	})

	t.Run("preserves file mode", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("windows has no unix permission bits: chmod only toggles the read-only flag")
		}
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(path, []byte("theme: light\n"), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatalf("chmod config: %v", err)
		}
		doc, err := readConfigNode(path)
		if err != nil {
			t.Fatalf("readConfigNode: %v", err)
		}
		if err := WriteConfigNodeAtomic(path, doc); err != nil {
			t.Fatalf("WriteConfigNodeAtomic: %v", err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat config: %v", err)
		}
		if got := fi.Mode().Perm(); got != 0o600 {
			t.Errorf("mode = %04o, want 0600", got)
		}
	})
}
