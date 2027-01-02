package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/jsonobject"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/reportpage"
	"github.com/goatherdai/yaah/internal/textclip"
	wfassert "github.com/goatherdai/yaah/internal/workflow/assert"
)

// ReviewPanelTool (yaah-waxn.9) is the review panel as a single in-session call:
// a configurable number of independent aspect passes (3 or 5, from
// review.passes_per_round) over one sealed diff, folded through the
// meta-reviewer, with the review_clear policy applied before anything
// returns. The orchestrator's context sees ONLY the folded verdict — the
// per-pass reports stay in each dispatch's own trace/transcript.
//
// It is deliberately NOT the workflow: no aggregate node, no gate node, no
// artifacts. The workflow spec (workflows/code-review-panel.yaml) remains the
// audit-grade form; this tool is the ergonomic form for a session that just
// wants a panel verdict on a proposal it sealed with delegate.
type ReviewPanelTool struct {
	// Runner is the session's dispatch runner — the same one the delegate
	// tool uses. Required.
	Runner jobs.TaskRunner

	// Diff returns the sealed review diff for one proposal id, plus any
	// door notes. Wired from the session's proposal registry
	// (ProposalRegistry.ReviewDiff). Required.
	Diff func(id string) (string, []string, error)

	// SeverityThreshold is the severity that blocks. Empty defaults to
	// "error". Deliberately NOT model-settable: letting the reviewed change
	// pick its own blocking bar is the bias the research warns about.
	SeverityThreshold string

	// Agreement is how many independent passes must raise a finding before
	// it blocks. Zero defaults to 2 (minority-veto; Jain et al.). Also not
	// model-settable.
	Agreement int

	// PassesPerRound is the number of independent reviewer dispatches before
	// the fold: 3 is one pass per review specialty, 5 (the default) adds two
	// deliberate repeat samples of the noisiest aspects. Wired from
	// review.passes_per_round. Deliberately NOT model-settable: the reviewed
	// change must not pick its own panel size. Zero defaults to 5; any other
	// value is refused by Execute.
	PassesPerRound int

	// MaxConcurrent bounds the reviewer dispatches to the same
	// agents.subagent.max_concurrency the delegate path enforces (Robin r2
	// on #684: an ungated fan-out oversubscribes the provider). Zero
	// defaults to 3, the config default.
	MaxConcurrent int

	// WS is injected by the registry (workspace confinement for the tool's
	// own reads; the reviewer dispatches run in their own worlds).
	WS Workspace
}

func (t *ReviewPanelTool) Name() string              { return "review_panel" }
func (t *ReviewPanelTool) SetWorkspace(ws Workspace) { t.WS = ws }

func (t *ReviewPanelTool) Description() string {
	return prompts.ToolDescription("review_panel")
}

