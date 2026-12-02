package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/reasoning"
)

// reasoning_live_test.go — the live reasoning path at the app level (Stage C of
// yaah-74ff, yaah-ztz5; tool-like blocks from yaah-u8pf): ThinkingEvent deltas
// captured into ONE reasoning block per thinking phase, whose HEADER paints at
// the default zoom level as a running (⟳) or completed (✓) tool-like line, whose
// body the detail rung or Ctrl+R reveals, and which paints exactly like the
// block a resume seeds once its phase has sealed.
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
//
// The failure diagnostic is read NON-fatally. Reading the blocks through onUI
// would t.Fatal from inside the probe — on a queue that stopped servicing
// updates that abort replaces the report the caller needs, and a diagnostic is
// not a place to fail the test a second way.
func waitReasoningBlocks(t *testing.T, ui *App, want ...string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got := make(chan bool, 1)
		ui.queueUpdate(func() { got <- slices.Equal(collectReasoningTexts(ui), want) })
		select {
		case v := <-got:
			if v {
				return
			}
		case <-time.After(time.Second):
			t.Fatalf("live reasoning blocks never became %q: the UI queue never serviced a probe", want)
		}
	}
	have, ok := peekReasoningTexts(ui)
	if !ok {
		t.Fatalf("live reasoning blocks never became %q (the held blocks could not be read: the UI queue is stuck)", want)
	}
	t.Fatalf("live reasoning blocks never became %q (have %q)", want, have)
}

// peekReasoningTexts is the non-fatal twin of reasoningBlockTexts for use in a
// failure diagnostic: it reports what it could read and whether the queue
// serviced the read at all, instead of failing from inside the probe.
func peekReasoningTexts(ui *App) ([]string, bool) {
	got := make(chan []string, 1)
	ui.queueUpdate(func() { got <- collectReasoningTexts(ui) })
	select {
	case v := <-got:
		return v, true
	case <-time.After(time.Second):
		return nil, false
	}
}

// activityRow returns the painted row carrying the activity line (the one that
// shows the reasoning preview). Painted cells, not the widget's field: the
// preview only counts if it reaches the screen.
//
// The reasoning BLOCK's header names the section too, so the block row is
// excluded: the activity line is the row without the block's brain icon.
func activityRow(t *testing.T, rows []string) string {
	t.Helper()
	for _, r := range rows {
		if strings.Contains(r, "Reasoning") && !strings.Contains(r, reasoning.Icon) {
			return r
		}
	}
	t.Fatalf("no painted row carries the activity line:\n%s", screenText(rows))
	return ""
}

// reasoningHeaderRows returns the painted rows carrying a reasoning block's
// header. The brain icon is the discriminator: it is on the header and nowhere
// else on screen (the activity line has no icon, and a tool block names a tool).
func reasoningHeaderRows(rows []string) []string {
	var out []string
	for _, r := range rows {
		if strings.Contains(r, reasoning.Icon) && strings.Contains(r, reasoning.Label) {
			out = append(out, r)
		}
	}
	return out
}

// blockRows returns the painted rows of every reasoning section — the header
// plus the body below it, clipped to the transcript's content width. It is the
// comparable unit for the live-versus-resumed convergence check: the rows around
// the section belong to the rest of the session, and everything to the right of
// the message column belongs to the info pane, whose content reflects per-app
// state (provider, usage) that has nothing to do with the block.
//
// The section ends at the blank separator row that follows it (messages.EmitItem
// hands every reasoning block one). The blank test runs on the CLIPPED row, not
// on the screen row: a blank conversation row still carries the info pane at the
// right margin, so the raw row never trims to empty and an unclipped test would
// run on to the input box. The fixtures here hold no blank line inside a phase
// body, so the first blank row after header+body is the section's end.
func blockRows(rows []string, width int) []string {
	var out []string
	collecting := false
	for _, r := range rows {
		runes := []rune(r)
		if width > 0 && len(runes) > width {
			runes = runes[:width]
		}
		row := string(runes)
		if strings.Contains(r, reasoning.Icon) && strings.Contains(r, reasoning.Label) {
			collecting = true
		} else if collecting && len(out) >= 2 && strings.TrimSpace(row) == "" {
			break
		}
		if !collecting {
			continue
		}
		out = append(out, row)
	}
	return out
}

