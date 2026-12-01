package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
	"github.com/goatherdai/yaah/internal/tui/components/approval"
)

// continue_expiry_test.go — yaah-3p8y: the max-iterations continue prompt is
// dismissed when the asker stops waiting (decision timeout, cancelled run), on
// the same single-owner terms as an approval's expiry (yaah-i8a8), and the
// dismissal says the run stopped rather than leaving the prompt on screen
// looking answerable.

// probeActivity reads the activity line through the UI queue, the same
// serialization the production path uses.
func probeActivity(t *testing.T, ui *App) activity.State {
	t.Helper()
	got := make(chan activity.State, 1)
	ui.queueUpdate(func() { got <- ui.activityLine.State() })
	select {
	case v := <-got:
		return v
	case <-time.After(2 * time.Second):
		t.Fatal("activity probe never serviced")
		return activity.Idle
	}
}

// barrier waits for every update queued before it to have run.
func barrier(t *testing.T, ui *App) {
	t.Helper()
	done := make(chan struct{})
	ui.queueUpdate(func() { close(done) })
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ui queue barrier never serviced")
	}
}

func TestContinueModalExpiresWhenAskerStopsWaiting(t *testing.T) {
	ui := newPendingUI(t)
	answers := make(chan bool, 1)
	done := make(chan struct{})

	ui.handleControlMsg(&control.Continue{MaxIter: 5, AnswerCh: answers, Done: done})
	if !pageProbe(t, ui, approval.ModalPageName) {
		t.Fatal("continue modal never opened")
	}

	close(done)
	waitPageGone(t, ui, approval.ModalPageName)

	if ui.modalDepth != 0 {
		t.Errorf("modalDepth = %d after expiry, want 0", ui.modalDepth)
	}
	select {
	case a := <-answers:
		t.Fatalf("expiry sent a late decision %v into the orphaned channel", a)
	default:
	}
	// The expiry mark: the reader must be able to tell "nobody answered, the
	// run stopped" from "the user chose to stop".
	if got := probeEphemeral(t, ui); !strings.Contains(got, "continue prompt expired") {
		t.Errorf("expiry notice = %q, want the continue-expired mark", got)
	}
	if got := probeActivity(t, ui); got != activity.Idle {
		t.Errorf("activity = %v after expiry, want Idle (restored exactly once)", got)
	}
}

// TestContinueAnsweredIsNotRelabeledExpired pins the single-owner rule the
// approval expiry carries (Robin round 6, yaah-i8a8) on the continue prompt: a
// real decision is delivered, and an asker that closes Done afterwards must not
// overwrite the outcome with an expiry.
func TestContinueAnsweredIsNotRelabeledExpired(t *testing.T) {
	ui := newPendingUI(t)
	var captured func(bool)
	ui.ShowApprovalFn = func(_, _ string, done func(bool)) { captured = done }
	answers := make(chan bool, 1)
	done := make(chan struct{})

	ui.handleControlMsg(&control.Continue{MaxIter: 5, AnswerCh: answers, Done: done})
	if captured == nil {
		t.Fatal("continue prompt never reached the approval surface")
	}

	ui.queueUpdateCritical(func() { captured(true) })
	select {
	case v := <-answers:
		if !v {
			t.Fatal("the user's continue decision was not delivered")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the user's continue decision was never delivered")
	}

	close(done)
	barrier(t, ui)
	if got := probeEphemeral(t, ui); strings.Contains(got, "continue prompt expired") {
		t.Errorf("an answered prompt was relabeled expired: %q", got)
	}
	if ui.modalDepth != 0 {
		t.Errorf("modalDepth = %d after the answer, want 0", ui.modalDepth)
	}
}

// TestStaleContinueExpiryDoesNotDismissNewerPrompt pins the identity guard: a
// second continue prompt reuses the modal page, and the older asker giving up
// afterwards must not dismiss the newer prompt.
func TestStaleContinueExpiryDoesNotDismissNewerPrompt(t *testing.T) {
	ui := newPendingUI(t)
	oldAnswers := make(chan bool, 1)
	oldDone := make(chan struct{})
	ui.handleControlMsg(&control.Continue{MaxIter: 5, AnswerCh: oldAnswers, Done: oldDone})

	newAnswers := make(chan bool, 1)
	newDone := make(chan struct{})
	ui.handleControlMsg(&control.Continue{MaxIter: 9, AnswerCh: newAnswers, Done: newDone})

	close(oldDone)
	barrier(t, ui)
	if !pageProbe(t, ui, approval.ModalPageName) {
		t.Fatal("stale expiry dismissed the newer prompt's modal")
	}

	close(newDone)
	waitPageGone(t, ui, approval.ModalPageName)
	// Layer reuse: the replacement never added a second layer, so the newer
	// prompt's expiry releases the only one.
	if ui.modalDepth != 0 {
		t.Fatalf("modalDepth = %d after replacement + expiry, want 0", ui.modalDepth)
	}
}

// TestContinueWithoutDoneKeepsModalUp pins the additive contract: a producer
// that sets no Done keeps the pre-yaah-3p8y behavior, and no watcher goroutine
// exists to dismiss the prompt behind its back.
func TestContinueWithoutDoneKeepsModalUp(t *testing.T) {
	ui := newPendingUI(t)
	answers := make(chan bool, 1)

	ui.handleControlMsg(&control.Continue{MaxIter: 5, AnswerCh: answers})
	time.Sleep(10 * time.Millisecond)
	if !pageProbe(t, ui, approval.ModalPageName) {
		t.Fatal("continue modal was dismissed without a Done signal")
	}
	select {
	case a := <-answers:
		t.Fatalf("a prompt with no Done answered itself: %v", a)
	default:
	}
}
