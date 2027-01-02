package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// fakeSession is a controllable Session for server tests.
type fakeSession struct {
	mu          sync.Mutex
	prompt      func(ctx context.Context, prompt string) (string, bool, error)
	promptParts func(ctx context.Context, prompt string, parts []types.ContentPart) (string, bool, error)
	view        agent.View
	ctrl        chan<- control.Msg
	approve     func(ctx context.Context, callID, name, args string) bool
	// wake is the idle-wake requester installed by the server.
	wake   func(text, summary string) bool
	closed int
	// id is the persisted conversation id AgentSessionID reports; set
	// at construction and never mutated.
	id string
	// history is what History returns for session/load replay tests.
	history []types.Message
	// provider and model track SetModel, so config-option tests can
	// assert the switch reached the session. refuseModel makes SetModel
	// report a refused switch (the unusable-provider backstop), so the
	// surface can be pinned to refuse visibly instead of confirming.
	provider      string
	model         string
	contextWindow int
	refuseModel   bool
	// persona tracks SetPersona for session-mode/agent tests.
	persona string
	// clientSystemPrompt tracks SetClientSystemPrompt for
	// systemPrompt tests.
	clientSystemPrompt string
	// readOnly and approvalMode track the mode and approval axes, so
	// config-option tests can assert the switch reached the session.
	readOnly     bool
	approvalMode string
	// reasoningEffort tracks the reasoning-effort axis, so
	// config-option tests can assert the switch reached the session.
	reasoningEffort string
	// budgetExhausted is what TurnBudgetExhausted reports; stop-reason
	// tests set it to simulate a soft tool-turn cap ending the turn.
	budgetExhausted bool
	// finishReason is what LastFinishReason reports; stop-reason tests
	// set it to "length" to simulate a token-budget-truncated turn.
	finishReason string
	// reg, when set, is what ToolReg returns; question-tool and
	// elicitation tests register a question tool there.
	reg *tools.Registry
	// world is what WorldStatus reports; session/new and session/load
	// tests set it to pin the `_meta` block.
	world worldinfo.Status
	// extensions record session/compact, session/steer and session/followup.
	compacted bool
	steers    []string
	followups []string
	// calls records the surface-installation order (ctrl, view, start)
	// so build-ordering tests can pin that Start ran last.
	calls []string
	// compactBlock, when non-nil, is closed by the fake's Compact to
	// unblock it: tests that need a compaction to stay in flight close
	// it themselves. Compact otherwise blocks until released, proving
	// the server's compaction path does not block dispatch.
	compactBlock chan struct{}
	// reloads counts ReloadRoles calls (the /roles command).
	reloads int
	// displayHistory is what DisplayHistory reports for replay tests
	// (the archived-rows projection); nil falls back to history.
	displayHistory []types.Message
	// workflowSpecs / workflowErr back WorkflowSpecs; launches records
	// LaunchWorkflow's specs, launchErr its refusal, launchResolved the
	// path a started run reports.
	workflowSpecs  []control.WorkflowListEntry
	workflowErr    error
	launches       []string
	launchErr      error
	launchResolved string
}

func (f *fakeSession) Compact() bool {
	f.mu.Lock()
	f.compacted = true
	block := f.compactBlock
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	return true
}

// ReloadRoles records the /roles command reaching the session.
func (f *fakeSession) ReloadRoles() {
	f.mu.Lock()
	f.reloads++
	f.mu.Unlock()
}

func (f *fakeSession) Steer(text string) bool {
	f.mu.Lock()
	f.steers = append(f.steers, text)
	f.mu.Unlock()
	return true
}

func (f *fakeSession) FollowUp(text string) bool {
	f.mu.Lock()
	f.followups = append(f.followups, text)
	f.mu.Unlock()
	return true
}

func (f *fakeSession) TurnBudgetExhausted() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.budgetExhausted
}

func (f *fakeSession) LastFinishReason() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.finishReason
}

func (f *fakeSession) RunPrompt(ctx context.Context, prompt string) (string, bool, error) {
	if f.prompt == nil {
		return "ok", false, nil
	}
	return f.prompt(ctx, prompt)
}

// promptParts, when set, is what RunPromptWithParts answers; the default
// delegates to the plain prompt surface so text-only tests are unaffected.
func (f *fakeSession) RunPromptWithParts(ctx context.Context, prompt string, parts []types.ContentPart) (string, bool, error) {
	if f.promptParts == nil {
		return f.RunPrompt(ctx, prompt)
	}
	return f.promptParts(ctx, prompt, parts)
}
func (f *fakeSession) SetView(v agent.View) {
	f.mu.Lock()
	f.view = v
	f.calls = append(f.calls, "view")
	f.mu.Unlock()
}
func (f *fakeSession) SetCtrlCh(c chan<- control.Msg) {
	f.mu.Lock()
	f.ctrl = c
	f.calls = append(f.calls, "ctrl")
	f.mu.Unlock()
}
func (f *fakeSession) Start() { f.mu.Lock(); f.calls = append(f.calls, "start"); f.mu.Unlock() }
func (f *fakeSession) SetWakeTurnRequester(fn func(text, summary string) bool) {
	f.mu.Lock()
	f.wake = fn
	f.mu.Unlock()
}
func (f *fakeSession) SetApproveCallFn(fn func(ctx context.Context, callID, name, args string) bool) {
	f.mu.Lock()
	f.approve = fn
	f.mu.Unlock()
}

// approve runs the session's approval callback, if any.
func (f *fakeSession) approveCall(name, args string) bool {
	f.mu.Lock()
	fn := f.approve
	f.mu.Unlock()
	if fn == nil {
		return false
	}
	return fn(context.Background(), "call-1", name, args)
}

func (f *fakeSession) Close() { f.mu.Lock(); f.closed++; f.mu.Unlock() }

// closedCount reports how many times Close was called, under lock.
func (f *fakeSession) closedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func (f *fakeSession) ToolReg() *tools.Registry {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reg != nil {
		return f.reg
	}
	return tools.NewRegistry()
}
func (f *fakeSession) AgentSessionID() string { return f.id }

func (f *fakeSession) WorldStatus() worldinfo.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.world
}

// The fake starts full (agents.default.mode unset); the mode word derives
// from the mode axis, exactly like the real session.
func (f *fakeSession) PersonaName() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.persona == "" {
		return "build"
	}
	return f.persona
}

func (f *fakeSession) RoleRegistry() *subagent.RoleRegistry { return nil }

func (f *fakeSession) SetPersona(name string) error {
	reg := f.RoleRegistry()
	if _, ok := reg.ResolvePersona(name); !ok {
		return fmt.Errorf("%q is not a primary-capable persona (%s)", name, reg.PersonaMissReason(name))
	}
	f.mu.Lock()
	f.persona = name
	f.mu.Unlock()
	return nil
}

func (f *fakeSession) SetClientSystemPrompt(text string) {
	f.mu.Lock()
	f.clientSystemPrompt = text
	f.mu.Unlock()
}

func (f *fakeSession) IsReadOnly() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.readOnly
}

func (f *fakeSession) SetReadOnly(readOnly bool) {
	f.mu.Lock()
	f.readOnly = readOnly
	f.mu.Unlock()
}

func (f *fakeSession) ApprovalMode() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.approvalMode == "" {
		return "ask"
	}
	return f.approvalMode
}

func (f *fakeSession) ReasoningEffort() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reasoningEffort
}

func (f *fakeSession) SetReasoningEffort(effort string) error {
	switch effort {
	case "", "low", "medium", "high":
	default:
		return fmt.Errorf("invalid reasoning effort %q (must be low, medium, or high)", effort)
	}
	f.mu.Lock()
	f.reasoningEffort = effort
	f.mu.Unlock()
	return nil
}

func (f *fakeSession) SetApprovalMode(mode string) error {
	switch mode {
	case "allow", "ask", "deny":
	default:
		return fmt.Errorf("invalid approval mode %q (must be allow, ask, or deny)", mode)
	}
	f.mu.Lock()
	f.approvalMode = mode
	f.mu.Unlock()
	return nil
}

func (f *fakeSession) Mode() string {
	if f.IsReadOnly() {
		return SessionModePlan
	}
	return SessionModeBuild
}

func (f *fakeSession) SetModel(provider, model string, contextWindow int) bool {
	if f.refuseModel {
		return false
	}
	f.mu.Lock()
	f.provider = provider
	f.model = model
	f.contextWindow = contextWindow
	f.mu.Unlock()
	return true
}

func (f *fakeSession) ProviderName() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.provider
}

func (f *fakeSession) ModelName() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.model
}

// History returns a copy of the fake's history, mirroring
// agentSession.History.
func (f *fakeSession) History() []types.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]types.Message, len(f.history))
	copy(out, f.history)
	return out
}

// DisplayHistory reports the archived-plus-live transcript replay
// streams: displayHistory when a test sets it (the archived-rows
// projection), else the same rows History carries.
func (f *fakeSession) DisplayHistory() []types.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	src := f.displayHistory
	if src == nil {
		src = f.history
	}
	out := make([]types.Message, len(src))
	copy(out, src)
	return out
}

// WorkflowSpecs is the /workflow list seam; LaunchWorkflow is /workflow
// run's: launches records the specs asked to run, launchErr is the
// refusal to answer with, launchResolved is the path a started run
// reports.
func (f *fakeSession) WorkflowSpecs() ([]control.WorkflowListEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.workflowSpecs, f.workflowErr
}

func (f *fakeSession) LaunchWorkflow(spec string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.launches = append(f.launches, spec)
	if f.launchErr != nil {
		return "", f.launchErr
	}
	return f.launchResolved, nil
}

// currentView returns the view the server installed, under lock.
func (f *fakeSession) currentView() agent.View {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.view
}

// acpHarness wires a Server to in-memory pipes and exposes
// send/recv with timeouts.
type acpHarness struct {
	inW     io.Writer
	send    func(method string, id any, params string) error
	recv    func(t *testing.T) jsonrpc.Message
	recvRaw func(t *testing.T) string
	done    func()
	resumes func() []string
	cwd     string
	// server is the wired Server instance, for tests that flip optional
	// plumbing (ListSessions, DeleteSession) before traffic starts.
	server *Server
}

// newACPHarness wires a Server whose factory always yields sess (or a
// default fake used by session/new-first flows). Use
// newACPHarnessFactory for tests that need to model failed builds or
// per-resume-id sessions.
func newACPHarness(t *testing.T, sess Session) *acpHarness {
	t.Helper()
	return newACPHarnessFactory(t, func(string) (Session, error) {
		if sess != nil {
			return sess, nil
		}
		return &fakeSession{id: "sess-test"}, nil
	})
}

// newACPHarnessFactory wires a Server with an explicit session
// factory. The factory receives the resume id a session/new or
// session/load requested ("" for fresh); the harness's resumes method
// reports the ids it was called with, in order.
func newACPHarnessFactory(t *testing.T, factory func(resumeID string) (Session, error)) *acpHarness {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()

	var (
		resumeMu  sync.Mutex
		resumeIDs []string
	)

	s := &Server{
		version: "test",
		logf:    func(string, ...any) {},
		stdin:   inR,
		stdout:  outW,
		newSession: func(build BuildOptions) (Session, error) {
			resumeMu.Lock()
			resumeIDs = append(resumeIDs, build.ResumeID)
			resumeMu.Unlock()
			return factory(build.ResumeID)
		},
		catalog:             nil,
		AutoAnswerQuestions: true,
		AutoContinue:        true,
		PermissionTimeout:   time.Second,
		pendingReq:          make(map[string]chan clientResponse),
		sessions:            make(map[string]*sessionState),
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = s.Run(ctx) }()

	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	t.Cleanup(func() {
		cancel()
		_ = inW.Close()
		_ = outR.Close()
	})

	return &acpHarness{
		server: s,
		inW:    inW,
		send: func(method string, id any, params string) error {
			msg := jsonrpc.Message{JSONRPC: "2.0", Method: method, Params: json.RawMessage(params)}
			if id != nil {
				b, _ := json.Marshal(id)
				msg.ID = b
			}
			out, err := json.Marshal(msg)
			if err != nil {
				return err
			}
			_, err = io.WriteString(inW, string(out)+"\n")
			return err
		},
		recv: func(t *testing.T) jsonrpc.Message {
			t.Helper()
			select {
			case line, ok := <-lines:
				if !ok {
					t.Fatal("server output closed")
				}
				var msg jsonrpc.Message
				if err := json.Unmarshal([]byte(line), &msg); err != nil {
					t.Fatalf("invalid server output %q: %v", line, err)
				}
				return msg
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for server message")
				return jsonrpc.Message{}
			}
		},
		recvRaw: func(t *testing.T) string {
			t.Helper()
			select {
			case line, ok := <-lines:
				if !ok {
					t.Fatal("server output closed")
				}
				return line
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for server message")
				return ""
			}
		},
		done: cancel,
		resumes: func() []string {
			resumeMu.Lock()
			defer resumeMu.Unlock()
			out := make([]string, len(resumeIDs))
			copy(out, resumeIDs)
			return out
		},
		cwd: t.TempDir(),
	}
}

// initialize sends a compliant handshake and swallows the response.
func initialize(t *testing.T, h *acpHarness) {
	t.Helper()
	if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":true,"writeTextFile":true},"terminal":true},"clientInfo":{"name":"test-client","version":"1"}}`); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	raw := string(msg.Result)
	for _, want := range []string{
		`"protocolVersion":1`,
		`"agentCapabilities"`,
		`"loadSession":true`,
		`"agentInfo"`,
		`"authMethods":[{"id":`,
		`"name":"yaah"`,
		`"session/compact"`,
		`"session/steer"`,
		`"session/followup"`,
		`"session/unqueue"`,
		`"session/mcp"`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("initialize result missing %s: %s", want, raw)
		}
	}
	if strings.Contains(raw, "serverInfo") || strings.Contains(raw, "protocol_version") {
		t.Errorf("initialize result carries MCP-era fields: %s", raw)
	}
}

