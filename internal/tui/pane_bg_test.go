package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// TestConversationPaneIsTrueBlack pins the pane to true #000000, not ANSI
// ColorBlack: terminal themes may remap ANSI color 0 to a non-black shade
// (Ubuntu renders it purple-tinted). The global primitive background is
// deliberately set to a loud color first: the pane must read its fill from
// the theme, not from the surround it is built against. The sticky echo is
// chrome and carries the SURROUND instead (owner feedback, yaah-wuny).
func TestConversationPaneIsTrueBlack(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })
	ui := New("test")
	if bg := ui.pane.GetBackgroundColor(); bg != tcell.NewRGBColor(0, 0, 0) {
		t.Errorf("pane background = %v, want true black", bg)
	}
	if bg := ui.promptEcho.GetBackgroundColor(); bg != ui.Theme.SurroundColor() {
		t.Errorf("echo background = %v, want the surround %v", bg, ui.Theme.SurroundColor())
	}
}

// TestEmptyConversationBgStillPaintsBlack pins the consumer-side guard on the
// empty ConversationBg sentinel: an empty value resolves to tcell.ColorDefault,
// i.e. a transparent conversation pane — the 0.223.0 regression class. The
// sentinel stays legal to configure (an opt-out of the fill) but buildUI must
// never render it, so the pane falls back to true black.
func TestEmptyConversationBgStillPaintsBlack(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })

	th := colors.NewDarkTheme()
	th.ConversationBg = ""
	if got := th.ConversationColor(); got != tcell.ColorDefault {
		t.Fatalf("fixture: empty ConversationBg resolved to %v, want tcell.ColorDefault", got)
	}

	ui := newApp("test", th)
	if bg := ui.pane.GetBackgroundColor(); bg != tcell.NewRGBColor(0, 0, 0) {
		t.Errorf("pane background = %v, want true black: the sentinel must not render the conversation transparent", bg)
	}
	if bg := ui.promptEcho.GetBackgroundColor(); bg != th.SurroundColor() {
		t.Errorf("echo background = %v, want the surround %v (the pin is chrome, unaffected by the conversation sentinel)", bg, th.SurroundColor())
	}
}

// TestLoadedThemeHonoursGuards pins that a theme loaded from a YAML file
// reaches the same construction-time guards as an environment theme: an empty
// conversation_bg still paints true black, and a configured surround_bg still
// reaches the echoed pin (the pin is chrome, unaffected by the conversation
// sentinel).
func TestLoadedThemeHonoursGuards(t *testing.T) {
	clearThemeEnv(t)
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })

	path := filepath.Join(t.TempDir(), "t.yml")
	if err := os.WriteFile(path, []byte("conversation_bg: \"\"\nsurround_bg: \"#010203\"\n"), 0o644); err != nil {
		t.Fatalf("write theme: %v", err)
	}
	th, err := colors.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ui := NewWithTheme("test", th)
	if bg := ui.pane.GetBackgroundColor(); bg != tcell.NewRGBColor(0, 0, 0) {
		t.Errorf("pane background = %v, want true black for the empty sentinel", bg)
	}
	want := tcell.NewRGBColor(1, 2, 3)
	if got := ui.Theme.SurroundColor(); got != want {
		t.Errorf("SurroundColor = %v, want #010203 from the loaded theme", got)
	}
	if bg := ui.promptEcho.GetBackgroundColor(); bg != want {
		t.Errorf("echo background = %v, want the loaded surround %v", bg, want)
	}
}

// TestLoadedThemeNoColorLeavesTerminalAlone pins the NO_COLOR interplay on a
// loaded theme: even with an explicit surround_bg, NO_COLOR resolves the
// surround to the terminal default, so buildUI publishes the default.
func TestLoadedThemeNoColorLeavesTerminalAlone(t *testing.T) {
	clearThemeEnv(t)
	// Seed the global to a loud value and restore it: without the seed this
	// assertion is satisfied by whatever a prior test left behind (under
	// -shuffle=on that is leakage, not a pass), and a mutation that removes
	// buildUI's assignment would still be green.
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })

	t.Setenv("NO_COLOR", "1")
	path := filepath.Join(t.TempDir(), "t.yml")
	if err := os.WriteFile(path, []byte("surround_bg: \"#010203\"\n"), 0o644); err != nil {
		t.Fatalf("write theme: %v", err)
	}
	th, err := colors.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !th.NoColor {
		t.Fatal("fixture: NO_COLOR should set NoColor on the loaded theme")
	}
	ui := NewWithTheme("test", th)
	if got := ui.Theme.SurroundColor(); got != tcell.ColorDefault {
		t.Errorf("SurroundColor = %v, want tcell.ColorDefault under NO_COLOR", got)
	}
	if got := tview.Styles.PrimitiveBackgroundColor; got != tcell.ColorDefault {
		t.Errorf("PrimitiveBackgroundColor = %v, want tcell.ColorDefault under NO_COLOR", got)
	}
}
