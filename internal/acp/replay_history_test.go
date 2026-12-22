package acp

import (
	"encoding/json"
	"fmt"
	"testing"

	agentcontext "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/types"
)

// wakeDigestSample is a persisted wake-digest user row, the exact shape
// digestText writes: the marker, one bullet, and the trailer sentence.
const wakeDigestSample = "[WATCH] armed watch fired:\n- ci-check (shell: exit 0): tests green\n\n" +
	"This is a harness wake, not a message from the user. " +
	"Continue the task from where you left off; do not repeat polling that this wake replaces."

// replayedConversation drives one session/load and returns every update
// in wire order as (kind, text) — the text of a message chunk or a
// compaction card's summary, and empty for tool rows.
func replayedConversation(t *testing.T, h *acpHarness, persistedID string) [][2]string {
	t.Helper()
	if err := h.send("session/load", 3, loadParams(t, h, persistedID)); err != nil {
		t.Fatal(err)
	}
	var out [][2]string
	for {
		msg := h.recv(t)
		if msg.Method != "session/update" {
			if msg.Error != nil {
				t.Fatalf("session/load error: %+v", msg.Error)
			}
			return out
		}
		var env struct {
			Update struct {
				SessionUpdate string         `json:"sessionUpdate"`
				Content       ContentBlock   `json:"content"`
				Summary       []ContentBlock `json:"summary"`
			} `json:"update"`
		}
		if err := json.Unmarshal(msg.Params, &env); err != nil {
			t.Fatalf("update params: %v", err)
		}
		text := env.Update.Content.Text
		if len(env.Update.Summary) > 0 && text == "" {
			text = env.Update.Summary[0].Text
		}
		out = append(out, [2]string{env.Update.SessionUpdate, text})
	}
}

