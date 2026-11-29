package memory

import (
	"path/filepath"
	"testing"
)

func TestSessionBackgroundJobsRoundTripAndOwnership(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	job := SessionBackgroundJob{
		ID: "bg-1", Role: "reviewer", Description: "review", Status: "completed",
		Result: `{"verdict":"ok"}`, ResultAvailable: true, ResultTotalBytes: 16,
		StartedAt: 100, DurationMs: 250,
	}
	if err := db.SaveSessionBackgroundJob("sess-1", job); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSessionBackgroundJob("sess-2", SessionBackgroundJob{ID: "bg-1", Status: "failed"}); err != nil {
		t.Fatal(err)
	}

	rows, err := db.ListSessionBackgroundJobs("sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "bg-1" || rows[0].Result != job.Result || rows[0].DurationMs != 250 {
		t.Fatalf("sess-1 rows = %+v", rows)
	}

	if err := db.DeleteSessionBackgroundJob("sess-1", "bg-1"); err != nil {
		t.Fatal(err)
	}
	rows, err = db.ListSessionBackgroundJobs("sess-1")
	if err != nil || len(rows) != 0 {
		t.Fatalf("sess-1 rows after delete = %+v, err %v", rows, err)
	}
	rows, err = db.ListSessionBackgroundJobs("sess-2")
	if err != nil || len(rows) != 1 {
		t.Fatalf("sess-2 rows = %+v, err %v", rows, err)
	}
}
