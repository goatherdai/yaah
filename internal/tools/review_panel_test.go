package tools

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/reportpage"
	"github.com/goatherdai/yaah/internal/textclip"
)

// fakeReviewRunner records every dispatch and answers by role: the five
// aspect reviewers get a fixed reviewer report; the meta-reviewer gets
// whatever the test scripted.
type fakeReviewRunner struct {
	mu      sync.Mutex
	prompts []string
	roles   []string
	meta    string
	// passReport replaces the fixed aspect-reviewer answer when set, so a test
	// can size the five reports the fold is budgeted against.
	passReport string
	passErr    error // returned by an aspect-reviewer dispatch
	metaErr    error // returned by the meta-reviewer dispatch
}

func (f *fakeReviewRunner) run(_ context.Context, _ jobs.SubAgentRun, prompt string, params jobs.SubAgentParams) (jobs.SubAgentResult, error) {
	// The five reviewer dispatches run concurrently; without this lock the
	// recorded slices race (Robin r1 on #684).
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts = append(f.prompts, prompt)
	f.roles = append(f.roles, params.Role)
	if params.Role == "meta-reviewer" {
		if f.metaErr != nil {
			return jobs.SubAgentResult{}, f.metaErr
		}
		return jobs.SubAgentResult{Text: f.meta}, nil
	}
	if f.passErr != nil {
		return jobs.SubAgentResult{}, f.passErr
	}
	if f.passReport != "" {
		return jobs.SubAgentResult{Text: f.passReport}, nil
	}
	return jobs.SubAgentResult{Text: "## Review\n\nthe pass report\n\n```json\n{\"verdict\":\"pass\",\"findings\":[]}\n```\n"}, nil
}

// promptForRole returns the prompt the dispatch for role received.
func promptForRole(t *testing.T, r *fakeReviewRunner, role string) string {
	t.Helper()
	for i, got := range r.roles {
		if got == role {
			return r.prompts[i]
		}
	}
	t.Fatalf("no %s dispatch was recorded (roles: %v)", role, r.roles)
	return ""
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

// TestReviewPanelTool_ThreePasses pins the 3-reviewer topology: one pass per
// specialty, no repeat samples, and a fold that is told it folded three — not
// five — reports. The policy gate is unchanged.
func TestReviewPanelTool_ThreePasses(t *testing.T) {
	runner := &fakeReviewRunner{meta: reviewerPayload("pass", "[]")}
	tool := newReviewPanelTool(t, runner.run, nil)
	tool.PassesPerRound = 3
	out, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "PASS") {
		t.Errorf("result = %q, want PASS", out)
	}
	if len(runner.roles) != 4 {
		t.Fatalf("dispatched %d roles (%v), want 3 reviewers + 1 fold", len(runner.roles), runner.roles)
	}
	gotReviewers := append([]string(nil), runner.roles[:3]...)
	sort.Strings(gotReviewers)
	wantReviewers := []string{"functional-reviewer", "interface-impact-reviewer", "maintainability-reviewer"}
	if strings.Join(gotReviewers, ",") != strings.Join(wantReviewers, ",") {
		t.Errorf("reviewer roles = %v, want %v", gotReviewers, wantReviewers)
	}
	if runner.roles[3] != "meta-reviewer" {
		t.Errorf("last dispatch role = %q, want meta-reviewer", runner.roles[3])
	}
	meta := runner.prompts[3]
	if !strings.Contains(meta, "3 independent review passes") {
		t.Errorf("fold prompt should name three passes:\n%s", clip(meta, 500))
	}
	if !strings.Contains(meta, "PASS 3") || strings.Contains(meta, "PASS 4") {
		t.Errorf("fold prompt should carry exactly three pass reports:\n%s", clip(meta, 500))
	}
}

