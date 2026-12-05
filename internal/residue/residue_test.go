package residue

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// yaah-8esy PR-B: the residue ledger's own contract. Its failures must all be
// the safe direction — a lost or unreadable ledger leaves worktrees
// unreclaimable, never deletable.

func TestAppendLoadPrune(t *testing.T) {
	repo := t.TempDir()

	if entries, err := Load(repo); err != nil || len(entries) != 0 {
		t.Fatalf("Load(missing) = %v, %v; want empty and no error", entries, err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	want := []Entry{
		{Owner: "sub-1", Path: "/repo/.yaah/wt-1", Repo: "/repo", SessionID: "sess-1", RecordedAt: now},
		{Owner: "sub-2", Path: "/repo/.yaah/wt-2"}, // no repo: report-only provenance
	}
	if err := Append(repo, want); err != nil {
		t.Fatalf("Append: %v", err)
	}
	got, err := Load(repo)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("Load = %#v, want 2 entries", got)
	}
	byPath := map[string]Entry{}
	for _, e := range got {
		byPath[e.Path] = e
	}
	if e := byPath["/repo/.yaah/wt-1"]; e.Repo != "/repo" || e.Owner != "sub-1" || e.SessionID != "sess-1" {
		t.Errorf("entry = %+v, want the recorded owner/repo/session", e)
	}
	if e := byPath["/repo/.yaah/wt-2"]; e.Repo != "" || e.RecordedAt.IsZero() {
		// A zero RecordedAt is stamped at append time.
		t.Errorf("entry = %+v, want an empty repo and a stamped time (%v)", e, e.RecordedAt)
	}

	// Upsert: the same path replaces its entry instead of duplicating it.
	if err := Append(repo, []Entry{{Owner: "sub-1", Path: "/repo/.yaah/wt-1", Repo: "/repo"}}); err != nil {
		t.Fatalf("Append(upsert): %v", err)
	}
	if got, _ := Load(repo); len(got) != 2 {
		t.Fatalf("Load after upsert = %#v, want 2 entries", got)
	}

	// Prune drops exactly the named paths.
	if err := Prune(repo, []string{"/repo/.yaah/wt-1"}); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	got, err = Load(repo)
	if err != nil {
		t.Fatalf("Load after prune: %v", err)
	}
	if len(got) != 1 || got[0].Path != "/repo/.yaah/wt-2" {
		t.Errorf("Load after prune = %#v, want only wt-2", got)
	}
}

// TestAppendIsBounded pins the cap: the ledger is provenance, not a history, so
// the oldest entries are dropped rather than growing without limit.
func TestAppendIsBounded(t *testing.T) {
	repo := t.TempDir()
	base := time.Now().UTC().Add(-time.Duration(maxEntries+10) * time.Minute)
	entries := make([]Entry, 0, maxEntries+10)
	for i := 0; i < maxEntries+10; i++ {
		entries = append(entries, Entry{
			Owner:      fmt.Sprintf("sub-%d", i),
			Path:       fmt.Sprintf("/repo/.yaah/wt-%d", i),
			Repo:       "/repo",
			RecordedAt: base.Add(time.Duration(i) * time.Minute),
		})
	}
	if err := Append(repo, entries); err != nil {
		t.Fatalf("Append: %v", err)
	}
	got, err := Load(repo)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got) != maxEntries {
		t.Fatalf("Load = %d entries, want the %d-entry cap", len(got), maxEntries)
	}
	// Newest kept: the last entry appended is still there, the first is not.
	seen := map[string]bool{}
	for _, e := range got {
		seen[e.Path] = true
	}
	if !seen[fmt.Sprintf("/repo/.yaah/wt-%d", maxEntries+9)] {
		t.Error("the newest entry was dropped by the cap")
	}
	if seen["/repo/.yaah/wt-0"] {
		t.Error("the oldest entry survived the cap")
	}
}

// TestCorruptLedgerIsOverwritten pins the safe-direction repair: an unparseable
// ledger must not wedge the write path forever (that would re-open the very
// window the ledger closes), so Append replaces it. Load still reports the
// corruption rather than reading it as "no orphaned worktrees".
func TestCorruptLedgerIsOverwritten(t *testing.T) {
	repo := t.TempDir()
	path := LedgerPath(repo)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("this is not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(repo); err == nil {
		t.Fatal("Load of a corrupt ledger returned no error; corruption must not read as an empty ledger")
	}
	if err := Append(repo, []Entry{{Owner: "sub-1", Path: "/repo/.yaah/wt", Repo: "/repo"}}); err != nil {
		t.Fatalf("Append over a corrupt ledger: %v", err)
	}
	got, err := Load(repo)
	if err != nil {
		t.Fatalf("Load after repair: %v", err)
	}
	if len(got) != 1 || got[0].Path != "/repo/.yaah/wt" {
		t.Errorf("Load after repair = %#v, want the new entry", got)
	}
}
