package yaah

// tui_zoom_test.go — Stage B of the transcript zoom ladder (yaah-t1m8, AC4:
// the level survives a restart).
//
// Two halves. The RESOLVER: ui.zoom read at TUI startup, clamped into the
// ladder rather than failing the launch (a display preference must never block
// a session, unlike a theme). The ROUND TRIP: a level change driven through the
// App's real command handler writes the config file, a fresh config.Load reads
// it back, the resolver returns it, and a new App paints it — on cells, because
// "survives restart" is an AC about what the user sees on the next launch.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/tui"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/command"
)

func TestResolveTUIZoom(t *testing.T) {
	tests := []struct {
		name string
		cfg  *config.Config
		want int
	}{
		{"nil config opens at the default", nil, colors.DefaultLevel},
		{"output rung", &config.Config{UI: config.UIConfig{Zoom: colors.LevelOutput}}, colors.LevelOutput},
		{"summary rung", &config.Config{UI: config.UIConfig{Zoom: colors.LevelSummary}}, colors.LevelSummary},
		{"detail rung", &config.Config{UI: config.UIConfig{Zoom: colors.LevelDetail}}, colors.LevelDetail},
		{"full rung", &config.Config{UI: config.UIConfig{Zoom: colors.LevelFull}}, colors.LevelFull},
		// Rung 4 is retired (yaah-fhot): a config file that still holds it — an
		// older build wrote it, or someone hand-edited it — opens at the ladder's
		// top rather than on a rung the UI does not offer.
		{"a retired rung opens at the top", &config.Config{UI: config.UIConfig{Zoom: colors.LevelEverything}}, colors.LevelFull},
		// Out of range CLAMPS instead of falling back: the ladder already
		// treats "one step past the top" as a no-op, and a level below the
		// bottom still means "the least detail there is". A hand-edited number
		// is not worth refusing a session over.
		{"below the ladder clamps to the bottom rung", &config.Config{UI: config.UIConfig{Zoom: -1}}, colors.LevelOutput},
		{"above the ladder clamps to the top rung", &config.Config{UI: config.UIConfig{Zoom: 9}}, colors.LevelFull},
		// The zero-value caveat, pinned rather than left to be discovered: zoom
		// 0 is a REAL rung, so a Config that never went through Load carries
		// "output", not the default. Production reads only loaded configs.
		{"a hand-built config reads its zero value as rung 0", &config.Config{}, colors.LevelOutput},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveTUIZoom(tt.cfg); got != tt.want {
				t.Errorf("resolveTUIZoom = %d, want %d", got, tt.want)
			}
		})
	}

	t.Run("a config file without ui.zoom opens at the default", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("YAAH_HOME", home)
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("editor: vim\n"), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		cfg, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got := resolveTUIZoom(cfg); got != colors.DefaultLevel {
			t.Errorf("resolveTUIZoom = %d, want the default %d (Load seeds it)", got, colors.DefaultLevel)
		}
	})
}

// paintZoomRows draws the app onto a simulated screen and returns the painted
// cells joined into one string. AC4 says the level survives a restart, which is
// only true if the NEW session paints it — so the assertion is on cells, never
// on App.ZoomLevel() (the dead-knob discipline: a field read would stay green
// with the indicator deleted). internal/tui/append_render_test.go's newPaintedUI
// is the in-package twin of this helper.
func paintZoomRows(t *testing.T, app *tui.App) string {
	t.Helper()
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(sim.Fini)
	sim.SetSize(120, 40)
	app.Root.SetRect(0, 0, 120, 40)
	app.Root.Draw(sim)
	sim.Show()
	cells, w, _ := sim.GetContents()
	var b strings.Builder
	for i, c := range cells {
		if i > 0 && i%w == 0 {
			b.WriteByte('\n')
		}
		if len(c.Runes) == 0 {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(c.Runes[0])
	}
	return b.String()
}

// TestZoomPersistence_RoundTrip is AC4 end to end, on a temp config: change the
// level through the real handler, watch it land in the file (keeping the rest of
// the file), reload, resolve, and paint a fresh App.
func TestZoomPersistence_RoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	path := filepath.Join(home, "config.yaml")
	seed := "# hand-written — keep me\neditor: vim\nui:\n  zoom: 1   # transcript detail\n"
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := resolveTUIZoom(cfg); got != colors.LevelSummary {
		t.Fatalf("resolveTUIZoom = %d, want the seeded 1", got)
	}

	app := tui.New("test")
	wireZoomPersistence(app, cfg)

	if !app.HandleCommand(command.CmdZoom, "3") {
		t.Fatal(":zoom 3 was not consumed")
	}
	if got := app.ZoomLevel(); got != colors.LevelFull {
		t.Fatalf("level = %d, want %d", got, colors.LevelFull)
	}

	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	for _, want := range []string{"zoom: 3", "# hand-written — keep me", "editor: vim", "# transcript detail"} {
		if !strings.Contains(string(written), want) {
			t.Fatalf("the zoom save lost %q:\n%s", want, written)
		}
	}

	// A restart: fresh load, resolve, and a NEW app.
	reloaded, err := config.Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := resolveTUIZoom(reloaded); got != colors.LevelFull {
		t.Fatalf("after restart resolveTUIZoom = %d, want %d", got, colors.LevelFull)
	}

	restarted := tui.New("test")
	wireZoomPersistence(restarted, reloaded)
	if got := restarted.ZoomLevel(); got != colors.LevelFull {
		t.Fatalf("the restarted session opened at level %d, want %d", got, colors.LevelFull)
	}
	if painted := paintZoomRows(t, restarted); !strings.Contains(painted, "Zoom: 3 full") {
		t.Fatalf("the restarted session did not PAINT the persisted level:\n%s", painted)
	}

	// And the control: an app whose config still says the default paints the
	// DEFAULT row, not the level above — so the assertion above cannot pass on a
	// constant. The info pane row is always visible (yaah-p4p5), so the control
	// pins that it names the default rung rather than vanishing.
	if err := config.SetUIZoom(path, colors.DefaultLevel); err != nil {
		t.Fatalf("SetUIZoom back to the default: %v", err)
	}
	def, err := config.Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	plain := tui.New("test")
	wireZoomPersistence(plain, def)
	if painted := paintZoomRows(t, plain); !strings.Contains(painted, "Zoom: 1 summary") || strings.Contains(painted, "Zoom: 3 full") {
		t.Fatalf("the default level did not paint its own Zoom row:\n%s", painted)
	}
}

