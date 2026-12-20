package acp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/jsonrpc"
)

// noWorkflowSession strips the workflowLauncher seam: only the Session
// interface's methods are promoted, so the /workflow command and the
// palette entry must both refuse.
type noWorkflowSession struct{ Session }

// chunksAndResult drives one /workflow command, returning the message
// chunks the client saw before the response (kind, text pairs) and the
// response itself.
func chunksAndResult(t *testing.T, h *acpHarness, sid, text string, id int) ([][2]string, jsonrpc.Message) {
	t.Helper()
	promptID, params := promptRequest(sid, text, id)
	if err := h.send("session/prompt", promptID, params); err != nil {
		t.Fatal(err)
	}
	var chunks [][2]string
	for i := 0; i < 64; i++ {
		msg := h.recv(t)
		if msg.Method == "session/update" {
			var env struct {
				Update struct {
					SessionUpdate string       `json:"sessionUpdate"`
					Content       ContentBlock `json:"content"`
				} `json:"update"`
			}
			if err := json.Unmarshal(msg.Params, &env); err != nil {
				t.Fatalf("update params: %v", err)
			}
			chunks = append(chunks, [2]string{env.Update.SessionUpdate, env.Update.Content.Text})
			continue
		}
		return chunks, msg
	}
	t.Fatal("no response arrived")
	return nil, jsonrpc.Message{}
}

// TestServer_workflowListCommand pins /workflow list: the discovered
// specs render as one readable chunk before the response, and the
// command never reaches the model.
func TestServer_workflowListCommand(t *testing.T) {
	promptCalls := 0
	sess := &fakeSession{id: "sess-wf"}
	sess.mu.Lock()
	sess.workflowSpecs = []control.WorkflowListEntry{
		{Name: "ci", Path: "/p/ci.yaml"},
		{Name: "release", Path: "/p/release.yaml"},
	}
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		promptCalls++
		return "ok", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	chunks, resp := chunksAndResult(t, h, sid, "/workflow list", 3)
	if resp.Error != nil {
		t.Fatalf("/workflow list error: %+v", resp.Error)
	}
	var result PromptResult
	if err := json.Unmarshal(resp.Result, &result); err != nil || result.StopReason != StopEndTurn {
		t.Fatalf("/workflow list result = %s (err %v), want end_turn", resp.Result, err)
	}
	if len(chunks) != 1 || chunks[0][0] != UpdateAgentMessageChunk ||
		chunks[0][1] != "ci  /p/ci.yaml\nrelease  /p/release.yaml" {
		t.Fatalf("chunks = %+v, want the one readable listing", chunks)
	}
	if promptCalls != 0 {
		t.Fatalf("RunPrompt calls = %d, want 0", promptCalls)
	}

	// An empty discovery renders the honest wording, not a silent no-op.
	sess.mu.Lock()
	sess.workflowSpecs = nil
	sess.mu.Unlock()
	chunks, resp = chunksAndResult(t, h, sid, "/workflow list", 4)
	if resp.Error != nil {
		t.Fatalf("/workflow list (empty) error: %+v", resp.Error)
	}
	if len(chunks) != 1 || chunks[0][1] != "no workflow specs found" {
		t.Fatalf("chunks = %+v, want the empty-listing wording", chunks)
	}

	// A discovery failure answers internal error, not a success.
	sess.mu.Lock()
	sess.workflowErr = errors.New("search dir unreadable")
	sess.mu.Unlock()
	_, resp = chunksAndResult(t, h, sid, "/workflow list", 5)
	if resp.Error == nil || resp.Error.Code != jsonrpc.CodeInternal {
		t.Fatalf("/workflow list (failing discovery) = %+v, want internal error", resp)
	}
}

