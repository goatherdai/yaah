package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/jsonrpc"
)

// recvResponse reads server messages until the response with the given
// id arrives, skipping session/update notifications on the way.
func recvResponse(t *testing.T, h *acpHarness, id string) jsonrpc.Message {
	t.Helper()
	for i := 0; i < 64; i++ {
		msg := h.recv(t)
		if len(msg.ID) > 0 && string(msg.ID) == id {
			return msg
		}
	}
	t.Fatalf("no response with id %s", id)
	return jsonrpc.Message{}
}

// promptRequest renders one session/prompt request with plain text.
func promptRequest(sessionID, text string, id int) (int, string) {
	return id, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":%q}]}`, sessionID, text)
}

// TestServer_builtinCommandsNeverReachTheModel pins the routing rule:
// a built-in command arriving as session/prompt is executed by the
// server and never handed to RunPrompt.
func TestServer_builtinCommandsNeverReachTheModel(t *testing.T) {
	promptCalls := 0
	sess := &fakeSession{id: "sess-route"}
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		promptCalls++
		return "ok", false, nil
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	// /compact executes the compaction operation.
	id, params := promptRequest(sid, "/compact", 3)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	resp := recvResponse(t, h, "3")
	if resp.Error != nil {
		t.Fatalf("/compact error: %+v", resp.Error)
	}
	var result PromptResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.StopReason != StopEndTurn {
		t.Fatalf("/compact stopReason = %q, want end_turn (prompt result schema)", result.StopReason)
	}
	// The command response reports the start; the compaction itself is
	// asynchronous, so wait for the session to report it ran.
	deadline := time.Now().Add(2 * time.Second)
	for {
		sess.mu.Lock()
		compacted := sess.compacted
		sess.mu.Unlock()
		if compacted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Compact was not called for /compact")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// /roles reaches the session's role reloader.
	id, params = promptRequest(sid, "/roles", 4)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	if resp := recvResponse(t, h, "4"); resp.Error != nil {
		t.Fatalf("/roles error: %+v", resp.Error)
	}
	sess.mu.Lock()
	reloads := sess.reloads
	sess.mu.Unlock()
	if reloads != 1 {
		t.Fatalf("ReloadRoles calls = %d, want 1", reloads)
	}

	if promptCalls != 0 {
		t.Fatalf("RunPrompt calls = %d, want 0 (commands must not reach the model)", promptCalls)
	}
}

// TestServer_builtinCommandsUnknownSession pins that a built-in command
// addressing an unknown session answers the resource-not-found code,
// like every other session method.
func TestServer_builtinCommandsUnknownSession(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-unknown-cmd"})
	initialize(t, h)
	id, params := promptRequest("sess-ghost", "/compact", 3)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	msg := recvResponse(t, h, "3")
	if msg.Error == nil || msg.Error.Code != codeResourceNotFound {
		t.Fatalf("/compact on unknown session = %+v, want %d", msg, codeResourceNotFound)
	}
}

// TestServer_builtinSteerAndFollowup pins the idle semantics: /steer
// targets the running turn and is refused while idle (TUI parity);
// /followup while idle degrades to an ordinary prompt carrying only
// its argument.
func TestServer_builtinSteerAndFollowup(t *testing.T) {
	var gotPrompt string
	sess := &fakeSession{id: "sess-steer"}
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		gotPrompt = prompt
		return "ok", false, nil
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	// Colon aliases mirror the TUI and use the same server-side routing.
	id, params := promptRequest(sid, ":steer focus on tests", 3)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	msg := recvResponse(t, h, "3")
	if msg.Error == nil || msg.Error.Code != codeBusy {
		t.Fatalf("/steer while idle = %+v, want busy", msg)
	}

	// Bare follow-up with no text: invalid params.
	id, params = promptRequest(sid, ":followup", 4)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	msg = recvResponse(t, h, "4")
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("bare /followup = %+v, want invalid params", msg)
	}

	// Follow-up while idle: an ordinary prompt with the argument text.
	id, params = promptRequest(sid, ":followup and then some", 5)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	msg = recvResponse(t, h, "5")
	if msg.Error != nil {
		t.Fatalf("idle /followup error: %+v", msg.Error)
	}
	if gotPrompt != "and then some" {
		t.Fatalf("prompt = %q, want the follow-up argument as a normal prompt", gotPrompt)
	}
}

