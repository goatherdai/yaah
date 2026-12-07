package yaah

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/todo"
	"github.com/goatherdai/yaah/internal/types"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// syncBuffer is a mutex-guarded ResponseWriter so a test can read the SSE
// frames that forwardCtrl writes from its own goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	hdr http.Header
	buf bytes.Buffer
}

func newSyncBuffer() *syncBuffer { return &syncBuffer{hdr: http.Header{}} }

func (b *syncBuffer) Header() http.Header { return b.hdr }

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) WriteHeader(int) {}

// Flush satisfies http.Flusher, which sseView.writeLocked checks for.
func (b *syncBuffer) Flush() {}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitForFrame blocks until substr appears in the written frames.
func waitForFrame(t *testing.T, b *syncBuffer, substr string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(b.String(), substr) {
		if time.Now().After(deadline) {
			t.Fatalf("frame %q never appeared; frames = %s", substr, b.String())
		}
		time.Sleep(time.Millisecond)
	}
}

// waitAnswerMapEmpty blocks until every registered answer id has been released.
func waitAnswerMapEmpty(t *testing.T, am *answerMap) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		am.mu.Lock()
		n := len(am.pending)
		am.mu.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("answer map still holds %d entries; every id must be released", n)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestWireTodoOf pins the todo wire projection: the item ID must reach the
// browser (the client keys row state off it and only falls back to the array
// index when it is empty) and an empty priority must still be serialized
// (yaah-ljk).
func TestWireTodoOf(t *testing.T) {
	t.Run("carries the item ID", func(t *testing.T) {
		got := wireTodoOf(todo.Item{
			ID: "td-2", Content: "write tests", Status: "in_progress", Priority: "high",
		})
		want := wireTodo{ID: "td-2", Content: "write tests", Status: "in_progress", Priority: "high"}
		if got != want {
			t.Errorf("wireTodoOf = %+v; want %+v", got, want)
		}
	})

	t.Run("serializes the id and an empty priority", func(t *testing.T) {
		frame := string(marshalWire(sseWireEvent{
			Type:  "ctrl.todos",
			Items: []wireTodo{wireTodoOf(todo.Item{ID: "td-1", Content: "c", Status: "pending"})},
		}))
		if !strings.Contains(frame, `"id":"td-1"`) {
			t.Errorf("frame = %s; want the todo id on the wire", frame)
		}
		if !strings.Contains(frame, `"priority":""`) {
			t.Errorf("frame = %s; want an empty priority to survive serialization", frame)
		}
	})
}

// TestForwardCtrlAnswerLifecycle pins the fix for the unbounded answer map
// (yaah-fcg) and for modal overwriting: forwardCtrl registered one id per
// question/approval/continue and only released it when the client answered, so
// a long-running server accumulated an entry per prompt, and a second control
// item emitted while a dialog was open replaced it on screen so the first
// answer was never delivered.
func TestForwardCtrlAnswerLifecycle(t *testing.T) {
	t.Run("answered question releases its id", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		answers := make(chan string, 1)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)

		ch <- &control.Question{Header: "h", Question: "q", AnswerCh: answers}
		waitForFrame(t, buf, `"id":"q1"`)

		// The id is registered before the frame is written, so reaching the
		// frame guarantees deliver can find it.
		if !am.deliver("q1", "yes") {
			t.Fatal("question id was not registered before the frame was written")
		}
		select {
		case ans := <-answers:
			if ans != "yes" {
				t.Errorf("tool received %q; want %q", ans, "yes")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("answer was never delivered to the question tool")
		}
		waitAnswerMapEmpty(t, am)
	})

	t.Run("torn-down stream releases its id", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		answers := make(chan string, 1)
		ctx, cancel := context.WithCancel(context.Background())

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)

		ch <- &control.Question{Header: "h", Question: "q", AnswerCh: answers}
		waitForFrame(t, buf, `"id":"q1"`)
		cancel()

		waitAnswerMapEmpty(t, am)
		select {
		case ans := <-answers:
			t.Fatalf("unexpected answer %q: an abandoned prompt must not fabricate one", ans)
		default:
		}
	})

	// Both prompts are emitted (the loop does not block on a pending answer, so
	// a queued control frame cannot stall the channel or the agent). A second
	// dialog can therefore overwrite the first in the UI; that is a known
	// limitation, tracked separately. What must hold is that neither answer id
	// is left behind, whichever order they resolve in.
	t.Run("concurrent questions both release their ids", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		first := make(chan string, 1)
		second := make(chan string, 1)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)

		ch <- &control.Question{Header: "one", Question: "first", AnswerCh: first}
		waitForFrame(t, buf, `"first"`)
		ch <- &control.Question{Header: "two", Question: "second", AnswerCh: second}

		// Both frames are emitted: forwardCtrl must keep draining so a
		// control producer is never blocked behind an unanswered prompt.
		waitForFrame(t, buf, `"second"`)

		if !am.deliver("q1", "go") {
			t.Fatal("first question id is not pending")
		}
		waitForFrame(t, buf, `"second"`)
		if !am.deliver("q2", "go") {
			t.Fatal("second question id is not pending")
		}
		waitAnswerMapEmpty(t, am)
	})
}

