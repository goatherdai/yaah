package tui

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
)

// zoom_render_test.go — the zoom ladder's acceptance criterion 2: a level
// change is ONE key action and it must stay typable, i.e. every keystroke is
// echoed within the frame budget even while level changes rebuild the painted
// window.
//
// TestInputEchoDuringLevelChanges is the level-change variant of
// TestInputEchoDuringRenderStorm (render_gate_test.go): same simulation-screen
// loop, same 175-turn session scale, same budget shape (renders × oneRender +
// slack) — only the storm's work differs. Instead of forcing bare repaints it
// drives Ctrl+G / Ctrl+N, so the queued work is exactly what the operator's own
// keypress queues: a full window rebuild at a new level. If a level change ever
// stopped being O(window) — if it walked every item, or re-wrapped the whole
// transcript — the echo latency would breach this budget.

// TestZoomKey_IsOneKeyAction pins the "one key action" half: a single Ctrl+G or
// Ctrl+N event, consumed by the global capture, steps the ladder. No chord, no
// two-step confirmation.
func TestZoomKey_IsOneKeyAction(t *testing.T) {
	ui := gateApp()
	before := ui.ZoomLevel()
	if ev := ui.globalInputCapture(tcell.NewEventKey(tcell.KeyCtrlG, 0, tcell.ModNone)); ev != nil {
		t.Fatal("Ctrl+G was not consumed")
	}
	if got := ui.ZoomLevel(); got != before+1 {
		t.Fatalf("one Ctrl+G moved the level %d -> %d, want %d", before, got, before+1)
	}
	if ev := ui.globalInputCapture(tcell.NewEventKey(tcell.KeyCtrlN, 0, tcell.ModNone)); ev != nil {
		t.Fatal("Ctrl+N was not consumed")
	}
	if got := ui.ZoomLevel(); got != before {
		t.Fatalf("one Ctrl+N moved the level back to %d, want %d", got, before)
	}
}

// TestInputEchoDuringLevelChanges is AC2's render-storm gate.
func TestInputEchoDuringLevelChanges(t *testing.T) {
	if testing.Short() {
		t.Skip("render-storm gate: skipped in -short")
	}
	ui := New("test")
	sim := setupSim(t, ui)
	growSession(t, ui, 175)

	// Calibrate on the most expensive rung: at full detail every tool block is
	// expanded, which is the largest window a level change can rebuild.
	if !ui.setZoomLevel(colors.LevelFull) {
		t.Fatalf("setZoomLevel(%d) reported no change", colors.LevelFull)
	}
	oneRender := measureRender(ui, sim)

	echoed := make(chan struct{}, 16)
	prev := ui.App.GetInputCapture()
	ui.App.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		if ev.Key() == tcell.KeyEnter {
			echoed <- struct{}{}
			return nil
		}
		return prev(ev)
	})

	// Cancellation for the storm and injector goroutines, so a Fatalf cannot
	// leave them running into sim.Fini (cleanups are LIFO).
	quit := make(chan struct{})
	t.Cleanup(func() { close(quit) })

	ui.App.SetScreen(sim)
	runErr := make(chan error, 1)
	go func() { runErr <- ui.App.Run() }()
	t.Cleanup(func() {
		ui.App.Stop()
		if err := <-runErr; err != nil {
			t.Errorf("event loop: %v", err)
		}
	})

	// The storm: one level change per queued frame, alternating between the
	// busiest rung and the sparse one so every queued change invalidates the
	// whole painted window (never the append fast path).
	const renders = 10
	stormDone := make(chan struct{})
	go func() {
		defer close(stormDone)
		for i := 0; i < renders; i++ {
			select {
			case <-quit:
				return
			default:
			}
			level := colors.LevelFull
			if i%2 == 1 {
				level = colors.LevelOutput
			}
			ui.App.QueueUpdateDraw(func() {
				ui.setZoomLevel(level)
			})
		}
	}()

	const keys = 5
	injected := make(chan time.Time, keys)
	go func() {
		for i := 0; i < keys; i++ {
			select {
			case <-quit:
				return
			case <-time.After(20 * time.Millisecond):
			}
			injected <- time.Now()
			sim.InjectKey(tcell.KeyEnter, 0, tcell.ModNone)
		}
	}()

	budget := time.Duration(renders)*oneRender + renderGateBudget(t, 500*time.Millisecond)
	var worst time.Duration
	for i := 0; i < keys; i++ {
		at := <-injected
		select {
		case <-echoed:
			if d := time.Since(at); d > worst {
				worst = d
			}
		case <-time.After(budget):
			t.Fatalf("keystroke %d not echoed within budget %s during a level-change storm (one render %s, worst echo %s)",
				i+1, budget, oneRender, worst)
		}
	}
	select {
	case <-stormDone:
	case <-time.After(30 * time.Second):
		t.Fatal("level-change storm did not drain")
	}
	t.Logf("echoed %d keystrokes while %d level changes rebuilt the window (one render %s); worst echo latency %s, budget %s",
		keys, renders, oneRender.Round(time.Millisecond), worst.Round(time.Millisecond), budget.Round(time.Millisecond))
}