// TestWireZoomPersistence pins the composition root's zoom wiring. runTUI's
// wiring is now one call to this helper, and the helper is what this test
// drives: the round trip below used to hand-reproduce the two statements, which
// stayed green with the wiring deleted from production. Both halves are
// load-bearing — a seeded app with no sink forgets every change, a sink with no
// seed launches at the default.
func TestWireZoomPersistence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	path := filepath.Join(home, "config.yaml")
	if err := os.WriteFile(path, []byte("editor: vim\nui:\n  zoom: 2\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	app := tui.New("test")
	wireZoomPersistence(app, cfg)

	// The seed: the session opens at the persisted level, and paints it.
	if got := app.ZoomLevel(); got != colors.LevelDetail {
		t.Fatalf("level after wiring = %d, want the persisted %d", got, colors.LevelDetail)
	}
	if painted := paintZoomRows(t, app); !strings.Contains(painted, "Zoom: 2 detail") {
		t.Fatalf("the wired app did not paint the persisted level:\n%s", painted)
	}

	// The sink: a later change goes through config.ConfigPath + SetUIZoom, with
	// no hand-written closure in the loop.
	if !app.HandleCommand(command.CmdZoom, "3") {
		t.Fatal(":zoom 3 was not consumed")
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(written), "zoom: 3") || !strings.Contains(string(written), "editor: vim") {
		t.Fatalf("the wired sink did not write through ConfigPath:\n%s", written)
	}
	reloaded, err := config.Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := resolveTUIZoom(reloaded); got != colors.LevelFull {
		t.Fatalf("the next launch resolves %d, want %d", got, colors.LevelFull)
	}
}

// TestUIZoomBoundsMatchTheLadder pins the DUPLICATED ladder bounds.
// internal/config is a leaf the TUI imports, so it cannot name colors.MaxLevel
// and spells the range as data (config.ClampUIZoom); the TUI clamps with the
// ladder itself (colors.ClampLevel). Duplicated bounds drift silently — the
// config layer would keep honouring a rung the ladder had retired, or fold a
// legal rung away — so the two are asserted against each other here, the one
// package that imports both.
func TestUIZoomBoundsMatchTheLadder(t *testing.T) {
	for level := colors.LevelOutput; level <= colors.MaxLevel; level++ {
		if got := config.ClampUIZoom(level); got != level {
			t.Errorf("ClampUIZoom(%d) = %d: a rung the ladder offers must survive the config read", level, got)
		}
		if got := colors.ClampLevel(level); got != level {
			t.Errorf("ClampLevel(%d) = %d: the ladder folded a rung it names", level, got)
		}
	}
	if got := config.ClampUIZoom(colors.LevelEverything); got != colors.MaxLevel {
		t.Errorf("ClampUIZoom(%d) = %d, want the ladder's top %d (the retired rung must not reopen)",
			colors.LevelEverything, got, colors.MaxLevel)
	}
	if got := config.ClampUIZoom(9); got != colors.MaxLevel {
		t.Errorf("ClampUIZoom(9) = %d, want %d", got, colors.MaxLevel)
	}
	if got := config.ClampUIZoom(-1); got != colors.LevelOutput {
		t.Errorf("ClampUIZoom(-1) = %d, want %d", got, colors.LevelOutput)
	}
}
