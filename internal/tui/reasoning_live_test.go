package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/tui/colors"
)

// reasoning_live_test.go — Stage C of the zoom ladder at the app level
// (yaah-74ff, yaah-ztz5): ThinkingEvent deltas captured into ONE reasoning
// block per thinking phase, painted at zoom 2+, hidden below it, toggled by
// Ctrl+R, and rendered exactly like the block a resume seeds for the same text.
//
// Every "visible" assertion reads PAINTED CELLS through the simulation screen
// (yaah-k4y9's rule on this ladder): a block's field content proves nothing
// about what the reader sees, and a capture that never reaches a render path is
// the dead-knob class the ladder already retired once (:verbose, yaah-ukqp).

// livePaintedApp builds an app whose event queue is drained, plus a paint
// helper. The drain consumer is the only model writer, so the paint runs on the
// UI goroutine too (onUI) — drawing beside it would race it (yaah-aamw).
func livePaintedApp(t *testing.T) (*App, func() []string) {
	t.Helper()
	ui := gateApp()
	drainUIEvents(t, ui)
	sim := setupSim(t, ui)
	paint := func() []string {
		var rows []string
		onUI(t, ui, func() {
			ui.refreshMessages()
			rows = paintScreen(t, ui, sim, 40)
		})
		return rows
	}
	return ui, paint
}

// screenText joins painted rows into one searchable string.
func screenText(rows []string) string { return strings.Join(rows, "\n") }

// reasoningBlockTexts reads the reasoning blocks' text on the UI goroutine. It
// is the STATE probe beside the painted ones: painted cells say what the reader
// sees, this says whether the block kept the whole phase.
func reasoningBlockTexts(t *testing.T, ui *App) []string {
	t.Helper()
	var out []string
	onUI(t, ui, func() { out = append([]string(nil), collectReasoningTexts(ui)...) })
	return out
}

// collectReasoningTexts lists every reasoning block's text, in log order. Must
// run on the UI goroutine.
func collectReasoningTexts(ui *App) []string {
	out := make([]string, 0, 2)
	for i := 0; i < ui.tr.Len(); i++ {
		if rb := ui.tr.ItemAt(i).ReasBlock; rb != nil {
			out = append(out, rb.Content())
		}
	}
	return out
}

// waitReasoningBlocks waits until the reasoning blocks hold exactly want.
func waitReasoningBlocks(t *testing.T, ui *App, want ...string) {
	t.Helper()
	waitForUI(t, ui, func() bool {
		return slices.Equal(collectReasoningTexts(ui), want)
	}, fmt.Sprintf("live reasoning blocks never became %q (have %q)", want, reasoningBlockTexts(t, ui)))
}

// blockRows returns the painted rows of every EXPANDED reasoning section — the
// header through its footer — clipped to the transcript's content width. It is
// the comparable unit for the live-versus-resumed convergence check: the rows
// around the section belong to the rest of the session, and everything to the
// right of the message column belongs to the info pane, whose content reflects
// per-app state (provider, usage) that has nothing to do with the block.
func blockRows(rows []string, width int) []string {
	var out []string
	collecting := false
	for _, r := range rows {
		if strings.Contains(r, "▼ Reasoning") {
			collecting = true
		}
		if !collecting {
			continue
		}
		runes := []rune(r)
		if width > 0 && len(runes) > width {
			runes = runes[:width]
		}
		out = append(out, string(runes))
		if strings.Contains(r, "╰") {
			collecting = false
		}
	}
	return out
}

// TestLiveReasoning_PaintsAtDetailLevelsOnly pins the ladder gate for a LIVE
// block: it is a reasoning item, so the summary and output levels suppress it
// whole and the detail level paints it collapsed.
func TestLiveReasoning_PaintsAtDetailLevelsOnly(t *testing.T) {
	ui, paint := livePaintedApp(t)
	ui.HandleEvent(&agent.ThinkingEvent{Text: "consider the seam"})
	waitReasoningBlocks(t, ui, "consider the seam")

	if got := screenText(paint()); strings.Contains(got, "▶") {
		t.Fatalf("the default (summary) level painted the live reasoning block:\n%s", got)
	}

	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelDetail) })
	if got := screenText(paint()); !strings.Contains(got, "▶ Reasoning") {
		t.Fatalf("zoom 2 did not paint the live reasoning block:\n%s", got)
	}

	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelOutput) })
	if got := screenText(paint()); strings.Contains(got, "▶") {
		t.Fatalf("the output level painted the live reasoning block:\n%s", got)
	}
}

