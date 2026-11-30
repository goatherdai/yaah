package workflow

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
)

type fact struct {
	path      string
	state     string
	attempt   int
	reason    string
	runStatus string
}

func runWith(facts ...fact) *Run {
	r := New()
	for _, f := range facts {
		r.Apply(f.path, f.state, f.attempt, f.reason, f.runStatus)
	}
	return r
}

// TestFormat_States pins the glyph each node state renders, plus the attempt
// badge (only on retries) and the reason decoration on terminal causes.
func TestFormat_States(t *testing.T) {
	th := colors.NewDarkTheme()
	cases := []struct {
		name       string
		f          fact
		want       string
		notContain string
	}{
		{"queued pending glyph", fact{path: "steps.a", state: "queued"}, "…", ""},
		{"running first attempt", fact{path: "steps.a", state: "running", attempt: 1}, spinnerFrames[0], "(attempt"},
		{"running retry shows badge", fact{path: "steps.a", state: "running", attempt: 2}, "(attempt 2)", ""},
		{"succeeded check", fact{path: "steps.a", state: "succeeded"}, "✓", ""},
		{"failed cross and reason", fact{path: "steps.a", state: "failed", reason: "boom"}, "✗", ""},
		{"skipped dim glyph", fact{path: "steps.a", state: "skipped", reason: "no inputs"}, "⊘", ""},
		{"cancelled dim glyph", fact{path: "steps.a", state: "cancelled"}, "⊘", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := runWith(fact{state: "started"}, tc.f).Format(&th)
			if !strings.Contains(out, tc.want) {
				t.Errorf("Format missing %q; got %q", tc.want, out)
			}
			if !strings.Contains(out, tc.f.path) {
				t.Errorf("Format missing node path %q; got %q", tc.f.path, out)
			}
			if tc.f.reason != "" && !strings.Contains(out, tc.f.reason) {
				t.Errorf("Format missing reason %q; got %q", tc.f.reason, out)
			}
			if tc.notContain != "" && strings.Contains(out, tc.notContain) {
				t.Errorf("Format must not contain %q on a first attempt; got %q", tc.notContain, out)
			}
		})
	}
}

// TestFormat_EscapesBrackets pins that a bracket run in a node path or reason
// cannot be interpreted as a color tag by tview.
func TestFormat_EscapesBrackets(t *testing.T) {
	th := colors.NewDarkTheme()
	out := runWith(
		fact{state: "started"},
		fact{path: "[red]steps.a", state: "failed", reason: "[green]boom"},
	).Format(&th)
	if strings.Contains(out, "[red]") || strings.Contains(out, "[green]") {
		t.Fatalf("bracket runs were not escaped: %q", out)
	}
	if !strings.Contains(out, "[red[]") || !strings.Contains(out, "[green[]") {
		t.Fatalf("escaped bracket runs not present: %q", out)
	}
}

// TestApply_ResetOnStarted pins that a run-level "started" begins a fresh run:
// the previous run's rows are gone so a second run inherits none.
func TestApply_ResetOnStarted(t *testing.T) {
	r := runWith(
		fact{state: "started"},
		fact{path: "old.node", state: "succeeded"},
		fact{state: "finished"},
	)
	if got := r.LineCount(); got != 2 {
		t.Fatalf("LineCount after first run = %d, want 2 (header + node)", got)
	}
	r.Apply("", "started", 0, "", "")
	if got := r.LineCount(); got != 1 {
		t.Fatalf("LineCount after second started = %d, want 1 (header only)", got)
	}
	th := colors.NewDarkTheme()
	if out := r.Format(&th); strings.Contains(out, "old.node") {
		t.Fatalf("second run inherited the previous run's rows: %q", out)
	}
}

// TestFinished_KeepsRows pins that a terminal fact marks the run finished but
// leaves the node rows visible until the next "started".
func TestFinished_KeepsRows(t *testing.T) {
	r := runWith(
		fact{state: "started"},
		fact{path: "steps.a", state: "succeeded"},
		fact{state: "finished"},
	)
	if !r.Finished() {
		t.Fatal("run should be finished")
	}
	if r.Running() {
		t.Fatal("a finished run must not report Running")
	}
	if got := r.LineCount(); got != 2 {
		t.Fatalf("finished run dropped its rows: LineCount = %d, want 2", got)
	}
	th := colors.NewDarkTheme()
	out := r.Format(&th)
	if !strings.Contains(out, "steps.a") {
		t.Fatalf("finished run no longer shows its node: %q", out)
	}
	if !strings.Contains(out, "✓") {
		t.Fatalf("clean finish should render a check header: %q", out)
	}
}