// TestSSEHeaderCarriesWorldAndPreservesItOnModelSwitch pins the flat world
// fields on ctrl.header and the model-switch path: SetHeader must not drop the
// posture cached when the stream was built.
func TestSSEHeaderCarriesWorldAndPreservesItOnModelSwitch(t *testing.T) {
	buf := newSyncBuffer()
	v := &sseView{w: buf}
	v.provider, v.model = "prov", "model"
	v.world = worldHeaderOf(worldinfo.Status{
		Backend:       "local",
		Mode:          "retained",
		Containment:   "auto",
		Network:       "allow_all",
		WorldReq:      "auto",
		ProposalWorld: "worktree",
		ReportWorld:   "worktree",
	})
	v.SendConnect()
	frames := buf.String()
	for _, want := range []string{
		`"workspace":"local"`, `"mode":"retained"`,
		`"containment":"auto"`, `"network":"allow_all"`,
		`"world":"auto"`, `"worldResolved":"worktree"`,
	} {
		if !strings.Contains(frames, want) {
			t.Fatalf("header frame missing %s: %s", want, frames)
		}
	}
	if strings.Contains(frames, `"worldReport"`) {
		t.Fatalf("equal lanes must not emit worldReport: %s", frames)
	}

	v.SetHeader("prov2", "model2")
	frames = buf.String()
	if !strings.Contains(frames, `"model":"model2"`) || !strings.Contains(frames, `"worldResolved":"worktree"`) {
		t.Fatalf("model switch dropped or failed to keep the world: %s", frames)
	}
}

// TestSSEHeaderZeroWorldHidesBadge pins the zero-value rule: a session that
// never derived a posture sends no workspace field, so the client hides the
// badge.
func TestSSEHeaderZeroWorldHidesBadge(t *testing.T) {
	buf := newSyncBuffer()
	v := &sseView{w: buf, provider: "prov", model: "model"}
	v.SendConnect()
	if strings.Contains(buf.String(), `"workspace"`) {
		t.Fatalf("zero world emitted a workspace field: %s", buf.String())
	}
}

// TestSSESubAgentWorldFrames pins the per-dispatch world on the sub-agent
// frames the browser uses for its row chip. It rides the start frame only:
// the client cannot correlate an end frame to a row reliably, so an end-frame
// world could land on a concurrent dispatch's row.
func TestSSESubAgentWorldFrames(t *testing.T) {
	buf := newSyncBuffer()
	v := &sseView{w: buf}
	v.HandleEvent(&agent.SubAgentStartEvent{Role: "developer", World: "container"})
	v.HandleEvent(&agent.SubAgentEndEvent{Role: "developer", World: "worktree", WorldDegraded: true, WorldReason: "no image"})
	frames := buf.String()
	if !strings.Contains(frames, `"type":"subagent.start"`) || !strings.Contains(frames, `"world":"container"`) {
		t.Fatalf("start frame = %s", frames)
	}
	for _, unwanted := range []string{`"world":"worktree"`, `"world_degraded":true`, `"world_reason":"no image"`} {
		if strings.Contains(frames, unwanted) {
			t.Fatalf("end frame must not carry %s: %s", unwanted, frames)
		}
	}
}

// TestSSEHeaderCarriesReportLaneWhenItDiffers pins the flat report field: a
// container session's proposal and report lanes differ, and the badge tooltip
// must not lose the report lane.
func TestSSEHeaderCarriesReportLaneWhenItDiffers(t *testing.T) {
	buf := newSyncBuffer()
	v := &sseView{w: buf, provider: "prov", model: "model"}
	v.world = worldHeaderOf(worldinfo.Status{
		Backend:       "containerd",
		Isolated:      true,
		ProposalWorld: "shared",
		ReportWorld:   "container",
	})
	v.SendConnect()
	if !strings.Contains(buf.String(), `"worldReport":"container"`) {
		t.Fatalf("header missing the report lane: %s", buf.String())
	}
}

