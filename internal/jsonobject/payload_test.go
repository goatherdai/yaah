package jsonobject

// payload_test.go pins the reader that delivered result text is read with
// (yaah-kjjq): a report's payload is the object it FENCES, not the first object
// its prose happens to spell.

import (
	"strings"
	"testing"
)

// observedReviewReport is the shape a report-lane reviewer actually delivers,
// trimmed from the run that failed (workflow pr-from-bead, step steps.review,
// run report spool 1796004099217060755): analysis prose about Go code, the
// verdict in a ```json fence, and an escalation in a fence of its own.
//
// The prose is load-bearing. `internal/config/{load,home,unknown_keys}.go` is a
// brace pair that does not decode, and `Theme{}, fmt.Errorf(...)` is a brace
// pair that DOES — `{}` is a complete, empty JSON object — which is exactly the
// object a first-object scan returns for this report.
const observedReviewReport = "" +
	"## Review analysis\n\n" +
	"I verified the diff against the tree (`internal/tui/app.go`, " +
	"`internal/config/{load,home,unknown_keys}.go`) and against AGENTS.md.\n\n" +
	"**What holds up**\n\n" +
	"- Conventions: no panics (every loader failure returns `Theme{}, " +
	"fmt.Errorf(...)`); tests live next to the code.\n\n" +
	"**The blocking defect**\n\n" +
	"`themeFile` uses `*string` to tell an omitted key from an overridden one, " +
	"and a nil pointer cannot distinguish absent from present-and-null.\n\n" +
	"```json\n" +
	"{\"verdict\":\"fail\",\"reasons\":[\"the loader conflates absent and null\"]}\n" +
	"```\n\n" +
	"**Design notes worth persisting**\n\n" +
	"- A pointer-per-field decode cannot distinguish \"key omitted\" from " +
	"\"key present with a null value\".\n\n" +
	"```escalation\n" +
	"{\"severity\":\"warning\",\"summary\":\"review tooling is read-only\"}\n" +
	"```\n"

// TestPayloadTakesTheFencedBlockOverProseBraces is the failure pinned
// end-to-end: FirstObject on this report returns the EMPTY object spelled by the
// Go composite literal in the prose, so a branch or a template asking that text
// for `verdict` reported "value has no field \"verdict\"" — a mapping was found,
// and it was the wrong one. Payload reads the verdict the reviewer fenced.
func TestPayloadTakesTheFencedBlockOverProseBraces(t *testing.T) {
	first, ok := FirstObject(observedReviewReport)
	if !ok || len(first) != 0 {
		t.Fatalf("FirstObject(report) = %v (found=%v), want the empty object the prose's `Theme{}` spells", first, ok)
	}
	if v, has := first["verdict"]; has {
		t.Fatalf(`FirstObject(report)["verdict"] = %v, want absent`, v)
	}

	got, ok := Payload(observedReviewReport)
	if !ok {
		t.Fatal("Payload(report) found no object")
	}
	if got["verdict"] != "fail" {
		t.Fatalf(`Payload(report)["verdict"] = %v, want "fail" (got %v)`, got["verdict"], got)
	}
	if _, escalated := got["severity"]; escalated {
		t.Errorf("Payload read the escalation block instead of the verdict: %v", got)
	}
}

