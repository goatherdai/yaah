package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
)

// stop_test.go — the yaah-ny97 stop interaction: Esc arming, the stop line
// (pending → terminal, one row), and the Ctrl-C confirm dialog.

// The three renderings of the stop line. The pending one is asserted only in
// the window between the stop request and the turn's end, so the strings stay
// local to the tests that pin that transition. There are two terminals because
// the outcome decides which one is honest: the halt landed, or the turn ended
// without it (yaah-e4j8).
const (
	stopPendingText     = "◌ interrupting"
	stopInterruptedText = "⏹ interrupted"
	stopEndedText       = "⏹ turn ended"
)

// stopRowText returns the raw text of the transcript row carrying marker — tags
// included, so a test can pin the row's style class and not just its word. Must
// run on the UI goroutine (it reads the model).
func stopRowText(ui *App, marker string) string {
	for i := 0; i < ui.tr.Len(); i++ {
		if txt := ui.tr.ItemAt(i).Text; strings.Contains(txt, marker) {
			return txt
		}
	}
	return ""
}

// TestEscapeIdleIsNoOp: with no turn running, Esc neither fires the stop
// hooks nor arms — there is nothing to stop and nothing to arm against.
func TestEscapeIdleIsNoOp(t *testing.T) {
	ui := newColonUI(t)
	stopped := false
	ui.Hooks.OnStop = func() { stopped = true }

	esc := tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
	for range 2 {
		if ret := ui.globalInputCapture(esc); ret != nil {
			t.Fatal("idle Esc was not consumed")
		}
	}
	if stopped {
		t.Fatal("idle Esc fired the stop hooks")
	}
	if ui.stopArmed() {
		t.Fatal("idle Esc armed a stop")
	}
}

// TestEscapeArmExpires: an arm goes stale after the window, so a lone Esc
// pressed long before a second one cannot fire a surprise stop.
func TestEscapeArmExpires(t *testing.T) {
	ui := newColonUI(t)
	ui.agentActive = true
	stopped := false
	ui.Hooks.OnStop = func() { stopped = true }

	oldWindow := stopArmWindow
	stopArmWindow = 20 * time.Millisecond
	t.Cleanup(func() { stopArmWindow = oldWindow })

	esc := tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
	if ret := ui.globalInputCapture(esc); ret != nil {
		t.Fatal("arming Esc not consumed")
	}
	if stopped {
		t.Fatal("the arming Esc fired the stop")
	}

	time.Sleep(2 * stopArmWindow)

	// The arm has expired: this Esc re-arms instead of firing.
	if ret := ui.globalInputCapture(esc); ret != nil {
		t.Fatal("post-expiry Esc not consumed")
	}
	if stopped {
		t.Fatal("a stale arm fired the stop")
	}
	if ret := ui.globalInputCapture(esc); ret != nil {
		t.Fatal("third Esc not consumed")
	}
	if !stopped {
		t.Fatal("the Esc after the re-arm did not stop the turn")
	}
}

// TestRequestStopEchoesAndFires: the stop line lands in the transcript where a
// submitted prompt would — the instant feedback that the halt was issued — and
// it renders as IN PROGRESS, not as the terminal marker: the interrupt has been
// asked for, not yet delivered (yaah-e4j8). The driver hook fires exactly once.
func TestRequestStopEchoesAndFires(t *testing.T) {
	ui := gateApp()
	drainUIEvents(t, ui)

	stops := 0
	ui.Hooks.OnStop = func() { stops++ }
	ui.queueUpdate(func() { ui.requestStop() })

	waitForUI(t, ui, func() bool {
		painted := ui.tr.PaintedText()
		return strings.Contains(painted, stopPendingText) && !strings.Contains(painted, stopInterruptedText)
	}, "the stop line never landed as in-progress")

	// Waited, not fire-and-forget: the done-first drain consumer drops events
	// still queued at cleanup (yaah-aamw). onUI runs the check on the UI loop,
	// which is also what makes reading the hook counter race-free — the hook
	// runs there.
	onUI(t, ui, func() {
		if got := strings.Count(ui.tr.PaintedText(), stopPendingText); got != 1 {
			t.Errorf("the stop line rendered %d times, want exactly 1", got)
		}
		// The pending form is chrome: it wears the dim style, not the user
		// style the delivered halt earns (yaah-e4j8).
		if got, want := stopRowText(ui, stopPendingText), ui.Theme.Tag(ui.Theme.Dim, stopPendingText); got != want {
			t.Errorf("pending stop row = %q, want %q (dim chrome)", got, want)
		}
		// The hook runs synchronously inside requestStop; the stop line is the
		// queued evidence that it ran.
		if stops != 1 {
			t.Errorf("OnStop calls = %d, want 1", stops)
		}
	})
}

