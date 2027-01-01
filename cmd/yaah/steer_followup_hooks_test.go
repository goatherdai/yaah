package yaah

import (
	"fmt"
	"testing"

	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/tui/transcript"
)

// newTestPromptQueues builds the two user queues with one shared id allocator,
// matching the production wiring's session-lifetime id namespace. It mirrors
// internal/engine/steer_queue_test.go's copy, which serves the engine's own
// session tests; this copy serves the cmd-local ones (this file and
// tui_stop_test.go).
func newTestPromptQueues(steerCap, followUpCap int) (*promptqueue.Queue, *promptqueue.Queue) {
	seq := 0
	next := func() string {
		seq++
		return fmt.Sprintf("q%d", seq)
	}
	return promptqueue.New(steerCap, next), promptqueue.New(followUpCap, next)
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
// The session under test is the real engine session, so the bool is
// production's; it is built through engine.NewAgentSession, and the test drives
// its two queues through the locals it handed the constructor — a session's
// queue fields stay unexported behind it.
// The echo target is a recorder rather than a *tui.App because building a live
// TUI here would start goroutines and a real transcript for an assertion the
// app-level test already covers (internal/tui's
// TestEchoPendingPrompt_SteerRendersPendingIcon pins that an accepted echo
// renders the 👉 row). What this test therefore does NOT cover end to end is
// the concrete App's row: the composition (bool gate + EchoPendingPrompt) and
// both halves separately are covered.
func TestSteerFollowUpHooks_NoPendingRowWhenQueueIsFull(t *testing.T) {
	steerQueue, followUpQueue := newTestPromptQueues(1, 1)
	sess := engine.NewAgentSession(engine.Init{SteerQueue: steerQueue, FollowUpQueue: followUpQueue})
	echo := &fakePendingEcho{}
	onSteer, onFollowUp := steerFollowUpHooks(echo, sess)

	// Both queues full: both submissions are dropped, and nothing is echoed.
	steerQueue.Enqueue("occupant")
	followUpQueue.Enqueue("occupant")
	onSteer("dropped steer")
	onFollowUp("dropped follow-up")
	if len(echo.classes) != 0 {
		t.Fatalf("a rejected message rendered %d pending rows, want 0: %+v", len(echo.classes), echo.texts)
	}

	// Accepted messages are echoed, tagged with their own class so the matching
	// ingest notice settles them.
	steerQueue.TakeAll()
	followUpQueue.TakeAll()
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
