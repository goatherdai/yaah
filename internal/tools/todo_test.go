package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/todo"
)

func TestTodoWriteTool_Execute(t *testing.T) {
	tests := []struct {
		name    string
		args    string
		wantErr bool
		want    string
	}{
		{
			name: "normal array",
			args: `{"todos":[{"content":"task 1","status":"pending","priority":"high"}]}`,
			want: "Updated todo list: 1 total, 0 completed, 0 in progress, 1 pending",
		},
		{
			name: "string-encoded array",
			args: `{"todos":"[{\"content\":\"task 1\",\"status\":\"completed\",\"priority\":\"low\"}]"}`,
			want: "Updated todo list: 1 total, 1 completed, 0 in progress, 0 pending",
		},
		{
			name: "string-encoded array multiple items",
			args: `{"todos":"[{\"content\":\"a\",\"status\":\"pending\"},{\"content\":\"b\",\"status\":\"in_progress\"}]"}`,
			want: "Updated todo list: 2 total, 0 completed, 1 in progress, 1 pending",
		},
		{
			name: "empty object gives empty list",
			args: `{}`,
			want: "Updated todo list: 0 total, 0 completed, 0 in progress, 0 pending",
		},
		{
			name:    "invalid json",
			args:    `not json`,
			wantErr: true,
		},
		{
			name:    "todos is number",
			args:    `{"todos": 42}`,
			wantErr: true,
		},
		{
			name:    "invalid status is rejected",
			args:    `{"todos":[{"content":"task","status":"done"}]}`,
			wantErr: true,
		},
		{
			name:    "invalid priority is rejected",
			args:    `{"todos":[{"content":"task","status":"pending","priority":"urgent"}]}`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tool := &TodoWriteTool{Store: todo.NewStore()}
			got, err := tool.Execute(context.Background(), tt.args)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// failingPersister rejects every save, standing in for a broken SQLite
// session.
type failingPersister struct{}

func (failingPersister) SaveTodos(items []todo.Item) error {
	return errors.New("sqlite: no space left on device")
}
func (failingPersister) LoadTodos() ([]todo.Item, error) { return nil, nil }

// TestTodoWriteTool_ExecuteSurfacesSaveError pins the tool side of the
// write path's failure contract (yaah-1616.5, Robin r1 on PR #631): a failed
// persist must not report success — the model is told the list is live for
// this session but a resume restores the older one.
func TestTodoWriteTool_ExecuteSurfacesSaveError(t *testing.T) {
	store := todo.NewStore()
	store.SetPersister(failingPersister{})
	published := 0
	tool := &TodoWriteTool{Store: store, OnWrite: func() { published++ }}

	_, err := tool.Execute(context.Background(), `{"todos":[{"content":"task 1","status":"pending"}]}`)
	if err == nil {
		t.Fatal("expected a persistence error, got success")
	}
	if !strings.Contains(err.Error(), "no space left on device") {
		t.Errorf("error lost the persister's cause: %v", err)
	}
	if !strings.Contains(err.Error(), "resumed session") {
		t.Errorf("error does not warn about the resume divergence: %v", err)
	}
	if todos := store.List(); len(todos) != 1 || todos[0].Content != "task 1" {
		t.Errorf("List() = %+v, want the in-memory list updated despite the failed save", todos)
	}
	// The view must be republished even on the failed save: the memory-first
	// contract is only real if the pane renders the fresh list (Robin r2).
	if published != 1 {
		t.Errorf("OnWrite called %d times, want 1 — the pane is left stale by a failed save", published)
	}
}

// TestNewLeafTool_TodoWriteNotALeaf pins yaah-dax8 AC5 from the leaf side:
// todowrite is host-session state — session-scoped persistence, a store
// shared with the view — so it has no leaf factory and a sub-agent lane
// that names it gets nothing rather than a private list.
func TestNewLeafTool_TodoWriteNotALeaf(t *testing.T) {
	if got := NewLeafTool("todowrite"); got != nil {
		t.Fatalf("NewLeafTool(todowrite) = %T, want nil", got)
	}
}