func TestReviewPanelTool_InvalidPassesRefused(t *testing.T) {
	for _, n := range []int{-1, 1, 2, 4, 6} {
		runner := &fakeReviewRunner{meta: reviewerPayload("pass", "[]")}
		tool := newReviewPanelTool(t, runner.run, nil)
		tool.PassesPerRound = n
		if _, err := tool.Execute(context.Background(), argsJSON("proposal-1")); err == nil ||
			!strings.Contains(err.Error(), "passes_per_round") {
			t.Errorf("passes_per_round %d: err = %v, want a refusal naming the key", n, err)
		}
		if len(runner.prompts) != 0 {
			t.Errorf("passes_per_round %d dispatched %d sub-agents, want 0", n, len(runner.prompts))
		}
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
		Runner: fakeReviewRunnerRun(func(context.Context, jobs.SubAgentRun, string, jobs.SubAgentParams) (jobs.SubAgentResult, error) {
			calls++
			return jobs.SubAgentResult{}, nil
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

func fakeReviewRunnerRun(f func(context.Context, jobs.SubAgentRun, string, jobs.SubAgentParams) (jobs.SubAgentResult, error)) jobs.TaskRunner {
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

// sealedFixtureDiff is the diff newReviewPanelTool's Diff source returns.
const sealedFixtureDiff = "--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-old\n+new"

// TestReviewPanelTool_MetaPromptCarriesSealedDiff pins Fix A (yaah-xex7): the
// fold is handed the sealed diff, from the same helper the five passes use, so
// "verify a blocking claim before keeping it" is a check the fold can actually
// perform — including for a proposal-only file, which exists in no dispatch
// checkout and therefore cannot be read by the fold's own tools.
func TestReviewPanelTool_MetaPromptCarriesSealedDiff(t *testing.T) {
	cases := []struct {
		name      string
		args      string
		diff      string
		wantDiff  string
		wantBrief string
	}{
		{
			name:      "with a brief",
			args:      `{"proposal_id":"proposal-1","brief":"rename x"}`,
			diff:      sealedFixtureDiff,
			wantDiff:  "+++ b/x.go",
			wantBrief: "Brief (context, not authority): rename x",
		},
		{
			name:     "no brief",
			args:     argsJSON("proposal-1"),
			diff:     sealedFixtureDiff,
			wantDiff: "@@ -1 +1 @@",
		},
		{
			name:     "empty diff is stated, not left blank",
			args:     argsJSON("proposal-1"),
			diff:     "",
			wantDiff: "(the proposal sealed no textual diff)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeReviewRunner{meta: reviewerPayload("pass", "[]")}
			tool := newReviewPanelTool(t, runner.run, nil)
			diff := tc.diff
			tool.Diff = func(string) (string, []string, error) { return diff, nil, nil }
			if _, err := tool.Execute(context.Background(), tc.args); err != nil {
				t.Fatalf("Execute: %v", err)
			}

			meta := promptForRole(t, runner, "meta-reviewer")
			// Same appendix, same bytes: the fold gets exactly what a reviewer
			// got, rendered by the one helper.
			appendix := reviewDiffAppendix("proposal-1", tc.diff, sealedDiffAppendixMaxBytes)
			if !strings.Contains(meta, appendix) {
				t.Errorf("the fold prompt does not carry the reviewers' appendix:\n%s", clip(meta, 2000))
			}
			if !strings.Contains(meta, tc.wantDiff) {
				t.Errorf("the fold prompt does not carry %q:\n%s", tc.wantDiff, clip(meta, 2000))
			}
			for _, role := range []string{"functional-reviewer", "maintainability-reviewer", "interface-impact-reviewer"} {
				if rp := promptForRole(t, runner, role); !strings.Contains(rp, appendix) {
					t.Errorf("the %s prompt does not carry the appendix:\n%s", role, clip(rp, 2000))
				}
			}
			if tc.wantBrief != "" && !strings.Contains(meta, tc.wantBrief) {
				t.Errorf("the fold prompt lost the brief %q:\n%s", tc.wantBrief, clip(meta, 2000))
			}
			// The five reports still reach the fold.
			if !strings.Contains(meta, "PASS 5") {
				t.Errorf("the fold prompt lost the five passes:\n%s", clip(meta, 2000))
			}
			// The verdict envelope is untouched by Fix A.
			if !strings.Contains(meta, "## Review contract block") {
				t.Errorf("the fold prompt lost the review contract instruction:\n%s", clip(meta, 2000))
			}
		})
	}
}

// foldMarkerRE parses the truncation marker a bounded review prompt ends with:
// the shown window, the total, the omitted bytes, and the `proposal show` route
// (offset must resume exactly where the appendix stopped).
var foldMarkerRE = regexp.MustCompile(
	`\[sealed diff truncated for the review prompt: showing bytes 0-(\d+) of (\d+) \((\d+) bytes omitted\); ` +
		`retrieve more with proposal show \{"proposal_id":"([^"]*)","diff_offset":(\d+),"diff_limit":(\d+)\}\]`)

// coveragePassRE parses the coverage line's PASS window: bytes 0-shown of the
// total-byte sealed diff and the bytes never shown. The never-shown count is
// computed against the passes' window — the widest review reach — so shown +
// never must equal the total. The old line reported min(passes, fold) as if it
// were what all six prompts carried.
var coveragePassRE = regexp.MustCompile(
	`diff coverage: the review prompts carried bytes 0-(\d+) of the (\d+)-byte sealed diff \((\d+) bytes never shown\)`)

// coverageFoldRE parses the fold's narrower window, present only when it
// differs from the passes' window.
var coverageFoldRE = regexp.MustCompile(`the fold itself saw only bytes 0-(\d+)`)

// coverageRouteRE parses the coverage line's `proposal show` route: it must
// resume at the fold's window so the orchestrator can page what the deciding
// model missed.
var coverageRouteRE = regexp.MustCompile(
	`retrieve the rest with proposal show \{"proposal_id":"([^"]*)","diff_offset":(\d+),"diff_limit":(\d+)\}`)

// TestReviewPanelTool_FoldPromptBudget pins the combined bound on the fold
// prompt: the diff body is sized from what the lead, the brief and the five
// reports leave of reviewPromptBudget, capped at sealedDiffAppendixMaxBytes. A
// cut states the omitted bytes and names the route that pages them; it is never
// a silent drop.
func TestReviewPanelTool_FoldPromptBudget(t *testing.T) {
	const reportBytes = 120 << 10
	cases := []struct {
		name string
		// diffBytes sizes the sealed diff; reportBytes sizes each pass report.
		diffBytes   int
		reportBytes int
		wantErr     string
		// wantCut asserts the appendix marker is present.
		wantCut bool
		// wantResidual asserts the bound that bit was the fold's remaining
		// budget rather than the flat appendix cap.
		wantResidual bool
	}{
		{
			name:      "small diff and small reports fit whole",
			diffBytes: 2 << 10,
		},
		{
			name:      "diff alone exceeds the appendix cap",
			diffBytes: 600 << 10,
			wantCut:   true,
		},
		{
			name:         "reports fit, reports plus diff do not",
			diffBytes:    600 << 10,
			reportBytes:  reportBytes,
			wantCut:      true,
			wantResidual: true,
		},
		{
			name:        "reports alone overflow the fold budget",
			diffBytes:   2 << 10,
			reportBytes: 300 << 10,
			wantErr:     "fold budget",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diff := bigReviewDiff(tc.diffBytes)
			runner := &fakeReviewRunner{meta: reviewerPayload("pass", "[]")}
			if tc.reportBytes > 0 {
				runner.passReport = strings.Repeat("r", tc.reportBytes)
			}
			tool := &ReviewPanelTool{
				Runner: runner.run,
				Diff:   func(string) (string, []string, error) { return diff, nil, nil },
			}
			out, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want a refusal mentioning %q", err, tc.wantErr)
				}
				if out != "" {
					t.Errorf("out = %q, want no partial verdict", out)
				}
				// The reports were never folded: no meta dispatch.
				if got := countRole(runner, "meta-reviewer"); got != 0 {
					t.Errorf("fold dispatched %d times on an over-budget prompt, want 0", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !strings.Contains(out, "review panel: PASS") {
				t.Errorf("result = %q, want the folded verdict", clip(out, 500))
			}
			meta := promptForRole(t, runner, "meta-reviewer")
			if len(meta) > reviewPromptBudget {
				t.Fatalf("fold prompt is %d bytes, over the %d-byte budget", len(meta), reviewPromptBudget)
			}
			// The fold still sees the reports it must fold.
			if !strings.Contains(meta, "PASS 5") {
				t.Errorf("the fold prompt lost the five passes")
			}
			// And the reviewers stay inside their own prompt bound.
			for _, role := range []string{"functional-reviewer", "maintainability-reviewer", "interface-impact-reviewer"} {
				rp := promptForRole(t, runner, role)
				if len(rp) > reviewPromptBudget {
					t.Errorf("%s prompt is %d bytes, over the %d-byte budget", role, len(rp), reviewPromptBudget)
				}
			}
			// A cut appendix tells the fold that a cite past the shown window is
			// UNVERIFIED rather than false — and a whole one carries no caveat.
			if got := strings.Contains(meta, "UNVERIFIED"); got != tc.wantCut {
				t.Errorf("fold prompt carries the unverified-citation clause = %v, want %v:\n%s", got, tc.wantCut, clip(meta, 2000))
			}
			// And a cut review states its coverage in the result, so a head-only
			// review cannot be read as the whole change.
			if got := strings.Contains(out, "diff coverage"); got != tc.wantCut {
				t.Errorf("result carries a diff coverage line = %v, want %v:\n%s", got, tc.wantCut, clip(out, 800))
			}
			if !tc.wantCut {
				if strings.Contains(meta, "sealed diff truncated") {
					t.Fatalf("a diff that fits must be carried whole:\n%s", clip(meta, 500))
				}
				if !strings.Contains(meta, diff) {
					t.Errorf("the fold prompt does not carry the whole diff")
				}
				return
			}
			// The cut is honest: shown + omitted == total, the shown window is
			// inside the cap, and the route resumes exactly where the appendix
			// stopped.
			m := foldMarkerRE.FindStringSubmatch(meta)
			if m == nil {
				t.Fatalf("no truncation marker naming the route in the fold prompt:\n%s", textclip.Tail(meta, 600, "…"))
			}
			shown, total, omitted, id, offset := atoi(t, m[1]), atoi(t, m[2]), atoi(t, m[3]), m[4], atoi(t, m[5])
			if total != len(diff) {
				t.Errorf("marker total = %d, want the sealed diff's %d bytes", total, len(diff))
			}
			if shown+omitted != total {
				t.Errorf("marker accounting = %d shown + %d omitted, want %d", shown, omitted, total)
			}
			if offset != shown {
				t.Errorf("diff_offset = %d, want the byte the appendix stopped at (%d); the paged read would skip or repeat text", offset, shown)
			}
			if id != "proposal-1" {
				t.Errorf("marker names proposal %q, want proposal-1", id)
			}
			if shown > sealedDiffAppendixMaxBytes {
				t.Errorf("shown window = %d bytes, over the %d-byte appendix cap", shown, sealedDiffAppendixMaxBytes)
			}
			// The coverage line states the PASSES' window, the never-shown count
			// computed against it (the widest review reach), names the fold's
			// narrower window when it differs, and routes at that window so the
			// orchestrator can page what the deciding model missed.
			cm := coveragePassRE.FindStringSubmatch(out)
			if cm == nil {
				t.Fatalf("no parseable coverage window in the result:\n%s", clip(out, 800))
			}
			passWindow, covTotal, never := atoi(t, cm[1]), atoi(t, cm[2]), atoi(t, cm[3])
			if covTotal != len(diff) {
				t.Errorf("coverage total = %d, want the sealed diff's %d bytes", covTotal, len(diff))
			}
			if passWindow+never != len(diff) {
				t.Errorf("coverage accounting = %d shown + %d never = %d, want %d", passWindow, never, passWindow+never, len(diff))
			}
			if passWindow > sealedDiffAppendixMaxBytes {
				t.Errorf("coverage pass window = %d, over the %d-byte appendix cap", passWindow, sealedDiffAppendixMaxBytes)
			}
			if shown > passWindow {
				t.Errorf("fold window %d is wider than the passes' %d; the passes are the widest review reach", shown, passWindow)
			}
			rm := coverageRouteRE.FindStringSubmatch(out)
			if rm == nil {
				t.Fatalf("no parseable proposal show route in the coverage line:\n%s", clip(out, 800))
			}
			if atoi(t, rm[2]) != shown {
				t.Errorf("coverage diff_offset = %s, want the fold window the deciding model missed (%d)", rm[2], shown)
			}
			if want := fmt.Sprintf(`"diff_limit":%d`, reportpage.MaxBytes); !strings.Contains(out, want) {
				t.Errorf("coverage route does not name the proposal show page size %s", want)
			}
			if fm := coverageFoldRE.FindStringSubmatch(out); fm != nil {
				if got := atoi(t, fm[1]); got != shown {
					t.Errorf("coverage fold window = %d, want the fold marker's shown %d", got, shown)
				}
			} else if shown < passWindow {
				t.Errorf("the fold's window (%d) is narrower than the passes' (%d) but the coverage line does not say so:\n%s",
					shown, passWindow, clip(out, 800))
			}
			if tc.wantResidual {
				if shown >= sealedDiffAppendixMaxBytes {
					t.Errorf("shown window = %d bytes, want strictly less than the %d-byte cap: the five reports should have been what bounded the diff",
						shown, sealedDiffAppendixMaxBytes)
				}
			} else if shown != sealedDiffAppendixMaxBytes {
				t.Errorf("shown window = %d bytes, want the full %d-byte appendix cap", shown, sealedDiffAppendixMaxBytes)
			}
			// The route pages the withheld bytes back at the same page size the
			// proposal tool accepts (reportpage.MaxBytes).
			if want := fmt.Sprintf(`"diff_limit":%d`, reportpage.MaxBytes); !strings.Contains(meta, want) {
				t.Errorf("marker does not name the proposal show page size %s", want)
			}
		})
	}
}

func countRole(r *fakeReviewRunner, role string) int {
	n := 0
	for _, got := range r.roles {
		if got == role {
			n++
		}
	}
	return n
}

// bigReviewDiff builds a diff-shaped body of at least n bytes, one added line
// at a time, so a cut lands mid-text like it would in a real proposal.
func bigReviewDiff(n int) string {
	var b strings.Builder
	for b.Len() < n {
		fmt.Fprintf(&b, "+line %d of the added code\n", b.Len())
	}
	return b.String()
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("atoi(%q): %v", s, err)
	}
	return n
}

// TestReviewPanelTool_FoldHasBothSidesOfAnUnverifiableClaim covers what is
// unit-testable of the acceptance item "a planted false blocking claim is
// falsified by the fold": the fold prompt carries the CLAIM (from a pass
// report) and the DIFF it must be judged against, so a claim about a location
// the change never touches can be falsified from the prompt alone — it was
// previously unverifiable, because the fold was handed the reports and nothing
// else. Whether a given model actually falsifies the claim is model behavior and
// needs live verification.
func TestReviewPanelTool_FoldHasBothSidesOfAnUnverifiableClaim(t *testing.T) {
	const claim = `"path":"x.go:900"`
	runner := &fakeReviewRunner{
		meta:       reviewerPayload("pass", "[]"),
		passReport: reviewerPayload("fail", `[{"path":"x.go:900","severity":"error","note":"nil dereference","sources":1}]`),
	}
	tool := newReviewPanelTool(t, runner.run, nil)
	if _, err := tool.Execute(context.Background(), argsJSON("proposal-1")); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	meta := promptForRole(t, runner, "meta-reviewer")
	if !strings.Contains(meta, claim) {
		t.Fatalf("the fold prompt does not carry the claim it must judge:\n%s", clip(meta, 2000))
	}
	// The change is four lines of x.go: the claim's location is beyond it, and
	// the fold can only see that because the diff is in its prompt.
	if !strings.Contains(meta, "@@ -1 +1 @@") || !strings.Contains(meta, "+new") {
		t.Fatalf("the fold prompt does not carry the diff the claim must be checked against:\n%s", clip(meta, 2000))
	}
}

// TestReviewPanelDiffAppendix_LimitCannotSwitchOffTheCap pins the helper's own
// clamp: textclip.Bytes reads max <= 0 as NO CAP, so a caller passing 0 (or a
// negative, or more than the cap) would paste the whole diff past the 512 KiB
// bound every review prompt keeps. The clamp lives in the helper, so no argument
// can switch the bound off.
func TestReviewPanelDiffAppendix_LimitCannotSwitchOffTheCap(t *testing.T) {
	diff := bigReviewDiff(sealedDiffAppendixMaxBytes + 4<<10)
	capped := reviewDiffAppendix("proposal-1", diff, sealedDiffAppendixMaxBytes)
	for _, limit := range []int{0, -1, -sealedDiffAppendixMaxBytes, sealedDiffAppendixMaxBytes + 1, reviewPromptBudget} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			got := reviewDiffAppendix("proposal-1", diff, limit)
			if got != capped {
				t.Errorf("appendix with limit %d is %d bytes, want the %d-byte capped body",
					limit, len(got), len(capped))
			}
			if len(got) >= len(diff) {
				t.Errorf("appendix with limit %d carried the whole %d-byte diff past the %d-byte cap",
					limit, len(diff), sealedDiffAppendixMaxBytes)
			}
			if !strings.Contains(got, "sealed diff truncated") {
				t.Errorf("appendix with limit %d is not marked as cut", limit)
			}
		})
	}
}

