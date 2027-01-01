package engine

import (
	"fmt"
	"testing"

	"github.com/goatherdai/yaah/internal/promptqueue"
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
	sess := &AgentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}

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

func TestAgentSessionAddressablePromptQueues(t *testing.T) {
	t.Run("ids are unique across both queues", func(t *testing.T) {
		steerQueue, followUpQueue := newTestPromptQueues(3, 3)
		sess := &AgentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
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
		sess := &AgentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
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
		sess := &AgentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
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
		sess := &AgentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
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
		sess := &AgentSession{steerQueue: steerQueue, followUpQueue: followUpQueue}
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