// TestLiveReasoning_HeaderPaintsAtTheDefaultLevel is requirement 6 of
// yaah-u8pf: the reasoning HEADER is a tool-like line, so it paints at the
// DEFAULT zoom level — no rung exists solely to reveal the block — and it
// carries the running chevron while its phase streams and the completed check
// once the phase seals. The BODY is the detail rung's (or Ctrl+R's) addition.
func TestLiveReasoning_HeaderPaintsAtTheDefaultLevel(t *testing.T) {
	ui, paint := livePaintedApp(t)
	if got := ui.tr.Level(); got != colors.DefaultLevel {
		t.Fatalf("the fixture starts at level %d, want the default %d", got, colors.DefaultLevel)
	}

	// RUNNING: the phase is open, so the header paints the running chevron.
	ui.HandleEvent(&agent.ThinkingEvent{Text: "consider the seam"})
	waitReasoningBlocks(t, ui, "consider the seam")
	headers := reasoningHeaderRows(paint())
	if len(headers) != 1 {
		t.Fatalf("the default level painted %d reasoning headers, want exactly 1", len(headers))
	}
	if !strings.Contains(headers[0], "⟳") {
		t.Fatalf("the running header lost its chevron: %q", headers[0])
	}
	if strings.Contains(headers[0], "✓") {
		t.Fatalf("a running phase painted the completed check: %q", headers[0])
	}
	if !strings.Contains(headers[0], reasoning.Icon) {
		t.Fatalf("the header lost its brain icon: %q", headers[0])
	}

	// DONE: the answer token seals the phase, and the same header becomes the
	// completed check a Done tool block paints. Sealing first is also what takes
	// the text off the activity line, so the body assertion below is about the
	// transcript and not about the preview.
	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "the answer"})
	rows := paint()
	headers = reasoningHeaderRows(rows)
	if len(headers) != 1 {
		t.Fatalf("the seal painted %d reasoning headers, want exactly 1", len(headers))
	}
	if !strings.Contains(headers[0], "✓") {
		t.Fatalf("the sealed header lost the completed check: %q", headers[0])
	}
	if strings.Contains(headers[0], "⟳") {
		t.Fatalf("the sealed header still paints the running chevron: %q", headers[0])
	}
	if got := screenText(rows); strings.Contains(got, "consider the seam") {
		t.Fatalf("the default level painted the reasoning body:\n%s", got)
	}

	// The BODY is what the detail rung adds — no toggle needed there.
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelDetail) })
	if got := screenText(paint()); !strings.Contains(got, "consider the seam") {
		t.Fatalf("the detail level did not paint the reasoning body:\n%s", got)
	}

	// The output rung still hides the block whole: level 0 is prompts and the
	// model's own text.
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelOutput) })
	rows = paint()
	if got := reasoningHeaderRows(rows); len(got) != 0 {
		t.Fatalf("the output level painted the reasoning header: %q", got)
	}
	if got := screenText(rows); strings.Contains(got, "consider the seam") {
		t.Fatalf("the output level painted the reasoning body:\n%s", got)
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
	// The default rung: there the body is folded, so "the collapsed block paints
	// no body" is a claim about the header-only rendering.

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
	onUI(t, ui, func() {
		ui.setZoomLevel(colors.LevelDetail) // the body, without a toggle
		ui.toggleAllReasoning()
	})

	got := screenText(paint())
	if n := len(reasoningHeaderRows(paint())); n != 1 {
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

	rows := paint()
	headers := reasoningHeaderRows(rows)
	if len(headers) != 2 {
		t.Fatalf("two phases did not paint two reasoning blocks:\n%s", screenText(rows))
	}
	// The first sealed (the answer token bounded it), the second is still open.
	if !strings.Contains(headers[0], "✓") {
		t.Errorf("the sealed first phase did not paint the completed check: %q", headers[0])
	}
	if !strings.Contains(headers[1], "⟳") {
		t.Errorf("the still-open second phase did not paint the chevron: %q", headers[1])
	}
}

// TestLiveReasoning_TurnEndDoesNotDuplicate pins the turn-end seal: the sweep
// at DoneEvent has nothing to settle in a reasoning block, so the turn must not
// resurrect, re-text or duplicate it.
//
// The duplicate check alone is weak — the seal's rewrite is an Unchanged no-op,
// so deleting the DoneEvent seal entirely leaves the painted rows identical. The
// second leg closes that: a delta after the turn end opens a NEW phase, which
// only holds if the turn end closed the first one.
func TestLiveReasoning_TurnEndDoesNotDuplicate(t *testing.T) {
	ui, paint := livePaintedApp(t)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelDetail) })

	ui.HandleEvent(&agent.ThinkingEvent{Text: "thought before the turn ended"})
	waitReasoningBlocks(t, ui, "thought before the turn ended")

	ui.HandleEvent(&agent.DoneEvent{})
	if got := reasoningBlockTexts(t, ui); len(got) != 1 || got[0] != "thought before the turn ended" {
		t.Fatalf("the turn end changed the reasoning blocks: %q", got)
	}
	if rows := paint(); len(reasoningHeaderRows(rows)) != 1 {
		t.Fatalf("the turn end painted a duplicate reasoning block:\n%s", screenText(rows))
	}
	// The turn end SEALS the open phase, so the block settles to the completed
	// check rather than keeping a chevron nothing will ever retire.
	if headers := reasoningHeaderRows(paint()); !strings.Contains(headers[0], "✓") {
		t.Fatalf("the turn end left the block painting as running: %q", headers[0])
	}

	ui.HandleEvent(&agent.ThinkingEvent{Text: "thought after the turn ended"})
	waitReasoningBlocks(t, ui, "thought before the turn ended", "thought after the turn ended")
	if rows := paint(); len(reasoningHeaderRows(rows)) != 2 {
		t.Fatalf("a delta after the turn end extended the sealed phase instead of opening a new one:\n%s",
			screenText(rows))
	}
}

