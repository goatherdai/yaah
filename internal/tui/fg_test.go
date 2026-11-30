package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// TestPrimaryTextColorFollowsSurroundFg pins the tview global that carries
// untagged chrome: buildUI publishes the theme's surround_fg instead of a
// hardcoded white, which rendered every untagged chrome surface (input text,
// todo content, picker items, modal labels) white-on-white on a light
// surround. The global is seeded loud before each case and restored
// afterwards: without the seed a mutation that dropped the assignment would
// still see whatever the previous buildUI left behind (CI runs -shuffle=on).
func TestPrimaryTextColorFollowsSurroundFg(t *testing.T) {
	clearThemeEnv(t)
	saved := tview.Styles.PrimaryTextColor
	t.Cleanup(func() { tview.Styles.PrimaryTextColor = saved })

	cases := []struct {
		name   string
		mutate func(*colors.Theme)
		want   tcell.Color
	}{
		{"dark stays white", func(*colors.Theme) {}, tcell.GetColor("#ffffff")},
		{"light surround takes its foreground", func(th *colors.Theme) { *th = colors.NewLightTheme() }, tcell.GetColor("#333333")},
		{"no color leaves the terminal alone", func(th *colors.Theme) { th.NoColor = true }, tcell.ColorDefault},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tview.Styles.PrimaryTextColor = tcell.ColorRed
			th := colors.NewDarkTheme()
			tc.mutate(&th)
			newApp("test", th)
			if got := tview.Styles.PrimaryTextColor; got != tc.want {
				t.Errorf("Styles.PrimaryTextColor = %v, want the theme's surround_fg %v", got, tc.want)
			}
		})
	}
}

// TestTodoPaneInheritsSurroundFg pins the case the global exists for, at the
// painted-cell level: todo content carries no colour tag of its own, so its
// TextView captures Styles.PrimaryTextColor when buildUI constructs it — which
// only works because the assignment runs BEFORE the chrome is built. Moving it
// back beside the other globals at the end of buildUI leaves the loud seed red
// painted here.
func TestTodoPaneInheritsSurroundFg(t *testing.T) {
	clearThemeEnv(t)
	saved := tview.Styles.PrimaryTextColor
	tview.Styles.PrimaryTextColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimaryTextColor = saved })

	ui := newApp("test", colors.NewLightTheme())
	// Untagged content, the shape todo.Format produces for a plain item.
	ui.TodoPane.SetText("  write the test")

	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(sim.Fini)
	const w, h = 40, 8
	sim.SetSize(w, h)
	ui.TodoPane.SetRect(0, 0, w, h)
	ui.TodoPane.Draw(sim)
	sim.Show()

	want := ui.Theme.SurroundFgColor()
	if want == tcell.ColorDefault {
		t.Fatalf("fixture: light theme surround_fg resolved to the terminal default")
	}
	cells, cw, ch := sim.GetContents()
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			runes := cells[y*cw+x].Runes
			if len(runes) == 0 || runes[0] != 'w' {
				continue
			}
			if fg, _, _ := cells[y*cw+x].Style.Decompose(); fg != want {
				t.Errorf("todo cell (%d,%d) foreground = %v, want the surround fg %v", x, y, fg, want)
			}
			return
		}
	}
	t.Fatalf("the todo content row was not painted")
}
