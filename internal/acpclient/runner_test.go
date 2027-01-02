package acpclient

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	acp "github.com/coder/acp-go-sdk"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/types"
)

// fakeAgent is an in-process ACP agent used to test the client without a real
// external binary. It implements the stable acp.Agent surface.
type fakeAgent struct {
	conn               *acp.AgentSideConnection
	reply              string
	askPermission      bool
	permissionGranted  bool
	permissionSelected string
	permissionTool     string
	permissionInput    string
	stopReason         acp.StopReason
	block              bool
	blockSession       bool
	systemPrompt       bool
	seenPrompt         string
	seenSystem         *acp.SystemPrompt
	cachedPrompt       int
	totalTokens        int
	alwaysFirst        bool
	// extraUpdates streams before the standard usage/reply updates, so
	// harvest tests can feed tool calls, thoughts, and plans.
	extraUpdates []acp.SessionUpdate
}

func permissionOptions(alwaysFirst bool) []acp.PermissionOption {
	once := acp.PermissionOption{Kind: acp.PermissionOptionKindAllowOnce, Name: "Allow", OptionId: acp.PermissionOptionId("allow")}
	always := acp.PermissionOption{Kind: acp.PermissionOptionKindAllowAlways, Name: "Always", OptionId: acp.PermissionOptionId("always")}
	reject := acp.PermissionOption{Kind: acp.PermissionOptionKindRejectOnce, Name: "Reject", OptionId: acp.PermissionOptionId("reject")}
	if alwaysFirst {
		return []acp.PermissionOption{always, once, reject}
	}
	return []acp.PermissionOption{once, reject, always}
}

func (a *fakeAgent) SetAgentConnection(c *acp.AgentSideConnection) { a.conn = c }

func (a *fakeAgent) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	caps := acp.AgentCapabilities{}
	if a.systemPrompt {
		caps.SessionCapabilities.SystemPrompt = &acp.SessionSystemPromptCapabilities{}
	}
	return acp.InitializeResponse{
		ProtocolVersion:   acp.ProtocolVersionNumber,
		AgentInfo:         &acp.Implementation{Name: "fake", Version: "0"},
		AgentCapabilities: caps,
	}, nil
}

func (a *fakeAgent) Authenticate(context.Context, acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	return acp.AuthenticateResponse{}, nil
}
func (a *fakeAgent) Logout(context.Context, acp.LogoutRequest) (acp.LogoutResponse, error) {
	return acp.LogoutResponse{}, nil
}
func (a *fakeAgent) Cancel(context.Context, acp.CancelNotification) error { return nil }
func (a *fakeAgent) CloseSession(context.Context, acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, nil
}
func (a *fakeAgent) DeleteSession(context.Context, acp.DeleteSessionRequest) (acp.DeleteSessionResponse, error) {
	return acp.DeleteSessionResponse{}, nil
}
func (a *fakeAgent) ListSessions(context.Context, acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	return acp.ListSessionsResponse{}, nil
}
func (a *fakeAgent) ResumeSession(context.Context, acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	return acp.ResumeSessionResponse{}, nil
}
func (a *fakeAgent) SetSessionConfigOption(context.Context, acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	return acp.SetSessionConfigOptionResponse{}, nil
}
func (a *fakeAgent) SetSessionMode(context.Context, acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	return acp.SetSessionModeResponse{}, nil
}
func (a *fakeAgent) NewSession(ctx context.Context, p acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	a.seenSystem = p.SystemPrompt
	if a.blockSession {
		<-ctx.Done()
		return acp.NewSessionResponse{}, ctx.Err()
	}
	return acp.NewSessionResponse{SessionId: acp.SessionId("sess-fake")}, nil
}