// TestServer_initializeAdvertisesAuthMethods pins the authMethods wire
// shape: a non-empty catalog of agent-typed methods, each with an id and
// a name and none carrying a `type` — a "terminal" method would be
// illegal here because the client did not enable the auth terminal
// capability.
func TestServer_initializeAdvertisesAuthMethods(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-test"})
	if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{}}`); err != nil {
		t.Fatal(err)
	}
	var result struct {
		AuthMethods []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Type        string `json:"type"`
		} `json:"authMethods"`
	}
	if err := json.Unmarshal(h.recv(t).Result, &result); err != nil {
		t.Fatalf("initialize result: %v", err)
	}
	if len(result.AuthMethods) == 0 {
		t.Fatal("initialize advertised no auth methods")
	}
	for i, m := range result.AuthMethods {
		if m.ID == "" || m.Name == "" {
			t.Errorf("authMethods[%d] = %+v, want id and name", i, m)
		}
		if m.Type != "" {
			t.Errorf("authMethods[%d] (%s) sets type %q; agent methods omit type", i, m.ID, m.Type)
		}
	}
}

// TestServer_authenticate pins the authenticate contract: a declared
// method id succeeds with an empty result object, an undeclared one is
// invalid params, and neither path requires a credential to be present.
func TestServer_authenticate(t *testing.T) {
	t.Run("declared method succeeds with an empty result", func(t *testing.T) {
		h := newACPHarness(t, &fakeSession{id: "sess-test"})
		initialize(t, h)
		if err := h.send("authenticate", 2, `{"methodId":"openai-api-key"}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("authenticate error: %+v", msg.Error)
		}
		if got := strings.TrimSpace(string(msg.Result)); got != "{}" {
			t.Fatalf("authenticate result = %s, want empty object", got)
		}
	})

	t.Run("unknown method is invalid params", func(t *testing.T) {
		h := newACPHarness(t, &fakeSession{id: "sess-test"})
		initialize(t, h)
		if err := h.send("authenticate", 2, `{"methodId":"not-a-method"}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("response = %+v, want %d invalid params", msg, jsonrpc.CodeInvalidParams)
		}
		if !strings.Contains(msg.Error.Message, "not-a-method") {
			t.Errorf("error message %q does not name the rejected method", msg.Error.Message)
		}
	})
}

// newSession performs the handshake and creates a session, returning
// its id.
func newSession(t *testing.T, h *acpHarness) string {
	t.Helper()
	cwd, _ := json.Marshal(h.cwd)
	if err := h.send("session/new", 2, fmt.Sprintf(`{"cwd":%s,"mcpServers":[]}`, cwd)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	var result SessionNewResult
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatalf("session/new result: %v", err)
	}
	if result.SessionID == "" {
		t.Fatalf("session/new gave empty session id: %s", msg.Result)
	}
	return result.SessionID
}

// loadParams builds session/load params for the harness's cwd.
func loadParams(t *testing.T, h *acpHarness, id string) string {
	t.Helper()
	cwd, _ := json.Marshal(h.cwd)
	return fmt.Sprintf(`{"sessionId":%q,"cwd":%s,"mcpServers":[]}`, id, cwd)
}

// TestServer_initializeNegotiatesV1 checks the handshake shape required
// by ACP v1 clients (integer version, agentCapabilities, authMethods).
func TestServer_initializeNegotiatesV1(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-test"})
	initialize(t, h)
}

// TestServer_initializeWithoutClientInfo covers the minimal handshake a
// strict ACP client may send: clientInfo and clientCapabilities are
// both optional in v1, so initialize must answer instead of
// dereferencing the nil clientInfo (which used to panic the process).
func TestServer_initializeWithoutClientInfo(t *testing.T) {
	tests := []struct {
		name   string
		params string
	}{
		{name: "version only", params: `{"protocolVersion":1}`},
		{name: "empty params", params: `{}`},
		{name: "caps but no info", params: `{"protocolVersion":1,"clientCapabilities":{"fs":{"readTextFile":true},"terminal":true}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newACPHarness(t, &fakeSession{id: "sess-test"})
			if err := h.send("initialize", 1, tc.params); err != nil {
				t.Fatal(err)
			}
			msg := h.recv(t)
			if msg.Error != nil {
				t.Fatalf("initialize returned error: %+v", msg.Error)
			}
			if !strings.Contains(string(msg.Result), `"name":"yaah"`) {
				t.Errorf("initialize result missing agent info: %s", msg.Result)
			}
		})
	}
}

// TestServer_stopRunBoundedJoin pins the shutdown bound: a prompt
// goroutine that never unwinds (e.g. wedged on a stdout write a client
// stopped draining) must not hang stopRun — the join times out and
// teardown proceeds so SIGTERM can still kill the process.
func TestServer_stopRunBoundedJoin(t *testing.T) {
	s := &Server{
		logf:     func(string, ...any) {},
		sessions: map[string]*sessionState{"sess-test": {run: &runningPrompt{done: make(chan struct{})}}},
	}
	start := time.Now()
	s.stopRun()
	if elapsed := time.Since(start); elapsed < stopRunJoinTimeout-100*time.Millisecond {
		t.Fatalf("stopRun returned after %s; want to wait ~%s for the stuck run", elapsed, stopRunJoinTimeout)
	}
}

// TestServer_sessionNewDistinctIDs pins ACP-SESSION-002: every
// session/new creates a new conversation and returns a distinct id.
func TestServer_sessionNewDistinctIDs(t *testing.T) {
	next := 0
	h := newACPHarnessFactory(t, func(string) (Session, error) {
		next++
		return &fakeSession{id: fmt.Sprintf("sess-%d", next)}, nil
	})
	initialize(t, h)
	first := newSession(t, h)
	second := newSession(t, h)
	if first == second {
		t.Fatalf("two session/new calls returned the same id %q", first)
	}
}

// TestServer_sessionNewExposesAgentSessionID pins the session-id
// contract session/load depends on: the ACP id handed to the client is
// the underlying persisted conversation id, so a fresh process can
// re-attach to the same conversation by that name.
func TestServer_sessionNewExposesAgentSessionID(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-abc123"})
	initialize(t, h)
	if got := newSession(t, h); got != "sess-abc123" {
		t.Fatalf("session/new returned %q, want the underlying agent session id %q", got, "sess-abc123")
	}
}

// fakeModelCatalog is a static ModelCatalog for picker tests.
type fakeModelCatalog struct{ options []ModelOption }

func (c fakeModelCatalog) Options(context.Context) []ModelOption { return c.options }

// pickerCatalog is the catalog the picker-advertisement tests wire.
func pickerCatalog() fakeModelCatalog {
	return fakeModelCatalog{options: []ModelOption{
		{Provider: "openai", Model: "gpt-5", Name: "gpt-5 (OpenAI)"},
		{Provider: "deepseek", Model: "deepseek-flash"},
	}}
}

// assertModelPicker checks one decoded configOptions set: the model-category
// select with both catalog values and the given current selection. A mode
// option may precede it.
func assertModelPicker(t *testing.T, opts []SessionConfigOption, current string) {
	t.Helper()
	var picker *SessionConfigOption
	for i := range opts {
		if opts[i].ID == ConfigOptionModelID {
			picker = &opts[i]
			break
		}
	}
	if picker == nil {
		t.Fatalf("configOptions = %+v, want the model picker", opts)
	}
	if picker.Category != ConfigOptionCategoryModel || picker.Type != ConfigOptionTypeSelect {
		t.Fatalf("model picker = %+v, want category=%s type=%s", picker, ConfigOptionCategoryModel, ConfigOptionTypeSelect)
	}
	if picker.CurrentValue != current {
		t.Errorf("currentValue = %q, want %q", picker.CurrentValue, current)
	}
	values := make([]string, 0, len(picker.Options))
	for _, o := range picker.Options {
		values = append(values, o.Value)
	}
	want := []string{"openai/gpt-5", "deepseek/deepseek-flash"}
	if len(values) != len(want) || values[0] != want[0] || values[1] != want[1] {
		t.Errorf("option values = %v, want %v", values, want)
	}
}

// TestServer_modelPickerAdvertisedOnSessionNewAndLoad pins the wire
// contract Zed's model selector depends on: session/new and
// session/load results carry configOptions (the model-category select),
// built from the wired catalog and the session's current model. With no
// catalog wired, the field is omitted entirely.
func TestServer_modelPickerAdvertisedOnSessionNewAndLoad(t *testing.T) {
	t.Run("session/new advertises the picker", func(t *testing.T) {
		h := newACPHarness(t, &fakeSession{id: "sess-m1", provider: "openai", model: "gpt-5"})
		h.server.catalog = pickerCatalog()
		initialize(t, h)
		cwd, _ := json.Marshal(h.cwd)
		if err := h.send("session/new", 2, fmt.Sprintf(`{"cwd":%s,"mcpServers":[]}`, cwd)); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/new error: %+v", msg.Error)
		}
		var result SessionNewResult
		if err := json.Unmarshal(msg.Result, &result); err != nil {
			t.Fatalf("session/new result: %v", err)
		}
		assertModelPicker(t, result.ConfigOptions, "openai/gpt-5")
		assertModeConfigOption(t, result.ConfigOptions, SessionModeBuild)
	})

	t.Run("session/load re-advertises the picker", func(t *testing.T) {
		h := newACPHarness(t, &fakeSession{id: "sess-m2", provider: "deepseek", model: "deepseek-flash"})
		h.server.catalog = pickerCatalog()
		initialize(t, h)
		if err := h.send("session/load", 2, loadParams(t, h, "sess-m2")); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/load error: %+v", msg.Error)
		}
		var result SessionLoadResult
		if err := json.Unmarshal(msg.Result, &result); err != nil {
			t.Fatalf("session/load result: %v", err)
		}
		assertModelPicker(t, result.ConfigOptions, "deepseek/deepseek-flash")
		assertModeConfigOption(t, result.ConfigOptions, SessionModeBuild)
	})

	t.Run("no catalog still advertises the three axes", func(t *testing.T) {
		h := newACPHarness(t, nil)
		initialize(t, h)
		cwd, _ := json.Marshal(h.cwd)
		if err := h.send("session/new", 2, fmt.Sprintf(`{"cwd":%s,"mcpServers":[]}`, cwd)); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("session/new error: %+v", msg.Error)
		}
		var result SessionNewResult
		if err := json.Unmarshal(msg.Result, &result); err != nil {
			t.Fatal(err)
		}
		if len(result.ConfigOptions) != 4 {
			t.Errorf("configOptions = %+v, want the four axis selectors (agent, mode, approval, reasoning)", result.ConfigOptions)
		}
		for _, id := range []string{ConfigOptionAgentID, ConfigOptionModeID, ConfigOptionApprovalID, ConfigOptionReasoningID} {
			found := false
			for _, opt := range result.ConfigOptions {
				if opt.ID == id {
					found = true
				}
			}
			if !found {
				t.Errorf("configOptions missing the %q selector", id)
			}
		}
	})
}

// TestServer_setConfigOptionSwitchesModel pins the picker round trip: a
// client echoing back an advertised value switches the session's model,
// and the response carries the recomputed picker state.
func TestServer_setConfigOptionSwitchesModel(t *testing.T) {
	sess := &fakeSession{id: "sess-m3", provider: "openai", model: "gpt-5"}
	h := newACPHarness(t, sess)
	h.server.catalog = pickerCatalog()
	initialize(t, h)
	if id := newSession(t, h); id != "sess-m3" {
		t.Fatalf("session/new returned %q, want sess-m3", id)
	}
	if err := h.send("session/set_config_option", 2, `{"sessionId":"sess-m3","configId":"model","value":"deepseek/deepseek-flash"}`); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("set_config_option error: %+v", msg.Error)
	}
	var result SetConfigOptionResult
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatalf("set_config_option result: %v", err)
	}
	assertModelPicker(t, result.ConfigOptions, "deepseek/deepseek-flash")
	if got := sess.ModelName(); got != "deepseek-flash" {
		t.Errorf("session model = %q, want deepseek-flash", got)
	}
	if got := sess.ProviderName(); got != "deepseek" {
		t.Errorf("session provider = %q, want deepseek", got)
	}
}

// TestServer_setConfigOptionPassesReportedWindow pins the metadata hand-off:
// a window the provider reported during /models discovery rides the picker
// option into SetModel, so the session can resolve a modern model's real
// context instead of a stale catalog family guess.
func TestServer_setConfigOptionPassesReportedWindow(t *testing.T) {
	sess := &fakeSession{id: "sess-m5", provider: "openai", model: "gpt-5"}
	h := newACPHarness(t, sess)
	h.server.catalog = fakeModelCatalog{options: []ModelOption{
		{Provider: "openai", Model: "gpt-5"},
		{Provider: "mistral", Model: "mistral-5-flash", ContextWindow: 1048576},
	}}
	initialize(t, h)
	if id := newSession(t, h); id != "sess-m5" {
		t.Fatalf("session/new returned %q, want sess-m5", id)
	}
	if err := h.send("session/set_config_option", 2, `{"sessionId":"sess-m5","configId":"model","value":"mistral/mistral-5-flash"}`); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("set_config_option error: %+v", msg.Error)
	}
	if sess.ModelName() != "mistral-5-flash" || sess.ProviderName() != "mistral" {
		t.Fatalf("routing = %s/%s, want mistral/mistral-5-flash", sess.ProviderName(), sess.ModelName())
	}
	if got := sess.contextWindow; got != 1048576 {
		t.Errorf("session context window = %d, want 1048576", got)
	}
}

