package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/goatherdai/yaah/internal/promptqueue"
)

func TestServer_sessionCompact(t *testing.T) {
	sess := &fakeSession{id: "sess-cmd"}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/compact", 3, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("session/compact error: %+v", msg.Error)
	}
	// Compaction is asynchronous (ACP-09): the response reports the
	// start, so the call lands on the session's goroutine shortly
	// after. Poll for it rather than assuming the response implies
	// completion.
	deadline := time.Now().Add(2 * time.Second)
	for {
		sess.mu.Lock()
		compacted := sess.compacted
		sess.mu.Unlock()
		if compacted {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("Compact was not called")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestServer_compactLifecycle pins the asynchronous compaction's
// overlap and teardown rules (ACP-09): while a pass is in flight, both
// a second compaction and a prompt are refused with the busy code
// (never by blocking dispatch), and session/close joins the pass
// instead of racing it.
func TestServer_compactLifecycle(t *testing.T) {
	block := make(chan struct{})
	sess := &fakeSession{id: "sess-compact-life", compactBlock: block}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	// Start the compaction and wait until the fake is inside Compact.
	if err := h.send("session/compact", 3, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
		t.Fatal(err)
	}
	if msg := h.recv(t); msg.Error != nil {
		t.Fatalf("session/compact error: %+v", msg.Error)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		sess.mu.Lock()
		inside := sess.compacted
		sess.mu.Unlock()
		if inside {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("compaction did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// A second compaction is refused busy.
	if err := h.send("session/compact", 4, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != codeBusy {
		t.Fatalf("second session/compact = %+v, want busy", msg)
	}

	// A prompt is refused busy — dispatch stayed responsive throughout.
	if err := h.send("session/prompt", 5, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"work"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error == nil || msg.Error.Code != codeBusy {
		t.Fatalf("prompt during compaction = %+v, want busy", msg)
	}

	// Teardown joins the pass: unblock it, then close without racing.
	close(block)
	if err := h.send("session/close", 6, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
		t.Fatal(err)
	}
	if msg := h.recv(t); msg.Error != nil {
		t.Fatalf("session/close error: %+v", msg.Error)
	}
	if sess.closedCount() != 1 {
		t.Fatalf("Close calls = %d, want 1", sess.closedCount())
	}
}

func TestServer_sessionSteerAndFollowup(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	sess := &fakeSession{
		id: "sess-cmd2",
		prompt: func(ctx context.Context, prompt string) (string, bool, error) {
			close(started)
			<-release
			return "done", false, nil
		},
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	// No turn running: steer is refused with the busy code.
	if err := h.send("session/steer", 3, fmt.Sprintf(`{"sessionId":%q,"text":"early"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != codeBusy {
		t.Fatalf("steer without a turn = %+v, want busy error", msg)
	}

	if err := h.send("session/prompt", 4, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"work"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	<-started

	if err := h.send("session/steer", 5, fmt.Sprintf(`{"sessionId":%q,"text":"focus"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("session/steer error: %+v", msg.Error)
	}
	if string(msg.Result) != "{}" {
		t.Fatalf("legacy session/steer result = %s, want {} without queuedId", msg.Result)
	}
	if err := h.send("session/followup", 6, fmt.Sprintf(`{"sessionId":%q,"text":"next"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("session/followup error: %+v", msg.Error)
	}
	if string(msg.Result) != "{}" {
		t.Fatalf("legacy session/followup result = %s, want {} without queuedId", msg.Result)
	}

	close(release)
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("prompt error: %+v", msg.Error)
	}
	var result PromptResult
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatalf("prompt result: %v", err)
	}
	if result.StopReason != StopEndTurn {
		t.Fatalf("stopReason = %q, want end_turn", result.StopReason)
	}

	sess.mu.Lock()
	defer sess.mu.Unlock()
	if len(sess.steers) != 1 || sess.steers[0] != "focus" {
		t.Fatalf("steers = %v, want [focus]", sess.steers)
	}
	if len(sess.followups) != 1 || sess.followups[0] != "next" {
		t.Fatalf("followups = %v, want [next]", sess.followups)
	}
}

// queuedFakeSession adds the optional addressable-input capability without
// changing fakeSession, whose existing tests pin the legacy fallback.
type queuedFakeSession struct {
	*fakeSession
	mu       sync.Mutex
	steer    *promptqueue.Queue
	followUp *promptqueue.Queue
}

func newQueuedFakeSession(id string, steerCap, followUpCap int) *queuedFakeSession {
	seq := 0
	next := func() string {
		seq++
		return fmt.Sprintf("q%d", seq)
	}
	return &queuedFakeSession{
		fakeSession: &fakeSession{id: id},
		steer:       promptqueue.New(steerCap, next),
		followUp:    promptqueue.New(followUpCap, next),
	}
}

func (f *queuedFakeSession) EnqueueSteer(text string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.steer.Enqueue(text)
	return entry.ID, ok
}

func (f *queuedFakeSession) EnqueueFollowUp(text string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.followUp.Enqueue(text)
	return entry.ID, ok
}

func (f *queuedFakeSession) Unqueue(id string) (promptqueue.Entry, bool) {
	entry, _, ok := f.UnqueueKind(id)
	return entry, ok
}

func (f *queuedFakeSession) UnqueueKind(id string) (promptqueue.Entry, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if entry, ok := f.steer.Remove(id); ok {
		return entry, "steer", true
	}
	if entry, ok := f.followUp.Remove(id); ok {
		return entry, "followup", true
	}
	return promptqueue.Entry{}, "", false
}

// MoveQueued mirrors the real session's tri-state: moved first, then whether
// the entry is still queued (a full target leaves it in place).
func (f *queuedFakeSession) MoveQueued(id, kind string) (promptqueue.Entry, bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var target, source *promptqueue.Queue
	switch kind {
	case "steer":
		target, source = f.steer, f.followUp
	case "followup":
		target, source = f.followUp, f.steer
	default:
		return promptqueue.Entry{}, false, false
	}
	// Already in the target is a no-op success, even when that queue is full.
	if entry, ok := target.Get(id); ok {
		return entry, true, true
	}
	if _, ok := source.Get(id); !ok {
		return promptqueue.Entry{}, false, false
	}
	if target.Len() >= target.Cap() {
		return promptqueue.Entry{}, false, true
	}
	entry, ok := source.Remove(id)
	if !ok {
		return promptqueue.Entry{}, false, false
	}
	if !target.Requeue(entry) {
		source.Requeue(entry)
		return promptqueue.Entry{}, false, true
	}
	return entry, true, true
}

func TestServer_addressableSteerFollowupAndUnqueue(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	sess := newQueuedFakeSession("sess-queued", 2, 2)
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		close(started)
		<-release
		return "done", false, nil
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	// Unqueue is valid while idle and reports an unknown id without error.
	if err := h.send("session/unqueue", 3, fmt.Sprintf(`{"sessionId":%q,"queuedId":"unknown"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("idle unqueue error: %+v", msg.Error)
	}
	var unqueued UnqueuedResult
	if err := json.Unmarshal(msg.Result, &unqueued); err != nil {
		t.Fatal(err)
	}
	if unqueued.Removed {
		t.Fatalf("unknown idle unqueue = %+v, want removed:false", unqueued)
	}

	// Both text and queuedId, neither, and empty values are invalid params.
	for i, params := range []string{
		fmt.Sprintf(`{"sessionId":%q}`, sid),
		fmt.Sprintf(`{"sessionId":%q,"text":"both","queuedId":"q1"}`, sid),
		fmt.Sprintf(`{"sessionId":%q,"text":""}`, sid),
		fmt.Sprintf(`{"sessionId":%q,"queuedId":""}`, sid),
	} {
		if err := h.send("session/steer", 10+i, params); err != nil {
			t.Fatal(err)
		}
		msg = h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("invalid steer params %s = %+v, want invalid params", params, msg)
		}
	}

	if err := h.send("session/prompt", 20, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"work"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	<-started

	if err := h.send("session/steer", 21, fmt.Sprintf(`{"sessionId":%q,"text":"focus"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("addressable steer error: %+v", msg.Error)
	}
	var queued QueuedResult
	if err := json.Unmarshal(msg.Result, &queued); err != nil {
		t.Fatal(err)
	}
	if queued.QueuedID != "q1" {
		t.Fatalf("steer result = %+v, want q1", queued)
	}

	if err := h.send("session/followup", 22, fmt.Sprintf(`{"sessionId":%q,"text":"next"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("addressable followup error: %+v", msg.Error)
	}
	if err := json.Unmarshal(msg.Result, &queued); err != nil {
		t.Fatal(err)
	}
	if queued.QueuedID != "q2" {
		t.Fatalf("followup result = %+v, want shared-counter q2", queued)
	}

	// Both user queues now have one free slot; fill steer and verify the
	// existing busy error and wording on overflow.
	if err := h.send("session/steer", 28, fmt.Sprintf(`{"sessionId":%q,"text":"fill steer"}`, sid)); err != nil {
		t.Fatal(err)
	}
	if msg := h.recv(t); msg.Error != nil {
		t.Fatalf("fill steer error: %+v", msg.Error)
	}
	if err := h.send("session/steer", 29, fmt.Sprintf(`{"sessionId":%q,"text":"overflow"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error == nil || msg.Error.Code != codeBusy || msg.Error.Message != "steer queue full" {
		t.Fatalf("full steer = %+v, want busy steer queue full", msg)
	}
	if _, ok := sess.Unqueue("q3"); !ok {
		t.Fatal("could not free the steer slot after the overflow check")
	}

	// A full target queue answers busy, never moved:false: the entry stays in
	// the steer queue, so a client keeps its row instead of reading delivery.
	if err := h.send("session/followup", 226, fmt.Sprintf(`{"sessionId":%q,"text":"blocker"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("blocker enqueue error: %+v", msg.Error)
	}
	var blocker QueuedResult
	if err := json.Unmarshal(msg.Result, &blocker); err != nil || blocker.QueuedID == "" {
		t.Fatalf("blocker result = %s, want a queued id", msg.Result)
	}
	if err := h.send("session/followup", 227, fmt.Sprintf(`{"sessionId":%q,"queuedId":"q1"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error == nil || msg.Error.Code != codeBusy || msg.Error.Message != "follow-up queue full" {
		t.Fatalf("move into a full queue = %+v, want busy follow-up queue full", msg)
	}
	if entry, ok := sess.steer.Get("q1"); !ok || entry.Text != "focus" {
		t.Fatalf("refused move changed the source: %+v, %v", entry, ok)
	}
	if _, ok := sess.Unqueue(blocker.QueuedID); !ok {
		t.Fatal("could not remove the blocker")
	}

	// Move the steer into the follow-up queue, preserving its id.
	if err := h.send("session/followup", 23, fmt.Sprintf(`{"sessionId":%q,"queuedId":"q1"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("move error: %+v", msg.Error)
	}
	var moved MovedQueuedResult
	if err := json.Unmarshal(msg.Result, &moved); err != nil {
		t.Fatal(err)
	}
	if !moved.Moved || moved.QueuedID != "q1" {
		t.Fatalf("move result = %+v, want moved:true q1", moved)
	}
	if sess.steer.Len() != 0 || sess.followUp.Len() != 2 {
		t.Fatalf("move left lengths %d/%d, want 0/2", sess.steer.Len(), sess.followUp.Len())
	}

	// The moved entry can be removed while the turn is still running.
	if err := h.send("session/unqueue", 24, fmt.Sprintf(`{"sessionId":%q,"queuedId":"q1"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("unqueue error: %+v", msg.Error)
	}
	if err := json.Unmarshal(msg.Result, &unqueued); err != nil {
		t.Fatal(err)
	}
	if !unqueued.Removed || unqueued.Kind != "followup" || unqueued.Text == nil || *unqueued.Text != "focus" {
		t.Fatalf("unqueue result = %+v, want removed followup focus", unqueued)
	}

	// Ingestion raced a move: the id is gone, but that is not an error and
	// moved:false is present on the wire.
	sess.followUp.TakeAll()
	if err := h.send("session/steer", 25, fmt.Sprintf(`{"sessionId":%q,"queuedId":"q2"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("raced move error: %+v", msg.Error)
	}
	if err := json.Unmarshal(msg.Result, &moved); err != nil {
		t.Fatal(err)
	}
	if moved.Moved || moved.QueuedID != "q2" {
		t.Fatalf("raced move result = %+v, want moved:false q2", moved)
	}
	if !strings.Contains(string(msg.Result), `"moved":false`) {
		t.Fatalf("raced move result omits moved:false: %s", msg.Result)
	}

	// Leave one entry queued when the turn ends, then remove it while idle.
	if err := h.send("session/followup", 26, fmt.Sprintf(`{"sessionId":%q,"text":"idle removal"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("followup for idle removal error: %+v", msg.Error)
	}
	if err := json.Unmarshal(msg.Result, &queued); err != nil {
		t.Fatal(err)
	}
	if queued.QueuedID != "q5" {
		t.Fatalf("idle-removal enqueue result = %+v, want q5", queued)
	}
	close(release)
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("prompt error: %+v", msg.Error)
	}
	if err := h.send("session/unqueue", 27, fmt.Sprintf(`{"sessionId":%q,"queuedId":"q5"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("idle unqueue error: %+v", msg.Error)
	}
	if err := json.Unmarshal(msg.Result, &unqueued); err != nil {
		t.Fatal(err)
	}
	if !unqueued.Removed || unqueued.Kind != "followup" || unqueued.Text == nil || *unqueued.Text != "idle removal" {
		t.Fatalf("idle unqueue result = %+v, want removed followup idle removal", unqueued)
	}
}

func TestServer_legacySessionRejectsQueuedOperations(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	sess := &fakeSession{id: "sess-legacy-queue"}
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		close(started)
		<-release
		return "done", false, nil
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/unqueue", 3, fmt.Sprintf(`{"sessionId":%q,"queuedId":"q1"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeMethodNotFound {
		t.Fatalf("legacy unqueue = %+v, want method not found", msg)
	}

	if err := h.send("session/prompt", 4, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"work"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := h.send("session/steer", 5, fmt.Sprintf(`{"sessionId":%q,"queuedId":"q1"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeMethodNotFound {
		t.Fatalf("legacy queuedId move = %+v, want method not found", msg)
	}
	close(release)
	if msg := h.recv(t); msg.Error != nil {
		t.Fatalf("prompt error: %+v", msg.Error)
	}
}
