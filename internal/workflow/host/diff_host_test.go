package host

// diff_host_test.go pins include_diff end to end (yaah-rkmw): the door resolves
// a report-lane delegate's declaration to a sealed proposal id, appends THAT
// proposal's diff to the rendered prompt, and refuses to dispatch at all when
// the id names nothing the registry holds. Everything here runs against the real
// retained machinery — a temp git repo, a real worktree, a real seal — with a
// scripted runner standing in for the model, so no provider is called.

import (
	"context"
	"fmt"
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
	// A diff that fits the door budget is carried whole: no marker, no route.
	// The bound exists for a diff that would otherwise be an unbounded prompt,
	// not as a display clip on an ordinary change.
	if strings.Contains(reviewPrompt, "sealed diff truncated for the reviewer prompt") {
		t.Errorf("a small sealed diff was clipped at the door:\n%s", reviewPrompt)
	}
}

// oversizedDiffTail is the last line the oversized fixture writes. It sits at
// the very end of the sealed diff, so finding it in a reviewer's prompt means
// the door carried the whole unbounded change.
const oversizedDiffTail = "TAIL-SENTINEL-must-not-reach-the-prompt"

// TestIncludeDiffOversizedDiffIsBoundedAtTheDoor is the regression pin for the
// one thing the door can do that the registry deliberately no longer does:
// bound. ReviewDiff returns the FULL sealed diff, because `proposal show` pages
// it; this door pastes that diff into a reviewer's PROMPT, so an oversized
// proposal must arrive as a bounded head plus a marker naming the omitted bytes
// and the paging route — never as an unbounded prompt and never as a fragment
// that reads like the complete change.
//
// The fixture is sized between the door budget and the kernel's own seal cap
// (DefaultDiffCap, 1 MiB), so the SEAL retains the diff whole and the cut this
// test observes can only be the door's.
func TestIncludeDiffOversizedDiffIsBoundedAtTheDoor(t *testing.T) {
	y := strings.Replace(specHead, "%s", "include-diff-huge", 1) + includeDiffSpec
	// One line per repeat, so git renders a new-file diff a little larger than
	// the content itself: comfortably past the door budget, still under the cap.
	line := "0123456789abcdef0123456789abcdef\n"
	content := strings.Repeat(line, 3*sealedDiffAppendixMaxBytes/2/len(line)) + oversizedDiffTail + "\n"

	env := retainedEnv(t, nil)
	// The fixture writes the oversized change on the proposal lane and answers
	// the report lane from a script (no provider is called).
	write := writeFileRunner("change.txt", content)
	env.Runner = func(ctx context.Context, prompt string, params jobs.SubAgentParams) (string, error) {
		if strings.Contains(prompt, "--- SEALED PROPOSAL DIFF (") {
			return `{"verdict":"pass","reasons":["read the bounded diff"]}`, nil
		}
		return write(ctx, prompt, params)
	}

	res, err := Execute(context.Background(), Options{
		Graph:    graphFromYAML(t, y),
		Params:   map[string]any{"task": "review"},
		Runner:   env.Runner,
		Retained: env,
	})
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, logOf(res.Run))
	}

	var reviewPrompt string
	for _, req := range res.Requests() {
		if strings.Contains(req.Prompt, "review the change") {
			reviewPrompt = req.Prompt
		}
	}
	if reviewPrompt == "" {
		t.Fatalf("no review dispatch reached the door; requests = %d", len(res.Requests()))
	}

	// The bound: the appendix cannot carry the whole change, so the prompt stays
	// near the door budget instead of growing with the proposal.
	const slack = 16 << 10 // header, files line, the caller's prompt, the marker
	if len(reviewPrompt) > sealedDiffAppendixMaxBytes+slack {
		t.Errorf("review prompt is %d bytes, want <= %d: the door did not bound the sealed diff",
			len(reviewPrompt), sealedDiffAppendixMaxBytes+slack)
	}
	if len(content) > sealedDiffAppendixMaxBytes && len(reviewPrompt) >= len(content) {
		t.Errorf("review prompt (%d bytes) is as large as the sealed change (%d bytes): unbounded",
			len(reviewPrompt), len(content))
	}
	if strings.Contains(reviewPrompt, oversizedDiffTail) {
		t.Errorf("the tail of an oversized sealed diff reached the reviewer's prompt: the appendix is unbounded")
	}
	// The seal kept the whole change (this fixture fits its cap), so the cut
	// above is the door's, not the kernel's.
	if strings.Contains(reviewPrompt, "goatherd: diff truncated") {
		t.Fatalf("the fixture hit the kernel's seal cap instead of the door budget; the door was never exercised")
	}
	// What it kept is the real head of the diff, not a substitute.
	if !strings.Contains(reviewPrompt, "+"+line) {
		t.Errorf("the bounded appendix does not carry the head of the sealed diff:\n%.400s", reviewPrompt)
	}
	// And what it withheld is stated, with a route to it.
	if !strings.Contains(reviewPrompt, "sealed diff truncated for the reviewer prompt") {
		t.Errorf("a bounded appendix carries no truncation marker:\n%s", headOf(reviewPrompt, 400))
	}
	if !strings.Contains(reviewPrompt, "bytes omitted") {
		t.Errorf("the truncation marker does not state how much was omitted")
	}
	work := nodeState(t, res.Run, "steps.work")
	if work.Proposal == nil || work.Proposal.ProposalID == "" {
		t.Fatalf("work node recorded no proposal handle\nlog:\n%s", logOf(res.Run))
	}
	route := fmt.Sprintf(`retrieve more with proposal show {"proposal_id":%q,"diff_offset":`, work.Proposal.ProposalID)
	if !strings.Contains(reviewPrompt, route) {
		t.Errorf("the truncation marker does not name the `proposal show` diff paging route %q", route)
	}
	// The route points at the byte the door stopped at, so a page continues
	// exactly where the appendix ends.
	if !strings.Contains(reviewPrompt, fmt.Sprintf(`"diff_offset":%d`, sealedDiffAppendixMaxBytes)) {
		t.Errorf("the route does not resume at the door budget (%d bytes); the paged read would skip or repeat text",
			sealedDiffAppendixMaxBytes)
	}
}

// headOf returns at most n bytes of s, for a failure message that does not
// print a megabyte of prompt.
func headOf(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n...(truncated for the failure message)"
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