// TestServer_setConfigOptionSwitchesReasoning pins the reasoning-effort
// round trip: the session advertises the ladder (Default/Low/Medium/High),
// a client echoing back an advertised value switches the axis, and an
// unknown value is refused without touching the session.
func TestServer_setConfigOptionSwitchesReasoning(t *testing.T) {
	sess := &fakeSession{id: "sess-r1", provider: "openai", model: "gpt-5"}
	h := newACPHarness(t, sess)
	initialize(t, h)

	// session/new advertises the ladder with the empty default current.
	cwd, _ := json.Marshal(h.cwd)
	if err := h.send("session/new", 2, fmt.Sprintf(`{"cwd":%s,"mcpServers":[]}`, cwd)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	var newResult SessionNewResult
	if err := json.Unmarshal(msg.Result, &newResult); err != nil {
		t.Fatalf("session/new result: %v", err)
	}
	if newResult.SessionID != "sess-r1" {
		t.Fatalf("session/new returned %q, want sess-r1", newResult.SessionID)
	}
	var picker *SessionConfigOption
	for i := range newResult.ConfigOptions {
		if newResult.ConfigOptions[i].ID == ConfigOptionReasoningID {
			picker = &newResult.ConfigOptions[i]
		}
	}
	if picker == nil {
		t.Fatalf("configOptions = %+v, want a reasoning selector", newResult.ConfigOptions)
	}
	if picker.CurrentValue != "" || len(picker.Options) != 4 {
		t.Errorf("reasoning selector = %+v, want the default current and four options", picker)
	}

	setReasoning := func(value string) jsonrpc.Message {
		t.Helper()
		if err := h.send("session/set_config_option", 3, fmt.Sprintf(`{"sessionId":"sess-r1","configId":"reasoning","value":%q}`, value)); err != nil {
			t.Fatal(err)
		}
		// A successful switch pushes the recomputed selector set before
		// the response (the same order as the approval axis).
		first := h.recv(t)
		if first.Error == nil && len(first.Result) == 0 {
			return h.recv(t)
		}
		return first
	}

	msg = setReasoning("high")
	if msg.Error != nil {
		t.Fatalf("set_config_option error: %+v", msg.Error)
	}
	var result SetConfigOptionResult
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatalf("set_config_option result: %v", err)
	}
	if got := sess.ReasoningEffort(); got != "high" {
		t.Errorf("session reasoning effort = %q, want high", got)
	}
	for _, opt := range result.ConfigOptions {
		if opt.ID == ConfigOptionReasoningID && opt.CurrentValue != "high" {
			t.Errorf("echo reasoning selector = %+v, want current high", opt)
		}
	}

	// An unknown value is refused and leaves the axis untouched.
	if msg := setReasoning("extreme"); msg.Error == nil {
		t.Errorf("set_config_option accepted an unknown reasoning value")
	}
	if got := sess.ReasoningEffort(); got != "high" {
		t.Errorf("session reasoning effort after refusal = %q, want high", got)
	}
}

// TestServer_setConfigOptionRefusedModelSwitch pins that a refused switch
// (SetModel false — the unusable-provider backstop) returns an error, not
// a confirmation of a switch that did not land.
func TestServer_setConfigOptionRefusedModelSwitch(t *testing.T) {
	sess := &fakeSession{id: "sess-m4", provider: "openai", model: "gpt-5", refuseModel: true}
	h := newACPHarness(t, sess)
	h.server.catalog = pickerCatalog()
	initialize(t, h)
	if id := newSession(t, h); id != "sess-m4" {
		t.Fatalf("session/new returned %q, want sess-m4", id)
	}
	if err := h.send("session/set_config_option", 2, `{"sessionId":"sess-m4","configId":"model","value":"deepseek/deepseek-flash"}`); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil {
		t.Fatal("refused model switch must return an error, not a confirmation")
	}
	if msg.Error.Code != -32602 {
		t.Errorf("refused switch error code = %d, want -32602 (invalid params)", msg.Error.Code)
	}
	if got := sess.ModelName(); got != "gpt-5" {
		t.Errorf("session model = %q, want the refused switch to keep gpt-5", got)
	}
}

// loadProbe decodes a session/update notification's replay chunk into
// "variant:text" for ordered assertions.
func loadProbe(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var env updateEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("update envelope: %v", err)
	}
	var chunk ChunkUpdate
	if err := json.Unmarshal(env.Update, &chunk); err != nil {
		t.Fatalf("update payload: %v", err)
	}
	return chunk.SessionUpdate + ":" + chunk.Content.Text
}

// TestServer_sessionLoadReplaysHistory covers the happy path: a fresh
// process loads a persisted conversation, streams user/assistant text
// as session/update notifications before responding, skips
// conversation internals (synthetic tool-call text, tool results,
// system rows, and the persisted user-role guidance rows that carry
// agent-internal steering/checkpoint/conflict/background-delivery
// text rather than user input), and stays promptable afterwards.
func TestServer_sessionLoadReplaysHistory(t *testing.T) {
	fac := &fakeSession{
		id: "sess-load-1",
		history: []types.Message{
			{Role: "user", Content: "fix the flake"},
			{Role: "user", Content: "[STEER] stop doing that, use the other approach"},
			{Role: "user", Content: "[STEER] No new evidence in the last 3 tool calls."},
			{Role: "assistant", Content: "on it"},
			{Role: "assistant", Content: "[tool:question] asked",
				ToolCalls: []types.ToolCall{{Function: types.ToolCallFn{Name: "question"}}}},
			{Role: "tool", Content: "answer", ToolCallID: "call-1"},
			{Role: "user", Content: "SUPERVISOR: the previous turn failed while executing tools: boom. Retry or report."},
			{Role: "assistant", Content: "done"},
			{Role: "user", Content: "CONFLICT: Parallel workers modified the same file(s)."},
			{Role: "user", Content: "[BACKGROUND worker] reviewed the logs\njob finished cleanly."},
			{Role: "system", Content: "compaction summary"},
		},
	}
	h := newACPHarness(t, fac)
	initialize(t, h)
	if err := h.send("session/load", 3, loadParams(t, h, "sess-load-1")); err != nil {
		t.Fatal(err)
	}

	var replayed []string
	var resp jsonrpc.Message
	for {
		msg := h.recv(t)
		if msg.Method == "session/update" {
			replayed = append(replayed, loadProbe(t, msg.Params))
			continue
		}
		resp = msg
		break
	}

	if resp.Error != nil {
		t.Fatalf("session/load returned error: %+v", resp.Error)
	}
	assertLoadResultMode(t, resp.Result, SessionModeBuild)
	want := []string{
		UpdateUserMessageChunk + ":fix the flake",
		UpdateAgentMessageChunk + ":on it",
		UpdateAgentMessageChunk + ":done",
	}
	if len(replayed) != len(want) {
		t.Fatalf("replayed %v, want %v", replayed, want)
	}
	for i := range want {
		if replayed[i] != want[i] {
			t.Errorf("replay[%d] = %q, want %q", i, replayed[i], want[i])
		}
	}
	if res := h.resumes(); len(res) != 1 || res[0] != "sess-load-1" {
		t.Errorf("factory called with %v, want [sess-load-1]", res)
	}

	// A loaded conversation is promptable: the run-state reset left by
	// the load must not wedge the next turn.
	if err := h.send("session/prompt", 4, `{"sessionId":"sess-load-1","prompt":[{"type":"text","text":"next"}]}`); err != nil {
		t.Fatal(err)
	}
	for {
		msg := h.recv(t)
		if msg.Method == "session/update" {
			continue
		}
		if msg.Error != nil {
			t.Fatalf("prompt after load returned error: %+v", msg.Error)
		}
		if !strings.Contains(string(msg.Result), `"stopReason":"end_turn"`) {
			t.Errorf("prompt after load: %s", msg.Result)
		}
		break
	}
}

// TestServer_sessionLoadReplaysToolResult checks that a persisted tool
// result row is replayed as a tool_call_update paired with its tool_call,
// carrying result content, status and (for edit tools) diff content.
func TestServer_sessionLoadReplaysToolResult(t *testing.T) {
	fac := &fakeSession{
		id: "sess-load-tool",
		history: []types.Message{
			{Role: "user", Content: "edit the file"},
			{Role: "assistant", ToolCalls: []types.ToolCall{{
				ID: "call-edit",
				Function: types.ToolCallFn{
					Name:      "edit",
					Arguments: `{"filePath":"/tmp/a.txt","oldString":"a","newString":"b"}`,
				},
			}}},
			{Role: "tool", ToolCallID: "call-edit", Content: "edited", Outcome: types.ToolOutcomeOK},
			{Role: "assistant", Content: "done"},
		},
	}
	h := newACPHarness(t, fac)
	initialize(t, h)
	if err := h.send("session/load", 3, loadParams(t, h, "sess-load-tool")); err != nil {
		t.Fatal(err)
	}
	var sawCall, sawResult bool
	for {
		msg := h.recv(t)
		if msg.Method == "session/update" {
			var env updateEnvelope
			if err := json.Unmarshal(msg.Params, &env); err != nil {
				t.Fatal(err)
			}
			var up ToolCallUpdate
			if err := json.Unmarshal(env.Update, &up); err != nil {
				continue
			}
			if up.SessionUpdate == UpdateToolCall && up.ToolCallID == "call-edit" {
				sawCall = true
			}
			if up.SessionUpdate == UpdateToolCallUpdate && up.ToolCallID == "call-edit" {
				sawResult = true
				if up.Status != StatusCompleted {
					t.Errorf("replayed tool status = %q, want completed", up.Status)
				}
				var text, diff bool
				for _, c := range up.Content {
					if c.Type == "content" && c.Content != nil && c.Content.Text == "edited" {
						text = true
					}
					if c.Type == "diff" && c.Path == "/tmp/a.txt" && c.NewText != nil && *c.NewText == "b" {
						diff = true
					}
				}
				if !text || !diff {
					t.Errorf("replayed tool content = %+v, want result text and diff", up.Content)
				}
			}
			continue
		}
		if msg.Error != nil {
			t.Fatalf("session/load returned error: %+v", msg.Error)
		}
		break
	}
	if !sawCall || !sawResult {
		t.Fatalf("replay tool call=%v result=%v, want both", sawCall, sawResult)
	}
}

// TestServer_sessionLoadUnknownSessionRejected covers the
// foreign-session-id rejection for session/load: an id the session
// store never issued fails the underlying build, and the server
// surfaces that as invalid params.
func TestServer_sessionLoadUnknownSessionRejected(t *testing.T) {
	h := newACPHarnessFactory(t, func(resumeID string) (Session, error) {
		return nil, fmt.Errorf("cannot resume session %s: session not found or has no messages", resumeID)
	})
	initialize(t, h)
	if err := h.send("session/load", 5, loadParams(t, h, "sess-ghost")); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("response = %+v, want invalid params", msg)
	}
	if !strings.Contains(msg.Error.Message, "sess-ghost") {
		t.Errorf("error should name the rejected id: %s", msg.Error.Message)
	}
	if res := h.resumes(); len(res) != 1 || res[0] != "sess-ghost" {
		t.Errorf("factory called with %v, want [sess-ghost]", res)
	}
}

// TestServer_sessionLoadMismatchedResumedSession pins the id invariant
// behind the load: the build must re-attach to the requested
// conversation. A factory that resumes a different id is rejected
// before anything replays, the half-built session is dropped (not
// left serving a conversation the client never negotiated), and the
// server stays usable for a session/new afterwards.
func TestServer_sessionLoadMismatchedResumedSession(t *testing.T) {
	built := &fakeSession{id: "sess-someone-else"}
	h := newACPHarnessFactory(t, func(resumeID string) (Session, error) {
		return built, nil
	})
	initialize(t, h)
	if err := h.send("session/load", 8, loadParams(t, h, "sess-requested")); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Method == "session/update" {
		t.Fatalf("replay update streamed before the rejection: %v", msg)
	}
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("response = %+v, want invalid params", msg)
	}
	for _, id := range []string{"sess-someone-else", "sess-requested"} {
		if !strings.Contains(msg.Error.Message, id) {
			t.Errorf("error should name %q: %s", id, msg.Error.Message)
		}
	}
	if built.closedCount() == 0 {
		t.Error("mismatched resumed session must be dropped after the rejection")
	}

	// The dropped build must not wedge the server: a session/new
	// proceeds normally.
	if got := newSession(t, h); got != "sess-someone-else" {
		t.Errorf("session/new after rejection returned %q, want sess-someone-else", got)
	}
}

// TestServer_sessionLoadSecondSessionAllowed covers the multi-session
// model: a second, independent conversation can be loaded while the
// first stays live.
func TestServer_sessionLoadSecondSessionAllowed(t *testing.T) {
	h := newACPHarnessFactory(t, func(resumeID string) (Session, error) {
		if resumeID == "" {
			return &fakeSession{id: "sess-new"}, nil
		}
		return &fakeSession{id: resumeID}, nil
	})
	initialize(t, h)
	if id := newSession(t, h); id != "sess-new" {
		t.Fatalf("session/new returned %q, want sess-new", id)
	}
	if err := h.send("session/load", 6, loadParams(t, h, "sess-other")); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("second load returned error: %+v", msg.Error)
	}
	assertLoadResultMode(t, msg.Result, SessionModeBuild)
	if res := h.resumes(); len(res) != 2 || res[0] != "" || res[1] != "sess-other" {
		t.Errorf("factory calls = %v, want [\"\", \"sess-other\"]", res)
	}
}