// TestCmdStopRefusesWhenIdle: :stop with no running turn reports instead
// of fabricating a stop echo for a turn that does not exist.
func TestCmdStopRefusesWhenIdle(t *testing.T) {
	ui := newColonUI(t)
	stopped := false
	ui.Hooks.OnStop = func() { stopped = true }

	ui.Input.SetText(":stop", true)
	ui.submitInput()

	if stopped {
		t.Fatal(":stop fired with no turn running")
	}
	if got := probeEphemeral(t, ui); !strings.Contains(got, "no turn is running") {
		t.Fatalf("ephemeral = %q, want the idle refusal", got)
	}
}

// TestDoneEventInterruptedSealsWithoutDialog covers the no-echo fallback and
// the yaah-ny97 AC at once: an interrupted run that no TUI stop request ever
// announced (a driver-side abort) still records the run's end — as ONE terminal
// stop line, with no dialog. The "context canceled" error modal was the AC; a
// lost end-of-run record would be the fallback's failure mode (yaah-e4j8).
func TestDoneEventInterruptedSealsWithoutDialog(t *testing.T) {
	ui := gateApp()
	drainUIEvents(t, ui)

	ui.HandleEvent(&agent.DoneEvent{Response: "the partial answer", Interrupted: true, ContextWindow: 8000})

	waitForUI(t, ui, func() bool {
		painted := ui.tr.PaintedText()
		return strings.Contains(painted, "the partial answer") && strings.Contains(painted, stopInterruptedText)
	}, "the interrupted stop line never landed under the partial")

	// Waited, not fire-and-forget: the done-first drain consumer drops events
	// still queued when cleanup closes done, so a bare queueUpdate assertion
	// here could be silently skipped (yaah-aamw, Robin r2 Medium). onUI blocks
	// until the check has run on the UI loop.
	onUI(t, ui, func() {
		painted := ui.tr.PaintedText()
		if got := strings.Count(painted, stopInterruptedText); got != 1 {
			t.Errorf("stop line rendered %d times, want exactly 1: %q", got, painted)
		}
		if strings.Contains(painted, stopPendingText) {
			t.Errorf("an in-progress stop line appeared with no stop request: %q", painted)
		}
		if ui.Pages.HasPage("error_dialog") {
			t.Error("an interrupted run opened the error dialog")
		}
		if ui.stopArmed() {
			t.Error("a stale arm survived the turn's DoneEvent")
		}
		// The fallback row is the operator's marker: it wears the user style.
		if got, want := stopRowText(ui, stopInterruptedText), ui.Theme.Tag(ui.Theme.User, stopInterruptedText); got != want {
			t.Errorf("fallback stop row = %q, want %q (user style)", got, want)
		}
	})
}

