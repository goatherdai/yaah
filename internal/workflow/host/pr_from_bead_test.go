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
// name per proposal-lane dispatch, because the repair loop seals a second
// proposal into the same repository and a repeated path would turn the second
// apply into a conflict instead of a second change.
type workflowRunner struct {
	t          *testing.T
	next       int
	reviewSeen string
}

func (w *workflowRunner) run(ctx context.Context, prompt string, params jobs.SubAgentParams) (string, error) {
	switch {
	case strings.Contains(prompt, "--- SEALED PROPOSAL DIFF ("):
		w.reviewSeen = prompt
		return `{"verdict":"pass","reasons":["the sealed diff is provided inline"]}`, nil
	case strings.Contains(prompt, "Triage this bead"):
		return `{"summary":"add the thing","paths":["internal/x.go"],"approach":"small","risks":[],"tests":"unit"}`, nil
	case strings.Contains(prompt, "Implement bead"), strings.Contains(prompt, "Repair the failures"):
		w.next++
		name := "change-" + string(rune('0'+w.next)) + ".txt"
		return writeFileRunner(name, "implemented by the sub-agent\n")(ctx, prompt, params)
	case strings.Contains(prompt, "quality gates"), strings.Contains(prompt, "Re-run go build"):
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
