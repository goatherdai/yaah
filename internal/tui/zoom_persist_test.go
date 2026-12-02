package tui

// zoom_persist_test.go — Stage B of the zoom ladder (yaah-t1m8): the level
// survives a restart.
//
// Two seams are pinned here. The WRITE side: every successful level change is
// handed to the driver exactly once (both entry routes, :zoom and the
// accelerators), a no-op change is not a write, and a refused write costs the
// user nothing but a status line. The READ side: a level seeded at startup
// paints from the first frame — on cells, not on the field, because "the
// session reopens at the same detail" is an AC about what the user sees.

import (
	"errors"
	"strings"
	"sync"
	"testing"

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

// TestZoomPersist_FailedWriteKeepsTheLevel pins the failure contract: a config
// write that fails never undoes the level the user asked for, and it says so —
// silently losing the persistence is the dead-knob class one launch later.
func TestZoomPersist_FailedWriteKeepsTheLevel(t *testing.T) {
	ui := gateApp()
	ui.Hooks.OnZoom = func(int) error { return errors.New("disk on fire") }

	if !ui.HandleCommand(command.CmdZoom, "2") {
		t.Fatal(":zoom 2 was not consumed")
	}
	if got := ui.ZoomLevel(); got != colors.LevelDetail {
		t.Fatalf("a failed save left the level at %d, want the requested %d", got, colors.LevelDetail)
	}
	if !strings.Contains(ui.ephemeralMsg, "not saved") {
		t.Errorf("status line = %q, want it to report the failed save", ui.ephemeralMsg)
	}
	if !strings.Contains(ui.ephemeralMsg, "disk on fire") {
		t.Errorf("status line = %q, want the write error in it", ui.ephemeralMsg)
	}
	if !strings.Contains(ui.ephemeralMsg, "zoom 2 detail") {
		t.Errorf("status line = %q, want it to name the level that was kept", ui.ephemeralMsg)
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

// TestSetZoomLevel_FirstFrameShowsThePersistedLevel is the READ side of AC4,
// asserted on PAINTED CELLS: the indicator must show the seeded level on the
// very first frame, and the default rung must keep the row's pre-ladder shape
// (no tag) so a user who never zooms sees no new chrome.
func TestSetZoomLevel_FirstFrameShowsThePersistedLevel(t *testing.T) {
	t.Run("persisted level paints from the first frame", func(t *testing.T) {
		ui, paint := newPaintedUI(t)
		ui.SetZoomLevel(colors.LevelFull)

		if got := ui.ZoomLevel(); got != colors.LevelFull {
			t.Fatalf("ZoomLevel() = %d, want the seeded %d", got, colors.LevelFull)
		}
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "zoom 3 full") {
			t.Fatalf("the first frame did not paint the seeded level:\n%s", got)
		}
	})

	t.Run("persisted output rung paints its tag", func(t *testing.T) {
		ui, paint := newPaintedUI(t)
		ui.SetZoomLevel(colors.LevelOutput)
		if got := strings.Join(paint(), "\n"); !strings.Contains(got, "zoom 0 output") {
			t.Fatalf("the first frame did not paint level 0:\n%s", got)
		}
	})

	t.Run("default level paints no tag", func(t *testing.T) {
		ui, paint := newPaintedUI(t)
		ui.SetZoomLevel(colors.DefaultLevel)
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
		ui.SetZoomLevel(3)
		if got := saved(); len(got) != 0 {
			t.Fatalf("the startup seed saved %v: a launch read must never write back", got)
		}
	})
}
