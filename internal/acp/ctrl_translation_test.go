package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/goatherdai/yaah/internal/mcp"
	"github.com/goatherdai/yaah/internal/todo"
)

// TestCtrlUsageSplitUpdate pins the UsageInfo translation (ACP-17): the
// agent/sub-agent split rides usage_update._meta, and used/size restate the
// last occupancy ContextInfo recorded instead of collapsing to zero. An
// entirely zero split emits nothing.
func TestCtrlUsageSplitUpdate(t *testing.T) {
	s := NewServer(nil, "test", nil, nil)
	st := &sessionState{id: "s"}
	got := &[]capturedUpdate{}
	ch := make(chan control.Msg, 4)
	send := capturedSender(got)

	forwardOne(&control.ContextInfo{Window: 1000, LastPromptTokensInclusive: 300}, st, send, s, ch)
	forwardOne(&control.UsageInfo{
		Agent: control.Usage{
			PromptTokens:          200,
			PromptTokensInclusive: 300,
			TotalTokens:           250,
			CachedTokens:          100,
		},
		Sub: control.Usage{CompletionTokens: 50, TotalTokens: 60},
	}, st, send, s, ch)

	if len(*got) != 2 {
		t.Fatalf("updates = %d, want 2 (occupancy, split)", len(*got))
	}
	occ := (*got)[0].update.(UsageUpdate)
	if occ.Used != 300 || occ.Size != 1000 || occ.Meta != nil {
		t.Fatalf("occupancy update = %+v", occ)
	}
	split := (*got)[1].update.(UsageUpdate)
	if split.Used != 300 || split.Size != 1000 {
		t.Fatalf("split update occupancy = %d/%d, want the recorded 300/1000", split.Used, split.Size)
	}
	var meta map[string]map[string]int
	if err := json.Unmarshal(split.Meta, &meta); err != nil {
		t.Fatalf("split _meta: %v (%s)", err, split.Meta)
	}
	if meta["agent"]["promptTokens"] != 200 || meta["agent"]["promptTokensInclusive"] != 300 ||
		meta["agent"]["totalTokens"] != 250 || meta["agent"]["cachedPromptTokens"] != 100 {
		t.Errorf("agent split = %v", meta["agent"])
	}
	if meta["sub"]["completionTokens"] != 50 || meta["sub"]["totalTokens"] != 60 {
		t.Errorf("sub split = %v", meta["sub"])
	}
	if _, ok := meta["agent"]["completionTokens"]; ok {
		t.Errorf("agent split carries a zero completionTokens: %v", meta["agent"])
	}

	// An entirely zero split carries nothing new and must be skipped.
	forwardOne(&control.UsageInfo{}, st, send, s, ch)
	if len(*got) != 2 {
		t.Fatalf("updates after zero split = %d, want still 2", len(*got))
	}

	// Before any ContextInfo (a fresh session's SetCtrlCh publish), the
	// split still goes out with honest zero occupancy.
	fresh := &sessionState{id: "s2"}
	got2 := &[]capturedUpdate{}
	forwardOne(&control.UsageInfo{Sub: control.Usage{TotalTokens: 10}}, fresh, capturedSender(got2), s, ch)
	if len(*got2) != 1 {
		t.Fatalf("updates = %d, want 1", len(*got2))
	}
	if up := (*got2)[0].update.(UsageUpdate); up.Used != 0 || up.Size != 0 {
		t.Fatalf("fresh-session split update = %+v, want zero occupancy", up)
	}
}

