package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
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
	sess.mu.Lock()
	compacted := sess.compacted
	sess.mu.Unlock()
	if !compacted {
		t.Fatal("Compact was not called")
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
