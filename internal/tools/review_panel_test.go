package tools

import (
	"context"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/goatherdai/yaah/internal/jobs"
)

// fakeReviewRunner records every dispatch and answers by role: the five
// aspect reviewers get a fixed reviewer report; the meta-reviewer gets
// whatever the test scripted.
type fakeReviewRunner struct {
	mu      sync.Mutex
	prompts []string
	roles   []string
	meta    string
	passErr error // returned by an aspect-reviewer dispatch
	metaErr error // returned by the meta-reviewer dispatch
}

func (f *fakeReviewRunner) run(_ context.Context, prompt string, params jobs.SubAgentParams) (string, error) {
	// The five reviewer dispatches run concurrently; without this lock the
	// recorded slices race (Robin r1 on #684).
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts = append(f.prompts, prompt)
	f.roles = append(f.roles, params.Role)
	if params.Role == "meta-reviewer" {
		if f.metaErr != nil {
			return "", f.metaErr
		}
		return f.meta, nil
	}
	if f.passErr != nil {
		return "", f.passErr
	}
	return "## Review\n\nthe pass report\n\n```json\n{\"verdict\":\"pass\",\"findings\":[]}\n```\n", nil
}

func reviewerPayload(verdict string, findings string) string {
	return "## Review\n\nprose with braces {}\n\n```json\n" +
		`{"verdict":"` + verdict + `","findings":` + findings + `}` + "\n```\n"
}

func newReviewPanelTool(t *testing.T, runner jobs.TaskRunner, diffErr error) *ReviewPanelTool {
	t.Helper()
	calls := 0
	return &ReviewPanelTool{
		Runner: runner,
		Diff: func(id string) (string, []string, error) {
			calls++
			if diffErr != nil {
				return "", nil, diffErr
			}
			if id != "proposal-1" {
				t.Errorf("Diff called with id %q, want proposal-1", id)
			}
			return "--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-old\n+new", nil, nil
		},
	}
}

func argsJSON(id string) string { return `{"proposal_id":"` + id + `"}` }

func TestReviewPanelTool_PassPath(t *testing.T) {
	runner := &fakeReviewRunner{meta: reviewerPayload("pass", "[]")}
	tool := newReviewPanelTool(t, runner.run, nil)
	out, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "PASS") {
		t.Errorf("result = %q, want PASS", out)
	}
	// Six dispatches: five passes + one fold, all report-lane roles.
	// The five passes run concurrently, so completion order is not
	// deterministic; compare as a multiset (the meta-reviewer is strictly
	// last because it folds the other five).
	wantRoles := []string{
		"functional-reviewer", "maintainability-reviewer", "interface-impact-reviewer",
		"functional-reviewer", "maintainability-reviewer",
	}
	gotReviewers := append([]string(nil), runner.roles[:5]...)
	sort.Strings(gotReviewers)
	wantReviewers := append([]string(nil), wantRoles...)
	sort.Strings(wantReviewers)
	if strings.Join(gotReviewers, ",") != strings.Join(wantReviewers, ",") {
		t.Errorf("reviewer roles = %v, want %v", gotReviewers, wantReviewers)
	}
	if runner.roles[5] != "meta-reviewer" {
		t.Errorf("last dispatch role = %q, want meta-reviewer", runner.roles[5])
	}
	// The reviewers saw the sealed diff; the meta saw the five reports.
	if !strings.Contains(runner.prompts[0], "SEALED PROPOSAL DIFF (proposal-1)") {
		t.Errorf("reviewer prompt missing the sealed diff:\n%s", runner.prompts[0])
	}
	if !strings.Contains(runner.prompts[5], "PASS 5") {
		t.Errorf("meta prompt missing the five passes:\n%s", runner.prompts[5])
	}
}

