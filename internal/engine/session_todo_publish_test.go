package engine

import (
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/todo"
	"github.com/goatherdai/yaah/internal/tools"
)

// nextTodos drains the channel until a Todos message arrives; usage is
// published on attach too, so it skips the noise with a deadline.
func nextTodos(t *testing.T, ch chan control.Msg) *control.Todos {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case msg := <-ch:
			if tl, ok := msg.(*control.Todos); ok {
				return tl
			}
		default:
			time.Sleep(time.Millisecond)
		}
	}
	t.Fatal("no control.Todos arrived")
	return nil
}

// session_todo_publish_test.go — the publish-on-attach half of the
// session-scoped todo persistence (yaah-dax8 AC2): a view that attaches a
// control channel sees the stored list on the first frame, before any
// todowrite call, so a resumed session restores its pane instead of waiting
// for the next write.

// TestSetCtrlChPublishesStoredTodos pins the attach publish: SetCtrlCh
// emits one control.Todos carrying the store's current items, and keeps
// the OnWrite hook so later writes still push updates.
func TestSetCtrlChPublishesStoredTodos(t *testing.T) {
	reg := tools.NewRegistry()
	store := todo.NewStore()
	store.Replace([]todo.Item{
		{ID: "td-1", Content: "restored from the session", Status: "pending"},
		{ID: "td-2", Content: "already done", Status: "completed"},
	})
	reg.Register(&tools.TodoWriteTool{Store: store})

	s := &AgentSession{toolReg: reg}
	ch := make(chan control.Msg, 4)
	s.SetCtrlCh(ch)

	tl := nextTodos(t, ch)
	if len(tl.Items) != 2 {
		t.Fatalf("attached publish carried %d items, want the stored 2", len(tl.Items))
	}
	if tl.Items[0].ID != "td-1" || tl.Items[0].Status != "pending" {
		t.Fatalf("attached publish item 0 = %+v, want td-1 pending", tl.Items[0])
	}

	// OnWrite is live: a write through the tool pushes an update with the
	// written items.
	tt := s.toolReg.Get("todowrite")
	if tt == nil {
		t.Fatal("todowrite missing from the registry after attach")
	}
	ttp := tt.(*tools.TodoWriteTool)
	store.Replace([]todo.Item{{ID: "td-3", Content: "written after attach", Status: "in_progress"}})
	ttp.OnWrite()
	tl2 := nextTodos(t, ch)
	if len(tl2.Items) != 1 || tl2.Items[0].ID != "td-3" {
		t.Fatalf("OnWrite update = %+v, want the written td-3", tl2.Items)
	}
}

// TestSetCtrlChWithoutTodoToolStaysQuiet pins the nil-guard: a registry
// without a todowrite tool (hand-built sessions, isolated lanes) attaches
// without publishing anything.
func TestSetCtrlChWithoutTodoToolStaysQuiet(t *testing.T) {
	s := &AgentSession{toolReg: tools.NewRegistry()}
	ch := make(chan control.Msg, 4)
	s.SetCtrlCh(ch)

	// publishUsageLocked emits usage, so drain anything that is not Todos
	// and require that no Todos arrived.
	for {
		select {
		case msg := <-ch:
			if _, ok := msg.(*control.Todos); ok {
				t.Fatal("SetCtrlCh published Todos without a todowrite tool")
			}
			continue
		default:
			return
		}
	}
}