// TestHeader_FailedRun pins that a failed run advertises the failure in the
// header, whether the cause is a failed node or a run-level verdict.
func TestHeader_FailedRun(t *testing.T) {
	th := colors.NewDarkTheme()
	nodeFailed := runWith(
		fact{state: "started"},
		fact{path: "steps.a", state: "failed", reason: "boom"},
		fact{state: "finished"},
	)
	if out := nodeFailed.Format(&th); !strings.Contains(out, "workflow failed") {
		t.Fatalf("failed node did not fail the header: %q", out)
	}
	verdict := runWith(
		fact{state: "started"},
		fact{state: "finished", reason: "budget exceeded"},
	)
	if out := verdict.Format(&th); !strings.Contains(out, "workflow failed") || !strings.Contains(out, "budget exceeded") {
		t.Fatalf("run-level verdict not rendered as a failure: %q", out)
	}
}

// TestHeader_RunLevelFailureOnly pins the defect yaah-9drc names: a run that
// fails WITHOUT any failed node — the run-level linearity guard on a proposal
// nobody disposed of, or an abort that left residue — must not render a clean
// check header. The only evidence of that failure is the finished fact's run
// status, plus the run's reason when it gives one.
func TestHeader_RunLevelFailureOnly(t *testing.T) {
	th := colors.NewDarkTheme()
	cases := []struct {
		name      string
		finished  fact
		wantLabel string
	}{
		{
			name:      "bare failed status",
			finished:  fact{state: "finished", runStatus: "failed"},
			wantLabel: "workflow failed",
		},
		{
			name: "reason names the cause",
			finished: fact{state: "finished", runStatus: "failed",
				reason: "open_proposals_at_run_end: 1 proposal(s) left without a disposition"},
			wantLabel: "open_proposals_at_run_end",
		},
		{
			name:      "cancelled run is not a clean finish",
			finished:  fact{state: "finished", runStatus: "cancelled"},
			wantLabel: "cancelled",
		},
		{
			name:      "aborted run is not a clean finish",
			finished:  fact{state: "finished", runStatus: "aborted"},
			wantLabel: "aborted",
		},
		{
			name:      "budget-exceeded run is not a clean finish",
			finished:  fact{state: "finished", runStatus: "budget_exceeded"},
			wantLabel: "budget_exceeded",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := runWith(
				fact{state: "started"},
				fact{path: "steps.work", state: "succeeded"},
				tc.finished,
			).Format(&th)
			if !strings.Contains(out, "workflow failed") {
				t.Fatalf("a run whose only failure is run-level rendered a clean header: %q", out)
			}
			if !strings.Contains(out, tc.wantLabel) {
				t.Fatalf("header missing %q; got %q", tc.wantLabel, out)
			}
		})
	}
}

// TestHeader_SucceededStatusStaysClean pins the other side of the same rule: a
// succeeded disposition is not a verdict, so an ordinary finish keeps its check
// header — including the real projection of a clean finish, which carries the
// scheduler's success reason "all nodes terminated" (driver.go
// dispositionReason). Recording that reason as a verdict would repaint every
// successful run as a failure (PR #587 review, HIGH).
func TestHeader_SucceededStatusStaysClean(t *testing.T) {
	th := colors.NewDarkTheme()
	cases := []struct {
		name     string
		finished fact
	}{
		{"status only", fact{state: "finished", runStatus: "succeeded"}},
		{"status with the success reason", fact{state: "finished", runStatus: "succeeded", reason: "all nodes terminated"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := runWith(
				fact{state: "started"},
				fact{path: "steps.a", state: "succeeded"},
				tc.finished,
			).Format(&th)
			if strings.Contains(out, "workflow failed") {
				t.Fatalf("a succeeded run rendered a failure header: %q", out)
			}
			if !strings.Contains(out, "✓ workflow finished") {
				t.Fatalf("a clean finish lost its check header: %q", out)
			}
		})
	}
}

