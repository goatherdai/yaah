package dispatch

// proposal_diff_test.go pins the exported review seam (yaah-rkmw): the host
// door's include_diff reads a sealed proposal's diff and file list through
// ReviewDiff, and an id the registry does not own is an error naming the id
// rather than an empty diff a reviewer would read as "no change".

import (
	"strings"
	"testing"
)

func TestReviewDiffReturnsSealedDiff(t *testing.T) {
	r := NewProposalRegistry()
	r.add(&retainedProposal{
		id:     "proposal:7",
		review: "--- a/one.go\n+++ b/one.go\n@@ -1 +1 @@\n-old\n+new\n",
	})
	diff, files, err := r.ReviewDiff("proposal:7")
	if err != nil {
		t.Fatalf("ReviewDiff: %v", err)
	}
	if !strings.Contains(diff, "+new") {
		t.Errorf("diff = %q, want the sealed review diff", diff)
	}
	if len(files) != 0 {
		t.Errorf("files = %v, want none recorded for a review-only proposal", files)
	}
}

// TestReviewDiffClipsWithNotice pins the budget convention: the door's diff is
// the same clipped text proposal show reports, and the clip states that bytes
// were dropped rather than ending mid-hunk with no explanation.
func TestReviewDiffClipsWithNotice(t *testing.T) {
	var b strings.Builder
	for i := 0; i < retainedDiffMaxLines+50; i++ {
		b.WriteString("+line\n")
	}
	r := NewProposalRegistry()
	r.add(&retainedProposal{id: "proposal:big", review: b.String()})

	diff, _, err := r.ReviewDiff("proposal:big")
	if err != nil {
		t.Fatalf("ReviewDiff: %v", err)
	}
	if got := strings.Count(diff, "\n"); got > retainedDiffMaxLines+6 {
		t.Errorf("clipped diff holds %d lines, want at most about %d", got, retainedDiffMaxLines)
	}
	if !strings.Contains(diff, "truncated") {
		t.Errorf("clipped diff carries no dropped-bytes notice: %q", diff[max(0, len(diff)-200):])
	}
}

func TestReviewDiffUnknownID(t *testing.T) {
	r := NewProposalRegistry()
	if _, _, err := r.ReviewDiff("proposal:ghost"); err == nil {
		t.Fatal("ReviewDiff(unknown) = nil error, want a refusal naming the id")
	} else if !strings.Contains(err.Error(), "proposal:ghost") {
		t.Errorf("error = %v, want it to name the id", err)
	}
	var nilReg *ProposalRegistry
	if _, _, err := nilReg.ReviewDiff("proposal:7"); err == nil {
		t.Fatal("ReviewDiff on a nil registry = nil error, want a refusal")
	}
}
