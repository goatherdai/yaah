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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/goatherdai/yaah/internal/workflow/ir"
)

// diffAwareRunner seals a proposal on the proposal lane and answers the report
// lane from a script. It keys on the prompt because that is what the door
// actually hands the lane; the diff section is the thing under test.
func diffAwareRunner(verdict string) jobs.TaskRunner {
	return func(ctx context.Context, _ jobs.SubAgentRun, prompt string, params jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		if strings.Contains(prompt, "--- SEALED PROPOSAL DIFF (") {
			return jobs.SubAgentResult{Text: verdict}, nil
		}
		return writeFileRunner("change.txt", "from the sub-agent\n")(ctx, jobs.SubAgentRun{}, prompt, params)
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
	env.Runner = func(ctx context.Context, _ jobs.SubAgentRun, prompt string, params jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		if strings.Contains(prompt, "--- SEALED PROPOSAL DIFF (") {
			return jobs.SubAgentResult{Text: `{"verdict":"pass","reasons":["read the bounded diff"]}`}, nil
		}
		return write(ctx, jobs.SubAgentRun{}, prompt, params)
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
	env.Runner = func(ctx context.Context, _ jobs.SubAgentRun, prompt string, _ jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		disp++
		return jobs.SubAgentResult{Text: `{"verdict":"pass"}`}, nil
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

// sealOnlySpec the first phase runs: one proposal-lane delegate, so the test
// has a real sealed proposal to show the fold.
const sealOnlySpec = `  on_abort: release_all
  steps:
    - id: work
      kind: delegate
      role: developer
      lane: proposal
      prompt: do the work
`

// aggregateIncludeDiffSpec is the smallest graph that reaches an aggregate's
// BODY through the door: one report-lane pass reading the sealed diff, and a
// summarize whose body delegate declares the same include_diff.
const aggregateIncludeDiffSpec = `  on_abort: release_all
  params:
    proposal_id:
      type: string
      required: true
  steps:
    - id: review
      kind: delegate
      role: code-reviewer
      lane: report
      include_diff: "{{ params.proposal_id }}"
      prompt: review the change
    - id: fold
      kind: aggregate
      needs: [review]
      inputs:
        - { from: steps.review.output }
      strategy: summarize
      body:
        kind: delegate
        role: meta-reviewer
        lane: report
        include_diff: "{{ params.proposal_id }}"
        prompt: fold the passes
`

// sealedAppendixOf returns the section the door appended to a rendered prompt,
// from the sealed-diff header to the end, or "" when nothing was appended.
func sealedAppendixOf(prompt string) string {
	if i := strings.Index(prompt, "--- SEALED PROPOSAL DIFF ("); i >= 0 {
		return prompt[i:]
	}
	return ""
}

// TestAggregateBodyIncludeDiffReachesThePrompt pins the aggregate half of the
// door (yaah-rkmw, yaah-j2in): a summarize aggregate's BODY is an ordinary node
// the scheduler dispatches (exec.Runs.instantiateCombineBody installs the body
// node under its own path), so an `include_diff` declared on the body delegate
// is resolved exactly as a pass's is — same binding, same sealed-diff appendix,
// same sealedDiffAppendixMaxBytes bound. Without this pin a fold can be told to
// verify a blocking claim while being shown only the pass reports, which is the
// workflow-side twin of the review_panel fold defect (yaah-xex7).
func TestAggregateBodyIncludeDiffReachesThePrompt(t *testing.T) {
	env := retainedEnv(t, nil)
	write := writeFileRunner("change.txt", "from the sub-agent\n")
	env.Runner = func(ctx context.Context, _ jobs.SubAgentRun, prompt string, params jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		if params.Role == "developer" {
			return write(ctx, jobs.SubAgentRun{}, prompt, params)
		}
		return jobs.SubAgentResult{Text: `{"verdict":"pass","findings":[],"summary":"folded"}`}, nil
	}

	// Phase one seals the proposal the fold will be shown; nothing settles it,
	// so it stays open for the door to read.
	seal, err := Execute(context.Background(), Options{
		Graph:    graphFromYAML(t, strings.Replace(specHead, "%s", "aggregate-diff-seal", 1)+sealOnlySpec),
		Runner:   env.Runner,
		Retained: env,
	})
	if err != nil {
		t.Fatalf("seal Execute: %v\nlog:\n%s", err, logOf(seal.Run))
	}
	work := nodeState(t, seal.Run, "steps.work")
	if work.Proposal == nil || work.Proposal.ProposalID == "" {
		t.Fatalf("work node recorded no proposal handle\nlog:\n%s", logOf(seal.Run))
	}
	id := work.Proposal.ProposalID

	res, err := Execute(context.Background(), Options{
		Graph:    graphFromYAML(t, strings.Replace(specHead, "%s", "aggregate-diff", 1)+aggregateIncludeDiffSpec),
		Params:   map[string]any{"proposal_id": id},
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

	var passPrompt, foldPrompt string
	for _, req := range res.Requests() {
		switch {
		case strings.Contains(req.Prompt, "review the change"):
			passPrompt = req.Prompt
		case strings.Contains(req.Prompt, "fold the passes"):
			foldPrompt = req.Prompt
		}
	}
	if passPrompt == "" {
		t.Fatalf("no pass dispatch reached the door; requests = %d", len(res.Requests()))
	}
	if foldPrompt == "" {
		t.Fatalf("no fold dispatch reached the door; requests = %d", len(res.Requests()))
	}
	if !strings.Contains(foldPrompt, "--- SEALED PROPOSAL DIFF ("+id+") ---") {
		t.Errorf("the fold's prompt does not carry the sealed diff header for %s:\n%s", id, foldPrompt)
	}
	if !strings.Contains(foldPrompt, "+from the sub-agent") {
		t.Errorf("the fold's prompt does not carry the sealed diff body:\n%s", foldPrompt)
	}
	if !strings.Contains(foldPrompt, "change.txt") {
		t.Errorf("the fold's prompt does not carry the changed-file list:\n%s", foldPrompt)
	}
	// Parity, not resemblance: one declaration means one appendix, byte for
	// byte, so a fold and its passes can never see different halves of the
	// same change.
	if got, want := sealedAppendixOf(foldPrompt), sealedAppendixOf(passPrompt); got == "" || got != want {
		t.Errorf("the fold's diff appendix differs from the pass's:\nfold: %q\npass: %q", got, want)
	}
	if strings.Contains(foldPrompt, "sealed diff truncated for the reviewer prompt") {
		t.Errorf("a small sealed diff was clipped at the door:\n%s", foldPrompt)
	}
}

// TestShippedCodeReviewPanelFoldSeesTheDiff pins the SHIPPED panel document
// (workflows/code-review-panel.yaml), the way pr_from_issue_test.go pins
// pr-from-issue: the meta_review aggregate's delegate body must declare
// include_diff, and it must be the SAME binding its five passes use. The fold
// is the one node told to verify a blocking claim, so it is the one node that
// must be shown the change; an edit that drops the declaration fails here
// instead of shipping a deciding vote over a diff the deciding model cannot
// see (yaah-j2in, the workflow-side twin of yaah-xex7).
func TestShippedCodeReviewPanelFoldSeesTheDiff(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "workflows", "code-review-panel.yaml"))
	if err != nil {
		t.Fatalf("read the shipped workflow: %v", err)
	}
	g := graphFromYAML(t, string(data))
	byPath := map[string]*ir.Node{}
	for _, n := range g.Steps {
		byPath[n.Path] = n
	}

	passes := []string{
		"review_functional",
		"review_maintainability",
		"review_interface",
		"review_functional_again",
		"review_maintainability_again",
	}
	want := ""
	for _, id := range passes {
		n := byPath["steps."+id]
		if n == nil {
			t.Fatalf("the shipped panel no longer declares %s", id)
		}
		if n.IncludeDiff == nil {
			t.Fatalf("%s declares no include_diff: a pass judges a change it cannot see", id)
		}
		if want == "" {
			want = n.IncludeDiff.Raw
			continue
		}
		if n.IncludeDiff.Raw != want {
			t.Errorf("%s include_diff = %q, want the first pass's %q", id, n.IncludeDiff.Raw, want)
		}
	}

	fold := byPath["steps.meta_review"]
	if fold == nil {
		t.Fatalf("the shipped panel no longer declares meta_review")
	}
	if fold.Kind != ir.KindAggregate {
		t.Fatalf("meta_review kind = %s, want aggregate", fold.Kind)
	}
	if len(fold.Body) != 1 {
		t.Fatalf("meta_review body has %d nodes, want exactly one delegate", len(fold.Body))
	}
	body := fold.Body[0]
	if body.Kind != ir.KindDelegate {
		t.Fatalf("meta_review body kind = %s, want delegate", body.Kind)
	}
	if body.IncludeDiff == nil {
		t.Fatalf("the fold declares no include_diff: it is told to verify a " +
			"blocking claim against code it was never shown; see the prompt's " +
			"\"Verify a blocking claim\" sentence")
	}
	if body.IncludeDiff.Raw != want {
		t.Errorf("the fold's include_diff = %q, want the passes' %q", body.IncludeDiff.Raw, want)
	}
}