// TestLiveReasoning_ClearDropsTheOpenPhase pins :clear against the phase that
// was open when the transcript went away. Left alone, the next non-thinking
// event seals that phase and re-injects its ENTIRE pre-clear text into the
// emptied transcript as a brand-new block — the clear would resurrect the
// conversation it just deleted.
func TestLiveReasoning_ClearDropsTheOpenPhase(t *testing.T) {
	ui, paint := livePaintedApp(t)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelDetail) })

	ui.HandleEvent(&agent.ThinkingEvent{Text: "pre-clear thought "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "keeps growing"})
	waitReasoningBlocks(t, ui, "pre-clear thought keeps growing")

	onUI(t, ui, func() { ui.clearConversation() })

	// A non-thinking event seals the phase: the emptied transcript stays empty.
	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "the answer"})
	if got := reasoningBlockTexts(t, ui); len(got) != 0 {
		t.Fatalf(":clear let the open phase seal its pre-clear text into the emptied transcript: %q", got)
	}
	if rows := paint(); len(reasoningHeaderRows(rows)) != 0 {
		t.Fatalf(":clear left a reasoning block painted:\n%s", screenText(rows))
	}

	// A delta after the clear opens a FRESH phase holding only its own text.
	ui.HandleEvent(&agent.ThinkingEvent{Text: "fresh thought"})
	waitReasoningBlocks(t, ui, "fresh thought")

	// The phase id is monotonic, so the fresh block cannot collide with the one
	// the cleared conversation dropped (a reset id would make a late update
	// land on a block that no longer exists, or on one it never owned).
	var ids []string
	onUI(t, ui, func() {
		for i := 0; i < ui.tr.Len(); i++ {
			if rb := ui.tr.ItemAt(i).ReasBlock; rb != nil {
				ids = append(ids, rb.ID())
			}
		}
	})
	if len(ids) != 1 || ids[0] != liveReasoningID(2) {
		t.Fatalf("the post-clear phase's blocks = %q, want one %q (thinkingPhase must stay monotonic)",
			ids, liveReasoningID(2))
	}

	onUI(t, ui, func() { ui.toggleAllReasoning() })
	got := screenText(paint())
	if !strings.Contains(got, "fresh thought") {
		t.Fatalf("the post-clear phase's own text never painted:\n%s", got)
	}
	if strings.Contains(got, "pre-clear thought") {
		t.Fatalf(":clear resurrected the pre-clear text:\n%s", got)
	}
}