// TestServer_sessionLoadSameIdReplaysAgain covers a client reloading
// the id it already established: the live conversation is replayed
// again (a load request must stream the full conversation before its
// response), answered with {}, and no second factory build happens.
func TestServer_sessionLoadSameIdReplaysAgain(t *testing.T) {
	fac := &fakeSession{
		id: "sess-live",
		history: []types.Message{
			{Role: "user", Content: "earlier question"},
			{Role: "assistant", Content: "earlier answer"},
		},
	}
	h := newACPHarness(t, fac)
	initialize(t, h)
	id := newSession(t, h)
	if id != "sess-live" {
		t.Fatalf("session/new returned %q, want sess-live", id)
	}
	if err := h.send("session/load", 7, loadParams(t, h, id)); err != nil {
		t.Fatal(err)
	}
	var replayed []string
	var resp jsonrpc.Message
	for {
		msg := h.recv(t)
		if msg.Method == "session/update" {
			replayed = append(replayed, loadProbe(t, msg.Params))
			continue
		}
		resp = msg
		break
	}
	if resp.Error != nil {
		t.Fatalf("reload returned error: %+v", resp.Error)
	}
	assertLoadResultMode(t, resp.Result, SessionModeBuild)
	want := []string{
		UpdateUserMessageChunk + ":earlier question",
		UpdateAgentMessageChunk + ":earlier answer",
	}
	if len(replayed) != len(want) {
		t.Fatalf("replayed %v, want %v", replayed, want)
	}
	for i := range want {
		if replayed[i] != want[i] {
			t.Errorf("replay[%d] = %q, want %q", i, replayed[i], want[i])
		}
	}
	if res := h.resumes(); len(res) != 1 || res[0] != "" {
		t.Errorf("factory calls = %v, want only the fresh build [\"\"]", res)
	}
}

// TestServer_unknownMethodReturns32601 mirrors the JSON-RPC requirement
// for unresolvable requests.
func TestServer_unknownMethodReturns32601(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-test"})
	if err := h.send("bogus/method", 7, ""); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeMethodNotFound {
		t.Fatalf("response = %+v, want %d method not found", msg, jsonrpc.CodeMethodNotFound)
	}
	if !strings.Contains(msg.Error.Message, "bogus/method") {
		t.Errorf("error message %q should name the method", msg.Error.Message)
	}
}

// TestServer_sessionPromptUnknownSession requires validation against
// the session id issued by session/new.
func TestServer_sessionPromptUnknownSession(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-test"})
	params := `{"sessionId":"sess_unknown","prompt":[{"type":"text","text":"hi"}]}`
	if err := h.send("session/prompt", 2, params); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != codeResourceNotFound {
		t.Fatalf("response = %+v, want %d unknown session", msg, codeResourceNotFound)
	}
}

func assertLoadResultMode(t *testing.T, raw json.RawMessage, current string) {
	t.Helper()
	var result SessionLoadResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("load result: %v", err)
	}
	assertModeConfigOption(t, result.ConfigOptions, current)
}

func assertModeConfigOption(t *testing.T, opts []SessionConfigOption, current string) {
	t.Helper()
	for _, opt := range opts {
		if opt.ID != ConfigOptionModeID {
			continue
		}
		if opt.Category != ConfigOptionCategoryMode || opt.CurrentValue != current {
			t.Errorf("mode option = %+v, want category=mode current=%s", opt, current)
		}
		ids := make(map[string]bool)
		for _, value := range opt.Options {
			if value.Value == "" || value.Name == "" {
				t.Errorf("mode value = %+v, want id/name", value)
			}
			ids[value.Value] = true
		}
		if !ids[SessionModeBuild] || !ids[SessionModePlan] {
			t.Errorf("mode values = %+v, want build and plan", opt.Options)
		}
		return
	}
	t.Fatalf("configOptions = %+v, want mode selector", opts)
}

// TestServer_modeConfigAndSetMode pins the Plan/Build selector: session/new
// advertises it as configOptions, set_mode switches the session and pushes a
// config_option_update, and unknown ids are rejected.
func TestServer_modeConfigAndSetMode(t *testing.T) {
	sess := &fakeSession{id: "sess-modes"}
	h := newACPHarness(t, sess)
	initialize(t, h)
	cwd, _ := json.Marshal(h.cwd)
	if err := h.send("session/new", 2, fmt.Sprintf(`{"cwd":%s,"mcpServers":[]}`, cwd)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	var created SessionNewResult
	if err := json.Unmarshal(msg.Result, &created); err != nil {
		t.Fatalf("session/new result: %v", err)
	}
	assertModeConfigOption(t, created.ConfigOptions, SessionModeBuild)
	if sess.Mode() != SessionModeBuild {
		t.Fatalf("fresh session mode = %q, want build", sess.Mode())
	}

	if err := h.send("session/set_mode", 4, fmt.Sprintf(`{"sessionId":%q,"modeId":"plan"}`, created.SessionID)); err != nil {
		t.Fatal(err)
	}
	modeUpdate := h.recv(t)
	if modeUpdate.Method != "session/update" || !strings.Contains(string(modeUpdate.Params), "current_mode_update") {
		t.Fatalf("set_mode current mode update = %+v", modeUpdate)
	}
	var modeEnvelope struct {
		Update CurrentModeUpdate `json:"update"`
	}
	if err := json.Unmarshal(modeUpdate.Params, &modeEnvelope); err != nil {
		t.Fatalf("current_mode_update params: %v", err)
	}
	if modeEnvelope.Update.CurrentModeID != SessionModePlan {
		t.Fatalf("current_mode_update currentModeId = %q, want plan", modeEnvelope.Update.CurrentModeID)
	}
	option := h.recv(t)
	if option.Method != "session/update" || !strings.Contains(string(option.Params), "config_option_update") {
		t.Fatalf("set_mode config option update = %+v", option)
	}
	if ack := h.recv(t); ack.Error != nil || !strings.Contains(string(ack.ID), "4") {
		t.Fatalf("set_mode ack = %+v", ack)
	}
	if sess.Mode() != SessionModePlan {
		t.Fatalf("session mode = %q, want plan", sess.Mode())
	}

	if err := h.send("session/set_mode", 5, fmt.Sprintf(`{"sessionId":%q,"modeId":"bogus"}`, created.SessionID)); err != nil {
		t.Fatal(err)
	}
	rejected := h.recv(t)
	if rejected.Error == nil || rejected.Error.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("unknown mode response = %+v, want invalid params", rejected)
	}
	if sess.Mode() != SessionModePlan {
		t.Fatalf("rejected mode switched the session to %q", sess.Mode())
	}
}

// TestServer_setModeSameModeIsSilent keeps the ack fast when the client
// echoes the mode it already has.
func TestServer_setModeSameModeIsSilent(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-test"})
	initialize(t, h)
	sid := newSession(t, h)
	if err := h.send("session/set_mode", 4, fmt.Sprintf(`{"sessionId":%q,"modeId":"build"}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error != nil || msg.Method == "session/update" {
		t.Fatalf("set_mode same mode = %+v, want plain ack", msg)
	}
}

// TestServer_setAgentSwitchesAddressedSession pins the semantics: set_agent
// switches the ADDRESSED session's persona, validates the name against the
// persona registry (a miss is invalid params), and answers the effective
// persona plus its read-only posture.
func TestServer_setAgentSwitchesAddressedSession(t *testing.T) {
	sess := &fakeSession{id: "sess-agent"}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/set_agent", 4, fmt.Sprintf(`{"sessionId":%q,"agent":"plan"}`, sid)); err != nil {
		t.Fatal(err)
	}
	// A real switch pushes config_option_update (the agent selector
	// moved) before the response — same ordering as set_mode.
	option := h.recv(t)
	if option.Method != "session/update" || !strings.Contains(string(option.Params), "config_option_update") {
		t.Fatalf("expected config_option_update on a persona switch, got %+v", option)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("set_agent error: %+v", msg.Error)
	}
	var result SetAgentResult
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatalf("set_agent result: %v", err)
	}
	// The persona no longer implies read-only (decouple-persona-
	// mode-approval): the result reports the session's mode axis, which
	// an agent switch does not touch.
	if result.Persona != "plan" || result.ReadOnly {
		t.Fatalf("set_agent result = %+v, want persona plan, full (axes independent)", result)
	}
	if sess.PersonaName() != "plan" || sess.Mode() != SessionModeBuild {
		t.Fatalf("session persona/mode = %q/%q, want plan/build", sess.PersonaName(), sess.Mode())
	}

	// The mode axis is set through session/set_mode, independently. The
	// current_mode_update lands first, then the config_option_update.
	if err := h.send("session/set_mode", 6, fmt.Sprintf(`{"sessionId":%q,"modeId":"plan"}`, sid)); err != nil {
		t.Fatal(err)
	}
	modeUpdate := h.recv(t)
	if modeUpdate.Method != "session/update" || !strings.Contains(string(modeUpdate.Params), "current_mode_update") {
		t.Fatalf("expected current_mode_update on a mode switch, got %+v", modeUpdate)
	}
	option = h.recv(t)
	if option.Method != "session/update" || !strings.Contains(string(option.Params), "config_option_update") {
		t.Fatalf("expected config_option_update on a mode switch, got %+v", option)
	}
	msg = h.recv(t)
	if msg.Error != nil {
		t.Fatalf("set_mode error: %+v", msg.Error)
	}
	if sess.Mode() != SessionModePlan {
		t.Fatalf("after set_mode plan, mode = %q; want plan", sess.Mode())
	}

	// A miss is invalid params and leaves the session untouched.
	if err := h.send("session/set_agent", 5, fmt.Sprintf(`{"sessionId":%q,"agent":"ghost"}`, sid)); err != nil {
		t.Fatal(err)
	}
	rejected := h.recv(t)
	if rejected.Error == nil || rejected.Error.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("unknown agent response = %+v, want invalid params", rejected)
	}
	if sess.PersonaName() != "plan" {
		t.Fatalf("rejected agent switched the session to %q", sess.PersonaName())
	}
}

// TestServer_promptRespondsWhenTurnEnds is the core ACP lifecycle
// check: the session/prompt request stays open for the whole turn and
// is answered with a stopReason, with streamed updates arriving first.
func TestServer_promptRespondsWhenTurnEnds(t *testing.T) {
	sess := &fakeSession{id: "sess-test"}
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		// Simulate the loop: stream a chunk, then complete.
		sess.currentView().HandleEvent(&agent.TokenDeltaEvent{Text: "working..."})
		return "done", false, nil
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"do a thing"}]}`, sid)); err != nil {
		t.Fatal(err)
	}

	// First: the streamed update.
	var sawChunk, sawStop bool
	for i := 0; i < 8; i++ {
		msg := h.recv(t)
		if msg.Method != "session/update" {
			if len(msg.ID) > 0 && msg.Error == nil {
				var result PromptResult
				if err := json.Unmarshal(msg.Result, &result); err != nil {
					t.Fatalf("prompt result: %v", err)
				}
				if sawChunk && result.StopReason == StopEndTurn {
					sawStop = true
				}
				if !sawChunk {
					t.Fatal("prompt response arrived before any streamed update")
				}
				return // exactly the ordering we want
			}
			t.Fatalf("unexpected message: %+v", msg)
		}
		var env updateEnvelope
		if err := json.Unmarshal(msg.Params, &env); err != nil {
			t.Fatalf("session/update params: %v", err)
		}
		var up struct {
			SessionUpdate string `json:"sessionUpdate"`
		}
		if err := json.Unmarshal(env.Update, &up); err != nil {
			t.Fatalf("update discriminant: %v", err)
		}
		switch up.SessionUpdate {
		case UpdateAgentMessageChunk:
			sawChunk = true
		case "stop_reason":
			t.Fatal("stop_reason must be a session/prompt response, not a session/update variant")
		}
	}
	t.Fatalf("never reached the prompt response (chunk=%v stop=%v)", sawChunk, sawStop)
}

