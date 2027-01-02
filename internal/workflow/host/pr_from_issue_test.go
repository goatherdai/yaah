package host

// pr_from_issue_test.go pins the SHIPPED workflow (workflows/pr-from-issue.yaml)
// as executable, not merely valid (yaah-xhbs, yaah-rkmw, yaah-qlp0).
//
// The document is read from the repository instead of being copied here: the
// file the CLI runs is the file this test runs, so a spec edit that makes the
// workflow unrunnable — a cross-step settle filter, a review node that cannot
// see the diff, a branch whose fail arm leaves the proposal open — fails here
// rather than on the next unattended run.
//
// Everything is the real machinery (temp git repo, real worktrees, real seals)
// with a scripted runner standing in for the model, so no provider is called.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/goatherdai/yaah/internal/workflow/registry"
)

// prFromIssueSpec reads the shipped document.
func prFromIssueSpec(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "workflows", "pr-from-issue.yaml"))
	if err != nil {
		t.Fatalf("read the shipped workflow: %v", err)
	}
	return string(data)
}

// workflowRunner answers the pr-from-issue prompts. Proposal-lane dispatches
// seal one file per dispatch; panel roles are answered by role:
//
//   - the five aspect reviewers get reviewReportText (the multi-block report a
//     real reviewer delivers — fenced verdict, prose braces, escalation — the
//     shape that broke the old single-reviewer gate, yaah-kjjq). The first
//     sealed-diff prompt is captured as reviewSeen; a later one as
//     repairReviewSeen (the bounded re-review).
//   - the meta-reviewer gets a panel payload whose findings carry explicit
//     sources, because review_clear reads findings and sources, never the
//     verdict string (yaah-1558.4). metaOverrideFirst/Second substitute an
//     arbitrary meta answer for the first/second meta call; a meta answer with
//     no readable payload must fail the gate closed, not pass it.
type workflowRunner struct {
	mu                 sync.Mutex
	t                  *testing.T
	next               int
	verdict            string
	repairVerdict      string
	qualityVerdict     string
	metaOverrideFirst  string
	metaOverrideSecond string
	reviewSeen         string
	reviewRepairSeen   string
	repairReviewSeen   string
	headerPrompts      int
}

var panelReviewerRoles = map[string]bool{
	"functional-reviewer":       true,
	"maintainability-reviewer":  true,
	"interface-impact-reviewer": true,
	"meta-reviewer":             true,
}

// panelMetaPayload is the meta-reviewer's fenced payload. A fail verdict
// carries one error finding at two sources — exactly what review_clear's
// agreement_required: 2 needs to block.
func panelMetaPayload(verdict string) string {
	findings := "[]"
	if verdict == "fail" {
		findings = `[{"path":"internal/x.go:1","severity":"error","note":"the loader conflates absent and null","sources":2}]`
	}
	return "## Review\n\nThe panel findings are consolidated below.\n\n" +
		"```json\n" +
		`{"verdict":"` + verdict + `","findings":` + findings + `}` + "\n" +
		"```\n"
}