// TestLiveReasoning_CtrlRTogglesTheBlock pins the reader's manual override on a
// LIVE block: Ctrl+R iterates ReasBlock items, so a block that only ever
// existed as an activity preview could never respond to it. The key-to-handler
// mapping itself is pinned by toggle_at_view_test.go; this drives the handler
// the key reaches.
func TestLiveReasoning_CtrlRTogglesTheBlock(t *testing.T) {
	ui, paint := livePaintedApp(t)
	// The DEFAULT level on purpose: there the body is folded, so the toggle is
	// the only thing that can reveal it (at the detail rung the level already
	// expands bodies and the toggle would prove nothing).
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
//
// "Clips" is not the pin — "to 60" is. The fixture is 76 runes, so the clip
// boundary cuts the BOUNDARY token in half: "BOUN" goes with the dropped head
// and "DARY" opens what the reader sees. Both sides are asserted, which is what
// a 40-rune or 61-rune mis-edit would break (the earlier fixture only proved
// that SOMETHING was clipped).
func TestLiveReasoning_ActivityPreviewStillClipsTo60Runes(t *testing.T) {
	ui, paint := livePaintedApp(t)
	long := "HEAD-DROPPED" + "BOUNDARY" + strings.Repeat("x", 44) + " TAIL-UNIQUE"
	runes := []rune(long)
	if len(runes) != 76 {
		t.Fatalf("the fixture is %d runes, want 76: 16 the preview drops and 60 it keeps", len(runes))
	}
	ui.HandleEvent(&agent.ThinkingEvent{Text: long})
	waitReasoningBlocks(t, ui, long)

	row := activityRow(t, paint())
	if !strings.HasSuffix(row, string(runes[16:])) {
		t.Fatalf("the activity preview does not end with the delta's trailing 60 runes:\nrow=%q", row)
	}
	if strings.HasSuffix(row, string(runes[15:])) {
		t.Fatalf("the activity preview kept 61 runes; the clip is exactly 60:\nrow=%q", row)
	}
	if strings.Contains(row, "BOUN") {
		t.Fatalf("the activity preview stopped clipping the head of the delta:\nrow=%q", row)
	}

	onUI(t, ui, func() {
		ui.setZoomLevel(colors.LevelDetail)
		ui.toggleAllReasoning()
	})
	if got := screenText(paint()); !strings.Contains(got, "BOUNDARY") {
		t.Fatalf("the reasoning block did not keep the whole phase text (the head the preview drops):\n%s", got)
	}
}

// TestLiveReasoning_SealRepairsADroppedTail is the seal's raison d'être. The
// coalesced thinking update is LOSSY by design — a saturated queue drops it —
// so a phase's trailing deltas may never reach a block through that path at all.
// The seal's CRITICAL write is the only one no drop can take away, and the block
// must hold the FULL phase text even though no coalesced update ever ran.
func TestLiveReasoning_SealRepairsADroppedTail(t *testing.T) {
	ui := newQueuedApp(t)
	sim := setupSim(t, ui)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelDetail) })
	paint := func() []string {
		var rows []string
		onUI(t, ui, func() {
			ui.refreshMessages()
			rows = paintScreen(t, ui, sim, 40)
		})
		return rows
	}

	// Saturation is the production drop made deterministic: the consumer is
	// parked inside an event, the queue is full and every fallback runner is
	// held, so the non-critical coalesced update is refused instead of scheduled.
	restore := saturate(t, ui)
	drops := ui.uiEventDrops.Load()
	ui.HandleEvent(&agent.ThinkingEvent{Text: "alpha "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "beta "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "gamma"})
	dropped := ui.uiEventDrops.Load()
	restore()
	if dropped == drops {
		t.Fatal("no coalesced thinking update was dropped; the fixture never exercised the repair")
	}
	if got := reasoningBlockTexts(t, ui); len(got) != 0 {
		t.Fatalf("a dropped coalesced update still created a block: %q", got)
	}

	// Any non-thinking event seals, and the seal's critical write repairs the
	// loss with the phase's whole accumulated text.
	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "the answer"})
	waitReasoningBlocks(t, ui, "alpha beta gamma")

	onUI(t, ui, func() { ui.toggleAllReasoning() })
	if got := screenText(paint()); !strings.Contains(got, "alpha beta gamma") {
		t.Fatalf("the seal did not repair the dropped tail; the block holds a fragment:\n%s", got)
	}
}