// TestCtrlWorkflowTranslation pins the ACP-18 control translations: live
// progress rides the yaah/workflow_progress extension notification, and the
// run report and spec listing render as readable message chunks.
func TestCtrlWorkflowTranslation(t *testing.T) {
	var out bytes.Buffer
	s := &Server{conn: &connection{
		w:    &out,
		logf: func(string, ...any) {},
	}}
	st := &sessionState{id: "s"}
	got := &[]capturedUpdate{}
	ch := make(chan control.Msg, 4)
	send := capturedSender(got)

	forwardOne(&control.WorkflowProgress{
		NodePath: "build", State: "running", Attempt: 2,
	}, st, send, s, ch)
	var note jsonrpc.Message
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &note); err != nil {
		t.Fatalf("decode notification: %v (%q)", err, out.String())
	}
	if note.Method != MethodWorkflowProgress || len(note.ID) != 0 {
		t.Fatalf("notification = %+v, want an id-less %s", note, MethodWorkflowProgress)
	}
	var params WorkflowProgressNotification
	if err := json.Unmarshal(note.Params, &params); err != nil {
		t.Fatalf("decode params: %v", err)
	}
	if params.SessionID != "s" || params.NodePath != "build" || params.State != "running" || params.Attempt != 2 {
		t.Fatalf("params = %+v", params)
	}
	if strings.Contains(string(note.Params), "runStatus") {
		t.Fatalf("params carry an empty runStatus: %s", note.Params)
	}

	forwardOne(&control.WorkflowRunReport{Path: "w.yaml", OK: true, Report: "the report"}, st, send, s, ch)
	forwardOne(&control.WorkflowRunReport{Path: "bad.yaml", OK: false}, st, send, s, ch)
	forwardOne(&control.WorkflowList{Specs: []control.WorkflowListEntry{
		{Name: "ci", Path: "/p/ci.yaml"},
		{Name: "release", Path: "/p/release.yaml"},
	}}, st, send, s, ch)
	forwardOne(&control.WorkflowList{}, st, send, s, ch)

	if len(*got) != 4 {
		t.Fatalf("updates = %d, want 4 (ok report, failed report, list, empty list)", len(*got))
	}
	ok := (*got)[0].update.(ChunkUpdate)
	if ok.Content.Text != "workflow w.yaml: ok\n\nthe report" {
		t.Fatalf("ok report chunk = %q", ok.Content.Text)
	}
	failed := (*got)[1].update.(ChunkUpdate)
	if failed.Content.Text != "workflow bad.yaml: failed" {
		t.Fatalf("failed report chunk = %q", failed.Content.Text)
	}
	list := (*got)[2].update.(ChunkUpdate)
	if list.Content.Text != "ci  /p/ci.yaml\nrelease  /p/release.yaml" {
		t.Fatalf("list chunk = %q", list.Content.Text)
	}
	empty := (*got)[3].update.(ChunkUpdate)
	if empty.Content.Text != "no workflow specs found" {
		t.Fatalf("empty list chunk = %q", empty.Content.Text)
	}
}

// TestCtrlContinueFallback pins the documented fallback (ACP-19): without
// elicitation the notice chunk is the only surface, and AutoContinue decides.
func TestCtrlContinueFallback(t *testing.T) {
	s := NewServer(nil, "test", nil, nil)
	st := &sessionState{id: "s"}
	got := &[]capturedUpdate{}
	ch := make(chan control.Msg, 4)

	decision := make(chan bool, 1)
	forwardOne(&control.Continue{MaxIter: 8, AnswerCh: decision}, st, capturedSender(got), s, ch)
	if len(*got) != 1 {
		t.Fatalf("updates = %d, want 1 notice chunk", len(*got))
	}
	if c := (*got)[0].update.(ChunkUpdate); c.Content.Text != "Max iterations (8) reached — continuing." {
		t.Fatalf("notice = %q", c.Content.Text)
	}
	select {
	case v := <-decision:
		if !v {
			t.Fatal("AutoContinue must answer true")
		}
	default:
		t.Fatal("AutoContinue did not answer")
	}

	s.AutoContinue = false
	decision2 := make(chan bool, 1)
	forwardOne(&control.Continue{MaxIter: 8, AnswerCh: decision2}, st, capturedSender(got), s, ch)
	select {
	case <-decision2:
		t.Fatal("AutoContinue disabled must not answer")
	default:
	}
}

// continueSession wires a fake session whose prompt raises the max-iteration
// ask on the control channel and records the decision the surface delivered.
func continueSession(decision *bool, timedOut *bool) *fakeSession {
	sess := &fakeSession{id: "sess-continue"}
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		sess.mu.Lock()
		ctrl := sess.ctrl
		sess.mu.Unlock()
		decisionCh := make(chan bool, 1)
		done := make(chan struct{})
		ctrl <- &control.Continue{MaxIter: 8, AnswerCh: decisionCh, Done: done}
		select {
		case v := <-decisionCh:
			close(done)
			*decision = v
		case <-time.After(3 * time.Second):
			*timedOut = true
		}
		return "done", false, nil
	}
	sess.mu.Unlock()
	return sess
}

