package todo

import (
	"errors"
	"strings"
	"testing"
)

func TestTodoStore_Format(t *testing.T) {
	store := NewStore()
	store.Replace([]Item{
		{ID: "task-1", Content: "Implement feature A", Status: "completed", Priority: "high"},
		{ID: "task-2", Content: "Write tests", Status: "in_progress", Priority: "medium"},
		{ID: "task-3", Content: "Deploy", Status: "pending", Priority: "low"},
	})

	output := store.Format()
	if len(output) == 0 {
		t.Error("expected non-empty format output")
	}
	if !containsStr(output, "\u2713") {
		t.Error("expected checkmark for completed task")
	}
}

func TestTodoStore_Empty(t *testing.T) {
	store := NewStore()
	todos := store.List()
	if len(todos) != 0 {
		t.Errorf("expected 0 todos, got %d", len(todos))
	}
	if store.Format() != "" {
		t.Error("expected empty format for empty store")
	}
}

func containsStr(s, substr string) bool {
	return len(s) >= len(substr) && searchString(s, substr)
}

func searchString(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// fakePersister records the last saved list without any storage behind it.
type fakePersister struct {
	saved   []Item
	saveErr error
	loadErr error
}

func (f *fakePersister) SaveTodos(items []Item) error {
	f.saved = items
	return f.saveErr
}

func (f *fakePersister) LoadTodos() ([]Item, error) { return f.saved, f.loadErr }

// TestTodoStore_SetPersister pins the late attach: the store is built before
// the session id exists and the persister — whose type is the session scope
// — is attached once it resolves, with the list loading through it
// (yaah-dax8).
func TestTodoStore_SetPersister(t *testing.T) {
	store := NewStore()
	p := &fakePersister{saved: []Item{{ID: "td-1", Content: "restored", Status: "pending"}}}

	store.SetPersister(p)
	if err := store.LoadFromDB(); err != nil {
		t.Fatalf("LoadFromDB() error: %v", err)
	}
	if todos := store.List(); len(todos) != 1 || todos[0].Content != "restored" {
		t.Fatalf("List() = %+v, want the persisted list after the attach", todos)
	}

	store.Replace([]Item{{ID: "td-1", Content: "restored", Status: "completed"}})
	if len(p.saved) != 1 || p.saved[0].Status != "completed" {
		t.Fatalf("the attach did not route saves through the persister: %+v", p.saved)
	}
}

// TestTodoStore_OpenCount pins the count the run-start notice and the
// run-end view notice report: pending and in progress items are open,
// completed and cancelled are not (yaah-dax8).
func TestTodoStore_OpenCount(t *testing.T) {
	store := NewStore()
	store.Replace([]Item{
		{ID: "td-1", Content: "done", Status: "completed"},
		{ID: "td-2", Content: "cancelled", Status: "cancelled"},
		{ID: "td-3", Content: "queued", Status: "pending"},
		{ID: "td-4", Content: "running", Status: "in_progress"},
	})
	if got := store.OpenCount(); got != 2 {
		t.Fatalf("OpenCount() = %d, want 2 (pending + in_progress)", got)
	}

	store.Replace([]Item{{ID: "td-1", Content: "done", Status: "completed"}})
	if got := store.OpenCount(); got != 0 {
		t.Fatalf("OpenCount() = %d, want 0 on an all-terminal list", got)
	}

	empty := NewStore()
	if got := empty.OpenCount(); got != 0 {
		t.Fatalf("OpenCount() = %d, want 0 on an empty list", got)
	}
}

// TestTodoStore_ReplaceSurfacesSaveError pins the sole write path's failure
// contract (yaah-1616.5, Robin r1 on PR #631): Replace reports a failed save
// so the caller can warn that a resume restores the older list, while the
// in-memory list still takes the new items — the running session is not
// rolled back to a list the model just replaced.
func TestTodoStore_ReplaceSurfacesSaveError(t *testing.T) {
	store := NewStore()
	p := &fakePersister{saveErr: errors.New("disk full")}
	store.SetPersister(p)

	err := store.Replace([]Item{{ID: "td-1", Content: "new list", Status: "pending"}})
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("Replace() error = %v, want the persister's failure", err)
	}
	if todos := store.List(); len(todos) != 1 || todos[0].Content != "new list" {
		t.Fatalf("List() = %+v, want the in-memory list to keep the new items", todos)
	}
}

// TestStoreSetPersisterLoadFromDBConcurrent pins the LoadFromDB
// synchronization (Robin r1): SetPersister mutates the persister under the
// store lock, so a load in flight must snapshot it under the same lock.
// The race is only observable under -race; the loop hands the detector
// both orderings.
func TestStoreSetPersisterLoadFromDBConcurrent(t *testing.T) {
	store := NewStore()
	store.SetPersister(&fakePersister{saved: []Item{{ID: "td-1"}}})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			store.SetPersister(&fakePersister{})
		}
	}()
	for i := 0; i < 200; i++ {
		if err := store.LoadFromDB(); err != nil {
			t.Fatalf("LoadFromDB() error: %v", err)
		}
	}
	<-done
}
