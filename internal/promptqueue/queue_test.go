package promptqueue

import (
	"fmt"
	"sync"
	"testing"
)

func TestQueueBoundedFIFO(t *testing.T) {
	seq := 0
	q := New(2, func() string {
		seq++
		return fmt.Sprintf("q%d", seq)
	})
	if q.Cap() != 2 || q.Len() != 0 {
		t.Fatalf("new queue = len %d cap %d, want 0/2", q.Len(), q.Cap())
	}
	first, ok := q.Enqueue("one")
	if !ok || first.ID != "q1" || first.Text != "one" {
		t.Fatalf("first enqueue = %+v, %v", first, ok)
	}
	second, ok := q.Enqueue("two")
	if !ok || second.ID != "q2" {
		t.Fatalf("second enqueue = %+v, %v", second, ok)
	}
	if _, ok := q.Enqueue("three"); ok {
		t.Fatal("enqueue succeeded on a full queue")
	}
	if q.Len() != 2 {
		t.Fatalf("full enqueue changed len to %d", q.Len())
	}
	entries := q.TakeAll()
	if len(entries) != 2 || entries[0] != first || entries[1] != second {
		t.Fatalf("TakeAll = %+v, want FIFO [%+v %+v]", entries, first, second)
	}
	if q.Len() != 0 || len(q.TakeAll()) != 0 {
		t.Fatal("TakeAll did not empty the queue")
	}
}

func TestQueueRemoveAndGet(t *testing.T) {
	seq := 0
	q := New(3, func() string {
		seq++
		return fmt.Sprintf("q%d", seq)
	})
	entry, _ := q.Enqueue("one")
	other, _ := q.Enqueue("two")
	if got, ok := q.Get(entry.ID); !ok || got != entry {
		t.Fatalf("Get = %+v, %v, want %+v", got, ok, entry)
	}
	if got, ok := q.Remove(entry.ID); !ok || got != entry {
		t.Fatalf("Remove = %+v, %v, want %+v", got, ok, entry)
	}
	if _, ok := q.Remove(entry.ID); ok {
		t.Fatal("second Remove found an already removed entry")
	}
	if _, ok := q.Get("unknown"); ok {
		t.Fatal("Get found an unknown id")
	}
	if _, ok := q.Remove(""); ok {
		t.Fatal("Remove accepted an empty id")
	}
	entries := q.TakeAll()
	if len(entries) != 1 || entries[0] != other {
		t.Fatalf("remaining entries = %+v, want only %+v", entries, other)
	}
}

func TestQueueSharedIDAllocator(t *testing.T) {
	seq := 0
	next := func() string {
		seq++
		return fmt.Sprintf("q%d", seq)
	}
	steer := New(2, next)
	followUp := New(2, next)
	a, _ := steer.Enqueue("steer")
	b, _ := followUp.Enqueue("follow-up")
	c, _ := steer.Enqueue("steer again")
	if a.ID != "q1" || b.ID != "q2" || c.ID != "q3" {
		t.Fatalf("shared ids = %q, %q, %q; want q1, q2, q3", a.ID, b.ID, c.ID)
	}
}

func TestQueueRequeuePreservesIDAndCapacity(t *testing.T) {
	q := New(1, func() string { return "new-id" })
	entry := Entry{ID: "kept", Text: "message"}
	if !q.Requeue(entry) {
		t.Fatal("Requeue refused an empty queue")
	}
	if q.Requeue(Entry{ID: "other", Text: "overflow"}) {
		t.Fatal("Requeue succeeded on a full queue")
	}
	entries := q.TakeAll()
	if len(entries) != 1 || entries[0] != entry {
		t.Fatalf("TakeAll = %+v, want the unchanged entry %+v", entries, entry)
	}
}

func TestQueueRemoveTakeOrdering(t *testing.T) {
	t.Run("remove then take", func(t *testing.T) {
		q := New(1, func() string { return "q1" })
		entry, _ := q.Enqueue("message")
		if got, ok := q.Remove(entry.ID); !ok || got != entry {
			t.Fatalf("Remove = %+v, %v", got, ok)
		}
		if entries := q.TakeAll(); len(entries) != 0 {
			t.Fatalf("TakeAll after Remove = %+v, want empty", entries)
		}
	})
	t.Run("take then remove", func(t *testing.T) {
		q := New(1, func() string { return "q1" })
		entry, _ := q.Enqueue("message")
		entries := q.TakeAll()
		if len(entries) != 1 || entries[0] != entry {
			t.Fatalf("TakeAll = %+v, want %+v", entries, entry)
		}
		if _, ok := q.Remove(entry.ID); ok {
			t.Fatal("Remove found an entry already taken")
		}
	})
}

func TestQueueConcurrentAccess(t *testing.T) {
	seq := 0
	var seqMu sync.Mutex
	q := New(64, func() string {
		seqMu.Lock()
		defer seqMu.Unlock()
		seq++
		return fmt.Sprintf("q%d", seq)
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				q.Enqueue("message")
				q.Len()
				q.TakeAll()
			}
		}()
	}
	wg.Wait()
}
