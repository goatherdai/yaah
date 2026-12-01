package tui

import (
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/control"
)

// question_expiry_test.go — yaah-i8a8: when the asker stops waiting (Done
// closes), the TUI dismisses the question/approval modal instead of leaving
// it on screen looking answerable, and no late answer is sent into the
// orphaned channel.

func pageProbe(t *testing.T, ui *App, name string) bool {
	t.Helper()
	got := make(chan bool, 1)
	ui.queueUpdate(func() { got <- ui.Pages.HasPage(name) })
	select {
	case v := <-got:
		return v
	case <-time.After(2 * time.Second):
		t.Fatal("page probe never serviced")
		return false
	}
}

func waitPageGone(t *testing.T, ui *App, name string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for pageProbe(t, ui, name) {
		if time.Now().After(deadline) {
			t.Fatalf("page %q never dismissed", name)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestQuestionModalExpiresWhenAskerStopsWaiting(t *testing.T) {
	ui := newPendingUI(t)
	answers := make(chan string, 1)
	done := make(chan struct{})

	ui.handleControlMsg(&control.Question{
		Header: "h", Question: "q",
		Options:  []control.Option{{Label: "A"}, {Label: "B"}},
		AnswerCh: answers,
		Done:     done,
	})
	if !pageProbe(t, ui, "question_modal") {
		t.Fatal("question modal never opened")
	}

	close(done)
	waitPageGone(t, ui, "question_modal")

	if ui.modalDepth != 0 {
		t.Errorf("modalDepth = %d after expiry, want 0", ui.modalDepth)
	}
	select {
	case a := <-answers:
		t.Fatalf("expiry sent a late answer %q into the orphaned channel", a)
	default:
	}
}

func TestApprovalModalExpiresWhenAskerStopsWaiting(t *testing.T) {
	ui := newPendingUI(t)
	decisions := make(chan bool, 1)
	done := make(chan struct{})

	ui.handleControlMsg(&control.Approval{
		Name: "bash", Args: "rm -rf /", ApproveCh: decisions, Done: done,
	})
	if !pageProbe(t, ui, "approval_modal") {
		t.Fatal("approval modal never opened")
	}

	close(done)
	waitPageGone(t, ui, "approval_modal")

	if ui.modalDepth != 0 {
		t.Errorf("modalDepth = %d after expiry, want 0", ui.modalDepth)
	}
	select {
	case d := <-decisions:
		t.Fatalf("expiry sent a late decision %v into the orphaned channel", d)
	default:
	}
}

// TestPromptExpireIsIdempotent pins that expiry after dismissal (or after a
// real answer removed the page) releases no second modal layer.
func TestPromptExpireIsIdempotent(t *testing.T) {
	ui := newPendingUI(t)
	expire := ui.ShowQuestion("h", "q", []struct{ Label, Description string }{{Label: "A"}}, false, nil)
	expire()
	waitPageGone(t, ui, "question_modal")
	expire()
	// Barrier: let the second (no-op) expiry run before asserting.
	barrier := make(chan struct{})
	ui.queueUpdate(func() { close(barrier) })
	<-barrier
	if ui.modalDepth != 0 {
		t.Fatalf("modalDepth = %d after double expiry, want 0", ui.modalDepth)
	}
}

// TestStaleExpiryDoesNotDismissNewerPrompt pins the replacement race
// (Robin, yaah-i8a8): Show replaces the page, and an older prompt's Done
// can close before its expire runs on the UI queue. The stale expiry must
// be a no-op — the newer prompt's modal stays up until its own asker
// stops waiting.
func TestStaleExpiryDoesNotDismissNewerPrompt(t *testing.T) {
	ui := newPendingUI(t)
	oldAnswers := make(chan string, 1)
	oldDone := make(chan struct{})
	ui.handleControlMsg(&control.Question{
		Header: "old", Question: "q",
		Options:  []control.Option{{Label: "A"}},
		AnswerCh: oldAnswers, Done: oldDone,
	})
	newAnswers := make(chan string, 1)
	newDone := make(chan struct{})
	ui.handleControlMsg(&control.Question{
		Header: "new", Question: "q",
		Options:  []control.Option{{Label: "B"}},
		AnswerCh: newAnswers, Done: newDone,
	})

	// The old asker gives up AFTER the new prompt replaced the page.
	close(oldDone)
	barrier := make(chan struct{})
	ui.queueUpdate(func() { close(barrier) })
	<-barrier

	if !pageProbe(t, ui, "question_modal") {
		t.Fatal("stale expiry dismissed the newer prompt's modal")
	}
	close(newDone)
	waitPageGone(t, ui, "question_modal")
	// Layer reuse: the replacement never added a second layer, so the
	// newer prompt's expiry releases the only one (Robin round 2).
	if ui.modalDepth != 0 {
		t.Fatalf("modalDepth = %d after replacement + expiry, want 0", ui.modalDepth)
	}
}
