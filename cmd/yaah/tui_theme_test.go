package yaah

// tui_theme_test.go pins resolveTUITheme directly (Robin round on yaah-tjjk):
// the nil/empty-vs-explicit branch, the builtin names, the file load, and the
// bad-theme error path. The companion config.Load test pins that an invalid
// theme name never blocks a non-TUI command.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/tui/colors"
)

func TestResolveTUITheme(t *testing.T) {
	// Clear the ambient theme env so DetectTheme is deterministic (NO_COLOR is
	// read by presence, so it must be unset, not set empty).
	for _, k := range []string{"NO_COLOR", "YAARH_THEME"} {
		if v, ok := os.LookupEnv(k); ok {
			t.Cleanup(func() { os.Setenv(k, v) })
			os.Unsetenv(k)
		}
	}
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "themes"), 0o755); err != nil {
		t.Fatalf("mkdir themes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "themes", "aurora.yml"), []byte("heading: \"#abcdef\"\n"), 0o644); err != nil {
		t.Fatalf("write theme: %v", err)
	}

	dark := colors.NewDarkTheme()
	light := colors.NewLightTheme()
	tests := []struct {
		name        string
		cfg         *config.Config
		wantHeading string
		wantErr     bool
	}{
		{"nil config detects the default", nil, dark.Heading, false},
		{"empty theme detects the default", &config.Config{}, dark.Heading, false},
		{"dark builtin", &config.Config{Theme: "dark"}, dark.Heading, false},
		{"light builtin", &config.Config{Theme: "light"}, light.Heading, false},
		{"file theme loads", &config.Config{Theme: "aurora"}, "#abcdef", false},
		{"missing file errors", &config.Config{Theme: "ghost"}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			th, err := resolveTUITheme(tt.cfg)
			if tt.wantErr {
				if err == nil {
					t.Fatal("resolveTUITheme of a missing theme file should error, not fall back")
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveTUITheme: %v", err)
			}
			if th.Heading != tt.wantHeading {
				t.Errorf("Heading = %q, want %q", th.Heading, tt.wantHeading)
			}
		})
	}
}
