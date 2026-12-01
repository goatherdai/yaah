package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/tui/transcript"
)

// steer_pending_test.go — a steer and a queued follow-up render as PENDING input
// (👉) and settle to the delivered prompt icon (🍖) when the loop reports it
// ingested them (yaah-1616.7). A typed prompt is unaffected: it is delivered the
// moment it is submitted and never renders as pending.

// probePending reports, through the UI queue, how many prompt rows of class are
// still pending and how many have settled, plus the painted transcript after a
// refresh. Running it through the queue serializes the read with the settle
// mutation the event handler enqueues.
func probePending(t *testing.T, ui *App, class transcript.PromptClass) (pending, settled int, painted string) {
	t.Helper()
	type result struct {
		pending, settled int
		painted          string
	}
	got := make(chan result, 1)
	ui.queueUpdate(func() {
		var r result
		for i := 0; i < ui.tr.Len(); i++ {
			it := ui.tr.ItemAt(i)
			if !it.IsPrompt || it.PromptClass != class {
				continue
			}
			if it.PromptPending {
				r.pending++
			} else {
				r.settled++
			}
		}
		ui.refreshMessages()
		r.painted = ui.tr.PaintedText()
		got <- r
	})
	select {
	case r := <-got:
		return r.pending, r.settled, r.painted
	case <-time.After(2 * time.Second):
		t.Fatal("pending probe never serviced")
		return 0, 0, ""
	}
}