func (w *workflowRunner) run(ctx context.Context, _ jobs.SubAgentRun, prompt string, params jobs.SubAgentParams) (jobs.SubAgentResult, error) {
	// The five aspect reviewers run concurrently; capture and counters are
	// shared, so the scripted answers are serialized. Everything here is
	// in-memory, so holding the lock for the whole answer is free.
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case params.Role == "meta-reviewer":
		if w.metaOverrideFirst != "" {
			out := w.metaOverrideFirst
			w.metaOverrideFirst = ""
			return jobs.SubAgentResult{Text: out}, nil
		}
		// The second-panel override only applies to the RE-REVIEW panel: it
		// is armed after the repair dispatch, so the first panel stays on the
		// normal payload path (yaah-1558.5 review 2).
		if w.metaOverrideSecond != "" && w.reviewRepairSeen != "" {
			return jobs.SubAgentResult{Text: w.metaOverrideSecond}, nil
		}
		verdict := w.verdict
		if w.reviewRepairSeen != "" {
			verdict = w.repairVerdict
		}
		return jobs.SubAgentResult{Text: panelMetaPayload(verdict)}, nil
	case panelReviewerRoles[params.Role]:
		if strings.Contains(prompt, "--- SEALED PROPOSAL DIFF (") {
			w.headerPrompts++
			if w.headerPrompts == 1 {
				w.reviewSeen = prompt
			} else if w.reviewRepairSeen != "" && w.repairReviewSeen == "" {
				// The repair dispatch ran before the re-review panel, so the
				// first header after it is the repaired proposal's diff.
				w.repairReviewSeen = prompt
			}
		}
		verdict := w.verdict
		if w.reviewRepairSeen != "" {
			verdict = w.repairVerdict
		}
		return jobs.SubAgentResult{Text: reviewReportText(verdict)}, nil
	case strings.Contains(prompt, "Triage this issue"):
		return jobs.SubAgentResult{Text: `{"summary":"add the thing","paths":["internal/x.go"],"approach":"small","risks":[],"tests":"unit"}`}, nil
	case strings.Contains(prompt, "Implement issue"), strings.Contains(prompt, "Repair any reported failures"), strings.Contains(prompt, "Repair the reviewed change"):
		if strings.Contains(prompt, "Repair the reviewed change") {
			w.reviewRepairSeen = prompt
		}
		w.next++
		name := "change-" + string(rune('0'+w.next)) + ".txt"
		return writeFileRunner(name, "implemented by the sub-agent\n")(ctx, jobs.SubAgentRun{}, prompt, params)
	case strings.Contains(prompt, "quality gates"), strings.Contains(prompt, "Re-run go build"):
		if w.qualityVerdict == "fail" {
			return jobs.SubAgentResult{Text: `{"verdict":"fail","failures":["scripted quality failure"]}`}, nil
		}
		return jobs.SubAgentResult{Text: `{"verdict":"pass","failures":[]}`}, nil
	case strings.Contains(prompt, "gh pr create"):
		return jobs.SubAgentResult{Text: "https://example.invalid/pr/1"}, nil
	}
	w.t.Errorf("unscripted dispatch: %s", prompt)
	return jobs.SubAgentResult{Text: ""}, nil
}

// prFromIssueCalls opens the shipped workflows directory as the call registry,
// the same resolution `yaah workflow run --workflow-root workflows` uses.
func prFromIssueCalls(t *testing.T) *registry.Registry {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "workflows"))
	if err != nil {
		t.Fatalf("resolve workflows dir: %v", err)
	}
	reg, err := registry.Open(root)
	if err != nil {
		t.Fatalf("registry.Open: %v", err)
	}
	return reg
}