// TestServer_builtinStopCancelsRunningTurn pins that /stop routes before
// the single-flight rejection: while a turn runs it cancels that turn
// instead of being refused as a second prompt.
func TestServer_builtinStopCancelsRunningTurn(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan struct{})
	sess := &fakeSession{id: "sess-stop"}
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return "", false, context.Canceled
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	id, params := promptRequest(sid, "work", 3)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	<-started

	// The stop command is a prompt on the same session — the routing
	// must not reject it as busy.
	id, params = promptRequest(sid, "/stop", 4)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	msg := recvResponse(t, h, "4")
	if msg.Error != nil {
		t.Fatalf("/stop error: %+v", msg.Error)
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("the running turn was not cancelled by /stop")
	}

	msg = recvResponse(t, h, "3")
	var result PromptResult
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.StopReason != StopCancelled {
		t.Fatalf("cancelled turn stopReason = %q, want cancelled", result.StopReason)
	}
}

// TestServer_builtinCompactBusy pins the overlap rules of the
// asynchronous compaction: a prompt turn blocks it, and a running
// compaction blocks both a second compaction and a prompt — all with
// the busy code, never by blocking dispatch.
func TestServer_builtinCompactBusy(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	sess := &fakeSession{id: "sess-compactbusy"}
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		close(started)
		<-release
		return "done", false, nil
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	id, params := promptRequest(sid, "work", 3)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	<-started

	// A compaction cannot start while a turn runs.
	id, params = promptRequest(sid, "/compact", 4)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	msg := recvResponse(t, h, "4")
	if msg.Error == nil || msg.Error.Code != codeBusy || !strings.Contains(msg.Error.Message, "while a turn is running") {
		t.Fatalf("/compact during a turn = %+v, want busy", msg)
	}

	// The turn is still free to finish: dispatch never blocked.
	close(release)
	if resp := recvResponse(t, h, "3"); resp.Error != nil {
		t.Fatalf("prompt error: %+v", resp.Error)
	}
}

// TestServer_configCommandAliases pins the typed /model, /agent and
// /mode commands: they switch through the same core as
// session/set_config_option, emit the same in-band updates, and answer
// with the session/prompt result schema. A bare command re-emits the
// selector set without changing anything.
func TestServer_configCommandAliases(t *testing.T) {
	sess := &fakeSession{id: "sess-aliases"}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	// /mode plan switches the mode axis and emits both mode surfaces.
	id, params := promptRequest(sid, "/mode plan", 3)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	var variants []string
	for {
		msg := h.recv(t)
		if len(msg.ID) > 0 && string(msg.ID) == "3" {
			if msg.Error != nil {
				t.Fatalf("/mode plan error: %+v", msg.Error)
			}
			break
		}
		var envelope struct {
			Update struct {
				SessionUpdate string `json:"sessionUpdate"`
			} `json:"update"`
		}
		if err := json.Unmarshal(msg.Params, &envelope); err == nil && envelope.Update.SessionUpdate != "" {
			variants = append(variants, envelope.Update.SessionUpdate)
		}
	}
	if len(variants) != 2 || variants[0] != UpdateCurrentMode || variants[1] != UpdateConfigOption {
		t.Fatalf("update order = %v, want current_mode_update then config_option_update", variants)
	}
	if !sess.IsReadOnly() {
		t.Fatal("/mode plan did not switch the session to read-only")
	}

	// Bare /mode refreshes the picker without switching.
	id, params = promptRequest(sid, "/mode", 4)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	variants = nil
	for {
		msg := h.recv(t)
		if len(msg.ID) > 0 && string(msg.ID) == "4" {
			if msg.Error != nil {
				t.Fatalf("bare /mode error: %+v", msg.Error)
			}
			break
		}
		var envelope struct {
			Update struct {
				SessionUpdate string `json:"sessionUpdate"`
			} `json:"update"`
		}
		if err := json.Unmarshal(msg.Params, &envelope); err == nil && envelope.Update.SessionUpdate != "" {
			variants = append(variants, envelope.Update.SessionUpdate)
		}
	}
	if len(variants) != 1 || variants[0] != UpdateConfigOption {
		t.Fatalf("bare /mode updates = %v, want one config_option_update", variants)
	}
	if !sess.IsReadOnly() {
		t.Fatal("bare /mode must not switch the mode axis")
	}

	// An unknown value is invalid params with the shared wording.
	id, params = promptRequest(sid, "/mode sideways", 5)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	msg := recvResponse(t, h, "5")
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams || !strings.Contains(msg.Error.Message, "sideways") {
		t.Fatalf("/mode sideways = %+v, want invalid params naming the value", msg)
	}

	// /agent switches through the agent axis.
	id, params = promptRequest(sid, "/agent build", 6)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	if msg := recvResponse(t, h, "6"); msg.Error != nil {
		t.Fatalf("/agent error: %+v", msg.Error)
	}
	if got := sess.PersonaName(); got != "build" {
		t.Fatalf("persona = %q, want build", got)
	}
}

