package colors

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestNewDarkTheme(t *testing.T) {
	th := NewDarkTheme()
	if th.Heading == "" {
		t.Error("dark theme should have Heading")
	}
	if th.User == "" {
		t.Error("dark theme should have User")
	}
	if th.Error == "" {
		t.Error("dark theme should have Error")
	}
	if th.NoColor {
		t.Error("dark theme NoColor should default to false")
	}
	if th.WatchFire == "" {
		t.Error("dark theme should have WatchFire")
	}
	if th.WorkflowPaneBorder == "" {
		t.Error("dark theme should have WorkflowPaneBorder")
	}
	if len(th.ToolColors) == 0 {
		t.Error("dark theme should have ToolColors")
	}
	if len(th.RoleColors) == 0 {
		t.Error("dark theme should have RoleColors")
	}
}

func TestNewLightTheme(t *testing.T) {
	th := NewLightTheme()
	if th.Heading == "" {
		t.Error("light theme should have Heading")
	}
	if th.WatchFire == "" {
		t.Error("light theme should have WatchFire")
	}
	if th.WorkflowPaneBorder == "" {
		t.Error("light theme should have WorkflowPaneBorder")
	}
	if th.NoColor {
		t.Error("light theme NoColor should default to false")
	}
}

func TestDetectTheme_DefaultDark(t *testing.T) {
	clearLoaderEnv(t)
	th := DetectTheme()
	if th.NoColor {
		t.Error("default theme should not have NoColor set")
	}
	if th.Heading != "#00ffff" {
		t.Errorf("default theme should be dark, got heading %s", th.Heading)
	}
}

func TestDetectTheme_Light(t *testing.T) {
	clearLoaderEnv(t)
	t.Setenv("YAAH_THEME", "light")
	th := DetectTheme()
	if th.Heading != "#005faf" {
		t.Errorf("light theme heading should be #005faf, got %s", th.Heading)
	}
}

func TestDetectTheme_NoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	th := DetectTheme()
	if !th.NoColor {
		t.Error("NO_COLOR=1 should set NoColor to true")
	}
}

func TestDetectTheme_DarkExplicit(t *testing.T) {
	clearLoaderEnv(t)
	t.Setenv("YAAH_THEME", "dark")
	th := DetectTheme()
	if th.NoColor {
		t.Error("explicit dark theme should not have NoColor")
	}
}

func TestDetectTheme_UnknownDefaultsDark(t *testing.T) {
	clearLoaderEnv(t)
	t.Setenv("YAAH_THEME", "unicorn")
	th := DetectTheme()
	if th.Heading != "#00ffff" {
		t.Errorf("unknown theme should default to dark, got heading %s", th.Heading)
	}
}

func TestToolHex_Known(t *testing.T) {
	th := NewDarkTheme()
	if th.ToolHex("read") != "#00ffff" {
		t.Errorf("read should be #00ffff, got %s", th.ToolHex("read"))
	}
	if th.ToolHex("bash") != "#00ff88" {
		t.Errorf("bash should be #00ff88, got %s", th.ToolHex("bash"))
	}
}

func TestToolHex_Unknown(t *testing.T) {
	// Unknown names are MCP-served tools ("<server>_<tool>"): the fallback
	// is the themeable MCP colour, not Dim, so the label never renders like
	// the detail text (yaah-1616.8).
	th := NewDarkTheme()
	if th.ToolHex("nonexistent") != th.MCPTool {
		t.Errorf("unknown tool should return MCPTool (%s), got %s", th.MCPTool, th.ToolHex("nonexistent"))
	}
	if th.ToolHex("github_create_issue") != th.MCPTool {
		t.Errorf("MCP-shaped name should return MCPTool (%s), got %s", th.MCPTool, th.ToolHex("github_create_issue"))
	}
	// A specific MCP tool stays overridable by its full name.
	th.ToolColors["github_create_issue"] = "#00ff88"
	if th.ToolHex("github_create_issue") != "#00ff88" {
		t.Errorf("tool_colors entry should win over the MCP fallback, got %s", th.ToolHex("github_create_issue"))
	}
}

func TestRoleHex_Known(t *testing.T) {
	th := NewDarkTheme()
	if th.RoleHex("developer") != "#00ff88" {
		t.Errorf("developer should be #00ff88, got %s", th.RoleHex("developer"))
	}
	if th.RoleHex("checker") != "#ffffff" {
		t.Errorf("checker should be #ffffff, got %s", th.RoleHex("checker"))
	}
}

func TestRoleHex_Unknown(t *testing.T) {
	th := NewDarkTheme()
	if th.RoleHex("astronaut") != th.Heading {
		t.Errorf("unknown role should return Heading (%s), got %s", th.Heading, th.RoleHex("astronaut"))
	}
}