// waitPending polls until the class has want pending rows, returning the fresh
// painted transcript.
func waitPending(t *testing.T, ui *App, class transcript.PromptClass, want int) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		pending, _, painted := probePending(t, ui, class)
		if pending == want {
			return painted
		}
		if time.Now().After(deadline) {
			t.Fatalf("pending rows of class %d = %d, want %d", class, pending, want)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// newPendingUI returns an app whose UI event queue is drained by a test
// goroutine, standing in for the tview main loop the ingestion events arrive
// through.
func newPendingUI(t *testing.T) *App {
	t.Helper()
	ui := newTestUI()
	drainUIEvents(t, ui)
	return ui
}

// TestEchoPendingPrompt_SteerRendersPendingIcon pins the defect the pending
// state exists for: the steer echo happens BEFORE the loop drains the steer
// buffer, so it must not render as a delivered prompt.
func TestEchoPendingPrompt_SteerRendersPendingIcon(t *testing.T) {
	ui := newPendingUI(t)
	onUI(t, ui, func() { ui.EchoPendingPrompt("keep it short", transcript.PromptSteer) })

	pending, settled, painted := probePending(t, ui, transcript.PromptSteer)
	if pending != 1 || settled != 0 {
		t.Fatalf("pending/settled steer rows = %d/%d, want 1/0", pending, settled)
	}
	if !strings.Contains(painted, promptPendingPrefix) {
		t.Errorf("steer echo lacks the %q pending icon: %q", promptPendingPrefix, painted)
	}
	if strings.Contains(painted, promptEchoPrefix) {
		t.Errorf("steer echo claims delivery before ingestion: %q", painted)
	}
	if !strings.Contains(painted, "keep it short") {
		t.Errorf("steer echo lost its body: %q", painted)
	}
}

// TestSettlePendingPrompt_BulkSteerDrainSettlesAll pins that one ingestion
// notice settles EVERY pending steer row: the middleware drains the whole
// buffer in one pass, so the notice covers every queued steer.
func TestSettlePendingPrompt_BulkSteerDrainSettlesAll(t *testing.T) {
	ui := newPendingUI(t)
	onUI(t, ui, func() {
		ui.EchoPendingPrompt("first steer", transcript.PromptSteer)
		ui.EchoPendingPrompt("second steer", transcript.PromptSteer)
	})
	if pending, _, _ := probePending(t, ui, transcript.PromptSteer); pending != 2 {
		t.Fatalf("pending steer rows = %d, want 2", pending)
	}

	ui.HandleEvent(&agent.SteerIngestedEvent{Count: 2})
	painted := waitPending(t, ui, transcript.PromptSteer, 0)

	if pending, settled, _ := probePending(t, ui, transcript.PromptSteer); pending != 0 || settled != 2 {
		t.Fatalf("pending/settled steer rows after ingest = %d/%d, want 0/2", pending, settled)
	}
	if !strings.Contains(painted, promptEchoPrefix) {
		t.Errorf("settled steer row lacks the delivered icon: %q", painted)
	}
	if strings.Contains(painted, promptPendingPrefix) {
		t.Errorf("a steer row is still pending after ingestion: %q", painted)
	}
	if !strings.Contains(painted, "second steer") {
		t.Errorf("settled steer row lost its body: %q", painted)
	}
}

// TestSettlePendingPrompt_FollowUpIngest pins the follow-up class: only its own
// ingestion notice settles it, and a steer notice leaves it pending.
func TestSettlePendingPrompt_FollowUpIngest(t *testing.T) {
	ui := newPendingUI(t)
	onUI(t, ui, func() { ui.EchoPendingPrompt("and then check the logs", transcript.PromptFollowUp) })

	// A steer drain says nothing about the follow-up queue.
	ui.HandleEvent(&agent.SteerIngestedEvent{Count: 1})
	if pending, _, _ := probePending(t, ui, transcript.PromptFollowUp); pending != 1 {
		t.Fatalf("a steer notice settled the pending follow-up: pending = %d", pending)
	}

	ui.HandleEvent(&agent.FollowUpIngestedEvent{Count: 1})
	painted := waitPending(t, ui, transcript.PromptFollowUp, 0)
	if !strings.Contains(painted, promptEchoPrefix) || strings.Contains(painted, promptPendingPrefix) {
		t.Errorf("follow-up did not settle to the delivered icon: %q", painted)
	}
	if !strings.Contains(painted, "and then check the logs") {
		t.Errorf("settled follow-up lost its body: %q", painted)
	}
}

// TestAddPrompt_TypedPromptIsNeverPending pins that the fix is scoped to the
// queued classes: a submitted prompt is delivered immediately and stays 🍖.
func TestAddPrompt_TypedPromptIsNeverPending(t *testing.T) {
	ui := newPendingUI(t)
	onUI(t, ui, func() { ui.AddPrompt("what changed?") })

	pending, settled, painted := probePending(t, ui, transcript.PromptUser)
	if pending != 0 || settled != 1 {
		t.Fatalf("pending/settled typed-prompt rows = %d/%d, want 0/1", pending, settled)
	}
	if !strings.Contains(painted, promptEchoPrefix) {
		t.Errorf("typed prompt lacks the delivered icon: %q", painted)
	}
	if strings.Contains(painted, promptPendingPrefix) {
		t.Errorf("typed prompt rendered as pending input: %q", painted)
	}
}

// probePendingApp counts a class's prompt rows on the tview event-loop
// goroutine. The saturation test below deliberately has no consumer on the
// managed UI queue, so App.QueueUpdate is the only serialization seam: the
// tview loop is the goroutine that runs every UI mutation while it is up, and
// the read must ride it rather than the (full) managed queue.
func probePendingApp(t *testing.T, ui *App, class transcript.PromptClass) (pending, settled int) {
	t.Helper()
	got := make(chan [2]int, 1)
	ui.App.QueueUpdate(func() {
		var r [2]int
		for i := 0; i < ui.tr.Len(); i++ {
			it := ui.tr.ItemAt(i)
			if !it.IsPrompt || it.PromptClass != class {
				continue
			}
			if it.PromptPending {
				r[0]++
			} else {
				r[1]++
			}
		}
		got <- r
	})
	select {
	case r := <-got:
		return r[0], r[1]
	case <-time.After(2 * time.Second):
		t.Fatal("pending probe never serviced by the tview event loop")
		return 0, 0
	}
}

// TestSettlePendingPrompt_SurvivesQueueSaturation pins the ingestion notice as
// must-deliver (finding 1 of the yaah-1616.7 review): the managed UI queue is
// FULL and has no consumer, so a lossy enqueue would drop the settle and leave
// the steer row claiming it is still queued (👉) after the model already read
// it — a permanent lie no later event repairs. The critical path's bounded
// fallback still lands the update; here the real tview event loop services it,
// which is the goroutine that runs UI mutations in production.
func TestSettlePendingPrompt_SurvivesQueueSaturation(t *testing.T) {
	ui := New("test")
	sim := setupSim(t, ui)
	ui.App.SetScreen(sim)

	// Saturate the managed UI queue BEFORE the tview loop starts. Nothing
	// consumes it here — draining it is the App.Run wrapper's job
	// (startUIEventLoop), not tview's own loop — so from this point a
	// non-critical enqueue can only be dropped.
	ui.bgDone = make(chan struct{})
	ui.uiEventCh = make(chan uiEvent, 1)
	ui.uiEventCh <- uiEvent{fn: func() {}}

	runErr := make(chan error, 1)
	go func() { runErr <- ui.App.Run() }()
	t.Cleanup(func() {
		ui.App.Stop()
		if err := <-runErr; err != nil {
			t.Errorf("event loop: %v", err)
		}
	})

	// Echo the steer as PENDING input on the loop goroutine: once the loop is
	// up it is the only writer of transcript state.
	ui.App.QueueUpdate(func() {
		ui.EchoPendingPrompt("keep it short", transcript.PromptSteer)
	})
	if pending, _ := probePendingApp(t, ui, transcript.PromptSteer); pending != 1 {
		t.Fatalf("pending steer rows = %d, want 1 before the ingest notice", pending)
	}

	// The loop reports the drain while the queue is saturated.
	ui.HandleEvent(&agent.SteerIngestedEvent{Count: 1})

	deadline := time.Now().Add(2 * time.Second)
	for {
		pending, _ := probePendingApp(t, ui, transcript.PromptSteer)
		if pending == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}

	pending, settled := probePendingApp(t, ui, transcript.PromptSteer)
	if pending != 0 || settled != 1 {
		t.Fatalf("pending/settled steer rows = %d/%d, want 0/1: the ingest notice was lost to a full queue",
			pending, settled)
	}
	if got := ui.uiEventDrops.Load(); got != 0 {
		t.Fatalf("the settle was dropped (%d lossy drops): the ingestion notice must ride the critical queue", got)
	}
	if got := ui.uiEventFallbacks.Load(); got == 0 {
		t.Fatal("the settle did not take the critical fallback path, so the test never exercised saturation")
	}
}