// TestLiveReasoning_GrowsInPlaceWithoutDuplicates pins delta accumulation. The
// publisher hands over CHUNKS, not snapshots (internal/agent/llm/stream.go →
// lifecycle_init.go publishThinking), so a phase's text is their concatenation:
// treating a chunk as a snapshot drops all but the last, and re-appending a
// snapshot duplicates. The painted rows catch both — one header, one body, one
// copy of the whole phase.
func TestLiveReasoning_GrowsInPlaceWithoutDuplicates(t *testing.T) {
	ui, paint := livePaintedApp(t)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelDetail) })

	ui.HandleEvent(&agent.ThinkingEvent{Text: "alpha "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "beta "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "gamma"})
	waitReasoningBlocks(t, ui, "alpha beta gamma")

	// Folded: the section paints its label only, so the body is nowhere on
	// screen even though the block holds all of it.
	if got := screenText(paint()); strings.Contains(got, "alpha") {
		t.Fatalf("the collapsed live block painted its body:\n%s", got)
	}

	// Seal before expanding: the activity line also shows the last delta
	// while thinking, and this assertion counts painted occurrences.
	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "the answer"})
	onUI(t, ui, func() { ui.toggleAllReasoning() })

	got := screenText(paint())
	if n := strings.Count(got, "▼ Reasoning"); n != 1 {
		t.Fatalf("three deltas painted %d reasoning sections, want 1:\n%s", n, got)
	}
	if n := strings.Count(got, "alpha beta gamma"); n != 1 {
		t.Fatalf("the accumulated phase text painted %d times, want exactly once:\n%s", n, got)
	}
	for _, delta := range []string{"alpha", "beta", "gamma"} {
		if n := strings.Count(got, delta); n != 1 {
			t.Fatalf("delta %q painted %d times, want once (a duplicated block or a re-appended snapshot):\n%s",
				delta, n, got)
		}
	}
	if blocks := reasoningBlockTexts(t, ui); len(blocks) != 1 {
		t.Fatalf("three deltas produced %d reasoning blocks, want 1: %q", len(blocks), blocks)
	}
}

// TestLiveReasoning_SealedByTheAnswer pins the end-of-thinking seam: the first
// answer token bounds the phase, so a later delta opens a SECOND phase's block
// instead of extending the sealed one, and the phase's text survives the seal
// intact.
func TestLiveReasoning_SealedByTheAnswer(t *testing.T) {
	ui, paint := livePaintedApp(t)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelDetail) })

	ui.HandleEvent(&agent.ThinkingEvent{Text: "first phase"})
	waitReasoningBlocks(t, ui, "first phase")
	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "the answer"})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "second phase"})
	waitReasoningBlocks(t, ui, "first phase", "second phase")

	if got := screenText(paint()); strings.Count(got, "▶ Reasoning") != 2 {
		t.Fatalf("two phrases did not paint two reasoning blocks:\n%s", got)
	}
}

// TestLiveReasoning_TurnEndDoesNotDuplicate pins the turn-end seal: the sweep
// at DoneEvent has nothing to settle in a reasoning block, so the turn must not
// resurrect, re-text or duplicate it.
func TestLiveReasoning_TurnEndDoesNotDuplicate(t *testing.T) {
	ui, paint := livePaintedApp(t)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelDetail) })

	ui.HandleEvent(&agent.ThinkingEvent{Text: "thought before the turn ended"})
	waitReasoningBlocks(t, ui, "thought before the turn ended")

	ui.HandleEvent(&agent.DoneEvent{})
	if got := reasoningBlockTexts(t, ui); len(got) != 1 || got[0] != "thought before the turn ended" {
		t.Fatalf("the turn end changed the reasoning blocks: %q", got)
	}
	if got := screenText(paint()); strings.Count(got, "▶ Reasoning") != 1 {
		t.Fatalf("the turn end painted a duplicate reasoning block:\n%s", got)
	}
}

