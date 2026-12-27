package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/goatherdai/yaah/internal/types"
)

// wireStore installs canned session/list and session/delete callbacks on
// the harness server (must happen before traffic starts).
func wireStore(h *acpHarness, pages [][]SessionInfo, deleted *[]string) {
	h.server.ListSessions = func(cwdFilter, cursor string) ([]SessionInfo, string, error) {
		switch cursor {
		case "":
			if len(pages) == 0 {
				return []SessionInfo{}, "", nil
			}
			return append([]SessionInfo(nil), pages[0]...), "page-2", nil
		case "page-2":
			if len(pages) > 1 {
				return append([]SessionInfo(nil), pages[1]...), "", nil
			}
			return []SessionInfo{}, "", nil
		default:
			return nil, "", fmt.Errorf("%w: cursor %q", ErrInvalidCursor, cursor)
		}
	}
	h.server.DeleteSession = func(id string) error {
		if deleted != nil {
			*deleted = append(*deleted, id)
		}
		// Unknown ids surface as ErrNoSession: session/delete succeeds
		// silently for them.
		return fmt.Errorf("%w: %s", ErrNoSession, id)
	}
}

// listResult decodes a session/list result.
func listResult(t *testing.T, msg jsonrpc.Message) ListSessionsResult {
	t.Helper()
	if msg.Error != nil {
		t.Fatalf("session/list error: %+v", msg.Error)
	}
	var result ListSessionsResult
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatalf("session/list result: %v (%s)", err, msg.Result)
	}
	return result
}

// TestServer_capabilitiesReflectWiring pins the advertisement rule: a
// capability is advertised only when its plumbing is wired, so clients
// never call a method the server cannot execute.
func TestServer_capabilitiesReflectWiring(t *testing.T) {
	s := NewServer(func(BuildOptions) (Session, error) { return nil, fmt.Errorf("not used") }, "test", nil, nil)

	caps := s.capabilities()
	if !caps.LoadSession {
		t.Error("loadSession must always be advertised")
	}
	if caps.Session == nil {
		t.Fatal("sessionCapabilities missing; resume/close have no store dependency")
	}
	if caps.Session.List != nil {
		t.Error("list advertised without a ListSessions callback")
	}
	if caps.Session.Delete != nil {
		t.Error("delete advertised without a DeleteSession callback")
	}
	if caps.Session.Resume == nil || caps.Session.Close == nil {
		t.Error("resume/close must be advertised: they need no store plumbing")
	}

	s.ListSessions = func(string, string) ([]SessionInfo, string, error) { return nil, "", nil }
	s.DeleteSession = func(string) error { return nil }
	caps = s.capabilities()
	if caps.Session.List == nil || caps.Session.Delete == nil {
		t.Error("wired callbacks must advertise list/delete")
	}

	// The wire shape the capability tests bind on: each flip is {}.
	raw, err := json.Marshal(caps.Session)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"list":{}`, `"resume":{}`, `"close":{}`, `"delete":{}`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("sessionCapabilities wire missing %s: %s", want, raw)
		}
	}
}

// TestServer_sessionResumeAttachesWithoutReplay pins the resume
// contract: no history replay precedes the response, the response carries
// the mode picker, and a foreign (store-unknown) id is invalid params.
func TestServer_sessionResumeAttachesWithoutReplay(t *testing.T) {
	t.Run("live attach, no history replay", func(t *testing.T) {
		sess := &fakeSession{
			id: "sess-test",
			history: []types.Message{
				{Role: "user", Content: "hello"},
				{Role: "assistant", Content: "hi there"},
			},
		}
		h := newACPHarness(t, sess)
		initialize(t, h)
		sid := newSession(t, h)

		if err := h.send("session/resume", 3, loadParams(t, h, sid)); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Method == "session/update" {
			t.Fatalf("session/resume replayed history before responding: %+v", msg)
		}
		if msg.Error != nil {
			t.Fatalf("session/resume error: %+v", msg.Error)
		}
		var resumed SessionResumeResult
		if err := json.Unmarshal(msg.Result, &resumed); err != nil {
			t.Fatalf("session/resume result: %v", err)
		}
		assertModeConfigOption(t, resumed.ConfigOptions, SessionModeBuild)
	})

	t.Run("foreign id rejected with invalid params", func(t *testing.T) {
		h := newACPHarnessFactory(t, func(resumeID string) (Session, error) {
			if resumeID != "sess-known" {
				return nil, fmt.Errorf("session not found: %s", resumeID)
			}
			return &fakeSession{id: "sess-known"}, nil
		})
		initialize(t, h)
		if err := h.send("session/resume", 3, loadParams(t, h, "sess-foreign")); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil {
			t.Fatalf("expected invalid-params error, got result %s", msg.Result)
		}
		if msg.Error.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("error code = %d, want %d", msg.Error.Code, jsonrpc.CodeInvalidParams)
		}
	})

	t.Run("missing sessionId rejected", func(t *testing.T) {
		h := newACPHarness(t, nil)
		initialize(t, h)
		if err := h.send("session/resume", 3, `{}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("expected invalid params for missing sessionId, got %+v", msg)
		}
	})
}