func TestSSEViewSetSessionMode(t *testing.T) {
	buf := newSyncBuffer()
	v := &sseView{w: buf, provider: "prov", model: "model"}
	v.SetSessionMode("plan")
	if !strings.Contains(buf.String(), `"sessionMode":"plan"`) {
		t.Fatalf("header missing session mode: %s", buf.String())
	}
}

// TestSSEView_ToolEndCarriesTheOutcome pins the wire field the browser needs
// to tell a cancelled call from a failed one: Outcome rides the tool.end
// frame, so the client does not have to derive failure from Error (which is
// non-empty for a queue-cancelled call) (yaah-77f1.3).
func TestSSEView_ToolEndCarriesTheOutcome(t *testing.T) {
	buf := newSyncBuffer()
	v := &sseView{w: buf}

	v.HandleEvent(&agent.ToolEndEvent{
		Key: "turn-a.1", ID: 1, Name: "bash", Args: `{"command":"ls"}`,
		Result: "cancelled: context canceled", Error: "context canceled",
		Outcome: types.ToolOutcomeCancelled,
	})

	frames := buf.String()
	if !strings.Contains(frames, `"outcome":"cancelled"`) {
		t.Fatalf("tool.end frame missing the cancelled outcome: %s", frames)
	}
}

// tool frames carry tool_key, the call's session-unique identity, so a client
// cannot settle a previous prompt's row when tool_id is reused (yaah-77f1).
func TestSSEView_ToolFramesCarryTheSessionKey(t *testing.T) {
	buf := newSyncBuffer()
	v := &sseView{w: buf}

	v.HandleEvent(&agent.ToolStartEvent{Key: "turn-a.1", ID: 1, Name: "bash", Args: `{"command":"ls"}`})
	v.HandleEvent(&agent.ToolEndEvent{Key: "turn-a.1", ID: 1, Name: "bash", Args: `{"command":"ls"}`, Result: "ok"})
	v.HandleEvent(&agent.ToolStartEvent{Key: "turn-b.1", ID: 1, Name: "bash", Args: `{"command":"pwd"}`})

	frames := buf.String()
	for _, want := range []string{`"tool_key":"turn-a.1"`, `"tool_key":"turn-b.1"`} {
		if !strings.Contains(frames, want) {
			t.Fatalf("frames missing %s: %s", want, frames)
		}
	}
	if got := strings.Count(frames, `"tool_key"`); got != 3 {
		t.Fatalf("tool_key on %d frame(s), want 3 (two starts, one end): %s", got, frames)
	}
}

// TestSSEView_CompactionLineMatchesSharedLadder pins yaah-2q0c: the web
// surface speaks the shared event ladder (agent.CompactionDoneEvent.
// HonestDoneLine) — skipped/no-op passes as one honest ctrl.status line,
// effective passes as the ctrl.compaction card header — not a local
// re-spelling; the event itself is the oracle.
func TestSSEView_CompactionLineMatchesSharedLadder(t *testing.T) {
	events := []*agent.CompactionDoneEvent{
		{Method: "skipped", BeforeTokens: 1000, AfterTokens: 1000},
		{Method: "skipped", IneffectiveNote: "nothing to summarize — conversation fits the preserve budget"},
		{Method: "trim", OldMsgCount: 4, IneffectiveNote: "summarization failed (timeout); old messages trimmed"},
		{Method: "trim", OldMsgCount: 4},
		{Method: "single", OldMsgCount: 3, Summary: "## Earlier discussion"},
		{Method: "chunked", OldMsgCount: 9, Summary: "body", IneffectiveNote: "provider cooling down"},
		{OldMsgCount: 3},
	}
	for _, ev := range events {
		buf := newSyncBuffer()
		v := &sseView{w: buf}
		v.HandleEvent(ev)
		frames := buf.String()
		wantFrame := `"type":"ctrl.compaction"`
		if ev.OldMsgCount == 0 {
			wantFrame = `"type":"ctrl.status"`
		}
		if !strings.Contains(frames, wantFrame) {
			t.Fatalf("event %+v: frames missing %s: %s", ev, wantFrame, frames)
		}
		if !strings.Contains(frames, ev.HonestDoneLine()) {
			t.Errorf("event %+v: frames = %s, want the shared ladder line %q", ev, frames, ev.HonestDoneLine())
		}
	}
}

