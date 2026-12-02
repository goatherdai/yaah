package tui

// zoom_persist_test.go — Stage B of the zoom ladder (yaah-t1m8): the level
// survives a restart.
//
// Pinned here. The WRITE side: every successful level change is handed to the
// driver exactly once (both entry routes, :zoom and the accelerators), a no-op
// change is not a write, the painted frame does not wait on the write, and a refused
// write costs the user nothing but a status line. The READ side: a level seeded
// at startup paints on the FIRST frame — on cells, not on the field, because
// "the session reopens at the same detail" is an AC about what the user sees.

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/command"
)

// zoomRecorder installs an OnZoom sink that records the levels it is asked to
// save. The TUI calls it on the test goroutine (HandleCommand and the key
// capture run inline here), but the mutex keeps the recorder honest if a future
// driver path calls it from the UI loop.
func zoomRecorder(ui *App) func() []int {
	var mu sync.Mutex
	var saved []int
	ui.Hooks.OnZoom = func(level int) error {
		mu.Lock()
		defer mu.Unlock()
		saved = append(saved, level)
		return nil
	}
	return func() []int {
		mu.Lock()
		defer mu.Unlock()
		return append([]int(nil), saved...)
	}
}

// TestZoomPersist_OnEverySuccessfulChange pins the write contract: one save per
// real change, in order, from both routes — and no save at all when the level
// did not move (a clamped step at either end, a repeated jump, a refused
// argument).
func TestZoomPersist_OnEverySuccessfulChange(t *testing.T) {
	ui := gateApp()
	saved := zoomRecorder(ui)

	steps := []struct {
		name string
		run  func()
		want []int
	}{
		{"a jump saves once", func() { ui.HandleCommand(command.CmdZoom, "3") }, []int{3}},
		{"a repeated jump saves nothing", func() { ui.HandleCommand(command.CmdZoom, "3") }, []int{3}},
		{"zoom in saves the new level", func() {
			ui.globalInputCapture(tcell.NewEventKey(tcell.KeyCtrlG, 0, tcell.ModNone))
		}, []int{3, 4}},
		{"a clamped zoom in saves nothing", func() {
			ui.globalInputCapture(tcell.NewEventKey(tcell.KeyCtrlG, 0, tcell.ModNone))
		}, []int{3, 4}},
		{"zoom out saves the new level", func() {
			ui.globalInputCapture(tcell.NewEventKey(tcell.KeyCtrlN, 0, tcell.ModNone))
		}, []int{3, 4, 3}},
		{"stepping out saves", func() { ui.HandleCommand(command.CmdZoom, "out") }, []int{3, 4, 3, 2}},
		{"a refused argument saves nothing", func() { ui.HandleCommand(command.CmdZoom, "9") }, []int{3, 4, 3, 2}},
		{"bare report saves nothing", func() { ui.HandleCommand(command.CmdZoom, "") }, []int{3, 4, 3, 2}},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			step.run()
			got := saved()
			if len(got) != len(step.want) {
				t.Fatalf("saves = %v, want %v (level is now %d)", got, step.want, ui.ZoomLevel())
			}
			for i := range got {
				if got[i] != step.want[i] {
					t.Fatalf("saves = %v, want %v", got, step.want)
				}
			}
		})
	}
}