// TestShippedPrFromIssueRunsEndToEnd is the acceptance pin: brief → implement →
// review (with the sealed diff) → branch gate → apply → verify → one repair
// round → open_pr → report, with no settle_source_unavailable and a review that
// actually saw the change.
func TestShippedPrFromIssueRunsEndToEnd(t *testing.T) {
	g := graphFromYAML(t, prFromIssueSpec(t))
	scripts := &workflowRunner{t: t}
	env := retainedEnv(t, scripts.run)

	artifacts := t.TempDir()
	res, err := Execute(context.Background(), Options{
		Graph:        g,
		Params:       map[string]any{"issue": "yaah-test", "branch": ""},
		Runner:       env.Runner,
		Calls:        prFromIssueCalls(t),
		Retained:     env,
		ArtifactRoot: artifacts,
	})
	log := logOf(res.Run)
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, log)
	}
	if res.Run.Status != exec.RunSucceeded {
		t.Fatalf("status = %s reason=%q, want succeeded\nlog:\n%s", res.Run.Status, res.Run.Reason, log)
	}
	if strings.Contains(log, "settle_source_unavailable") {
		t.Errorf("the run refused a settlement the spec declares; log:\n%s", log)
	}

	// The review was not blind: its prompt carries the implement proposal's
	// sealed diff, named by that proposal's id.
	work := nodeState(t, res.Run, "steps.implement")
	if work.Proposal == nil || work.Proposal.ProposalID == "" {
		t.Fatalf("implement sealed no proposal\nlog:\n%s", log)
	}
	if !strings.Contains(scripts.reviewSeen, "--- SEALED PROPOSAL DIFF ("+work.Proposal.ProposalID+") ---") {
		t.Errorf("review prompt does not carry the sealed diff for %s:\n%s", work.Proposal.ProposalID, scripts.reviewSeen)
	}
	if !strings.Contains(scripts.reviewSeen, "+implemented by the sub-agent") {
		t.Errorf("review prompt does not carry the diff body:\n%s", scripts.reviewSeen)
	}

	// The verdict gated the settle: the pass arm applied, the fail arm never
	// ran, and the sealed change is on the host tree.
	land := nodeState(t, res.Run, "steps.land")
	if len(land.Settled) != 1 || land.Settled[0].Status != "settled" || land.Settled[0].Action != "apply" {
		t.Fatalf("land settled = %+v, want one apply settlement\nlog:\n%s", land.Settled, log)
	}
	if st := nodeState(t, res.Run, "steps.abandon"); st.State != exec.StateSkipped {
		t.Errorf("abandon state = %s, want skipped on a passing review", st.State)
	}
	if _, err := os.Stat(filepath.Join(env.RepoPath, "change-1.txt")); err != nil {
		t.Errorf("the approved change did not land on the host tree: %v", err)
	}

	// The tail of the workflow ran: the repair loop sealed and applied its own
	// proposal, and the artifact was written.
	if _, err := os.Stat(filepath.Join(artifacts, "artifacts", "pr-from-issue.md")); err != nil {
		t.Errorf("the report artifact was not written: %v", err)
	}
}