// TestLiveReasoning_LiveBlockIsAdditionalToRestoredOnes pins the id namespace
// split (live-reason-<n> vs history-reason-<i>): a live phase APPENDS to a
// resumed transcript instead of mutating or reusing a restored block. Sharing
// the namespace would make the first delta of a resumed session overwrite the
// restored history-reason-0.
func TestLiveReasoning_LiveBlockIsAdditionalToRestoredOnes(t *testing.T) {
	ui, paint := livePaintedApp(t)
	onUI(t, ui, func() {
		ui.SetHistory([]HistoryItem{
			{Kind: HistoryAssistant, Text: "first answer", Reasoning: "restored one"},
			{Kind: HistoryAssistant, Text: "second answer", Reasoning: "restored two"},
		})
		ui.restoreHistory()
		ui.setZoomLevel(colors.LevelDetail)
	})

	ui.HandleEvent(&agent.ThinkingEvent{Text: "live phase "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "text"})
	waitReasoningBlocks(t, ui, "restored one", "restored two", "live phase text")

	onUI(t, ui, func() { ui.toggleAllReasoning() })
	// The live block sits at the log tail, so it is inside the painted window:
	// once only — a live phase that reused a restored block would paint its own
	// text nowhere, and one that re-appended per delta would paint it twice.
	if got := screenText(paint()); strings.Count(got, "live phase text") != 1 {
		t.Fatalf("the live phase's own block painted %d times, want once:\n%s",
			strings.Count(got, "live phase text"), got)
	}
}

