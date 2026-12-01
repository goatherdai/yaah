package store

// workspace_root_test.go pins the additive workspace-root column (yaah-vzsw)
// against the adapter's own persistence: the run's tree must survive a round
// trip, and an unrecorded value must read back as "unrecorded" rather than as
// some invented directory. (The ALTER that upgrades a real pre-column database
// is exercised by memory.TestMigrateAddsWorkflowWorkspaceRoot; testStore opens
// a fresh schema, where the column already exists.)

import (
	"testing"
)

// TestWorkspaceRootEmptyForALegacyCheckpoint pins the adapter's compatibility
// half: a checkpoint saved with no workspace root reads back as exactly that —
// an empty string, never an invented path — so the caller's process-cwd
// fallback stays in charge.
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
