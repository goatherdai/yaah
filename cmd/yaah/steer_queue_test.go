package yaah

import (
	"fmt"
	"testing"

	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/tui/transcript"
)

// newTestPromptQueues builds the two user queues with one shared id allocator,
// matching the production wiring's session-lifetime id namespace.
func newTestPromptQueues(steerCap, followUpCap int) (*promptqueue.Queue, *promptqueue.Queue) {
	seq := 0
	next := func() string {
		seq++
		return fmt.Sprintf("q%d", seq)
	}
	return promptqueue.New(steerCap, next), promptqueue.New(followUpCap, next)
}

// TestAgentSessionSteerReportsDroppedMessage pins the contract the TUI's
// steer/follow-up hooks depend on: a full queue DROPS the message (the drop is
// reported to the operator as a control status) and says so, so a driver that
// echoes pending input can skip the echo instead of rendering a message that
// will never run as permanently queued (yaah-1616.7).
func TestAgentSessionSteerReportsDroppedMessage(t *testing.T) {
	steerQueue, followUpQueue := newTestPromptQueues(1, 1)
	sess := &agentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}

	if !sess.Steer("first") {
		t.Fatal("Steer reported a drop with a free queue slot")
	}
	if sess.Steer("second") {
		t.Fatal("Steer reported success on a full queue")
	}
	entries := sess.steerQueue.TakeAll()
	if len(entries) != 1 || entries[0].Text != "first" {
		t.Fatalf("steer queue holds %+v, want the accepted first message", entries)
	}

	if !sess.FollowUp("first") {
		t.Fatal("FollowUp reported a drop with a free queue slot")
	}
	if sess.FollowUp("second") {
		t.Fatal("FollowUp reported success on a full queue")
	}
	entries = sess.followUpQueue.TakeAll()
	if len(entries) != 1 || entries[0].Text != "first" {
		t.Fatalf("follow-up queue holds %+v, want the accepted first message", entries)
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
	steerQueue, followUpQueue := newTestPromptQueues(1, 1)
	sess := &agentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
	echo := &fakePendingEcho{}
	onSteer, onFollowUp := steerFollowUpHooks(echo, sess)

	// Both queues full: both submissions are dropped, and nothing is echoed.
	sess.steerQueue.Enqueue("occupant")
	sess.followUpQueue.Enqueue("occupant")
	onSteer("dropped steer")
	onFollowUp("dropped follow-up")
	if len(echo.classes) != 0 {
		t.Fatalf("a rejected message rendered %d pending rows, want 0: %+v", len(echo.classes), echo.texts)
	}

	// Accepted messages are echoed, tagged with their own class so the matching
	// ingest notice settles them.
	sess.steerQueue.TakeAll()
	sess.followUpQueue.TakeAll()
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

func TestAgentSessionAddressablePromptQueues(t *testing.T) {
	t.Run("ids are unique across both queues", func(t *testing.T) {
		steerQueue, followUpQueue := newTestPromptQueues(3, 3)
		sess := &agentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
		steerID, ok := sess.EnqueueSteer("steer")
		if !ok {
			t.Fatal("EnqueueSteer refused a free slot")
		}
		followUpID, ok := sess.EnqueueFollowUp("follow-up")
		if !ok {
			t.Fatal("EnqueueFollowUp refused a free slot")
		}
		if steerID != "q1" || followUpID != "q2" || steerID == followUpID {
			t.Fatalf("ids = %q and %q, want unique q1/q2", steerID, followUpID)
		}
	})

	t.Run("unqueue removes from either queue while idle", func(t *testing.T) {
		steerQueue, followUpQueue := newTestPromptQueues(2, 2)
		sess := &agentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
		steerID, _ := sess.EnqueueSteer("steer")
		followUpID, _ := sess.EnqueueFollowUp("follow-up")
		entry, kind, ok := sess.UnqueueKind(steerID)
		if !ok || kind != "steer" || entry.Text != "steer" {
			t.Fatalf("UnqueueKind(steer) = %+v, %q, %v", entry, kind, ok)
		}
		entry, ok = sess.Unqueue(followUpID)
		if !ok || entry.Text != "follow-up" {
			t.Fatalf("Unqueue(follow-up) = %+v, %v", entry, ok)
		}
		if _, ok := sess.Unqueue(followUpID); ok {
			t.Fatal("second Unqueue found an already removed entry")
		}
	})

	t.Run("move preserves id and full target leaves source in place", func(t *testing.T) {
		steerQueue, followUpQueue := newTestPromptQueues(1, 1)
		sess := &agentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
		id, _ := sess.EnqueueSteer("move me")
		blockerID, _ := sess.EnqueueFollowUp("blocker")
		if entry, moved, queued := sess.MoveQueued(id, "followup"); moved || !queued {
			t.Fatalf("MoveQueued with a full target = %+v, moved %v, queued %v; want the entry left in place and reported queued", entry, moved, queued)
		}
		if entry, ok := steerQueue.Get(id); !ok || entry.Text != "move me" {
			t.Fatalf("full move changed source: %+v, %v", entry, ok)
		}
		if entry, ok := followUpQueue.Get(blockerID); !ok || entry.Text != "blocker" {
			t.Fatalf("full move changed target: %+v, %v", entry, ok)
		}
		if _, ok := sess.Unqueue(blockerID); !ok {
			t.Fatal("could not clear target")
		}
		entry, moved, _ := sess.MoveQueued(id, "followup")
		if !moved || entry.ID != id || entry.Text != "move me" {
			t.Fatalf("MoveQueued = %+v, %v, want id %q preserved", entry, moved, id)
		}
		if steerQueue.Len() != 0 || followUpQueue.Len() != 1 {
			t.Fatalf("move left queue lengths %d/%d, want 0/1", steerQueue.Len(), followUpQueue.Len())
		}
		if _, moved, queued := sess.MoveQueued(id, "invalid"); moved || queued {
			t.Fatal("MoveQueued accepted an invalid kind")
		}
		// A same-queue move is a no-op success even when that queue is full:
		// nothing has to be added, and a refusal would read as delivery.
		if entry, moved, _ := sess.MoveQueued(id, "followup"); !moved || entry.ID != id {
			t.Fatalf("same-queue move on a full target = %+v, %v, want a no-op success", entry, moved)
		}
	})

	t.Run("take then unqueue returns false", func(t *testing.T) {
		steerQueue, followUpQueue := newTestPromptQueues(1, 1)
		sess := &agentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
		id, _ := sess.EnqueueSteer("already taken")
		entries := steerQueue.TakeAll()
		if len(entries) != 1 || entries[0].ID != id {
			t.Fatalf("TakeAll = %+v, want id %q", entries, id)
		}
		if _, ok := sess.Unqueue(id); ok {
			t.Fatal("Unqueue found an entry the loop already took")
		}
		if _, moved, queued := sess.MoveQueued(id, "followup"); moved || queued {
			t.Fatal("MoveQueued found an entry the loop already took")
		}
	})

	// A drain between the removal and requeue halves of a move misses the
	// entry; the following drain finds it in the target. It is never duplicated.
	t.Run("drain between move halves delivers on next pass", func(t *testing.T) {
		steerQueue, followUpQueue := newTestPromptQueues(1, 1)
		sess := &agentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
		id, _ := sess.EnqueueSteer("move me")
		entry, ok := steerQueue.Remove(id)
		if !ok {
			t.Fatal("Remove failed")
		}
		if entries := steerQueue.TakeAll(); len(entries) != 0 {
			t.Fatalf("old-queue drain = %+v, want empty during move", entries)
		}
		if !followUpQueue.Requeue(entry) {
			t.Fatal("Requeue failed")
		}
		entries := followUpQueue.TakeAll()
		if len(entries) != 1 || entries[0] != entry {
			t.Fatalf("next drain = %+v, want exactly %+v", entries, entry)
		}
	})
}
