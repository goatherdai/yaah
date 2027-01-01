package yaah

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/tools"
)

// TestSendCtrlMsg pins the shared delivery bound: a prompt is handed over when
// the consumer accepts it, and abandoned the moment the consumer goes away.
func TestSendCtrlMsg(t *testing.T) {
	t.Run("delivers to a live consumer", func(t *testing.T) {
		ch := make(chan control.Msg, 1)
		msg := &control.Status{Text: "hi"}
		if !sendCtrlMsg(ch, nil, msg, control.SendTimeout) {
			t.Fatal("sendCtrlMsg = false, want delivery")
		}
		if got := <-ch; got != control.Msg(msg) {
			t.Errorf("delivered %#v, want %#v", got, msg)
		}
	})

	t.Run("gives up when the consumer is gone", func(t *testing.T) {
		done := make(chan struct{})
		close(done)
		begin := time.Now()
		if sendCtrlMsg(make(chan control.Msg), done, &control.Status{Text: "hi"}, control.SendTimeout) {
			t.Fatal("sendCtrlMsg = true after the consumer went away")
		}
		if elapsed := time.Since(begin); elapsed > 2*time.Second {
			t.Fatalf("sendCtrlMsg waited %v on a closed consumer", elapsed)
		}
	})
}

// TestCtrlSurfaceFailsFastWhenStalled pins the TUI's short delivery bound. The
// tview loop drains this channel for the life of the process, so a channel that
// stays full is a wedged UI; denying promptly keeps the fail-fast behaviour the
// old approval send had, instead of parking the turn behind the bridge's
// surface-agnostic bound.
func TestCtrlSurfaceFailsFastWhenStalled(t *testing.T) {
	surface := engine.CtrlSurface{Ch: make(chan control.Msg), Wait: 10 * time.Millisecond}
	start := time.Now()
	if _, ok := surface.Send(&control.Status{Text: "hi"}); ok {
		t.Fatal("Send = true, want false when the tview loop is not draining")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("stalled send took %v, want the surface's own short bound", elapsed)
	}
}

// TestCtrlSurfaceNeverEnds pins the TUI transport: its channel is drained for
// the life of the process, so the surface reports no teardown channel.
func TestCtrlSurfaceNeverEnds(t *testing.T) {
	surface := engine.CtrlSurface{Ch: make(chan control.Msg, 1)}
	gone, ok := surface.Send(&control.Status{Text: "hi"})
	if !ok {
		t.Error("CtrlSurface.Send = false, want delivery")
	}
	if gone != nil {
		t.Error("CtrlSurface.Send must report no teardown channel — the TUI channel never closes")
	}
}

