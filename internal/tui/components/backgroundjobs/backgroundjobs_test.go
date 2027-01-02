package backgroundjobs

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/subagent"
)

func TestFormat_Empty(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Format(nil, &th)
	if out != "" {
		t.Errorf("empty blocks should return empty, got %q", out)
	}
}

func TestFormat_NoRunning(t *testing.T) {
	th := colors.NewDarkTheme()
	blocks := []*subagent.Block{
		func() *subagent.Block {
			b := subagent.New(nil, "sa-1", "developer", "task")
			b.Complete()
			return b
		}(),
	}
	out := Format(blocks, &th)
	if out != "" {
		t.Errorf("completed blocks should return empty, got %q", out)
	}
}

// TestFormat_TwoStructuredRows pins the pane's shape: one title row and one
// model/seconds row per active dispatch, never the free-form task. A
// review_panel prompt is a multi-line sealed diff; rendering it here is what
// made the pane grow beyond two rows.
func TestFormat_TwoStructuredRows(t *testing.T) {
	th := colors.NewDarkTheme()
	b := subagent.New(nil, "rt-1", "functional-reviewer", "Independent pass 1/5:\n--- a/x.go\n+++ b/x.go")
	b.SetModel("deepseek/deepseek-v4-flash")
	out := Format([]*subagent.Block{b}, &th)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d rows, want exactly 2: %q", len(lines), out)
	}
	if !strings.Contains(lines[0], b.DisplayName()) || !strings.Contains(lines[0], b.SpinnerFrame()) {
		t.Errorf("title row missing spinner/name: %q", lines[0])
	}
	if !strings.Contains(lines[1], "model: deepseek/deepseek-v4-flash") {
		t.Errorf("second row missing model: %q", lines[1])
	}
	if !strings.Contains(lines[1], "0s") {
		t.Errorf("second row missing seconds timer: %q", lines[1])
	}
	if strings.Contains(out, "Independent pass") || strings.Contains(out, "a/x.go") {
		t.Errorf("task leaked into the pane: %q", out)
	}
}

func TestFormat_ModelPlaceholderUntilResolved(t *testing.T) {
	th := colors.NewDarkTheme()
	b := subagent.New(nil, "rt-1", "functional-reviewer", "pass")
	out := Format([]*subagent.Block{b}, &th)
	if !strings.Contains(out, "model: "+modelPlaceholder) {
		t.Errorf("unresolved model should show a placeholder, got %q", out)
	}
	b.SetModel("gpt-5")
	out = Format([]*subagent.Block{b}, &th)
	if !strings.Contains(out, "model: gpt-5") {
		t.Errorf("late model update not rendered: %q", out)
	}
}

func TestFormat_ModelCannotAddARow(t *testing.T) {
	th := colors.NewDarkTheme()
	b := subagent.New(nil, "rt-1", "functional-reviewer", "pass")
	b.SetModel("odd\nmodel")
	out := Format([]*subagent.Block{b}, &th)
	if strings.Count(out, "\n") != 2 {
		t.Fatalf("a model with a newline added a row: %q", out)
	}
	if strings.Contains(out, "odd\nmodel") {
		t.Errorf("model newline was not flattened: %q", out)
	}
}

func TestFormat_MultipleRunning(t *testing.T) {
	th := colors.NewDarkTheme()
	b1 := subagent.New(nil, "sa-1", "developer", "fix bug A")
	b2 := subagent.New(nil, "sa-2", "tester", "test feature")
	b1.SetModel("model-a")
	b2.SetModel("model-b")
	out := Format([]*subagent.Block{b1, b2}, &th)
	if strings.Count(out, "\n") != 4 {
		t.Fatalf("two agents should render four rows, got %q", out)
	}
	if !strings.Contains(out, "model: model-a") || !strings.Contains(out, "model: model-b") {
		t.Errorf("both models should be rendered: %q", out)
	}
}

func TestFormat_MixedStates(t *testing.T) {
	th := colors.NewDarkTheme()
	b1 := subagent.New(nil, "sa-1", "developer", "running task")
	b2 := subagent.New(nil, "sa-2", "tester", "done task")
	b2.Complete()
	b3 := subagent.New(nil, "sa-3", "checker", "error task")
	b3.Fail()
	out := Format([]*subagent.Block{b1, b2, b3}, &th)
	if !strings.Contains(out, b1.DisplayName()) {
		t.Error("should contain the running agent")
	}
	if strings.Count(out, "\n") != 2 {
		t.Errorf("terminal agents should not render rows: %q", out)
	}
}

func TestFormat_ContainsDisplayName(t *testing.T) {
	th := colors.NewDarkTheme()
	b := subagent.New(nil, "sa-1", "developer", "fix bug")
	out := Format([]*subagent.Block{b}, &th)
	name := b.DisplayName()
	if !strings.Contains(out, name) {
		t.Errorf("should contain DisplayName %q, got %q", name, out)
	}
}

func TestFormat_AdvancesWithSpinner(t *testing.T) {
	th := colors.NewDarkTheme()
	b := subagent.New(nil, "sa-1", "developer", "fix bug")
	first := Format([]*subagent.Block{b}, &th)
	b.AdvanceSpinner()
	second := Format([]*subagent.Block{b}, &th)
	if first == second {
		t.Errorf("pane output did not change after advancing the spinner: %q", first)
	}
}

// TestFormat_WorldLabel pins the per-dispatch world on the title row: the label
// the start event carries ("worktree", a degraded form) renders beside the role.
func TestFormat_WorldLabel(t *testing.T) {
	th := colors.NewDarkTheme()
	b := subagent.New(nil, "sa-1", "developer", "fix the bug")
	b.SetWorld("worktree")
	out := Format([]*subagent.Block{b}, &th)
	if !strings.Contains(out, "worktree") {
		t.Fatalf("world label not rendered: %q", out)
	}
}
