package host

// report_payload_test.go pins how a REPORT-lane delegate's delivered payload
// reaches a branch and a template (yaah-kjjq).
//
// The failure it pins: workflow pr-from-bead dispatched brief → implement →
// review and then aborted at steps.gate_review with
// `branch_source_unavailable: value has no field "verdict"`. The reviewer had
// delivered its verdict perfectly well — in a ```json fence — but the engine
// read the report with a first-object scan, and the first decodable object in
// that report was the empty `{}` spelled by a Go composite literal in the
// analysis prose. Nothing about the value was wrong; the reader picked the wrong
// object, and it picked it the same way in both readers a run has (exec's
// selector values and ir's template walk).
//
// So the tests here drive the real scheduler with a scripted report-lane runner
// and assert the whole chain: the branch routes on `steps.<id>.output.verdict`,
// the template renders it, and both arms are exercised.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/workflow/exec"
)

// reviewReportText is the report a code reviewer actually delivers: prose that
// holds brace pairs (including the `Theme{}` composite literal that decodes as
// a complete, empty JSON object), the verdict in a ```json fence, and an
// escalation in a fence of its own.
//
// prFromIssue's scripted reviewer answers with this text too, so the shipped
// workflow is pinned against the shape that broke it rather than against a bare
// JSON object a real reviewer never sends.
func reviewReportText(verdict string) string {
	return "" +
		"## Review analysis\n\n" +
		"I verified the diff against the tree (`internal/tui/app.go`, " +
		"`internal/config/{load,home,unknown_keys}.go`).\n\n" +
		"**What holds up**\n\n" +
		"- Conventions: no panics (every loader failure returns `Theme{}, " +
		"fmt.Errorf(...)`); tests live next to the code.\n\n" +
		"**The blocking defect**\n\n" +
		"`themeFile` uses a pointer per scalar, and a nil pointer cannot tell an " +
		"omitted key from a present-and-null one.\n\n" +
		"```json\n" +
		`{"verdict":"` + verdict + `","reasons":["the loader conflates absent and null"]}` + "\n" +
		"```\n\n" +
		"**Design notes worth persisting**\n\n" +
		"- A pointer-per-field decode cannot distinguish \"key omitted\" from " +
		"\"key present with a null value\".\n\n" +
		"```escalation\n" +
		`{"severity":"warning","summary":"review tooling is read-only"}` + "\n" +
		"```\n"
}

// reportPayloadSteps routes on a report-lane delegate's fenced verdict and
// renders the verdict through a template in each arm, so one run pins both
// readers.
const reportPayloadSteps = `  params:
    issue:
      type: string
  steps:
    - id: review
      kind: delegate
      role: code-reviewer
      lane: report
      output: ReviewVerdict
      prompt: |
        Review the sealed change for {{ params.issue }}.
        Return JSON: {"verdict":"pass"|"fail","reasons":["..."]}
    - id: gate_review
      kind: branch
      needs: [review]
      on: steps.review.output.verdict
      cases:
        - {value: pass, then: ship}
        - {value: fail, then: reject}
      default: reject
    - id: ship
      kind: emit
      needs: [gate_review]
      value: "shipped: verdict={{ steps.review.output.verdict }}"
      path: review-pass.md
    - id: reject
      kind: emit
      needs: [gate_review]
      value: "rejected: verdict={{ steps.review.output.verdict }}"
      path: review-fail.md
`

