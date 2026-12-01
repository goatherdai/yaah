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
// square. The interrupted terminal always wears the user style — an interrupt
// is the operator-visible outcome of the halt, whether the TUI asked for it
// (Esc / :stop) or a driver-side abort produced it — while the neutral terminal
// (the turn ended without the halt landing) keeps the dim chrome styling.
const (
	// stopEchoPending reads while the halt is being delivered.
	stopEchoPending = "◌ interrupting"
	// stopEchoInterrupted reads once the run has ended and the halt landed.
	stopEchoInterrupted = "⏹ interrupted"
	// stopEchoEnded reads once the run has ended WITHOUT the halt landing (the
	// turn finished on its own, or the stop hook found nothing left to stop).
	// The square is earned — the turn did end — but the word is not: a demand
	// that never took effect must not be recorded as one that did (yaah-e4j8).
	stopEchoEnded = "⏹ turn ended"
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
//
// With no turn active this is a no-op (yaah-e4j8, review M1). The Esc and
// :stop paths gate on the run before they get here, but the Ctrl-C dialog's
// "Interrupt the turn" choice is answered at an arbitrary time after it was
// offered: the turn it offered to stop can have ended while the dialog was up.
// Firing there would echo a PENDING row with no live turn behind it — a stuck
// "interrupting" the next turn's settle could then mis-claim.
func (t *App) requestStop() {
	if !t.agentActive {
		return
	}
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
//
// The row is stamped with activeTurnGen — the generation pinned when the turn
// became active on the UI goroutine — and not with turnGen, which the broker's
// forwarder may already have advanced at this turn's DoneEvent while that
// turn's settle is still queued (yaah-e4j8, review M2).
func (t *App) EchoStop() {
	if t.flushPendingTokens() {
		t.stopEchoFlushed.Store(true)
	}
	t.tr.BeginStopEcho(transcript.StopEcho{
		Pending:     t.Theme.Tag(t.Theme.Dim, stopEchoPending),
		Interrupted: t.Theme.Tag(t.Theme.User, stopEchoInterrupted),
		Ended:       t.Theme.Tag(t.Theme.Dim, stopEchoEnded),
		Gen:         t.activeTurnGen,
	})
	t.markDirty()
}

// settleStopEcho ends the stop line at a turn boundary, reporting nothing (the
// transcript is the record). gen is the generation of the turn that just ended,
// read in event order by the caller; the pending row of that turn settles in
// place to the terminal its OUTCOME earned, so one stop stays one line and the
// line never lies about what happened:
//
//   - interrupted, echo pending: the row settles in place to "interrupted".
//   - not interrupted: the halt did not land (the turn finished on its own, the
//     stop hook found nothing left to stop), so the row settles in place to the
//     neutral terminal — a pending row still settles, because "interrupting"
//     claims a turn in flight and this turn is over.
//   - interrupted, no echo behind it: an Interrupted DoneEvent can arrive with
//     no stop request in this view at all (a driver-side abort, a queued stop
//     answered outside the TUI). Nothing is pending to settle, and the run's end
//     must still be recorded, so the terminal row is appended — one line, never
//     two.
//   - with nothing pending, a normal turn end writes nothing.
func (t *App) settleStopEcho(gen uint64, interrupted bool) {
	settled, own := t.tr.SealStopEcho(gen, interrupted)
	if settled > 0 {
		t.markDirty()
	}
	if !interrupted || own > 0 {
		return
	}
	t.tr.Append(transcript.TextItem(t.Theme.Tag(t.Theme.User, stopEchoInterrupted)))
	t.markDirty()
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
