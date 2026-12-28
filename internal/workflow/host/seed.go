package host

// seed.go is the host door's half of `seed_from` (yaah-lsis).
//
// The dispatch layer has threaded dispatches since yaah-hxk3.7: `delegate
// (seed_from: <proposal id>)` starts a fresh role/prompt/toolset from the
// source proposal's sealed workspace, with its delta measured against the
// source's recorded basis (internal/dispatch/retained_run.go, resolveThreadSeed).
// What no workflow could reach was the id: a document's `seed_from` is a
// template over run state, so between the document and `dispatch.Run` something
// had to turn `steps.repair_from.output.proposal_id` into an id. The door is
// that something — it already holds the session's retained registry for
// `include_diff` (diff.go) and for settlement.
//
// So a proposal-lane node that declares `seed_from` gets the id its template
// resolves to, checked against the registry, and the dispatch starts from that
// proposal's sealed work. The checks are the same class as include_diff's, for
// the same reason: a seed the door cannot resolve would dispatch a sub-agent on
// the WRONG basis (or, worse, on a fresh one) while the author believed it was
// continuing earlier work, and nothing downstream could tell.
//
//   - the binding must render at the dispatch's own scope snapshot, so the id
//     cannot change under the dispatch;
//   - it must render to a non-empty id (an empty one is a template reading a
//     field that never existed, not a request to start fresh);
//   - the registry must hold the proposal OPEN. `Has` is exactly that question
//     and it consumes nothing: seeding leaves the source open — the run still
//     owes it a settlement, and `settle` consumes exactly once — unlike
//     `continue_from`, which supersedes its source. An id the registry cannot
//     resolve is either unknown or already settled; both make the same seed
//     impossible and neither can be repaired at dispatch time.
//
// Same-run is a DOCUMENT fact, not a registry one: the registry is
// session-scoped and a proposal records no run id, so the door cannot tell one
// run's proposals from another's by lookup. It enforces the guarantee
// STRUCTURALLY instead: every reference in the binding must be rooted in this
// run's steps, so an id it renders names a proposal this run sealed. A
// `params.<x>`, item, index, run, or literal source could name a proposal the
// run never sealed — another run's open proposal in the same session — and is
// refused at the door before rendering (Robin on PR #590).
//
// seed_mode is not on the door's surface: the IR has no field for it, so a
// seeded dispatch here means the default (`workspace`), which is the one a
// repair wants — the sealed work, not the finished conversation.
//
// The other two threading bindings stay declined. `continue_from` re-runs a
// consumed proposal and owns settlement semantics a workflow node does not
// state; `fork_from` branches one proposal into several, which is a decision
// for a human, not for a scheduler mid-run.

import (
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/goatherdai/yaah/internal/workflow/ir"
)

// sealedSeed resolves a node's seed_from binding to the open proposal id its
// dispatch starts from. An empty answer means the node declares none, or
// declares one on a lane the door does not thread (seedDeclined names it).
func (rt *Runtime) sealedSeed(d exec.Dispatch, lane dispatch.Lane) (string, error) {
	tpl := d.Node.SeedFrom
	if tpl == nil || lane != dispatch.LaneProposal {
		return "", nil
	}
	// The same-run guarantee is structural: every reference must be rooted in
	// this run's steps. A params/item/index/run or literal source could name a
	// proposal this run never sealed — the registry is session-scoped, so an
	// open proposal from another run would pass the lookup below — and is
	// refused here, before rendering.
	if len(tpl.Refs) == 0 {
		return "", fmt.Errorf(
			"workflow/host: node %s seed_from is a literal; name this run's proposal through a steps.* binding, so the seed cannot reach another run's work",
			d.Node.Path)
	}
	for _, ref := range tpl.Refs {
		if ref.Root != ir.RootSteps {
			return "", fmt.Errorf(
				"workflow/host: node %s seed_from reads %s; only steps.* sources are allowed, so the seed names a proposal this run sealed rather than another run's open proposal in the same session",
				d.Node.Path, ref.String())
		}
	}
	if rt.Retained == nil || rt.Retained.Proposals == nil {
		return "", fmt.Errorf(
			"workflow/host: node %s declares seed_from but no retained proposal runtime is configured; there is no registry to resolve the source proposal in",
			d.Node.Path)
	}
	// Rendered against the same start-time snapshot the prompt and include_diff
	// are rendered from, and under the same options: a preview of an id is not
	// an id, and this door has no dereference.
	res, err := tpl.Render(d.Scope, ir.RenderOptions{HandleThreshold: 1 << 20, PreviewBytes: 32 << 10})
	if err != nil {
		return "", fmt.Errorf("workflow/host: node %s seed_from: %w", d.Node.Path, err)
	}
	if len(res.Handles) > 0 {
		return "", fmt.Errorf(
			"workflow/host: node %s seed_from interpolates a value over the %d-byte prompt budget: %s; the door has no dereference",
			d.Node.Path, 1<<20, res.Handles[0].Ref.String())
	}
	id := strings.TrimSpace(res.Text)
	if id == "" {
		return "", fmt.Errorf(
			"workflow/host: node %s seed_from renders empty; name one open proposal id, or drop the declaration",
			d.Node.Path)
	}
	if !rt.Retained.Proposals.Has(id) {
		return "", fmt.Errorf(
			"workflow/host: node %s seed_from names proposal %q, which this run's registry does not hold open (unknown, or already settled); a seeded dispatch must start from an open proposal, and the source stays open for its own settlement",
			d.Node.Path, id)
	}
	return id, nil
}
