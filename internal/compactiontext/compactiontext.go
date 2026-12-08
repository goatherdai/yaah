// Package compactiontext owns the compaction wording every rendering
// surface shares: the honest "context compacted" done-line, the busy
// label, and the no-summary note. It imports nothing, so both owners of
// the done-line — the automatic path's event ladder
// (internal/agent/events) and the manual :compact path's control plane
// (internal/control) — can call it without coupling their dependency
// closures (yaah-k1og).
package compactiontext

// CompactedLine renders the effective-pass tail of the honest done-line:
// which path ran. The method appears in parentheses when one ran, and the
// line renders bare when it did not.
func CompactedLine(method string) string {
	if method == "" {
		return "context compacted"
	}
	return "context compacted (" + method + ")"
}

const (
	// Compacting is the plain busy label every surface shows while a
	// compaction pass runs: the ACP start-card text, the web status line,
	// and the TUI gauge.
	Compacting = "Compacting…"

	// NoSummaryText is the bare honest failure note for a pass that
	// summarized messages but produced no summary text.
	NoSummaryText = "no summary produced"

	// NoSummaryNote is the card-suffix form of NoSummaryText, appended to
	// a compaction card header in the same case.
	NoSummaryNote = " — " + NoSummaryText
)

// After composes the readable record that rides under a compaction card
// header: the summary, with the pass's own caveat note (e.g. a cooldown
// notice) after it rather than dropped. A note without a summary already
// IS the honest done-line — the event ladder returns the note verbatim —
// so callers must not re-append it: an empty summary yields an empty
// body, never the note again.
func After(summary, note string) string {
	if summary == "" {
		return ""
	}
	if note == "" {
		return summary
	}
	return summary + "\n\n" + note
}
