package engine

// control_surface_test.go — the session-side half of the control-plane bridge:
// the sub-agent approval hook installer (subAgentApproveCtx) and the session
// seam that reads its own approval state (DispatchApproveCtx). Both moved out
// of cmd/yaah/control_driver_test.go when AgentSession moved into this package
// (yaah-q5ve): the two helpers they pin are unexported here. The cmd-side
// installer tests (installControlBridges) stay in cmd/yaah.

import (
	"context"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/jobs"
)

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
	newAskSession := func() *AgentSession {
		s := NewAgentSession(Init{})
		s.SetApproveCallFn(func(context.Context, string, string, string) bool { return true })
		return s
	}
	t.Run("ask_with_bridge_installs", func(t *testing.T) {
		if jobs.SubAgentApproveFrom(newAskSession().DispatchApproveCtx(context.Background())) == nil {
			t.Fatal("hook missing for an ask session with an approval bridge")
		}
	})
	for _, mode := range []string{"allow", "deny"} {
		t.Run(mode+"_installs_nothing", func(t *testing.T) {
			s := newAskSession()
			if err := s.SetApprovalMode(mode); err != nil {
				t.Fatalf("SetApprovalMode(%q): %v", mode, err)
			}
			if jobs.SubAgentApproveFrom(s.DispatchApproveCtx(context.Background())) != nil {
				t.Fatalf("hook installed for a %s session", mode)
			}
		})
	}
	t.Run("no_bridge_installs_nothing", func(t *testing.T) {
		s := NewAgentSession(Init{})
		if jobs.SubAgentApproveFrom(s.DispatchApproveCtx(context.Background())) != nil {
			t.Fatal("hook installed for a session without an approval bridge")
		}
	})
}