// TestShippedPrFromIssueReviewRepairPasses pins the recovered path: the first
// review fails, one developer repairs the ORIGINAL sealed workspace with the
// review findings, the source is released, and a passing re-review lands the
// cumulative repair. The ordinary quality and PR tail then runs on that arm.
func TestShippedPrFromIssueReviewRepairPasses(t *testing.T) {
	g := graphFromYAML(t, prFromIssueSpec(t))
	scripts := &workflowRunner{t: t, verdict: "fail", repairVerdict: "pass"}
	env := retainedEnv(t, scripts.run)

	artifacts := t.TempDir()
	res, err := Execute(context.Background(), Options{
		Graph:        g,
		Params:       map[string]any{"issue": "yaah-test", "branch": ""},
		Runner:       env.Runner,
		Calls:        prFromIssueCalls(t),
		Retained:     env,
		ArtifactRoot: artifacts,
	})
	log := logOf(res.Run)
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, log)
	}
	if res.Run.Status != exec.RunSucceeded {
		t.Fatalf("status = %s reason=%q, want succeeded\nlog:\n%s", res.Run.Status, res.Run.Reason, log)
	}
	if got := nodeState(t, res.Run, "steps.gate_review").Selected; got != "steps.review_repair" {
		t.Errorf("gate selected %q, want steps.review_repair\nlog:\n%s", got, log)
	}
	if st := nodeState(t, res.Run, "steps.land"); st.State != exec.StateSkipped {
		t.Errorf("land state = %s, want skipped on the repaired arm", st.State)
	}

	work := nodeState(t, res.Run, "steps.implement")
	repair := nodeState(t, res.Run, "steps.review_repair")
	if work.Proposal == nil || repair.Proposal == nil {
		t.Fatalf("implement or review_repair sealed no proposal\nlog:\n%s", log)
	}
	var seedFrom string
	for _, req := range res.Requests() {
		if strings.Contains(req.Prompt, "Repair the reviewed change") {
			seedFrom = req.Params.SeedFrom
		}
	}
	if seedFrom != work.Proposal.ProposalID {
		t.Errorf("review repair seed_from = %q, want original proposal %q", seedFrom, work.Proposal.ProposalID)
	}
	if !strings.Contains(scripts.reviewRepairSeen, "the loader conflates absent and null") {
		t.Errorf("repair prompt does not carry the original findings:\n%s", scripts.reviewRepairSeen)
	}
	if !strings.Contains(scripts.repairReviewSeen, "--- SEALED PROPOSAL DIFF ("+repair.Proposal.ProposalID+") ---") {
		t.Errorf("re-review prompt does not carry the repaired diff for %s:\n%s", repair.Proposal.ProposalID, scripts.repairReviewSeen)
	}

	released := nodeState(t, res.Run, "steps.release_review_source")
	if len(released.Settled) != 1 || released.Settled[0].Action != "release" {
		t.Errorf("source settlement = %+v, want one release", released.Settled)
	}
	landed := nodeState(t, res.Run, "steps.land_review_repair")
	if len(landed.Settled) != 1 || landed.Settled[0].Action != "apply" {
		t.Fatalf("repair settlement = %+v, want one apply\nlog:\n%s", landed.Settled, log)
	}
	// A seeded repair's delta is cumulative against the original basis: applying
	// it lands both the source file and the repair, followed by the quality fix.
	for _, name := range []string{"change-1.txt", "change-2.txt", "change-3.txt"} {
		if _, err := os.Stat(filepath.Join(env.RepoPath, name)); err != nil {
			t.Errorf("recovered run did not land %s: %v", name, err)
		}
	}
	body, err := os.ReadFile(filepath.Join(artifacts, "artifacts", "pr-from-issue.md"))
	if err != nil {
		t.Fatalf("recovered run wrote no PR report: %v\nlog:\n%s", err, log)
	}
	if !strings.Contains(string(body), "after one review repair") || !strings.Contains(string(body), "https://example.invalid/pr/1") {
		t.Errorf("PR report does not describe the recovered run:\n%s", body)
	}
}

// TestShippedPrFromIssueReviewRepairFailReleases pins the bound: a failed
// re-review releases BOTH the original and the repaired proposal, applies
// nothing, and stops instead of starting another repair round.
func TestShippedPrFromIssueReviewRepairFailReleases(t *testing.T) {
	g := graphFromYAML(t, prFromIssueSpec(t))
	scripts := &workflowRunner{t: t, verdict: "fail", repairVerdict: "fail"}
	env := retainedEnv(t, scripts.run)

	artifacts := t.TempDir()
	res, err := Execute(context.Background(), Options{
		Graph:        g,
		Params:       map[string]any{"issue": "yaah-test", "branch": ""},
		Runner:       env.Runner,
		Calls:        prFromIssueCalls(t),
		Retained:     env,
		ArtifactRoot: artifacts,
	})
	log := logOf(res.Run)
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, log)
	}
	if strings.Contains(log, "branch_source_unavailable") || strings.Contains(log, "value has no field") {
		t.Fatalf("a verdict in the reviewer's report was unreachable\nlog:\n%s", log)
	}
	if got := nodeState(t, res.Run, "steps.gate_repair_review").Selected; got != "steps.release_review_repair" {
		t.Errorf("repair gate selected %q, want final release\nlog:\n%s", got, log)
	}
	for _, path := range []string{"steps.release_review_source", "steps.release_review_repair"} {
		st := nodeState(t, res.Run, path)
		if len(st.Settled) != 1 || st.Settled[0].Action != "release" {
			t.Errorf("%s settled = %+v, want one release\nlog:\n%s", path, st.Settled, log)
		}
	}
	for _, name := range []string{"change-1.txt", "change-2.txt"} {
		if _, err := os.Stat(filepath.Join(env.RepoPath, name)); err == nil {
			t.Errorf("failed re-review applied %s to the host tree", name)
		}
	}
	body, err := os.ReadFile(filepath.Join(artifacts, "artifacts", "pr-from-issue-review-repair-failed.md"))
	if err != nil {
		t.Fatalf("failed re-review wrote no artifact: %v\nlog:\n%s", err, log)
	}
	if !strings.Contains(string(body), "did not pass its re-review") {
		t.Errorf("the artifact does not state the outcome:\n%s", body)
	}
	if _, err := os.Stat(filepath.Join(artifacts, "artifacts", "pr-from-issue.md")); err == nil {
		t.Errorf("the shipped arm wrote its artifact after a failed re-review")
	}
}