// TestCtrlContinueElicitation drives the elicitation path (ACP-19) through a
// live harness: a client that advertises elicitation.form is asked, and the
// dialog's answer — not AutoContinue — decides.
func TestCtrlContinueElicitation(t *testing.T) {
	t.Run("accept continues", func(t *testing.T) {
		var decision, timedOut bool
		h := newACPHarness(t, continueSession(&decision, &timedOut))
		sid := handshakeForm(t, h)
		if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"go"}]}`, sid)); err != nil {
			t.Fatal(err)
		}
		msg := h.recvRequest(t, "elicitation/create")
		var params ElicitationParams
		if err := json.Unmarshal(msg.Params, &params); err != nil {
			t.Fatalf("decode params: %v", err)
		}
		if !strings.Contains(params.Message, "iteration limit (8)") {
			t.Fatalf("message = %q, want the iteration-limit wording", params.Message)
		}
		if err := h.reply(msg.ID, ElicitationResult{Action: ElicitationAccept, Content: json.RawMessage(`{"answer":"Continue"}`)}); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 8; i++ {
			if m := h.recv(t); m.Method == "" && m.ID != nil {
				break
			}
		}
		if timedOut {
			t.Fatal("prompt timed out waiting for the decision")
		}
		if !decision {
			t.Fatal("an accepted Continue must answer true")
		}
	})

	t.Run("decline stops", func(t *testing.T) {
		var decision, timedOut bool
		h := newACPHarness(t, continueSession(&decision, &timedOut))
		sid := handshakeForm(t, h)
		if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"go"}]}`, sid)); err != nil {
			t.Fatal(err)
		}
		msg := h.recvRequest(t, "elicitation/create")
		if err := h.reply(msg.ID, ElicitationResult{Action: ElicitationDecline}); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 8; i++ {
			if m := h.recv(t); m.Method == "" && m.ID != nil {
				break
			}
		}
		if timedOut {
			t.Fatal("prompt timed out waiting for the decision")
		}
		if decision {
			t.Fatal("a declined dialog must answer stop")
		}
	})

	t.Run("no elicitation falls back to auto-continue", func(t *testing.T) {
		var decision, timedOut bool
		h := newACPHarness(t, continueSession(&decision, &timedOut))
		initialize(t, h)
		sid := newSession(t, h)
		if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"go"}]}`, sid)); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 8; i++ {
			if m := h.recv(t); m.Method == "" && m.ID != nil {
				break
			}
		}
		if timedOut {
			t.Fatal("prompt timed out waiting for the decision")
		}
		if !decision {
			t.Fatal("without elicitation the fallback must auto-continue")
		}
	})
}

// mcpFakeSession extends the fake with the optional MCPInfos seam.
type mcpFakeSession struct {
	*fakeSession
	infos []mcp.ServerInfo
}

func (f *mcpFakeSession) MCPInfos() []mcp.ServerInfo { return f.infos }

// TestSessionMCPStatus pins the session/mcp extension (ACP-20): the session's
// configured servers, the unknown-session error, and the unsupported-session
// refusal.
func TestSessionMCPStatus(t *testing.T) {
	t.Run("lists the session's servers", func(t *testing.T) {
		inner := &fakeSession{id: "sess-mcp"}
		sess := &mcpFakeSession{fakeSession: inner, infos: []mcp.ServerInfo{
			{Name: "fetch", Transport: "http", URL: "http://127.0.0.1:7333", Connected: true, ToolCount: 2},
			{Name: "broken", Transport: "stdio", Command: "npx broken", Error: "init failed"},
		}}
		h := newACPHarness(t, sess)
		initialize(t, h)
		sid := newSession(t, h)
		if err := h.send("session/mcp", 5, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/mcp failed: %+v", msg.Error)
		}
		var result MCPStatusResult
		if err := json.Unmarshal(msg.Result, &result); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if len(result.Servers) != 2 {
			t.Fatalf("servers = %+v, want 2", result.Servers)
		}
		fetch := result.Servers[0]
		if fetch.Name != "fetch" || !fetch.Connected || fetch.ToolCount != 2 || fetch.Transport != "http" {
			t.Fatalf("fetch row = %+v", fetch)
		}
		broken := result.Servers[1]
		if broken.Connected || broken.Error != "init failed" || broken.Command != "npx broken" {
			t.Fatalf("broken row = %+v", broken)
		}
	})

	t.Run("unknown session", func(t *testing.T) {
		h := newACPHarness(t, &fakeSession{id: "sess-mcp"})
		initialize(t, h)
		if err := h.send("session/mcp", 5, `{"sessionId":"nope"}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != codeResourceNotFound {
			t.Fatalf("response = %+v, want %d", msg, codeResourceNotFound)
		}
	})

	t.Run("session without the seam", func(t *testing.T) {
		h := newACPHarness(t, &fakeSession{id: "sess-mcp"})
		initialize(t, h)
		sid := newSession(t, h)
		if err := h.send("session/mcp", 5, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeMethodNotFound {
			t.Fatalf("response = %+v, want %d", msg, jsonrpc.CodeMethodNotFound)
		}
	})
}

