package tui

import (
	"testing"

	"github.com/goatherdai/yaah/internal/todo"
)

// TestActivitySeamSpacer pins the blank row between the body (conversation
// + right column) and the activity line: when the conversation fills the
// viewport its leading edge must never sit flush against the activity
// line, and the scrollbar — whose geometry derives from the pane's rect —
// ends with the pane, above the seam. The conversation's bottom edge stays
// aligned with the whole right column's (the info pane at full height).
func TestActivitySeamSpacer(t *testing.T) {
	cases := []struct {
		name  string
		todos int
	}{
		{"info only", 0},
		{"tasks shown", 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ui := New("test")
			for i := 0; i < tc.todos; i++ {
				ui.todoItems = append(ui.todoItems, todo.Item{
					ID:      string(rune('a' + i)),
					Content: "task",
					Status:  "pending",
				})
			}
			ui.renderTodoPane()
			sim := newPaneSim(t, 120, 30)
			ui.Root.SetRect(0, 0, 120, 30)
			ui.Root.Draw(sim)

			_, py, _, ph := ui.pane.GetRect()
			_, ay, _, _ := ui.activityLine.GetRect()
			if gap := ay - (py + ph); gap != 1 {
				t.Errorf("conversation bottom row %d must have exactly one spacer row before activity line at row %d (gap %d)", py+ph-1, ay, gap)
			}

			// The conversation ends where the whole right column does.
			_, ry, _, rh := ui.rightPane.GetRect()
			if py+ph != ry+rh {
				t.Errorf("conversation bottom %d != right column bottom %d", py+ph, ry+rh)
			}

			// The scrollbar track spans exactly the pane's inner rows and
			// stops above the activity seam.
			g, ok := ui.pane.ScrollbarGeom()
			if !ok {
				t.Fatal("no scrollbar geometry for a non-degenerate pane")
			}
			_, iy, _, ih := ui.pane.GetInnerRect()
			if g.Y != iy || g.H != ih {
				t.Errorf("scrollbar track rows %d..%d != pane inner rows %d..%d", g.Y, g.Y+g.H-1, iy, iy+ih-1)
			}
			if g.Y+g.H > ay {
				t.Errorf("scrollbar track ends at %d, past the activity line at %d", g.Y+g.H, ay)
			}
		})
	}
}
