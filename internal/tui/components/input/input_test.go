package input

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
)

// TestBuildPromptTextStyleFollowsSurroundFg pins the typed text to the
// theme's surround_fg. The prompt is untagged surround chrome, and the
// hardcoded white it used to carry was invisible on a light surround — the
// defect this field exists to close. The nil-theme fallback stays white, and
// NO_COLOR resolves to the terminal default, matching every other chrome
// consumer.
func TestBuildPromptTextStyleFollowsSurroundFg(t *testing.T) {
	dark := colors.NewDarkTheme()
	dark.SurroundFg = "#123456"
	light := colors.NewLightTheme()
	noColor := colors.NewDarkTheme()
	noColor.NoColor = true

	cases := []struct {
		name string
		th   *colors.Theme
		want tcell.Color
	}{
		{"theme foreground", &dark, tcell.GetColor("#123456")},
		{"light surround is dark", &light, tcell.GetColor("#333333")},
		{"no color leaves the terminal alone", &noColor, tcell.ColorDefault},
		{"nil theme keeps the white fallback", nil, tcell.ColorWhite},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildPrompt(tc.th).TextArea.GetTextStyle()
			fg, _, _ := got.Decompose()
			if fg != tc.want {
				t.Errorf("prompt text foreground = %v, want %v", fg, tc.want)
			}
		})
	}
}

// TestBuildPromptStylesSitOnSurround pins the prompt's style backgrounds to
// the theme's surround: a StyleDefault background (tcell.ColorDefault)
// punched the terminal's own background — black on most terminals — straight
// through the input's content row regardless of the theme. The placeholder
// foreground follows the theme's Dim (faded chrome, the field designated for
// placeholder text) instead of the hardcoded ColorGray — ANSI 8 (bright
// black), which many palettes render black. NO_COLOR and the nil theme keep
// the terminal's own background, matching every other chrome consumer.
func TestBuildPromptStylesSitOnSurround(t *testing.T) {
	dark := colors.NewDarkTheme()
	dark.SurroundBg = "#404050"
	dark.Dim = "#8080ff"
	noColor := colors.NewDarkTheme()
	noColor.NoColor = true

	cases := []struct {
		name     string
		th       *colors.Theme
		wantBg   tcell.Color
		wantPhFg tcell.Color
	}{
		{"theme background", &dark, tcell.GetColor("#404050"), tcell.GetColor("#8080ff")},
		{"no color leaves the terminal alone", &noColor, tcell.ColorDefault, tcell.ColorDefault},
		{"nil theme keeps the implicit look", nil, tcell.ColorDefault, tcell.ColorGray},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := BuildPrompt(tc.th)
			_, textBg, _ := p.TextArea.GetTextStyle().Decompose()
			if textBg != tc.wantBg {
				t.Errorf("prompt text background = %v, want %v", textBg, tc.wantBg)
			}
			phFg, phBg, _ := p.TextArea.GetPlaceholderStyle().Decompose()
			if phBg != tc.wantBg {
				t.Errorf("placeholder background = %v, want %v", phBg, tc.wantBg)
			}
			if phFg != tc.wantPhFg {
				t.Errorf("placeholder foreground = %v, want %v", phFg, tc.wantPhFg)
			}
		})
	}
}