// TestServer_promptStopReasonMaxTurnRequests covers both budget ends: a
// turn that produced text only after the soft cap stripped tools, and a
// hard iteration-limit error. Both must answer max_turn_requests so the
// client can offer a continuation instead of treating the turn as done.
func TestServer_promptStopReasonMaxTurnRequests(t *testing.T) {
	tests := []struct {
		name string
		sess *fakeSession
	}{
		{
			name: "soft cap stripped tools",
			sess: &fakeSession{
				id:              "sess-test",
				budgetExhausted: true,
				prompt: func(ctx context.Context, prompt string) (string, bool, error) {
					return "I was about to keep going", false, nil
				},
			},
		},
		{
			name: "iteration limit",
			sess: &fakeSession{
				id: "sess-test",
				prompt: func(ctx context.Context, prompt string) (string, bool, error) {
					return "", false, agent.MaxIterationsError{MaxIter: 5}
				},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newACPHarness(t, tc.sess)
			initialize(t, h)
			sid := newSession(t, h)

			if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"do a thing"}]}`, sid)); err != nil {
				t.Fatal(err)
			}
			msg := h.recv(t)
			if msg.Error != nil {
				t.Fatalf("prompt produced an RPC error, want stopReason max_turn_requests: %+v", msg)
			}
			var result PromptResult
			if err := json.Unmarshal(msg.Result, &result); err != nil {
				t.Fatalf("prompt result: %v (raw=%s)", err, msg.Result)
			}
			if result.StopReason != StopMaxTurnRequests {
				t.Fatalf("stopReason = %q, want %q", result.StopReason, StopMaxTurnRequests)
			}
		})
	}
}

// TestServer_promptStopReasonMaxTokens pins the length-truncation
// mapping: a turn whose provider finish reason was "length" (the
// output-token budget cut the response) answers max_tokens, not
// end_turn, so a client can offer a retry with a higher budget. Any
// other finish reason keeps the ordinary end_turn answer.
func TestServer_promptStopReasonMaxTokens(t *testing.T) {
	tests := []struct {
		name     string
		finish   string
		wantStop string
	}{
		{"length maps to max_tokens", "length", StopMaxTokens},
		{"stop stays end_turn", "stop", StopEndTurn},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sess := &fakeSession{
				id:           "sess-test",
				finishReason: tc.finish,
				prompt: func(ctx context.Context, prompt string) (string, bool, error) {
					return "cut off mid-senten", false, nil
				},
			}
			h := newACPHarness(t, sess)
			initialize(t, h)
			sid := newSession(t, h)
			if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"write a novel"}]}`, sid)); err != nil {
				t.Fatal(err)
			}
			msg := h.recv(t)
			if msg.Error != nil {
				t.Fatalf("prompt produced an RPC error, want stopReason %s: %+v", tc.wantStop, msg.Error)
			}
			var result PromptResult
			if err := json.Unmarshal(msg.Result, &result); err != nil {
				t.Fatalf("prompt result: %v (raw=%s)", err, msg.Result)
			}
			if result.StopReason != tc.wantStop {
				t.Fatalf("stopReason = %q, want %q", result.StopReason, tc.wantStop)
			}
		})
	}
}

// TestServer_promptRespondsCancelled covers cancel-while-running: the
// client sends session/cancel mid-turn and the held-open request
// answers cancelled (not an RPC error).
func TestServer_promptRespondsCancelled(t *testing.T) {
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
	if err := h.send("session/cancel", nil, fmt.Sprintf(`{"sessionId":%q}`, sid)); err != nil {
		t.Fatal(err)
	}

	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("cancel produced an RPC error response, want stopReason cancelled: %+v", msg)
	}
	var result PromptResult
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatalf("cancel result: %v (raw=%s)", err, msg.Result)
	}
	if result.StopReason != StopCancelled {
		t.Fatalf("stopReason = %q, want cancelled", result.StopReason)
	}
}

// TestServer_readerStaysResponsiveWhilePromptRuns proves the dispatch
// loop is not blocked by an in-flight turn (a control-plane request is
// answered immediately).
func TestServer_promptRelatedSetModeResponsive(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	sess := &fakeSession{
		id: "sess-test",
		prompt: func(ctx context.Context, prompt string) (string, bool, error) {
			close(started)
			<-release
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

	// This real mode switch must be answered while the prompt is still held
	// open; the update notification precedes the response.
	if err := h.send("session/set_mode", 4, fmt.Sprintf(`{"sessionId":%q,"modeId":"plan"}`, sid)); err != nil {
		t.Fatal(err)
	}
	modeUpdate := h.recv(t)
	if modeUpdate.Method != "session/update" || !strings.Contains(string(modeUpdate.Params), "current_mode_update") {
		t.Fatalf("expected current_mode_update while prompt in flight, got %+v", modeUpdate)
	}
	option := h.recv(t)
	if option.Method != "session/update" || !strings.Contains(string(option.Params), "config_option_update") {
		t.Fatalf("expected config_option_update while prompt in flight, got %+v", option)
	}
	ack := h.recv(t)
	if !(ack.Error == nil && len(ack.ID) > 0 && strings.Contains(string(ack.ID), "4")) {
		t.Fatalf("expected set_mode ack id=4 while prompt in flight, got %+v", ack)
	}
	if sess.Mode() != SessionModePlan {
		t.Fatalf("mode = %q, want plan", sess.Mode())
	}
	close(release)
	h.recv(t) // the prompt response, eventually
}

// TestServer_secondPromptWhileBusyRejections guards the held-open
// contract: a second session/prompt before the first responds is a
// busy error, silently cancelling the first.
func TestServer_secondPromptWhileBusy(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	sess := &fakeSession{
		id: "sess-test",
		prompt: func(ctx context.Context, prompt string) (string, bool, error) {
			close(started)
			<-release
			return "", false, ctx.Err()
		},
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"first"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	<-started

	if err := h.send("session/prompt", 4, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"second"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	// Drain until the busy error lands.
	var busy *jsonrpc.Error
	for i := 0; i < 8 && busy == nil; i++ {
		msg := h.recv(t)
		if msg.Error != nil {
			busy = msg.Error
		}
	}
	if busy == nil || busy.Code != codeBusy {
		t.Fatalf("expected codeBusy error response, got %+v", busy)
	}
	close(release)
}

// TestResolveMCPRefsResolvesCommands covers clients that send a bare
// executable name or a cwd-relative path instead of the absolute path
// the spec asks for.
func TestResolveMCPRefsResolvesCommands(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH")
	}
	refs, err := resolveMCPRefs([]McpServerRef{{Name: "bare", Command: "go"}}, t.TempDir())
	if err != nil {
		t.Fatalf("bare command: %v", err)
	}
	if !filepath.IsAbs(refs[0].Command) {
		t.Errorf("bare command = %q, want absolute", refs[0].Command)
	}
	if _, err := os.Stat(refs[0].Command); err != nil {
		t.Errorf("resolved command does not exist: %v", err)
	}

	cwd := t.TempDir()
	local := filepath.Join(cwd, "tool.exe")
	if err := os.WriteFile(local, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	refs, err = resolveMCPRefs([]McpServerRef{{Name: "local", Command: "./tool.exe"}}, cwd)
	if err != nil {
		t.Fatalf("relative command: %v", err)
	}
	if refs[0].Command != local {
		t.Errorf("relative command = %q, want %q", refs[0].Command, local)
	}

	if _, err := resolveMCPRefs([]McpServerRef{{Name: "missing", Command: "definitely-not-on-path-xyz"}}, cwd); err == nil {
		t.Error("missing bare command should fail")
	}
}

// TestServer_sessionNewRequiresAbsoluteCwd pins the ACP cwd rules: a
// missing or relative cwd is invalid params, not a silent fallback to
// the process directory.
func TestServer_sessionNewRequiresAbsoluteCwd(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-test"})
	initialize(t, h)
	for i, params := range []string{
		`{"mcpServers":[]}`,
		`{"cwd":"relative/dir","mcpServers":[]}`,
	} {
		if err := h.send("session/new", i+2, params); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("%s: response = %+v, want invalid params", params, msg)
		}
	}
}

// TestServer_parseErrorRepliesWithNullID covers JSON-RPC 2.0's parse
// error contract and keeps the connection usable.
func TestServer_parseErrorRepliesWithNullID(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-test"})
	if _, err := io.WriteString(h.inW, "{not json\n"); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeParseError {
		t.Fatalf("response = %+v, want parse error", msg)
	}
	if string(msg.ID) != "null" {
		t.Fatalf("parse error id = %s, want null", msg.ID)
	}
	initialize(t, h)
}

// TestServer_invalidRequestRepliesWith32600 covers a request with no
// method.
func TestServer_invalidRequestRepliesWith32600(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-test"})
	if err := h.send("", 9, ""); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidRequest {
		t.Fatalf("response = %+v, want invalid request", msg)
	}
}

// TestServer_emptyPromptRejected keeps empty prompt blocks out.
func TestServer_emptyPromptRejected(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-test"})
	initialize(t, h)
	sid := newSession(t, h)
	if err := h.send("session/prompt", 5, fmt.Sprintf(`{"sessionId":%q,"prompt":[]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("response = %+v, want %d empty prompt", msg, jsonrpc.CodeInvalidParams)
	}
}

// recvRequest waits for a specific server-initiated request, skipping
// session/update notifications (a permission request is preceded by the
// pending tool_call it belongs to).
func (h *acpHarness) recvRequest(t *testing.T, method string) jsonrpc.Message {
	t.Helper()
	for i := 0; i < 8; i++ {
		msg := h.recv(t)
		if msg.Method == method {
			return msg
		}
	}
	t.Fatalf("did not receive %s", method)
	return jsonrpc.Message{}
}

// reply sends a client response for a server-initiated request.
func (h *acpHarness) reply(id json.RawMessage, result any) error {
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	out, err := json.Marshal(jsonrpc.Message{JSONRPC: "2.0", ID: id, Result: data})
	if err != nil {
		return err
	}
	_, err = io.WriteString(h.inW, string(out)+"\n")
	return err
}

// replyError sends a client error response for a server-initiated request.
func (h *acpHarness) replyError(id json.RawMessage, code int, message string) error {
	out, err := json.Marshal(jsonrpc.Message{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &jsonrpc.Error{Code: code, Message: message},
	})
	if err != nil {
		return err
	}
	_, err = io.WriteString(h.inW, string(out)+"\n")
	return err
}

// TestServer_permissionAllow drives the request_permission bridge: the
// approval callback suspends the run, the request reaches the client,
// and the routed response decides.
func TestServer_permissionAllow(t *testing.T) {
	sess := &fakeSession{id: "sess-test"}
	var granted bool
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		granted = sess.approveCall("bash", `{"command":"ls"}`)
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"exec something"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	announced := h.recv(t)
	if announced.Method != "session/update" {
		t.Fatalf("expected the pending tool_call update first, got %+v", announced)
	}
	var announcedEnv updateEnvelope
	if err := json.Unmarshal(announced.Params, &announcedEnv); err != nil {
		t.Fatalf("announce envelope: %v", err)
	}
	var announcedCall ToolCallUpdate
	if err := json.Unmarshal(announcedEnv.Update, &announcedCall); err != nil {
		t.Fatalf("announce update: %v", err)
	}
	if announcedCall.SessionUpdate != UpdateToolCall || announcedCall.ToolCallID != "call-1" || announcedCall.Status != StatusPending {
		t.Fatalf("pending tool_call = %+v, want tool_call call-1 pending", announcedCall)
	}

	msg := h.recvRequest(t, "session/request_permission")
	var params RequestPermissionParams
	if err := json.Unmarshal(msg.Params, &params); err != nil {
		t.Fatalf("request_permission params: %v", err)
	}
	if params.ToolCall.ToolCallID != "call-1" || params.ToolCall.Title == "" {
		t.Fatalf("permission request must reuse the call id: %+v", params.ToolCall)
	}
	if len(params.Options) == 0 {
		t.Fatal("permission request missing options")
	}
	// Reply selecting allow-once, echoing the exact id.
	if err := h.reply(msg.ID, map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": "allow-once"},
	}); err != nil {
		t.Fatal(err)
	}
	// Then the prompt response must arrive.
	for i := 0; i < 8; i++ {
		msg = h.recv(t)
		if msg.Method == "" && msg.Error == nil {
			var result PromptResult
			if err := json.Unmarshal(msg.Result, &result); err == nil && result.StopReason == StopEndTurn {
				if !granted {
					t.Fatal("client allowed the tool but the session saw a denial")
				}
				return
			}
		}
	}
	t.Fatal("prompt never completed after allowance")
}

// TestServer_permissionDenyRejected checks the refusal path: the
// session sees deny and the client sees a failed tool_call_update for
// the pending row.
func TestServer_permissionDenyRejected(t *testing.T) {
	sess := &fakeSession{id: "sess-test"}
	var granted bool
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		granted = sess.approveCall("bash", `{"command":"rm -rf"}`)
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"exec something"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recvRequest(t, "session/request_permission")
	if err := h.reply(msg.ID, map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": "reject-once"},
	}); err != nil {
		t.Fatal(err)
	}
	var sawFailed bool
	for i := 0; i < 8; i++ {
		msg = h.recv(t)
		if msg.Method == "session/update" {
			var env updateEnvelope
			if err := json.Unmarshal(msg.Params, &env); err != nil {
				continue
			}
			var up ToolCallUpdate
			if err := json.Unmarshal(env.Update, &up); err == nil &&
				up.Status == StatusFailed && up.ToolCallID == "call-1" {
				sawFailed = true
			}
		}
		if msg.Method == "" && sawFailed {
			return
		}
	}
	t.Fatalf("denial did not surface a failed tool_call_update (granted=%v)", granted)
}

// TestServer_permissionTimeoutDenies checks the bounded wait: no reply,
// the callback denies and the turn still completes.
func TestServer_permissionTimeoutDenies(t *testing.T) {
	sess := &fakeSession{id: "sess-test"}
	var granted bool
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		granted = sess.approveCall("bash", `{"command":"ls"}`)
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"exec something"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	_ = h.recvRequest(t, "session/request_permission")
	for i := 0; i < 8; i++ {
		msg := h.recv(t)
		if msg.Method == "" && msg.Error == nil {
			var result PromptResult
			if err := json.Unmarshal(msg.Result, &result); err == nil && result.StopReason == StopEndTurn {
				if granted {
					t.Fatal("unanswered permission request must deny")
				}
				return
			}
		}
	}
	t.Fatal("turn never completed after permission timeout")
}

// TestServer_sessionCloseOnEOF verifies the server tears the underlying
// session down when the client closes stdin.
func TestServer_sessionCloseOnEOF(t *testing.T) {
	sess := &fakeSession{id: "sess-test"}
	h := newACPHarness(t, sess)
	initialize(t, h)
	_ = newSession(t, h)

	// Closing the input pipe: the run goroutine sees EOF, cancels the
	// run, and closes the session.
	h.done()
	// The harness cancels the server context too; wait a moment for
	// teardown to land.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		sess.mu.Lock()
		closed := sess.closed
		sess.mu.Unlock()
		if closed > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("session was never closed after stdin EOF")
}

// TestServer_multimodalPromptBlocksDelivered pins the Phase 7 multimodal
// surface: image and audio prompt blocks reach the session's parts seam
// (never dropped to a placeholder), the text member carries the real
// instruction, and the transcript text carries the placeholder marker.
func TestServer_multimodalPromptBlocksDelivered(t *testing.T) {
	for _, tc := range []struct {
		name  string
		block string
		check func(t *testing.T, prompt string, parts []types.ContentPart)
	}{
		{
			name:  "image",
			block: `{"type":"image","data":"AAAA","mimeType":"image/png"}`,
			check: func(t *testing.T, prompt string, parts []types.ContentPart) {
				if len(parts) != 2 || parts[0].Type != "text" || parts[1].Type != "image" {
					t.Fatalf("parts = %+v, want text+image", parts)
				}
				if parts[1].Data != "AAAA" || parts[1].MimeType != "image/png" {
					t.Errorf("image part = %+v", parts[1])
				}
				if parts[0].Text != "describe this" {
					t.Errorf("text member = %q", parts[0].Text)
				}
				if !strings.Contains(prompt, "[image: image/png]") {
					t.Errorf("transcript text %q lacks the placeholder marker", prompt)
				}
			},
		},
		{
			name:  "audio",
			block: `{"type":"audio","data":"AAAA","mimeType":"audio/wav"}`,
			check: func(t *testing.T, prompt string, parts []types.ContentPart) {
				if len(parts) != 2 || parts[1].Type != "audio" || parts[1].Data != "AAAA" || parts[1].MimeType != "audio/wav" {
					t.Fatalf("parts = %+v, want text+audio payload", parts)
				}
				if !strings.Contains(prompt, "[audio: audio/wav]") {
					t.Errorf("transcript text %q lacks the placeholder marker", prompt)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotPrompt string
			var gotParts []types.ContentPart
			sess := &fakeSession{id: "sess-test"}
			sess.promptParts = func(_ context.Context, prompt string, parts []types.ContentPart) (string, bool, error) {
				gotPrompt = prompt
				gotParts = parts
				return "ok", false, nil
			}
			h := newACPHarness(t, sess)
			initialize(t, h)
			sid := newSession(t, h)
			params := fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"describe this"},%s]}`, sid, tc.block)
			if err := h.send("session/prompt", 6, params); err != nil {
				t.Fatal(err)
			}
			msg := h.recv(t)
			if msg.Error != nil {
				t.Fatalf("%s prompt rejected: %+v", tc.name, msg.Error)
			}
			tc.check(t, gotPrompt, gotParts)
		})
	}
}

// TestServer_multimodalPromptBlocksValidated pins the honesty rule: a
// media block missing its payload is refused as invalid params instead
// of being silently dropped to a placeholder.
func TestServer_multimodalPromptBlocksValidated(t *testing.T) {
	for _, tc := range []struct {
		name  string
		block string
		want  string
	}{
		{"image without data or uri", `{"type":"image","mimeType":"image/png"}`, "neither data nor uri"},
		{"audio without data", `{"type":"audio","mimeType":"audio/wav"}`, "no data"},
		{"audio without mimeType", `{"type":"audio","data":"AAAA"}`, "no mimeType"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newACPHarness(t, &fakeSession{id: "sess-test"})
			initialize(t, h)
			sid := newSession(t, h)
			params := fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"hi"},%s]}`, sid, tc.block)
			if err := h.send("session/prompt", 6, params); err != nil {
				t.Fatal(err)
			}
			msg := h.recv(t)
			if msg.Error == nil || msg.Error.Code != jsonrpc.CodeInvalidParams {
				t.Fatalf("prompt response = %+v, want invalid params", msg)
			}
			if !strings.Contains(msg.Error.Message, tc.want) {
				t.Errorf("error %q does not say %q", msg.Error.Message, tc.want)
			}
		})
	}
}

func TestServer_unknownPromptBlockPreserved(t *testing.T) {
	var got string
	sess := &fakeSession{id: "sess-test"}
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		got = prompt
		return "ok", false, nil
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)
	params := fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"future_block","text":"x"},{"type":"text","text":"explain"}]}`, sid)
	if err := h.send("session/prompt", 6, params); err != nil {
		t.Fatal(err)
	}
	if msg := h.recv(t); msg.Error != nil {
		t.Fatalf("unknown block rejected: %+v", msg.Error)
	}
	if !strings.Contains(got, "unsupported content block: future_block") || !strings.Contains(got, "explain") {
		t.Fatalf("prompt = %q, want forward-compatible label and text", got)
	}
}