// TestPayloadFenceRules pins the read rules: which blocks are candidates, which
// are not, and that prose-wrapped payloads keep working.
func TestPayloadFenceRules(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		want  map[string]any
		found bool
	}{
		{
			name:  "prose braces before the fenced payload",
			in:    "it returns `Theme{}` there.\n```json\n{\"verdict\":\"pass\"}\n```\n",
			want:  map[string]any{"verdict": "pass"},
			found: true,
		},
		{
			name:  "a fence tagged with another language is not a candidate",
			in:    "```escalation\n{\"severity\":\"warning\"}\n```\n```json\n{\"verdict\":\"fail\"}\n```\n",
			want:  map[string]any{"verdict": "fail"},
			found: true,
		},
		{
			name:  "an untagged fence is not a candidate",
			in:    "```\nm := map[string]any{}\n```\n```json\n{\"verdict\":\"fail\"}\n```\n",
			want:  map[string]any{"verdict": "fail"},
			found: true,
		},
		{
			name:  "a go fence before the payload is not a candidate",
			in:    "```go\nfunc New() *App { return newApp() }\n```\n```json\n{\"verdict\":\"pass\"}\n```\n",
			want:  map[string]any{"verdict": "pass"},
			found: true,
		},
		{
			name:  "the info string is case-insensitive",
			in:    "x := `{}`\n```JSON\n{\"verdict\":\"pass\"}\n```\n",
			want:  map[string]any{"verdict": "pass"},
			found: true,
		},
		{
			name:  "an info string carries attributes after the language",
			in:    "x := `{}`\n```json title=verdict\n{\"verdict\":\"pass\"}\n```\n",
			want:  map[string]any{"verdict": "pass"},
			found: true,
		},
		{
			name:  "a tilde fence is a fence",
			in:    "x := `{}`\n~~~json\n{\"verdict\":\"fail\"}\n~~~\n",
			want:  map[string]any{"verdict": "fail"},
			found: true,
		},
		{
			name:  "an indented fence is a fence",
			in:    "x := `{}`\n   ```json\n   {\"verdict\":\"fail\"}\n   ```\n",
			want:  map[string]any{"verdict": "fail"},
			found: true,
		},
		{
			name:  "a schema example then the payload reads the first that decodes",
			in:    "```json\n{\"verdict\":\"pass\"|\"fail\"}\n```\nthe real one:\n```json\n{\"verdict\":\"fail\"}\n```\n",
			want:  map[string]any{"verdict": "fail"},
			found: true,
		},
		{
			name:  "an unterminated fence runs to the end of the text",
			in:    "x := `{}`\n```json\n{\"verdict\":\"fail\"}",
			want:  map[string]any{"verdict": "fail"},
			found: true,
		},
		{
			name:  "a json fence with no object falls through to the next fenced block",
			in:    "```json\nnot json at all\n```\n```json\n{\"verdict\":\"pass\"}\n```\n",
			want:  map[string]any{"verdict": "pass"},
			found: true,
		},
		{
			name:  "a fenced empty object is skipped for a later real payload",
			in:    "```json\n{}\n```\n```json\n{\"verdict\":\"fail\"}\n```\n",
			want:  map[string]any{"verdict": "fail"},
			found: true,
		},
		{
			name:  "a CRLF fence is closed correctly (empty example then payload)",
			in:    "```json\r\n{}\r\n```\r\n```json\r\n{\"verdict\":\"fail\"}\r\n```\r\n",
			want:  map[string]any{"verdict": "fail"},
			found: true,
		},
		{
			name:  "no fenced payload falls back to the prose scan",
			in:    `Sure, here it is: {"verdict": "pass"} hope that helps.`,
			want:  map[string]any{"verdict": "pass"},
			found: true,
		},
		{
			name:  "a nested fence is content, not a block of its own, and the scan still reads it",
			in:    "````md\n```json\n{\"verdict\":\"fail\"}\n```\n````\n",
			want:  map[string]any{"verdict": "fail"},
			found: true,
		},
		{
			name:  "no object anywhere is a refusal",
			in:    "the model declines to answer",
			found: false,
		},
		{
			name:  "a fence holding no object over nothing else is a refusal",
			in:    "```json\n{\n```\n",
			found: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Payload(tt.in)
			if ok != tt.found {
				t.Fatalf("Payload(%q) found = %v, want %v (got %v)", tt.in, ok, tt.found, got)
			}
			if !tt.found {
				if got != nil {
					t.Fatalf("Payload(%q) = %v, want nil on a refusal", tt.in, got)
				}
				return
			}
			if len(got) != len(tt.want) {
				t.Fatalf("Payload(%q) = %v, want %v", tt.in, got, tt.want)
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Fatalf("Payload(%q)[%q] = %v (%T), want %v (%T)", tt.in, k, got[k], got[k], v, v)
				}
			}
		})
	}
}

// TestPayloadReadsAnyStructuredResultSaysWhatItSkips guards the fix's scope: the
// reader names no field of its own, so a brief, a failure list and a verdict are
// all read the same way.
func TestPayloadReadsAnyStructuredResultSaysWhatItSkips(t *testing.T) {
	report := "triage done.\n```json\n{\"summary\":\"add the loader\",\"paths\":[\"internal/x.go\"]}\n```\n"
	got, ok := Payload(report)
	if !ok || got["summary"] != "add the loader" {
		t.Fatalf("Payload(brief report) = %v (found=%v), want the fenced brief", got, ok)
	}
	if _, has := got["verdict"]; has {
		t.Fatalf("Payload invented a verdict: %v", got)
	}
	if strings.Contains(observedReviewReport, "\n```json\n{}") {
		t.Fatal("the fixture stopped carrying its decoy")
	}
}