// initializeCompaction performs the handshake advertising the
// session.compaction capability, so replayed compaction records surface
// as cards.
func initializeCompaction(t *testing.T, h *acpHarness) {
	t.Helper()
	if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{"session":{"compaction":true}},"clientInfo":{"name":"test-client","version":"1"}}`); err != nil {
		t.Fatal(err)
	}
	h.recv(t)
}

// TestServer_replayProjectsDisplayHistory pins the replay-parity rule
// (ACP-06): session/load streams DisplayHistory — the archived rows plus
// the live conversation — with compaction carriers replayed as cards and
// wake digests as bracketed agent lines, in true transcript order.
func TestServer_replayProjectsDisplayHistory(t *testing.T) {
	sess := &fakeSession{id: "sess-replay"}
	sess.mu.Lock()
	sess.displayHistory = []types.Message{
		{Role: "user", Content: "archived question"},
		{Role: "assistant", Content: "archived answer"},
		{Role: "system", Content: agentcontext.ContinuationNotice("the compacted summary")},
		{Role: "user", Content: wakeDigestSample},
		{Role: "user", Content: "live question"},
		{Role: "assistant", Content: "live answer"},
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initializeCompaction(t, h)

	got := replayedConversation(t, h, "sess-replay")
	want := [][2]string{
		{UpdateUserMessageChunk, "archived question"},
		{UpdateAgentMessageChunk, "archived answer"},
		{UpdateCompaction, "the compacted summary"},
		{UpdateAgentMessageChunk, "[shell: exit 0]"},
		{UpdateUserMessageChunk, "live question"},
		{UpdateAgentMessageChunk, "live answer"},
	}
	if len(got) != len(want) {
		t.Fatalf("replayed %d updates, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("update %d = %q %q, want %q %q", i, got[i][0], got[i][1], w[0], w[1])
		}
	}
}

// TestServer_replayReasoning pins the resume-reasoning rule: session/load
// replays an assistant row's reasoning_content as an agent_thought_chunk
// before its visible text, so a resumed session restores the Thinking
// blocks the live stream would have shown (thought-before-prose).
func TestServer_replayReasoning(t *testing.T) {
	sess := &fakeSession{id: "sess-replay-reasoning"}
	sess.mu.Lock()
	sess.displayHistory = []types.Message{
		{Role: "user", Content: "why is the sky blue"},
		{Role: "assistant", ReasoningContent: "recall Rayleigh scattering", Content: "The sky is blue."},
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)

	got := replayedConversation(t, h, "sess-replay-reasoning")
	want := [][2]string{
		{UpdateUserMessageChunk, "why is the sky blue"},
		{UpdateAgentThoughtChunk, "recall Rayleigh scattering"},
		{UpdateAgentMessageChunk, "The sky is blue."},
	}
	if len(got) != len(want) {
		t.Fatalf("replayed %d updates, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("update %d = %q %q, want %q %q", i, got[i][0], got[i][1], w[0], w[1])
		}
	}
}

// TestServer_replayCompactionCardWithoutCapability pins the fallback:
// without session.compaction a replayed compaction record streams as an
// ordinary agent message chunk carrying the summary, and a trim
// fallback marker carries its own explanation.
func TestServer_replayCompactionCardWithoutCapability(t *testing.T) {
	sess := &fakeSession{id: "sess-replay2"}
	sess.mu.Lock()
	sess.displayHistory = []types.Message{
		{Role: "system", Content: agentcontext.ContinuationNotice("the compacted summary")},
		{Role: "system", Content: agentcontext.FallbackMarkerPrefix + " context trimmed to fit the budget"},
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)

	got := replayedConversation(t, h, "sess-replay2")
	if len(got) != 2 {
		t.Fatalf("replayed %d updates, want 2 chunks: %+v", len(got), got)
	}
	for i, want := range []string{"the compacted summary", "[context rollover] context trimmed to fit the budget"} {
		if got[i][0] != UpdateAgentMessageChunk || got[i][1] != want {
			t.Errorf("update %d = %q %q, want agent chunk %q", i, got[i][0], got[i][1], want)
		}
	}
}

// TestServer_replayCompactionCardShape pins the card shape with the
// capability: a completed compaction_update with a fresh session-scoped
// id (the same cmp-<n> namespace the live path uses) whose content is
// the summary.
func TestServer_replayCompactionCardShape(t *testing.T) {
	sess := &fakeSession{id: "sess-replay3"}
	sess.mu.Lock()
	sess.displayHistory = []types.Message{
		{Role: "system", Content: agentcontext.ContinuationNotice("first summary")},
		{Role: "system", Content: agentcontext.ContinuationNotice("second summary")},
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initializeCompaction(t, h)

	if err := h.send("session/load", 3, loadParams(t, h, "sess-replay3")); err != nil {
		t.Fatal(err)
	}
	cards := 0
	for {
		msg := h.recv(t)
		if msg.Method != "session/update" {
			if msg.Error != nil {
				t.Fatalf("session/load error: %+v", msg.Error)
			}
			break
		}
		var env struct {
			Update CompactionUpdate `json:"update"`
		}
		if err := json.Unmarshal(msg.Params, &env); err != nil {
			t.Fatalf("update params: %v", err)
		}
		if env.Update.SessionUpdate != UpdateCompaction {
			continue
		}
		cards++
		if env.Update.Status != CompactionCompleted {
			t.Errorf("card %d status = %q, want completed", cards, env.Update.Status)
		}
		wantID := fmt.Sprintf("cmp-%d", cards)
		if env.Update.CompactionID != wantID {
			t.Errorf("card %d id = %q, want %q (the session-scoped namespace)", cards, env.Update.CompactionID, wantID)
		}
		if len(env.Update.Summary) != 1 || env.Update.Summary[0].Text != fmt.Sprintf("%s summary", []string{"first", "second"}[cards-1]) {
			t.Errorf("card %d summary = %+v", cards, env.Update.Summary)
		}
	}
	if cards != 2 {
		t.Fatalf("replayed %d compaction cards, want 2", cards)
	}
}
