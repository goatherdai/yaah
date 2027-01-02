package host

// seed_host_test.go pins the door's half of `seed_from` (yaah-lsis): a
// proposal-lane delegate's binding is resolved to an id the registry holds OPEN,
// the dispatch actually starts in the source proposal's sealed world, and an id
// that names nothing open is refused before any sub-agent runs. Everything here
// runs against the real retained machinery — a temp git repo, real worktrees,
// real seals — with a scripted runner standing in for the model.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/workflow/exec"
)

const seedRepairSpec = `  on_abort: release_all
  steps:
    - id: work
      kind: delegate
      role: developer
      lane: proposal
      prompt: do the work
    - id: repair
      kind: delegate
      role: developer
      lane: proposal
      needs: [work]
      seed_from: "{{ steps.work.output.proposal_id }}"
      prompt: repair the change
    - id: release_work
      kind: settle
      needs: [repair]
      proposals: { from: steps.work.output, as_list: true }
      action: release
      on_empty: pass
    - id: land_repair
      kind: settle
      needs: [repair]
      proposals: { from: steps.repair.output, as_list: true }
      action: apply
      policy: three_way
      on_conflict: stop
      on_empty: fail
`

// TestSeedFromStartsRepairInSourceWorkspace is the acceptance half. A seeded
// dispatch is only useful if the child's world actually carries the source's
// sealed work, so the pin is behavioural rather than declarative: the repair's
// sub-agent reads the file the source sealed, and — because a threaded delta is
// measured against the source's basis — applying the repair lands BOTH files on
// the host tree.
func TestSeedFromStartsRepairInSourceWorkspace(t *testing.T) {
	y := strings.Replace(specHead, "%s", "seed-from", 1) + seedRepairSpec
	env := retainedEnv(t, nil)

	var seededSawSource bool
	env.Runner = func(ctx context.Context, _ jobs.SubAgentRun, prompt string, params jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		if !strings.Contains(prompt, "repair the change") {
			return writeFileRunner("change.txt", "from the sub-agent\n")(ctx, jobs.SubAgentRun{}, prompt, params)
		}
		if b, err := os.ReadFile(filepath.Join(params.Workdir, "change.txt")); err == nil {
			seededSawSource = strings.Contains(string(b), "from the sub-agent")
		}
		return writeFileRunner("repair.txt", "the repair\n")(ctx, jobs.SubAgentRun{}, prompt, params)
	}

	res, err := Execute(context.Background(), Options{
		Graph:    graphFromYAML(t, y),
		Params:   map[string]any{"task": "seed from"},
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
	sourceID := work.Proposal.ProposalID

	// The door, not the document, is what turns the template into a seed: the
	// request the repair dispatched must carry the source id.
	var seeded *jobs.SubAgentParams
	for _, req := range res.Requests() {
		if strings.Contains(req.Prompt, "repair the change") {
			p := req.Params
			seeded = &p
		}
	}
	if seeded == nil {
		t.Fatalf("no repair dispatch reached the door; requests = %d", len(res.Requests()))
	}
	if seeded.SeedFrom != sourceID {
		t.Errorf("repair dispatch seed_from = %q, want %q", seeded.SeedFrom, sourceID)
	}
	if !seededSawSource {
		t.Errorf("the seeded worktree did not carry the source proposal's sealed file %q", "change.txt")
	}
	// Cumulative delta: the repair's proposal is measured against the source's
	// basis, so applying it lands the source's work and its own.
	for _, name := range []string{"change.txt", "repair.txt"} {
		if _, statErr := os.Stat(filepath.Join(env.RepoPath, name)); statErr != nil {
			t.Errorf("applying the seeded repair did not land %s on the host tree: %v", name, statErr)
		}
	}
}

// TestSeedFromUnresolvableRefusedAtDoor is the other half: a binding whose
// source is not this run's steps is a door refusal, not a dispatch that
// silently starts on a fresh (or another run's) basis. The registry is
// session-scoped, so a params-sourced id could name another run's OPEN
// proposal and pass the lookup; the structural steps-only check refuses it
// before rendering (Robin on PR #590). A workflow must never claim to continue
// work it could not seed.
func TestSeedFromUnresolvableRefusedAtDoor(t *testing.T) {
	y := strings.Replace(specHead, "%s", "seed-from-ghost", 1) + `  params:
    ghost: {type: string, required: true}
  on_abort: release_all
  steps:
    - id: repair
      kind: delegate
      role: developer
      lane: proposal
      seed_from: "{{ params.ghost }}"
      prompt: repair the change
    - id: land_repair
      kind: settle
      needs: [repair]
      proposals: { from: steps.repair.output, as_list: true }
      action: release
      on_empty: pass
`
	env := retainedEnv(t, nil)
	disp := 0
	env.Runner = func(ctx context.Context, _ jobs.SubAgentRun, prompt string, params jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		disp++
		return writeFileRunner("repair.txt", "the repair\n")(ctx, jobs.SubAgentRun{}, prompt, params)
	}

	res, err := Execute(context.Background(), Options{
		Graph:    graphFromYAML(t, y),
		Params:   map[string]any{"ghost": "proposal:ghost"},
		Runner:   env.Runner,
		Retained: env,
	})
	log := logOf(res.Run)
	if err == nil && res.Run.Status == exec.RunSucceeded {
		t.Fatalf("run succeeded on an unresolvable seed_from; log:\n%s", log)
	}
	if disp != 0 {
		t.Errorf("sub-agent dispatched %d time(s) on an unresolvable seed_from, want 0", disp)
	}
	if !strings.Contains(log, "params.ghost") {
		t.Errorf("failure does not name the refused source; log:\n%s", log)
	}
	// The refusal must be the DOOR's, before anything asks the lane for a
	// world: `runtime_error` is a door malfunction with no envelope behind it,
	// while `dispatch_failed` would mean the request reached dispatch.Run and
	// was resolved there (which also means a world was provisioned first).
	repair := nodeState(t, res.Run, "steps.repair")
	if !strings.HasPrefix(repair.Reason, exec.ReasonRuntimeError) {
		t.Errorf("repair failed with reason %q, want a %s from the door; log:\n%s",
			repair.Reason, exec.ReasonRuntimeError, log)
	}
	if repair.Failures != 0 && len(res.Requests()) != 0 {
		t.Errorf("the door asked the lane for %d dispatch(es) on a refused seed", len(res.Requests()))
	}
}

// TestSeedFromReportLaneStaysDeclined keeps the boundary: a report dispatch has
// no world of its own to seed, so the binding is still declined rather than
// half-honored. The run reports the decline the way it reports every other
// unhonored binding.
func TestSeedFromReportLaneStaysDeclined(t *testing.T) {
	y := strings.Replace(specHead, "%s", "seed-from-report", 1) + `  params:
    ghost: {type: string, required: true}
  steps:
    - id: review
      kind: delegate
      role: code-reviewer
      lane: report
      seed_from: "{{ params.ghost }}"
      prompt: review the change
`
	env := retainedEnv(t, nil)
	env.Runner = func(_ context.Context, _ jobs.SubAgentRun, _ string, _ jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		return jobs.SubAgentResult{Text: `{"verdict":"pass"}`}, nil
	}

	res, err := Execute(context.Background(), Options{
		Graph:    graphFromYAML(t, y),
		Params:   map[string]any{"ghost": "proposal:ghost"},
		Runner:   env.Runner,
		Retained: env,
	})
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, logOf(res.Run))
	}
	var declined string
	for _, w := range res.Warnings {
		if strings.Contains(w, "steps.review: seed_from") {
			declined = w
		}
	}
	if declined == "" {
		t.Fatalf("report-lane seed_from was not reported as declined; warnings = %v", res.Warnings)
	}
	for _, req := range res.Requests() {
		if req.Params.SeedFrom != "" {
			t.Errorf("report-lane dispatch carried seed_from = %q, want none", req.Params.SeedFrom)
		}
	}
}