// TestCtrlContinueNotice pins the RFD notice path: a client advertising
// session.notices gets the max-iterations marker as a live notice; the
// fallback chunk covers everyone else.
func TestCtrlContinueNotice(t *testing.T) {
	s := NewServer(nil, "test", nil, nil)
	s.clientCaps = &ClientCaps{Session: &ClientSessionCaps{Notices: true}}
	st := &sessionState{id: "s"}
	got := &[]capturedUpdate{}
	ch := make(chan control.Msg, 4)

	decision := make(chan bool, 1)
	forwardOne(&control.Continue{MaxIter: 8, AnswerCh: decision}, st, capturedSender(got), s, ch)
	if len(*got) != 1 {
		t.Fatalf("updates = %d, want 1 notice", len(*got))
	}
	n := (*got)[0].update.(NoticeUpdate)
	if n.SessionUpdate != UpdateNotice || n.Severity != NoticeWarning || n.Title != "Max iterations (8) reached" {
		t.Fatalf("notice = %+v", n)
	}
	if n.Description != "Continuing automatically." {
		t.Errorf("description = %q", n.Description)
	}

	// Without the capability the documented chunk fallback holds.
	s.clientCaps = nil
	got2 := &[]capturedUpdate{}
	decision2 := make(chan bool, 1)
	forwardOne(&control.Continue{MaxIter: 8, AnswerCh: decision2}, st, capturedSender(got2), s, ch)
	if len(*got2) != 1 {
		t.Fatalf("updates = %d, want 1 chunk", len(*got2))
	}
	if c := (*got2)[0].update.(ChunkUpdate); c.Content.Text != "Max iterations (8) reached — continuing." {
		t.Fatalf("chunk = %q", c.Content.Text)
	}
}

// TestCtrlTodosPlanUpdate pins the unstable plan capability: plan-capable
// clients get plan_update upserts keyed by the stable todo planId and a
// plan_removed when the list clears; everyone else keeps the v1 `plan`
// full-replace, which is silent on clear.
func TestCtrlTodosPlanUpdate(t *testing.T) {
	s := NewServer(nil, "test", nil, nil)
	s.clientCaps = &ClientCaps{Plan: true}
	st := &sessionState{id: "s"}
	got := &[]capturedUpdate{}
	ch := make(chan control.Msg, 4)

	items := []todo.Item{{Content: "write tests", Status: "in_progress"}}
	forwardOne(&control.Todos{Items: items}, st, capturedSender(got), s, ch)
	forwardOne(&control.Todos{}, st, capturedSender(got), s, ch)
	if len(*got) != 2 {
		t.Fatalf("updates = %d, want plan_update + plan_removed", len(*got))
	}
	up := (*got)[0].update.(PlanItemsUpdate)
	if up.SessionUpdate != UpdatePlanUpdate || up.Plan.Type != "items" || up.Plan.PlanID != todoPlanID {
		t.Fatalf("plan_update = %+v", up)
	}
	if len(up.Plan.Entries) != 1 || up.Plan.Entries[0].Content != "write tests" {
		t.Errorf("entries = %+v", up.Plan.Entries)
	}
	rm := (*got)[1].update.(PlanRemovedUpdate)
	if rm.SessionUpdate != UpdatePlanRemoved || rm.PlanID != todoPlanID {
		t.Fatalf("plan_removed = %+v", rm)
	}

	// Without the capability the v1 surface holds: `plan` on items,
	// silence on clear.
	s.clientCaps = nil
	got2 := &[]capturedUpdate{}
	forwardOne(&control.Todos{Items: items}, st, capturedSender(got2), s, ch)
	forwardOne(&control.Todos{}, st, capturedSender(got2), s, ch)
	if len(*got2) != 1 {
		t.Fatalf("updates = %d, want the single v1 plan update", len(*got2))
	}
	if p := (*got2)[0].update.(PlanUpdate); p.SessionUpdate != UpdatePlan {
		t.Fatalf("plan update = %+v", p)
	}
}