// TestShippedPrFromIssueUnreadableMetaFailsClosedIntoRepair replaces the old
// "unrecognized verdict" pin. The gate no longer trusts a verdict string, so
// the fail-closed case is a meta answer with no readable payload: the gate
// must route to the repair arm (never to land), and the bounded repair then
// recovers the run through a readable second panel.
func TestShippedPrFromIssueUnreadableMetaFailsClosedIntoRepair(t *testing.T) {
	g := graphFromYAML(t, prFromIssueSpec(t))
	scripts := &workflowRunner{
		t:                 t,
		repairVerdict:     "pass",
		metaOverrideFirst: "The meta-reviewer could not format its findings.",
	}
	env := retainedEnv(t, scripts.run)

	artifacts := t.TempDir()
	res, err := Execute(context.Background(), Options{
		Graph:        g,
		Params:       map[string]any{"issue": "yaah-test", "branch": ""},
		Runner:       env.Runner,
		Calls:        prFromIssueCalls(t),
		Retained:     env,
		ArtifactRoot: artifacts,
	})
	log := logOf(res.Run)
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, log)
	}
	if res.Run.Status != exec.RunSucceeded {
		t.Fatalf("status = %s reason=%q, want succeeded\nlog:\n%s", res.Run.Status, res.Run.Reason, log)
	}
	if got := nodeState(t, res.Run, "steps.gate_review").Selected; got != "steps.review_repair" {
		t.Errorf("gate selected %q, want the fail-closed repair arm", got)
	}
	if st := nodeState(t, res.Run, "steps.land"); st.State != exec.StateSkipped {
		t.Errorf("land state = %s, want skipped while the meta answer was unreadable", st.State)
	}
	if _, err := os.Stat(filepath.Join(env.RepoPath, "change-1.txt")); err != nil {
		t.Errorf("the repaired change did not land after recovery: %v", err)
	}
	if _, err := os.Stat(filepath.Join(artifacts, "artifacts", "pr-from-issue.md")); err != nil {
		t.Errorf("the recovered run wrote no PR report: %v", err)
	}
	if _, err := os.Stat(filepath.Join(artifacts, "artifacts", "pr-from-issue-review-failed.md")); err == nil {
		t.Error("the abandon arm ran on a fail-closed gate; it must not")
	}
}

