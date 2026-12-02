// Package todo renders the TODO list in the infopane right side panel.
//
// Updated on CtrlTodos events from the agent loop.
package todo

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/todo"
	"github.com/rivo/tview"
)

// Format returns a tview-tagged string for a single todo item.
func Format(item todo.Item) string {
	check := "\u2610" // ☐
	switch item.Status {
	case "completed":
		check = "\u2705" // ✅
	case "in_progress":
		check = "\U0001F504" // 🔄
	case "pending":
		check = "\u23F3" // ⏳
	case "cancelled":
		check = "\u274C" // ❌
	}
	priority := ""
	switch item.Priority {
	case "high":
		priority = "\U0001F534 " // 🔴
	case "medium":
		priority = "\U0001F7E1 " // 🟡
	case "low":
		priority = "\U0001F7E2 " // 🟢
	}

	return fmt.Sprintf("  %s  %s%s", check, priority, item.Content)
}

// FormatList returns a formatted tview string for a list of todo items.
func FormatList(items []todo.Item) string {
	if len(items) == 0 {
		return "[dim]  No tasks.[-]"
	}
	var b strings.Builder
	for _, item := range items {
		b.WriteString(Format(item))
		b.WriteString("\n")
	}
	return b.String()
}

// Build creates a bordered TextView for the todo list. The pane is built
// empty at startup (view.go) and repainted from FormatList by
// renderTodoPane; this is widget construction, not the render path.
func Build(items []todo.Item, borderColor string) *tview.TextView {
	tv := tview.NewTextView().
		SetTextAlign(tview.AlignLeft).
		SetDynamicColors(true).
		SetWordWrap(true)
	tv.SetBorder(true)
	tv.SetTitle(" Tasks ")
	if borderColor != "" {
		tv.SetBorderColor(tcell.GetColor(borderColor))
		tv.SetTitleColor(tcell.GetColor(borderColor))
	}

	tv.SetText(FormatList(items))
	return tv
}
