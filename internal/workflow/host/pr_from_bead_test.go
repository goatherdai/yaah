package host

// pr_from_bead_test.go pins the SHIPPED workflow (workflows/pr-from-bead.yaml)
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
	"testing"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/workflow/exec"
)

// prFromBeadSpec reads the shipped document.
func prFromBeadSpec(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "workflows", "pr-from-bead.yaml"))
	if err != nil {
		t.Fatalf("read the shipped workflow: %v", err)
	}
	return string(data)
}

// workflowRunner answers the pr-from-bead prompts. It returns a distinct file
// name per proposal-lane dispatch, because a repair seals another
// proposal into the same repository and a repeated path would turn the second
// apply into a conflict instead of a second change.
//
// The reviewer answers with reviewReportText — the multi-block report a real
// reviewer delivers — rather than a bare JSON object, so this pin covers the
// shape that broke the workflow (yaah-kjjq: the verdict was fenced and the
// prose around it spelled a decodable `{}`, so a first-object read found no
// verdict and the run aborted at steps.gate_review).
type workflowRunner struct {
	t                *testing.T
	next             int
	reviewSeen       string
	reviewRepairSeen string
	repairReviewSeen string
	verdict          string
	repairVerdict    string
	qualityVerdict   string
}

func (w *workflowRunner) run(ctx context.Context, prompt string, params jobs.SubAgentParams) (string, error) {
	switch {
	case strings.Contains(prompt, "Re-review the repaired change"):
		w.repairReviewSeen = prompt
		verdict := w.repairVerdict
		if verdict == "" {
			verdict = "pass"
		}
		return reviewReportText(verdict), nil
	case strings.Contains(prompt, "--- SEALED PROPOSAL DIFF ("):
		w.reviewSeen = prompt
		verdict := w.verdict
		if verdict == "" {
			verdict = "pass"
		}
		return reviewReportText(verdict), nil
	case strings.Contains(prompt, "Triage this bead"):
		return `{"summary":"add the thing","paths":["internal/x.go"],"approach":"small","risks":[],"tests":"unit"}`, nil
	case strings.Contains(prompt, "Implement bead"), strings.Contains(prompt, "Repair any reported failures"), strings.Contains(prompt, "Repair the reviewed change"):
		if strings.Contains(prompt, "Repair the reviewed change") {
			w.reviewRepairSeen = prompt
		}
		w.next++
		name := "change-" + string(rune('0'+w.next)) + ".txt"
		return writeFileRunner(name, "implemented by the sub-agent\n")(ctx, prompt, params)
	case strings.Contains(prompt, "quality gates"), strings.Contains(prompt, "Re-run go build"):
		if w.qualityVerdict == "fail" {
			return `{"verdict":"fail","failures":["scripted quality failure"]}`, nil
		}
		return `{"verdict":"pass","failures":[]}`, nil
	case strings.Contains(prompt, "gh pr create"):
		return "https://example.invalid/pr/1", nil
	}
	w.t.Errorf("unscripted dispatch: %s", prompt)
	return "", nil
}

