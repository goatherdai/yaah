package host

// diff_host_test.go pins include_diff end to end (yaah-rkmw): the door resolves
// a report-lane delegate's declaration to a sealed proposal id, appends THAT
// proposal's diff to the rendered prompt, and refuses to dispatch at all when
// the id names nothing the registry holds. Everything here runs against the real
// retained machinery — a temp git repo, a real worktree, a real seal — with a
// scripted runner standing in for the model, so no provider is called.

import (
	"context"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/workflow/exec"
)

// diffAwareRunner seals a proposal on the proposal lane and answers the report
// lane from a script. It keys on the prompt because that is what the door
// actually hands the lane; the diff section is the thing under test.
func diffAwareRunner(verdict string) jobs.TaskRunner {
	return func(ctx context.Context, prompt string, params jobs.SubAgentParams) (string, error) {
		if strings.Contains(prompt, "--- SEALED PROPOSAL DIFF (") {
			return verdict, nil
		}
		return writeFileRunner("change.txt", "from the sub-agent\n")(ctx, prompt, params)
	}
}

const includeDiffSpec = `  on_abort: release_all
  steps:
    - id: work
      kind: delegate
      role: developer
      lane: proposal
      prompt: do the work
    - id: review
      kind: delegate
      role: code-reviewer
      lane: report
      needs: [work]
      include_diff: "{{ steps.work.output.proposal_id }}"
      prompt: review the change
    - id: land
      kind: settle
      needs: [review]
      proposals: { from: steps.work.output, as_list: true }
      action: release
      on_empty: fail
`

// TestIncludeDiffReachesReportLanePrompt is the acceptance half: the reviewer's
// rendered prompt carries the sealed diff of the proposal the implement step
// sealed, under a header naming that id. A blind review is the defect; this is
// the pin that it cannot come back silently.
func TestIncludeDiffReachesReportLanePrompt(t *testing.T) {
	y := strings.Replace(specHead, "%s", "include-diff", 1) + includeDiffSpec
	env := retainedEnv(t, nil)
	env.Runner = diffAwareRunner(`{"verdict":"pass","reasons":["read the diff"]}`)

	res, err := Execute(context.Background(), Options{
		Graph:    graphFromYAML(t, y),
		Params:   map[string]any{"task": "review"},
		Runner:   env.Runner,
		Retained: env,
	})
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, logOf(res.Run))
	}
	if res.Run.Status != exec.RunSucceeded {
		t.Fatalf("status = %s reason=%q, want succeeded\nlog:\n%s",
			res.Run.Status, res.Run.Reason, logOf(res.Run))
	}
	work := nodeState(t, res.Run, "steps.work")
	if work.Proposal == nil || work.Proposal.ProposalID == "" {
		t.Fatalf("work node recorded no proposal handle\nlog:\n%s", logOf(res.Run))
	}
	id := work.Proposal.ProposalID

	var reviewPrompt string
	for _, req := range res.Requests() {
		if strings.Contains(req.Prompt, "review the change") {
			reviewPrompt = req.Prompt
		}
	}
	if reviewPrompt == "" {
		t.Fatalf("no review dispatch reached the door; requests = %d", len(res.Requests()))
	}
	if !strings.Contains(reviewPrompt, "--- SEALED PROPOSAL DIFF ("+id+") ---") {
		t.Errorf("review prompt does not carry the sealed diff header for %s:\n%s", id, reviewPrompt)
	}
	if !strings.Contains(reviewPrompt, "+from the sub-agent") {
		t.Errorf("review prompt does not carry the sealed diff body:\n%s", reviewPrompt)
	}
	if !strings.Contains(reviewPrompt, "change.txt") {
		t.Errorf("review prompt does not carry the changed-file list:\n%s", reviewPrompt)
	}
}

// TestIncludeDiffUnknownProposalRefusedAtDoor is the other half: an id the
// registry cannot resolve is a door refusal, not a dispatch with a header over
// nothing. A workflow must never run a reviewer on a diff it could not read.
func TestIncludeDiffUnknownProposalRefusedAtDoor(t *testing.T) {
	y := strings.Replace(specHead, "%s", "include-diff-ghost", 1) + `  params:
    ghost: {type: string, required: true}
  steps:
    - id: review
      kind: delegate
      role: code-reviewer
      lane: report
      include_diff: "{{ params.ghost }}"
      prompt: review the change
`
	env := retainedEnv(t, nil)
	disp := 0
	env.Runner = func(ctx context.Context, prompt string, _ jobs.SubAgentParams) (string, error) {
		disp++
		return `{"verdict":"pass"}`, nil
	}

	res, err := Execute(context.Background(), Options{
		Graph:    graphFromYAML(t, y),
		Params:   map[string]any{"ghost": "proposal:ghost"},
		Runner:   env.Runner,
		Retained: env,
	})
	log := logOf(res.Run)
	if err == nil && res.Run.Status == exec.RunSucceeded {
		t.Fatalf("run succeeded on an unresolvable include_diff; log:\n%s", log)
	}
	if disp != 0 {
		t.Errorf("sub-agent dispatched %d time(s) on an unresolvable include_diff, want 0", disp)
	}
	if !strings.Contains(log, "proposal:ghost") {
		t.Errorf("failure does not name the unresolvable proposal id; log:\n%s", log)
	}
}