// TestStopLineTransitionsInPlace pins the owner's shape for a deliberate stop
// (yaah-e4j8): ONE row appears as in-progress at the stop request and becomes
// the terminal marker when the interrupt lands — the same row, settled in
// place, never a second marker appended under it.
func TestStopLineTransitionsInPlace(t *testing.T) {
	ui := gateApp()
	drainUIEvents(t, ui)

	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "the partial"})
	ui.queueUpdate(func() { ui.requestStop() })
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), stopPendingText)
	}, "the stop line never landed as in-progress")

	// Snapshot the log length so the settle can be proven NOT to append: the
	// streamed partial was sealed by the echo's flush, and the DoneEvent's
	// Response is not rendered again over it (stopEchoFlushed).
	var itemsBefore int
	onUI(t, ui, func() {
		painted := ui.tr.PaintedText()
		if strings.Contains(painted, stopInterruptedText) {
			t.Errorf("the stop line claimed the interrupt landed before the turn ended: %q", painted)
		}
		if got := strings.Count(painted, stopPendingText); got != 1 {
			t.Errorf("in-progress stop line rendered %d times, want exactly 1", got)
		}
		itemsBefore = ui.tr.Len()
	})

	ui.HandleEvent(&agent.DoneEvent{Response: "the partial", Interrupted: true, ContextWindow: 8000})
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), stopInterruptedText)
	}, "the stop line never settled to the terminal marker")

	onUI(t, ui, func() {
		painted := ui.tr.PaintedText()
		if strings.Contains(painted, stopPendingText) {
			t.Errorf("the in-progress stop line survived the settle: %q", painted)
		}
		if got := strings.Count(painted, stopInterruptedText); got != 1 {
			t.Errorf("terminal stop line rendered %d times, want exactly 1 (one stop, one line): %q", got, painted)
		}
		if got := ui.tr.Len(); got != itemsBefore {
			t.Errorf("settling the stop line changed the log length %d -> %d; it must settle in place", itemsBefore, got)
		}
		if got := strings.Count(painted, "the partial"); got != 1 {
			t.Errorf("the partial rendered %d times, want exactly 1", got)
		}
		// The delivered halt is the operator's doing, so the settled row wears
		// the user style; the pending form was dim chrome (yaah-e4j8).
		if got, want := stopRowText(ui, stopInterruptedText), ui.Theme.Tag(ui.Theme.User, stopInterruptedText); got != want {
			t.Errorf("settled stop row = %q, want %q (user style)", got, want)
		}
	})
}

// TestStopLineSettlesWhenTheTurnEndsUninterrupted pins the honesty rule: a stop
// request whose interrupt never landed (the turn finished on its own, the hook
// found nothing to stop) still ends with the turn — leaving "interrupting"
// behind would claim, forever, that a halt is in flight — but it must not claim
// the halt TOOK EFFECT either. The row settles in place to the neutral terminal,
// so a full answer is never followed by a false "interrupted" (yaah-e4j8,
// internal review F1).
func TestStopLineSettlesWhenTheTurnEndsUninterrupted(t *testing.T) {
	ui := gateApp()
	drainUIEvents(t, ui)

	ui.queueUpdate(func() { ui.requestStop() })
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), stopPendingText)
	}, "the stop line never landed as in-progress")

	var itemsBefore int
	onUI(t, ui, func() { itemsBefore = ui.tr.Len() })

	ui.HandleEvent(&agent.DoneEvent{Response: "a full answer", ContextWindow: 8000})
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), stopEndedText)
	}, "the stop line never settled at a turn end that was not interrupted")

	onUI(t, ui, func() {
		painted := ui.tr.PaintedText()
		if strings.Contains(painted, stopInterruptedText) {
			t.Errorf("a turn that finished on its own recorded an interrupt that never happened: %q", painted)
		}
		if got := strings.Count(painted, stopEndedText); got != 1 {
			t.Errorf("neutral terminal rendered %d times, want exactly 1: %q", got, painted)
		}
		if strings.Contains(painted, stopPendingText) {
			t.Errorf("the in-progress stop line outlived its turn: %q", painted)
		}
		// The neutral terminal keeps the chrome styling: the operator's demand
		// is not what ended this turn (yaah-e4j8).
		if got, want := stopRowText(ui, stopEndedText), ui.Theme.Tag(ui.Theme.Dim, stopEndedText); got != want {
			t.Errorf("neutral stop row = %q, want %q (dim chrome)", got, want)
		}
		// Settled in place, and the response still landed: one row, never two.
		if got := ui.tr.Len(); got != itemsBefore+1 {
			t.Errorf("turn end grew the log %d -> %d; the settle must be in place", itemsBefore, got)
		}
	})
}

