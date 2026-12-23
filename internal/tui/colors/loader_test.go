package colors

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// clearLoaderEnv unsets the presence-based env vars the loader and DetectTheme
// read. NO_COLOR is checked with LookupEnv, so an ambient NO_COLOR — even one
// set to the empty string — would flip NoColor and make SurroundColor resolve
// to the terminal default, masking the sentinel assertions. Mirrors the
// clearThemeEnv helper the tui package tests use (yaah-wuny ordering lesson).
func clearLoaderEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"NO_COLOR", "YAAH_THEME"} {
		if v, ok := os.LookupEnv(k); ok {
			t.Cleanup(func() { os.Setenv(k, v) })
			os.Unsetenv(k)
		}
	}
}

// writeTheme writes body to a fresh temp dir as t.yml and returns its path.
func writeTheme(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "t.yml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write theme: %v", err)
	}
	return path
}

func TestLoad_PartialKeepsDefaults(t *testing.T) {
	clearLoaderEnv(t)
	base := NewDarkTheme()
	th, err := Load(writeTheme(t, "heading: \"#ff0000\"\ntool_colors:\n  read: \"#123456\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if th.Heading != "#ff0000" {
		t.Errorf("heading = %q, want #ff0000", th.Heading)
	}
	// Omitted scalars keep the template's values.
	if th.Detail != base.Detail {
		t.Errorf("detail = %q, want template %q", th.Detail, base.Detail)
	}
	if th.SurroundBg != base.SurroundBg {
		t.Errorf("surround_bg = %q, want template %q", th.SurroundBg, base.SurroundBg)
	}
	// The tool map merges: the override lands, untouched entries keep defaults.
	if th.ToolColors["read"] != "#123456" {
		t.Errorf("tool_colors.read = %q, want #123456", th.ToolColors["read"])
	}
	if th.ToolColors["bash"] != base.ToolColors["bash"] {
		t.Errorf("tool_colors.bash = %q, want template %q", th.ToolColors["bash"], base.ToolColors["bash"])
	}
}

func TestLoad_EmptySentinelsPreserved(t *testing.T) {
	clearLoaderEnv(t)
	th, err := Load(writeTheme(t, "surround_bg: \"\"\nconversation_bg: \"\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if th.SurroundBg != "" {
		t.Errorf("surround_bg = %q, want the empty sentinel preserved", th.SurroundBg)
	}
	if th.ConversationBg != "" {
		t.Errorf("conversation_bg = %q, want the empty sentinel preserved", th.ConversationBg)
	}
	if got := th.SurroundColor(); got != tcell.ColorDefault {
		t.Errorf("SurroundColor = %v, want tcell.ColorDefault for the empty sentinel", got)
	}
	if got := th.ConversationColor(); got != tcell.ColorDefault {
		t.Errorf("ConversationColor = %v, want tcell.ColorDefault for the empty sentinel", got)
	}
}

func TestLoad_OmittedBackgroundKeepsTemplate(t *testing.T) {
	clearLoaderEnv(t)
	base := NewDarkTheme()
	th, err := Load(writeTheme(t, "heading: \"#ff0000\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Omitting is not the same as an explicit empty string: the default grey
	// must survive.
	if th.SurroundBg != base.SurroundBg {
		t.Errorf("surround_bg = %q, want template %q (omitted != empty)", th.SurroundBg, base.SurroundBg)
	}
}

func TestLoad_MalformedHexRejected(t *testing.T) {
	clearLoaderEnv(t)
	cases := map[string]string{
		"scalar heading":       "heading: \"#12345\"\n",
		"scalar no hash":       "heading: \"00ffff\"\n",
		"tool_colors value":    "tool_colors:\n  read: \"nothex\"\n",
		"role_colors value":    "role_colors:\n  developer: \"#gg0000\"\n",
		"md_heading element":   "md_heading: [\"#00ffff\", \"#00ffff\", \"#00ffff\", \"bad\", \"#00ffff\", \"#00ffff\"]\n",
		"empty non-sentinel":   "dim: \"\"\n",
		"empty tool value":     "tool_colors:\n  read: \"\"\n",
		"short hash":           "surround_bg: \"#fff\"\n",
		"workflow pane border": "workflow_pane_border: \"nope\"\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeTheme(t, body)); err == nil {
				t.Fatalf("Load accepted malformed colour: %s", body)
			}
		})
	}
}

func TestLoad_UnknownKeyRejected(t *testing.T) {
	clearLoaderEnv(t)
	// A misspelled/unknown key must be a hard error: yaml.v3 would otherwise
	// drop it silently and the user would think their override applied.
	if _, err := Load(writeTheme(t, "headingg: \"#ff0000\"\n")); err == nil {
		t.Fatal("Load accepted an unknown key")
	}
}

func TestLoad_MDHeadingLength(t *testing.T) {
	clearLoaderEnv(t)
	if _, err := Load(writeTheme(t, "md_heading: [\"#00ffff\", \"#00ffff\", \"#00ffff\"]\n")); err == nil {
		t.Fatal("Load accepted md_heading with the wrong number of entries")
	}
	th, err := Load(writeTheme(t, "md_heading: [\"#010101\", \"#020202\", \"#030303\", \"#040404\", \"#050505\", \"#060606\"]\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if th.MDHeading[0] != "#010101" || th.MDHeading[5] != "#060606" {
		t.Errorf("md_heading = %v, want the six supplied entries", th.MDHeading)
	}
}

func TestLoad_NoColorHonoured(t *testing.T) {
	clearLoaderEnv(t)
	t.Setenv("NO_COLOR", "1")
	th, err := Load(writeTheme(t, "surround_bg: \"#262626\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !th.NoColor {
		t.Fatal("NO_COLOR should set NoColor on a loaded theme")
	}
	if got := th.SurroundColor(); got != tcell.ColorDefault {
		t.Errorf("SurroundColor = %v, want tcell.ColorDefault under NO_COLOR", got)
	}
}

func TestLoad_EmptyFileKeepsTemplate(t *testing.T) {
	clearLoaderEnv(t)
	base := NewDarkTheme()
	th, err := Load(writeTheme(t, ""))
	if err != nil {
		t.Fatalf("Load of empty file: %v", err)
	}
	if th.Heading != base.Heading {
		t.Errorf("heading = %q, want template %q", th.Heading, base.Heading)
	}
}

func TestLoad_WorkflowPaneBorder(t *testing.T) {
	clearLoaderEnv(t)
	base := NewDarkTheme()
	// Override accepted.
	th, err := Load(writeTheme(t, "workflow_pane_border: \"#123456\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if th.WorkflowPaneBorder != "#123456" {
		t.Errorf("workflow_pane_border = %q, want #123456", th.WorkflowPaneBorder)
	}
	// Absent keeps the template value.
	th, err = Load(writeTheme(t, "heading: \"#ff0000\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if th.WorkflowPaneBorder != base.WorkflowPaneBorder {
		t.Errorf("workflow_pane_border = %q, want template %q", th.WorkflowPaneBorder, base.WorkflowPaneBorder)
	}
}

// TestLoad_ToolBlockColors pins the two tool-block keys (yaah-1616.8):
// mcp_tool is the MCP-served label fallback ToolHex returns for a name
// tool_colors does not list; tool_detail is the detail-row colour, held
// separately from dim so a theme can fade the chrome without fading the
// payloads.
func TestLoad_ToolBlockColors(t *testing.T) {
	clearLoaderEnv(t)
	base := NewDarkTheme()
	th, err := Load(writeTheme(t, "mcp_tool: \"#123456\"\ntool_detail: \"#654321\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if th.MCPTool != "#123456" {
		t.Errorf("mcp_tool = %q, want #123456", th.MCPTool)
	}
	if th.ToolDetail != "#654321" {
		t.Errorf("tool_detail = %q, want #654321", th.ToolDetail)
	}
	if got := th.ToolHex("some_server_some_tool"); got != "#123456" {
		t.Errorf("ToolHex(mcp name) = %q, want the mcp_tool override", got)
	}
	if got := th.ToolDetailTag(); got != "[#654321]" {
		t.Errorf("ToolDetailTag() = %q, want [#654321]", got)
	}
	// Absent keeps the template values.
	th, err = Load(writeTheme(t, "heading: \"#ff0000\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if th.MCPTool != base.MCPTool || th.ToolDetail != base.ToolDetail {
		t.Errorf("tool block colours = %q/%q, want template %q/%q",
			th.MCPTool, th.ToolDetail, base.MCPTool, base.ToolDetail)
	}
}

func TestLoad_MissingFileErrors(t *testing.T) {
	clearLoaderEnv(t)
	if _, err := Load(filepath.Join(t.TempDir(), "nope.yml")); err == nil {
		t.Fatal("Load of a missing file should error")
	}
}

func TestLoad_MultipleDocumentsRejected(t *testing.T) {
	clearLoaderEnv(t)
	path := filepath.Join(t.TempDir(), "multi.yml")
	// A second `---` document must be a hard error, not silently ignored —
	// the same silent-degradation class as an unknown key or a null colour.
	if err := os.WriteFile(path, []byte("heading: \"#abcdef\"\n---\nheading: \"#112233\"\n"), 0o644); err != nil {
		t.Fatalf("write theme: %v", err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("a theme file with a second YAML document should error, not apply only the first")
	}
}

func TestFromName_Builtins(t *testing.T) {
	clearLoaderEnv(t)
	cases := map[string]string{
		"":        NewDarkTheme().Heading,
		"default": NewDarkTheme().Heading,
		"dark":    NewDarkTheme().Heading,
		"LIGHT":   NewLightTheme().Heading,
	}
	for name, wantHeading := range cases {
		th, err := FromName(name, t.TempDir())
		if err != nil {
			t.Fatalf("FromName(%q): %v", name, err)
		}
		if th.Heading != wantHeading {
			t.Errorf("FromName(%q).Heading = %q, want %q", name, th.Heading, wantHeading)
		}
	}
}

func TestFromName_LoadsFile(t *testing.T) {
	clearLoaderEnv(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "aurora.yml"), []byte("heading: \"#abcdef\"\n"), 0o644); err != nil {
		t.Fatalf("write theme: %v", err)
	}
	th, err := FromName("aurora", dir)
	if err != nil {
		t.Fatalf("FromName: %v", err)
	}
	if th.Heading != "#abcdef" {
		t.Errorf("heading = %q, want #abcdef", th.Heading)
	}
}

func TestFromName_MissingFileErrors(t *testing.T) {
	clearLoaderEnv(t)
	if _, err := FromName("does-not-exist", t.TempDir()); err == nil {
		t.Fatal("FromName of a missing file should error, not fall back to dark")
	}
}

func TestFromName_OnlyBaseName(t *testing.T) {
	clearLoaderEnv(t)
	dir := t.TempDir()
	// A name with path components is reduced to its base, so it cannot escape
	// the themes dir.
	if err := os.WriteFile(filepath.Join(dir, "flat.yml"), []byte("heading: \"#112233\"\n"), 0o644); err != nil {
		t.Fatalf("write theme: %v", err)
	}
	th, err := FromName("../flat", dir)
	if err != nil {
		t.Fatalf("FromName: %v", err)
	}
	if th.Heading != "#112233" {
		t.Errorf("heading = %q, want #112233 via the base name", th.Heading)
	}
}

func TestLoad_ErrorMessageNamesKey(t *testing.T) {
	clearLoaderEnv(t)
	_, err := Load(writeTheme(t, "tool_colors:\n  read: \"oops\"\n"))
	if err == nil {
		t.Fatal("expected error")
	}
	// The failing key must be named so the user can find the typo.
	if !strings.Contains(err.Error(), "tool_colors.read") {
		t.Errorf("error %q does not name the failing key", err)
	}
}

// TestLoad_NullKeyRejected pins the absent/null/empty discrimination the
// loader's yaml.Node decode exists for. A key that is present but parses as
// null carries NO value: the natural unquoted `heading: #00ffff` (the # starts
// a comment), a bare `heading:`, and an explicit `~`/`null` all land there.
// Treating them as omitted would keep the default silently — the same
// silent-degradation class as an unparseable hex, which the loader already
// rejects. Every one must be a hard error naming the key and the quoting fix.
func TestLoad_NullKeyRejected(t *testing.T) {
	clearLoaderEnv(t)
	cases := map[string]struct {
		body string
		key  string // the key the error must name
	}{
		"scalar with a hex comment": {
			body: "heading: #00ffff\n",
			key:  "heading",
		},
		"scalar bare empty": {
			body: "detail:\n",
			key:  "detail",
		},
		"scalar explicit tilde": {
			body: "surround_bg: ~\n",
			key:  "surround_bg",
		},
		"scalar explicit null": {
			body: "dim: null\n",
			key:  "dim",
		},
		"workflow pane border comment": {
			body: "workflow_pane_border: #4488ff\n",
			key:  "workflow_pane_border",
		},
		"md_heading null node": {
			body: "md_heading:\n",
			key:  "md_heading",
		},
		"md_heading null element": {
			body: "md_heading: [\"#00ffff\", ~, \"#00ffff\", \"#00ffff\", \"#00ffff\", \"#00ffff\"]\n",
			key:  "md_heading[1]",
		},
		"tool_colors null node": {
			body: "tool_colors:\n",
			key:  "tool_colors",
		},
		"tool_colors null entry": {
			body: "tool_colors:\n  read:\n",
			key:  "tool_colors.read",
		},
		"role_colors null node": {
			body: "role_colors:\n",
			key:  "role_colors",
		},
		"role_colors null entry": {
			body: "role_colors:\n  developer: #00ff88\n",
			key:  "role_colors.developer",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeTheme(t, tc.body))
			if err == nil {
				t.Fatalf("Load accepted a null value for %s (body %q)", tc.key, tc.body)
			}
			msg := err.Error()
			if !strings.Contains(msg, tc.key) {
				t.Errorf("error %q does not name the key %q", msg, tc.key)
			}
			if !strings.Contains(msg, "quote the value") {
				t.Errorf("error %q does not carry the quoting fix", msg)
			}
		})
	}
}

// TestLoad_AbsentVersusEmptyStillDistinct guards the two legal states the null
// rejection must not swallow: an omitted key keeps the template value, while an
// explicit empty string is the documented sentinel (legal only for the two
// background keys). They decode from the SAME struct, so a regression that
// collapses them would show up here.
func TestLoad_AbsentVersusEmptyStillDistinct(t *testing.T) {
	clearLoaderEnv(t)
	base := NewDarkTheme()
	th, err := Load(writeTheme(t, "conversation_bg: \"\"\nsurround_bg: \"\"\n"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if th.ConversationBg != "" || th.SurroundBg != "" {
		t.Errorf("explicit empty sentinels lost: conversation_bg=%q surround_bg=%q", th.ConversationBg, th.SurroundBg)
	}
	if th.Heading != base.Heading || th.Detail != base.Detail {
		t.Errorf("omitted keys did not keep the template: heading=%q detail=%q", th.Heading, th.Detail)
	}
	// And an explicit empty string outside the two sentinels stays rejected.
	if _, err := Load(writeTheme(t, "heading: \"\"\n")); err == nil {
		t.Fatal("Load accepted the empty string for a non-sentinel key")
	}
}

// TestLoad_Foregrounds pins the two foreground keys the light-surface fix
// added: absent keeps the template, an override merges, and the three failure
// states (null, malformed hex, empty string) are hard errors. Neither key
// carries the empty-string sentinel the two background keys document — an
// empty foreground resolves to the terminal default and would silently
// disappear, which is exactly what the loader exists to prevent.
func TestLoad_Foregrounds(t *testing.T) {
	base := NewDarkTheme()

	t.Run("absent keeps the template", func(t *testing.T) {
		clearLoaderEnv(t)
		th, err := Load(writeTheme(t, "heading: \"#ff0000\"\n"))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if th.ConversationFg != base.ConversationFg {
			t.Errorf("conversation_fg = %q, want template %q", th.ConversationFg, base.ConversationFg)
		}
		if th.SurroundFg != base.SurroundFg {
			t.Errorf("surround_fg = %q, want template %q", th.SurroundFg, base.SurroundFg)
		}
	})

	t.Run("override merges", func(t *testing.T) {
		clearLoaderEnv(t)
		th, err := Load(writeTheme(t, "conversation_fg: \"#f0f0f0\"\nsurround_fg: \"#333333\"\n"))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if th.ConversationFg != "#f0f0f0" {
			t.Errorf("conversation_fg = %q, want #f0f0f0", th.ConversationFg)
		}
		if th.SurroundFg != "#333333" {
			t.Errorf("surround_fg = %q, want #333333", th.SurroundFg)
		}
		// The resolvers read the merged value, not the template's.
		if got := th.SurroundFgColor(); got != tcell.GetColor("#333333") {
			t.Errorf("SurroundFgColor = %v, want #333333", got)
		}
		if got := th.ConversationFgColor(); got != tcell.GetColor("#f0f0f0") {
			t.Errorf("ConversationFgColor = %v, want #f0f0f0", got)
		}
	})

	t.Run("null rejected with the quoting hint", func(t *testing.T) {
		for _, key := range []string{"conversation_fg", "surround_fg"} {
			t.Run(key, func(t *testing.T) {
				clearLoaderEnv(t)
				// An unquoted value is consumed as a comment, so the key is
				// present and null — the case a *string would silently treat
				// as omitted.
				_, err := Load(writeTheme(t, key+": #333333\n"))
				if err == nil {
					t.Fatalf("Load accepted a null %s", key)
				}
				if !strings.Contains(err.Error(), "quote the value") {
					t.Errorf("error %q does not carry the quoting fix", err)
				}
			})
		}
	})

	t.Run("malformed hex rejected", func(t *testing.T) {
		for _, body := range []string{
			"conversation_fg: \"#12345\"\n",
			"surround_fg: \"333333\"\n",
		} {
			clearLoaderEnv(t)
			if _, err := Load(writeTheme(t, body)); err == nil {
				t.Fatalf("Load accepted malformed colour: %s", body)
			}
		}
	})

	t.Run("empty string rejected", func(t *testing.T) {
		for _, key := range []string{"conversation_fg", "surround_fg"} {
			t.Run(key, func(t *testing.T) {
				clearLoaderEnv(t)
				_, err := Load(writeTheme(t, key+": \"\"\n"))
				if err == nil {
					t.Fatalf("Load accepted the empty string for %s", key)
				}
				if !strings.Contains(err.Error(), "only a sentinel for surround_bg and conversation_bg") {
					t.Errorf("error %q does not explain the sentinel rule", err)
				}
			})
		}
	})
}

// TestLoad_DesktopSurfaces pins the ten desktop surface/status keys added for
// the themeable-desktop work: absent keeps the template (empty — the builtins
// leave them empty so the desktop derives them), an override merges, and the
// three failure states (null, malformed hex, empty string) are hard errors.
// Unlike the two background keys they carry NO empty-string sentinel: empty
// means "derive at the desktop layer" only when the key is OMITTED, so an
// explicit "" is rejected exactly like heading/detail — a theme author omits
// the key rather than setting "".
func TestLoad_DesktopSurfaces(t *testing.T) {
	// key → the Theme field it drives, as a func so the table stays readable.
	fields := []struct {
		key string
		get func(Theme) string
	}{
		{"surround_pane", func(th Theme) string { return th.SurroundPane }},
		{"pane_header", func(th Theme) string { return th.PaneHeader }},
		{"surround_panel", func(th Theme) string { return th.SurroundPanel }},
		{"conversation_surface", func(th Theme) string { return th.ConversationSurface }},
		{"conversation_inset", func(th Theme) string { return th.ConversationInset }},
		{"selection", func(th Theme) string { return th.Selection }},
		{"status_success", func(th Theme) string { return th.StatusSuccess }},
		{"status_danger", func(th Theme) string { return th.StatusDanger }},
		{"status_info", func(th Theme) string { return th.StatusInfo }},
		{"status_warning", func(th Theme) string { return th.StatusWarning }},
	}

	t.Run("builtins leave them empty (derive downstream)", func(t *testing.T) {
		for name, th := range map[string]Theme{"dark": NewDarkTheme(), "light": NewLightTheme()} {
			for _, f := range fields {
				if got := f.get(th); got != "" {
					t.Errorf("%s theme %s = %q, want empty (derive at the desktop layer)", name, f.key, got)
				}
			}
		}
	})

	t.Run("absent keeps the template", func(t *testing.T) {
		clearLoaderEnv(t)
		th, err := Load(writeTheme(t, "heading: \"#ff0000\"\n"))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		for _, f := range fields {
			if got := f.get(th); got != "" {
				t.Errorf("%s = %q, want empty (omitted key keeps the empty template)", f.key, got)
			}
		}
	})

	t.Run("override merges", func(t *testing.T) {
		clearLoaderEnv(t)
		th, err := Load(writeTheme(t, "surround_pane: \"#101010\"\nselection: \"#202020\"\nstatus_success: \"#30ff30\"\n"))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if th.SurroundPane != "#101010" {
			t.Errorf("surround_pane = %q, want #101010", th.SurroundPane)
		}
		if th.Selection != "#202020" {
			t.Errorf("selection = %q, want #202020", th.Selection)
		}
		if th.StatusSuccess != "#30ff30" {
			t.Errorf("status_success = %q, want #30ff30", th.StatusSuccess)
		}
		// Untouched keys stay empty.
		if th.PaneHeader != "" || th.StatusDanger != "" {
			t.Errorf("untouched keys changed: pane_header=%q status_danger=%q", th.PaneHeader, th.StatusDanger)
		}
	})

	t.Run("null rejected with the quoting hint", func(t *testing.T) {
		for _, f := range fields {
			t.Run(f.key, func(t *testing.T) {
				clearLoaderEnv(t)
				_, err := Load(writeTheme(t, f.key+": #333333\n"))
				if err == nil {
					t.Fatalf("Load accepted a null %s", f.key)
				}
				if !strings.Contains(err.Error(), "quote the value") {
					t.Errorf("error %q does not carry the quoting fix", err)
				}
			})
		}
	})

	t.Run("malformed hex rejected", func(t *testing.T) {
		for _, f := range fields {
			t.Run(f.key, func(t *testing.T) {
				clearLoaderEnv(t)
				if _, err := Load(writeTheme(t, f.key+": \"#12345\"\n")); err == nil {
					t.Fatalf("Load accepted malformed colour for %s", f.key)
				}
			})
		}
	})

	t.Run("empty string rejected (no sentinel)", func(t *testing.T) {
		for _, f := range fields {
			t.Run(f.key, func(t *testing.T) {
				clearLoaderEnv(t)
				_, err := Load(writeTheme(t, f.key+": \"\"\n"))
				if err == nil {
					t.Fatalf("Load accepted the empty string for %s", f.key)
				}
				if !strings.Contains(err.Error(), "only a sentinel for surround_bg and conversation_bg") {
					t.Errorf("error %q does not explain the sentinel rule", err)
				}
			})
		}
	})
}

// TestShippedThemeFilesLoad walks the theme files shipped in themes/ and runs
// every one through the strict loader. A shipped file must never trip the
// loader's hard errors — a typo'd hex, an unknown key, or a malformed document
// would otherwise surface only at TUI startup.
func TestShippedThemeFilesLoad(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "themes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read themes dir: %v", err)
	}
	loaded := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yml") {
			continue
		}
		loaded++
		t.Run(e.Name(), func(t *testing.T) {
			clearLoaderEnv(t)
			if _, err := Load(filepath.Join(dir, e.Name())); err != nil {
				t.Fatalf("shipped theme does not load: %v", err)
			}
		})
	}
	if loaded == 0 {
		t.Fatal("no theme files found; the walk is wrong")
	}
}