func TestTag_WithColor(t *testing.T) {
	th := NewDarkTheme()
	result := th.Tag("#ff0000", "hello")
	expected := "[#ff0000]hello[-]"
	if result != expected {
		t.Errorf("Tag: got %q, want %q", result, expected)
	}
}

func TestTag_NoColor(t *testing.T) {
	th := NewDarkTheme()
	th.NoColor = true
	result := th.Tag("#ff0000", "hello")
	if result != "hello" {
		t.Errorf("Tag with NoColor: got %q, want %q", result, "hello")
	}
}

func TestTagBold_WithColor(t *testing.T) {
	th := NewDarkTheme()
	result := th.TagBold("#ff0000", "bold")
	expected := "[#ff0000::b]bold[-:-:-]"
	if result != expected {
		t.Errorf("TagBold: got %q, want %q", result, expected)
	}
}

func TestTagBold_NoColor(t *testing.T) {
	th := NewDarkTheme()
	th.NoColor = true
	result := th.TagBold("#ff0000", "bold")
	if result != "bold" {
		t.Errorf("TagBold with NoColor: got %q, want %q", result, "bold")
	}
}

func TestDimTag(t *testing.T) {
	th := NewDarkTheme()
	result := th.DimTag()
	if result != "[#888888::d]" {
		t.Errorf("DimTag: got %q, want %q", result, "[#888888::d]")
	}
}

func TestDimTag_NoColor(t *testing.T) {
	th := NewDarkTheme()
	th.NoColor = true
	result := th.DimTag()
	if result != "" {
		t.Errorf("DimTag with NoColor should be empty, got %q", result)
	}
}

func TestSecondaryTag(t *testing.T) {
	th := NewDarkTheme()
	result := th.SecondaryTag()
	if result != "[#9988bb]" {
		t.Errorf("SecondaryTag: got %q, want %q", result, "[#9988bb]")
	}
}

func TestColorTag(t *testing.T) {
	th := NewDarkTheme()
	result := th.ColorTag("#abcdef")
	if result != "[#abcdef]" {
		t.Errorf("ColorTag: got %q, want %q", result, "[#abcdef]")
	}
}

func TestColorTag_NoColor(t *testing.T) {
	th := NewDarkTheme()
	th.NoColor = true
	result := th.ColorTag("#abcdef")
	if result != "" {
		t.Errorf("ColorTag with NoColor should be empty, got %q", result)
	}
}

func TestResetTag(t *testing.T) {
	th := NewDarkTheme()
	if th.ResetTag() != "[-:-:-]" {
		t.Errorf("ResetTag: got %q, want %q", th.ResetTag(), "[-:-:-]")
	}
}

func TestResetTag_NoColor(t *testing.T) {
	th := NewDarkTheme()
	th.NoColor = true
	if th.ResetTag() != "" {
		t.Errorf("ResetTag with NoColor should be empty, got %q", th.ResetTag())
	}
}

func TestTag_EmptyText(t *testing.T) {
	th := NewDarkTheme()
	result := th.Tag("#ff0000", "")
	expected := "[#ff0000][-]"
	if result != expected {
		t.Errorf("Tag with empty text: got %q, want %q", result, expected)
	}
}

func TestToolColors_AllReturnValidHex(t *testing.T) {
	th := NewDarkTheme()
	for name := range th.ToolColors {
		hex := th.ToolHex(name)
		if hex == "" {
			t.Errorf("ToolHex(%q) returned empty string", name)
		}
	}
}

func TestRoleColors_AllReturnValidHex(t *testing.T) {
	th := NewDarkTheme()
	for role := range th.RoleColors {
		hex := th.RoleHex(role)
		if hex == "" {
			t.Errorf("RoleHex(%q) returned empty string", role)
		}
	}
}

// TestThemeBackgrounds pins the two background fields: the conversation
// pane stays true black in both variants while the surround is an
// explicit grey — the defaults are what make the pane/surround contrast
// travel with the theme instead of with the terminal's own background.
func TestThemeBackgrounds(t *testing.T) {
	for name, th := range map[string]Theme{"dark": NewDarkTheme(), "light": NewLightTheme()} {
		t.Run(name, func(t *testing.T) {
			if th.ConversationBg != "#000000" {
				t.Errorf("ConversationBg = %q, want #000000 in both variants", th.ConversationBg)
			}
			if th.SurroundBg == "" {
				t.Error("SurroundBg default must be an explicit color, not the implicit-terminal sentinel")
			}
			if got := th.SurroundColor(); got == tcell.ColorDefault {
				t.Error("SurroundColor default must not be the terminal default")
			}
			if got := th.ConversationColor(); got != tcell.NewRGBColor(0, 0, 0) {
				t.Errorf("ConversationColor = %v, want true RGB black", got)
			}
		})
	}
	dark, light := NewDarkTheme(), NewLightTheme()
	if dark.SurroundColor() == light.SurroundColor() {
		t.Error("dark and light surrounds should differ")
	}
}

