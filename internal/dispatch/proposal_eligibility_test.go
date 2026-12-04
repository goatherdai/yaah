package dispatch

// proposal_eligibility_test.go pins the select-eligibility predicate and its
// asymmetric contract: a false is a known refusal (drop select from next), a
// true is advisory (the kernel is still authoritative). These cases exercise
// the pure predicate shapes without a git fixture; the live drill (a parent edit
// between dispatch and show/list) is a fixture integration covered by the
// dispatch lanes' own settlement tests.

import (
	"context"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"strings"
	"testing"
)

func TestNextVerbsFor_DropsSelectWhenNotSelectable(t *testing.T) {
	p := &retainedProposal{id: "proposal:x"}
	if got := nextVerbsFor(p, false); contains(got, "select") {
		t.Errorf("next = %v, want select dropped when not selectable", got)
	}
	if got := nextVerbsFor(p, true); !contains(got, "select") {
		t.Errorf("next = %v, want select advertised when selectable", got)
	}
	// A failed-seal handle ignores selectable entirely: it never advertises
	// select, only recover/continue/discard.
	fs := &retainedProposal{id: "proposal:fs", failedSeal: &goatherd.FailedSeal{}}
	if got := nextVerbsFor(fs, true); contains(got, "select") {
		t.Errorf("failed-seal next = %v, want no select", got)
	}
}

func TestSelectEligibility_NilAndFailedSeal(t *testing.T) {
	var p *retainedProposal
	if sel, reason := p.selectEligibility(context.Background()); sel || reason == "" {
		t.Errorf("nil proposal: sel=%v reason=%q, want false with a reason", sel, reason)
	}
	fs := &retainedProposal{id: "proposal:fs", failedSeal: &goatherd.FailedSeal{}}
	sel, reason := fs.selectEligibility(context.Background())
	if sel || !strings.Contains(reason, "failed-seal") {
		t.Errorf("failed-seal: sel=%v reason=%q, want false naming the artifact", sel, reason)
	}
	// A proposal with neither a sealed output nor a delta has nothing to select.
	empty := &retainedProposal{id: "proposal:empty"}
	if sel, reason := empty.selectEligibility(context.Background()); sel || !strings.Contains(reason, "no sealed output") {
		t.Errorf("empty: sel=%v reason=%q, want false naming no sealed output", sel, reason)
	}
}

func TestSelectEligibleFromDrift_Shapes(t *testing.T) {
	out := &retainedProposal{id: "proposal:w", output: &goatherd.RetainedOutput{}}
	cases := []struct {
		name      string
		p         *retainedProposal
		drift     []string
		err       error
		want      bool
		reasonHas string
	}{
		{"clean", out, nil, nil, true, ""},
		{"drift", out, []string{"README.md", "src/x.go"}, nil, false, "apply or discard"},
		{"drift error", out, nil, context.Canceled, false, "context canceled"},
		{"failed seal", &retainedProposal{id: "proposal:f", failedSeal: &goatherd.FailedSeal{}}, nil, nil, false, "failed-seal"},
		{"no lane", &retainedProposal{id: "proposal:n"}, nil, nil, false, "no sealed output"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := selectEligibleFromDrift(tc.p, tc.drift, tc.err)
			if got != tc.want {
				t.Errorf("selectable = %v, want %v (reason %q)", got, tc.want, reason)
			}
			if tc.want {
				if reason != "" {
					t.Errorf("selectable true carried a reason %q, want none", reason)
				}
				return
			}
			if !strings.Contains(reason, tc.reasonHas) {
				t.Errorf("reason = %q, want it to contain %q", reason, tc.reasonHas)
			}
		})
	}
	// The drift reason names every blocking path, so a caller learns what moved.
	if _, reason := selectEligibleFromDrift(out, []string{"README.md", "src/x.go"}, nil); !strings.Contains(reason, "README.md") || !strings.Contains(reason, "src/x.go") {
		t.Errorf("drift reason must name the blocking paths, got %q", reason)
	}
}
