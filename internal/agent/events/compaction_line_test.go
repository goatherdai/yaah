package events

import "testing"

// TestCompactionDoneEvent_HonestDoneLine pins the shared ladder table
// (yaah-2q0c): the honest one-line completion signal every surface renders
// verbatim — which path ran, or why nothing changed. No token arithmetic,
// no percentages, no savings/elapsed (yaah-28md). The surfaces pin their
// own render against ev.HonestDoneLine() (ACP fallback line and chunk body,
// REPL stderr line, web status/card header, TUI compact-row tag), so a
// wording change lands here and fails those tests until they pick it up.
func TestCompactionDoneEvent_HonestDoneLine(t *testing.T) {
	cases := []struct {
		name string
		ev   CompactionDoneEvent
		want string
	}{
		{
			name: "skipped pass claims nothing",
			ev:   CompactionDoneEvent{Method: "skipped", BeforeTokens: 1000, AfterTokens: 1000},
			want: "context unchanged",
		},
		{
			name: "skipped pass carries its note",
			ev:   CompactionDoneEvent{Method: "skipped", IneffectiveNote: "nothing to summarize — conversation fits the preserve budget"},
			want: "nothing to summarize — conversation fits the preserve budget",
		},
		{
			name: "OldMsgCount zero wins over a stray summary",
			ev:   CompactionDoneEvent{Method: "trim", OldMsgCount: 0, Summary: "stale"},
			want: "context unchanged",
		},
		{
			name: "no-op trim keeps its note",
			ev:   CompactionDoneEvent{Method: "trim", BeforeTokens: 1000, AfterTokens: 1000, IneffectiveNote: "summarization failed (placeholder); trim dropped nothing"},
			want: "summarization failed (placeholder); trim dropped nothing",
		},
		{
			name: "trim fallback note is the line",
			ev:   CompactionDoneEvent{Method: "trim", OldMsgCount: 4, KeepMsgCount: 6, IneffectiveNote: "summarization failed (timeout); old messages trimmed"},
			want: "summarization failed (timeout); old messages trimmed",
		},
		{
			name: "summarizing pass without summary or note still names the path",
			ev:   CompactionDoneEvent{Method: "trim", OldMsgCount: 4},
			want: "context compacted (trim)",
		},
		{
			name: "effective pass names the method",
			ev:   CompactionDoneEvent{Method: "single", OldMsgCount: 3, KeepMsgCount: 10, Summary: "## Earlier discussion"},
			want: "context compacted (single)",
		},
		{
			name: "summary with a rider note still names the method",
			ev:   CompactionDoneEvent{Method: "chunked", OldMsgCount: 9, Summary: "body", IneffectiveNote: "provider cooling down"},
			want: "context compacted (chunked)",
		},
		{
			name: "unknown method renders bare",
			ev:   CompactionDoneEvent{OldMsgCount: 3},
			want: "context compacted",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.ev.HonestDoneLine(); got != tc.want {
				t.Fatalf("HonestDoneLine() = %q, want %q", got, tc.want)
			}
		})
	}
}