// TestReportLaneDeliveredPayloadRoutesABranch is the acceptance pin: a report
// whose prose holds a decodable-but-empty object and whose escalation is fenced
// separately still routes on the verdict it fenced, in both directions.
func TestReportLaneDeliveredPayloadRoutesABranch(t *testing.T) {
	tests := []struct {
		name    string
		verdict string
		arm     string
		skipped string
		written string
		body    string
	}{
		{
			name:    "pass routes to ship",
			verdict: "pass",
			arm:     "steps.ship",
			skipped: "steps.reject",
			written: "review-pass.md",
			body:    "shipped: verdict=pass",
		},
		{
			name:    "fail routes to reject",
			verdict: "fail",
			arm:     "steps.reject",
			skipped: "steps.ship",
			written: "review-fail.md",
			body:    "rejected: verdict=fail",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			y := strings.Replace(specHead, "%s", "report-payload", 1) + reportPayloadSteps
			runner := &recorder{results: []string{reviewReportText(tt.verdict)}}
			artifacts := t.TempDir()

			res, err := Execute(context.Background(), Options{
				Graph:        graphFromYAML(t, y),
				Params:       map[string]any{"issue": "yaah-kjjq"},
				Runner:       runner.run,
				ArtifactRoot: artifacts,
			})
			if err != nil {
				t.Fatalf("Execute: %v\nlog:\n%s", err, logOf(res.Run))
			}
			log := logOf(res.Run)
			if res.Run.Status != exec.RunSucceeded {
				t.Fatalf("status = %s reason=%q, want succeeded\nlog:\n%s",
					res.Run.Status, res.Run.Reason, log)
			}

			// The reported failure verbatim: the branch could not read the
			// verdict out of the delivered report.
			if strings.Contains(log, "value has no field") || strings.Contains(log, exec.ReasonBranchSourceUnavailable) {
				t.Fatalf("the branch could not read the delivered verdict\nlog:\n%s", log)
			}

			gate := nodeState(t, res.Run, "steps.gate_review")
			if gate.Selected != tt.arm {
				t.Errorf("branch selected %q, want %q (verdict %q)\nlog:\n%s",
					gate.Selected, tt.arm, tt.verdict, log)
			}
			// The routed VALUE is the verdict, not the empty object the prose
			// spells: this is what the branch matched its case against.
			if !strings.Contains(log, "value="+tt.verdict) {
				t.Errorf("the branch never recorded the routed value %q\nlog:\n%s", tt.verdict, log)
			}
			skipped := nodeState(t, res.Run, tt.skipped)
			if skipped.State != exec.StateSkipped {
				t.Errorf("%s state = %s, want skipped\nlog:\n%s", tt.skipped, skipped.State, log)
			}

			// The template reader agrees with the branch: `{{ steps.review.output.verdict }}`
			// renders the same string the branch routed on.
			body, err := os.ReadFile(filepath.Join(artifacts, tt.written))
			if err != nil {
				t.Fatalf("the selected arm wrote no artifact: %v", err)
			}
			if got := strings.TrimSpace(string(body)); got != tt.body {
				t.Errorf("artifact = %q, want %q", got, tt.body)
			}
			if other := map[string]string{
				"steps.ship":   "review-pass.md",
				"steps.reject": "review-fail.md",
			}[tt.skipped]; other != "" {
				if _, err := os.Stat(filepath.Join(artifacts, other)); err == nil {
					t.Errorf("the skipped arm wrote %s", other)
				}
			}
		})
	}
}

// TestReportLaneUnfencedPayloadStillReads pins the fallback: a delegate that
// wraps its JSON in prose instead of fencing it keeps working, because the
// fenced read is a preference and not a new requirement.
func TestReportLaneUnfencedPayloadStillReads(t *testing.T) {
	y := strings.Replace(specHead, "%s", "report-unfenced", 1) + reportPayloadSteps
	runner := &recorder{results: []string{`Verdict: {"verdict":"pass","reasons":[]} — that is my answer.`}}
	artifacts := t.TempDir()

	res, err := Execute(context.Background(), Options{
		Graph:        graphFromYAML(t, y),
		Params:       map[string]any{"issue": "yaah-kjjq"},
		Runner:       runner.run,
		ArtifactRoot: artifacts,
	})
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, logOf(res.Run))
	}
	if res.Run.Status != exec.RunSucceeded {
		t.Fatalf("status = %s reason=%q\nlog:\n%s", res.Run.Status, res.Run.Reason, logOf(res.Run))
	}
	if got := nodeState(t, res.Run, "steps.gate_review").Selected; got != "steps.ship" {
		t.Errorf("branch selected %q, want steps.ship\nlog:\n%s", got, logOf(res.Run))
	}
}