// TestStopLineSettlesAtTheControlErrorBoundary pins the second declared turn
// boundary (activity_state.go: Done AND a control error land on Idle). A turn
// that ends on a control error without a DoneEvent used to leave "interrupting"
// on screen forever, and the dedupe then silently reused that dead row for every
// later stop (yaah-e4j8, internal review F2).
func TestStopLineSettlesAtTheControlErrorBoundary(t *testing.T) {
	ui := gateApp()
	drainUIEvents(t, ui)

	ui.queueUpdate(func() { ui.requestStop() })
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), stopPendingText)
	}, "the stop line never landed as in-progress")

	onUI(t, ui, func() {
		ui.handleControlMsg(&control.Error{Err: errors.New("provider exploded")})
	})
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), "provider exploded")
	}, "the control error never landed")

	onUI(t, ui, func() {
		painted := ui.tr.PaintedText()
		if strings.Contains(painted, stopPendingText) {
			t.Errorf("a stop line was left claiming a halt is in flight after the turn ended: %q", painted)
		}
		if strings.Contains(painted, stopInterruptedText) {
			t.Errorf("the error boundary claimed an interrupt that never landed: %q", painted)
		}
		if got := strings.Count(painted, stopEndedText); got != 1 {
			t.Errorf("neutral terminal rendered %d times, want exactly 1: %q", got, painted)
		}
		if got := ui.ActivityState(); got != activity.Idle {
			t.Errorf("the error boundary did not land on Idle: state = %v", got)
		}
	})
}

// TestSecondStopReanchorsBelowTheStreamedPartial pins the re-anchor rule
// (yaah-e4j8, internal review F3): the echo flushes the streamed partial ahead of
// the row, so a second demand (:stop, Esc Esc Esc Esc) must carry its marker
// below that text — a marker left where it was would sit above content it did
// not stop — while staying one row.
func TestSecondStopReanchorsBelowTheStreamedPartial(t *testing.T) {
	ui := gateApp()
	drainUIEvents(t, ui)

	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "first part"})
	ui.queueUpdate(func() { ui.requestStop() })
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), stopPendingText)
	}, "the stop line never landed as in-progress")

	// More text streams in, then a second demand flushes it.
	ui.HandleEvent(&agent.TokenDeltaEvent{Text: " second part"})
	ui.queueUpdate(func() { ui.requestStop() })
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), "second part")
	}, "the second demand never flushed the partial")

	onUI(t, ui, func() {
		painted := ui.tr.PaintedText()
		if got := strings.Count(painted, stopPendingText); got != 1 {
			t.Errorf("two demands of one turn rendered %d stop lines, want exactly 1: %q", got, painted)
		}
		marker, streamed := strings.Index(painted, stopPendingText), strings.Index(painted, "second part")
		if marker < 0 || streamed < 0 || marker < streamed {
			t.Errorf("the stop marker sits above text it did not stop: %q", painted)
		}
		if got := ui.tr.ItemAt(ui.tr.Len() - 1).Text; !strings.Contains(got, stopPendingText) {
			t.Errorf("the stop row is not the last item: %q", got)
		}
	})

	// The re-anchored row still settles in place to the earned terminal.
	ui.HandleEvent(&agent.DoneEvent{Response: "first part second part", Interrupted: true, ContextWindow: 8000})
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), stopInterruptedText)
	}, "the re-anchored stop line never settled")

	onUI(t, ui, func() {
		painted := ui.tr.PaintedText()
		if got := strings.Count(painted, stopInterruptedText); got != 1 {
			t.Errorf("terminal stop line rendered %d times, want exactly 1: %q", got, painted)
		}
		if got, want := stopRowText(ui, stopInterruptedText), ui.Theme.Tag(ui.Theme.User, stopInterruptedText); got != want {
			t.Errorf("terminal stop row = %q, want %q (user style: the operator asked)", got, want)
		}
	})
}

// TestNormalTurnEndWritesNoStopLine is the other half of the rule above: a turn
// nobody stopped gets no stop line at all — the settle must not manufacture one.
func TestNormalTurnEndWritesNoStopLine(t *testing.T) {
	ui := gateApp()
	drainUIEvents(t, ui)

	ui.HandleEvent(&agent.DoneEvent{Response: "all done", ContextWindow: 8000})
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), "all done")
	}, "the response never landed")

	onUI(t, ui, func() {
		if painted := ui.tr.PaintedText(); strings.Contains(painted, "interrupt") {
			t.Errorf("an uninterrupted turn rendered a stop line: %q", painted)
		}
	})
}