// TestHeader_BareFailedNoDuplicateSuffix pins that the bare disposition word
// does not repeat the header label: "✗ workflow failed", not "✗ workflow
// failed: failed" (PR #587 review, LOW).
func TestHeader_BareFailedNoDuplicateSuffix(t *testing.T) {
	th := colors.NewDarkTheme()
	out := runWith(
		fact{state: "started"},
		fact{path: "steps.a", state: "succeeded"},
		fact{state: "finished", runStatus: "failed"},
	).Format(&th)
	if strings.Contains(out, "failed: failed") {
		t.Fatalf("bare failed status duplicated the label: %q", out)
	}
	if !strings.Contains(out, "✗ workflow failed") {
		t.Fatalf("bare failed status lost the failure header: %q", out)
	}
}

// TestFinished_EmptyReasonKeepsVerdict pins that a reason-less terminal fact
// cannot wipe a recorded verdict: a budget breach projects "finished: budget
// exceeded" and the engine's own run_finished carries the bare disposition with
// an empty reason, so the richer cause must survive both that fact and the
// status word that follows it (PR #577 review, MEDIUM).
func TestFinished_EmptyReasonKeepsVerdict(t *testing.T) {
	th := colors.NewDarkTheme()
	cases := []struct {
		name     string
		finished fact
	}{
		{"no status", fact{state: "finished"}},
		{"bare budget status", fact{state: "finished", runStatus: "budget_exceeded"}},
		{"bare failed status", fact{state: "finished", runStatus: "failed"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := runWith(
				fact{state: "started"},
				fact{path: "steps.a", state: "succeeded"},
				fact{state: "finished", reason: "budget exceeded"},
				tc.finished,
			).Format(&th)
			if !strings.Contains(out, "workflow failed") || !strings.Contains(out, "budget exceeded") {
				t.Fatalf("reason-less finished wiped the budget verdict: %q", out)
			}
		})
	}
}

// TestRunning pins the ticker gate: only a running node in an unfinished run
// keeps the animation alive.
func TestRunning(t *testing.T) {
	if New().Running() {
		t.Fatal("an empty run must not be Running")
	}
	queued := runWith(fact{state: "started"}, fact{path: "a", state: "queued"})
	if queued.Running() {
		t.Fatal("a queued-only run must not be Running")
	}
	running := runWith(fact{state: "started"}, fact{path: "a", state: "running", attempt: 1})
	if !running.Running() {
		t.Fatal("a running node must keep the run Running")
	}
	running.Apply("a", "succeeded", 0, "", "")
	if running.Running() {
		t.Fatal("a run whose node settled must not be Running")
	}
}

// TestAdvanceSpinner_OnlyWhileRunning pins that the spinner advances only while
// a node is running, and that it stops once the run settles.
func TestAdvanceSpinner_OnlyWhileRunning(t *testing.T) {
	th := colors.NewDarkTheme()
	r := runWith(fact{state: "started"}, fact{path: "a", state: "running", attempt: 1})
	before := r.Format(&th)
	if !r.AdvanceSpinner() {
		t.Fatal("AdvanceSpinner should report motion while a node runs")
	}
	if after := r.Format(&th); after == before {
		t.Fatalf("spinner did not advance: %q", after)
	}

	r.Apply("", "finished", 0, "", "")
	settled := r.Format(&th)
	if r.AdvanceSpinner() {
		t.Fatal("AdvanceSpinner should report no motion on a finished run")
	}
	if again := r.Format(&th); again != settled {
		t.Fatal("a finished run's rendering must not change on a tick")
	}
}

// TestFormat_UnstartedEmpty pins that an unstarted run renders nothing so the
// caller hides the pane.
func TestFormat_UnstartedEmpty(t *testing.T) {
	th := colors.NewDarkTheme()
	if out := New().Format(&th); out != "" {
		t.Fatalf("unstarted run Format = %q, want empty", out)
	}
	if got := New().LineCount(); got != 0 {
		t.Fatalf("unstarted run LineCount = %d, want 0", got)
	}
}

// TestFormat_NoColor pins that a NO_COLOR theme emits no color tags.
func TestFormat_NoColor(t *testing.T) {
	th := colors.NewDarkTheme()
	th.NoColor = true
	out := runWith(
		fact{state: "started"},
		fact{path: "steps.a", state: "running", attempt: 2},
		fact{path: "steps.b", state: "failed", reason: "boom"},
	).Format(&th)
	if strings.Contains(out, "[") {
		t.Fatalf("NO_COLOR output carried a color tag: %q", out)
	}
}
