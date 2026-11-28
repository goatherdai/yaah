package jobs

import (
	"context"
	"testing"
)

// TestSubAgentApproveContext (yaah-mow8): the approval bridge is a
// context-key contract like the rest of the sub-agent I/O surface — absent
// means deny, a nil fn installs nothing, and an installed hook is readable
// back by the external-agent runner.
func TestSubAgentApproveContext(t *testing.T) {
	t.Run("absent_is_nil", func(t *testing.T) {
		if fn := SubAgentApproveFrom(context.Background()); fn != nil {
			t.Fatalf("SubAgentApproveFrom on bare ctx = %v, want nil", fn)
		}
	})
	t.Run("nil_fn_installs_nothing", func(t *testing.T) {
		if ctx := WithSubAgentApprove(context.Background(), nil); SubAgentApproveFrom(ctx) != nil {
			t.Fatal("nil fn must not install a hook")
		}
	})
	t.Run("nil_fn_cannot_shadow_installed_hook", func(t *testing.T) {
		base := WithSubAgentApprove(context.Background(), func(context.Context, string, string) bool { return true })
		if fn := SubAgentApproveFrom(WithSubAgentApprove(base, nil)); fn == nil {
			t.Fatal("a nil fn installed later must not displace the earlier hook")
		}
	})
	t.Run("hook_round_trip", func(t *testing.T) {
		var gotTool, gotArgs string
		ctx := WithSubAgentApprove(context.Background(), func(_ context.Context, tool, args string) bool {
			gotTool, gotArgs = tool, args
			return true
		})
		if !SubAgentApproveFrom(ctx)(context.Background(), "bash", `{"cmd":"ls"}`) {
			t.Fatal("installed hook returned false")
		}
		if gotTool != "bash" || gotArgs != `{"cmd":"ls"}` {
			t.Fatalf("hook saw tool=%q args=%q", gotTool, gotArgs)
		}
	})
}