// TestShippedPrFromIssueQualityFailureSkipsPR proves that a failed final
// recheck is a routing decision, not cosmetic JSON: neither arm may push or
// open a PR after the bounded quality repair still fails.
func TestShippedPrFromIssueQualityFailureSkipsPR(t *testing.T) {
	cases := []struct {
		name          string
		reviewVerdict string
		gate          string
		wantRoute     string
		openPR        string
		artifact      string
	}{
		{
			name:          "original review pass",
			reviewVerdict: "pass",
			gate:          "steps.gate_recheck",
			wantRoute:     "steps.quality_failed",
			openPR:        "steps.open_pr",
			artifact:      "pr-from-issue-quality-failed.md",
		},
		{
			name:          "review repair pass",
			reviewVerdict: "fail",
			gate:          "steps.gate_repair_recheck",
			wantRoute:     "steps.review_repair_quality_failed",
			openPR:        "steps.open_pr_review_repair",
			artifact:      "pr-from-issue-review-repair-quality-failed.md",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := graphFromYAML(t, prFromIssueSpec(t))
			scripts := &workflowRunner{t: t, verdict: tc.reviewVerdict, repairVerdict: "pass", qualityVerdict: "fail"}
			env := retainedEnv(t, scripts.run)

			artifacts := t.TempDir()
			res, err := Execute(context.Background(), Options{
				Graph:        g,
				Params:       map[string]any{"issue": "yaah-test", "branch": ""},
				Runner:       env.Runner,
				Calls:        prFromIssueCalls(t),
				Retained:     env,
				ArtifactRoot: artifacts,
			})
			log := logOf(res.Run)
			if err != nil {
				t.Fatalf("Execute: %v\nlog:\n%s", err, log)
			}
			if res.Run.Status != exec.RunSucceeded {
				t.Fatalf("status = %s reason=%q, want succeeded\nlog:\n%s", res.Run.Status, res.Run.Reason, log)
			}
			if got := nodeState(t, res.Run, tc.gate).Selected; got != tc.wantRoute {
				t.Errorf("quality gate selected %q, want %s", got, tc.wantRoute)
			}
			if st := nodeState(t, res.Run, tc.openPR); st.State != exec.StateSkipped {
				t.Errorf("%s state = %s, want skipped", tc.openPR, st.State)
			}
			body, err := os.ReadFile(filepath.Join(artifacts, "artifacts", tc.artifact))
			if err != nil {
				t.Fatalf("quality-failure arm wrote no artifact: %v", err)
			}
			if !strings.Contains(string(body), "Quality gates still failing") || !strings.Contains(string(body), "no PR was opened") {
				t.Errorf("quality artifact does not state the outcome:\n%s", body)
			}
			if _, err := os.Stat(filepath.Join(artifacts, "artifacts", "pr-from-issue.md")); err == nil {
				t.Error("a failed final recheck wrote the PR report")
			}
		})
	}
}

// TestShippedPrFromIssueUnreadableRepairMetaReleases pins the re-review bound
// separately: an unreadable meta answer on the REPAIR panel fails the gate
// closed into the final release, so neither proposal is applied and the
// recovery artifact states the outcome.
func TestShippedPrFromIssueUnreadableRepairMetaReleases(t *testing.T) {
	g := graphFromYAML(t, prFromIssueSpec(t))
	scripts := &workflowRunner{
		t:                  t,
		verdict:            "fail",
		repairVerdict:      "pass",
		metaOverrideSecond: "The meta-reviewer could not format its findings.",
	}
	env := retainedEnv(t, scripts.run)

	res, err := Execute(context.Background(), Options{
		Graph:        g,
		Params:       map[string]any{"issue": "yaah-test", "branch": ""},
		Runner:       env.Runner,
		Calls:        prFromIssueCalls(t),
		Retained:     env,
		ArtifactRoot: t.TempDir(),
	})
	log := logOf(res.Run)
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, log)
	}
	if res.Run.Status != exec.RunSucceeded {
		t.Fatalf("status = %s reason=%q, want succeeded\nlog:\n%s", res.Run.Status, res.Run.Reason, log)
	}
	if got := nodeState(t, res.Run, "steps.gate_review").Selected; got != "steps.review_repair" {
		t.Errorf("initial gate selected %q, want the repair arm (first panel was readable and blocking)", got)
	}
	if got := nodeState(t, res.Run, "steps.gate_repair_review").Selected; got != "steps.release_review_repair" {
		t.Errorf("repair gate selected %q, want final release", got)
	}
	released := nodeState(t, res.Run, "steps.release_review_repair")
	if len(released.Settled) != 1 || released.Settled[0].Action != "release" {
		t.Errorf("repair settlement = %+v, want one release", released.Settled)
	}
	if _, err := os.Stat(filepath.Join(env.RepoPath, "change-1.txt")); err == nil {
		t.Error("an unreadable repair meta applied the repaired change")
	}
}