// TestSurroundColorEmptyIsTerminalDefault pins the opt-out sentinel: an
// empty background field keeps the terminal's own background available.
func TestSurroundColorEmptyIsTerminalDefault(t *testing.T) {
	th := NewDarkTheme()
	th.SurroundBg = ""
	if got := th.SurroundColor(); got != tcell.ColorDefault {
		t.Errorf("empty SurroundBg → %v, want tcell.ColorDefault", got)
	}
	th.ConversationBg = ""
	if got := th.ConversationColor(); got != tcell.ColorDefault {
		t.Errorf("empty ConversationBg → %v, want tcell.ColorDefault", got)
	}
}

// TestThemeForegrounds pins the two default foregrounds. The conversation's
// text is white on the builtins' black pane in both variants; the surround's
// chrome foreground follows the surface it sits on — white on the dark grey,
// dark on the light one. That second value is what keeps a light theme
// readable: untagged chrome (input text, todo content, picker items, modal
// labels) used to be hardcoded white and vanished on a light surround.
func TestThemeForegrounds(t *testing.T) {
	dark, light := NewDarkTheme(), NewLightTheme()
	cases := []struct {
		name        string
		th          Theme
		wantConvHex string
		wantSurrHex string
	}{
		{"dark", dark, "#ffffff", "#ffffff"},
		{"light", light, "#ffffff", "#333333"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.th.ConversationFg != tc.wantConvHex {
				t.Errorf("ConversationFg = %q, want %q", tc.th.ConversationFg, tc.wantConvHex)
			}
			if tc.th.SurroundFg != tc.wantSurrHex {
				t.Errorf("SurroundFg = %q, want %q", tc.th.SurroundFg, tc.wantSurrHex)
			}
			if got := tc.th.ConversationFgColor(); got != tcell.GetColor(tc.wantConvHex) {
				t.Errorf("ConversationFgColor = %v, want %v", got, tcell.GetColor(tc.wantConvHex))
			}
			if got := tc.th.SurroundFgColor(); got != tcell.GetColor(tc.wantSurrHex) {
				t.Errorf("SurroundFgColor = %v, want %v", got, tcell.GetColor(tc.wantSurrHex))
			}
		})
	}
	// The light surround's foreground must differ from the dark one: the whole
	// point is that the chrome text follows the surface.
	if light.SurroundFgColor() == dark.SurroundFgColor() {
		t.Error("light and dark surround foregrounds should differ")
	}
}

// TestForegroundColorResolvers pins the sentinel and the NO_COLOR rule: an
// empty foreground is the terminal's own, and NO_COLOR leaves the terminal's
// appearance alone whatever the fields say — matching SurroundColor.
func TestForegroundColorResolvers(t *testing.T) {
	cases := []struct {
		name     string
		th       Theme
		wantConv tcell.Color
		wantSurr tcell.Color
	}{
		{
			name:     "hex resolves",
			th:       Theme{ConversationFg: "#101010", SurroundFg: "#202020"},
			wantConv: tcell.GetColor("#101010"),
			wantSurr: tcell.GetColor("#202020"),
		},
		{
			name:     "empty is the terminal default",
			th:       Theme{},
			wantConv: tcell.ColorDefault,
			wantSurr: tcell.ColorDefault,
		},
		{
			name:     "no color leaves the terminal alone",
			th:       Theme{ConversationFg: "#ffffff", SurroundFg: "#ffffff", NoColor: true},
			wantConv: tcell.ColorDefault,
			wantSurr: tcell.ColorDefault,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.th.ConversationFgColor(); got != tc.wantConv {
				t.Errorf("ConversationFgColor = %v, want %v", got, tc.wantConv)
			}
			if got := tc.th.SurroundFgColor(); got != tc.wantSurr {
				t.Errorf("SurroundFgColor = %v, want %v", got, tc.wantSurr)
			}
		})
	}
}

// TestFgTag pins the tag spelling for a caller-resolved colour, including the
// opt-out: tcell.ColorDefault (what NO_COLOR resolves to) must leave the text
// untagged rather than emitting a tag that pins a colour over the terminal's
// own.
func TestFgTag(t *testing.T) {
	cases := []struct {
		name string
		c    tcell.Color
		want string
	}{
		{"resolved hex", tcell.GetColor("#7f6f00"), "[#7F6F00]Tool:[-]"},
		{"terminal default", tcell.ColorDefault, "Tool:"},
		{"unset", tcell.ColorReset, "Tool:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FgTag(tc.c, "Tool:"); got != tc.want {
				t.Errorf("FgTag(%v, %q) = %q, want %q", tc.c, "Tool:", got, tc.want)
			}
		})
	}
}