// TestShippedPrFromBeadRunsEndToEnd is the acceptance pin: brief → implement →
// review (with the sealed diff) → branch gate → apply → verify → one repair
// round → open_pr → report, with no settle_source_unavailable and a review that
// actually saw the change.
func TestShippedPrFromBeadRunsEndToEnd(t *testing.T) {
	g := graphFromYAML(t, prFromBeadSpec(t))
	scripts := &workflowRunner{t: t}
	env := retainedEnv(t, scripts.run)

	artifacts := t.TempDir()
	res, err := Execute(context.Background(), Options{
		Graph:        g,
		Params:       map[string]any{"issue": "yaah-test", "branch": ""},
		Runner:       env.Runner,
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
	if _, err := os.Stat(filepath.Join(artifacts, "artifacts", "pr-from-bead.md")); err != nil {
		t.Errorf("the report artifact was not written: %v", err)
	}
}

// TestShippedPrFromBeadReviewRepairPasses pins the recovered path: the first
// review fails, one developer repairs the ORIGINAL sealed workspace with the
// review findings, the source is released, and a passing re-review lands the
// cumulative repair. The ordinary quality and PR tail then runs on that arm.
func TestShippedPrFromBeadReviewRepairPasses(t *testing.T) {
	g := graphFromYAML(t, prFromBeadSpec(t))
	scripts := &workflowRunner{t: t, verdict: "fail", repairVerdict: "pass"}
	env := retainedEnv(t, scripts.run)

	artifacts := t.TempDir()
	res, err := Execute(context.Background(), Options{
		Graph:        g,
		Params:       map[string]any{"issue": "yaah-test", "branch": ""},
		Runner:       env.Runner,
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
		t.Errorf("re-review prompt does not carry the repaired diff:\n%s", scripts.repairReviewSeen)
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
	body, err := os.ReadFile(filepath.Join(artifacts, "artifacts", "pr-from-bead.md"))
	if err != nil {
		t.Fatalf("recovered run wrote no PR report: %v\nlog:\n%s", err, log)
	}
	if !strings.Contains(string(body), "after one review repair") || !strings.Contains(string(body), "https://example.invalid/pr/1") {
		t.Errorf("PR report does not describe the recovered run:\n%s", body)
	}
}

// TestShippedPrFromBeadReviewRepairFailReleases pins the bound: a failed
// re-review releases BOTH the original and the repaired proposal, applies
// nothing, and stops instead of starting another repair round.
func TestShippedPrFromBeadReviewRepairFailReleases(t *testing.T) {
	g := graphFromYAML(t, prFromBeadSpec(t))
	scripts := &workflowRunner{t: t, verdict: "fail", repairVerdict: "fail"}
	env := retainedEnv(t, scripts.run)

	artifacts := t.TempDir()
	res, err := Execute(context.Background(), Options{
		Graph:        g,
		Params:       map[string]any{"issue": "yaah-test", "branch": ""},
		Runner:       env.Runner,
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
	body, err := os.ReadFile(filepath.Join(artifacts, "artifacts", "pr-from-bead-review-repair-failed.md"))
	if err != nil {
		t.Fatalf("failed re-review wrote no artifact: %v\nlog:\n%s", err, log)
	}
	if !strings.Contains(string(body), "did not pass its re-review") {
		t.Errorf("the artifact does not state the outcome:\n%s", body)
	}
	if _, err := os.Stat(filepath.Join(artifacts, "artifacts", "pr-from-bead.md")); err == nil {
		t.Errorf("the shipped arm wrote its artifact after a failed re-review")
	}
}

// TestShippedPrFromBeadUnknownVerdictReleases keeps the safe default arm
// pinned: a readable verdict outside pass/fail releases the original proposal
// without speculatively repairing it, and records the manual recovery path.
func TestShippedPrFromBeadUnknownVerdictReleases(t *testing.T) {
	g := graphFromYAML(t, prFromBeadSpec(t))
	scripts := &workflowRunner{t: t, verdict: "meh"}
	env := retainedEnv(t, scripts.run)

	artifacts := t.TempDir()
	res, err := Execute(context.Background(), Options{
		Graph:        g,
		Params:       map[string]any{"issue": "yaah-test", "branch": ""},
		Runner:       env.Runner,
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
	if got := nodeState(t, res.Run, "steps.gate_review").Selected; got != "steps.abandon" {
		t.Errorf("gate selected %q, want steps.abandon", got)
	}
	if st := nodeState(t, res.Run, "steps.review_repair"); st.State != exec.StateSkipped {
		t.Errorf("review_repair state = %s, want skipped", st.State)
	}
	abandon := nodeState(t, res.Run, "steps.abandon")
	if len(abandon.Settled) != 1 || abandon.Settled[0].Action != "release" {
		t.Fatalf("abandon settled = %+v, want one release", abandon.Settled)
	}
	if _, err := os.Stat(filepath.Join(env.RepoPath, "change-1.txt")); err == nil {
		t.Error("an unrecognized verdict applied the original change")
	}
	body, err := os.ReadFile(filepath.Join(artifacts, "artifacts", "pr-from-bead-review-failed.md"))
	if err != nil {
		t.Fatalf("default arm wrote no artifact: %v", err)
	}
	if !strings.Contains(string(body), "did not return a usable pass/fail verdict") {
		t.Errorf("default artifact does not state the outcome:\n%s", body)
	}
}

// TestShippedPrFromBeadQualityFailureSkipsPR proves that a failed final
// recheck is a routing decision, not cosmetic JSON: neither arm may push or
// open a PR after the bounded quality repair still fails.
func TestShippedPrFromBeadQualityFailureSkipsPR(t *testing.T) {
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
			artifact:      "pr-from-bead-quality-failed.md",
		},
		{
			name:          "review repair pass",
			reviewVerdict: "fail",
			gate:          "steps.gate_repair_recheck",
			wantRoute:     "steps.review_repair_quality_failed",
			openPR:        "steps.open_pr_review_repair",
			artifact:      "pr-from-bead-review-repair-quality-failed.md",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := graphFromYAML(t, prFromBeadSpec(t))
			scripts := &workflowRunner{t: t, verdict: tc.reviewVerdict, repairVerdict: "pass", qualityVerdict: "fail"}
			env := retainedEnv(t, scripts.run)

			artifacts := t.TempDir()
			res, err := Execute(context.Background(), Options{
				Graph:        g,
				Params:       map[string]any{"issue": "yaah-test", "branch": ""},
				Runner:       env.Runner,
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
			if _, err := os.Stat(filepath.Join(artifacts, "artifacts", "pr-from-bead.md")); err == nil {
				t.Error("a failed final recheck wrote the PR report")
			}
		})
	}
}

// TestShippedPrFromBeadUnknownRepairVerdictReleases pins the re-review
// default separately from the initial review default: anything outside
// pass/fail releases the repaired proposal rather than applying it.
func TestShippedPrFromBeadUnknownRepairVerdictReleases(t *testing.T) {
	g := graphFromYAML(t, prFromBeadSpec(t))
	scripts := &workflowRunner{t: t, verdict: "fail", repairVerdict: "meh"}
	env := retainedEnv(t, scripts.run)

	res, err := Execute(context.Background(), Options{
		Graph:        g,
		Params:       map[string]any{"issue": "yaah-test", "branch": ""},
		Runner:       env.Runner,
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
	if got := nodeState(t, res.Run, "steps.gate_repair_review").Selected; got != "steps.release_review_repair" {
		t.Errorf("repair gate selected %q, want final release", got)
	}
	released := nodeState(t, res.Run, "steps.release_review_repair")
	if len(released.Settled) != 1 || released.Settled[0].Action != "release" {
		t.Errorf("repair settlement = %+v, want one release", released.Settled)
	}
	if _, err := os.Stat(filepath.Join(env.RepoPath, "change-1.txt")); err == nil {
		t.Error("an unrecognized re-review verdict applied the repaired change")
	}
}
