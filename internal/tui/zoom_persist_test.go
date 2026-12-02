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
	"strconv"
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

	// The walk starts at the DETAIL rung, not at the top: the ladder ends at
	// "full" (3), so a zoom-in from 3 is the clamped step (yaah-fhot retired rung
	// 4), and starting there would make "zoom in saves" and "a clamped zoom in
	// saves nothing" the same case.
	steps := []struct {
		name string
		run  func()
		want []int
	}{
		{"a jump saves once", func() { ui.HandleCommand(command.CmdZoom, "2") }, []int{2}},
		{"a repeated jump saves nothing", func() { ui.HandleCommand(command.CmdZoom, "2") }, []int{2}},
		{"zoom in saves the new level", func() {
			ui.globalInputCapture(tcell.NewEventKey(tcell.KeyCtrlG, 0, tcell.ModNone))
		}, []int{2, 3}},
		{"a clamped zoom in saves nothing", func() {
			ui.globalInputCapture(tcell.NewEventKey(tcell.KeyCtrlG, 0, tcell.ModNone))
		}, []int{2, 3}},
		{"zoom out saves the new level", func() {
			ui.globalInputCapture(tcell.NewEventKey(tcell.KeyCtrlN, 0, tcell.ModNone))
		}, []int{2, 3, 2}},
		{"stepping out saves", func() { ui.HandleCommand(command.CmdZoom, "out") }, []int{2, 3, 2, 1}},
		{"a refused argument saves nothing", func() { ui.HandleCommand(command.CmdZoom, "9") }, []int{2, 3, 2, 1}},
		{"bare report saves nothing", func() { ui.HandleCommand(command.CmdZoom, "") }, []int{2, 3, 2, 1}},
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

	// WHILE the write is in flight: read what the pane is showing. The UI
	// goroutine is parked in the sink, so nothing can rebuild the pane now.
	//
	// The observable here is the info pane's TEXT (the level's only indicator,
	// yaah-p4p5), not a region of the simulation buffer. This app runs the REAL
	// loop, and its first frames lay the pane out at the screen's initial size
	// before the test's resize settles, so the pane's deepest "yaah" row can be
	// clipped in the buffer at the instant the sink blocks — a painted-region
	// assertion would then fail a correct render for layout reasons that have
	// nothing to do with the write ordering this test pins. The paint ordering
	// itself is production's: persistZoom calls ForceDraw BEFORE the sink.
	wantRow := "Zoom: " + strconv.Itoa(want) + " " + colors.LevelName(want)
	staleRow := "Zoom: " + strconv.Itoa(colors.DefaultLevel) + " " + colors.LevelName(colors.DefaultLevel)
	if pane := ui.InfoPane.GetText(true); !strings.Contains(pane, wantRow) {
		t.Fatalf("while the save was still blocked the pane did not show the new level %q — the write gates the paint:\n%s", wantRow, pane)
	} else if strings.Contains(pane, staleRow) {
		t.Fatalf("while the save was still blocked the pane still showed the old level %q:\n%s", staleRow, pane)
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
	if pane := ui.InfoPane.GetText(true); !strings.Contains(pane, wantRow) {
		t.Fatalf("after the save the pane lost the new level %q:\n%s", wantRow, pane)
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
// The assertion is on the DEFAULT layout's painted cells — 120x40, the info pane
// exactly as the App lays it out (24 cells, 22 of text), no widening. That is the
// frame the user is looking at when they press the key, and it is the frame the
// first version of this test dodged: it painted the pane at its own wide rect,
// which hid the fact that the status line was clipped to "zoom 2 detail — not"
// at the pane edge AND pushed off the bottom by the sections above it — both the
// failure and its cause invisible (PR #622 review).
func TestZoomPersist_FailedWriteKeepsTheLevel(t *testing.T) {
	oldTTL := ephemeralTTL
	ephemeralTTL = time.Hour // keep the auto-clear timer out of the way
	t.Cleanup(func() { ephemeralTTL = oldTTL })

	ui, paint := newPaintedUI(t)
	// The error shape the driver really hands back: cmd/yaah's sink returns
	// config.SetUIZoom's error, and every write failure out of it carries the
	// `write config:` prefix.
	ui.Hooks.OnZoom = func(int) error { return errors.New("write config: disk full") }

	if !ui.HandleCommand(command.CmdZoom, "2") {
		t.Fatal(":zoom 2 was not consumed")
	}
	if got := ui.ZoomLevel(); got != colors.LevelDetail {
		t.Fatalf("a failed save left the level at %d, want the requested %d", got, colors.LevelDetail)
	}

	// The whole sentence, in the pane's own cells: the level that was kept, the
	// fact that it was not saved, and the cause. A clipping render cannot
	// reassemble it — it loses either the tail (the cause) or the entire block
	// (sections above it fill the pane's rows).
	painted := infoPaneText(t, ui, paint())
	for _, want := range []string{
		zoomStatus(colors.LevelDetail),
		"— not saved: write config: disk full",
	} {
		if !strings.Contains(painted, want) {
			t.Errorf("the default layout's info pane does not show %q — the failed save is not reported:\n%s", want, painted)
		}
	}
}

// infoPaneText reassembles the painted info pane into one line: only the pane's
// OWN cells are read (the rect the App laid out for it, border columns removed)
// and its rows are joined with single spaces, so a wrapped status line reads as
// the sentence it is. The assertions built on it therefore fail both when the
// message is cut at the pane edge and when it is pushed out of the pane's rows
// entirely — the two ways the old single-line render lost it.
func infoPaneText(t *testing.T, ui *App, rows []string) string {
	t.Helper()
	x, y, w, h := ui.InfoPane.GetRect()
	if w <= 2 || h <= 2 {
		t.Fatalf("the info pane was not laid out by the App: rect %dx%d", w, h)
	}
	lines := make([]string, 0, h)
	for row := y + 1; row < y+h-1 && row < len(rows); row++ {
		line := []rune(rows[row])
		if x+1 >= len(line) {
			continue
		}
		end := min(x+w-1, len(line))
		lines = append(lines, string(line[x+1:end]))
	}
	return strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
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
// asserted on the very FIRST paint: the info pane's "Zoom:" row — the ladder's
// only indicator (yaah-p4p5) — must name the seeded level before anything else
// has drawn. The row is painted at every level including the default, so the
// control cases assert the DEFAULT name rather than an absence of chrome.
func TestSeedZoomLevel_FirstFrameShowsThePersistedLevel(t *testing.T) {
	t.Run("persisted level paints on the first frame", func(t *testing.T) {
		ui, paint := newUnpaintedUI(t)
		ui.SeedZoomLevel(colors.LevelFull)

		// The App's first Draw ever: no earlier paint can have produced this.
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "Zoom: 3 full") {
			t.Fatalf("the first frame did not paint the seeded level:\n%s", got)
		}
	})

	t.Run("persisted output rung paints its row", func(t *testing.T) {
		ui, paint := newUnpaintedUI(t)
		ui.SeedZoomLevel(colors.LevelOutput)
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "Zoom: 0 output") {
			t.Fatalf("the first frame did not paint level 0:\n%s", got)
		}
	})

	// The retired rung folds to the ladder's top: a config an older build
	// wrote (or a hand-edit) must open at full, never on a rung the UI no
	// longer offers (yaah-fhot). This pins SeedZoomLevel's defensive clamp.
	t.Run("a retired rung seeds at the top", func(t *testing.T) {
		ui, paint := newUnpaintedUI(t)
		ui.SeedZoomLevel(colors.LevelEverything)
		if got := ui.ZoomLevel(); got != colors.LevelFull {
			t.Fatalf("ZoomLevel() = %d, want the ladder's top %d", got, colors.LevelFull)
		}
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "Zoom: 3 full") {
			t.Fatalf("the first frame did not fold the retired rung to full:\n%s", got)
		}
	})

	// The control: the same first frame names the DEFAULT level until a seed
	// lands, and a DIFFERENT level's row then appears — so the assertions above
	// cannot be passing on a constant.
	t.Run("an unseeded first frame names the default level", func(t *testing.T) {
		ui, paint := newUnpaintedUI(t)
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "Zoom: 1 summary") {
			t.Fatalf("an unseeded app did not name the default level:\n%s", got)
		}
		ui.SeedZoomLevel(colors.LevelDetail)
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "Zoom: 2 detail") {
			t.Fatalf("the seeded level never reached the screen:\n%s", got)
		}
	})

	t.Run("the default level names itself", func(t *testing.T) {
		ui, paint := newUnpaintedUI(t)
		ui.SeedZoomLevel(colors.DefaultLevel)
		if got := ui.ZoomLevel(); got != colors.DefaultLevel {
			t.Fatalf("ZoomLevel() = %d, want the default %d", got, colors.DefaultLevel)
		}
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "Zoom: 1 summary") {
			t.Fatalf("the default level's row is missing (the owner wants it visible at every level):\n%s", got)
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