func (a *fakeAgent) Prompt(ctx context.Context, p acp.PromptRequest) (acp.PromptResponse, error) {
	a.seenPrompt = p.Prompt[0].Text.Text
	if a.block {
		<-ctx.Done()
		return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, ctx.Err()
	}
	if a.askPermission {
		call := acp.ToolCallUpdate{}
		if a.permissionTool != "" {
			call.Name = acp.PatchSet(a.permissionTool)
			call.RawInput = acp.PatchSet(json.RawMessage(a.permissionInput))
		}
		resp, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: p.SessionId,
			ToolCall:  call,
			Options:   permissionOptions(a.alwaysFirst),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		if resp.Outcome.Selected == nil {
			return acp.PromptResponse{}, acp.NewInternalError(map[string]any{"error": "permission cancelled"})
		}
		a.permissionSelected = string(resp.Outcome.Selected.OptionId)
		a.permissionGranted = a.permissionSelected == "allow"
	}
	usageMeta := map[string]any{"promptTokens": 10, "completionTokens": 3, "cachedTokens": 2}
	if a.cachedPrompt > 0 {
		usageMeta["cachedPromptTokens"] = a.cachedPrompt
	}
	if a.totalTokens > 0 {
		usageMeta["totalTokens"] = a.totalTokens
	}
	meta, err := acp.NewMeta(usageMeta)
	if err != nil {
		return acp.PromptResponse{}, err
	}
	updates := append([]acp.SessionUpdate(nil), a.extraUpdates...)
	updates = append(updates,
		acp.SessionUpdate{UsageUpdate: &acp.SessionUsageUpdate{Meta: meta, Size: 1000, Used: 13}},
		acp.UpdateAgentMessageText(a.reply),
	)
	for _, u := range updates {
		if err := a.conn.SessionUpdate(ctx, acp.SessionNotification{SessionId: p.SessionId, Update: u}); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	reason := a.stopReason
	if reason == "" {
		reason = acp.StopReasonEndTurn
	}
	return acp.PromptResponse{StopReason: reason}, nil
}

func wire(t *testing.T, agent *fakeAgent, c acp.Client) *connection {
	t.Helper()
	c2aR, c2aW := io.Pipe()
	a2cR, a2cW := io.Pipe()
	asc := acp.NewAgentSideConnection(agent, a2cW, c2aR)
	asc.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	agent.SetAgentConnection(asc)
	conn := acp.NewClientSideConnection(c, c2aW, a2cR)
	conn.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() {
		_ = c2aR.Close()
		_ = c2aW.Close()
		_ = a2cR.Close()
		_ = a2cW.Close()
	})
	return &connection{conn: conn, close: func() {}, stderr: func() string { return "" }}
}

func TestLimitedBufferConsumesOverflow(t *testing.T) {
	b := &limitedBuffer{}
	first := []byte(strings.Repeat("x", maxStderrBytes+16))
	if n, err := b.Write(first); err != nil || n != len(first) {
		t.Fatalf("first write n=%d err=%v", n, err)
	}
	if b.buf.Len() != maxStderrBytes {
		t.Fatalf("buffer kept %d bytes", b.buf.Len())
	}
	second := []byte("more stderr")
	if n, err := b.Write(second); err != nil || n != len(second) {
		t.Fatalf("second write n=%d err=%v", n, err)
	}
}

func TestManifestValidate(t *testing.T) {
	if err := (Manifest{}).Validate(); err == nil {
		t.Fatal("empty manifest should fail")
	}
	if err := (Manifest{Command: "vibe-acp", Cwd: "relative"}).Validate(); err == nil {
		t.Fatal("relative cwd should fail")
	}
	if err := (Manifest{Command: "vibe-acp", Env: []string{"FOO"}}).Validate(); err == nil {
		t.Fatal("env entry without = should fail")
	}
	if err := (Manifest{Command: "vibe-acp", Env: []string{"FOO=bar"}}).Validate(); err != nil {
		t.Fatalf("valid env entry rejected: %v", err)
	}
	if err := (Manifest{Command: "vibe-acp"}).Validate(); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
}