// TestServer_resourceLinkPromptPreserved verifies non-text prompt
// blocks are not dropped silently (ACP baseline supports resource_link).
func TestServer_resourceLinkPromptPreserved(t *testing.T) {
	var got string
	sess := &fakeSession{
		id: "sess-test",
		prompt: func(_ context.Context, prompt string) (string, bool, error) {
			got = prompt
			return "ok", false, nil
		},
	}
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)
	if err := h.send("session/prompt", 6, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"resource_link","uri":"file:///x/y.ts","name":"y.ts"},{"type":"text","text":"explain"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("resource_link prompt rejected: %+v", msg)
	}
	if !strings.Contains(got, "file:///x/y.ts") || !strings.Contains(got, "explain") {
		t.Fatalf("prompt lost content: %q", got)
	}
}

// TestServer_questionAutoAnswer (control-plane policy lives behind the
// question tool; a full integration is in cmd/yaah tests).
func TestServer_autoAnswerDefaultsOn(t *testing.T) {
	s := NewServer(func(BuildOptions) (Session, error) { return &fakeSession{id: "sess-test"}, nil }, "t", nil, nil)
	if !s.AutoAnswerQuestions || !s.AutoContinue {
		t.Fatal("defaults must enable auto-answer/auto-continue")
	}
}

// TestServer_permissionAlwaysKindsOffered checks the decision menu:
// all four option kinds (allow/reject × once/always) are offered so
// rendering clients enable their "Always for <tool>" buttons.
func TestServer_permissionAlwaysKindsOffered(t *testing.T) {
	sess := &fakeSession{id: "sess-test"}
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		_ = sess.approveCall("bash", `{"command":"ls"}`)
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"exec"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recvRequest(t, "session/request_permission")
	var params RequestPermissionParams
	if err := json.Unmarshal(msg.Params, &params); err != nil {
		t.Fatalf("request_permission params: %v", err)
	}
	kinds := make([]string, 0, len(params.Options))
	for _, o := range params.Options {
		kinds = append(kinds, o.Kind)
		if o.OptionID == "" || o.Name == "" {
			t.Fatalf("option missing id/name: %+v", o)
		}
	}
	want := []string{PermAllowOnce, PermAllowAlways, PermRejectOnce, PermRejectAlways}
	if fmt.Sprint(kinds) != fmt.Sprint(want) {
		t.Fatalf("option kinds = %v, want %v", kinds, want)
	}
	if err := h.reply(msg.ID, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}); err != nil {
		t.Fatal(err)
	}
}

// TestServer_permissionAlwaysRemembers checks that allow_always
// suppresses the next request for the same tool within the session:
// two approveCall rounds produce exactly one permission request.
func TestServer_permissionAlwaysRemembers(t *testing.T) {
	sess := &fakeSession{id: "sess-test"}
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		g1 := sess.approveCall("bash", `{"command":"first"}`)
		g2 := sess.approveCall("bash", `{"command":"second"}`)
		if !g1 || !g2 {
			t.Errorf("both calls must be granted, got %v/%v", g1, g2)
		}
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"exec twice"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recvRequest(t, "session/request_permission")
	if err := h.reply(msg.ID, map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": "allow-always"},
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		msg = h.recv(t)
		if msg.Method == "session/request_permission" {
			t.Fatal("always-allow must suppress the second permission request")
		}
		if msg.Method == "" && msg.Error == nil {
			var result PromptResult
			if err := json.Unmarshal(msg.Result, &result); err == nil && result.StopReason == StopEndTurn {
				return
			}
		}
	}
	t.Fatal("prompt never completed")
}

// TestServer_permissionAlwaysDowngradesSensitiveResource checks the
// credential carve-out (yaah-x6vi.7): an allow-always for a secrets
// target behaves as allow-once — the session memory does not remember
// it, the SaveApproval seam is never offered the row, and the next
// read of the same file re-asks.
func TestServer_permissionAlwaysDowngradesSensitiveResource(t *testing.T) {
	sess := &fakeSession{id: "sess-test"}
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		g1 := sess.approveCall("read", `{"filePath":"deploy/.env"}`)
		g2 := sess.approveCall("read", `{"filePath":"deploy/.env"}`)
		if !g1 || !g2 {
			t.Errorf("both calls must be granted, got %v/%v", g1, g2)
		}
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)

	var saves int
	savesMu := sync.Mutex{}
	h.server.SaveApproval = func(cwd, tool, resource string) error {
		savesMu.Lock()
		saves++
		savesMu.Unlock()
		return nil
	}

	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"read twice"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recvRequest(t, "session/request_permission")
	if err := h.reply(msg.ID, map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": "allow-always"},
	}); err != nil {
		t.Fatal(err)
	}
	// The second read must re-ask: the carve-out downgraded the first
	// answer to allow-once, so no memory and no saved row apply.
	msg = h.recvRequest(t, "session/request_permission")
	if err := h.reply(msg.ID, map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": "allow-once"},
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		msg = h.recv(t)
		if msg.Method == "session/request_permission" {
			t.Fatal("a sensitive resource must never stop asking after allow-always")
		}
		if msg.Method == "" && msg.Error == nil {
			var result PromptResult
			if err := json.Unmarshal(msg.Result, &result); err == nil && result.StopReason == StopEndTurn {
				savesMu.Lock()
				n := saves
				savesMu.Unlock()
				if n != 0 {
					t.Fatalf("SaveApproval called %d times for a sensitive resource, want 0", n)
				}
				return
			}
		}
	}
	t.Fatal("prompt never completed")
}

// TestServer_permissionSessionMemoryDoesNotLiftSensitiveResource checks the
// other half of the carve-out (yaah-x6vi.7): the session's allow-always
// memory is keyed by tool name only, so an "always" granted for an ordinary
// file must not lift a later ask for a secrets file taken through the same
// tool.
func TestServer_permissionSessionMemoryDoesNotLiftSensitiveResource(t *testing.T) {
	sess := &fakeSession{id: "sess-test"}
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		// The first call is an ordinary file: allow-always is remembered
		// for "edit". The second names a secrets file with the same tool
		// and must still ask.
		g1 := sess.approveCall("edit", `{"filePath":"/repo/a.go"}`)
		g2 := sess.approveCall("edit", `{"filePath":"/repo/.env"}`)
		if !g1 || !g2 {
			t.Errorf("both calls must be granted, got %v/%v", g1, g2)
		}
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)

	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"edit twice"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recvRequest(t, "session/request_permission")
	if err := h.reply(msg.ID, map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": "allow-always"},
	}); err != nil {
		t.Fatal(err)
	}
	// The sensitive call must ask again despite the "always" above.
	msg = h.recvRequest(t, "session/request_permission")
	if err := h.reply(msg.ID, map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": "allow-once"},
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		msg = h.recv(t)
		if msg.Method == "session/request_permission" {
			t.Fatal("a sensitive resource must not be lifted by session memory")
		}
		if msg.Method == "" && msg.Error == nil {
			var result PromptResult
			if err := json.Unmarshal(msg.Result, &result); err == nil && result.StopReason == StopEndTurn {
				return
			}
		}
	}
	t.Fatal("prompt never completed")
}

// TestServer_permissionRejectAlwaysDenies checks that allow-always on a
// reject auto-denies the next call for that tool without a second request,
// and a different tool still gets asked.
func TestServer_permissionRejectAlwaysDenies(t *testing.T) {
	sess := &fakeSession{id: "sess-test"}
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		d1 := !sess.approveCall("bash", `{"command":"first"}`)
		d2 := !sess.approveCall("bash", `{"command":"second"}`)
		g3 := sess.approveCall("edit", `{"filePath":"/repo/a.go"}`)
		if !d1 || !d2 || !g3 {
			t.Errorf("bash must be denied twice, edit granted, got %v/%v/%v", d1, d2, g3)
		}
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"exec"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recvRequest(t, "session/request_permission")
	if err := h.reply(msg.ID, map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": "reject-always"},
	}); err != nil {
		t.Fatal(err)
	}
	// The edit call (never remembered) must still promote one request.
	for i := 0; i < 16; i++ {
		msg = h.recv(t)
		if msg.Method == "session/request_permission" {
			var params RequestPermissionParams
			_ = json.Unmarshal(msg.Params, &params)
			if params.ToolCall.Name != "edit" {
				t.Fatalf("request for remembered tool: %+v", params.ToolCall)
			}
			if err := h.reply(msg.ID, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": "allow-once"}}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if msg.Method == "" && msg.Error == nil {
			var result PromptResult
			if err := json.Unmarshal(msg.Result, &result); err == nil && result.StopReason == StopEndTurn {
				return
			}
		}
	}
	t.Fatal("prompt never completed")
}