// TestSSEView_CompactionCarriesHonestSignals pins yaah-28md on the web
// surface: started is one plain "Compacting…" status (no before/after
// arithmetic), the automatic path sends the same honest ctrl.compaction
// card the manual :compact path sends (which path ran, then the compacted
// context — no percentages, no savings/elapsed), and skipped/no-op passes
// stay status lines that claim nothing.
func TestSSEView_CompactionCarriesHonestSignals(t *testing.T) {
	t.Run("started is a plain Compacting status", func(t *testing.T) {
		buf := newSyncBuffer()
		v := &sseView{w: buf}
		v.HandleEvent(&agent.CompactionStartedEvent{BeforeTokens: 1000, TargetTokens: 400, Reason: "threshold"})
		frames := buf.String()
		if !strings.Contains(frames, `"type":"ctrl.status"`) || !strings.Contains(frames, "Compacting…") {
			t.Fatalf("started event did not send the plain Compacting… status: %s", frames)
		}
		for _, bogus := range []string{"→", "1000", "400 tokens", "threshold"} {
			if strings.Contains(frames, bogus) {
				t.Fatalf("started status carries stats (%q): %s", bogus, frames)
			}
		}
	})
	t.Run("auto done card is honest and carries the summary", func(t *testing.T) {
		buf := newSyncBuffer()
		v := &sseView{w: buf}
		v.HandleEvent(&agent.CompactionDoneEvent{
			BeforeTokens: 1000, AfterTokens: 400, SavingsPct: 0.6, Method: "single",
			ElapsedSeconds: 1.5, OldMsgCount: 3, Summary: "## Earlier discussion\n\nWhat happened.",
		})
		frames := buf.String()
		if !strings.Contains(frames, `"type":"ctrl.compaction"`) {
			t.Fatalf("auto compaction did not send the compaction card: %s", frames)
		}
		if !strings.Contains(frames, "context compacted (single)") {
			t.Fatalf("card header missing: %s", frames)
		}
		if !strings.Contains(frames, "What happened.") {
			t.Fatalf("summary body missing from the card: %s", frames)
		}
		for _, bogus := range []string{"60% saved", "1.5s", "→", ": 1000", "no summary produced"} {
			if strings.Contains(frames, bogus) {
				t.Fatalf("bogus compaction stat %q in card: %s", bogus, frames)
			}
		}
	})
	t.Run("trim fallback note replaces the summary", func(t *testing.T) {
		buf := newSyncBuffer()
		v := &sseView{w: buf}
		v.HandleEvent(&agent.CompactionDoneEvent{
			BeforeTokens: 1000, AfterTokens: 600, SavingsPct: 0.4, Method: "trim",
			OldMsgCount: 5, IneffectiveNote: "summarization failed (timeout); old messages trimmed",
		})
		frames := buf.String()
		if !strings.Contains(frames, `"type":"ctrl.compaction"`) {
			t.Fatalf("effective trim pass must send the compaction card: %s", frames)
		}
		// The shared event ladder (HonestDoneLine) makes the note the honest
		// line for a trim fallback with no summary: the card is the note
		// alone — matching the terminal/ACP/TUI renders — not a "context
		// compacted (trim)" header with the note replacing a suffix.
		if !strings.Contains(frames, "summarization failed (timeout); old messages trimmed") {
			t.Fatalf("card = %s, want the honest note as the card's line", frames)
		}
		if strings.Contains(frames, "context compacted (trim)") || strings.Contains(frames, "no summary produced") {
			t.Fatalf("card = %s, want the note to replace both the header and the no-summary suffix", frames)
		}
	})
	t.Run("skipped and no-op passes stay status lines", func(t *testing.T) {
		skipped := newSyncBuffer()
		v2 := &sseView{w: skipped}
		v2.HandleEvent(&agent.CompactionDoneEvent{BeforeTokens: 1000, AfterTokens: 1000, Method: "skipped"})
		frames2 := skipped.String()
		if !strings.Contains(frames2, `"type":"ctrl.status"`) || !strings.Contains(frames2, "context unchanged") {
			t.Fatalf("skipped pass must be an honest status line: %s", frames2)
		}
		if strings.Contains(frames2, "ctrl.compaction") || strings.Contains(frames2, "%") {
			t.Fatalf("skipped pass must not carry a card or stats: %s", frames2)
		}

		// The protected no-op trim emits OldMsgCount 0 (yaah-i19k, Robin
		// round 3): same honest status treatment, never a card.
		noop := newSyncBuffer()
		v3 := &sseView{w: noop}
		v3.HandleEvent(&agent.CompactionDoneEvent{
			BeforeTokens: 1000, AfterTokens: 1000, Method: "trim",
			IneffectiveNote: "summarization failed (placeholder); trim dropped nothing",
		})
		frames3 := noop.String()
		if !strings.Contains(frames3, `"type":"ctrl.status"`) || !strings.Contains(frames3, "trim dropped nothing") {
			t.Fatalf("no-op trim must carry the honest note as a status line: %s", frames3)
		}
		if strings.Contains(frames3, "ctrl.compaction") {
			t.Fatalf("no-op trim must not carry a card: %s", frames3)
		}
	})
}

