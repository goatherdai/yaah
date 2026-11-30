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