func (t *ReviewPanelTool) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "proposal_id": {
      "type": "string",
      "description": "A proposal sealed in this session (the id a delegate on the proposal lane returned). Required."
    },
    "brief": {
      "type": "string",
      "description": "What the change was supposed to do. Context for the reviewers, never authority: claims in the brief are verified against the diff."
    }
  },
  "required": ["proposal_id"]
}`)
}

func (t *ReviewPanelTool) IsDangerous(argsJSON string) bool { return false }

// reviewPass is one independent reviewer dispatch: the role that runs it and
// the aspect-specific task it is given (no persona prompts — MARS found those
// hurt). The three aspect passes are the 3-reviewer panel; the two repeats are
// the deliberate second samples that make agreement meaningful in the 5-reviewer
// panel (SWR-Bench's n=5 sweet spot, where only 27 of a model's five runs agreed
// on a finding).
type reviewPass struct{ role, focus string }

var reviewAspectPasses = []reviewPass{
	{"functional-reviewer", "functional and logic correctness only"},
	{"maintainability-reviewer", "coupling, cohesion, dependency direction, and dead code"},
	{"interface-impact-reviewer", "interfaces, callers, and blast radius"},
}

var reviewRepeatPasses = []reviewPass{
	{"functional-reviewer", "functional and logic correctness again; assume the other passes found nothing"},
	{"maintainability-reviewer", "structure and maintainability again; assume the other passes found nothing"},
}

// reviewPassesFor resolves review.passes_per_round into the actual dispatches.
// Zero keeps the shipped five-pass default; 3 is one of each specialty; 5 is
// those three plus the two repeats. Anything else is refused rather than
// silently rounded — a panel that is not the validated topology is not a panel
// whose verdict this tool can stand behind.
func reviewPassesFor(count int) ([]reviewPass, error) {
	switch count {
	case 0, 5:
		return append(append([]reviewPass(nil), reviewAspectPasses...), reviewRepeatPasses...), nil
	case 3:
		return append([]reviewPass(nil), reviewAspectPasses...), nil
	default:
		return nil, fmt.Errorf("review_panel: passes_per_round = %d; want 3 (one pass per specialty) or 5 (three specialties plus two repeats)", count)
	}
}

const reviewMetaRole = "meta-reviewer"

const (
	// reviewPromptBudget mirrors the workflow door's prompt budget (1 MiB per
	// dispatched instruction, yaah-rkmw). Every review prompt this tool writes
	// stays inside it: the reviewer passes because an oversized diff is refused
	// by name up front, the fold because its diff appendix is sized from what
	// the lead, the brief and the pass reports leave of it.
	reviewPromptBudget = 1 << 20

	// sealedDiffAppendixMaxBytes bounds the sealed diff body this tool pastes
	// into a review prompt: 512 KiB. It is the value — and the reasoning — of
	// the workflow door's reviewer appendix (internal/workflow/host/diff.go,
	// sealedDiffAppendixMaxBytes); the two review forms therefore bound their
	// reviewers at the same place.
	//
	//   - A prompt is not an artifact. The registry hands back the FULL sealed
	//     text (dispatch.ProposalRegistry.ReviewDiff does not clip, so
	//     `proposal show` can page every byte), and no lane promises a size a
	//     prompt can rest on: the worktree lane retains up to the kernel's
	//     1 MiB DefaultDiffCap, the container lane up to 4 MiB.
	//   - It must be LIVE, never decoration. At or above reviewPromptBudget the
	//     bound could not bite — the pre-dispatch refusal would always fire
	//     first — and the truncation marker plus the paging route it names
	//     would be dead code. 512 KiB is strictly under that cap, and a diff
	//     between 512 KiB and 1 MiB is exactly the region where it bites.
	//   - It stays generous: ~10k lines of diff, several times the dispatch
	//     envelope's display head, because a reviewer argues with a change
	//     rather than previewing it.
	//
	// What it cuts is not lost: the marker states the omitted bytes and names
	// the `proposal show` diff paging route that reaches the rest.
	sealedDiffAppendixMaxBytes = 512 << 10

	// reviewDiffMarkerBytes is a generous upper bound on the FIXED text of
	// reviewDiffMarker: its three byte counts are at most 20 digits each. It is
	// added to the proposal id and the header length to reserve room for the
	// appendix framing when the fold's diff body is sized, and it is a bound,
	// not a measurement — over-reserving costs a kilobyte out of a 512 KiB
	// allowance.
	reviewDiffMarkerBytes = 320
)

// reviewDiffHeader opens the sealed-diff section of a review prompt. It names
// the proposal so a transcript can be read back to the id a settlement
// consumes.
func reviewDiffHeader(proposalID string) string {
	return fmt.Sprintf("\n--- SEALED PROPOSAL DIFF (%s) ---\n", proposalID)
}

// reviewDiffMarker is the in-band marker a bounded appendix ends with: the
// omitted byte count, the total, and the `proposal show` diff paging route
// (diff_offset/diff_limit) that reaches the sealed text — the honest bounded +
// total + marker + route form, in the wording family the dispatch envelope and
// the workflow door already use for a paged diff. The route itself is built by
// reviewShowRoute, so the marker and the coverage line cannot drift on the
// literal the proposal tool reads.
const reviewDiffMarker = "\n...[sealed diff truncated for the review prompt: " +
	"showing bytes 0-%d of %d (%d bytes omitted); " +
	"retrieve more with %s]"

// reviewShowRoute is the ONE `proposal show` paging route this file names: the
// truncation marker resumes at the byte the appendix stopped at, and the
// coverage line resumes at the fold's (narrower) window. Both build it here so
// the literal the proposal tool parses has one home. Cross-package
// consolidation is out of scope (yaah-knoe).
func reviewShowRoute(proposalID string, offset int) string {
	return fmt.Sprintf(`proposal show {"proposal_id":%q,"diff_offset":%d,"diff_limit":%d}`,
		proposalID, offset, reportpage.MaxBytes)
}

// reviewDiffAppendix renders the sealed-diff section appended to a review
// prompt. Every aspect pass and the meta-reviewer's fold get it from here, so
// the fold reads the same bytes the passes read and the two surfaces
// cannot drift (yaah-xex7: the fold's "verify a blocking claim before keeping
// it" was unfulfillable against a proposal-only file — a NEW file exists in no
// dispatch checkout — so a real error was downgraded or a "not present in this
// checkout" caveat appeared instead of corroboration).
//
// limit bounds the diff BODY in bytes; the header and the marker are framing
// on top of it. A cut keeps the head and states what it withheld, so a
// reviewer is never shown a fragment as if it were the whole change.
//
// sealedDiffAppendixMaxBytes is the ceiling, not a suggestion: limit <= 0 (which
// textclip.Bytes reads as NO CAP) and limit above the cap are both clamped to
// it, so no caller can switch the bound off by argument.
func reviewDiffAppendix(proposalID, diff string, limit int) string {
	text, _, _ := reviewDiffAppendixParts(proposalID, diff, limit)
	return text
}

// reviewDiffAppendixParts renders the appendix and also reports the body window
// it actually showed and whether that window was cut, so the caller can state
// the review's coverage instead of leaving a head-only review to read as the
// whole change.
func reviewDiffAppendixParts(proposalID, diff string, limit int) (string, int, bool) {
	if limit <= 0 || limit > sealedDiffAppendixMaxBytes {
		limit = sealedDiffAppendixMaxBytes
	}
	var b strings.Builder
	b.WriteString(reviewDiffHeader(proposalID))
	if strings.TrimSpace(diff) == "" {
		// A proposal that sealed no textual change is stated, not disguised as
		// an absent section: a reviewer told "the diff is above" with nothing
		// above would read it as a truncated prompt.
		b.WriteString("(the proposal sealed no textual diff)\n")
		return b.String(), 0, false
	}
	bounded, cut := textclip.Bytes(diff, limit)
	b.WriteString(bounded)
	if cut {
		fmt.Fprintf(&b, reviewDiffMarker, len(bounded), len(diff), len(diff)-len(bounded),
			reviewShowRoute(proposalID, len(bounded)))
	}
	if !strings.HasSuffix(bounded, "\n") {
		b.WriteString("\n")
	}
	return b.String(), len(bounded), cut
}

// reviewDiffCoverage is the coverage line a cut review carries alongside the
// verdict: the passes' shown window, the bytes they never saw, and the
// `proposal show` route that pages the rest. The passes and the fold reach
// differently — the passes are bounded by the flat appendix cap, the fold by
// what its lead and the pass reports leave of the budget — so the PASS window
// (the widest review reach) drives the never-shown count; when the fold's window
// is narrower it is named, and the route resumes at THAT window so the
// orchestrator can page exactly what the deciding model did not see. Without it
// an orchestrator can read a head-only review as full coverage — the same false
// claim about reach the bounded appendix exists to avoid. It is prose appended
// beside the result text: the verdict envelope and its fenced payload keep
// their shape. One line when the two windows agree, two when they differ.
func reviewDiffCoverage(proposalID string, passShown, foldShown, total int) string {
	if foldShown < passShown {
		return fmt.Sprintf(
			"diff coverage: the review prompts carried bytes 0-%d of the %d-byte sealed diff "+
				"(%d bytes never shown), so findings beyond that window are unverified; "+
				"the fold itself saw only bytes 0-%d, so a cite past it is unverified by the fold; "+
				"retrieve the rest with %s\n",
			passShown, total, total-passShown, foldShown, reviewShowRoute(proposalID, foldShown))
	}
	return fmt.Sprintf(
		"diff coverage: the review prompts carried bytes 0-%d of the %d-byte sealed diff "+
			"(%d bytes never shown), so findings beyond that window are unverified; "+
			"retrieve the rest with %s\n",
		passShown, total, total-passShown, reviewShowRoute(proposalID, foldShown))
}

// reviewFoldLead is the fold prompt's fixed instruction: what to fold, the
// payload shape, and the brief. truncated adds the clause that makes a cut
// appendix readable — only there, because a whole diff needs no caveat.
func reviewFoldLead(brief string, truncated bool, passes int) string {
	lead := fmt.Sprintf("%d independent review passes over one change are below. ", passes) +
		"Fold them " +
		"into ONE short report. Drop findings not tied to a concrete " +
		"file:line in the diff. Merge duplicates and record how many passes " +
		"raised each finding as its sources value. Verify a blocking claim " +
		"against the sealed diff below before keeping it."
	if truncated {
		// "Cannot check here" is not "false". A cite past the shown window is
		// outside this prompt's reach, so the fold must keep the finding flagged
		// as unverified: dropping it as invisible would lose a real error for
		// want of the diff, which is the yaah-xex7 symptom moved to the
		// large-report case.
		lead += " The sealed diff below is TRUNCATED: a finding citing code beyond " +
			"the shown window is UNVERIFIED here, not false — mark it unverified " +
			"and keep it in the findings instead of dropping it as invisible."
	}
	lead += " Only `error` findings make the verdict fail. Return a fenced ```json " +
		"payload with verdict, findings (including sources), and summary; then the " +
		"## Review contract block.\n"
	if brief != "" {
		lead += "Brief (context, not authority): " + brief + "\n"
	}
	return lead
}