// TestLiveReasoning_MatchesTheResumedRendering is Stage C's convergence
// requirement, extended by yaah-u8pf to the block STATE: the same text, reached
// by live streaming and by a resumed message, must paint the same rows once the
// live phase has sealed. The seal is the only difference the two may ever have —
// a live-only marker, a different colour, a different constructor or a settled
// resumed block against a running live one splits the renderings and fails here.
func TestLiveReasoning_MatchesTheResumedRendering(t *testing.T) {
	const phaseText = "the seam converges"

	live, livePaint := livePaintedApp(t)
	onUI(t, live, func() { live.setZoomLevel(colors.LevelDetail) })
	live.HandleEvent(&agent.ThinkingEvent{Text: "the seam "})
	live.HandleEvent(&agent.ThinkingEvent{Text: "converges"})
	live.HandleEvent(&agent.TokenDeltaEvent{Text: "the answer"})
	waitReasoningBlocks(t, live, phaseText)

	resumed, resumedPaint := livePaintedApp(t)
	onUI(t, resumed, func() {
		resumed.SetHistory([]HistoryItem{{
			Kind:      HistoryAssistant,
			Text:      "the answer",
			Reasoning: phaseText,
		}})
		resumed.restoreHistory()
		resumed.setZoomLevel(colors.LevelDetail)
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

// heldQueueApp returns an app whose UI event queue is never consumed, plus the
// simulation screen it paints on. A HELD queue is what the two tests below
// need: the windows they pin are PENDING queued writes, so the queue has to be
// able to hold them and let the test decide when they run. gateApp's queue is
// undrained by construction (render_gate_test.go), and with no consumer
// goroutine there is no painter to race, so the model writes and paints below
// run directly on the test goroutine — the shape the render-gate tests use.
func heldQueueApp(t *testing.T) (*App, tcell.SimulationScreen) {
	t.Helper()
	ui := gateApp()
	sim := setupSim(t, ui)
	return ui, sim
}

// drainNextHeld runs the oldest queued UI event on the test goroutine — one
// step of a live consumer's work — and reports whether there was one.
func drainNextHeld(t *testing.T, ui *App) bool {
	t.Helper()
	var ev uiEvent
	select {
	case ev = <-ui.uiEventCh:
	default:
		return false
	}
	if ev.fn != nil {
		ev.fn()
	}
	return true
}

// drainHeld runs every queued UI event on the test goroutine in queue order,
// including the ones events themselves enqueue (a re-armed coalesced slot, a
// markDirty refresh) — exactly what a consumer picks up. It reports how many
// ran. The bound turns a runaway re-arm into a diagnostic instead of a hang.
func drainHeld(t *testing.T, ui *App) int {
	t.Helper()
	n := 0
	for drainNextHeld(t, ui) {
		n++
		if n > 4*uiEventQueueSize {
			t.Fatalf("the UI queue never went quiet: %d events drained", n)
		}
	}
	return n
}

// paintHeld refreshes and paints on the test goroutine (see heldQueueApp).
func paintHeld(t *testing.T, ui *App, sim tcell.SimulationScreen) []string {
	t.Helper()
	ui.refreshMessages()
	return paintScreen(t, ui, sim, 40)
}

// paintedRow returns the index of the first painted row containing text.
func paintedRow(t *testing.T, rows []string, text string) int {
	t.Helper()
	for i, r := range rows {
		if strings.Contains(r, text) {
			return i
		}
	}
	t.Fatalf("%q never painted:\n%s", text, screenText(rows))
	return -1
}

// TestLiveReasoning_BlockOrderFollowsPhaseOrder pins the coalesced slot's PHASE
// CAPTURE (PR #621 review finding 1). The slot coalesces, so phase A's slot can
// still be PENDING when a non-thinking event seals A — queuing A's seal write
// behind it — and phase B's deltas have already coalesced into that same slot.
// A slot that reads the phase at SERVICE time then writes B into the transcript
// first, and A's seal write lands behind it: the blocks paint in REVERSE phase
// order on an ordinary, unsaturated FIFO.
//
// The fixture delivers both phases before the queue is allowed to run at all,
// which is the only shape that reaches the defect — draining in between lets
// the slot serve its own phase and hides it.
func TestLiveReasoning_BlockOrderFollowsPhaseOrder(t *testing.T) {
	ui, sim := heldQueueApp(t)
	ui.setZoomLevel(colors.LevelDetail)

	ui.HandleEvent(&agent.ThinkingEvent{Text: "alpha phase "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "alpha grows"})
	// Any non-thinking event seals phase A, queuing its critical write.
	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "the answer"})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "bravo phase "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "bravo grows"})

	if n := drainHeld(t, ui); n == 0 {
		t.Fatal("no UI update was ever queued; the fixture never reached the queue")
	}

	// Log order first: each phase reached its OWN block, whole. Reported with
	// Errorf, not Fatalf, so a mutant run shows this facet AND the painted one
	// below instead of stopping at the first.
	want := []string{"alpha phase alpha grows", "bravo phase bravo grows"}
	if got := collectReasoningTexts(ui); !slices.Equal(got, want) {
		t.Errorf("reasoning blocks = %q, want %q (log order: the sealed phase first)", got, want)
	}

	ui.toggleAllReasoning()
	rows := paintHeld(t, ui, sim)
	alpha, bravo := paintedRow(t, rows, "alpha phase"), paintedRow(t, rows, "bravo phase")
	if alpha > bravo {
		t.Fatalf("the sealed phase painted BELOW the phase that followed it (rows %d and %d): a stale coalesced slot materialised the later phase first:\n%s",
			alpha, bravo, screenText(rows))
	}
	got := screenText(rows)
	if !strings.Contains(got, "alpha grows") || !strings.Contains(got, "bravo grows") {
		t.Fatalf("a phase painted incompletely:\n%s", got)
	}
}

