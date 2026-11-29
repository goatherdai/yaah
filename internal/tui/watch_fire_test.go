package tui

import (
	"strings"
	"testing"
)

// TestWatchFire_RendersToolLine pins the fire row: a tool-style one-liner with
// the 👀 icon, the condition-only summary, and the hot-pink WatchFire role —
// deliberately NOT a user-prompt row (no 🍖 prefix, no prompt anchor).
func TestWatchFire_RendersToolLine(t *testing.T) {
	ui := New("test")
	ui.addWatchFire("file:tmp/ci-green")
	ui.refreshMessages()

	if n := ui.tr.Len(); n != 1 {
		t.Fatalf("transcript items = %d, want 1", n)
	}
	if it := ui.tr.ItemAt(0); it.IsPrompt {
		t.Fatalf("watch fire rendered as a user prompt: %+v", it)
	}
	buf := ui.tr.PaintedText()
	if !strings.Contains(buf, watchFireIcon) {
		t.Errorf("fire row lacks the %q icon: %q", watchFireIcon, buf)
	}
	if !strings.Contains(buf, "file:tmp/ci-green") {
		t.Errorf("fire row lacks the condition summary: %q", buf)
	}
	if !strings.Contains(buf, ui.Theme.WatchFire) {
		t.Errorf("fire summary is not painted in the WatchFire color %q: %q", ui.Theme.WatchFire, buf)
	}
	if strings.Contains(buf, "🍖") {
		t.Errorf("fire row used the user-prompt prefix: %q", buf)
	}
}

// TestWatchFire_BatchIsOneLine pins batching: several conditions fired into one
// wake render as a single row carrying every condition, with one icon.
func TestWatchFire_BatchIsOneLine(t *testing.T) {
	ui := New("test")
	ui.addWatchFire("job:bg-1 · file:tmp/ci-green")
	ui.refreshMessages()

	buf := ui.tr.PaintedText()
	if !strings.Contains(buf, "job:bg-1") || !strings.Contains(buf, "file:tmp/ci-green") {
		t.Fatalf("batched fire row lost a condition: %q", buf)
	}
	if got := strings.Count(buf, watchFireIcon); got != 1 {
		t.Errorf("batched fire should be one row, icon count = %d: %q", got, buf)
	}
}

// TestWatchFire_ResumeParity pins that a persisted fire (restored HistoryWatch)
// renders byte-for-byte like the live row: same icon, same hot-pink summary,
// same tool-line geometry. The live event drives it from the typed summary; the
// resume path reconstructs the summary from the persisted digest.
func TestWatchFire_ResumeParity(t *testing.T) {
	live := New("test")
	live.addWatchFire("http:https://example.com/x")
	live.refreshMessages()

	restored := New("test")
	restored.SetHistory([]HistoryItem{{Kind: HistoryWatch, Text: "http:https://example.com/x"}})
	restored.restoreHistory()
	restored.refreshMessages()

	if got, want := restored.tr.PaintedText(), live.tr.PaintedText(); got != want {
		t.Fatalf("resumed fire row differs from live:\nlive   = %q\nresume = %q", want, got)
	}
}