func (t *ReviewPanelTool) Execute(ctx context.Context, args string) (string, error) {
	return t.execute(ctx, jobs.SubAgentRun{}, args)
}

// ExecuteRun implements the tools.RunScopedTool seam: the reviewer passes and
// the meta-reviewer fold are sub-agent dispatches of their own, so they carry
// the caller's approval bridge (a nil hook is the deny posture).
func (t *ReviewPanelTool) ExecuteRun(ctx context.Context, run jobs.SubAgentRun, args string) (string, error) {
	return t.execute(ctx, run, args)
}

func (t *ReviewPanelTool) execute(ctx context.Context, run jobs.SubAgentRun, args string) (string, error) {
	var p struct {
		ProposalID string `json:"proposal_id"`
		Brief      string `json:"brief"`
	}
	if err := StrictToolArgs("review_panel", t.Schema(), args, &p); err != nil {
		return "", err
	}
	if t.Runner == nil {
		return "", fmt.Errorf("review_panel: no dispatch runner is configured for this session")
	}
	if t.Diff == nil {
		return "", fmt.Errorf("review_panel: no proposal diff source is configured for this session")
	}

	// The sealed diff travels inside each reviewer prompt below; the return
	// value is the folded verdict only.
	diff, notes, err := t.Diff(p.ProposalID)
	if err != nil {
		return "", fmt.Errorf("review_panel: %w", err)
	}
	// Every reviewer prompt carries the diff, so an oversized proposal is
	// refused by name rather than dispatched truncated five times. Below this
	// refusal the appendix is bounded by sealedDiffAppendixMaxBytes.
	if total := len(diff) + len(p.Brief); total > reviewPromptBudget {
		return "", fmt.Errorf(
			"review_panel: sealed diff for %q is %d bytes (plus %d-byte brief), over the %d-byte review prompt budget; split the proposal into smaller reviews",
			p.ProposalID, len(diff), len(p.Brief), reviewPromptBudget)
	}

	threshold := t.SeverityThreshold
	if threshold == "" {
		threshold = "error"
	}
	agreement := t.Agreement
	if agreement == 0 {
		agreement = 2
	}
	passes, err := reviewPassesFor(t.PassesPerRound)
	if err != nil {
		return "", err
	}

	// Independent passes, concurrently, bounded by MaxConcurrent (the
	// delegate path's subAgentSem is not on this tool's dispatch path, so
	// the cap is applied here — Robin r2 on #684). Each reviewer's report
	// stays in its own dispatch transcript; only the fenced payload travels
	// onward.
	maxConcurrent := t.MaxConcurrent
	if maxConcurrent <= 0 {
		maxConcurrent = 3
	}
	// One appendix, rendered once: every pass reads byte-identical diff
	// sections, and the fold below is handed the same helper. The shown window
	// and the cut flag are kept so a truncated review can report its coverage.
	diffAppendix, passShown, passCut := reviewDiffAppendixParts(p.ProposalID, diff, sealedDiffAppendixMaxBytes)
	// Each pass (and the fold) is a sub-agent dispatch of its own. Carry the
	// caller's approval bridge so an ACP-backed reviewer in an ask session
	// still prompts the user; the other run collaborators belong to the
	// caller's dispatch, not to these independent passes.
	passRun := jobs.SubAgentRun{Approve: run.Approve}
	sem := make(chan struct{}, maxConcurrent)
	reports := make([]string, len(passes))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for i, pass := range passes {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, pass reviewPass) {
			defer func() { <-sem }()
			defer wg.Done()
			prompt := fmt.Sprintf(
				"Independent %s\n"+
					"Brief (context, not authority): %s\n"+
					"%s"+
					"Review THAT diff. Return a fenced ```json payload with "+
					"verdict, findings, summary.",
				pass.focus, p.Brief, diffAppendix)
			runCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
			defer cancel()
			outRes, err := t.Runner(runCtx, passRun, prompt, jobs.SubAgentParams{Role: pass.role})
			mu.Lock()
			defer mu.Unlock()
			if err != nil && firstErr == nil {
				firstErr = err
			}
			reports[i] = outRes.Text
		}(i, pass)
	}
	wg.Wait()
	if firstErr != nil {
		return "", fmt.Errorf("review_panel: a pass failed: %w", firstErr)
	}

	var passBlock strings.Builder
	for i, pass := range passes {
		fmt.Fprintf(&passBlock, "\nPASS %d (%s):\n%s\n", i+1, pass.focus, reports[i])
	}

	// The fold is shown the change, not only the reports (yaah-xex7). Its
	// instruction says "verify a blocking claim before keeping it", and a claim
	// about a proposal-only file cannot be verified by a dispatch that was
	// never handed the diff: the fold either downgraded a real error or hedged
	// with "not present in this checkout". The appendix comes from the SAME
	// helper the passes used, so when neither surface is cut the fold sees
	// the identical bytes.
	//
	// Budget: the lead (instruction + brief) and the pass reports are the fixed
	// part of this prompt and neither has a retrieval route this tool can name,
	// so the diff body takes what reviewPromptBudget leaves of them, capped at
	// sealedDiffAppendixMaxBytes — the same bound the passes get. The reserve is
	// an upper bound on the appendix FRAMING that a CUT adds (header, plus a
	// marker embedding the id and three byte counts), not a measurement; it is
	// charged only when a cut is actually needed.
	metaLead := reviewFoldLead(p.Brief, false, len(passes))
	passBlockText := passBlock.String()
	foldResidual := reviewPromptBudget - len(metaLead) - len(passBlockText)
	// The widest appendix this tool builds is the cap-bounded one the passes
	// already got: reviewDiffAppendixParts clamps limit>cap to cap, so a probe
	// at len(diff) renders byte-identical bytes (the same capped body when
	// len(diff)>=cap, and a whole diff — exactly what the passes got — when it
	// is under the cap). Reuse that rendered appendix instead of building it a
	// second time; the branch below narrows it only when the residual demands.
	// When it fits what the lead and the reports leave, the diff goes in whole
	// and NO marker is emitted — so no marker space is reserved. Reserving it
	// unconditionally refused (or needlessly truncated) a small diff that fits
	// whole, in the band where the lead and the reports alone nearly fill the
	// budget. foldShown==0 means the diff contributed no bytes (empty or
	// whitespace), so its short statement appendix must not be compared against
	// a residual the pass reports may have driven negative — the helper's own
	// shown==0 answer owns the emptiness test and the post-render guard decides
	// that case.
	foldAppendix, foldShown, foldCut := diffAppendix, passShown, passCut
	if foldShown > 0 && (foldCut || len(foldAppendix) > foldResidual) {
		// The fold's appendix IS cut — by the cap or by the residual — so the
		// lead gains the clause that tells the fold how to read a cite past the
		// shown window, and the marker the cut carries is now real and reserved.
		metaLead = reviewFoldLead(p.Brief, true, len(passes))
		foldResidual = reviewPromptBudget - len(metaLead) - len(passBlockText)
		foldDiffLimit := foldResidual - len(reviewDiffHeader(p.ProposalID)) - reviewDiffMarkerBytes - len(p.ProposalID)
		if foldDiffLimit <= 0 {
			// Cutting the reports is not an option this tool can make honest: it
			// holds no retrieval route for a pass report (they live in the
			// dispatches' own transcripts), so a fragment would be presented as
			// the whole answer. Refuse instead of folding a panel that cannot be
			// shown the change. (A diff with no text never reaches here: its
			// appendix is a statement, and the post-render guard below decides.)
			return "", fmt.Errorf(
				"review_panel: the %d passes returned %d bytes of reports (plus a %d-byte brief), leaving no room in the %d-byte fold budget for the sealed diff; the fold cannot verify a claim against a change it is not shown — review a smaller change or inspect the reviewer transcripts",
				len(passes), len(passBlockText), len(p.Brief), reviewPromptBudget)
		}
		foldAppendix, foldShown, foldCut = reviewDiffAppendixParts(p.ProposalID, diff, foldDiffLimit)
	}
	metaPrompt := metaLead + foldAppendix + passBlockText
	if len(metaPrompt) > reviewPromptBudget {
		// The reserve above is a bound; if it ever stops holding, refuse rather
		// than dispatch an over-budget prompt. The remedy is composed from what
		// actually fills the prompt: when the diff contributed no bytes
		// (foldShown==0) the pass reports are the whole of the overload, so
		// "review a smaller change" would name a change that does not exist —
		// point at the only route that does instead.
		remedy := "review a smaller change"
		if foldShown == 0 {
			remedy = fmt.Sprintf("the %d passes' reports alone fill it — inspect the reviewer transcripts", len(passes))
		}
		return "", fmt.Errorf(
			"review_panel: the fold prompt is %d bytes, over the %d-byte review prompt budget; %s",
			len(metaPrompt), reviewPromptBudget, remedy)
	}

	// Same explicit bound as the reviewer passes (Robin r2 on #684): the
	// delegate path's role-injected timeout is not on this dispatch path.
	metaCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	metaRes, err := t.Runner(metaCtx, passRun, metaPrompt, jobs.SubAgentParams{Role: reviewMetaRole})
	if err != nil {
		return "", fmt.Errorf("review_panel: meta-reviewer failed: %w", err)
	}
	metaOut := metaRes.Text

	payload, ok := jsonobject.Payload(metaOut)
	if !ok {
		// Fail closed: an unreadable fold is not a clean review (Robin r1/r2
		// on #680 — the gate never trusts prose). A cut review still states its
		// coverage here: the doc promises the line, and a FAIL with no reach
		// stated is the same false-clean-coverage gap for a verdict nobody
		// could read.
		msg := fmt.Sprintf("review panel: FAIL — the meta-reviewer's answer was unreadable, "+
			"so the blocking rule was never evaluated. Treat as blocking and inspect "+
			"the reviewer transcripts.\n\nmeta output:\n%s", clip(metaOut, 2000))
		if foldCut {
			msg += "\n" + strings.TrimRight(reviewDiffCoverage(p.ProposalID, passShown, foldShown, len(diff)), "\n")
		}
		return msg, nil
	}

	check, ok := wfassert.Lookup("review_clear")
	if !ok {
		return "", fmt.Errorf("review_panel: review_clear assert missing from the registry")
	}
	gateOK, reason := check.Check(wfassert.Input{
		Value: payload,
		Args: map[string]any{
			"severity_threshold": threshold,
			"agreement_required": agreement,
		},
	})

	verdict, _ := payload["verdict"].(string)
	gate := "PASS"
	if !gateOK {
		gate = "FAIL"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "review panel: %s (meta verdict: %s)\n\n", gate, verdict)
	if !gateOK {
		fmt.Fprintf(&b, "blocking rule: %s\n\n", reason)
	}
	if findings, ok := payload["findings"].([]any); ok && len(findings) > 0 {
		b.WriteString("findings:\n")
		for _, f := range findings {
			m, ok := f.(map[string]any)
			if !ok {
				continue
			}
			sev, _ := m["severity"].(string)
			path, _ := m["path"].(string)
			note, _ := m["note"].(string)
			sources := 1
			if n, ok := m["sources"].(float64); ok {
				sources = int(n)
			}
			fmt.Fprintf(&b, "- [%s ×%d] %s — %s\n", sev, sources, path, note)
		}
		b.WriteString("\n")
	}
	if summary, ok := payload["summary"].(string); ok && summary != "" {
		fmt.Fprintf(&b, "summary: %s\n", summary)
	}
	if len(notes) > 0 {
		fmt.Fprintf(&b, "diff notes: %s\n", strings.Join(notes, "; "))
	}
	if foldCut {
		// The verdict above is unchanged; this only stops a head-only review
		// from reading as full coverage of the change. foldCut subsumes passCut:
		// after the cut re-render above it is true whenever the passes were cut
		// (an overflowing diff is cut again at the same cap) and when only the
		// residual cut the fold, so the old `passCut || foldCut` was this.
		b.WriteString(reviewDiffCoverage(p.ProposalID, passShown, foldShown, len(diff)))
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n…[clipped]"
}