// TestLiveReasoning_ClearDropsThePendingSeal is the other half of :clear (PR
// #621 review finding 2).
// TestLiveReasoning_ClearDropsTheOpenPhase covers a phase still OPEN at the
// clear; this covers one already SEALED, whose critical write is sitting on the
// UI queue holding the phase's whole pre-clear text. Nothing reachable from
// :clear can cancel a queued update, so that write runs after Tr.Clear(), finds
// no block under its id and APPENDS one — the clear resurrects the conversation
// it just deleted.
func TestLiveReasoning_ClearDropsThePendingSeal(t *testing.T) {
	ui, sim := heldQueueApp(t)
	ui.setZoomLevel(colors.LevelDetail)

	ui.HandleEvent(&agent.ThinkingEvent{Text: "pre-clear thought "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "keeps growing"})
	// Let the phase's coalesced slot run, so what stays pending below is the
	// SEAL write alone — the write this test is about.
	if !drainNextHeld(t, ui) {
		t.Fatal("the coalesced thinking update was never queued")
	}
	if got, want := collectReasoningTexts(ui), []string{"pre-clear thought keeps growing"}; !slices.Equal(got, want) {
		t.Fatalf("the live block before the seal = %q, want %q", got, want)
	}

	// A non-thinking event SEALS the phase: its critical write carries the
	// captured pre-clear text and is now queued, unserviced.
	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "the answer"})

	// :clear runs while that write is still pending. Draining first would
	// service it and hide the defect this test exists for.
	ui.clearConversation()

	if !drainNextHeld(t, ui) {
		t.Fatal("the seal write was never queued; the fixture never exercised a pending seal")
	}
	drainHeld(t, ui)

	if got := collectReasoningTexts(ui); len(got) != 0 {
		t.Fatalf("the pending seal write resurrected the cleared phase as %q", got)
	}

	ui.toggleAllReasoning()
	rows := paintHeld(t, ui, sim)
	if got := reasoningHeaderRows(rows); len(got) != 0 {
		t.Fatalf(":clear left a reasoning block painted at the detail level: %q", got)
	}
	if got := screenText(rows); strings.Contains(got, "pre-clear thought") {
		t.Fatalf(":clear resurrected the pre-clear text:\n%s", got)
	}
}

