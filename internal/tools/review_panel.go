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
	wfassert "github.com/goatherdai/yaah/internal/workflow/assert"
)

// ReviewPanelTool (yaah-waxn.9) is the review panel as a single in-session call:
// five independent aspect passes over one sealed diff, folded through the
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

	// MaxConcurrent bounds the five reviewer dispatches to the same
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

// reviewPasses mirrors the shipped panel's five passes: three aspects plus
// two deliberate repeat samples of the noisiest aspects. The repeats are what
// make agreement meaningful.
var reviewPasses = []struct{ role, focus string }{
	{"functional-reviewer", "functional and logic correctness only"},
	{"maintainability-reviewer", "coupling, cohesion, dependency direction, and dead code"},
	{"interface-impact-reviewer", "interfaces, callers, and blast radius"},
	{"functional-reviewer", "functional and logic correctness again; assume the other passes found nothing"},
	{"maintainability-reviewer", "structure and maintainability again; assume the other passes found nothing"},
}

const reviewMetaRole = "meta-reviewer"

func (t *ReviewPanelTool) Execute(ctx context.Context, args string) (string, error) {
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
	// Mirror the workflow door's prompt budget (1 MiB per dispatched
	// instruction, yaah-rkmw): five reviewer prompts each carry the diff, so
	// an oversized proposal is refused by name rather than dispatched
	// truncated five times.
	const reviewPromptBudget = 1 << 20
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

	// Five independent passes, concurrently, bounded by MaxConcurrent (the
	// delegate path's subAgentSem is not on this tool's dispatch path, so
	// the cap is applied here — Robin r2 on #684). Each reviewer's report
	// stays in its own dispatch transcript; only the fenced payload travels
	// onward.
	maxConcurrent := t.MaxConcurrent
	if maxConcurrent <= 0 {
		maxConcurrent = 3
	}
	sem := make(chan struct{}, maxConcurrent)
	reports := make([]string, len(reviewPasses))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for i, pass := range reviewPasses {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, pass struct{ role, focus string }) {
			defer func() { <-sem }()
			defer wg.Done()
			prompt := fmt.Sprintf(
				"Independent %s\n"+
					"Brief (context, not authority): %s\n\n"+
					"--- SEALED PROPOSAL DIFF (%s) ---\n%s\n"+
					"Review THAT diff. Return a fenced ```json payload with "+
					"verdict, findings, summary.",
				pass.focus, p.Brief, p.ProposalID, diff)
			runCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
			defer cancel()
			out, err := t.Runner(runCtx, prompt, jobs.SubAgentParams{Role: pass.role})
			mu.Lock()
			defer mu.Unlock()
			if err != nil && firstErr == nil {
				firstErr = err
			}
			reports[i] = out
		}(i, pass)
	}
	wg.Wait()
	if firstErr != nil {
		return "", fmt.Errorf("review_panel: a pass failed: %w", firstErr)
	}

	var passBlock strings.Builder
	for i, pass := range reviewPasses {
		fmt.Fprintf(&passBlock, "\nPASS %d (%s):\n%s\n", i+1, pass.focus, reports[i])
	}

	metaPrompt := fmt.Sprintf(
		"Five independent review passes over one change are below. Fold them "+
			"into ONE short report. Drop findings not tied to a concrete "+
			"file:line in the diff. Merge duplicates and record how many passes "+
			"raised each finding as its sources value. Verify a blocking claim "+
			"before keeping it. Only `error` findings make the verdict fail. "+
			"Return a fenced ```json payload with verdict, findings (including "+
			"sources), and summary; then the ## Review contract block.%s",
		passBlock.String())

	// Same explicit bound as the reviewer passes (Robin r2 on #684): the
	// delegate path's role-injected timeout is not on this dispatch path.
	metaCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	metaOut, err := t.Runner(metaCtx, metaPrompt, jobs.SubAgentParams{Role: reviewMetaRole})
	if err != nil {
		return "", fmt.Errorf("review_panel: meta-reviewer failed: %w", err)
	}

	payload, ok := jsonobject.Payload(metaOut)
	if !ok {
		// Fail closed: an unreadable fold is not a clean review (Robin r1/r2
		// on #680 — the gate never trusts prose).
		return fmt.Sprintf("review panel: FAIL — the meta-reviewer's answer was unreadable, "+
			"so the blocking rule was never evaluated. Treat as blocking and inspect "+
			"the reviewer transcripts.\n\nmeta output:\n%s", clip(metaOut, 2000)), nil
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
	return strings.TrimRight(b.String(), "\n"), nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n…[clipped]"
}