func TestReviewPanelTool_BlockingFindingFails(t *testing.T) {
	findings := `[{"path":"x.go:1","severity":"error","note":"broken","sources":2}]`
	runner := &fakeReviewRunner{meta: reviewerPayload("fail", findings)}
	tool := newReviewPanelTool(t, runner.run, nil)
	out, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "FAIL") || !strings.Contains(out, "blocking rule") {
		t.Errorf("result = %q, want FAIL with the blocking rule reason", out)
	}
	if !strings.Contains(out, "[error ×2] x.go:1") {
		t.Errorf("result does not render the finding: %q", out)
	}
}

func TestReviewPanelTool_UnreadableMetaFailsClosed(t *testing.T) {
	runner := &fakeReviewRunner{meta: "the meta-reviewer could not format its findings."}
	tool := newReviewPanelTool(t, runner.run, nil)
	out, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "FAIL") || !strings.Contains(out, "unreadable") {
		t.Errorf("result = %q, want fail-closed FAIL", out)
	}
}

func TestReviewPanelTool_MissingFindingsFailsClosed(t *testing.T) {
	runner := &fakeReviewRunner{meta: reviewerPayload("pass", "")}
	// reviewerPayload with "" findings yields `{"verdict":"pass","findings":}` —
	// an undecodable payload, exercising the same fail-closed path.
	tool := newReviewPanelTool(t, runner.run, nil)
	out, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "FAIL") {
		t.Errorf("result = %q, want FAIL for a malformed meta payload", out)
	}
}

func TestReviewPanelTool_OversizedDiffRefuses(t *testing.T) {
	calls := 0
	tool := &ReviewPanelTool{
		Runner: fakeReviewRunnerRun(func(context.Context, string, jobs.SubAgentParams) (string, error) {
			calls++
			return "", nil
		}),
		Diff: func(id string) (string, []string, error) {
			return strings.Repeat("x", 1<<20+1), nil, nil
		},
	}
	_, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err == nil || !strings.Contains(err.Error(), "prompt budget") {
		t.Fatalf("err = %v, want a prompt-budget refusal", err)
	}
	if calls != 0 {
		t.Errorf("dispatched %d sub-agents on an oversized diff, want 0", calls)
	}
}

func fakeReviewRunnerRun(f func(context.Context, string, jobs.SubAgentParams) (string, error)) jobs.TaskRunner {
	return f
}

func TestReviewPanelTool_PassErrorSurfaces(t *testing.T) {
	findings := `[{"path":"x.go:1","severity":"error","note":"broken","sources":2}]`
	runner := &fakeReviewRunner{
		meta:    reviewerPayload("pass", findings),
		passErr: context.DeadlineExceeded,
	}
	tool := newReviewPanelTool(t, runner.run, nil)
	out, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err == nil || !strings.Contains(err.Error(), "a pass failed") {
		t.Fatalf("err = %v, want a wrapped pass failure", err)
	}
	if out != "" {
		t.Errorf("out = %q, want no partial verdict on a pass error", out)
	}
}

func TestReviewPanelTool_MetaErrorSurfaces(t *testing.T) {
	runner := &fakeReviewRunner{metaErr: context.DeadlineExceeded}
	tool := newReviewPanelTool(t, runner.run, nil)
	out, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err == nil || !strings.Contains(err.Error(), "meta-reviewer failed") {
		t.Fatalf("err = %v, want a wrapped meta failure", err)
	}
	if out != "" {
		t.Errorf("out = %q, want no partial verdict on a meta error", out)
	}
}

func TestReviewPanelTool_DiffErrorSurfaces(t *testing.T) {
	runner := &fakeReviewRunner{}
	tool := newReviewPanelTool(t, runner.run, context.DeadlineExceeded)
	_, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err == nil || !strings.Contains(err.Error(), "review_panel:") {
		t.Errorf("err = %v, want a wrapped review error", err)
	}
	if len(runner.prompts) != 0 {
		t.Errorf("dispatched %d sub-agents on a diff error, want 0", len(runner.prompts))
	}
}
