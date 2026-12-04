package dispatch

// proposal_diff_test.go pins the diff surfaces held to the report-paging
// standard (yaah-9w01): the exported review seam reads the FULL sealed diff,
// the envelope head is bounded with a "diff"-labelled marker and a
// `proposal show` route, and `proposal show` pages the diff by byte window so
// consecutive pages concatenate to the sealed text exactly.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/reportpage"
)

// bigDiff builds a reviewable diff well past the envelope head window.
func bigDiff() string {
	var b strings.Builder
	b.WriteString("--- a/big.go\n+++ b/big.go\n")
	for i := 0; b.Len() < 5*reportpage.DefaultBytes; i++ {
		fmt.Fprintf(&b, "+line %05d: the quick brown fox — ünïcodé ✓\n", i)
	}
	return b.String()
}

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

// TestReviewDiffReturnsFullUnclipped pins that the exported seam returns the
// WHOLE sealed diff: bounding a diff is a display concern the envelopes own, so
// the door that reads it to dispatch a reviewer must not drop bytes.
func TestReviewDiffReturnsFullUnclipped(t *testing.T) {
	big := bigDiff()
	r := NewProposalRegistry()
	r.add(&retainedProposal{id: "proposal:big", review: big})

	diff, _, err := r.ReviewDiff("proposal:big")
	if err != nil {
		t.Fatalf("ReviewDiff: %v", err)
	}
	if diff != big {
		t.Errorf("ReviewDiff returned %d bytes, want the full %d-byte sealed diff", len(diff), len(big))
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

// TestSetDiff_BoundsWithDiffMarkerAndRoute pins the envelope head: a diff over
// the head window is a head plus a marker that says "diff" (never "report") and
// names the `proposal show` route at the byte the head stopped at.
func TestSetDiff_BoundsWithDiffMarkerAndRoute(t *testing.T) {
	big := bigDiff()
	var env proposalEnvelope
	env.setDiff(big, retrieveProposalDiff("proposal:big"))

	if len(env.Diff) >= len(big) {
		t.Fatalf("envelope diff is %d bytes of a %d-byte diff — nothing was bounded", len(env.Diff), len(big))
	}
	if !strings.HasPrefix(big, bigDiffHead(env.Diff)) {
		t.Errorf("the envelope diff must be the diff's head verbatim")
	}
	if env.DiffTotalBytes != len(big) {
		t.Errorf("diff_total_bytes = %d, want %d", env.DiffTotalBytes, len(big))
	}
	if env.DiffLimit != reportpage.DefaultBytes {
		t.Errorf("diff_limit = %d, want %d", env.DiffLimit, reportpage.DefaultBytes)
	}
	if env.DiffNextOffset == 0 || env.DiffNextOffset >= len(big) {
		t.Errorf("diff_next_offset = %d, want an in-range offset past the head", env.DiffNextOffset)
	}
	for _, want := range []string{
		"[diff truncated",
		fmt.Sprintf("of %d", len(big)),
		"proposal show",
		`"proposal_id":"proposal:big"`,
		fmt.Sprintf(`"diff_offset":%d`, env.DiffNextOffset),
	} {
		if !strings.Contains(env.Diff, want) {
			t.Errorf("the diff marker must contain %q; got:\n%s", want, tailOf(env.Diff, 300))
		}
	}
	if strings.Contains(env.Diff, "report truncated") {
		t.Errorf("a diff truncation must not say 'report truncated':\n%s", tailOf(env.Diff, 300))
	}

	// A diff that fits is carried verbatim with no paging fields.
	small := "--- a/x\n+++ b/x\n+x\n"
	var short proposalEnvelope
	short.setDiff(small, retrieveProposalDiff("proposal:small"))
	if short.Diff != small || short.DiffTotalBytes != 0 || short.DiffNextOffset != 0 {
		t.Errorf("a fitting diff must be carried verbatim with no paging fields: %+v", short)
	}
}

// TestProposalShow_PagesTheDiff pins the retrieval route: successive byte pages
// concatenate to the sealed diff exactly, carry no marker, and the default read
// is the head page with the paging facts.
func TestProposalShow_PagesTheDiff(t *testing.T) {
	review := bigDiff()
	r := NewProposalRegistry()
	r.add(&retainedProposal{id: "proposal:diffage", review: review})

	tool := &ProposalTool{Proposals: r}
	show := func(args string) proposalEnvelope {
		t.Helper()
		out, err := tool.Execute(context.Background(), args)
		if err != nil {
			t.Fatalf("show %s: %v", args, err)
		}
		var env proposalEnvelope
		if err := json.Unmarshal([]byte(out), &env); err != nil {
			t.Fatalf("show response is not JSON: %v", err)
		}
		return env
	}

	head := show(`{"action":"show","proposal_id":"proposal:diffage"}`)
	if strings.Contains(head.Diff, "diff truncated") {
		t.Errorf("a paged read must not embed a marker; got:\n%s", tailOf(head.Diff, 200))
	}
	if !strings.HasPrefix(review, head.Diff) {
		t.Errorf("the default page must be the diff's head verbatim")
	}
	if head.DiffTotalBytes != len(review) || head.DiffLimit != reportpage.DefaultBytes {
		t.Errorf("head paging facts = total %d limit %d, want %d/%d",
			head.DiffTotalBytes, head.DiffLimit, len(review), reportpage.DefaultBytes)
	}

	var got strings.Builder
	offset := 0
	for pages := 0; ; pages++ {
		if pages > 200 {
			t.Fatalf("paging never reached the end (offset %d of %d)", offset, len(review))
		}
		page := show(fmt.Sprintf(`{"action":"show","proposal_id":"proposal:diffage","diff_offset":%d,"diff_limit":7001}`, offset))
		if page.DiffOffset != offset {
			t.Fatalf("page offset = %d, want %d", page.DiffOffset, offset)
		}
		if strings.Contains(page.Diff, "truncated") {
			t.Errorf("a paged diff page must carry no marker; got:\n%s", tailOf(page.Diff, 120))
		}
		got.WriteString(page.Diff)
		if page.DiffNextOffset == 0 {
			break
		}
		if page.DiffNextOffset <= offset {
			t.Fatalf("paging stalled at %d (next %d)", offset, page.DiffNextOffset)
		}
		offset = page.DiffNextOffset
	}
	if got.String() != review {
		t.Fatalf("paged diff bytes (%d) do not equal the sealed diff (%d)", got.Len(), len(review))
	}
}

// bigDiffHead strips the envelope's diff-truncation marker so the head's bytes
// can be compared with the diff it came from.
func bigDiffHead(result string) string {
	if i := strings.LastIndex(result, "\n...[diff truncated"); i >= 0 {
		return result[:i]
	}
	return result
}
