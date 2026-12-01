package tui

import (
	"sync"
	"testing"
	"time"
)

// drainUIEvents starts the test stand-in for tview's main loop: a consumer
// goroutine that runs each queued event fn synchronously.
//
// The consumer is JOINED at test cleanup (yaah-aamw). Signalling a stop
// channel alone is not enough: the goroutine may be mid-paint inside
// refreshMessages when the test body returns, and App.buildUI publishes the
// package-level tview.Styles globals (PrimitiveBackgroundColor,
// PrimaryTextColor) that every WordWrap reads — so a straggler still painting
// one test's transcript races the NEXT test's App construction, and the race
// detector attributes the report to whichever test happened to be running.
func drainUIEvents(t *testing.T, ui *App) {
	t.Helper()
	t.Cleanup(startDrainUIEvents(t, ui))
}

// startDrainUIEvents starts the consumer and returns the func that stops it
// and waits for it to exit. The func is idempotent and meant to run as a
// t.Cleanup, NOT a defer: a test that also defers it would run the join before
// the cleanups registered later (LIFO), and a queued fn parked behind a later
// cleanup's release would then wedge the join (yaah-aamw, Robin review F1).
// The join is bounded so a consumer still parked at cleanup fails the test
// fast with a diagnostic instead of hanging the package until the go-test
// timeout. The bounded join reports a straggler but cannot stop it: if it later
// unblocks it would resume painting and race the next test's buildUI through
// the shared tview.Styles globals. So any event capable of BLOCKING the
// consumer must register a release cleanup that runs BEFORE this join (LIFO:
// registered after it), exactly as saturate does — unpark first, then join
// (yaah-aamw, Robin r2 Low).
func startDrainUIEvents(t testing.TB, ui *App) func() {
	t.Helper()
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		for {
			// Check done before taking another event: an event left in
			// the queue when the test ends must not be painted.
			select {
			case <-done:
				return
			default:
			}
			select {
			case <-done:
				return
			case ev := <-ui.uiEventCh:
				// A closed done wins over a queued event: select may pick either
				// ready case, so re-check done before painting — else an event
				// left at test end could run after the test finished (yaah-aamw,
				// Robin r1 Low).
				select {
				case <-done:
					return
				default:
				}
				if ev.fn != nil {
					ev.fn()
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			select {
			case <-exited:
			case <-time.After(2 * time.Second):
				t.Error("drain consumer still parked at cleanup: a queued fn blocked (register its release as an earlier cleanup)")
			}
		})
	}
}

// onUI runs fn serialized with the drain goroutine's painting and returns once
// it has run, so a test's model writes do not race that painter under -race
// (yaah-aamw). Writing the transcript (AddPrompt / EchoPendingPrompt /
// appendMessage) or the theme straight from the test goroutine races the
// painter; production never does it — every mutation arrives through
// HandleEvent or a queued update. The write rides queueUpdateCritical, which
// serializes on the consumer while the managed queue has room; if the queue is
// saturated the critical fallback may run fn off the consumer, so onUI is for
// the empty-queue seeding the tests do, not for a saturated queue. A refused
// enqueue fails loudly rather than surfacing later as a barrier timeout.
func onUI(t *testing.T, ui *App, fn func()) {
	t.Helper()
	ran := make(chan struct{})
	if !ui.queueUpdateCritical(func() {
		defer close(ran)
		fn()
	}) {
		t.Fatal("model write could not be enqueued on the UI loop")
	}
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("model write never reached the UI loop")
	}
}

// probeEphemeral reads ephemeralMsg through the UI queue so the access
// is serialized exactly as it is in production (QueueUpdateDraw-only
// field per the App contract).
func probeEphemeral(t *testing.T, ui *App) string {
	t.Helper()
	got := make(chan string, 1)
	ui.queueUpdate(func() { got <- ui.ephemeralMsg })
	select {
	case v := <-got:
		return v
	case <-time.After(time.Second):
		t.Fatal("probe never serviced")
		return ""
	}
}

func newTestUI() *App {
	ui := New("test")
	ui.bgDone = make(chan struct{})
	ui.uiEventCh = make(chan uiEvent, 16)
	return ui
}

func TestSetEphemeral_StaleTimerDoesNotClearNewerMessage(t *testing.T) {
	oldTTL := ephemeralTTL
	ephemeralTTL = 30 * time.Millisecond
	t.Cleanup(func() { ephemeralTTL = oldTTL })

	ui := newTestUI()
	drainUIEvents(t, ui)

	onUI(t, ui, func() { ui.SetEphemeral("first") })
	time.Sleep(5 * time.Millisecond) // let gen-1 timer get close to firing
	onUI(t, ui, func() { ui.SetEphemeral("second") })

	// Wait well past both timers.
	time.Sleep(3 * ephemeralTTL)

	if got := probeEphemeral(t, ui); got != "" {
		t.Fatalf("ephemeralMsg = %q, want cleared after TTL", got)
	}
}

