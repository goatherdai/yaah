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
	if err := os.WriteFile(filepath.Join(themes, "rose-pine.yml"), []byte(
		"heading: \"#c4a7e7\"\n"+
			"surround_bg: \"#1f1d2e\"\n"+
			"conversation_bg: \"#191724\"\n"+
			"surround_pane: \"#101010\"\n"+
			"pane_header: \"#202020\"\n"+
			"surround_panel: \"#303030\"\n"+
			"conversation_surface: \"#404040\"\n"+
			"conversation_inset: \"#505050\"\n"+
			"selection: \"#606060\"\n"+
			"user: \"#ebbcba\"\n"+
			"conversation_fg: \"#e0def4\"\n"+
			"surround_fg: \"#e0def4\"\n"+
			"secondary: \"#908caa\"\n"+
			"dim: \"#6e6a86\"\n"+
			"status_success: \"#30ff30\"\n"+
			"status_danger: \"#ff3030\"\n"+
			"status_info: \"#3030ff\"\n"+
			"status_warning: \"#ffff30\"\n"+
			"md_heading:\n"+
			"  - \"#ebbcba\"\n  - \"#f6c177\"\n  - \"#f6c177\"\n  - \"#31748f\"\n  - \"#9ccfd8\"\n  - \"#c4a7e7\"\n"+
			"md_link: \"#9ccfd8\"\n"+
			"md_code_fg: \"#31748f\"\n"+
			"md_quote_fg: \"#908caa\"\n"+
			"md_hr: \"#6e6a86\"\n"+
			"mcp_tool: \"#c4a7e7\"\n"+
			"tool_colors:\n"+
			"  bash: \"#31748f\"\n",
	), 0o644); err != nil {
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
	if info.SurroundPaneHex != "#101010" {
		t.Errorf("SurroundPaneHex = %q, want #101010", info.SurroundPaneHex)
	}
	if info.PaneHeaderHex != "#202020" {
		t.Errorf("PaneHeaderHex = %q, want #202020", info.PaneHeaderHex)
	}
	if info.SurroundPanelHex != "#303030" {
		t.Errorf("SurroundPanelHex = %q, want #303030", info.SurroundPanelHex)
	}
	if info.ConversationSurfaceHex != "#404040" {
		t.Errorf("ConversationSurfaceHex = %q, want #404040", info.ConversationSurfaceHex)
	}
	if info.ConversationInsetHex != "#505050" {
		t.Errorf("ConversationInsetHex = %q, want #505050", info.ConversationInsetHex)
	}
	if info.SelectionHex != "#606060" {
		t.Errorf("SelectionHex = %q, want #606060", info.SelectionHex)
	}
	if info.Markdown.Link != "#9ccfd8" {
		t.Errorf("Markdown.Link = %q, want #9ccfd8", info.Markdown.Link)
	}
	if info.Markdown.CodeFg != "#31748f" {
		t.Errorf("Markdown.CodeFg = %q, want #31748f", info.Markdown.CodeFg)
	}
	if info.Markdown.Headings[0] != "#ebbcba" || info.Markdown.Headings[5] != "#c4a7e7" {
		t.Errorf("Markdown.Headings = %v, want rose/gold/…/iris", info.Markdown.Headings)
	}
	if info.ToolColors["bash"] != "#31748f" {
		t.Errorf("ToolColors[bash] = %q, want #31748f", info.ToolColors["bash"])
	}
	if info.MCPTool != "#c4a7e7" {
		t.Errorf("MCPTool = %q, want #c4a7e7", info.MCPTool)
	}
	if info.User != "#ebbcba" {
		t.Errorf("User = %q, want #ebbcba", info.User)
	}
	if info.ConversationFgHex != "#e0def4" {
		t.Errorf("ConversationFgHex = %q, want #e0def4", info.ConversationFgHex)
	}
	if info.SurroundFgHex != "#e0def4" {
		t.Errorf("SurroundFgHex = %q, want #e0def4", info.SurroundFgHex)
	}
	if info.SecondaryHex != "#908caa" {
		t.Errorf("SecondaryHex = %q, want #908caa", info.SecondaryHex)
	}
	if info.DimHex != "#6e6a86" {
		t.Errorf("DimHex = %q, want #6e6a86", info.DimHex)
	}
	if info.StatusSuccessHex != "#30ff30" {
		t.Errorf("StatusSuccessHex = %q, want #30ff30", info.StatusSuccessHex)
	}
	if info.StatusDangerHex != "#ff3030" {
		t.Errorf("StatusDangerHex = %q, want #ff3030", info.StatusDangerHex)
	}
	if info.StatusInfoHex != "#3030ff" {
		t.Errorf("StatusInfoHex = %q, want #3030ff", info.StatusInfoHex)
	}
	if info.StatusWarningHex != "#ffff30" {
		t.Errorf("StatusWarningHex = %q, want #ffff30", info.StatusWarningHex)
	}
}
