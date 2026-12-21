package toolcontract

import (
	"context"
	"testing"
)

func TestCallGrantMatchesExactRawCall(t *testing.T) {
	ctx := WithCallGrants(context.Background(), []CallGrant{{
		CallID: "call-1",
		Name:   "bash",
		Args:   `{"command":"echo $(id)"}`,
	}})
	if _, ok := CallGrantFor(ctx, "call-1", "bash", `{"command":"echo $(id)"}`); !ok {
		t.Fatal("exact call grant not found")
	}
	for _, tc := range []struct {
		name   string
		callID string
		tool   string
		args   string
	}{
		{name: "different id", callID: "call-2", tool: "bash", args: `{"command":"echo $(id)"}`},
		{name: "different tool", callID: "call-1", tool: "background_process", args: `{"command":"echo $(id)"}`},
		{name: "different raw args", callID: "call-1", tool: "bash", args: `{"command":"echo $(uname)"}`},
		{name: "abbreviated args", callID: "call-1", tool: "bash", args: `{"command":"echo $(id)"...`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := CallGrantFor(ctx, tc.callID, tc.tool, tc.args); ok {
				t.Fatal("grant matched a different call")
			}
		})
	}
}

func TestApprovedCallRequiresNormalizedNonEmptyIdentity(t *testing.T) {
	grant := CallGrant{CallID: "call-1", Name: "bash", Args: "raw"}
	ctx := WithApprovedCall(context.Background(), grant)
	if !ApprovedCallMatches(ctx, "call-1", "bash", "raw") {
		t.Fatal("exact normalized grant did not match")
	}
	if ApprovedCallMatches(ctx, "", "bash", "raw") {
		t.Fatal("empty execution id matched a grant")
	}
	if ApprovedCallMatches(ctx, "call-1", "bash", "changed") {
		t.Fatal("changed args matched a grant")
	}

	emptyID := WithApprovedCall(context.Background(), CallGrant{Name: "bash", Args: "raw"})
	if ApprovedCallMatches(emptyID, "", "bash", "raw") {
		t.Fatal("direct execution without a call id matched an empty-id grant")
	}
}

func TestHumanOnlyContext(t *testing.T) {
	ctx := context.Background()
	if HumanOnlyFromContext(ctx) {
		t.Fatal("background context is human-only")
	}
	ctx = WithHumanOnly(ctx, true)
	if !HumanOnlyFromContext(ctx) {
		t.Fatal("human-only marker did not survive context wrapping")
	}
	if HumanOnlyFromContext(WithHumanOnly(context.Background(), false)) {
		t.Fatal("false marker made the context human-only")
	}
}
