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
// Budget: the registry hands back the FULL sealed text
// (dispatch.ProposalRegistry.ReviewDiff → p.reviewDiff()). That is the proposal
// tool's read and it does not clip, so the tool can page every byte of a large
// diff (yaah-9w01). This door is a different consumer with a different
// constraint: it pastes the diff into a REVIEWER'S PROMPT, so it must not
// inherit whatever size the sealing lane happened to retain. No lane promises a
// bound this door can rest on — the worktree lane keeps up to the kernel's
// DefaultDiffCap (1 MiB) only because yaah sets no DiffCap, and the container
// lane's captured review is clipped at gitDeltaMaxReviewBytes (4 MiB) — so the
// door bounds the appendix itself (sealedDiffAppendixMaxBytes) and, when the
// bound bites, states what it withheld and how to page it: the envelope's
// bounded + total + route + marker form. Nothing is lost — the withheld bytes
// are the sealed diff the registry still holds, retrievable through `proposal
// show` with `diff_offset`/`diff_limit` (as far as the lane retained it).
//
// Refusal is reserved for what would be a silently blind dispatch: an
// `include_diff` that renders empty, that interpolates a value the door cannot
// dereference, that is asked of a run with no retained registry, or that names
// a proposal the registry no longer holds (unknown or already settled).

import (
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/reportpage"
	"github.com/goatherdai/yaah/internal/textclip"
	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/goatherdai/yaah/internal/workflow/ir"
)

// diffHeader is the line the appended section opens with. It names the proposal
// so a transcript can be read back to the id the settlement will consume.
const diffHeader = "\n\n--- SEALED PROPOSAL DIFF (%s) ---\n"

// sealedDiffAppendixMaxBytes bounds the sealed diff this door appends to a
// reviewer's prompt: 512 KiB. Three constraints set it.
//
//   - A prompt is not an artifact. This is the last seam before a model call, so
//     it holds less than either lane retains: the kernel keeps a worktree diff
//     up to DefaultDiffCap (1 MiB) and the container lane clips its review at
//     gitDeltaMaxReviewBytes (4 MiB). Neither is a prompt budget.
//   - It must be LIVE, not decoration. A budget at or above the 1 MiB the seal
//     retains could never bite on a worktree proposal — the kernel's cap would
//     always cut first — so the door would ship a bound that bounds nothing.
//     512 KiB is the largest round number strictly under that cap, which is also
//     why it is deliberately NOT gitDeltaMaxReviewBytes: matching 4 MiB would
//     bound only the container lane, and only a few bytes into its marker.
//   - It must stay generous. 512 KiB is ~10k lines of diff: several times the
//     envelope's display head window (dispatch.diffHeadBytes, a preview), because
//     a reviewer argues about the change rather than previewing it.
//
// What it cuts is not lost: the registry still holds the sealed diff, and the
// marker names the `proposal show` route that pages the withheld bytes back —
// so the door bounds the PROMPT while `proposal show` remains the full read.
const sealedDiffAppendixMaxBytes = 512 << 10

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
	// The body is bounded AT THE DOOR: this text is going into a prompt, and no
	// sealing lane promises a size a prompt can rest on. A cut names what was
	// withheld and the route that pages it, so a reviewer is never shown a
	// fragment as if it were the whole change.
	bounded, cut := textclip.Bytes(diff, sealedDiffAppendixMaxBytes)
	b.WriteString(bounded)
	if cut {
		fmt.Fprintf(&b, sealedDiffAppendixMarker, len(bounded), len(diff),
			len(diff)-len(bounded), id, len(bounded), reportpage.MaxBytes)
	}
	if !strings.HasSuffix(bounded, "\n") {
		b.WriteString("\n")
	}
	return b.String(), nil
}

// sealedDiffAppendixMarker is the in-band marker a bounded appendix ends with.
// It states the omitted byte count, the total, and the `proposal show` diff
// paging route (diff_offset/diff_limit) that reaches the sealed text — the
// honest bounded + total + marker + route form, and the same wording family the
// dispatch envelope uses for a paged diff.
const sealedDiffAppendixMarker = "\n...[sealed diff truncated for the reviewer prompt: " +
	"showing bytes 0-%d of %d (%d bytes omitted); " +
	"retrieve more with proposal show {\"proposal_id\":%q,\"diff_offset\":%d,\"diff_limit\":%d}]"