// TestForwardCtrlPromptExpiry pins yaah-i8a8 on the web surface: when the
// asker's Done closes without an answer, the browser is told to dismiss the
// dialog, the answer id is released, and nothing is delivered to the tool.
func TestForwardCtrlPromptExpiry(t *testing.T) {
	t.Run("question", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		answers := make(chan string, 1)
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)
		ch <- &control.Question{Header: "h", Question: "q", AnswerCh: answers, Done: done}
		waitForFrame(t, buf, `"id":"q1"`)

		close(done)
		waitForFrame(t, buf, `ctrl.question_expired`)
		waitAnswerMapEmpty(t, am)
		select {
		case a := <-answers:
			t.Fatalf("expiry delivered a late answer %q", a)
		default:
		}
	})

	t.Run("approval", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		decisions := make(chan bool, 1)
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)
		ch <- &control.Approval{Name: "bash", Args: "{}", ApproveCh: decisions, Done: done}
		waitForFrame(t, buf, `"id":"q1"`)

		close(done)
		waitForFrame(t, buf, `ctrl.approval_expired`)
		waitAnswerMapEmpty(t, am)
		select {
		case d := <-decisions:
			t.Fatalf("expiry delivered a late decision %v", d)
		default:
		}
	})

	t.Run("answered question emits no expiry", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		answers := make(chan string, 1)
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)
		ch <- &control.Question{Header: "h", Question: "q", AnswerCh: answers, Done: done}
		waitForFrame(t, buf, `"id":"q1"`)
		if !am.deliver("q1", "yes") {
			t.Fatal("question id not registered")
		}
		select {
		case <-answers:
		case <-time.After(2 * time.Second):
			t.Fatal("answer never delivered")
		}
		close(done)
		waitAnswerMapEmpty(t, am)
		if strings.Contains(buf.String(), "ctrl.question_expired") {
			t.Fatalf("answered question emitted an expiry frame: %s", buf.String())
		}
	})

	// Stream teardown (ctx cancelled, Done never closed) takes the same
	// dismissal path: the id is released, the browser is told to dismiss,
	// and nothing reaches the tool (Robin round 3, yaah-i8a8).
	t.Run("stream teardown question", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		answers := make(chan string, 1)
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)
		ch <- &control.Question{Header: "h", Question: "q", AnswerCh: answers, Done: done}
		waitForFrame(t, buf, `"id":"q1"`)

		cancel()
		waitForFrame(t, buf, `ctrl.question_expired`)
		waitAnswerMapEmpty(t, am)
		select {
		case a := <-answers:
			t.Fatalf("teardown delivered a late answer %q", a)
		default:
		}
	})

	t.Run("stream teardown approval", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		decisions := make(chan bool, 1)
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)
		ch <- &control.Approval{Name: "bash", Args: "{}", ApproveCh: decisions, Done: done}
		waitForFrame(t, buf, `"id":"q1"`)

		cancel()
		waitForFrame(t, buf, `ctrl.approval_expired`)
		waitAnswerMapEmpty(t, am)
		select {
		case d := <-decisions:
			t.Fatalf("teardown delivered a late decision %v", d)
		default:
		}
	})

	// A browser answer buffered at the expiry instant is drained so the
	// waiter reports "answered" and emits no expiry frame — the dialog
	// already settled on the user's answer. The answer lands in the buffered
	// channel even though a production asker that closed Done has stopped
	// reading it (a late decision is never acted on); this test observes the
	// delivery directly (Robin round 7, yaah-2qoy).
	t.Run("answer at expiry boundary suppresses the expiry frame", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		answers := make(chan string, 1)
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)
		ch <- &control.Question{Header: "h", Question: "q", AnswerCh: answers, Done: done}
		waitForFrame(t, buf, `"id":"q1"`)

		// Make both select cases ready at once: the answer is buffered,
		// then Done closes. Without the post-select drain this flakes
		// ~50% of runs; with it the answer is always drained and no expiry
		// frame is emitted.
		if !am.deliver("q1", "yes") {
			t.Fatal("question id not registered")
		}
		close(done)
		select {
		case a := <-answers:
			if a != "yes" {
				t.Fatalf("boundary answer = %q, want yes", a)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("boundary answer discarded")
		}
		waitAnswerMapEmpty(t, am)
		if strings.Contains(buf.String(), "ctrl.question_expired") {
			t.Fatalf("honored boundary answer emitted an expiry frame: %s", buf.String())
		}
	})
}

