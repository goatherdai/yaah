package tui

// compaction_display_test.go — yaah-i19k (reverses yaah-30t6 AC3): compaction
// keeps the rendered scrollback and lands the summary in band as a card — the
// transcript is the human record, not a mirror of the model's context. A
// skipped pass (OldMsgCount 0) erases nothing and claims nothing; the manual
// :compact card and the automatic card share one header format.

import (
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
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

// TestCompaction_KeepsScrollbackAndRendersSummaryCard pins the yaah-i19k
// display: the automatic path renders the summary the DoneEvent now carries,
// and nothing that was painted before compaction disappears.
func TestCompaction_KeepsScrollbackAndRendersSummaryCard(t *testing.T) {
	ui := newPendingUI(t)
	seedCompactionConversation(ui)

	ui.HandleEvent(&agent.CompactionStartedEvent{BeforeTokens: 1000, TargetTokens: 500, Reason: "threshold"})
	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 400, SavingsPct: 0.6, Method: "single",
		ElapsedSeconds: 1.5, OldMsgCount: 3, KeepMsgCount: 1,
		Summary: "## What happened\n\nTwo questions were asked and answered.",
	})

	painted := waitPainted(t, ui, "context compacted (single): 1000 → 400 tokens")
	assertScrollbackIntact(t, painted)
	if !strings.Contains(painted, "What happened") {
		t.Errorf("summary card body missing from painted transcript")
	}
	if !strings.Contains(painted, "60% saved") {
		t.Errorf("savings detail line missing")
	}
	if !strings.Contains(painted, "compacting (1000→500 tokens, threshold)") {
		t.Errorf("compaction-start notice missing")
	}
}

// TestCompaction_SkippedPassErasesNothing pins the erasure bug fix: a pass
// that compacted nothing (Method skipped, OldMsgCount 0) must not touch the
// rendered history and must not claim a compaction card.
func TestCompaction_SkippedPassErasesNothing(t *testing.T) {
	ui := newPendingUI(t)
	seedCompactionConversation(ui)

	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 1000, Method: "skipped",
		IneffectiveNote: "nothing to summarize — conversation fits the preserve budget",
	})

	painted := waitPainted(t, ui, "compacted 0%")
	assertScrollbackIntact(t, painted)
	if strings.Contains(painted, "context compacted") {
		t.Errorf("skipped pass rendered a compaction card")
	}
}

// TestCompaction_TrimFallbackNotesNoSummary: trimming compacted messages but
// produced no summary — the card says so instead of rendering an empty body,
// and the scrollback still stays.
func TestCompaction_TrimFallbackNotesNoSummary(t *testing.T) {
	ui := newPendingUI(t)
	seedCompactionConversation(ui)

	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 600, SavingsPct: 0.4, Method: "trim",
		OldMsgCount: 5, KeepMsgCount: 1,
		IneffectiveNote: "summarization failed (timeout); old messages trimmed",
	})

	painted := waitPainted(t, ui, "no summary produced")
	assertScrollbackIntact(t, painted)
	if !strings.Contains(painted, "summarization failed (timeout)") {
		t.Errorf("trim fallback note missing")
	}
}

// TestCompaction_ManualAndAutoShareCardRenderer pins the unification and
// its honest boundary (Robin round 3, yaah-i19k): both paths render the
// identical header and a markdown body through the shared renderer; the
// automatic path adds one savings/elapsed detail line the manual path does
// not measure.
func TestCompaction_ManualAndAutoShareCardRenderer(t *testing.T) {
	ui := newPendingUI(t)

	ui.handleControlMsg(&control.CompactionSummary{
		Summary: "manual summary body", Method: "single", Before: 1000, After: 400,
	})
	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 400, Method: "single", SavingsPct: 0.6, ElapsedSeconds: 1.5,
		OldMsgCount: 2, Summary: "auto summary body",
	})

	painted := waitPainted(t, ui, "auto summary body")
	if got := strings.Count(painted, "context compacted (single): 1000 → 400 tokens"); got != 2 {
		t.Errorf("manual and auto card headers diverged: found %d identical headers, want 2", got)
	}
	for _, want := range []string{"manual summary body", "auto summary body"} {
		if !strings.Contains(painted, want) {
			t.Errorf("card body %q missing", want)
		}
	}
	if got := strings.Count(painted, "60% saved · 1.5s"); got != 1 {
		t.Errorf("detail line count = %d, want exactly 1 (automatic path only)", got)
	}
}

// TestCompaction_NoOpTrimIsStatsOnly pins the emission fix (Robin round 3,
// yaah-i19k): the protected no-op trim now emits OldMsgCount 0, and the view
// renders stats only — no card, no retention trim, nothing erased.
func TestCompaction_NoOpTrimIsStatsOnly(t *testing.T) {
	ui := newPendingUI(t)
	seedCompactionConversation(ui)

	ui.HandleEvent(&agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 1000, Method: "trim",
		IneffectiveNote: "summarization failed (placeholder); trim dropped nothing",
	})

	painted := waitPainted(t, ui, "trim dropped nothing")
	assertScrollbackIntact(t, painted)
	if strings.Contains(painted, "context compacted") {
		t.Errorf("no-op trim rendered a compaction card")
	}
}

// TestCompaction_BoundsRetainedScrollback pins the retention bound (Robin
// round 2, yaah-i19k): an effective compaction keeps the newest
// compactionRetentionItems items — including the card — so a long session's
// transcript memory cannot grow without bound, while recent scrollback and
// the summary survive.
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
	if !strings.Contains(painted, "context compacted (single)") {
		t.Errorf("the compaction card itself was trimmed")
	}
}

// TestCompaction_ManualActivityGauge pins the manual :compact busy signal
// (yaah-uite): ForceCompact runs on a View-less loop whose events never
// reach the TUI, so the command announces itself through
// control.CompactionActivity. Active=true must raise the same Compacting
// gauge the automatic path's started event drives; Active=false must
// restore the state underneath, not force Idle.
func TestCompaction_ManualActivityGauge(t *testing.T) {
	ui := newPendingUI(t)

	// activityProbe reads the activity line through the UI queue so the
	// read serializes with the handler's queued mutation.
	activityProbe := func() activity.State {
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
	if got := activityProbe(); got != activity.Compacting {
		t.Fatalf("activity during manual compaction = %v, want Compacting", got)
	}

	ui.handleControlMsg(&control.CompactionActivity{Active: false})
	if got := activityProbe(); got != activity.Idle {
		t.Fatalf("activity after manual compaction = %v, want Idle", got)
	}

	// A base state underneath survives the pass: finish restores it
	// rather than clobbering it with Idle. (Overlay-under-overlay is a
	// replace, not a stack — the depth-1 restore stack keeps the base.)
	// All mutations run on the test goroutine, like the handleControlMsg
	// calls above; the queued probe's channel orders the reads after them.
	ui.setActivity(activity.Thinking, "")
	ui.handleControlMsg(&control.CompactionActivity{Active: true})
	ui.handleControlMsg(&control.CompactionActivity{Active: false})
	if got := activityProbe(); got != activity.Thinking {
		t.Fatalf("activity after finish over a thinking base = %v, want Thinking", got)
	}

	// A finish with no start (a dropped start) must not pop an unrelated
	// overlay: the restore is guarded on the gauge actually being
	// Compacting (Robin round 1, yaah-uite).
	ui.setActivity(activity.Asking, "")
	ui.handleControlMsg(&control.CompactionActivity{Active: false})
	if got := activityProbe(); got != activity.Asking {
		t.Fatalf("unstarted finish popped an unrelated overlay: %v, want Asking", got)
	}
}
