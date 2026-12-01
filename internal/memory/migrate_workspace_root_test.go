package memory

import (
	"path/filepath"
	"testing"
)

// TestMigrateAddsWorkflowWorkspaceRoot exercises the additive migration itself
// (yaah-vzsw): a workflow_runs table written before the workspace_root column
// existed gains the column on migrate, and a legacy row reads back as
// unrecorded ("") rather than an invented path. The store adapter test only
// round-trips an empty value on a fresh schema (where the ALTER is a pragma
// no-op); this pins the ALTER path that upgrades a real pre-column database.
func TestMigrateAddsWorkflowWorkspaceRoot(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Simulate a pre-column database: drop the additive column, then write a
	// row the way a pre-vzsw binary would have (no workspace_root at all).
	if _, err := db.sql.Exec(`ALTER TABLE workflow_runs DROP COLUMN workspace_root`); err != nil {
		t.Fatalf("drop column to simulate legacy schema: %v", err)
	}
	if _, err := db.sql.Exec(`INSERT INTO workflow_runs (run_id) VALUES ('legacy')`); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}

	// Re-run migrate: ensureColumn must re-add workspace_root with a '' default
	// and the existing row must read it back as unrecorded.
	if err := db.migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var has int
	if err := db.sql.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('workflow_runs') WHERE name = 'workspace_root'`,
	).Scan(&has); err != nil {
		t.Fatalf("pragma table_info: %v", err)
	}
	if has != 1 {
		t.Fatalf("migration did not add workflow_runs.workspace_root")
	}

	cp, err := db.LoadWorkflowCheckpoint("legacy")
	if err != nil {
		t.Fatalf("load legacy checkpoint: %v", err)
	}
	if cp.Run.WorkspaceRoot != "" {
		t.Errorf("legacy workspace root = %q, want empty (unrecorded)", cp.Run.WorkspaceRoot)
	}
}
