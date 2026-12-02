package tui

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/todo"
)

// todo_notice_test.go — the run-end todo reconciliation (yaah-dax8): the
// conversation says when a run ends with open items, and the pane collapses
// once every item is terminal instead of staying open as dead state.

// TestDoneEventOpenTodoNotice pins the view half of the run-end
// reconciliation: a run that ends with non-terminal items appends one dim
// in-band line saying how many remain open; a run that ends with none
// appends nothing further. One app for both phases — a second New() would
// race the first app's drain goroutine inside tview's rune-width cache.
func TestDoneEventOpenTodoNotice(t *testing.T) {
	ui := newQueuedApp(t)

	countNotices := func() int {
		n := 0
		for _, line := range plainTextLines(ui) {
			if strings.Contains(line, "remain open") {
				n++
			}
		}
		return n
	}

	onUI(t, ui, func() {
		ui.todoItems = []todo.Item{
			{ID: "td-1", Content: "done", Status: "completed"},
			{ID: "td-2", Content: "left open", Status: "in_progress"},
		}
	})
	ui.HandleEvent(&agent.DoneEvent{Response: "done", ContextWindow: 8000})
	waitForUI(t, ui, func() bool { return countNotices() == 1 },
		"a run ending with open todos did not append the notice")

	// A run that ends with nothing open says nothing more.
	onUI(t, ui, func() {
		ui.todoItems = []todo.Item{{ID: "td-1", Content: "done", Status: "completed"}}
	})
	ui.HandleEvent(&agent.DoneEvent{Response: "done", ContextWindow: 8000})
	waitForUI(t, ui, func() bool { return countNotices() == 1 },
		"an all-terminal list appended another notice")
}

// TestRenderTodoPaneCollapsesWhenTerminal pins the pane rule: an empty or
// all-terminal list collapses to zero rows; an open list is sized to its
// items (yaah-dax8 AC4). Flex does not expose item sizes, so the pane's
// assigned height is read from its rect after drawing the real right pane
// on a simulation screen.
func TestRenderTodoPaneCollapsesWhenTerminal(t *testing.T) {
	ui := New("test")
	sim := newPaneSim(t, 80, 30)
	paneRows := func() int {
		ui.rightPane.SetRect(0, 0, 80, 30)
		ui.rightPane.Draw(sim)
		_, _, _, height := ui.TodoPane.GetRect()
		return height
	}

	// Empty: collapsed.
	ui.todoItems = nil
	ui.renderTodoPane()
	if got := paneRows(); got != 0 {
		t.Fatalf("empty list pane rows = %d, want 0", got)
	}

	// All terminal: collapsed — an all-done list is dead state, not work.
	ui.todoItems = []todo.Item{
		{ID: "td-1", Content: "done", Status: "completed"},
		{ID: "td-2", Content: "dropped", Status: "cancelled"},
	}
	ui.renderTodoPane()
	if got := paneRows(); got != 0 {
		t.Fatalf("all-terminal list pane rows = %d, want 0", got)
	}

	// Open work: sized to the items.
	ui.todoItems = []todo.Item{
		{ID: "td-1", Content: "done", Status: "completed"},
		{ID: "td-2", Content: "open", Status: "in_progress"},
	}
	ui.renderTodoPane()
	if got := paneRows(); got != 4 {
		t.Fatalf("open list pane rows = %d, want 4 (items + border)", got)
	}
}

// TestOpenTodoCountAllTerminal helpers pin the classification both notice
// surfaces share: pending and in_progress are open, completed and
// cancelled are not.
func TestOpenTodoCountAllTerminal(t *testing.T) {
	items := []todo.Item{
		{ID: "td-1", Status: "completed"},
		{ID: "td-2", Status: "cancelled"},
		{ID: "td-3", Status: "pending"},
		{ID: "td-4", Status: "in_progress"},
	}
	if got := openTodoCount(items); got != 2 {
		t.Fatalf("openTodoCount() = %d, want 2", got)
	}
	if allTodosTerminal(items) {
		t.Fatal("allTodosTerminal() = true with open items")
	}
	if !allTodosTerminal([]todo.Item{{Status: "completed"}, {Status: "cancelled"}}) {
		t.Fatal("allTodosTerminal() = false on an all-terminal list")
	}
	if !allTodosTerminal(nil) {
		t.Fatal("allTodosTerminal() = false on an empty list")
	}
}