// TestZoomPersist_NewLevelIsPaintedBeforeTheWrite pins the ORDER inside a level
// change against the REAL draw cycle: by the time the save is attempted, the new
// level is already on the screen.
//
// The order is not self-evident from the code and an earlier version of this
// test proved nothing about production: it painted the screen from inside the
// sink, which only showed that refreshMessages had rebuilt the rows. tview
// paints once per handled event, AFTER the callback returns, so the synchronous
// write (temp file, fsync, rename) still sat between the keypress and the
// visible change — on a slow disk the transcript did not move until the disk
// was done. Here the loop is the real one, the sink BLOCKS, and the cells are
// read while it is still blocked: whatever they show at that instant is what
// the user sees with the write still in flight.
func TestZoomPersist_NewLevelIsPaintedBeforeTheWrite(t *testing.T) {
	ui := New("test")
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(sim.Fini)
	sim.SetSize(120, 40)

	// One Ctrl+G from the rung a fresh session opens at.
	want := colors.DefaultLevel + 1

	entered := make(chan int, 1)
	release := make(chan struct{})
	saved := make(chan int, 1)
	var releaseOnce sync.Once
	releaseSink := func() { releaseOnce.Do(func() { close(release) }) }
	ui.Hooks.OnZoom = func(level int) error {
		entered <- level
		<-release
		saved <- level
		return nil
	}

	ui.App.SetScreen(sim)
	runErr := make(chan error, 1)
	go func() { runErr <- ui.App.Run() }()
	t.Cleanup(func() {
		// Unblock the sink first: a Fatalf between "sink entered" and the
		// release would otherwise park the UI goroutine in the sink forever
		// and Stop() would wait on a loop it cannot reach. Cleanups are LIFO,
		// so this runs before the screen is finalized above.
		releaseSink()
		ui.App.Stop()
		select {
		case err := <-runErr:
			if err != nil {
				t.Errorf("event loop: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the event loop did not return after Stop()")
		}
	})

	// The keypress below must not race the app's startup: a serviced no-op
	// proves the loop is running.
	loopBarrier(t, ui, "the app never started")

	// The user action, through the real event loop: one Ctrl+G keypress.
	sim.InjectKey(tcell.KeyCtrlG, 0, tcell.ModNone)

	select {
	case level := <-entered:
		if level != want {
			t.Fatalf("the sink was asked to save level %d, want %d", level, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the keypress never reached the sink: the level change did not run through the live loop")
	}

	// WHILE the write is in flight: read the painted cells. GetContents is the
	// physical buffer the last Show() flushed, and the UI goroutine is parked
	// in the sink, so nothing is drawing over it right now.
	if got := flushedText(sim, 120, 40); !strings.Contains(got, zoomStatus(want)) {
		t.Fatalf("while the save was still blocked the screen did not show the new level %q — the write gates the paint:\n%s", zoomStatus(want), got)
	}

	releaseSink()
	select {
	case level := <-saved:
		if level != want {
			t.Fatalf("the save landed with level %d, want %d", level, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the blocked save never completed after the sink was released")
	}

	// And the loop's own post-callback draw lands too: the barrier proves the
	// frame carrying this change was flushed before the cells are read.
	loopBarrier(t, ui, "the loop stopped servicing updates after the release")
	if got := flushedText(sim, 120, 40); !strings.Contains(got, zoomStatus(want)) {
		t.Fatalf("after the save the screen lost the new level %q:\n%s", zoomStatus(want), got)
	}
}

// loopBarrier waits until the running tview loop has serviced a queued no-op.
// QueueUpdate returns only once the event loop has run the callback, so its
// return proves the loop is alive and that every draw queued ahead of it has
// been flushed. The timeout turns a wedged loop into a named failure instead of
// letting the test binary's own deadline report it.
func loopBarrier(t *testing.T, ui *App, what string) {
	t.Helper()
	serviced := make(chan struct{})
	go func() {
		ui.App.QueueUpdate(func() {})
		close(serviced)
	}()
	select {
	case <-serviced:
	case <-time.After(10 * time.Second):
		t.Fatalf("the event loop never serviced a queued no-op: %s", what)
	}
}

// TestZoomPersist_FailedWriteKeepsTheLevel pins the failure contract: a config
// write that fails never undoes the level the user asked for, and it says so on
// the status line — silently losing the persistence is the dead-knob class one
// launch later.
//
// The assertion is on PAINTED CELLS, not on App.ephemeralMsg: a field read would
// stay green with the status line's rendering deleted, which is exactly how a
// "we tell the user" claim rots into a comment.
func TestZoomPersist_FailedWriteKeepsTheLevel(t *testing.T) {
	oldTTL := ephemeralTTL
	ephemeralTTL = time.Hour // keep the auto-clear timer out of the way
	t.Cleanup(func() { ephemeralTTL = oldTTL })

	ui, _ := newPaintedUI(t)
	ui.Hooks.OnZoom = func(int) error { return errors.New("disk on fire") }

	if !ui.HandleCommand(command.CmdZoom, "2") {
		t.Fatal(":zoom 2 was not consumed")
	}
	if got := ui.ZoomLevel(); got != colors.LevelDetail {
		t.Fatalf("a failed save left the level at %d, want the requested %d", got, colors.LevelDetail)
	}

	painted := paintInfoPane(t, ui)
	if !strings.Contains(painted, "not saved") {
		t.Errorf("the info pane does not report the failed save:\n%s", painted)
	}
	if !strings.Contains(painted, "disk on fire") {
		t.Errorf("the info pane does not carry the write error:\n%s", painted)
	}
	if !strings.Contains(painted, "zoom 2 detail") {
		t.Errorf("the info pane does not name the level that was kept:\n%s", painted)
	}
}

// TestZoomPersist_NilHookIsNotAnError keeps embedders safe: a session that
// wires no sink (tests, ACP, a bare App) changes levels exactly as before.
func TestZoomPersist_NilHookIsNotAnError(t *testing.T) {
	ui := gateApp()
	if !ui.HandleCommand(command.CmdZoom, "3") {
		t.Fatal(":zoom 3 with no OnZoom sink was not consumed")
	}
	if got := ui.ZoomLevel(); got != colors.LevelFull {
		t.Fatalf("level = %d, want %d", got, colors.LevelFull)
	}
	if ui.ephemeralMsg != "" {
		t.Errorf("status line = %q, want empty (nothing to report without a sink)", ui.ephemeralMsg)
	}
}

// paintInfoPane draws the info pane — the widget the status line lives in — onto
// a simulated screen wide enough for a whole message, and returns the painted
// text. The App's laid-out pane is ~24 cells wide, which truncates the status to
// "zoom 2 detail — not", so the pane is painted at its own wide rect: the text
// still comes from renderInfoPane, i.e. from the production status-line path, so
// a deleted render leaves these cells empty.
func paintInfoPane(t *testing.T, ui *App) string {
	t.Helper()
	const w, h = 120, 20
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(sim.Fini)
	sim.SetSize(w, h)
	ui.InfoPane.SetRect(0, 0, w, h)
	ui.InfoPane.Draw(sim)
	sim.Show()
	return flushedText(sim, w, h)
}

// flushedText renders a simulation screen's physical buffer — the cells the last
// Show() flushed, i.e. what the terminal is showing — as text rows, without
// drawing anything itself.
func flushedText(sim tcell.SimulationScreen, w, h int) string {
	cells, width, _ := sim.GetContents()

	var b strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*width + x
			if i >= len(cells) || len(cells[i].Runes) == 0 {
				b.WriteRune(' ')
				continue
			}
			b.WriteRune(cells[i].Runes[0])
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// newUnpaintedUI is newPaintedUI without its construction-time Draw. The seed
// has to land before the FIRST paint for "no flash of the default" to be a real
// claim, so the test owns that first Draw: newPaintedUI already drew once, which
// makes its paint() a re-draw that would pass whatever the seed did.
func newUnpaintedUI(t *testing.T) (*App, func() []string) {
	t.Helper()
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(sim.Fini)
	sim.SetSize(120, 40)
	ui := New("test")
	ui.Root.SetRect(0, 0, 120, 40)
	return ui, func() []string { return paintScreen(t, ui, sim, 40) }
}

// TestSeedZoomLevel_FirstFrameShowsThePersistedLevel is the READ side of AC4,
// asserted on the very FIRST paint: the indicator must show the seeded level
// before anything else has drawn, and the default rung must keep the row's
// pre-ladder shape (no tag) so a user who never zooms sees no new chrome.
func TestSeedZoomLevel_FirstFrameShowsThePersistedLevel(t *testing.T) {
	t.Run("persisted level paints on the first frame", func(t *testing.T) {
		ui, paint := newUnpaintedUI(t)
		ui.SeedZoomLevel(colors.LevelFull)

		// The App's first Draw ever: no earlier paint can have produced this.
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "zoom 3 full") {
			t.Fatalf("the first frame did not paint the seeded level:\n%s", got)
		}
	})

	t.Run("persisted output rung paints its tag", func(t *testing.T) {
		ui, paint := newUnpaintedUI(t)
		ui.SeedZoomLevel(colors.LevelOutput)
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "zoom 0 output") {
			t.Fatalf("the first frame did not paint level 0:\n%s", got)
		}
	})

	// The control: the same first frame paints no tag until a seed lands, and a
	// DIFFERENT rung's tag then appears — so the assertions above cannot be
	// passing on a constant.
	t.Run("an unseeded first frame carries no tag", func(t *testing.T) {
		ui, paint := newUnpaintedUI(t)
		if got := strings.Join(paint(), "\n"); strings.Contains(got, "zoom ") {
			t.Fatalf("an unseeded app painted a zoom tag:\n%s", got)
		}
		ui.SeedZoomLevel(colors.LevelDetail)
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "zoom 2 detail") {
			t.Fatalf("the seeded level never reached the screen:\n%s", got)
		}
	})

	t.Run("the default level paints no tag", func(t *testing.T) {
		ui, paint := newUnpaintedUI(t)
		ui.SeedZoomLevel(colors.DefaultLevel)
		if got := ui.ZoomLevel(); got != colors.DefaultLevel {
			t.Fatalf("ZoomLevel() = %d, want the default %d", got, colors.DefaultLevel)
		}
		if got := strings.Join(paint(), "\n"); strings.Contains(got, "zoom ") {
			t.Fatalf("the default level painted a zoom tag:\n%s", got)
		}
	})

	t.Run("seeding is not a change and never persists", func(t *testing.T) {
		ui := gateApp()
		saved := zoomRecorder(ui)
		ui.SeedZoomLevel(3)
		if got := saved(); len(got) != 0 {
			t.Fatalf("the startup seed saved %v: a launch read must never write back", got)
		}
	})
}
