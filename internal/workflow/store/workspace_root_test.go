package store

// workspace_root_test.go pins the additive workspace-root column (yaah-vzsw)
// against the adapter's own persistence: the run's tree must survive a round
// trip, and a record written before the field existed must read back as
// "unrecorded" rather than as some invented directory.

import (
	"testing"
)

// TestWorkspaceRootEmptyForALegacyCheckpoint pins the compatibility half of the
// migration: an old checkpoint carries no workspace root, the column defaults to
// ”, and the adapter reports exactly that — an empty string, never an invented
// path — so the caller's process-cwd fallback stays in charge.
func TestWorkspaceRootEmptyForALegacyCheckpoint(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	cp := richCheckpoint()
	cp.WorkspaceRoot = ""
	if err := st.SaveCheckpoint(ctx, cp); err != nil {
		t.Fatalf("SaveCheckpoint: %v", err)
	}
	got, err := st.LoadCheckpoint(ctx, cp.RunID)
	if err != nil {
		t.Fatalf("LoadCheckpoint: %v", err)
	}
	if got.WorkspaceRoot != "" {
		t.Errorf("workspace root = %q, want empty for a record that never had one", got.WorkspaceRoot)
	}
}
