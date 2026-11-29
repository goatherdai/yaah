package jobs

import (
	"context"
	"testing"
	"time"
)

type memoryJobStore struct {
	rows map[string]StoredJob
}

func newMemoryJobStore() *memoryJobStore {
	return &memoryJobStore{rows: make(map[string]StoredJob)}
}

func (s *memoryJobStore) SaveFinished(sessionID string, job StoredJob) error {
	s.rows[job.ID] = job
	return nil
}

func (s *memoryJobStore) ListFinished(sessionID string) ([]StoredJob, error) {
	out := make([]StoredJob, 0, len(s.rows))
	for _, row := range s.rows {
		out = append(out, row)
	}
	return out, nil
}

func (s *memoryJobStore) DeleteFinished(sessionID, id string) error {
	delete(s.rows, id)
	return nil
}

// TestBackgroundJobs_PersistAndRehydrate pins yaah-1559: a terminal job's
// record survives a new manager, while a never-dispatched id stays unknown.
func TestBackgroundJobs_PersistAndRehydrate(t *testing.T) {
	store := newMemoryJobStore()
	m := NewSessionBackgroundJobs("sess-1", store)
	defer m.Close()

	runner := func(context.Context, string, SubAgentParams) (string, error) {
		return "the full report", nil
	}
	id, err := m.Launch(context.Background(), runner, "reviewer", "task", "x", SubAgentParams{}, 0)
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	waitForJob(t, m, id, 2*time.Second)

	stored, ok := store.rows[id]
	if !ok || stored.Result != "the full report" || stored.Status != BGStatusCompleted {
		t.Fatalf("stored job = %+v (ok=%v)", stored, ok)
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
	next, err := resumed.Launch(context.Background(), runner, "reviewer", "next", "x", SubAgentParams{}, 0)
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

	runner := func(context.Context, string, SubAgentParams) (string, error) { return "done", nil }
	for i := 0; i < 3; i++ {
		id, err := m.Launch(context.Background(), runner, "worker", "task", "x", SubAgentParams{}, 0)
		if err != nil {
			t.Fatalf("Launch %d: %v", i, err)
		}
		waitForJob(t, m, id, 2*time.Second)
	}
	if len(store.rows) != 1 {
		t.Fatalf("stored %d finished jobs, want the cap of 1: %v", len(store.rows), store.rows)
	}
}