// TestServer_questionElicitation drives the question-tool path when the
// client advertises elicitation.form: the modal arrives as
// elicitation/create, the chosen label reaches the session, and a
// second (headless) session on an unadvertising client auto-answers.
func TestServer_questionElicitation(t *testing.T) {
	reg := tools.NewEmptyRegistry()
	qt := &tools.QuestionTool{}
	reg.Register(qt)
	sess := &fakeSession{id: "sess-test", reg: reg}
	var answer string
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		reg := sess.ToolReg()
		qt := reg.Get("question").(*tools.QuestionTool)
		if qt.Handler() == nil {
			t.Fatal("question tool handler not installed")
		}
		answers := qt.Handler()(context.Background(), []tools.QuestionEntry{{
			Question: "which way?", Header: "Direction",
			Options: []tools.QuestionOption{{Label: "left", Description: "go left"}, {Label: "right", Description: "go right"}},
		}})
		answer = answers[0]
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	// Handshake with the form capability.
	if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{"elicitation":{"form":true}},"clientInfo":{"name":"test-client","version":"1"}}`); err != nil {
		t.Fatal(err)
	}
	h.recv(t)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"ask"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recvRequest(t, "elicitation/create")
	var ep ElicitationParams
	if err := json.Unmarshal(msg.Params, &ep); err != nil {
		t.Fatalf("elicitation params: %v", err)
	}
	if ep.Mode != ElicitationModeForm || ep.SessionID != sid || ep.Message != "Direction: which way?" {
		t.Fatalf("elicitation = %+v", ep)
	}
	var schema map[string]any
	if err := json.Unmarshal(ep.RequestedSchema, &schema); err != nil {
		t.Fatalf("requestedSchema: %v", err)
	}
	if schema["type"] != "object" {
		t.Fatalf("requestedSchema must be an object schema: %v", schema)
	}
	props, _ := schema["properties"].(map[string]any)
	if props == nil || props["answer"] == nil {
		t.Fatalf("schema missing answer property: %v", schema)
	}
	if err := h.reply(msg.ID, map[string]any{
		"action": "accept", "content": map[string]any{"answer": "right"},
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		msg = h.recv(t)
		if msg.Method == "" && msg.Error == nil {
			// The turn is over; the tool result carries the answer.
			if answer != "Direction: right" {
				t.Fatalf("answer = %q, want the chosen label", answer)
			}
			return
		}
	}
	t.Fatal("prompt never completed after elicitation")
}

// TestServer_questionAutoAnswerWithoutElicitation checks the legacy
// fallback: without the form capability the question renders as
// status prose and auto-answers with the first option.
func TestServer_questionAutoAnswerWithoutElicitation(t *testing.T) {
	reg := tools.NewEmptyRegistry()
	qt := &tools.QuestionTool{}
	reg.Register(qt)
	sess := &fakeSession{id: "sess-test", reg: reg}
	var answer string
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		qt := sess.ToolReg().Get("question").(*tools.QuestionTool)
		answer = qt.Handler()(context.Background(), []tools.QuestionEntry{{
			Question: "which way?", Header: "Direction",
			Options: []tools.QuestionOption{{Label: "left"}, {Label: "right"}},
		}})[0]
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	initialize(t, h)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"ask"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	var sawStatus bool
	for i := 0; i < 16; i++ {
		msg := h.recv(t)
		if msg.Method == "session/update" {
			var env updateEnvelope
			if err := json.Unmarshal(msg.Params, &env); err != nil {
				continue
			}
			var chunk ChunkUpdate
			if err := json.Unmarshal(env.Update, &chunk); err == nil &&
				chunk.SessionUpdate == UpdateAgentMessageChunk &&
				strings.Contains(chunk.Content.Text, "Direction") {
				sawStatus = true
			}
			continue
		}
		if msg.Method == "" && msg.Error == nil && sawStatus {
			if answer != "Direction: left"+control.UnansweredNote {
				t.Fatalf("answer = %q, want the marked first-option auto-answer", answer)
			}
			return
		}
	}
	t.Fatal("turn never completed")
}

// TestServer_questionElicitationDeclineStaysEmpty checks that a
// declined modal is recorded as an empty answer — the auto-answer
// default must not override a user who was offered the question and
// declined it.
func TestServer_questionElicitationDeclineStaysEmpty(t *testing.T) {
	reg := tools.NewEmptyRegistry()
	qt := &tools.QuestionTool{}
	reg.Register(qt)
	sess := &fakeSession{id: "sess-test", reg: reg}
	var answer string
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		qt := sess.ToolReg().Get("question").(*tools.QuestionTool)
		answer = qt.Handler()(context.Background(), []tools.QuestionEntry{{
			Question: "proceed?", Header: "Go",
			Options: []tools.QuestionOption{{Label: "yes"}, {Label: "no"}},
		}})[0]
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{"elicitation":{"form":true}}}`); err != nil {
		t.Fatal(err)
	}
	h.recv(t)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"ask"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recvRequest(t, "elicitation/create")
	if err := h.reply(msg.ID, map[string]any{"action": "decline"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		msg = h.recv(t)
		if msg.Method == "" && msg.Error == nil {
			if answer != "Go: " {
				t.Fatalf("answer = %q, want empty after decline", answer)
			}
			return
		}
	}
	t.Fatal("prompt never completed after decline")
}

// TestServer_questionElicitationObjectCapability checks the
// spec-shaped capability payload: eligibility.form arrives as the
// schema's empty capability object, exactly the shape from the ACP
// schema, and must light up the elicitation path like the boolean
// spelling does.
func TestServer_questionElicitationObjectCapability(t *testing.T) {
	reg := tools.NewEmptyRegistry()
	qt := &tools.QuestionTool{}
	reg.Register(qt)
	sess := &fakeSession{id: "sess-test", reg: reg}
	var answer string
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		qt := sess.ToolReg().Get("question").(*tools.QuestionTool)
		answer = qt.Handler()(context.Background(), []tools.QuestionEntry{{
			Question: "which way?", Header: "Direction",
			Options: []tools.QuestionOption{{Label: "left"}, {Label: "right"}},
		}})[0]
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	// The ElicitationFormCapabilities variant on the wire: {} (not a bool).
	if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{"elicitation":{"form":{},"url":{}}}}`); err != nil {
		t.Fatal(err)
	}
	h.recv(t)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"ask"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	msg := h.recvRequest(t, "elicitation/create")
	if err := h.reply(msg.ID, map[string]any{
		"action": "accept", "content": map[string]any{"answer": "left"},
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		msg = h.recv(t)
		if msg.Method == "" && msg.Error == nil {
			if answer != "Direction: left" {
				t.Fatalf("answer = %q, want the chosen label", answer)
			}
			return
		}
	}
	t.Fatal("prompt never completed after elicitation")
}

// TestServer_questionElicitationGarbageCapability checks that a
// malformed elicitation capability payload counts as not advertised
// instead of failing the initialize decode entirely.
func TestServer_questionElicitationGarbageCapability(t *testing.T) {
	reg := tools.NewEmptyRegistry()
	qt := &tools.QuestionTool{}
	reg.Register(qt)
	sess := &fakeSession{id: "sess-test", reg: reg}
	var answer string
	sess.mu.Lock()
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		qt := sess.ToolReg().Get("question").(*tools.QuestionTool)
		answer = qt.Handler()(context.Background(), []tools.QuestionEntry{{
			Question: "which way?", Header: "Direction",
			Options: []tools.QuestionOption{{Label: "left"}, {Label: "right"}},
		}})[0]
		return "done", false, nil
	}
	sess.mu.Unlock()
	h := newACPHarness(t, sess)
	if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{"elicitation":{"form":42}}}`); err != nil {
		t.Fatal(err)
	}
	h.recv(t)
	sid := newSession(t, h)

	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"ask"}]}`, sid)); err != nil {
		t.Fatal(err)
	}
	// No elicitation request may arrive; the legacy auto-answer path
	// (first option) answers the turn.
	var sawElicitation bool
	for i := 0; i < 16; i++ {
		msg := h.recv(t)
		if msg.Method == "elicitation/create" {
			sawElicitation = true
		}
		if msg.Method == "" && msg.Error == nil {
			if sawElicitation {
				t.Fatal("garbage capability must not route through elicitation")
			}
			if answer != "Direction: left"+control.UnansweredNote {
				t.Fatalf("answer = %q, want the marked auto-answered first option", answer)
			}
			return
		}
	}
	t.Fatal("turn never completed")
}

// TestServer_compactionCapabilityGated checks the full live path: a
// client advertising session.compaction gets the ID-addressed
// compaction_update / compaction_summary_chunk updates for compaction
// events emitted during a prompt turn; a client without the cap gets
// the plain text fallback.
func TestServer_compactionCapabilityGated(t *testing.T) {
	run := func(t *testing.T, initCaps string) []jsonrpc.Message {
		sess := &fakeSession{id: "sess-test"}
		sess.mu.Lock()
		sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
			sess.mu.Lock()
			v := sess.view
			sess.mu.Unlock()
			v.HandleEvent(&agent.CompactionStartedEvent{BeforeTokens: 10, TargetTokens: 4, Reason: "threshold"})
			v.HandleEvent(&agent.CompactionDoneEvent{BeforeTokens: 10, AfterTokens: 4, SavingsPct: 0.5, Method: "single", ElapsedSeconds: 2})
			return "ok", false, nil
		}
		sess.mu.Unlock()
		h := newACPHarness(t, sess)
		if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":`+initCaps+`}`); err != nil {
			t.Fatal(err)
		}
		h.recv(t)
		sid := newSession(t, h)
		if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"go"}]}`, sid)); err != nil {
			t.Fatal(err)
		}
		var updates []jsonrpc.Message
		for i := 0; i < 16; i++ {
			msg := h.recv(t)
			if msg.Method == "" && msg.Error == nil {
				break
			}
			updates = append(updates, msg)
		}
		return updates
	}

	t.Run("with cap", func(t *testing.T) {
		updates := run(t, `{"session":{"compaction":{}}}`)
		var sawUpsert, sawChunk bool
		for _, m := range updates {
			params := map[string]any{}
			if json.Unmarshal([]byte(m.Params), &params) != nil {
				continue
			}
			params, _ = params["update"].(map[string]any)
			if params == nil {
				continue
			}
			switch params["sessionUpdate"] {
			case UpdateCompaction:
				sawUpsert = true
				if params["status"] != CompactionInProgress && params["status"] != CompactionCompleted {
					t.Fatalf("upsert status = %v", params["status"])
				}
				if params["compactionId"] != "cmp-1" {
					t.Fatalf("compactionId = %v", params["compactionId"])
				}
			case UpdateCompactionSummaryChunk:
				sawChunk = true
				if params["compactionId"] != "cmp-1" {
					t.Fatalf("chunk compactionId = %v", params["compactionId"])
				}
			}
		}
		if !sawUpsert || !sawChunk {
			t.Fatalf("missed variants: upsert=%v chunk=%v in updates %v", sawUpsert, sawChunk, updates)
		}
	})

	t.Run("with cap, second turn", func(t *testing.T) {
		// The id allocator is session-lifetime: a fresh view for a new
		// prompt turn must continue the sequence, not reset to cmp-1
		// (which would patch the previous turn's card in place).
		sess := &fakeSession{id: "sess-test"}
		turns := 0
		sess.mu.Lock()
		sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
			sess.mu.Lock()
			v := sess.view
			sess.mu.Unlock()
			turns++
			v.HandleEvent(&agent.CompactionStartedEvent{BeforeTokens: turns, TargetTokens: turns, Reason: "threshold"})
			return "ok", false, nil
		}
		sess.mu.Unlock()
		h := newACPHarness(t, sess)
		if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{"session":{"compaction":{}}}}`); err != nil {
			t.Fatal(err)
		}
		h.recv(t)
		sid := newSession(t, h)
		lastID := ""
		for n := 1; n <= 2; n++ {
			if err := h.send("session/prompt", n+3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"go"}]}`, sid)); err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf("cmp-%d", n)
			for i := 0; i < 16; i++ {
				msg := h.recv(t)
				if msg.Method == "" && msg.Error == nil {
					break
				}
				if len(msg.Params) == 0 {
					continue
				}
				var params struct {
					Update json.RawMessage `json:"update"`
				}
				if json.Unmarshal([]byte(msg.Params), &params) != nil {
					continue
				}
				var upd struct {
					SessionUpdate string           `json:"sessionUpdate"`
					CompactionID  string           `json:"compactionId"`
					Summary       []map[string]any `json:"summary"`
				}
				if json.Unmarshal(params.Update, &upd) != nil || upd.SessionUpdate != UpdateCompaction {
					continue
				}
				if upd.CompactionID != want {
					t.Fatalf("turn %d card id = %v, want %v (id namespace must not reset per turn)", n, upd.CompactionID, want)
				}
				if len(upd.Summary) != 1 || upd.Summary[0]["text"] != "Compacting…" {
					t.Fatalf("turn %d summary = %v, want the readable start line", n, upd.Summary)
				}
				lastID = upd.CompactionID
			}
			if lastID != want {
				t.Fatalf("turn %d: no compaction_update with id %v observed", n, want)
			}
		}
	})

	t.Run("without cap", func(t *testing.T) {
		updates := run(t, `{}`)
		if len(updates) == 0 {
			t.Fatal("no updates were emitted; gating must not suppress the stream")
		}
		sawFallback := false
		for _, m := range updates {
			params := map[string]any{}
			if json.Unmarshal([]byte(m.Params), &params) != nil {
				continue
			}
			params, _ = params["update"].(map[string]any)
			if params == nil {
				continue
			}
			variant, _ := params["sessionUpdate"].(string)
			if variant == UpdateCompaction || variant == UpdateCompactionSummaryChunk {
				t.Fatalf("structured compaction update leaked without capability: %v", params)
			}
			if variant == UpdateAgentMessageChunk {
				content, _ := params["content"].(map[string]any)
				if text, _ := content["text"].(string); strings.HasPrefix(text, "[Compacting") {
					sawFallback = true
				}
			}
		}
		if !sawFallback {
			t.Fatal("documented plain-text compaction fallback (agent_message_chunk '[Compacting…]') not emitted")
		}
	})
}

func TestServer_availableCommandsAndSkillPrompt(t *testing.T) {
	var gotPrompt string
	sess := &fakeSession{id: "sess-commands"}
	sess.prompt = func(ctx context.Context, prompt string) (string, bool, error) {
		gotPrompt = prompt
		return "ok", false, nil
	}
	h := newACPHarness(t, sess)
	h.server.AvailableCommands = func(cwd string) []AvailableCommand {
		return []AvailableCommand{
			{Name: "tdd", Description: "test-driven development",
				Input: &AvailableCommandInput{Hint: "what to build"}},
			// A skill named like a built-in must be skipped, not
			// shadow the reserved command.
			{Name: "compact", Description: "skill that must lose the name"},
		}
	}
	initialize(t, h)
	cwd, _ := json.Marshal(h.cwd)
	if err := h.send("session/new", 2, fmt.Sprintf(`{"cwd":%s,"mcpServers":[]}`, cwd)); err != nil {
		t.Fatal(err)
	}
	var created SessionNewResult
	if err := json.Unmarshal(h.recv(t).Result, &created); err != nil {
		t.Fatal(err)
	}
	update := h.recv(t)
	if update.Method != "session/update" {
		t.Fatalf("post-session/new message = %+v, want available_commands_update", update)
	}
	var params struct {
		Update AvailableCommandsUpdate `json:"update"`
	}
	if err := json.Unmarshal(update.Params, &params); err != nil {
		t.Fatal(err)
	}
	// Built-ins come first, in catalog order; skills follow; a skill
	// named like a built-in is dropped.
	if params.Update.SessionUpdate != UpdateAvailableCommands {
		t.Fatalf("commands update = %+v", params.Update)
	}
	advertised := builtinCommandsFor(sess)
	if len(params.Update.AvailableCommands) != len(advertised)+1 {
		t.Fatalf("commands update = %+v", params.Update)
	}
	for i, b := range advertised {
		if got := params.Update.AvailableCommands[i]; got.Name != b.Name || got.Description != b.Description {
			t.Errorf("built-in[%d] = %+v, want %q", i, got, b.Name)
		}
		if b.Name == "stop" {
			t.Error("stop must stay behind the client's Stop button, not its typeahead")
		}
	}
	last := params.Update.AvailableCommands[len(params.Update.AvailableCommands)-1]
	if last.Name != "tdd" || last.Description != "test-driven development" {
		t.Errorf("skill entry = %+v, want the tdd skill", last)
	}
	if err := h.send("session/prompt", 3, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":"/tdd build a parser"}]}`, created.SessionID)); err != nil {
		t.Fatal(err)
	}
	for {
		msg := h.recv(t)
		if msg.ID != nil && strings.Contains(string(msg.ID), "3") {
			break
		}
	}
	if !strings.Contains(gotPrompt, "skill tool") || !strings.Contains(gotPrompt, "tdd") || !strings.Contains(gotPrompt, "build a parser") {
		t.Fatalf("translated prompt = %q", gotPrompt)
	}
}