func TestSetEphemeral_ClearsAfterTTL(t *testing.T) {
	oldTTL := ephemeralTTL
	ephemeralTTL = 30 * time.Millisecond
	t.Cleanup(func() { ephemeralTTL = oldTTL })

	ui := newTestUI()
	drainUIEvents(t, ui)

	onUI(t, ui, func() { ui.SetEphemeral("only") })
	time.Sleep(3 * ephemeralTTL)

	if got := probeEphemeral(t, ui); got != "" {
		t.Fatalf("ephemeralMsg = %q, want empty after TTL", got)
	}
}

// TestPromptEchoSeamSpacer pins the seam between the sticky prompt echo
// and the messages content: the pane's half-block top edge — scrolled
// conversation content must never butt up against the user's question
// line.
func TestPromptEchoSeamSpacer(t *testing.T) {
	ui := New("test")
	ui.SetCurrentPrompt("q", false)
	sim := newPaneSim(t, 120, 30)
	ui.Root.SetRect(0, 0, 120, 30)
	ui.Root.Draw(sim)

	_, ey, _, eh := ui.promptEcho.GetRect()
	_, my, _, _ := ui.pane.GetInnerRect()
	if gap := my - (ey + eh); gap != 1 {
		t.Errorf("expected the half-block edge row (1) between prompt echo and messages content, got %d", gap)
	}
}

// TestHeaderPaddingRow pins the blank row inside the header beneath the
// banner tagline: it ships with the banner and dies with it under :banner.
func TestHeaderPaddingRow(t *testing.T) {
	ui := New("test")
	sim := newPaneSim(t, 120, 30)
	ui.Root.SetRect(0, 0, 120, 30)
	ui.Root.Draw(sim)

	_, hy, _, hh := ui.Header.GetRect()
	_, by, _, bh := ui.Banner.GetInnerRect()
	if hh != ui.bannerLines+1 {
		t.Errorf("header height = %d, want bannerLines+1 = %d", hh, ui.bannerLines+1)
	}
	if gap := (hy + hh) - (by + bh); gap != 1 {
		t.Errorf("expected exactly 1 padding row below the banner, got %d", gap)
	}
	sim.Show()
	rows := paintedRows(sim, 120, 30)
	if pad := by + bh; pad < len(rows) && rows[pad] != "" {
		t.Errorf("padding row below the banner is not blank: %q", rows[pad])
	}

	// The pane's top while the banner is shown, to compare against the
	// hidden layout below.
	_, shownPaneY, _, _ := ui.pane.GetInnerRect()

	ui.toggleBanner()
	if ui.headerHeight() != 0 {
		t.Errorf("headerHeight after :banner = %d, want 0", ui.headerHeight())
	}
	ui.Root.SetRect(0, 0, 120, 30)
	ui.Root.Draw(sim)
	if _, _, _, hh := ui.Header.GetRect(); hh != 0 {
		t.Errorf("header still painted after :banner: height %d", hh)
	}
	_, hiddenPaneY, _, _ := ui.pane.GetInnerRect()
	if hiddenPaneY >= shownPaneY {
		t.Errorf("hiding the header did not move the pane up: %d >= %d", hiddenPaneY, shownPaneY)
	}

	ui.toggleBanner()
	if ui.headerHeight() != ui.bannerLines+1 {
		t.Errorf("headerHeight after re-show = %d, want %d", ui.headerHeight(), ui.bannerLines+1)
	}
	// The re-shown header must reclaim its leading slot, not append
	// after the composer at the root flex's end.
	ui.Root.SetRect(0, 0, 120, 30)
	ui.Root.Draw(sim)
	hx, hy, _, _ := ui.Header.GetRect()
	if hy != 0 || hx != 0 {
		t.Errorf("re-shown header at (%d,%d), want the root's top-left", hx, hy)
	}
	if _, ny, _, _ := ui.pane.GetInnerRect(); ny != shownPaneY {
		t.Errorf("re-shown header moved the pane: top row %d, want %d", ny, shownPaneY)
	}
}

// TestPanePaintsChromeBackground pins the 0.223.0 background regression:
// the transcript pane must paint its own fill — the color its Box captured
// at construction — rather than the live PrimitiveBackgroundColor global,
// which buildUI sets to the (grey) surround the pane is deliberately
// distinct from. The conversation became the one region showing the
// terminal through when it took the global instead.
func TestPanePaintsChromeBackground(t *testing.T) {
	ui := New("test")
	sim := newPaneSim(t, 120, 30)
	ui.Root.SetRect(0, 0, 120, 30)
	ui.Root.Draw(sim)
	sim.Show()

	px, py, pw, ph := ui.pane.GetInnerRect()
	cells, w, _ := sim.GetContents()
	want := ui.pane.GetBackgroundColor()
	for _, pos := range [][2]int{
		{px + pw - 1, py},          // right edge of the first row
		{px + pw - 1, py + ph - 1}, // bottom-right corner
		{px, py + ph - 1},          // bottom-left corner
	} {
		i := pos[1]*w + pos[0]
		if i < 0 || i >= len(cells) {
			t.Fatalf("sample position (%d,%d) outside the screen", pos[0], pos[1])
		}
		_, got, _ := cells[i].Style.Decompose()
		if got != want {
			t.Fatalf("pane cell (%d,%d) paints background %v, want the chrome background %v",
				pos[0], pos[1], got, want)
		}
	}
}
