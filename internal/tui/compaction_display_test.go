package tui

// compaction_display_test.go — yaah-auc6: compaction is ONE tool event in
// the transcript. It renders through the themable toolblock (icon, colors,
// sealed state) exactly like any other tool call, and the compacted context
// lands as normal markdown output. The old double render (a bogus
// "compacting 500K→400K" notice plus a "compacted 98%" stats line) and the
// fake activity gauge are gone. Skipped passes erase nothing and claim
// nothing; manual :compact and the automatic path share one renderer.

import (
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
)

// compactionProbe reads the transcript through the UI queue so the read
// serializes with the event handlers' queued mutations.
func compactionProbe(t *testing.T, ui *App) string {
	t.Helper()
	got := make(chan string, 1)
	ui.queueUpdate(func() {
		ui.refreshMessages()
		got <- ui.tr.PaintedText()
	})
	select {
	case painted := <-got:
		return painted
	case <-time.After(2 * time.Second):
		t.Fatal("compaction probe never serviced")
		return ""
	}
}

// waitPainted polls until the painted transcript contains want. HandleEvent
// enqueues from its own goroutine, so the probe cannot assume the handler has
// already landed.
func waitPainted(t *testing.T, ui *App, want string) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		painted := compactionProbe(t, ui)
		if strings.Contains(painted, want) {
			return painted
		}
		if time.Now().After(deadline) {
			t.Fatalf("painted transcript never contained %q", want)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func seedCompactionConversation(ui *App) {
	// Seed on the UI loop: the refresh goroutine paints the same model, so
	// direct writes from the test goroutine race with it under -race.
	seeded := make(chan struct{})
	ui.queueUpdateCritical(func() {
		ui.AddPrompt("first question")
		ui.appendMessage("first answer")
		ui.AddPrompt("second question")
		ui.appendMessage("second answer")
		close(seeded)
	})
	<-seeded
}

func assertScrollbackIntact(t *testing.T, painted string) {
	t.Helper()
	for _, want := range []string{"first question", "first answer", "second question", "second answer"} {
		if !strings.Contains(painted, want) {
			t.Errorf("compaction erased scrollback item %q", want)
		}
	}
}

// assertNoBogusCompactionStats pins what the owner reported: no before/after
// token arithmetic, no percentage line, no second "compacted" render.
func assertNoBogusCompactionStats(t *testing.T, painted string) {
	t.Helper()
	for _, unwanted := range []string{
		"→500 tokens", "1000→500", "60% saved", "compacted 60%", "98%",
		"0% saved", "compacting (", "context compacted (single): 1000 → 400 tokens",
	} {
		if strings.Contains(painted, unwanted) {
			t.Errorf("bogus compaction stat %q still rendered", unwanted)
		}
	}
}

// countCompactRows reads the model through the UI queue and counts tool
// blocks whose name is "compact" — the structural pin behind "one row, no
// double render", independent of anything the painter's text happens to show.
func countCompactRows(t *testing.T, ui *App) int {
	t.Helper()
	got := make(chan int, 1)
	ui.queueUpdate(func() {
		n := 0
		for i := 0; i < ui.tr.Len(); i++ {
			if tb := ui.tr.ItemAt(i).ToolBlock; tb != nil && tb.Name() == "compact" {
				n++
			}
		}
		got <- n
	})
	select {
	case n := <-got:
		return n
	case <-time.After(2 * time.Second):
		t.Fatal("compact-row probe never serviced")
		return 0
	}
}

// TestCompaction_TagMatchesSharedLadder pins yaah-2q0c: the sealed compact
// row's tag is the shared event ladder (agent.CompactionDoneEvent.
// HonestDoneLine) rendered by the proxy, not a local re-spelling — the
// event itself is the oracle, so a ladder change lands in one place and
// fails here until the TUI picks it up.
func TestCompaction_TagMatchesSharedLadder(t *testing.T) {
	events := []*agent.CompactionDoneEvent{
		{Method: "skipped", BeforeTokens: 1000, AfterTokens: 1000},
		{Method: "skipped", IneffectiveNote: "nothing to summarize — conversation fits the preserve budget"},
		{Method: "trim", BeforeTokens: 1000, AfterTokens: 1000, IneffectiveNote: "summarization failed (placeholder); trim dropped nothing"},
		{Method: "trim", OldMsgCount: 4, IneffectiveNote: "summarization failed (timeout); old messages trimmed"},
		{Method: "trim", OldMsgCount: 4},
		{Method: "single", OldMsgCount: 3, Summary: "the summary body"},
		{Method: "chunked", OldMsgCount: 9, Summary: "body", IneffectiveNote: "provider cooling down"},
		{OldMsgCount: 3},
	}
	for _, ev := range events {
		ui := newPendingUI(t)
		ui.HandleEvent(ev)
		painted := waitPainted(t, ui, ev.HonestDoneLine())
		assertNoBogusCompactionStats(t, painted)
		// yaah-k1og item 3: the rider note (e.g. a cooldown notice) rides
		// the summary in the TUI too, painted with it rather than dropped
		// with it.
		if ev.Summary != "" && ev.IneffectiveNote != "" && !strings.Contains(painted, ev.IneffectiveNote) {
			t.Errorf("event %+v: rider note %q missing from painted transcript", ev, ev.IneffectiveNote)
		}
	}
}

// TestCompaction_KeepsScrollbackAndRendersOneToolRow pins the whole contract
// on the automatic path: started opens one themable toolblock, done seals
// that same row with the compact icon, and the summary is ordinary output.
func TestCompaction_KeepsScrollbackAndRendersOneToolRow(t *testing.T) {
	ui := newPendingUI(t)
	seedCompactionConversation(ui)

	ui.HandleEvent(&agent.CompactionStartedEvent{BeforeTokens: 1000, TargetTokens: 500, Reason: "threshold"})
	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 400, SavingsPct: 0.6, Method: "single",
		ElapsedSeconds: 1.5, OldMsgCount: 3, KeepMsgCount: 1,
		Summary: "## What happened\n\nTwo questions were asked and answered.",
	})

	painted := waitPainted(t, ui, "context compacted (single)")
	assertScrollbackIntact(t, painted)
	assertNoBogusCompactionStats(t, painted)
	if !strings.Contains(painted, "What happened") {
		t.Errorf("summary markdown missing from painted transcript")
	}
	if strings.Contains(painted, toolblock.Icon("compact")) == false {
		t.Errorf("compact tool icon %q missing — not a tool-event render", toolblock.Icon("compact"))
	}
	if n := countCompactRows(t, ui); n != 1 {
		t.Errorf("compact tool rows = %d, want exactly 1 (no double render)", n)
	}
	if strings.Count(painted, toolblock.Icon("compact")) != 1 {
		t.Errorf("compact icon painted %d times, want 1", strings.Count(painted, toolblock.Icon("compact")))
	}
}