// TestReviewPanelTool_FoldBudgetBandKeepsAWholeDiff pins the marker reserve to
// the cut that pays for it. The reserve (header + marker + id) was subtracted
// unconditionally, so in the band where the lead and the five reports alone
// nearly fill reviewPromptBudget the fold refused a diff that fits whole. The
// prompt here is sized into exactly that band: the whole appendix goes in, no
// marker is emitted, and the old arithmetic would have demanded reserve space
// the prompt no longer has.
func TestReviewPanelTool_FoldBudgetBandKeepsAWholeDiff(t *testing.T) {
	const probeReportBytes = 64 << 10
	diff := sealedFixtureDiff
	whole := reviewDiffAppendix("proposal-1", diff, len(diff))
	if strings.Contains(whole, "sealed diff truncated") {
		t.Fatalf("the fixture diff must fit the appendix cap whole")
	}
	reserve := len(reviewDiffHeader("proposal-1")) + reviewDiffMarkerBytes + len("proposal-1")
	// One probe run measures the fold prompt's fixed part. Five reports of equal
	// size add exactly five bytes per report byte, so
	// residual(report) = residual(probe) - 5*(report - probe), where the residual
	// is what the appendix may occupy.
	probe := &fakeReviewRunner{meta: reviewerPayload("pass", "[]"), passReport: strings.Repeat("r", probeReportBytes)}
	probeTool := &ReviewPanelTool{
		Runner: probe.run,
		Diff:   func(string) (string, []string, error) { return diff, nil, nil },
	}
	if _, err := probeTool.Execute(context.Background(), argsJSON("proposal-1")); err != nil {
		t.Fatalf("probe run: %v", err)
	}
	probeResidual := reviewPromptBudget - len(promptForRole(t, probe, "meta-reviewer")) + len(whole)
	// Land the residual half a reserve above the whole appendix: room for the
	// diff, not for the diff plus the marker the old arithmetic always reserved.
	wantResidual := len(whole) + reserve/2
	if probeResidual <= wantResidual {
		t.Fatalf("probe residual %d is already inside the band (want more than %d)", probeResidual, wantResidual)
	}
	reportBytes := probeReportBytes + (probeResidual-wantResidual)/5
	runner := &fakeReviewRunner{meta: reviewerPayload("pass", "[]"), passReport: strings.Repeat("r", reportBytes)}
	tool := &ReviewPanelTool{
		Runner: runner.run,
		Diff:   func(string) (string, []string, error) { return diff, nil, nil },
	}
	if _, err := tool.Execute(context.Background(), argsJSON("proposal-1")); err != nil {
		t.Fatalf("Execute at %d-byte reports: %v; a diff that fits whole must fold, not be refused for marker space it never needs",
			reportBytes, err)
	}
	meta := promptForRole(t, runner, "meta-reviewer")
	if strings.Contains(meta, "sealed diff truncated") {
		t.Fatalf("the fold cut a diff that fits whole:\n%s", textclip.Tail(meta, 600, "…"))
	}
	if !strings.Contains(meta, whole) {
		t.Errorf("the fold prompt does not carry the whole appendix")
	}
	if strings.Contains(meta, "UNVERIFIED") {
		t.Errorf("the unverified-citation clause is for a cut appendix only:\n%s", clip(meta, 2000))
	}
	// Proof the prompt sits in the band the old unconditional reserve refused:
	// the marker space it demanded is no longer there.
	if len(meta)+reserve <= reviewPromptBudget {
		t.Fatalf("fold prompt is %d of %d bytes with %d to spare, outside the band the old %d-byte reserve refused",
			len(meta), reviewPromptBudget, reviewPromptBudget-len(meta), reserve)
	}
	// Pin the constructed residual itself: it must land in [len(whole),
	// len(whole)+reserve) — room for the whole appendix, not for a marker the
	// old arithmetic reserved unconditionally.
	gotResidual := reviewPromptBudget - len(meta) + len(whole)
	if gotResidual < len(whole) || gotResidual >= len(whole)+reserve {
		t.Fatalf("constructed residual %d is outside the [%d, %d) band the assertion pins",
			gotResidual, len(whole), len(whole)+reserve)
	}
}