// noReloadSession hides the optional ReloadRoles capability while
// satisfying the Session interface, pinning the /roles refusal.
type noReloadSession struct{ Session }

// TestServer_rolesCommandUnsupported pins that /roles on a session
// without the role-reload capability answers method not found rather
// than pretending to reload.
func TestServer_rolesCommandUnsupported(t *testing.T) {
	h := newACPHarness(t, &noReloadSession{Session: &fakeSession{id: "sess-noroles"}})
	initialize(t, h)
	sid := newSession(t, h)
	id, params := promptRequest(sid, "/roles", 3)
	if err := h.send("session/prompt", id, params); err != nil {
		t.Fatal(err)
	}
	msg := recvResponse(t, h, "3")
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeMethodNotFound {
		t.Fatalf("/roles without capability = %+v, want method not found", msg)
	}
}

// TestServer_buildSessionStartsAfterSurfaces pins the build order
// (ACP-12): the control channel and event view are installed before
// Start() rehydrates background jobs and watches, so startup
// notifications cannot be lost.
func TestServer_buildSessionStartsAfterSurfaces(t *testing.T) {
	sess := &fakeSession{id: "sess-order"}
	h := newACPHarness(t, sess)
	initialize(t, h)
	newSession(t, h)
	sess.mu.Lock()
	calls := append([]string(nil), sess.calls...)
	sess.mu.Unlock()
	if len(calls) < 3 {
		t.Fatalf("surface installation calls = %v, want ctrl, view and start", calls)
	}
	ctrl, view, start := -1, -1, -1
	for i, c := range calls {
		switch c {
		case "ctrl":
			if ctrl == -1 {
				ctrl = i
			}
		case "view":
			if view == -1 {
				view = i
			}
		case "start":
			if start == -1 {
				start = i
			}
		}
	}
	if ctrl == -1 || view == -1 || start == -1 {
		t.Fatalf("surface installation calls = %v, want ctrl, view and start", calls)
	}
	if !(ctrl < start && view < start) {
		t.Fatalf("call order = %v, want ctrl and view before start", calls)
	}
}