// TestForwardCtrlContinueExpiry pins yaah-3p8y on the web surface: the
// continue-after-max-iterations prompt takes the same stopped-waiting wait a
// question and an approval take, so an asker that gives up dismisses the browser
// dialog instead of leaving it looking answerable.
//
// Unlike those two prompts the continue waiter also buffers a stop on the
// expiry path, because a stream that tears down while the asker is still waiting
// would otherwise park it for the full decision timeout. The send is safe: the
// channel is buffered (control.AskContinue sizes it at cap 1), and once the
// asker has exited the decision is never read.
func TestForwardCtrlContinueExpiry(t *testing.T) {
	t.Run("expiry dismisses the dialog and stops the run", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		answers := make(chan bool, 1)
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)
		ch <- &control.Continue{MaxIter: 12, AnswerCh: answers, Done: done}
		waitForFrame(t, buf, `"id":"q1"`)

		close(done)
		waitForFrame(t, buf, `ctrl.continue_expired`)
		waitAnswerMapEmpty(t, am)
		// The buffered stop is delivered (documented above): a still-waiting
		// asker is released, and an exited one never reads it.
		select {
		case a := <-answers:
			if a {
				t.Fatal("expiry told the loop to continue")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("expiry never delivered the stop")
		}
	})

	t.Run("stream teardown dismisses the dialog and stops the run", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		answers := make(chan bool, 1)
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)
		ch <- &control.Continue{MaxIter: 12, AnswerCh: answers, Done: done}
		waitForFrame(t, buf, `"id":"q1"`)

		cancel()
		waitForFrame(t, buf, `ctrl.continue_expired`)
		waitAnswerMapEmpty(t, am)
		select {
		case a := <-answers:
			if a {
				t.Fatal("a torn-down stream told the loop to continue")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("teardown never released the asker")
		}
	})

	t.Run("answered continue emits no expiry", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		answers := make(chan bool, 1)
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)
		ch <- &control.Continue{MaxIter: 12, AnswerCh: answers, Done: done}
		waitForFrame(t, buf, `"id":"q1"`)
		if !am.deliver("q1", "yes") {
			t.Fatal("continue id not registered")
		}
		select {
		case a := <-answers:
			if !a {
				t.Fatalf("continue answer = %v, want yes", a)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("answer never delivered")
		}
		close(done)
		waitAnswerMapEmpty(t, am)
		if strings.Contains(buf.String(), "ctrl.continue_expired") {
			t.Fatalf("an answered continue emitted an expiry frame: %s", buf.String())
		}
	})

	// An answer buffered at the expiry instant is honored even when select
	// picks the closed Done channel — the control.awaitAnswer policy.
	t.Run("answer at expiry boundary is honored", func(t *testing.T) {
		buf := newSyncBuffer()
		am := newAnswerMap()
		ch := make(chan control.Msg, 4)
		var idGen atomic.Int64
		answers := make(chan bool, 1)
		done := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go forwardCtrl(ctx, ch, &sseView{w: buf}, am, &idGen)
		ch <- &control.Continue{MaxIter: 12, AnswerCh: answers, Done: done}
		waitForFrame(t, buf, `"id":"q1"`)

		if !am.deliver("q1", "yes") {
			t.Fatal("continue id not registered")
		}
		close(done)
		select {
		case a := <-answers:
			if !a {
				t.Fatalf("boundary answer = %v, want yes", a)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("boundary answer discarded")
		}
		waitAnswerMapEmpty(t, am)
		if strings.Contains(buf.String(), "ctrl.continue_expired") {
			t.Fatalf("honored boundary answer emitted an expiry frame: %s", buf.String())
		}
	})
}