// TestCompaction_SkippedPassErasesNothing: a pass that compacted nothing
// (Method skipped, OldMsgCount 0) must not touch the rendered history and
// must not claim a second row or a stats line.
func TestCompaction_SkippedPassErasesNothing(t *testing.T) {
	ui := newPendingUI(t)
	seedCompactionConversation(ui)

	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 1000, Method: "skipped",
		IneffectiveNote: "nothing to summarize — conversation fits the preserve budget",
	})

	painted := waitPainted(t, ui, "nothing to summarize")
	assertScrollbackIntact(t, painted)
	assertNoBogusCompactionStats(t, painted)
	if n := countCompactRows(t, ui); n != 1 {
		t.Errorf("compact tool rows = %d, want 1 sealed row for a done without start", n)
	}
}

// TestCompaction_TrimFallbackNotesNoSummary: trimming compacted messages but
// produced no summary — the sealed row says so instead of rendering an empty
// body, and the scrollback still stays.
func TestCompaction_TrimFallbackNotesNoSummary(t *testing.T) {
	ui := newPendingUI(t)
	seedCompactionConversation(ui)

	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 600, SavingsPct: 0.4, Method: "trim",
		OldMsgCount: 5, KeepMsgCount: 1,
		IneffectiveNote: "summarization failed (timeout); old messages trimmed",
	})

	painted := waitPainted(t, ui, "summarization failed (timeout)")
	assertScrollbackIntact(t, painted)
	assertNoBogusCompactionStats(t, painted)
	if n := countCompactRows(t, ui); n != 1 {
		t.Errorf("compact tool rows = %d, want 1", n)
	}
}

// TestCompaction_ManualAndAutoShareToolRenderer pins the unification:
// both paths render the identical themable toolblock shape, with no card
// header and no savings/elapsed detail line.
func TestCompaction_ManualAndAutoShareToolRenderer(t *testing.T) {
	ui := newPendingUI(t)

	ui.handleControlMsg(&control.CompactionSummary{
		Summary: "manual summary body", Method: "single",
	})
	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 400, Method: "single", SavingsPct: 0.6, ElapsedSeconds: 1.5,
		OldMsgCount: 2, Summary: "auto summary body",
	})

	painted := waitPainted(t, ui, "auto summary body")
	for _, want := range []string{"manual summary body", "auto summary body"} {
		if !strings.Contains(painted, want) {
			t.Errorf("summary body %q missing", want)
		}
	}
	if got := strings.Count(painted, toolblock.Icon("compact")); got != 2 {
		t.Errorf("compact icon painted %d times, want 2 (one row per path)", got)
	}
	if n := countCompactRows(t, ui); n != 2 {
		t.Errorf("compact tool rows = %d, want 2", n)
	}
	assertNoBogusCompactionStats(t, painted)
}