// TestSeedFromLiteralRefusedAtDoor pins the other structural half: a literal
// id has no steps source at all, so it could name any open proposal in the
// session — another run's work — and is refused before rendering, exactly like
// a params-sourced binding.
func TestSeedFromLiteralRefusedAtDoor(t *testing.T) {
	y := strings.Replace(specHead, "%s", "seed-from-literal", 1) + `  on_abort: release_all
  steps:
    - id: repair
      kind: delegate
      role: developer
      lane: proposal
      seed_from: "proposal:1234:1"
      prompt: repair the change
    - id: land_repair
      kind: settle
      needs: [repair]
      proposals: { from: steps.repair.output, as_list: true }
      action: release
      on_empty: pass
`
	env := retainedEnv(t, nil)
	disp := 0
	env.Runner = func(ctx context.Context, _ jobs.SubAgentRun, prompt string, params jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		disp++
		return writeFileRunner("repair.txt", "the repair\n")(ctx, jobs.SubAgentRun{}, prompt, params)
	}

	res, err := Execute(context.Background(), Options{
		Graph:    graphFromYAML(t, y),
		Runner:   env.Runner,
		Retained: env,
	})
	if err == nil && res.Run.Status == exec.RunSucceeded {
		t.Fatalf("run succeeded on a literal seed_from; log:\n%s", logOf(res.Run))
	}
	if disp != 0 {
		t.Errorf("sub-agent dispatched %d time(s) on a literal seed_from, want 0", disp)
	}
	repair := nodeState(t, res.Run, "steps.repair")
	if !strings.HasPrefix(repair.Reason, exec.ReasonRuntimeError) {
		t.Errorf("repair failed with reason %q, want a %s from the door; log:\n%s",
			repair.Reason, exec.ReasonRuntimeError, logOf(res.Run))
	}
}
