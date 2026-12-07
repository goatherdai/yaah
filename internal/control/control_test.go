package control

import (
	"testing"
)

// TestCompactionSummaryHeader pins the manual :compact card's honest
// header: which path ran, no token arithmetic (yaah-auc6, yaah-28md).
// Lockstep with the automatic path's shared ladder
// (agent.CompactionDoneEvent.HonestDoneLine, the other owner of this
// wording — yaah-2q0c) is pinned in internal/acp/view_test.go, which
// already imports both packages, so this leaf package stays agent-free.
func TestCompactionSummaryHeader(t *testing.T) {
	for _, method := range []string{"", "single", "chunked", "trim", "skipped"} {
		want := "context compacted"
		if method != "" {
			want += " (" + method + ")"
		}
		if got := (&CompactionSummary{Method: method}).Header(); got != want {
			t.Errorf("Header(method=%q) = %q, want %q", method, got, want)
		}
	}
}

// TestCompactionSharedLiterals pins the shared busy/no-summary vocabulary
// (yaah-2q0c): the suffix form is the bare note plus the card separator,
// so a wording change to one re-spells the other.
func TestCompactionSharedLiterals(t *testing.T) {
	if NoSummaryNote != " — "+NoSummaryText {
		t.Errorf("NoSummaryNote = %q, want \" — \" + NoSummaryText (%q)", NoSummaryNote, NoSummaryText)
	}
	if NoSummaryText != "no summary produced" {
		t.Errorf("NoSummaryText = %q, want the shared honest note", NoSummaryText)
	}
	if CompactingNotice != "Compacting…" {
		t.Errorf("CompactingNotice = %q, want the shared busy label", CompactingNotice)
	}
}