// TestInstallControlBridgesTUIPrompt pins the TUI approval path end to end: the
// installer's call-id-aware bridge hands the provider tool_call id to the
// surface and returns the user's decision.
func TestInstallControlBridgesTUIPrompt(t *testing.T) {
	ch := make(chan control.Msg, 4)
	sess := &agentSession{}
	installControlBridges(sess, engine.CtrlSurface{Ch: ch})
	if sess.approveCallFn == nil {
		t.Fatal("installer did not wire the call-id-aware approval bridge")
	}

	decided := make(chan bool, 1)
	go func() { decided <- sess.approveCallFn(context.Background(), "call-42", "bash", `{"command":"ls"}`) }()

	select {
	case msg := <-ch:
		approval, ok := msg.(*control.Approval)
		if !ok {
			t.Fatalf("surface received %T, want *control.Approval", msg)
		}
		if approval.CallID != "call-42" {
			t.Errorf("CallID = %q, want call-42 — the id must reach the surface", approval.CallID)
		}
		if approval.Name != "bash" {
			t.Errorf("Name = %q, want bash", approval.Name)
		}
		approval.ApproveCh <- true
	case <-time.After(2 * time.Second):
		t.Fatal("approval prompt never reached the surface")
	}

	select {
	case approved := <-decided:
		if !approved {
			t.Error("bridge = false, want the surface's approval")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bridge never returned a decision")
	}
}

// TestInstallControlBridgesWebApprovalBounded pins the web approval path: the
// prompt reaches the SSE stream with the provider call id on it, and a stream
// that goes away ends the wait instead of leaving the approval pending forever
// (the old bridge waited on the stream with no bound at all).
func TestInstallControlBridgesWebApprovalBounded(t *testing.T) {
	buf := newSyncBuffer()
	view := &sseView{w: buf}
	ctrlCh := make(chan control.Msg, 4)
	done := make(chan struct{})
	ws := &webServer{
		view:    view,
		sseDone: done,
		ctrlCh:  ctrlCh,
		am:      newAnswerMap(),
	}
	var idGen atomic.Int64
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go forwardCtrl(ctx, ctrlCh, view, ws.am, &idGen)

	sess := &agentSession{}
	installControlBridges(sess, sseSurface{ws: ws})
	if sess.approveCallFn == nil {
		t.Fatal("installer did not wire the call-id-aware approval bridge")
	}

	decided := make(chan bool, 1)
	go func() { decided <- sess.approveCallFn(context.Background(), "call-99", "write", `{"path":"x"}`) }()

	// The browser sees the dialog, with the tool_call id attached.
	waitForFrame(t, buf, `"call_id":"call-99"`)

	// The stream is torn down while the prompt is outstanding: the bridge must
	// deny promptly rather than wait out the answer timeout.
	begin := time.Now()
	close(done)
	select {
	case approved := <-decided:
		if approved {
			t.Error("bridge approved after the stream was torn down")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("approval blocked on a stream that was gone")
	}
	if elapsed := time.Since(begin); elapsed > 2*time.Second {
		t.Fatalf("approval took %v after the stream was torn down", elapsed)
	}
}

// TestWebSurfaceBindsTeardownAtSend pins the lane the prompt was delivered to.
// A browser reload installs a successor stream before the caller starts
// waiting; the successor never saw the prompt, so waiting on its teardown would
// park the caller for the full answer timeout on a prompt that is already
// orphaned.
func TestWebSurfaceBindsTeardownAtSend(t *testing.T) {
	first := make(chan struct{})
	second := make(chan struct{})
	view := &sseView{w: newSyncBuffer()}
	ctrlCh := make(chan control.Msg, 4)
	ws := &webServer{
		view:    view,
		sseDone: first,
		ctrlCh:  ctrlCh,
		am:      newAnswerMap(),
	}
	var idGen atomic.Int64
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go forwardCtrl(ctx, ctrlCh, view, ws.am, &idGen)

	gone, ok := sseSurface{ws: ws}.Send(&control.Status{Text: "prompt"})
	if !ok {
		t.Fatal("Send = false, want delivery")
	}

	// The reload lands after the prompt was accepted.
	ws.mu.Lock()
	ws.ctrlCh = make(chan control.Msg, 4)
	ws.sseDone = second
	ws.mu.Unlock()

	close(first)
	select {
	case <-gone:
	case <-time.After(time.Second):
		t.Fatal("Send's teardown did not follow the stream that accepted the prompt")
	}
	shut := func(ch chan struct{}) (closed bool) {
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}
	if shut(second) {
		t.Error("the successor stream was torn down by the predecessor's teardown")
	}
}

// TestWebApprovalTimesOut pins the bounded decision wait on the web surface
// itself: a live stream that never answers cannot hold the approval open
// indefinitely. The timeout is supplied so the branch is reachable without
// waiting out the shared 5m bound.
func TestWebApprovalTimesOut(t *testing.T) {
	buf := newSyncBuffer()
	view := &sseView{w: buf}
	ctrlCh := make(chan control.Msg, 4)
	ws := &webServer{
		view:    view,
		sseDone: make(chan struct{}),
		ctrlCh:  ctrlCh,
		am:      newAnswerMap(),
	}
	var idGen atomic.Int64
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go forwardCtrl(ctx, ctrlCh, view, ws.am, &idGen)

	begin := time.Now()
	if control.ApproveWithin(context.Background(), sseSurface{ws: ws}, 40*time.Millisecond, "call-1", "bash", "{}") {
		t.Fatal("approval approved with no client answer")
	}
	if elapsed := time.Since(begin); elapsed > 2*time.Second {
		t.Fatalf("approval waited %v past its bound", elapsed)
	}
	waitForFrame(t, buf, "ctrl.approval")
}

// TestInstallControlBridgesQuestion pins the question half of the installer: the
// question tool is routed through the shared bridge and answers come back
// formatted.
func TestInstallControlBridgesQuestion(t *testing.T) {
	ch := make(chan control.Msg, 4)
	sess := &agentSession{
		toolReg: tools.NewRegistry(),
	}
	question := &tools.QuestionTool{}
	sess.toolReg.Register(question)

	installControlBridges(sess, engine.CtrlSurface{Ch: ch})

	answers := make(chan []string, 1)
	go func() {
		answers <- question.Handler()(context.Background(), []tools.QuestionEntry{
			{Header: "Deploy", Question: "Ship it?", Options: []tools.QuestionOption{{Label: "yes"}}},
		})
	}()

	select {
	case msg := <-ch:
		question, ok := msg.(*control.Question)
		if !ok {
			t.Fatalf("surface received %T, want *control.Question", msg)
		}
		question.AnswerCh <- "yes"
	case <-time.After(2 * time.Second):
		t.Fatal("question prompt never reached the surface")
	}

	select {
	case got := <-answers:
		if len(got) != 1 || got[0] != "Deploy: yes" {
			t.Errorf("answers = %v, want [Deploy: yes]", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("question handler never returned")
	}
}

// TestInstallControlBridgesWithoutQuestionTool pins the defensive path: a
// session whose registry has no question tool still gets the approval bridge
// and nothing panics.
func TestInstallControlBridgesWithoutQuestionTool(t *testing.T) {
	sess := &agentSession{}
	installControlBridges(sess, engine.CtrlSurface{Ch: make(chan control.Msg, 1)})
	if sess.approveCallFn == nil {
		t.Fatal("approval bridge missing for a session without a question tool")
	}
}

// TestSubAgentApproveCtx (yaah-mow8 PR B): only an ask session with an
// attached call-id bridge installs the sub-agent approval hook. The hook
// forwards the external agent's request with the reserved external-ask
// call id and the args bounded to the abbreviation a yaah tool ask gets.
func TestSubAgentApproveCtx(t *testing.T) {
	apprCall := func(ctx context.Context, callID, name, args string) bool {
		return callID == control.ExternalAgentAskCallID && name == "shell" && args != ""
	}
	for _, tc := range []struct {
		name string
		call func(ctx context.Context, callID, name, args string) bool
		mode string
		want bool
	}{
		{name: "ask_installs", call: apprCall, mode: "ask", want: true},
		{name: "allow_installs_nothing", call: apprCall, mode: "allow"},
		{name: "deny_installs_nothing", call: apprCall, mode: "deny"},
		{name: "no_bridge_installs_nothing", call: nil, mode: "ask"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := subAgentApproveCtx(context.Background(), tc.call, tc.mode)
			fn := jobs.SubAgentApproveFrom(ctx)
			if tc.want && fn == nil {
				t.Fatal("approval hook missing")
			}
			if !tc.want {
				if fn != nil {
					t.Fatal("approval hook installed for a posture that must deny")
				}
				return
			}
			if !fn(context.Background(), "shell", `{"command":"ls"}`) {
				t.Fatal("hook did not forward tool and args with the external-ask call id")
			}
		})
	}
	t.Run("args_are_bounded", func(t *testing.T) {
		var gotArgs string
		ctx := subAgentApproveCtx(context.Background(), func(_ context.Context, _, _, args string) bool {
			gotArgs = args
			return true
		}, "ask")
		long := strings.Repeat("x", approvalAskArgsLimit+50)
		if !jobs.SubAgentApproveFrom(ctx)(context.Background(), "shell", long) {
			t.Fatal("hook did not forward")
		}
		if len([]rune(gotArgs)) > approvalAskArgsLimit {
			t.Fatalf("forwarded args = %d runes, want <= %d", len([]rune(gotArgs)), approvalAskArgsLimit)
		}
	})
}

// TestDispatchApproveCtx (yaah-mow8, review finding: pin the runPrompt
// wiring): the session-level seam installs the external-agent approval hook
// from the session's own state — present for an ask session with a call-id
// bridge, absent for allow/deny postures and for a session with no bridge.
func TestDispatchApproveCtx(t *testing.T) {
	newAskSession := func() *agentSession {
		s := &agentSession{}
		s.SetApproveCallFn(func(context.Context, string, string, string) bool { return true })
		return s
	}
	t.Run("ask_with_bridge_installs", func(t *testing.T) {
		if jobs.SubAgentApproveFrom(newAskSession().dispatchApproveCtx(context.Background())) == nil {
			t.Fatal("hook missing for an ask session with an approval bridge")
		}
	})
	for _, mode := range []string{"allow", "deny"} {
		t.Run(mode+"_installs_nothing", func(t *testing.T) {
			s := newAskSession()
			if err := s.SetApprovalMode(mode); err != nil {
				t.Fatalf("SetApprovalMode(%q): %v", mode, err)
			}
			if jobs.SubAgentApproveFrom(s.dispatchApproveCtx(context.Background())) != nil {
				t.Fatalf("hook installed for a %s session", mode)
			}
		})
	}
	t.Run("no_bridge_installs_nothing", func(t *testing.T) {
		s := &agentSession{}
		if jobs.SubAgentApproveFrom(s.dispatchApproveCtx(context.Background())) != nil {
			t.Fatal("hook installed for a session without an approval bridge")
		}
	})
}
