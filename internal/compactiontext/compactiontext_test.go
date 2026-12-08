package compactiontext

import "testing"

// TestCompactedLine pins the effective-pass wording both owners of the
// done-line share: the event ladder (agent.CompactionDoneEvent.
// HonestDoneLine) and the manual :compact card header
// (control.CompactionSummary.Header) both call this, so the table is the
// single home of the method-tail spelling (yaah-k1og).
func TestCompactedLine(t *testing.T) {
	cases := []struct {
		name   string
		method string
		want   string
	}{
		{"empty method renders bare", "", "context compacted"},
		{"single", "single", "context compacted (single)"},
		{"chunked", "chunked", "context compacted (chunked)"},
		{"trim", "trim", "context compacted (trim)"},
		{"skipped", "skipped", "context compacted (skipped)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CompactedLine(tc.method); got != tc.want {
				t.Fatalf("CompactedLine(%q) = %q, want %q", tc.method, got, tc.want)
			}
		})
	}
}

// TestSharedConstants pins the busy/no-summary vocabulary byte-for-byte:
// the suffix form is the bare note plus the card separator, so a wording
// change to one re-spells the other.
func TestSharedConstants(t *testing.T) {
	if Compacting != "Compacting…" {
		t.Errorf("Compacting = %q, want the shared busy label", Compacting)
	}
	if NoSummaryText != "no summary produced" {
		t.Errorf("NoSummaryText = %q, want the shared honest note", NoSummaryText)
	}
	if NoSummaryNote != " — "+NoSummaryText {
		t.Errorf("NoSummaryNote = %q, want \" — \" + NoSummaryText (%q)", NoSummaryNote, NoSummaryText)
	}
}

// TestAfter pins the one body renderer every surface composes its
// compaction card with: the summary verbatim, the rider note after it,
// nothing when there is no summary (a note without a summary already IS
// the ladder line — re-appending it would double it).
func TestAfter(t *testing.T) {
	cases := []struct {
		name    string
		summary string
		note    string
		want    string
	}{
		{"summary only", "the summary body", "", "the summary body"},
		{"summary with rider note", "body", "provider cooling down", "body\n\nprovider cooling down"},
		{"note without summary stays the ladder line", "", "provider cooling down", ""},
		{"neither", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := After(tc.summary, tc.note)
			if got != tc.want {
				t.Fatalf("After(%q, %q) = %q, want %q", tc.summary, tc.note, got, tc.want)
			}
		})
	}
}
