package yaah

import (
	"testing"

	"github.com/goatherdai/yaah/internal/tui/transcript"
)

// TestAgentSessionSteerReportsDroppedMessage pins the contract the TUI's
// steer/follow-up hooks depend on: a full queue DROPS the message (the drop is
// reported to the operator as a control status) and says so, so a driver that
// echoes pending input can skip the echo instead of rendering a message that
// will never run as permanently queued (yaah-1616.7).
func TestAgentSessionSteerReportsDroppedMessage(t *testing.T) {
	sess := &agentSession{
		steerCh:    make(chan string, 1),
		followupCh: make(chan string, 1),
	}

	if !sess.Steer("first") {
		t.Fatal("Steer reported a drop with a free queue slot")
	}
	if sess.Steer("second") {
		t.Fatal("Steer reported success on a full queue")
	}
	if got := <-sess.steerCh; got != "first" {
		t.Fatalf("steer queue holds %q, want the accepted first message", got)
	}

	if !sess.FollowUp("first") {
		t.Fatal("FollowUp reported a drop with a free queue slot")
	}
	if sess.FollowUp("second") {
		t.Fatal("FollowUp reported success on a full queue")
	}
	if got := <-sess.followupCh; got != "first" {
		t.Fatalf("follow-up queue holds %q, want the accepted first message", got)
	}
}

// fakePendingEcho records the pending rows the steer/follow-up hooks echo.
type fakePendingEcho struct {
	classes []transcript.PromptClass
	texts   []string
}

func (f *fakePendingEcho) EchoPendingPrompt(text string, class transcript.PromptClass) {
	f.classes = append(f.classes, class)
	f.texts = append(f.texts, text)
}

// TestSteerFollowUpHooks_NoPendingRowWhenQueueIsFull pins the gating of
// finding 6: a REJECTED steer or follow-up (full queue, Steer returns false)
// must produce NO pending transcript row, because a row for a message that will
// never run would render as permanently pending and a later same-class drain
// would falsely settle it.
//
// The session under test is the real agentSession, so the bool is production's.
// The echo target is a recorder rather than a *tui.App because building a live
// TUI here would start goroutines and a real transcript for an assertion the
// app-level test already covers (internal/tui's
// TestEchoPendingPrompt_SteerRendersPendingIcon pins that an accepted echo
// renders the 👉 row). What this test therefore does NOT cover end to end is
// the concrete App's row: the composition (bool gate + EchoPendingPrompt) and
// both halves separately are covered.
func TestSteerFollowUpHooks_NoPendingRowWhenQueueIsFull(t *testing.T) {
	sess := &agentSession{
		steerCh:    make(chan string, 1),
		followupCh: make(chan string, 1),
	}
	echo := &fakePendingEcho{}
	onSteer, onFollowUp := steerFollowUpHooks(echo, sess)

	// Both queues full: both submissions are dropped, and nothing is echoed.
	sess.steerCh <- "occupant"
	sess.followupCh <- "occupant"
	onSteer("dropped steer")
	onFollowUp("dropped follow-up")
	if len(echo.classes) != 0 {
		t.Fatalf("a rejected message rendered %d pending rows, want 0: %+v", len(echo.classes), echo.texts)
	}

	// Accepted messages are echoed, tagged with their own class so the matching
	// ingest notice settles them.
	<-sess.steerCh
	<-sess.followupCh
	onSteer("accepted steer")
	onFollowUp("accepted follow-up")
	if len(echo.classes) != 2 {
		t.Fatalf("echoed %d rows, want 2: %+v", len(echo.classes), echo.texts)
	}
	if echo.classes[0] != transcript.PromptSteer || echo.texts[0] != "accepted steer" {
		t.Fatalf("steer echo = (%v, %q), want (PromptSteer, %q)", echo.classes[0], echo.texts[0], "accepted steer")
	}
	if echo.classes[1] != transcript.PromptFollowUp || echo.texts[1] != "accepted follow-up" {
		t.Fatalf("follow-up echo = (%v, %q), want (PromptFollowUp, %q)", echo.classes[1], echo.texts[1], "accepted follow-up")
	}
}
