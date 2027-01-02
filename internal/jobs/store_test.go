package jobs

import (
	"context"
	"sync"
	"testing"
	"time"
)

type memoryJobStore struct {
	mu   sync.Mutex
	rows map[string]StoredJob
}

// waitForRow polls under the store lock: SaveFinished runs after the job's
// status flips to terminal, so reading rows immediately after waitForJob is
// both a race and a flaky missing-row failure (review finding M3).
func (s *memoryJobStore) waitForRow(t *testing.T, id string) StoredJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		row, ok := s.rows[id]
		s.mu.Unlock()
		if ok {
			return row
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job %s was never persisted", id)
	return StoredJob{}
}

func (s *memoryJobStore) waitForDelivered(t *testing.T, id string) StoredJob {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		row := s.rows[id]
		s.mu.Unlock()
		if row.Delivered {
			return row
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job %s was never marked delivered", id)
	return StoredJob{}
}

func (s *memoryJobStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rows)
}

func newMemoryJobStore() *memoryJobStore {
	return &memoryJobStore{rows: make(map[string]StoredJob)}
}

func (s *memoryJobStore) SaveFinished(sessionID string, job StoredJob) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[job.ID] = job
	return nil
}

func (s *memoryJobStore) ListFinished(sessionID string) ([]StoredJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]StoredJob, 0, len(s.rows))
	for _, row := range s.rows {
		out = append(out, row)
	}
	return out, nil
}

func (s *memoryJobStore) MarkDelivered(sessionID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if row, ok := s.rows[id]; ok {
		row.Delivered = true
		s.rows[id] = row
	}
	return nil
}

func (s *memoryJobStore) DeleteFinished(sessionID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.rows, id)
	return nil
}

// TestBackgroundJobs_PersistAndRehydrate pins yaah-1559: a terminal job's
// record survives a new manager, while a never-dispatched id stays unknown.
func TestBackgroundJobs_PersistAndRehydrate(t *testing.T) {
	store := newMemoryJobStore()
	m := NewSessionBackgroundJobs("sess-1", store)
	defer m.Close()

	runner := func(context.Context, SubAgentRun, string, SubAgentParams) (SubAgentResult, error) {
		return SubAgentResult{Text: "the full report"}, nil
	}
	id, err := m.Launch(context.Background(), runner, "reviewer", "task", "x", SubAgentParams{}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	waitForJob(t, m, id, 2*time.Second)

	stored := store.waitForDelivered(t, id)
	if stored.Result != "the full report" || stored.Status != BGStatusCompleted || !stored.Delivered {
		t.Fatalf("stored job = %+v, want a delivered completed record", stored)
	}

	// A restarted session gets a fresh manager over the same store.
	resumed := NewSessionBackgroundJobs("sess-1", store)
	defer resumed.Close()
	if err := resumed.Rehydrate(context.Background()); err != nil {
		t.Fatalf("Rehydrate: %v", err)
	}
	st, ok := resumed.Status(id)
	if !ok || st.StillRunning || st.Status != BGStatusCompleted {
		t.Fatalf("rehydrated status = %+v (ok=%v)", st, ok)
	}
	if st.ResultTotalBytes != len("the full report") {
		t.Errorf("result_total_bytes = %d, want %d", st.ResultTotalBytes, len("the full report"))
	}
	page, ok := resumed.ResultPage(id, 4, 100)
	if !ok || page.Text != "full report" {
		t.Errorf("rehydrated page = %q (ok=%v), want a slice of the full report", page.Text, ok)
	}
	if _, ok := resumed.Status("bg-99999"); ok {
		t.Error("a never-dispatched id became known after rehydration")
	}

	// The resumed manager must not mint an id that collides with a restored
	// record.
	next, err := resumed.Launch(context.Background(), runner, "reviewer", "next", "x", SubAgentParams{}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch after rehydrate: %v", err)
	}
	if next == id {
		t.Errorf("reused id %s after rehydration", next)
	}
}

func TestBackgroundJobs_PersistedCap(t *testing.T) {
	store := newMemoryJobStore()
	m := NewSessionBackgroundJobs("sess-1", store)
	m.maxKept = 1
	defer m.Close()

	runner := func(context.Context, SubAgentRun, string, SubAgentParams) (SubAgentResult, error) {
		return SubAgentResult{Text: "done"}, nil
	}
	for i := 0; i < 3; i++ {
		id, err := m.Launch(context.Background(), runner, "worker", "task", "x", SubAgentParams{}, 0, SubAgentWorld{})
		if err != nil {
			t.Fatalf("Launch %d: %v", i, err)
		}
		waitForJob(t, m, id, 2*time.Second)
	}
	if got := store.count(); got != 1 {
		t.Fatalf("stored %d finished jobs, want the cap of 1", got)
	}
}

func TestBackgroundJobs_RehydratedTerminalWaitAndError(t *testing.T) {
	store := newMemoryJobStore()
	if err := store.SaveFinished("sess-1", StoredJob{
		ID: "bg-7", Status: BGStatusFailed, Error: "runner exploded", Result: "partial",
		ResultAvailable: true, ResultTotalBytes: 7, StartedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}

	m := NewSessionBackgroundJobs("sess-1", store)
	defer m.Close()
	var woke int
	m.SetWakeHook(func(job BackgroundJobStatus, result string, err error) bool {
		woke++
		return true
	})
	if err := m.Rehydrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if woke != 1 {
		t.Errorf("rehydrate woke %d undelivered completions, want 1", woke)
	}
	if row := store.waitForRow(t, "bg-7"); !row.Delivered {
		t.Error("rehydrated completion was not marked delivered")
	}

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	st, ok := m.Wait(ctx, "bg-7")
	if !ok || st.Status != BGStatusFailed || st.Error != "runner exploded" {
		t.Fatalf("rehydrated wait = %+v (ok=%v), want failed job with its error", st, ok)
	}
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Errorf("Wait on a rehydrated terminal job took %v", elapsed)
	}
	if m.Cancel("bg-7") {
		t.Error("Cancel reported success on an already-terminal rehydrated job")
	}
}