func TestServer_logoutAndTerminalAuth(t *testing.T) {
	loggedOut := 0
	h := newACPHarness(t, &fakeSession{id: "sess-auth"})
	h.server.Logout = func() error { loggedOut++; return nil }
	if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{"auth":{"terminal":true}}}`); err != nil {
		t.Fatal(err)
	}
	var init InitializeResult
	if err := json.Unmarshal(h.recv(t).Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.AgentCapabilities.Auth == nil || init.AgentCapabilities.Auth.Logout == nil {
		t.Fatalf("logout capability = %+v", init.AgentCapabilities.Auth)
	}
	var terminal *AuthMethod
	for i := range init.AuthMethods {
		if init.AuthMethods[i].Type == "terminal" {
			terminal = &init.AuthMethods[i]
		}
	}
	if terminal == nil || terminal.ID != "terminal-login" || len(terminal.Args) != 1 || terminal.Args[0] != "login" {
		t.Fatalf("terminal auth method = %+v", terminal)
	}
	if init.AgentCapabilities.PromptCapabilities == nil || !init.AgentCapabilities.PromptCapabilities.EmbeddedContext {
		t.Fatalf("embeddedContext not advertised: %+v", init.AgentCapabilities.PromptCapabilities)
	}
	if init.AgentCapabilities.PromptCapabilities == nil || !init.AgentCapabilities.PromptCapabilities.Image || !init.AgentCapabilities.PromptCapabilities.Audio {
		t.Fatalf("image/audio prompt capabilities not advertised: %+v", init.AgentCapabilities.PromptCapabilities)
	}
	if err := h.send("logout", 2, `{}`); err != nil {
		t.Fatal(err)
	}
	msg := h.recv(t)
	if msg.Error != nil || string(msg.Result) != "{}" {
		t.Fatalf("logout response = %+v", msg)
	}
	if loggedOut != 1 {
		t.Fatalf("logout callbacks = %d, want 1", loggedOut)
	}
}

// TestServer_authStatus pins the auth/status contract: wired-means-
// advertised (the capability and the method exist only when the
// composition wired a status callback), the response relays the
// callback's answer verbatim, and the method never changes state —
// no matter what the callback says, the call is a read.
func TestServer_authStatus(t *testing.T) {
	t.Run("unwired: capability absent, method not found", func(t *testing.T) {
		h := newACPHarness(t, nil)
		if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{"auth":{"terminal":true}}}`); err != nil {
			t.Fatal(err)
		}
		var init InitializeResult
		if err := json.Unmarshal(h.recv(t).Result, &init); err != nil {
			t.Fatal(err)
		}
		if init.AgentCapabilities.Auth != nil && init.AgentCapabilities.Auth.Status != nil {
			t.Fatalf("auth.status advertised without an AuthStatus callback: %+v", init.AgentCapabilities.Auth)
		}
		if err := h.send("auth/status", 2, `{}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error == nil || msg.Error.Code != jsonrpc.CodeMethodNotFound {
			t.Fatalf("expected method-not-found for unwired auth/status, got %+v", msg)
		}
	})

	t.Run("wired: capability advertised, response relayed verbatim", func(t *testing.T) {
		h := newACPHarness(t, nil)
		want := AuthStatusResponse{
			State:    "authenticated",
			Accounts: []AuthAccount{{Label: "zai", Active: true}},
		}
		h.server.AuthStatus = func() AuthStatusResponse { return want }
		if err := h.send("initialize", 1, `{"protocolVersion":1,"clientCapabilities":{"auth":{"terminal":true}}}`); err != nil {
			t.Fatal(err)
		}
		var init InitializeResult
		if err := json.Unmarshal(h.recv(t).Result, &init); err != nil {
			t.Fatal(err)
		}
		if init.AgentCapabilities.Auth == nil || init.AgentCapabilities.Auth.Status == nil {
			t.Fatalf("auth.status must be advertised when AuthStatus is wired: %+v", init.AgentCapabilities.Auth)
		}
		if err := h.send("auth/status", 2, `{}`); err != nil {
			t.Fatal(err)
		}
		msg := h.recv(t)
		if msg.Error != nil {
			t.Fatalf("auth/status error: %+v", msg.Error)
		}
		var got AuthStatusResponse
		if err := json.Unmarshal(msg.Result, &got); err != nil {
			t.Fatal(err)
		}
		if got.State != want.State || len(got.Accounts) != 1 || got.Accounts[0].Label != "zai" || !got.Accounts[0].Active {
			t.Fatalf("auth/status response = %+v, want %+v", got, want)
		}
	})
}

func TestServer_batchRequestRejectedAsArray(t *testing.T) {
	h := newACPHarness(t, &fakeSession{id: "sess-batch"})
	initialize(t, h)
	if _, err := io.WriteString(h.inW, `[{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}]`+"\n"); err != nil {
		t.Fatal(err)
	}
	line := h.recvRaw(t)
	var responses []jsonrpc.Message
	if err := json.Unmarshal([]byte(line), &responses); err != nil {
		t.Fatalf("batch response is not an array: %v (%s)", err, line)
	}
	if len(responses) != 1 || string(responses[0].ID) != "1" || responses[0].Error == nil || responses[0].Error.Code != jsonrpc.CodeInvalidRequest {
		t.Fatalf("batch response = %+v", responses)
	}
}

func TestServer_setConfigOptionSwitchesMode(t *testing.T) {
	sess := &fakeSession{id: "sess-mode-cfg"}
	h := newACPHarness(t, sess)
	initialize(t, h)
	if id := newSession(t, h); id != "sess-mode-cfg" {
		t.Fatalf("session/new returned %q", id)
	}
	if err := h.send("session/set_config_option", 2, `{"sessionId":"sess-mode-cfg","configId":"mode","value":"plan"}`); err != nil {
		t.Fatal(err)
	}
	// The mode move emits current_mode_update first (the mode surface),
	// then the config_option_update (the picker surface).
	if update := h.recv(t); !strings.Contains(string(update.Params), "current_mode_update") {
		t.Fatalf("current mode update = %+v", update)
	}
	if update := h.recv(t); !strings.Contains(string(update.Params), "config_option_update") {
		t.Fatalf("config update = %+v", update)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("mode config error: %+v", msg.Error)
	}
	var result SetConfigOptionResult
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatal(err)
	}
	var mode *SessionConfigOption
	for i := range result.ConfigOptions {
		if result.ConfigOptions[i].ID == ConfigOptionModeID {
			mode = &result.ConfigOptions[i]
		}
	}
	if mode == nil || mode.CurrentValue != SessionModePlan || mode.Category != ConfigOptionCategoryMode {
		t.Fatalf("mode option = %+v", mode)
	}
	if sess.Mode() != SessionModePlan {
		t.Fatalf("session mode = %q, want plan", sess.Mode())
	}
	// The mode axis is session state: the persona is untouched.
	if sess.PersonaName() != "build" {
		t.Fatalf("mode switch moved the persona to %q; the axes are independent", sess.PersonaName())
	}
}

// TestServer_setConfigOptionSwitchesApproval pins the approval axis: the
// option validates against the advertised values, reaches the session,
// and an unknown value is invalid params that leaves the session
// untouched.
func TestServer_setConfigOptionSwitchesApproval(t *testing.T) {
	sess := &fakeSession{id: "sess-approval-cfg"}
	h := newACPHarness(t, sess)
	initialize(t, h)
	if id := newSession(t, h); id != "sess-approval-cfg" {
		t.Fatalf("session/new returned %q", id)
	}
	if err := h.send("session/set_config_option", 2, `{"sessionId":"sess-approval-cfg","configId":"approval","value":"allow"}`); err != nil {
		t.Fatal(err)
	}
	if update := h.recv(t); !strings.Contains(string(update.Params), "config_option_update") {
		t.Fatalf("config update = %+v", update)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("approval config error: %+v", msg.Error)
	}
	if got := sess.ApprovalMode(); got != "allow" {
		t.Fatalf("session approval = %q, want allow", got)
	}

	// An unknown value is invalid params and changes nothing.
	if err := h.send("session/set_config_option", 3, `{"sessionId":"sess-approval-cfg","configId":"approval","value":"yolo"}`); err != nil {
		t.Fatal(err)
	}
	rejected := h.recv(t)
	if rejected.Error == nil || rejected.Error.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("unknown approval value response = %+v, want invalid params", rejected)
	}
	if got := sess.ApprovalMode(); got != "allow" {
		t.Fatalf("rejected approval value changed the session to %q", got)
	}
}

// TestServer_setConfigOptionSwitchesAgent pins the agent axis through the
// config-option seam: the value switches the persona exactly like
// session/set_agent, and the mode axis is untouched.
func TestServer_setConfigOptionSwitchesAgent(t *testing.T) {
	sess := &fakeSession{id: "sess-agent-cfg"}
	h := newACPHarness(t, sess)
	initialize(t, h)
	if id := newSession(t, h); id != "sess-agent-cfg" {
		t.Fatalf("session/new returned %q", id)
	}
	if err := h.send("session/set_config_option", 2, `{"sessionId":"sess-agent-cfg","configId":"agent","value":"plan"}`); err != nil {
		t.Fatal(err)
	}
	if update := h.recv(t); !strings.Contains(string(update.Params), "config_option_update") {
		t.Fatalf("config update = %+v", update)
	}
	msg := h.recv(t)
	if msg.Error != nil {
		t.Fatalf("agent config error: %+v", msg.Error)
	}
	if sess.PersonaName() != "plan" {
		t.Fatalf("session persona = %q, want plan", sess.PersonaName())
	}
	if sess.Mode() != SessionModeBuild {
		t.Fatalf("agent switch moved the mode to %q; the axes are independent", sess.Mode())
	}

	// An unknown persona is invalid params and leaves the session alone.
	if err := h.send("session/set_config_option", 3, `{"sessionId":"sess-agent-cfg","configId":"agent","value":"ghost"}`); err != nil {
		t.Fatal(err)
	}
	rejected := h.recv(t)
	if rejected.Error == nil || rejected.Error.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("unknown agent response = %+v, want invalid params", rejected)
	}
	if sess.PersonaName() != "plan" {
		t.Fatalf("rejected agent switched the session to %q", sess.PersonaName())
	}
}