// TestServer_workflowRunCommand pins /workflow run: the run starts
// through the session's launch seam and the response confirms the
// resolved path; refusals answer invalid params with the reason.
func TestServer_workflowRunCommand(t *testing.T) {
	sess := &fakeSession{id: "sess-wf"}
	sess.mu.Lock()
	sess.launchResolved = "/p/ci.yaml"
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	chunks, resp := chunksAndResult(t, h, sid, "/workflow run ci", 3)
	if resp.Error != nil {
		t.Fatalf("/workflow run error: %+v", resp.Error)
	}
	var result PromptResult
	if err := json.Unmarshal(resp.Result, &result); err != nil || result.StopReason != StopEndTurn {
		t.Fatalf("/workflow run result = %s (err %v), want end_turn", resp.Result, err)
	}
	sess.mu.Lock()
	launches := append([]string(nil), sess.launches...)
	sess.mu.Unlock()
	if len(launches) != 1 || launches[0] != "ci" {
		t.Fatalf("LaunchWorkflow calls = %v, want [ci]", launches)
	}
	if len(chunks) != 1 || chunks[0][0] != UpdateAgentMessageChunk || chunks[0][1] != "workflow run started: /p/ci.yaml" {
		t.Fatalf("chunks = %+v, want the start confirmation", chunks)
	}

	// A refusal (mode floor, unresolved spec, busy gate) answers with
	// the driver's reason instead of pretending the run started.
	sess.mu.Lock()
	sess.launchErr = errors.New("read-only session (plan mode) cannot run workflows")
	sess.mu.Unlock()
	_, resp = chunksAndResult(t, h, sid, "/workflow run ci", 4)
	if resp.Error == nil || resp.Error.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("/workflow run refusal = %+v, want invalid params", resp)
	}
	if resp.Error.Message != "read-only session (plan mode) cannot run workflows" {
		t.Fatalf("refusal message = %q, want the driver's reason", resp.Error.Message)
	}
}

// TestServer_workflowCommandUsage pins the argument contract: a bare
// /workflow or an unknown subcommand is a usage error, and /workflow run
// without a name is invalid params.
func TestServer_workflowCommandUsage(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-wf"})
	initialize(t, h)
	sid := newSession(t, h)

	for i, tt := range []struct {
		text string
		want string
	}{
		{"/workflow", "usage: /workflow list | /workflow run <name>"},
		{"/workflow bogus", "usage: /workflow list | /workflow run <name>"},
		{"/workflow run", "workflow name or path is required: /workflow run <name>"},
	} {
		_, resp := chunksAndResult(t, h, sid, tt.text, 4+i)
		if resp.Error == nil || resp.Error.Code != jsonrpc.CodeInvalidParams || resp.Error.Message != tt.want {
			t.Fatalf("%s = %+v, want invalid params %q", tt.text, resp.Error, tt.want)
		}
	}
}

// TestServer_workflowCommandUnsupported pins the seam refusal: a session
// without the workflowLauncher capability answers method not found and
// the advertised palette omits /workflow.
func TestServer_workflowCommandUnsupported(t *testing.T) {
	h := newACPHarness(t, &noWorkflowSession{Session: &fakeSession{id: "sess-nowf"}})
	if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{},"clientInfo":{"name":"test-client","version":"1"}}`); err != nil {
		t.Fatal(err)
	}
	h.recv(t)
	if err := h.send("session/new", 2, fmtSessionNew(h)); err != nil {
		t.Fatal(err)
	}
	paletteHasWorkflow := false
	for i := 0; i < 16; i++ {
		msg := h.recv(t)
		if msg.Method == "session/update" {
			var env struct {
				Update AvailableCommandsUpdate `json:"update"`
			}
			if err := json.Unmarshal(msg.Params, &env); err != nil {
				t.Fatalf("update params: %v", err)
			}
			if env.Update.SessionUpdate != UpdateAvailableCommands {
				continue
			}
			for _, c := range env.Update.AvailableCommands {
				if c.Name == "workflow" {
					paletteHasWorkflow = true
				}
			}
			continue
		}
		if paletteHasWorkflow {
			t.Fatal("palette advertised /workflow for a session without the seam")
		}
		var result SessionNewResult
		if err := json.Unmarshal(msg.Result, &result); err != nil {
			t.Fatalf("session/new result: %v", err)
		}
		sid := result.SessionID
		id, params := promptRequest(sid, "/workflow list", 3)
		if err := h.send("session/prompt", id, params); err != nil {
			t.Fatal(err)
		}
		resp := recvResponse(t, h, "3")
		if resp.Error == nil || resp.Error.Code != jsonrpc.CodeMethodNotFound {
			t.Fatalf("/workflow without seam = %+v, want method not found", resp)
		}
		return
	}
	t.Fatal("session/new never completed")
}

// fmtSessionNew renders the session/new params for the harness cwd.
func fmtSessionNew(h *acpHarness) string {
	cwd, _ := json.Marshal(h.cwd)
	return `{"cwd":` + string(cwd) + `,"mcpServers":[]}`
}