// TestServer_sessionResumeOnBusySession pins the shared no-overlap rule:
// a resume on a session with an in-flight prompt is rejected busy.
func TestServer_sessionResumeOnBusySession(t *testing.T) {
	started := make(chan struct{})
	released := make(chan struct{})
	sess := &fakeSession{
		id: "sess-test",
		prompt: func(ctx context.Context, prompt string) (string, bool, error) {
			close(started)
			<-released
			return "late", false, nil
		},
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"long"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := h.send("session/resume", 4, loadParams(t, h, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil {
		t.Fatalf("expected busy error while prompt in flight, got %s", msg.Result)
	}
	if msg.Error.Code != codeBusy {
		t.Fatalf("error code = %d, want %d", msg.Error.Code, codeBusy)
	}
	close(released)
}

// TestServer_sessionListPagingAndFilterValidation pins the paging
// contract: pages chain through the opaque cursor, the final page
// carries no nextCursor, sessions is an array (never null), an
// unparsable cursor is invalid params, a non-absolute cwd filter is
// rejected outright, and the unwired capability stays method-not-found.
func TestServer_sessionListPagingAndFilterValidation(t *testing.T) {
	t.Run("paged chain ends without nextCursor", func(t *testing.T) {
		h := newACPHarness(t, nil)
		wireStore(h, [][]SessionInfo{
			{{SessionID: "sess-a", Cwd: h.cwd, Title: "First"}},
			{{SessionID: "sess-b", Cwd: h.cwd}},
		}, nil)
		initialize(t, h)

		if err := h.send("session/list", 3, `{}`); err != nil {
			t.Fatal(err)
		}
		page := listResult(t, h.recv(t))
		if len(page.Sessions) != 1 || page.Sessions[0].SessionID != "sess-a" {
			t.Fatalf("first page = %+v", page.Sessions)
		}
		if page.NextCursor != "page-2" {
			t.Fatalf("nextCursor = %q, want page-2", page.NextCursor)
		}

		if err := h.send("session/list", 4, `{"cursor":"page-2"}`); err != nil {
			t.Fatal(err)
		}
		page = listResult(t, h.recv(t))
		if len(page.Sessions) != 1 || page.Sessions[0].SessionID != "sess-b" {
			t.Fatalf("second page = %+v", page.Sessions)
		}
		if page.NextCursor != "" {
			t.Fatalf("final page still advertises nextCursor %q", page.NextCursor)
		}
	})

	t.Run("empty page is an array not null", func(t *testing.T) {
		h := newACPHarness(t, nil)
		wireStore(h, [][]SessionInfo{{}}, nil)
		initialize(t, h)
		if err := h.send("session/list", 3, `{}`); err != nil {
			t.Fatal(err)
		}
		raw := string(h.recv(t).Result)
		if !strings.Contains(raw, `"sessions":[]`) {
			t.Fatalf("empty page must serialize as [], got %s", raw)
		}
	})

	t.Run("unparsable cursor is invalid params", func(t *testing.T) {
		h := newACPHarness(t, nil)
		wireStore(h, [][]SessionInfo{{}}, nil)
		initialize(t, h)
		if err := h.send("session/list", 3, `{"cursor":"@@@garbage@@@"}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("expected invalid params for garbage cursor, got %+v", msg)
		}
	})

	t.Run("relative cwd filter is invalid params", func(t *testing.T) {
		h := newACPHarness(t, nil)
		wireStore(h, [][]SessionInfo{{}}, nil)
		initialize(t, h)
		if err := h.send("session/list", 3, `{"cwd":"relative/path"}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("expected invalid params for relative cwd, got %+v", msg)
		}
	})

	t.Run("unwired list is method-not-found with an availability message", func(t *testing.T) {
		h := newACPHarness(t, nil)
		initialize(t, h)
		if err := h.send("session/list", 3, `{}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeMethodNotFound || !strings.Contains(msg.Error.Message, "not available") {
			t.Fatalf("expected method-not-found availability error without wiring, got %+v", msg)
		}
	})
}

// TestServer_retireSessionJoinsDoneOnlyRun pins the join for the done-only
// runningPrompt that prompt.go leaves behind when the prompt has returned
// but its goroutine is still flushing updates: cancel is nil there, so
// the pre-refactor code skipped the join and could free the session under
// a still-unwinding goroutine. retireSession must wait for runDone (within
// stopRunJoinTimeout) before freeing the session.
func TestServer_retireSessionJoinsDoneOnlyRun(t *testing.T) {
	runDone := make(chan struct{})
	sess := &fakeSession{id: "sess-test"}
	s := &Server{
		logf:     func(string, ...any) {},
		sessions: map[string]*sessionState{"sess-test": {id: "sess-test", sess: sess, run: &runningPrompt{done: runDone}}},
	}
	st := s.sessions["sess-test"]

	freed := make(chan struct{})
	go func() {
		s.retireSession(st)
		close(freed)
	}()

	select {
	case <-freed:
		t.Fatal("retireSession freed the session while the done-only run was still unwinding")
	case <-time.After(100 * time.Millisecond):
	}

	close(runDone)
	select {
	case <-freed:
	case <-time.After(stopRunJoinTimeout + time.Second):
		t.Fatal("retireSession did not free the session after the run unwound")
	}
	if n := sess.closedCount(); n != 1 {
		t.Fatalf("session closed %d time(s), want 1", n)
	}
}

// TestServer_sessionCloseCancelsInFlightAndFrees pins the close
// contract: an in-flight prompt resolves cancelled, the close request
// answers {}, the underlying session is freed, and the retired id is no
// longer closable.
func TestServer_sessionCloseCancelsInFlightAndFrees(t *testing.T) {
	started := make(chan struct{})
	sess := &fakeSession{
		id: "sess-test",
		prompt: func(ctx context.Context, prompt string) (string, bool, error) {
			close(started)
			<-ctx.Done()
			return "", false, ctx.Err()
		},
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"long task"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := h.send("session/close", 4, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
		t.Fatal(err)
	}

	promptDone, closeDone := false, false
	for i := 0; i < 8 && !(promptDone && closeDone); i++ {
		msg := h.recv(t)
		switch {
		case msg.ID != nil && strings.Contains(string(msg.ID), "3") && msg.Error == nil:
			var result PromptResult
			if err := json.Unmarshal(msg.Result, &result); err != nil {
				t.Fatalf("prompt result: %v", err)
			}
			if result.StopReason != StopCancelled {
				t.Fatalf("prompt stopReason = %q, want cancelled", result.StopReason)
			}
			promptDone = true
		case msg.ID != nil && strings.Contains(string(msg.ID), "4"):
			if msg.Error != nil {
				t.Fatalf("session/close error: %+v", msg.Error)
			}
			if got := strings.TrimSpace(string(msg.Result)); got != "{}" {
				t.Fatalf("session/close result = %s, want empty object", got)
			}
			closeDone = true
		default:
			t.Fatalf("unexpected message: %+v", msg)
		}
	}
	if !promptDone || !closeDone {
		t.Fatalf("missing responses (prompt=%v close=%v)", promptDone, closeDone)
	}
	if n := sess.closedCount(); n != 1 {
		t.Fatalf("session closed %d time(s), want 1", n)
	}

	// The session was freed; the id is not closable again — the spec's
	// resource-not-found code, not invalid params.
	if err := h.send("session/close", 5, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != codeResourceNotFound {
		t.Fatalf("expected resource-not-found closing a retired session, got %+v", msg)
	}
}

// TestServer_sessionDeletePrunesStoreAndSucceedsSilently pins delete: a
// live session is torn down first (close contract), the store callback
// receives the id, and unknown or already-deleted ids succeed silently
// without raising an error to the client.
func TestServer_sessionDeletePrunesStoreAndSucceedsSilently(t *testing.T) {
	sess := &fakeSession{id: "sess-live"}
	h := newACPHarness(t, sess)
	var deleted []string
	wireStore(h, nil, &deleted)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/delete", 3, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("session/delete error: %+v", msg.Error)
	}
	if got := strings.TrimSpace(string(msg.Result)); got != "{}" {
		t.Fatalf("session/delete result = %s, want empty object", got)
	}
	if n := sess.closedCount(); n != 1 {
		t.Fatalf("live session closed %d time(s), want 1", n)
	}
	if len(deleted) != 1 || deleted[0] != sid {
		t.Fatalf("deleted ids = %v, want [%s]", deleted, sid)
	}

	// A never-created id also succeeds silently (spec D2).
	if err := h.send("session/delete", 4, `{"sessionId":"tck-never-created"}`); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("delete of unknown id must succeed silently: %+v", msg.Error)
	}
	if got := strings.TrimSpace(string(msg.Result)); got != "{}" {
		t.Fatalf("delete of unknown id result = %s, want empty object", got)
	}
	if len(deleted) != 2 || deleted[1] != "tck-never-created" {
		t.Fatalf("store callback saw %v, want both ids", deleted)
	}
}

// TestServer_sessionInfoUpdate pins the transport behavior for the
// engine's title transition: a TitleSetEvent the loop publishes during a
// prompt reaches the client as exactly one session/update carrying
// session_info_update (title + RFC3339 updatedAt) before end_turn. The
// engine's once-per-session guarantee itself is pinned in
// internal/agent's TestSessionPersister_titleTransition — this harness
// has no persister, so re-emission suppression is not asserted here.
func TestServer_sessionInfoUpdate(t *testing.T) {
	sess := &fakeSession{id: "sess-tl"}
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		if v := sess.currentView(); v != nil {
			v.HandleEvent(&agent.TitleSetEvent{
				Title:     "fix the flaky test",
				UpdatedAt: 1761060000,
			})
		}
		return "done", false, nil
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	sawInfo := false
	if err := h.send("session/prompt", 10, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"turn"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	for {
		msg := h.recv(t)
		if msg.Method == "session/update" {
			var env updateEnvelope
			if err := json.Unmarshal(msg.Params, &env); err != nil {
				t.Fatalf("update envelope: %v", err)
			}
			var info SessionInfoUpdate
			if err := json.Unmarshal(env.Update, &info); err != nil {
				t.Fatalf("update payload: %v", err)
			}
			if info.SessionUpdate == UpdateSessionInfo {
				if sawInfo {
					t.Fatal("duplicate session_info_update for one transition")
				}
				sawInfo = true
				if info.Title != "fix the flaky test" {
					t.Fatalf("title = %v", info.Title)
				}
				if want := time.Unix(1761060000, 0).UTC().Format(time.RFC3339); info.UpdatedAt != want {
					t.Fatalf("updatedAt = %q, want %q", info.UpdatedAt, want)
				}
			}
			continue
		}
		if msg.Error != nil {
			t.Fatalf("prompt returned error: %+v", msg.Error)
		}
		if !strings.Contains(string(msg.Result), `"stopReason":"end_turn"`) {
			continue
		}
		break
	}
	if !sawInfo {
		t.Fatal("session_info_update never arrived on the title transition")
	}
}

// TestServer_sessionDeleteUnwiredHasNoSideEffects pins the worst-case
// ordering: when delete is not wired, an unadvertised-but-asked
// session/delete must be method-not-found with an availability message
// WITHOUT having first torn down the live session.
func TestServer_sessionDeleteUnwiredHasNoSideEffects(t *testing.T) {
	sess := &fakeSession{id: "sess-live"}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/delete", 3, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeMethodNotFound || !strings.Contains(msg.Error.Message, "not available") {
		t.Fatalf("expected method-not-found availability error, got %+v", msg)
	}
	if n := sess.closedCount(); n != 0 {
		t.Fatalf("unwired delete closed the live session %d time(s)", n)
	}
}

// TestServer_CanonicalFilterCwd pins the list-filter rules: empty is
// allowed (matches everything), relative paths are rejected, absolute
// paths are canonicalized equivalently to a session cwd (compare against
// the same canonicalization instead of the raw temp path — macOS and
// Windows spell both through symlinked / junctioned parents), and a
// missing directory still canonicalizes (it must match nothing rather
// than error).
func TestServer_CanonicalFilterCwd(t *testing.T) {
	cwd := t.TempDir()
	got, err := CanonicalFilterCwd("")
	if err != nil || got != "" {
		t.Fatalf("empty filter = (%q, %v), want (\"\", nil)", got, err)
	}
	if _, err := CanonicalFilterCwd("relative"); err == nil {
		t.Fatal("relative filter must be rejected")
	}
	got, err = CanonicalFilterCwd(filepath.Join(cwd, "..", filepath.Base(cwd)))
	if err != nil {
		t.Fatalf("absolute filter: %v", err)
	}
	want, err := CanonicalFilterCwd(cwd)
	if err != nil {
		t.Fatalf("reference canonicalization: %v", err)
	}
	if got != want {
		t.Fatalf("canonicalized filter = %q, want %q", got, want)
	}
	if _, err = CanonicalFilterCwd(filepath.Join(cwd, "does-not-exist")); err != nil {
		t.Fatalf("nonexistent filter must still canonicalize: %v", err)
	}
}

// The "[tool:" prefix identifies a synthetic carrier only when the row
// also carries tool calls. Assistant text with that prefix is a real
// reply and must survive session/load replay.
func TestReplayableSyntheticCarrierNeedsToolCalls(t *testing.T) {
	tests := []struct {
		name     string
		message  types.Message
		wantKind string
		wantText string
	}{
		{
			name: "carrier with calls is skipped",
			message: types.Message{
				Role:      "assistant",
				Content:   "[tool:read] {}",
				ToolCalls: []types.ToolCall{{ID: "call-1"}},
			},
		},
		{
			name:     "prefix without calls is real text",
			message:  types.Message{Role: "assistant", Content: "[tool:question] asked"},
			wantKind: UpdateAgentMessageChunk,
			wantText: "[tool:question] asked",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			kind, text := replayable(tc.message)
			if kind != tc.wantKind || text != tc.wantText {
				t.Errorf("replayable() = (%q, %q), want (%q, %q)", kind, text, tc.wantKind, tc.wantText)
			}
		})
	}
}

// assertModes pins the spec's modes block: present, with a current id
// that names one of the available modes and the build/plan vocabulary
// with human-readable names.
func assertModes(t *testing.T, modes *SessionModeState, current string) {
	t.Helper()
	if modes == nil {
		t.Fatal("modes block is absent")
	}
	if modes.CurrentModeID != current {
		t.Fatalf("modes.currentModeId = %q, want %q", modes.CurrentModeID, current)
	}
	ids := make(map[string]string, len(modes.AvailableModes))
	for _, m := range modes.AvailableModes {
		if m.ID == "" || m.Name == "" {
			t.Fatalf("available mode %+v lacks id or name", m)
		}
		ids[m.ID] = m.Name
	}
	if _, ok := ids[current]; !ok {
		t.Fatalf("currentModeId %q is not one of availableModes %v", current, ids)
	}
	if _, ok := ids[SessionModeBuild]; !ok {
		t.Fatalf("availableModes %v lacks the build mode", ids)
	}
	if _, ok := ids[SessionModePlan]; !ok {
		t.Fatalf("availableModes %v lacks the plan mode", ids)
	}
}

// TestServer_modesAcrossSessionLifecycle pins the SessionModeState
// advertisement: session/new, session/load, and session/resume all
// carry the modes block with the session's current mode, so a
// mode-aware client (Zed's Plan/Build pill) can render and switch.
func TestServer_modesAcrossSessionLifecycle(t *testing.T) {
	t.Run("new, load, and resume advertise modes", func(t *testing.T) {
		h := newACPHarness(t, &fakeSession{id: "sess-test"})
		initialize(t, h)
		cwd, _ := json.Marshal(h.cwd)
		if err := h.send("session/new", 2, fmt.Sprintf(`{"cwd":%s,"mcpServers":[]}`, cwd)); err != nil {
			t.Fatal(err)
		}
		created := h.recv(t)
		var newResult SessionNewResult
		if err := json.Unmarshal(created.Result, &newResult); err != nil {
			t.Fatalf("session/new result: %v", err)
		}
		assertModes(t, newResult.Modes, SessionModeBuild)

		if err := h.send("session/load", 3, loadParams(t, h, newResult.SessionID)); err != nil {
			t.Fatal(err)
		}
		loaded := h.recv(t)
		var loadResult SessionLoadResult
		if err := json.Unmarshal(loaded.Result, &loadResult); err != nil {
			t.Fatalf("session/load result: %v", err)
		}
		assertModes(t, loadResult.Modes, SessionModeBuild)

		if err := h.send("session/resume", 4, loadParams(t, h, newResult.SessionID)); err != nil {
			t.Fatal(err)
		}
		resumed := h.recv(t)
		var resumeResult SessionResumeResult
		if err := json.Unmarshal(resumed.Result, &resumeResult); err != nil {
			t.Fatalf("session/resume result: %v", err)
		}
		assertModes(t, resumeResult.Modes, SessionModeBuild)
	})

	t.Run("load after set_mode reports the switched mode", func(t *testing.T) {
		sess := &fakeSession{id: "sess-test"}
		h := newACPHarness(t, sess)
		initialize(t, h)
		sid := newSession(t, h)
		if err := h.send("session/set_mode", 3, fmt.Sprintf(`{"sessionId":%q,"modeId":"plan"}`, sid)); err != nil {
			t.Fatal(err)
		}
		h.recv(t) // current_mode_update
		h.recv(t) // config_option_update
		if ack := h.recv(t); ack.Error != nil {
			t.Fatalf("set_mode error: %+v", ack.Error)
		}

		if err := h.send("session/load", 4, loadParams(t, h, sid)); err != nil {
			t.Fatal(err)
		}
		loaded := h.recv(t)
		var loadResult SessionLoadResult
		if err := json.Unmarshal(loaded.Result, &loadResult); err != nil {
			t.Fatalf("session/load result: %v", err)
		}
		assertModes(t, loadResult.Modes, SessionModePlan)
	})
}

// TestServer_sessionOptions pins session/options
// (sessionCapabilities.options): the pre-session preview returns the
// same configOptions and modes session/new would advertise, a live
// sessionId answers from the session's current state without a factory
// build, an unknown persisted id is resource-not-found, and
// additionalDirectories are refused rather than silently ignored.
func TestServer_sessionOptions(t *testing.T) {
	optionsParams := func(h *acpHarness, sessionId string) string {
		cwd, _ := json.Marshal(h.cwd)
		if sessionId == "" {
			return fmt.Sprintf(`{"cwd":%s}`, cwd)
		}
		return fmt.Sprintf(`{"cwd":%s,"sessionId":%q}`, cwd, sessionId)
	}

	t.Run("initialize advertises the options capability", func(t *testing.T) {
		h := newACPHarness(t, nil)
		if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{}}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if !strings.Contains(string(msg.Result), `"options":{}`) {
			t.Fatalf("initialize result lacks sessionCapabilities.options: %s", msg.Result)
		}
	})

	t.Run("fresh preview equals what session/new advertises", func(t *testing.T) {
		sess := &fakeSession{id: "sess-test"}
		h := newACPHarness(t, sess)
		initialize(t, h)
		sid := newSession(t, h)
		if sid != "sess-test" {
			t.Fatalf("session id = %q", sid)
		}

		if err := h.send("session/options", 3, optionsParams(h, "")); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/options error: %+v", msg.Error)
		}
		var preview SessionOptionsResult
		if err := json.Unmarshal(msg.Result, &preview); err != nil {
			t.Fatalf("session/options result: %v", err)
		}
		assertModes(t, preview.Modes, SessionModeBuild)
		assertModeConfigOption(t, preview.ConfigOptions, SessionModeBuild)
	})

	t.Run("live session answers without a factory build", func(t *testing.T) {
		sess := &fakeSession{id: "sess-test"}
		h := newACPHarness(t, sess)
		initialize(t, h)
		sid := newSession(t, h)
		before := len(h.resumes())

		if err := h.send("session/options", 3, optionsParams(h, sid)); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/options error: %+v", msg.Error)
		}
		var preview SessionOptionsResult
		if err := json.Unmarshal(msg.Result, &preview); err != nil {
			t.Fatalf("session/options result: %v", err)
		}
		assertModes(t, preview.Modes, SessionModeBuild)
		if after := len(h.resumes()); after != before {
			t.Fatalf("session/options built a session for a live id: %d -> %d factory calls", before, after)
		}
	})

	t.Run("unknown persisted id is resource-not-found", func(t *testing.T) {
		h := newACPHarnessFactory(t, func(resumeID string) (Session, error) {
			return nil, fmt.Errorf("%w: session %s is not in the store", ErrNoSession, resumeID)
		})
		initialize(t, h)
		if err := h.send("session/options", 3, optionsParams(h, "sess-foreign")); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != codeResourceNotFound {
			t.Fatalf("session/options on unknown id = %+v, want code %d", msg, codeResourceNotFound)
		}
		if strings.Contains(msg.Error.Message, "store") {
			t.Fatalf("error message leaks factory text: %q", msg.Error.Message)
		}
	})

	t.Run("additionalDirectories are refused, not ignored", func(t *testing.T) {
		h := newACPHarness(t, nil)
		initialize(t, h)
		cwd, _ := json.Marshal(h.cwd)
		if err := h.send("session/options", 3, fmt.Sprintf(`{"cwd":%s,"additionalDirectories":["/tmp"]}`, cwd)); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("session/options with additionalDirectories = %+v, want invalid params", msg)
		}
	})
}

// TestServer_unknownSessionIsResourceNotFound pins the error-code fix:
// every method that addresses a live session id answers the spec's
// resource-not-found code (-32002) for an id this server never created,
// with a clean message — never the wrapped store or factory text.
func TestServer_unknownSessionIsResourceNotFound(t *testing.T) {
	cases := []struct {
		method string
		params string
	}{
		{"session/prompt", `{"sessionId":"sess-ghost","prompt":[{"type":"text","text":"hi"}]}`},
		{"session/set_mode", `{"sessionId":"sess-ghost","modeId":"plan"}`},
		{"session/set_agent", `{"sessionId":"sess-ghost","agent":"build"}`},
		{"session/set_config_option", `{"sessionId":"sess-ghost","configId":"mode","value":"plan"}`},
		{"session/close", `{"sessionId":"sess-ghost"}`},
		{"session/compact", `{"sessionId":"sess-ghost"}`},
		{"session/steer", `{"sessionId":"sess-ghost","text":"turn left"}`},
		{"session/followup", `{"sessionId":"sess-ghost","text":"then right"}`},
		{"session/unqueue", `{"sessionId":"sess-ghost","queuedId":"q1"}`},
	}
	for _, tc := range cases {
		t.Run(tc.method, func(t *testing.T) {
			h := newACPHarness(t, nil)
			initialize(t, h)
			if err := h.send(tc.method, 9, tc.params); err != nil {
				t.Fatal(err)
			}
			msg := h.recv(t)
			if msg.Error == nil || msg.Error.Code != codeResourceNotFound {
				t.Fatalf("%s on unknown session = %+v, want code %d", tc.method, msg, codeResourceNotFound)
			}
			for _, leak := range []string{"sql:", "sess-ghost is not"} {
				if strings.Contains(msg.Error.Message, leak) {
					t.Fatalf("%s error message leaks internals: %q", tc.method, msg.Error.Message)
				}
			}
		})
	}
}

// TestServer_loadResumeUnknownSessionIsResourceNotFound pins the
// build-failure classification: session/load and session/resume naming
// an id the store never issued answer resource-not-found with a clean
// message, while a non-sentinel build failure keeps the invalid-params
// answer it always had.
func TestServer_loadResumeUnknownSessionIsResourceNotFound(t *testing.T) {
	t.Run("sentinel-wrapped factory failure", func(t *testing.T) {
		h := newACPHarnessFactory(t, func(resumeID string) (Session, error) {
			return nil, fmt.Errorf("%w: raw store detail that must not leak", ErrNoSession)
		})
		initialize(t, h)
		for _, method := range []string{"session/load", "session/resume"} {
			if err := h.send(method, 3, loadParams(t, h, "sess-foreign")); err != nil {
				t.Fatal(err)
			}
			msg := h.recv(t)
			if msg.Error == nil || msg.Error.Code != codeResourceNotFound {
				t.Fatalf("%s = %+v, want code %d", method, msg, codeResourceNotFound)
			}
			if strings.Contains(msg.Error.Message, "raw store detail") {
				t.Fatalf("%s leaked factory text: %q", method, msg.Error.Message)
			}
		}
	})

	t.Run("other build failures stay invalid params", func(t *testing.T) {
		h := newACPHarnessFactory(t, func(resumeID string) (Session, error) {
			return nil, fmt.Errorf("session factory exploded")
		})
		initialize(t, h)
		if err := h.send("session/load", 3, loadParams(t, h, "sess-any")); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("session/load = %+v, want invalid params", msg)
		}
	})
}

// TestServer_replayToolCallStatuses pins the replay status projection:
// the initial replayed tool_call carries the status its persisted
// result settled on (completed, failed, cancelled), and a call with no
// result row — interrupted before it settled — replays as in_progress
// instead of hard-coded completed.
func TestServer_replayToolCallStatuses(t *testing.T) {
	sess := &fakeSession{
		id: "sess-replay",
		history: []types.Message{
			{Role: "user", Content: "run things"},
			{Role: "assistant", ToolCalls: []types.ToolCall{
				{ID: "call-ok", Type: "function", Function: types.ToolCallFn{Name: "read", Arguments: `{}`}},
				{ID: "call-err", Type: "function", Function: types.ToolCallFn{Name: "bash", Arguments: `{}`}},
				{ID: "call-cancel", Type: "function", Function: types.ToolCallFn{Name: "edit", Arguments: `{}`}},
				{ID: "call-none", Type: "function", Function: types.ToolCallFn{Name: "grep", Arguments: `{}`}},
			}},
			{Role: "tool", ToolCallID: "call-ok", Content: "file text", Outcome: types.ToolOutcomeOK},
			{Role: "tool", ToolCallID: "call-err", Content: "boom", Outcome: types.ToolOutcomeError},
			{Role: "tool", ToolCallID: "call-cancel", Content: "never ran", Outcome: types.ToolOutcomeCancelled},
		},
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	if err := h.send("session/load", 3, loadParams(t, h, "sess-replay")); err != nil {
		t.Fatal(err)
	}

	calls := map[string]ToolCallUpdate{}
	updates := map[string]ToolCallUpdate{}
	for {
		msg := h.recv(t)
		if msg.Method != "session/update" {
			if msg.Error != nil {
				t.Fatalf("session/load error: %+v", msg.Error)
			}
			break
		}
		var kind struct {
			Update struct {
				SessionUpdate string `json:"sessionUpdate"`
			} `json:"update"`
		}
		if err := json.Unmarshal(msg.Params, &kind); err != nil {
			t.Fatalf("update params: %v", err)
		}
		if kind.Update.SessionUpdate != UpdateToolCall && kind.Update.SessionUpdate != UpdateToolCallUpdate {
			continue
		}
		var envelope struct {
			Update ToolCallUpdate `json:"update"`
		}
		if err := json.Unmarshal(msg.Params, &envelope); err != nil {
			t.Fatalf("update params: %v", err)
		}
		switch envelope.Update.SessionUpdate {
		case UpdateToolCall:
			calls[envelope.Update.ToolCallID] = envelope.Update
		case UpdateToolCallUpdate:
			updates[envelope.Update.ToolCallID] = envelope.Update
		}
	}

	want := map[string]string{
		"call-ok":     StatusCompleted,
		"call-err":    StatusFailed,
		"call-cancel": StatusCancelled,
		"call-none":   StatusInProgress,
	}
	for id, status := range want {
		call, ok := calls[id]
		if !ok {
			t.Fatalf("no replayed tool_call for %s", id)
		}
		if call.Status != status {
			t.Errorf("tool_call %s status = %q, want %q", id, call.Status, status)
		}
	}
	// Only calls with a persisted result row get the follow-up update.
	for _, id := range []string{"call-ok", "call-err", "call-cancel"} {
		if _, ok := updates[id]; !ok {
			t.Errorf("no tool_call_update replayed for %s", id)
		}
	}
	if _, ok := updates["call-none"]; ok {
		t.Errorf("call-none has no result row but replayed a tool_call_update")
	}
}

// TestServer_sessionNewAdditionalDirectories pins the
// additionalDirectories intake (sessionCapabilities.additionalDirectories):
// absolute paths are canonicalized and de-duplicated into BuildOptions,
// and every relative or empty entry is invalid params (the spec's rule,
// same as cwd).
func TestServer_sessionNewAdditionalDirectories(t *testing.T) {
	t.Run("absolute accepted, canonicalized, deduplicated", func(t *testing.T) {
		dir := t.TempDir()
		abs, err := filepath.Abs(dir)
		if err != nil {
			t.Fatal(err)
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			abs = real
		}
		want := filepath.Clean(abs)

		h := newACPHarness(t, nil)
		var got BuildOptions
		h.server.newSession = func(build BuildOptions) (Session, error) {
			got = build
			return &fakeSession{id: "sess-ad"}, nil
		}
		initialize(t, h)
		cwd, _ := json.Marshal(h.cwd)
		d, _ := json.Marshal(dir)
		// The same directory twice: canonicalized output keeps one entry.
		params := fmt.Sprintf(`{"cwd":%s,"mcpServers":[],"additionalDirectories":[%s,%s]}`, cwd, string(d), string(d))
		if err := h.send("session/new", 2, params); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/new with additionalDirectories failed: %+v", msg.Error)
		}
		if len(got.AdditionalDirectories) != 1 || got.AdditionalDirectories[0] != want {
			t.Fatalf("BuildOptions.AdditionalDirectories = %v, want [%s]", got.AdditionalDirectories, want)
		}
	})

	for _, tc := range []struct {
		name string
		dir  string
	}{
		{"relative rejected", "relative/path"},
		{"empty rejected", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newACPHarness(t, nil)
			initialize(t, h)
			cwd, _ := json.Marshal(h.cwd)
			params := fmt.Sprintf(`{"cwd":%s,"mcpServers":[],"additionalDirectories":[%q]}`, cwd, tc.dir)
			if err := h.send("session/new", 2, params); err != nil {
				t.Fatal(err)
			}
			msg := h.recv(t)
			if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
				t.Fatalf("expected invalid params for %q, got %+v", tc.dir, msg)
			}
		})
	}
}

// TestServer_confinedWorkspaceGatesAdditionalDirectories pins the review
// round 1 fix: a server started with a workspace root (--workspace) cannot
// honor client-declared additionalDirectories — the path validator would
// deny the declared roots — so the capability stays unadvertised and the
// parameter is rejected outright instead of being accepted as a no-op.
func TestServer_confinedWorkspaceGatesAdditionalDirectories(t *testing.T) {
	h := newACPHarness(t, nil)
	h.server.WorkspaceConfined = true
	h.server.newSession = func(build BuildOptions) (Session, error) {
		t.Errorf("confined server built a session despite rejected additionalDirectories: %+v", build)
		return &fakeSession{id: "sess-x"}, nil
	}
	if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{},"clientInfo":{"name":"test-client","version":"1"}}`); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("initialize failed: %+v", msg.Error)
	}
	if raw := string(msg.Result); strings.Contains(raw, `"additionalDirectories"`) {
		t.Errorf("confined server advertised additionalDirectories: %s", raw)
	}

	cwd, _ := json.Marshal(h.cwd)
	params := fmt.Sprintf(`{"cwd":%s,"mcpServers":[],"additionalDirectories":["/tmp"]}`, cwd)
	if err := h.send("session/new", 2, params); err != nil {
		t.Fatal(err)
	}
	msg = h.recv(t)
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("confined session/new with additionalDirectories = %+v, want invalid params", msg)
	}
}

// TestServer_systemPrompt pins the systemPrompt intake
// (sessionCapabilities.systemPrompt): append mode folds text blocks
// into BuildOptions, a live session/resume re-applies the fragment via
// SetClientSystemPrompt, and every other mode, non-text block, or empty
// content is invalid params — the capability is honest about what yaah
// implements.
func TestServer_systemPrompt(t *testing.T) {
	t.Run("append mode text blocks reach BuildOptions joined", func(t *testing.T) {
		h := newACPHarness(t, nil)
		var got BuildOptions
		h.server.newSession = func(build BuildOptions) (Session, error) {
			got = build
			return &fakeSession{id: "sess-sp"}, nil
		}
		initialize(t, h)
		cwd, _ := json.Marshal(h.cwd)
		params := fmt.Sprintf(`{"cwd":%s,"mcpServers":[],"systemPrompt":{"mode":"append","content":[{"type":"text","text":"Always run gofmt."},{"type":"text","text":"Be terse."}]}}`, cwd)
		if err := h.send("session/new", 2, params); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/new with systemPrompt failed: %+v", msg.Error)
		}
		if got.SystemPrompt != "Always run gofmt.\n\nBe terse." {
			t.Fatalf("BuildOptions.SystemPrompt = %q, want the two text blocks joined", got.SystemPrompt)
		}
	})

	for _, tc := range []struct {
		name   string
		prompt string
	}{
		{"replace mode rejected", `{"mode":"replace","content":[{"type":"text","text":"x"}]}`},
		{"missing mode rejected", `{"content":[{"type":"text","text":"x"}]}`},
		{"non-text block rejected", `{"mode":"append","content":[{"type":"image","url":"file:///x.png"}]}`},
		{"empty content rejected", `{"mode":"append","content":[]}`},
		{"whitespace-only content rejected", `{"mode":"append","content":[{"type":"text","text":"  "}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newACPHarness(t, nil)
			initialize(t, h)
			cwd, _ := json.Marshal(h.cwd)
			params := fmt.Sprintf(`{"cwd":%s,"mcpServers":[],"systemPrompt":%s}`, cwd, tc.prompt)
			if err := h.send("session/new", 2, params); err != nil {
				t.Fatal(err)
			}
			msg := h.recv(t)
			if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
				t.Fatalf("expected invalid params for %s, got %+v", tc.prompt, msg)
			}
		})
	}

	t.Run("live session/resume applies the fragment to the session", func(t *testing.T) {
		sess := &fakeSession{id: "sess-sp-live"}
		h := newACPHarness(t, sess)
		initialize(t, h)
		sid := newSession(t, h)
		cwd, _ := json.Marshal(h.cwd)
		body := fmt.Sprintf(`{"sessionId":%q,"cwd":%s,"mcpServers":[],"systemPrompt":{"mode":"append","content":[{"type":"text","text":"Prefer short answers."}]}}`, sid, cwd)
		if err := h.send("session/resume", 3, body); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/resume with systemPrompt failed: %+v", msg.Error)
		}
		sess.mu.Lock()
		got := sess.clientSystemPrompt
		sess.mu.Unlock()
		if got != "Prefer short answers." {
			t.Fatalf("session received clientSystemPrompt %q, want the fragment", got)
		}
	})
}

// TestServer_httpMCPServerRef pins the mcpCapabilities.http intake: an
// HTTP MCP server ref is accepted with its URL and headers, and a ref
// without a valid http/https URL (or naming an unadvertised transport)
// is invalid params.
func TestServer_httpMCPServerRef(t *testing.T) {
	t.Run("http ref accepted with url and headers", func(t *testing.T) {
		h := newACPHarness(t, nil)
		var got BuildOptions
		h.server.newSession = func(build BuildOptions) (Session, error) {
			got = build
			return &fakeSession{id: "sess-http"}, nil
		}
		initialize(t, h)
		cwd, _ := json.Marshal(h.cwd)
		params := fmt.Sprintf(`{"cwd":%s,"mcpServers":[{"type":"http","name":"docs","url":"https://mcp.example.com/sse","headers":[{"name":"Authorization","value":"Bearer x"}]}]}`, cwd)
		if err := h.send("session/new", 2, params); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/new with http MCP ref failed: %+v", msg.Error)
		}
		if len(got.MCPServers) != 1 {
			t.Fatalf("BuildOptions.MCPServers = %+v, want one ref", got.MCPServers)
		}
		ref := got.MCPServers[0]
		if ref.Type != "http" || ref.URL != "https://mcp.example.com/sse" || len(ref.Headers) != 1 || ref.Headers[0].Name != "Authorization" {
			t.Fatalf("http ref = %+v", ref)
		}
	})

	for _, tc := range []struct {
		name string
		ref  string
	}{
		{"missing url rejected", `{"type":"http","name":"docs"}`},
		{"non-http scheme rejected", `{"type":"http","name":"docs","url":"ftp://mcp.example.com"}`},
		{"relative url rejected", `{"type":"http","name":"docs","url":"/mcp"}`},
		{"unadvertised sse transport rejected", `{"type":"sse","name":"docs","url":"https://mcp.example.com"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newACPHarness(t, nil)
			initialize(t, h)
			cwd, _ := json.Marshal(h.cwd)
			params := fmt.Sprintf(`{"cwd":%s,"mcpServers":[%s]}`, cwd, tc.ref)
			if err := h.send("session/new", 2, params); err != nil {
				t.Fatal(err)
			}
			msg := h.recv(t)
			if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
				t.Fatalf("expected invalid params for %s, got %+v", tc.ref, msg)
			}
		})
	}
}

// TestServer_sessionSetTitle pins session/set_title
// (sessionCapabilities.title): wired-means-advertised, the stored (and
// possibly normalized) title is echoed, an id the store never issued is
// the spec's resource-not-found code, and a store failure is internal.
func TestServer_sessionSetTitle(t *testing.T) {
	t.Run("stores the title and echoes what the server kept", func(t *testing.T) {
		h := newACPHarness(t, nil)
		h.server.SetTitle = func(id, title string) (string, error) {
			return strings.Join(strings.Fields(title), " "), nil
		}
		initialize(t, h)
		sid := newSession(t, h)
		if err := h.send("session/set_title", 3, fmt.Sprintf(`{"sessionId":%q,"title":"  My   neat   title "}`, sid)); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/set_title failed: %+v", msg.Error)
		}
		var res SessionSetTitleResult
		if err := json.Unmarshal(msg.Result, &res); err != nil {
			t.Fatal(err)
		}
		if res.Title != "My neat title" {
			t.Fatalf("set_title result = %q, want the normalized title", res.Title)
		}
	})

	t.Run("unknown session is resource-not-found", func(t *testing.T) {
		h := newACPHarness(t, nil)
		h.server.SetTitle = func(id, title string) (string, error) {
			return "", fmt.Errorf("%w: no persisted conversation %s", ErrNoSession, id)
		}
		initialize(t, h)
		if err := h.send("session/set_title", 2, `{"sessionId":"sess-ghost","title":"x"}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != codeResourceNotFound {
			t.Fatalf("expected resource-not-found for unknown session, got %+v", msg)
		}
	})

	t.Run("store failure is internal", func(t *testing.T) {
		h := newACPHarness(t, nil)
		h.server.SetTitle = func(id, title string) (string, error) {
			return "", fmt.Errorf("disk on fire")
		}
		initialize(t, h)
		if err := h.send("session/set_title", 2, `{"sessionId":"sess-x","title":"x"}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInternal {
			t.Fatalf("expected internal error for store failure, got %+v", msg)
		}
	})

	t.Run("unwired is method-not-found and unadvertised", func(t *testing.T) {
		h := newACPHarness(t, nil)
		if err := h.send("initialize", 1, `{"protocolVersion":1}`); err != nil {
			t.Fatal(err)
		}
		var init InitializeResult
		if err := json.Unmarshal(h.recv(t).Result, &init); err != nil {
			t.Fatal(err)
		}
		if init.AgentCapabilities.Session != nil && init.AgentCapabilities.Session.Title != nil {
			t.Fatalf("title advertised without a SetTitle callback: %+v", init.AgentCapabilities.Session)
		}
		if err := h.send("session/set_title", 2, `{"sessionId":"sess-x","title":"x"}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeMethodNotFound {
			t.Fatalf("expected method-not-found for unwired set_title, got %+v", msg)
		}
	})

	t.Run("missing sessionId is invalid params", func(t *testing.T) {
		h := newACPHarness(t, nil)
		h.server.SetTitle = func(id, title string) (string, error) { return title, nil }
		initialize(t, h)
		if err := h.send("session/set_title", 2, `{"title":"x"}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("expected invalid params for missing sessionId, got %+v", msg)
		}
	})
}
