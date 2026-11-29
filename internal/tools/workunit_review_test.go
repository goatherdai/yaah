package tools

import (
	"context"
	"fmt"
	"strings"
	"testing"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
)

// TestSupervisorToolProtectsWorkUnitRoots pins the operator-facing guard:
// halt/redirect/revert against a work-unit root must be refused exactly as
// they are against the session root.
func TestSupervisorToolProtectsWorkUnitRoots(t *testing.T) {
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	tool := &SupervisorTool{
		RootScopeID:  "scope:session",
		RootScopeIDs: []string{"scope:wu:alpha"},
		ScopeManager: goatherd.NewScopeManager(store),
	}
	for _, action := range []string{"halt", "redirect", "revert"} {
		t.Run(action, func(t *testing.T) {
			args := fmt.Sprintf(`{"action":%q,"scope_id":"scope:wu:alpha","guidance":"stop"}`, action)
			_, err := tool.Execute(context.Background(), args)
			if err == nil {
				t.Fatalf("%s against a work-unit root unexpectedly succeeded", action)
			}
			if !strings.Contains(err.Error(), "root") {
				t.Errorf("%s error = %v, want a root-scope refusal", action, err)
			}
		})
	}
}
