package host

// diff.go is the host door's half of `include_diff` (yaah-rkmw).
//
// The problem it solves is structural, not cosmetic. A workflow that reviews a
// proposal dispatches the reviewer on the REPORT lane: the proposal lane's
// worktree belongs to whoever sealed it, a report dispatch gets a clean world
// of its own, it holds no proposal tool, and its file tools refuse paths
// outside that world. So the reviewer cannot reach the change it is asked to
// judge, and its verdict gates a settlement — a blind reviewer with a deciding
// vote.
//
// The door is the one party that can fix it without moving the sub-agent's tool
// surface: it already holds the session's retained registry, and the registry
// can hand back the sealed diff by id. So a node that declares `include_diff`
// gets that diff appended to its rendered prompt, under a header that names the
// proposal — an EXPLICIT declaration with one meaning, never a silent second
// meaning for seed_from (which stays refused on this lane: a report dispatch
// cannot be seeded with a worktree it does not have).
//
// Budget: the diff arrives already clipped to the review budget the
// `proposal show` envelope uses (dispatch.ProposalRegistry.ReviewDiff →
// clipDiff: retainedDiffMaxLines plus substrate's dropped-bytes marker). The
// door chooses clip-with-notice over refusal here, deliberately: an oversized
// proposal is still reviewable, and the marker states exactly what was dropped,
// which is the same honesty the prompt renderer applies to oversized
// interpolations (it refuses those because a cut instruction is
// indistinguishable from a complete one; a cut diff says it was cut).
//
// Refusal is reserved for what would be a silently blind dispatch: an
// `include_diff` that renders empty, that interpolates a value the door cannot
// dereference, that is asked of a run with no retained registry, or that names
// a proposal the registry no longer holds (unknown or already settled).

import (
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/goatherdai/yaah/internal/workflow/ir"
)

// diffHeader is the line the appended section opens with. It names the proposal
// so a transcript can be read back to the id the settlement will consume.
const diffHeader = "\n\n--- SEALED PROPOSAL DIFF (%s) ---\n"

// sealedDiffAppendix renders a node's include_diff binding into the section
// appended to its prompt.
func (rt *Runtime) sealedDiffAppendix(d exec.Dispatch) (string, error) {
	tpl := d.Node.IncludeDiff
	if tpl == nil {
		return "", nil
	}
	if rt.Retained == nil || rt.Retained.Proposals == nil {
		return "", fmt.Errorf(
			"workflow/host: node %s declares include_diff but no retained proposal runtime is configured; the sealed diff cannot be read",
			d.Node.Path)
	}
	// The binding is a template, rendered against the same start-time snapshot
	// the prompt was rendered from, so the id it names cannot change under the
	// dispatch. Handles are refused for the same reason the prompt refuses
	// them: this door has no dereference, and a previewed proposal id is not an
	// id.
	res, err := tpl.Render(d.Scope, ir.RenderOptions{HandleThreshold: 1 << 20, PreviewBytes: 32 << 10})
	if err != nil {
		return "", fmt.Errorf("workflow/host: node %s include_diff: %w", d.Node.Path, err)
	}
	if len(res.Handles) > 0 {
		return "", fmt.Errorf(
			"workflow/host: node %s include_diff interpolates a value over the %d-byte prompt budget: %s; the door has no dereference",
			d.Node.Path, 1<<20, res.Handles[0].Ref.String())
	}
	id := strings.TrimSpace(res.Text)
	if id == "" {
		return "", fmt.Errorf(
			"workflow/host: node %s include_diff renders empty; name one sealed proposal id, or drop the declaration",
			d.Node.Path)
	}
	diff, files, err := rt.Retained.Proposals.ReviewDiff(id)
	if err != nil {
		return "", fmt.Errorf("workflow/host: node %s include_diff: %w", d.Node.Path, err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, diffHeader, id)
	if len(files) > 0 {
		fmt.Fprintf(&b, "files: %s\n", strings.Join(files, ", "))
	}
	if strings.TrimSpace(diff) == "" {
		// A proposal that sealed no textual change is stated, not disguised as
		// an absent section: a reviewer told "the diff is above" with nothing
		// above would read it as a truncated prompt.
		b.WriteString("(the proposal sealed no textual diff)\n")
		return b.String(), nil
	}
	b.WriteString(diff)
	if !strings.HasSuffix(diff, "\n") {
		b.WriteString("\n")
	}
	return b.String(), nil
}