// TestLiveReasoning_SuppressedGrowthPaintsFreshText pins the rows-cache half of
// the suppressed growth (PR #621 review, Stage C). A suppressed EXPANDED block
// paints nothing, so growing it schedules no repaint — but the transcript's row
// cache may still hold the DETAIL-level rendering from before the zoom-out, and
// a repaint at the suppressed level only re-wraps the painted window. Zooming
// back in is then a cache HIT (same width, same gen, same level) and paints the
// text the block held before it grew.
//
// The zoom here is applied through the transcript's own level seam, which is
// what setZoomLevel wraps: the state the model is in for the window between a
// zoom and the repaint that follows it, where a streamed chunk can land. The
// off-window shape — a block outside the painted window while it grows — is
// pinned at the model layer in transcript/reasoning_live_test.go, where the
// window mechanics live.
func TestLiveReasoning_SuppressedGrowthPaintsFreshText(t *testing.T) {
	ui, sim := heldQueueApp(t)
	ui.setZoomLevel(colors.LevelDetail)

	ui.HandleEvent(&agent.ThinkingEvent{Text: "ALPHA-ONLY-TOKEN"})
	drainHeld(t, ui)
	ui.toggleAllReasoning() // the reader unfolds the section mid-stream
	rows := paintHeld(t, ui, sim)
	if !strings.Contains(screenText(rows), "ALPHA-ONLY-TOKEN") {
		t.Fatalf("the expanded live block did not paint its text:\n%s", screenText(rows))
	}
	// Settle the refresh markDirty queued, so the cost measurement below sees
	// only the growth's own work.
	drainHeld(t, ui)

	// Zoom out to the output level, which suppresses reasoning whole, and let a
	// chunk land there: nothing may repaint, and no rebuild may be scheduled.
	ui.tr.SetLevel(colors.LevelOutput)
	renders := ui.tr.FullRenders()
	ui.HandleEvent(&agent.ThinkingEvent{Text: " BRAVO-NEW"})
	drainHeld(t, ui)
	if got := ui.tr.FullRenders(); got != renders {
		t.Fatalf("suppressed growth forced %d full render(s), want none: every delta would re-wrap the window",
			got-renders)
	}

	// Back at the detail level the block must paint what it holds NOW.
	ui.setZoomLevel(colors.LevelDetail)
	rows = paintHeld(t, ui, sim)
	if got := strings.Join(blockRows(rows, ui.pane.ContentWidth()), "\n"); !strings.Contains(got, "BRAVO-NEW") {
		t.Fatalf("zooming back to the detail level painted the PRE-growth rows the cache still held:\n%s",
			screenText(rows))
	}
}

// TestLiveReasoning_AnswerOrderAcrossPhases pins where the answer goes when the
// model thinks again after it (PR #621 review, Stage C). Answer tokens are only
// BUFFERED by TokenDeltaEvent; nothing but a flush turns them into an item. A
// ThinkingEvent queues the new phase's block write immediately, so without a
// flush at that boundary the buffered answer is appended by whatever flushes
// later — after the newer phase's block — and the reader sees thinking A,
// thinking B, then the answer that was actually produced between them.
//
// Held queue throughout: the defect is a QUEUE ORDER, so the events must land
// before the consumer runs at all.
func TestLiveReasoning_AnswerOrderAcrossPhases(t *testing.T) {
	ui, sim := heldQueueApp(t)
	ui.setZoomLevel(colors.LevelDetail)

	ui.HandleEvent(&agent.ThinkingEvent{Text: "alpha phase "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "alpha grows"})
	// The answer the model produced between the two phases: buffered, not an
	// item, when the next phase starts.
	ui.HandleEvent(&agent.TokenDeltaEvent{Text: "THEANSWERTOKEN"})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "bravo phase "})
	ui.HandleEvent(&agent.ThinkingEvent{Text: "bravo grows"})
	ui.HandleEvent(&agent.FlushEvent{})

	if n := drainHeld(t, ui); n == 0 {
		t.Fatal("no UI update was ever queued; the fixture never reached the queue")
	}

	ui.toggleAllReasoning()
	rows := paintHeld(t, ui, sim)
	alpha := paintedRow(t, rows, "alpha grows")
	answer := paintedRow(t, rows, "THEANSWERTOKEN")
	bravo := paintedRow(t, rows, "bravo phase")
	if alpha >= answer || answer >= bravo {
		t.Fatalf("painted rows alpha=%d answer=%d bravo=%d: the answer belongs between the phases it was produced between:\n%s",
			alpha, answer, bravo, screenText(rows))
	}
}
