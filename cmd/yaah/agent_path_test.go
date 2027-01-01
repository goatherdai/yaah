package yaah

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
)

// TestApplyAgentPath pins the rewrite itself: agents.path is prepended to the
// process PATH, and an unset value leaves the inherited PATH untouched.
func TestApplyAgentPath(t *testing.T) {
	sep := string(os.PathListSeparator)

	t.Run("prepends configured directories to PATH", func(t *testing.T) {
		t.Setenv("PATH", strings.Join([]string{"/usr/bin", "/bin"}, sep))

		applyAgentPath(&config.Config{Agent: config.AgentConfig{
			Path: strings.Join([]string{"/opt/homebrew/bin", "/home/u/go/bin"}, sep),
		}})

		want := strings.Join([]string{"/opt/homebrew/bin", "/home/u/go/bin", "/usr/bin", "/bin"}, sep)
		if got := os.Getenv("PATH"); got != want {
			t.Errorf("PATH = %q, want %q", got, want)
		}
	})

	t.Run("empty agents.path leaves PATH unchanged", func(t *testing.T) {
		inherited := strings.Join([]string{"/usr/bin", "/bin"}, sep)
		t.Setenv("PATH", inherited)

		applyAgentPath(&config.Config{})

		if got := os.Getenv("PATH"); got != inherited {
			t.Errorf("PATH = %q, want %q", got, inherited)
		}
	})

	t.Run("a second apply does not duplicate an already-present directory", func(t *testing.T) {
		inherited := strings.Join([]string{"/usr/bin", "/bin"}, sep)
		t.Setenv("PATH", inherited)
		cfg := &config.Config{Agent: config.AgentConfig{
			Path: strings.Join([]string{"/opt/homebrew/bin", "/home/u/go/bin"}, sep),
		}}

		applyAgentPath(cfg)
		first := os.Getenv("PATH")
		want := strings.Join([]string{"/opt/homebrew/bin", "/home/u/go/bin", "/usr/bin", "/bin"}, sep)
		if first != want {
			t.Fatalf("PATH after first apply = %q, want %q", first, want)
		}

		applyAgentPath(cfg)
		if got := os.Getenv("PATH"); got != first {
			t.Errorf("PATH after second apply = %q, want %q (already-present directories must not be duplicated)", got, first)
		}
	})
}

// TestApplyConfiguredAgentPath pins the pre-run seam end to end: the loaded
// config's agents.path lands on the process PATH, and a second call does not
// duplicate an already-present directory.
func TestApplyConfiguredAgentPath(t *testing.T) {
	sep := string(os.PathListSeparator)

	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	inherited := strings.Join([]string{"/usr/bin", "/bin"}, sep)
	t.Setenv("PATH", inherited)
	configured := strings.Join([]string{"/opt/homebrew/bin", "/usr/local/go/bin"}, sep)
	content := "agents:\n  path: \"" + configured + "\"\n"
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	applyConfiguredAgentPath()

	want := strings.Join([]string{"/opt/homebrew/bin", "/usr/local/go/bin", "/usr/bin", "/bin"}, sep)
	if got := os.Getenv("PATH"); got != want {
		t.Errorf("PATH = %q, want %q", got, want)
	}

	applyConfiguredAgentPath()
	if got := os.Getenv("PATH"); got != want {
		t.Errorf("PATH after a second call = %q, want %q (already-present directories must not be duplicated)", got, want)
	}
}
