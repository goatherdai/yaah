package tui

import (
	"time"

	"github.com/goatherdai/yaah/internal/tui/components/question"
	"github.com/goatherdai/yaah/internal/tui/transcript"
)

// stop.go — the stop interaction: Esc arming, the stop line, and the Ctrl-C
// confirm dialog. The stop's reach (run in flight, prompt queued on the run
// gate, wake-started turns) lives in the driver's stop hooks — this file only
// shapes the interaction.

// stopArmWindow is how long the first Esc stays armed. Within the window
// a second Esc fires the stop; after it, a lone Esc has gone stale and
// the next one re-arms. Long enough for a deliberate double-press, short
// enough that a stale arm never swallows a later Esc. A var so tests can
// shrink it.
var stopArmWindow = 2 * time.Second

// The stop line: ONE row rendered where a submitted prompt would appear, so
// the halt is visible the moment it is issued — and it reports the state of the
// halt honestly, transitioning in place exactly as a tool block goes from its
// running spinner to its terminal marker (yaah-e4j8). The pending form wears
// the in-progress vocabulary dimmed like chrome; the terminal form is the
// square, styled like user input — the operator is who asked for the halt.
const (
	// stopEchoPending reads while the halt is being delivered.
	stopEchoPending = "◌ interrupting"
	// stopEchoDisplay reads once the run has ended.
	stopEchoDisplay = "⏹ interrupted"
)

// armStop arms the interrupt: the next Esc within stopArmWindow fires.
func (t *App) armStop() {
	t.stopArmedAt = time.Now()
	t.SetEphemeral("esc again to interrupt")
}

// stopArmed reports whether an Esc was pressed within the arming window.
func (t *App) stopArmed() bool {
	return !t.stopArmedAt.IsZero() && time.Since(t.stopArmedAt) < stopArmWindow
}

// requestStop stops the running turn: the stop line lands in the transcript
// instantly as PENDING (optimistically — the settle follows at DoneEvent), then
// the driver's stop hook fires. The OnStop/OnAbort fallback order mirrors the
// hook contract: OnAbort only runs when OnStop is unwired.
func (t *App) requestStop() {
	t.stopArmedAt = time.Time{}
	t.EchoStop()
	if t.Hooks.OnStop != nil {
		t.Hooks.OnStop()
		return
	}
	if t.Hooks.OnAbort != nil {
		t.Hooks.OnAbort()
	}
}

// EchoStop flushes in-flight streamed tokens into the conversation and renders
// the stop line, exactly as EchoPendingPrompt does for a steer: the streamed
// partial seals ahead of the stop line instead of after it. When the flush
// painted the partial, stopEchoFlushed latches so the turn's DoneEvent does not
// render DoneEvent.Response a second time — the response and the streamed
// buffer are two renderings of one text, and the request-time flush already
// chose the buffer.
func (t *App) EchoStop() {
	if t.flushPendingTokens() {
		t.stopEchoFlushed.Store(true)
	}
	t.tr.BeginStopEcho(
		t.Theme.Tag(t.Theme.Dim, stopEchoPending),
		t.Theme.Tag(t.Theme.User, stopEchoDisplay),
	)
	t.markDirty()
}

// settleStopEcho ends the stop line at the turn's end, reporting whether it
// wrote one: the pending row settles in place to its terminal rendering, so one
// stop stays one line. The three ends have to be told apart, and none may leave
// the line lying about the world:
//
//   - interrupted, no echo behind it: an Interrupted DoneEvent can arrive with
//     no stop request in this view at all (a driver-side abort, a queued stop
//     answered outside the TUI). Nothing is pending to settle, and the run's end
//     must still be recorded, so the terminal row is appended — one line, never
//     two.
//   - interrupted, echo pending: the row settles in place.
//   - not interrupted: the halt did not land (the turn finished on its own, or
//     the stop hook found nothing left to stop). A pending row is still settled,
//     because "interrupting" claims a turn in flight and the turn is over; with
//     nothing pending, a normal turn end writes nothing.
func (t *App) settleStopEcho(interrupted bool) bool {
	if t.tr.SealStopEcho() > 0 {
		t.markDirty()
		return true
	}
	if !interrupted {
		return false
	}
	t.tr.Append(transcript.TextItem(t.Theme.Tag(t.Theme.User, stopEchoDisplay)))
	t.markDirty()
	return true
}

// confirmQuit is the Ctrl-C dialog. With a turn running, the primary
// action interrupts it; quitting is a deliberate second choice. Idle,
// it only guards against an accidental quit.
func (t *App) confirmQuit() {
	if t.agentActive {
		t.ShowQuestion("Confirm", "A turn is running.", []struct{ Label, Description string }{
			{"Interrupt the turn", "stop the run; the session stays open"},
			{"Quit", "end the session"},
			{"Cancel", "keep going"},
		}, false, func(a question.Answer) {
			for _, sel := range a.Selected {
				if sel == "Interrupt the turn" {
					t.requestStop()
					return
				}
				if sel == "Quit" {
					t.Stop()
					return
				}
			}
		})
		return
	}
	t.ShowQuestion("Confirm", "Quit yaah?", []struct{ Label, Description string }{
		{"Quit", "end the session"},
		{"Cancel", "keep going"},
	}, false, func(a question.Answer) {
		for _, sel := range a.Selected {
			if sel == "Quit" {
				t.Stop()
				return
			}
		}
	})
}