// TestReviewPanelTool_EmptyDiffIsNotBlamedForTheFoldBudget pins the empty-diff
// gate: a proposal that sealed no textual change has nothing to cut, so it must
// not reach the foldDiffLimit refusal — whose message blames room needed for a
// diff that does not exist. The post-render budget guard decides instead.
func TestReviewPanelTool_EmptyDiffIsNotBlamedForTheFoldBudget(t *testing.T) {
	runner := &fakeReviewRunner{
		meta:       reviewerPayload("pass", "[]"),
		passReport: strings.Repeat("r", 300<<10), // five of these overflow the fold budget alone
	}
	tool := &ReviewPanelTool{
		Runner: runner.run,
		Diff:   func(string) (string, []string, error) { return "  \n\t\n", nil, nil },
	}
	_, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err == nil {
		t.Fatalf("want the over-budget refusal")
	}
	if strings.Contains(err.Error(), "leaving no room") {
		t.Errorf("err = %v, want the empty-diff path to skip the missing-diff refusal", err)
	}
	if !strings.Contains(err.Error(), "review prompt budget") {
		t.Errorf("err = %v, want the post-render over-budget refusal", err)
	}
	// Item 2: the remedy is composed from the real composition — on this path
	// the empty diff contributed no bytes, so "review a smaller change" would
	// name a change that does not exist and must be replaced by the honest route.
	if strings.Contains(err.Error(), "review a smaller change") {
		t.Errorf("err = %v, want the empty-diff remedy to omit 'review a smaller change'", err)
	}
	if !strings.Contains(err.Error(), "inspect the reviewer transcripts") {
		t.Errorf("err = %v, want the honest route 'inspect the reviewer transcripts'", err)
	}
	if got := countRole(runner, "meta-reviewer"); got != 0 {
		t.Errorf("fold dispatched %d times on an over-budget prompt, want 0", got)
	}
}