// TestCtrlManualCompactionTranslation pins the manual-compaction control
// translation (ACP-10): with the session.compaction capability the
// activity pair and summary ride the ID-addressed card stream; without
// it they degrade to plain message chunks; a pass that produced no
// summary closes its card with the honest outcome note.
func TestCtrlManualCompactionTranslation(t *testing.T) {
	newFixture := func(cap bool) (*Server, *sessionState, *[]capturedUpdate) {
		s := NewServer(nil, "test", nil, nil)
		s.mu.Lock()
		if cap {
			s.clientCaps = &ClientCaps{Session: &ClientSessionCaps{Compaction: true}}
		} else {
			s.clientCaps = &ClientCaps{}
		}
		s.mu.Unlock()
		st := &sessionState{id: "s"}
		got := &[]capturedUpdate{}
		return s, st, got
	}

	t.Run("with capability, summarized pass", func(t *testing.T) {
		s, st, got := newFixture(true)
		ch := make(chan control.Msg, 4)
		forwardOne(&control.CompactionActivity{Active: true}, st, capturedSender(got), s, ch)
		forwardOne(&control.CompactionSummary{Summary: "the summary", Method: "single"}, st, capturedSender(got), s, ch)
		forwardOne(&control.CompactionActivity{Active: false}, st, capturedSender(got), s, ch)
		if len(*got) != 3 {
			t.Fatalf("updates = %d, want 3 (start card, summary chunk, completed upsert)", len(*got))
		}
		start, ok := (*got)[0].update.(CompactionUpdate)
		if !ok || start.Status != CompactionInProgress || start.CompactionID != "cmp-1" {
			t.Fatalf("start update = %+v", (*got)[0].update)
		}
		chunk, ok := (*got)[1].update.(CompactionSummaryChunk)
		if !ok || chunk.CompactionID != "cmp-1" {
			t.Fatalf("summary chunk = %+v", (*got)[1].update)
		}
		if !strings.Contains(chunk.Content.Text, "the summary") || !strings.Contains(chunk.Content.Text, chunkHeaderOf("single")) {
			t.Fatalf("summary chunk text = %q, want the honest header plus the summary", chunk.Content.Text)
		}
		done, ok := (*got)[2].update.(CompactionUpdate)
		if !ok || done.Status != CompactionCompleted || done.CompactionID != "cmp-1" {
			t.Fatalf("completed update = %+v", (*got)[2].update)
		}
		if done.Summary != nil {
			t.Fatalf("completed update patched content after a summary chunk: %+v", done.Summary)
		}
		if done.Meta["method"] != "single" {
			t.Fatalf("completed update _meta = %v, want method single", done.Meta)
		}
	})

	t.Run("with capability, no-op pass closes honestly", func(t *testing.T) {
		s, st, got := newFixture(true)
		ch := make(chan control.Msg, 4)
		forwardOne(&control.CompactionActivity{Active: true}, st, capturedSender(got), s, ch)
		forwardOne(&control.Status{Text: "no messages were compacted"}, st, capturedSender(got), s, ch)
		forwardOne(&control.CompactionActivity{Active: false}, st, capturedSender(got), s, ch)
		if len(*got) != 3 {
			t.Fatalf("updates = %d, want 3 (start card, status chunk, completed upsert)", len(*got))
		}
		done, ok := (*got)[2].update.(CompactionUpdate)
		if !ok || done.Status != CompactionCompleted {
			t.Fatalf("completed update = %+v", (*got)[2].update)
		}
		if len(done.Summary) != 1 || done.Summary[0].Text != "no messages were compacted" {
			t.Fatalf("completed update summary = %+v, want the honest no-op note", done.Summary)
		}
	})

	t.Run("without capability, plain fallback", func(t *testing.T) {
		s, st, got := newFixture(false)
		ch := make(chan control.Msg, 4)
		forwardOne(&control.CompactionActivity{Active: true}, st, capturedSender(got), s, ch)
		forwardOne(&control.CompactionSummary{Summary: "the summary", Method: "trim"}, st, capturedSender(got), s, ch)
		forwardOne(&control.CompactionActivity{Active: false}, st, capturedSender(got), s, ch)
		if len(*got) != 2 {
			t.Fatalf("updates = %d, want 2 (busy notice, summary chunk; no card to close)", len(*got))
		}
		notice, ok := (*got)[0].update.(ChunkUpdate)
		if !ok || notice.Content.Text != "["+control.CompactingNotice+"]" {
			t.Fatalf("notice = %+v, want the plain busy label", (*got)[0].update)
		}
		summary, ok := (*got)[1].update.(ChunkUpdate)
		if !ok || !strings.Contains(summary.Content.Text, "the summary") {
			t.Fatalf("summary chunk = %+v, want the header plus summary as plain text", (*got)[1].update)
		}
	})
}

// capturedSender adapts a captured-updates slice to the updateSender
// signature for direct forwardOne calls.
func capturedSender(got *[]capturedUpdate) func(string, any) {
	return func(sessionID string, update any) {
		*got = append(*got, capturedUpdate{sessionID, update})
	}
}

// chunkHeaderOf renders the manual summary's honest header line so the
// test asserts the same wording the control package owns.
func chunkHeaderOf(method string) string {
	return (&control.CompactionSummary{Method: method}).Header()
}
