package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNearestAccent(t *testing.T) {
	cases := map[string]string{
		"#c4a7e7": "purple", // rose-pine heading: lavender
		"#00ffff": "teal",   // default dark heading: bright cyan, nearest by hue
		"#9ccfd8": "cyan",   // rose-pine info border (pale cyan)
		"nothex":  "sky",    // malformed → the app's existing default
	}
	for in, want := range cases {
		if got := nearestAccent(in); got != want {
			t.Errorf("nearestAccent(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAppearanceOf(t *testing.T) {
	if got := appearanceOf("light", "#000000"); got != "light" {
		t.Errorf("builtin light = %q, want light", got)
	}
	if got := appearanceOf("", "#1f1d2e"); got != "dark" {
		t.Errorf("dark surround = %q, want dark", got)
	}
	if got := appearanceOf("", "#dcdcdc"); got != "light" {
		t.Errorf("light surround = %q, want light", got)
	}
}

func TestNearestGray(t *testing.T) {
	if got := nearestGray("#1f1d2e"); got != "mauve" {
		t.Errorf("purple-tinted surround = %q, want mauve", got)
	}
	if got := nearestGray("#262626"); got != "slate" {
		t.Errorf("neutral surround = %q, want slate", got)
	}
}

func TestLoadThemeInfoResolvesConfiguredTheme(t *testing.T) {
	home := t.TempDir()
	themes := filepath.Join(home, "themes")
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themes, "rose-pine.yml"), []byte("heading: \"#c4a7e7\"\nsurround_bg: \"#1f1d2e\"\nconversation_bg: \"#191724\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(home, "config.yaml")
	if err := os.WriteFile(cfg, []byte("theme: rose-pine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YAAH_HOME", home)

	info, err := LoadThemeInfo(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "rose-pine" {
		t.Errorf("Name = %q, want rose-pine", info.Name)
	}
	if info.Appearance != "dark" {
		t.Errorf("Appearance = %q, want dark", info.Appearance)
	}
	if info.Accent != "purple" {
		t.Errorf("Accent = %q, want purple", info.Accent)
	}
	if info.Gray != "mauve" {
		t.Errorf("Gray = %q, want mauve", info.Gray)
	}
	if info.ConversationBgHex != "#191724" {
		t.Errorf("ConversationBgHex = %q, want #191724", info.ConversationBgHex)
	}
}