// TestRepeatedStopRequestsKeepOneStopLine: a spent arm can be re-fired (:stop,
// or Esc, Esc then Esc, Esc), and the second demand must reuse the pending stop
// line instead of stacking another under it (yaah-e4j8).
func TestRepeatedStopRequestsKeepOneStopLine(t *testing.T) {
	ui := gateApp()
	drainUIEvents(t, ui)

	ui.queueUpdate(func() {
		ui.requestStop()
		ui.requestStop()
	})
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), stopPendingText)
	}, "the stop line never landed as in-progress")

	onUI(t, ui, func() {
		if got := strings.Count(ui.tr.PaintedText(), stopPendingText); got != 1 {
			t.Errorf("two stop demands rendered %d stop lines, want exactly 1", got)
		}
	})
}

// TestDoneEventErrorStillOpensDialog: the filter is the interrupted
// classification, not a blanket silence — a real run error still surfaces.
func TestDoneEventErrorStillOpensDialog(t *testing.T) {
	ui := gateApp()
	drainUIEvents(t, ui)

	ui.HandleEvent(&agent.DoneEvent{Response: "", Error: "provider exploded", ContextWindow: 8000})

	waitForUI(t, ui, func() bool {
		return ui.Pages.HasPage("error_dialog")
	}, "the run error never opened the dialog")
}

// TestCtrlCConfirmsInsteadOfQuitting: Ctrl-C at normal focus opens the
// confirm dialog rather than ending the session outright, with the
// interrupt choice offered only while a turn runs.
func TestCtrlCConfirmsInsteadOfQuitting(t *testing.T) {
	for _, active := range []bool{false, true} {
		ui := newColonUI(t)
		ui.agentActive = active

		ctrlC := tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)
		if ret := ui.globalInputCapture(ctrlC); ret != nil {
			t.Fatalf("Ctrl-C not consumed (active=%v)", active)
		}
		if !ui.Pages.HasPage("question_modal") {
			t.Fatalf("Ctrl-C did not open the confirm dialog (active=%v)", active)
		}
		if ui.focus != focusModal {
			t.Fatalf("the confirm dialog did not claim modal focus (active=%v)", active)
		}
	}
}

// TestCtrlCInModalKeepsEscapeHatch: with a layered view up, Ctrl-C is
// passed through to tview's built-in quit instead of stacking another
// dialog — the escape hatch stays armed behind every overlay.
func TestCtrlCInModalKeepsEscapeHatch(t *testing.T) {
	ui := newColonUI(t)
	ui.focus = focusModal

	ctrlC := tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone)
	if ret := ui.globalInputCapture(ctrlC); ret == nil {
		t.Fatal("Ctrl-C in a modal was consumed instead of passed through")
	}
	if ui.Pages.HasPage("question_modal") {
		t.Fatal("Ctrl-C in a modal stacked a confirm dialog")
	}
}

// TestStopEchoDoesNotDuplicateSealedPartial pins the render invariant
// behind the stop line: the streamed buffer and DoneEvent.Response are
// two renderings of one text, so after the echo's flush painted the
// partial, the DoneEvent must not paint it a second time — and the settle
// must not paint a second stop line either (yaah-e4j8).
func TestStopEchoDoesNotDuplicateSealedPartial(t *testing.T) {
	ui := gateApp()
	drainUIEvents(t, ui)

	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "the partial"})
	ui.queueUpdate(func() { ui.requestStop() })
	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), stopPendingText)
	}, "the stop line never landed")

	ui.HandleEvent(&agent.DoneEvent{Response: "the partial", Interrupted: true, ContextWindow: 8000})
	waitForUI(t, ui, func() bool {
		painted := ui.tr.PaintedText()
		return strings.Contains(painted, stopInterruptedText) && !strings.Contains(painted, stopPendingText)
	}, "the stop line never settled to the terminal marker")

	// Waited via onUI so the done-first drain cannot drop this final check
	// (yaah-aamw, Robin r2 Medium).
	onUI(t, ui, func() {
		painted := ui.tr.PaintedText()
		if got := strings.Count(painted, "the partial"); got != 1 {
			t.Errorf("the partial rendered %d times, want exactly 1", got)
		}
		if got := strings.Count(painted, stopInterruptedText); got != 1 {
			t.Errorf("the stop line rendered %d times, want exactly 1", got)
		}
	})
}
