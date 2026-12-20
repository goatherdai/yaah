package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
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
	if msg := h.recv(t); msg.Error != nil {
		t.Fatalf("session/steer error: %+v", msg.Error)
	}
	if err := h.send("session/followup", 6, fmt.Sprintf(`{"sessionId":%q,"text":"next"}`, sid)); err != nil {
		t.Fatal(err)
	}
	if msg := h.recv(t); msg.Error != nil {
		t.Fatalf("session/followup error: %+v", msg.Error)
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