func TestRunnerRun(t *testing.T) {
	agent := &fakeAgent{reply: "PONG", systemPrompt: true}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.SystemPrompt = "be brief"
	var model string
	var started bool
	var usage types.Usage
	run := jobs.SubAgentRun{
		ModelWriter:   func(m string) { model = m },
		StartNotifier: func(string) { started = true },
		Usage:         &usage,
	}
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}

	res, err := r.Run(context.Background(), run, "hi", jobs.SubAgentParams{Role: "test"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.HasPrefix(res.Text, "PONG") {
		t.Fatalf("text = %q, want PONG", res.Text)
	}
	if !started || model != "fake" {
		t.Fatalf("start notifier/model: started=%v model=%q", started, model)
	}
	if len(res.Transcript) != 2 || res.Transcript[0].Content != "hi" || res.Transcript[1].Content != "PONG" {
		t.Fatalf("transcript = %+v", res.Transcript)
	}
	if res.Stop.FinishReason != "end_turn" {
		t.Fatalf("stop = %+v", res.Stop)
	}
	if usage.PromptTokens != 10 || usage.CompletionTokens != 3 || usage.TotalTokens != 13 {
		t.Fatalf("usage = %+v", usage)
	}
	if agent.seenSystem == nil {
		t.Fatal("agent did not receive systemPrompt")
	}
}

func TestRunnerSystemPromptFallback(t *testing.T) {
	agent := &fakeAgent{reply: "ok"}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.SystemPrompt = "PREFIX"
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	if _, err := r.Run(context.Background(), jobs.SubAgentRun{}, "body", jobs.SubAgentParams{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if agent.seenSystem != nil {
		t.Fatal("agent should not receive systemPrompt when not advertised")
	}
	if !strings.HasPrefix(agent.seenPrompt, "PREFIX\n\nbody") {
		t.Fatalf("prompt = %q", agent.seenPrompt)
	}
}

func TestRunnerPermissionAutoAnswer(t *testing.T) {
	agent := &fakeAgent{reply: "allowed", askPermission: true, alwaysFirst: true}
	r := New(Manifest{Name: "fake", Command: "fake", AutoApprove: true})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	res, err := r.Run(context.Background(), jobs.SubAgentRun{}, "go", jobs.SubAgentParams{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.HasPrefix(res.Text, "allowed") {
		t.Fatalf("text = %q", res.Text)
	}
	if !agent.permissionGranted {
		t.Fatal("permission request was not auto-approved")
	}
}

func TestRunnerAllowAlwaysRequiresOptIn(t *testing.T) {
	for _, tc := range []struct {
		name   string
		permit bool
		want   string
	}{
		{"default", false, "allow"},
		{"opted_in", true, "always"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent := &fakeAgent{reply: "ok", askPermission: true, alwaysFirst: true}
			r := New(Manifest{Name: "fake", Command: "fake"})
			r.AutoApprove = true
			r.PermitAllowAlways = tc.permit
			r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
				return wire(t, agent, c), nil
			}
			if _, err := r.Run(context.Background(), jobs.SubAgentRun{}, "go", jobs.SubAgentParams{}); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if agent.permissionSelected != tc.want {
				t.Fatalf("selected %q, want %q", agent.permissionSelected, tc.want)
			}
		})
	}
}

func TestRunnerPermissionDenyPolicy(t *testing.T) {
	agent := &fakeAgent{reply: "denied", askPermission: true}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.AutoApprove = false
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	res, err := r.Run(context.Background(), jobs.SubAgentRun{}, "go", jobs.SubAgentParams{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.HasPrefix(res.Text, "denied") {
		t.Fatalf("text = %q", res.Text)
	}
	if agent.permissionSelected != "reject" {
		t.Fatalf("selected = %q, want reject", agent.permissionSelected)
	}
	if len(res.Denials) != 1 || !strings.Contains(res.Denials[0].Reason, "deny") {
		t.Fatalf("denials = %+v", res.Denials)
	}
}

// TestRunnerPermissionDeniedByDefault (yaah-mow8): a runner built without
// an auto-approve opt-in must answer permission requests with a reject
// option and record a denial. The old default approved allow_once on every
// request, bypassing the session approval policy entirely.
func TestRunnerPermissionDeniedByDefault(t *testing.T) {
	agent := &fakeAgent{reply: "denied", askPermission: true}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	res, err := r.Run(context.Background(), jobs.SubAgentRun{}, "go", jobs.SubAgentParams{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := res.Text
	denials := res.Denials
	if !strings.HasPrefix(got, "denied") {
		t.Fatalf("text = %q", got)
	}
	// The run-facts appendix (yaah-qmvi) now rides after the answer:
	// the denial, its kinds, the usage bill, and the child session.
	if !strings.Contains(got, "Run facts (ACP):") ||
		!strings.Contains(got, "denied acp-tool: acpclient permission policy is deny") ||
		!strings.Contains(got, "child session: sess-fake") {
		t.Fatalf("run facts missing from result: %q", got)
	}
	if agent.permissionSelected != "reject" {
		t.Fatalf("selected = %q, want reject (deny is the default)", agent.permissionSelected)
	}
	if len(denials) != 1 || !strings.Contains(denials[0].Reason, "deny") {
		t.Fatalf("denials = %+v", denials)
	}
}

// TestRunnerPermissionApprovalBridge (yaah-mow8 PR B): without the
// auto-approve opt-in, a permission request goes to the session approval
// hook installed on the dispatch context. An approval selects allow_once;
// a denial selects a reject option and records a denial that names the
// session approval policy rather than the bare deny posture.
func TestRunnerPermissionApprovalBridge(t *testing.T) {
	for _, tc := range []struct {
		name     string
		approved bool
		wantSel  string
		wantDeny string
	}{
		{name: "bridge_approves", approved: true, wantSel: "allow"},
		{name: "bridge_denies", approved: false, wantSel: "reject", wantDeny: "session approval policy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent := &fakeAgent{reply: "ok", askPermission: true}
			r := New(Manifest{Name: "fake", Command: "fake"})
			r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
				return wire(t, agent, c), nil
			}
			consulted := false
			bridge := func(_ context.Context, tool, args string) bool {
				consulted = tool != "" && args == ""
				return tc.approved
			}
			res, err := r.Run(context.Background(), jobs.SubAgentRun{Approve: bridge}, "go", jobs.SubAgentParams{})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			denials := res.Denials
			if agent.permissionSelected != tc.wantSel {
				t.Fatalf("selected = %q, want %q", agent.permissionSelected, tc.wantSel)
			}
			if !consulted {
				t.Fatal("approval bridge was not consulted")
			}
			if tc.wantDeny == "" {
				if len(denials) != 0 {
					t.Fatalf("denials = %+v, want none", denials)
				}
				return
			}
			if len(denials) != 1 || !strings.Contains(denials[0].Reason, tc.wantDeny) {
				t.Fatalf("denials = %+v, want one naming %q", denials, tc.wantDeny)
			}
		})
	}
}

// TestRunnerPermissionAutoApproveSkipsBridge (yaah-mow8 PR B): the per-agent
// auto-approve opt-in is an explicit trust decision in configuration — when
// it is set, the request never waits on the session bridge.
func TestRunnerPermissionAutoApproveSkipsBridge(t *testing.T) {
	agent := &fakeAgent{reply: "allowed", askPermission: true}
	r := New(Manifest{Name: "fake", Command: "fake", AutoApprove: true})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	consulted := false
	run := jobs.SubAgentRun{Approve: func(context.Context, string, string) bool {
		consulted = true
		return false
	}}
	if _, err := r.Run(context.Background(), run, "go", jobs.SubAgentParams{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if consulted {
		t.Fatal("auto-approve must not consult the session approval bridge")
	}
	if !agent.permissionGranted {
		t.Fatal("permission request was not auto-approved")
	}
}

// TestRunnerPermissionBridgeSeesToolCall (yaah-mow8 PR B): the bridge
// receives the external agent's tool name and raw input so the approval
// prompt shows what is being allowed.
func TestRunnerPermissionBridgeSeesToolCall(t *testing.T) {
	agent := &fakeAgent{reply: "ok", askPermission: true}
	agent.permissionTool = "shell"
	agent.permissionInput = `{"command":"rm -rf /"}`
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	var seenTool, seenArgs string
	run := jobs.SubAgentRun{Approve: func(_ context.Context, tool, args string) bool {
		seenTool, seenArgs = tool, args
		return true
	}}
	if _, err := r.Run(context.Background(), run, "go", jobs.SubAgentParams{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if seenTool != "shell" || seenArgs != `{"command":"rm -rf /"}` {
		t.Fatalf("bridge saw tool=%q args=%q, want shell and the raw input", seenTool, seenArgs)
	}
}

func TestRunnerRefusalStopReason(t *testing.T) {
	agent := &fakeAgent{reply: "", stopReason: acp.StopReason("refusal")}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	res, err := r.Run(context.Background(), jobs.SubAgentRun{}, "go", jobs.SubAgentParams{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Stop.FinishReason != "refusal" {
		t.Fatalf("finish reason = %q", res.Stop.FinishReason)
	}
}

func TestRunnerUsageMetaAliases(t *testing.T) {
	agent := &fakeAgent{reply: "ok", cachedPrompt: 7, totalTokens: 99}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	var usage types.Usage
	run := jobs.SubAgentRun{Usage: &usage}
	if _, err := r.Run(context.Background(), run, "go", jobs.SubAgentParams{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if usage.CachedPromptTokens != 7 || usage.TotalTokens != 99 {
		t.Fatalf("usage = %+v, want cached 7 / total 99", usage)
	}
}

func TestRunnerEmitsReadyAndHeartbeats(t *testing.T) {
	agent := &fakeAgent{block: true}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.heartbeatInterval = 5 * time.Millisecond
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	hb := make(chan struct{}, 1)
	ready := false
	run := jobs.SubAgentRun{
		Heartbeat: hb,
		Ready:     func() { ready = true },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := r.Run(ctx, run, "sleep", jobs.SubAgentParams{}); err == nil {
		t.Fatal("expected deadline error")
	}
	if !ready {
		t.Fatal("ready notifier was not called")
	}
	select {
	case <-hb:
	default:
		t.Fatal("no heartbeat emitted during the turn")
	}
}

func TestRunnerMissingBinaryFailsAtStart(t *testing.T) {
	r := New(Manifest{Name: "missing", Command: "/definitely/not/a/real/acp-agent"})
	if _, err := r.Run(context.Background(), jobs.SubAgentRun{}, "hi", jobs.SubAgentParams{}); err == nil || !strings.Contains(err.Error(), "start") {
		t.Fatalf("expected a start error, got %v", err)
	}
}

func TestRunnerDeadlineIsNotASupervisorHalt(t *testing.T) {
	agent := &fakeAgent{block: true}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	deadline, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	res, err := r.Run(deadline, jobs.SubAgentRun{}, "sleep", jobs.SubAgentParams{})
	if err == nil {
		t.Fatal("expected deadline error")
	}
	if res.Stop.HaltedBySupervisor || res.Stop.FinishReason != "timeout" {
		t.Fatalf("stop = %+v, want timeout without supervisor halt", res.Stop)
	}
}

func TestRunnerOutputLimitKeepsUTF8Intact(t *testing.T) {
	agent := &fakeAgent{reply: strings.Repeat("é", 20)}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	res, err := r.Run(context.Background(), jobs.SubAgentRun{}, "go", jobs.SubAgentParams{OutputLimit: 5})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := res.Text
	if !utf8.ValidString(got) {
		t.Fatalf("truncated report is not valid UTF-8: %q", got)
	}
	if !strings.HasPrefix(got, "éé\n...[truncated by acpclient]...") {
		t.Fatalf("report = %q", got)
	}
}

func TestRunnerCancel(t *testing.T) {
	agent := &fakeAgent{block: true}
	r := New(Manifest{Name: "fake", Command: "fake"})
	c := &collector{}
	r.connect = func(_ context.Context, _ acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.Run(ctx, jobs.SubAgentRun{}, "sleep", jobs.SubAgentParams{}); err == nil {
		t.Fatal("expected cancellation error")
	}
}

// TestRunnerSetupDeadlineClassifiesTimeout pins the pre-prompt stage of
// the stop contract: a run-budget deadline that lands during session
// setup is a timeout, the same as one that lands during the prompt —
// before the fix the setup error paths recorded no stop at all, and the
// envelope lost the classification (it failed deterministically on the
// slow Windows CI runner, where a 10ms deadline expires before the
// prompt stage).
func TestRunnerSetupDeadlineClassifiesTimeout(t *testing.T) {
	agent := &fakeAgent{blockSession: true}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	deadline, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	res, err := r.Run(deadline, jobs.SubAgentRun{}, "sleep", jobs.SubAgentParams{})
	if err == nil {
		t.Fatal("expected deadline error")
	}
	if res.Stop.HaltedBySupervisor || res.Stop.FinishReason != "timeout" {
		t.Fatalf("stop = %+v, want timeout without supervisor halt", res.Stop)
	}
}

// TestRunnerRunFactsHarvest pins the yaah-qmvi client-lane harvest: tool
// calls (with patched status and content), thoughts, and the plan reach
// both the run-facts appendix and the auditable transcript capture, and
// the child session id names the external run.
func TestRunnerRunFactsHarvest(t *testing.T) {
	agent := &fakeAgent{reply: "done"}
	agent.extraUpdates = []acp.SessionUpdate{
		{AgentThoughtChunk: &acp.SessionUpdateAgentThoughtChunk{Content: acp.TextBlock("weighing options")}},
		{ToolCall: &acp.SessionUpdateToolCall{
			ToolCallId: acp.ToolCallId("t1"),
			Title:      "bash — run tests",
			Kind:       acp.ToolKind("execute"),
			Status:     acp.ToolCallStatus("in_progress"),
		}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{
			ToolCallId: acp.ToolCallId("t1"),
			Status:     acp.PatchSet(acp.ToolCallStatus("completed")),
			Content: acp.PatchSet([]acp.ToolCallContent{{
				Content: &acp.ToolCallContentContent{
					Content: acp.TextBlock("ok"),
					Type:    "content",
				},
			}}),
		}},
		{Plan: &acp.SessionUpdatePlan{SessionUpdate: "plan", Entries: []acp.PlanEntry{
			{Content: "write tests", Priority: acp.PlanEntryPriority("high"), Status: acp.PlanEntryStatus("in_progress")},
		}}},
	}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	res, err := r.Run(context.Background(), jobs.SubAgentRun{}, "go", jobs.SubAgentParams{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := res.Text
	transcript := res.Transcript
	for _, want := range []string{
		"Run facts (ACP):",
		"stop reason: end_turn",
		"child session: sess-fake",
		"T1 bash — run tests — completed",
		"usage: 10 prompt + 3 completion tokens (total 13)",
		"plan (1 entries):",
		"write tests [in_progress]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("result missing %q:\n%s", want, got)
		}
	}
	// The transcript capture is the audit projection: prompt, the tool row
	// with its content, and the assistant row with thinking and answer.
	if len(transcript) != 3 {
		t.Fatalf("transcript rows = %d, want 3: %+v", len(transcript), transcript)
	}
	if transcript[0].Role != "user" || transcript[0].Content != "go" {
		t.Errorf("user row = %+v", transcript[0])
	}
	if transcript[1].Role != "tool" || transcript[1].ToolCallID != "t1" ||
		transcript[1].Name != "bash — run tests" || transcript[1].Content != "ok" {
		t.Errorf("tool row = %+v", transcript[1])
	}
	if transcript[2].Role != "assistant" || transcript[2].Content != "done" ||
		transcript[2].ReasoningContent != "weighing options" {
		t.Errorf("assistant row = %+v", transcript[2])
	}
}

// TestRunnerRunOutputLimitCapsFacts pins the review round 1 fix: the run
// facts appendix is part of the returned result, so the caller's
// OutputLimit bounds the composed text. Truncating the answer and appending
// the appendix afterward would exceed the cap by the whole appendix.
func TestRunnerRunOutputLimitCapsFacts(t *testing.T) {
	agent := &fakeAgent{reply: strings.Repeat("answer ", 100)}
	agent.extraUpdates = []acp.SessionUpdate{
		{ToolCall: &acp.SessionUpdateToolCall{
			ToolCallId: acp.ToolCallId("t1"),
			Title:      "bash — run tests",
			Kind:       acp.ToolKind("execute"),
			Status:     acp.ToolCallStatus("in_progress"),
		}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{
			ToolCallId: acp.ToolCallId("t1"),
			Status:     acp.PatchSet(acp.ToolCallStatus("completed")),
		}},
	}
	r := New(Manifest{Name: "fake", Command: "fake"})
	r.connect = func(_ context.Context, c acp.Client, _ string) (*connection, error) {
		return wire(t, agent, c), nil
	}
	const limit = 200
	res, err := r.Run(context.Background(), jobs.SubAgentRun{}, "go", jobs.SubAgentParams{OutputLimit: limit})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := res.Text
	marker := "...[truncated by acpclient]..."
	if !strings.Contains(got, marker) {
		t.Errorf("result missing the truncation marker:\n%s", got)
	}
	// The truncation marker (newline-prefixed) is the one permitted
	// overshoot; the appendix must not push the result past the cap by
	// its own length.
	if n := len(got); n > limit+1+len(marker) {
		t.Errorf("result = %d bytes, want at most %d (cap + marker)", n, limit+1+len(marker))
	}
}