// TestCompaction_NoOpTrimIsStatsOnly pins the emission fix: the protected
// no-op trim emits OldMsgCount 0, so the view renders one honest sealed row
// — no stats, no retention trim, nothing erased.
func TestCompaction_NoOpTrimIsStatsOnly(t *testing.T) {
	ui := newPendingUI(t)
	seedCompactionConversation(ui)

	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 1000, Method: "trim",
		IneffectiveNote: "summarization failed (placeholder); trim dropped nothing",
	})

	painted := waitPainted(t, ui, "trim dropped nothing")
	assertScrollbackIntact(t, painted)
	assertNoBogusCompactionStats(t, painted)
	if n := countCompactRows(t, ui); n != 1 {
		t.Errorf("compact tool rows = %d, want 1", n)
	}
}

// TestCompaction_BoundsRetainedScrollback pins the retention bound: an
// effective compaction keeps the newest compactionRetentionItems items —
// including the tool row — so a long session's transcript memory cannot
// grow without bound, while recent scrollback and the summary survive.
func TestCompaction_BoundsRetainedScrollback(t *testing.T) {
	ui := newPendingUI(t)
	// Seed on the UI loop (same reason as seedCompactionConversation).
	seeded := make(chan struct{})
	ui.queueUpdateCritical(func() {
		for i := 0; i < compactionRetentionItems+100; i++ {
			ui.appendMessage("filler")
		}
		ui.appendMessage("newest message before compaction")
		close(seeded)
	})
	<-seeded

	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 400, SavingsPct: 0.6, Method: "single",
		OldMsgCount: 500, Summary: "the summary body",
	})
	waitPainted(t, ui, "the summary body")

	got := make(chan int, 1)
	ui.queueUpdate(func() { got <- ui.tr.Len() })
	select {
	case n := <-got:
		if n != compactionRetentionItems {
			t.Fatalf("retained %d items, want the bound %d", n, compactionRetentionItems)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("retention probe never serviced")
	}
	painted := compactionProbe(t, ui)
	if !strings.Contains(painted, "newest message before compaction") {
		t.Errorf("recent scrollback lost to the retention trim")
	}
	if n := countCompactRows(t, ui); n != 1 {
		t.Errorf("compact tool rows = %d after retention trim, want 1", n)
	}
}

// TestCompaction_ManualActivityLabel pins the manual :compact busy signal
// (yaah-uite, yaah-auc6): ForceCompact runs on a View-less loop whose events
// never reach the TUI, so the command announces itself through
// control.CompactionActivity. Active=true raises the plain "Compacting…"
// label (no gauge); Active=false restores the state underneath.
func TestCompaction_ManualActivityLabel(t *testing.T) {
	ui := newPendingUI(t)

	stateProbe := func() activity.State {
		got := make(chan activity.State, 1)
		ui.queueUpdate(func() { got <- ui.activityLine.State() })
		select {
		case s := <-got:
			return s
		case <-time.After(2 * time.Second):
			t.Fatal("activity probe never serviced")
			return activity.Idle
		}
	}

	ui.handleControlMsg(&control.CompactionActivity{Active: true})
	if got := stateProbe(); got != activity.Compacting {
		t.Fatalf("activity during manual compaction = %v, want Compacting", got)
	}

	ui.handleControlMsg(&control.CompactionActivity{Active: false})
	if got := stateProbe(); got != activity.Idle {
		t.Fatalf("activity after manual compaction = %v, want Idle", got)
	}

	// A base state underneath survives the pass: finish restores it
	// rather than clobbering it with Idle.
	ui.setActivity(activity.Thinking, "")
	ui.handleControlMsg(&control.CompactionActivity{Active: true})
	ui.handleControlMsg(&control.CompactionActivity{Active: false})
	if got := stateProbe(); got != activity.Thinking {
		t.Fatalf("activity after finish over a thinking base = %v, want Thinking", got)
	}

	// A finish with no start (a dropped start) must not pop an unrelated
	// overlay: the restore is guarded on the gauge actually being
	// Compacting.
	ui.setActivity(activity.Asking, "")
	ui.handleControlMsg(&control.CompactionActivity{Active: false})
	if got := stateProbe(); got != activity.Asking {
		t.Fatalf("unstarted finish popped an unrelated overlay: %v, want Asking", got)
	}
}
