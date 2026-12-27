// Package promptqueue holds user-typed steering and follow-up messages until
// the agent loop drains them. Entries carry caller-allocated ids so a client
// can remove or move a message that has not been ingested yet.
package promptqueue

import "sync"

// Entry is one queued user message. Text is exactly what the user typed; the
// pipeline adds model-facing prefixes when it delivers the entry.
type Entry struct {
	ID   string
	Text string
}

// Queue is a bounded, thread-safe FIFO. Its zero value is not usable; use New.
type Queue struct {
	mu      sync.Mutex
	entries []Entry
	limit   int
	nextID  func() string
}

// New creates a queue holding at most limit entries. nextID allocates each
// accepted entry's id; both of a session's queues may share one allocator so
// their ids never collide. A shared allocator must be safe for concurrent use.
// A nil allocator yields empty ids, which are reserved for messages that were
// never addressable (legacy channel input).
func New(limit int, nextID func() string) *Queue {
	if limit < 0 {
		limit = 0
	}
	return &Queue{limit: limit, nextID: nextID}
}

// Enqueue appends text with a freshly allocated id. It returns false and
// leaves the queue unchanged when the queue is full.
func (q *Queue) Enqueue(text string) (Entry, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.entries) >= q.limit {
		return Entry{}, false
	}
	entry := Entry{Text: text}
	if q.nextID != nil {
		entry.ID = q.nextID()
	}
	q.entries = append(q.entries, entry)
	return entry, true
}

// Requeue appends an existing entry without allocating a new id. A session
// uses it to move input between queues while holding its cross-queue mutex.
// False leaves the queue unchanged when full.
func (q *Queue) Requeue(entry Entry) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.entries) >= q.limit {
		return false
	}
	q.entries = append(q.entries, entry)
	return true
}

// Remove deletes and returns the entry with id. Unknown and empty ids are not
// found; an empty id never identifies a user-typed queue entry.
func (q *Queue) Remove(id string) (Entry, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if id == "" {
		return Entry{}, false
	}
	for i, entry := range q.entries {
		if entry.ID == id {
			copy(q.entries[i:], q.entries[i+1:])
			q.entries[len(q.entries)-1] = Entry{}
			q.entries = q.entries[:len(q.entries)-1]
			return entry, true
		}
	}
	return Entry{}, false
}

// Get returns the entry with id without removing it.
func (q *Queue) Get(id string) (Entry, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if id == "" {
		return Entry{}, false
	}
	for _, entry := range q.entries {
		if entry.ID == id {
			return entry, true
		}
	}
	return Entry{}, false
}

// TakeAll atomically drains the queue in FIFO order. The returned slice is
// independent of the queue, which is then empty and ready for new entries.
func (q *Queue) TakeAll() []Entry {
	q.mu.Lock()
	defer q.mu.Unlock()
	entries := q.entries
	q.entries = nil
	return entries
}

// Len reports how many entries are queued.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.entries)
}

// Cap reports the queue's entry capacity.
func (q *Queue) Cap() int {
	return q.limit
}