// TestLiveReasoning_CtrlRTogglesTheBlock pins the reader's manual override on a
// LIVE block: Ctrl+R iterates ReasBlock items, so a block that only ever
// existed as an activity preview could never respond to it. The key-to-handler
// mapping itself is pinned by toggle_at_view_test.go; this drives the handler
// the key reaches.
func TestLiveReasoning_CtrlRTogglesTheBlock(t *testing.T) {
	ui, paint := livePaintedApp(t)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelDetail) })

	ui.HandleEvent(&agent.ThinkingEvent{Text: "toggle-visible-body"})
	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "the answer"})
	waitReasoningBlocks(t, ui, "toggle-visible-body")

	if got := screenText(paint()); strings.Contains(got, "toggle-visible-body") {
		t.Fatalf("the live block painted its body while collapsed:\n%s", got)
	}
	onUI(t, ui, func() { ui.toggleAllReasoning() })
	if got := screenText(paint()); !strings.Contains(got, "toggle-visible-body") {
		t.Fatalf("Ctrl+R did not expand the live block:\n%s", got)
	}
	onUI(t, ui, func() { ui.toggleAllReasoning() })
	if got := screenText(paint()); strings.Contains(got, "toggle-visible-body") {
		t.Fatalf("Ctrl+R did not collapse the live block again:\n%s", got)
	}
}

// TestLiveReasoning_ActivityPreviewStillClipsTo60Runes pins that the capture is
// ADDITIVE: the reasoning block keeps the whole phase while the activity line
// keeps its 60-rune clip, which is the L0/L1 surface and must not change.
func TestLiveReasoning_ActivityPreviewStillClipsTo60Runes(t *testing.T) {
	ui, paint := livePaintedApp(t)
	// 76 runes: more than the 60 the preview keeps, with unique tokens at both
	// ends so a clipped prefix is distinguishable from a dropped one.
	long := "PREFIX-UNIQUE " + strings.Repeat("x", 50) + " TAIL-UNIQUE"
	ui.HandleEvent(&agent.ThinkingEvent{Text: long})
	waitReasoningBlocks(t, ui, long)

	got := screenText(paint())
	if !strings.Contains(got, "TAIL-UNIQUE") {
		t.Fatalf("the activity preview dropped the tail of the delta:\n%s", got)
	}
	if strings.Contains(got, "PREFIX-UNIQUE") {
		t.Fatalf("the activity preview no longer clips to 60 runes:\n%s", got)
	}

	onUI(t, ui, func() {
		ui.setZoomLevel(colors.LevelDetail)
		ui.toggleAllReasoning()
	})
	if got := screenText(paint()); !strings.Contains(got, "PREFIX-UNIQUE") {
		t.Fatalf("the reasoning block did not keep the whole phase text:\n%s", got)
	}
}

// TestLiveReasoning_MatchesTheResumedRendering is Stage C's convergence
// requirement: the same text, reached by live streaming and by a resumed
// message, must paint the same rows. A live-only marker, a different seed or a
// different constructor splits the two renderings and fails here.
func TestLiveReasoning_MatchesTheResumedRendering(t *testing.T) {
	const phaseText = "the seam converges"

	live, livePaint := livePaintedApp(t)
	onUI(t, live, func() { live.setZoomLevel(colors.LevelDetail) })
	live.HandleEvent(&agent.ThinkingEvent{Text: "the seam "})
	live.HandleEvent(&agent.ThinkingEvent{Text: "converges"})
	live.HandleEvent(&agent.TokenDeltaEvent{Text: "the answer"})
	waitReasoningBlocks(t, live, phaseText)
	onUI(t, live, func() { live.toggleAllReasoning() })

	resumed, resumedPaint := livePaintedApp(t)
	onUI(t, resumed, func() {
		resumed.SetHistory([]HistoryItem{{
			Kind:      HistoryAssistant,
			Text:      "the answer",
			Reasoning: phaseText,
		}})
		resumed.restoreHistory()
		resumed.setZoomLevel(colors.LevelDetail)
		resumed.toggleAllReasoning()
	})

	var width int
	onUI(t, live, func() { width = live.pane.ContentWidth() })

	got, want := blockRows(livePaint(), width), blockRows(resumedPaint(), width)
	if len(want) == 0 {
		t.Fatal("the resumed fixture painted no reasoning section; the comparison would be vacuous")
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("live and resumed reasoning blocks paint differently:\nlive:\n%s\nresumed:\n%s",
			strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