// TestReviewPanelTool_FoldOnlyCutReportsBothWindows pins the coverage line's
// honesty in the band where the PASSES read the whole diff (it is under the
// 512 KiB cap) but the FOLD's residual forces a cut. The old line reported
// shown = min(pass, fold) = the fold window as "the review prompts carried
// bytes 0-fold", understating what the five passes actually read. The fix
// reports the pass window (the whole diff — 0 bytes never shown) and names the
// fold's narrower window, routing at it so the orchestrator can page what the
// deciding model missed.
func TestReviewPanelTool_FoldOnlyCutReportsBothWindows(t *testing.T) {
	const probeReportBytes = 64 << 10
	diff := bigReviewDiff(400 << 10) // under the cap: the passes read it whole
	whole := reviewDiffAppendix("proposal-1", diff, len(diff))
	if strings.Contains(whole, "sealed diff truncated") {
		t.Fatalf("the fixture diff must fit the appendix cap whole")
	}
	reserve := len(reviewDiffHeader("proposal-1")) + reviewDiffMarkerBytes + len("proposal-1")
	// Probe-run band technique (see FoldBudgetBandKeepsAWholeDiff): one probe
	// run measures the fold prompt's fixed part, so
	// residual(report) = residual(probe) - 5*(report - probe).
	probe := &fakeReviewRunner{meta: reviewerPayload("pass", "[]"), passReport: strings.Repeat("r", probeReportBytes)}
	probeTool := &ReviewPanelTool{
		Runner: probe.run,
		Diff:   func(string) (string, []string, error) { return diff, nil, nil },
	}
	if _, err := probeTool.Execute(context.Background(), argsJSON("proposal-1")); err != nil {
		t.Fatalf("probe run: %v", err)
	}
	probeResidual := reviewPromptBudget - len(promptForRole(t, probe, "meta-reviewer")) + len(whole)
	// Land the residual BELOW the whole appendix (so the fold is cut) but above
	// the framing twice over, so foldDiffLimit = residual - reserve stays > 0.
	wantResidual := len(whole) - reserve
	if wantResidual <= reserve {
		t.Fatalf("fixture leaves no room for a cut body (wantResidual %d, reserve %d)", wantResidual, reserve)
	}
	if probeResidual <= wantResidual {
		t.Fatalf("probe residual %d is already inside the cut band (want more than %d)", probeResidual, wantResidual)
	}
	reportBytes := probeReportBytes + (probeResidual-wantResidual)/5
	runner := &fakeReviewRunner{meta: reviewerPayload("pass", "[]"), passReport: strings.Repeat("r", reportBytes)}
	tool := &ReviewPanelTool{
		Runner: runner.run,
		Diff:   func(string) (string, []string, error) { return diff, nil, nil },
	}
	out, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err != nil {
		t.Fatalf("Execute at %d-byte reports: %v", reportBytes, err)
	}
	if !strings.Contains(out, "review panel: PASS") {
		t.Fatalf("result = %q, want the folded verdict", clip(out, 500))
	}
	meta := promptForRole(t, runner, "meta-reviewer")
	m := foldMarkerRE.FindStringSubmatch(meta)
	if m == nil {
		t.Fatalf("the fold should be cut here but carries no marker:\n%s", textclip.Tail(meta, 600, "…"))
	}
	foldShown := atoi(t, m[1])
	if foldShown >= len(diff) {
		t.Fatalf("fold window %d is not narrower than the %d-byte diff; the row did not land in the fold-only-cut band", foldShown, len(diff))
	}
	cm := coveragePassRE.FindStringSubmatch(out)
	if cm == nil {
		t.Fatalf("no parseable coverage window:\n%s", clip(out, 800))
	}
	passWindow, covTotal, never := atoi(t, cm[1]), atoi(t, cm[2]), atoi(t, cm[3])
	if passWindow != len(diff) {
		t.Errorf("coverage pass window = %d, want the whole %d-byte diff the five passes read (the old min(pass,fold) reported the fold window here)", passWindow, len(diff))
	}
	if never != 0 {
		t.Errorf("coverage never-shown = %d, want 0: the passes saw the whole diff", never)
	}
	if covTotal != len(diff) || passWindow+never != len(diff) {
		t.Errorf("coverage accounting = %d shown + %d never of %d, want %d", passWindow, never, covTotal, len(diff))
	}
	fm := coverageFoldRE.FindStringSubmatch(out)
	if fm == nil {
		t.Fatalf("the fold window is narrower but the coverage line does not say so:\n%s", clip(out, 800))
	}
	if got := atoi(t, fm[1]); got != foldShown {
		t.Errorf("coverage fold window = %d, want the fold marker's %d", got, foldShown)
	}
	rm := coverageRouteRE.FindStringSubmatch(out)
	if rm == nil {
		t.Fatalf("no parseable proposal show route:\n%s", clip(out, 800))
	}
	if atoi(t, rm[2]) != foldShown {
		t.Errorf("coverage diff_offset = %s, want the fold window %d the deciding model missed", rm[2], foldShown)
	}
}

// TestReviewPanelTool_UnreadableMetaStillReportsCoverage pins item 6: the
// fail-closed return used to build its string before the coverage append, so a
// CUT review whose fold answer was unparseable carried no coverage line even
// though the doc bullet promises one. A reach that is not stated is the same
// false-clean-coverage gap for a verdict nobody could read.
func TestReviewPanelTool_UnreadableMetaStillReportsCoverage(t *testing.T) {
	diff := bigReviewDiff(600 << 10) // over the cap: the review is cut
	runner := &fakeReviewRunner{meta: "no fenced payload here, just prose"}
	tool := &ReviewPanelTool{
		Runner: runner.run,
		Diff:   func(string) (string, []string, error) { return diff, nil, nil },
	}
	out, err := tool.Execute(context.Background(), argsJSON("proposal-1"))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, "unreadable") {
		t.Fatalf("result = %q, want the fail-closed verdict", clip(out, 400))
	}
	if !strings.Contains(out, "diff coverage") {
		t.Errorf("a cut review's fail-closed result must still state its coverage:\n%s", clip(out, 800))
	}
}
