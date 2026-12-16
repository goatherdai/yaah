package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceRegistryAddListRemovePersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "workspaces.json")
	reg, err := NewWorkspaceRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reg.List(); len(got) != 0 {
		t.Fatalf("initial list = %+v, want empty", got)
	}

	dirA := t.TempDir()
	dirB := t.TempDir()
	wsA, err := reg.Add(dirA)
	if err != nil {
		t.Fatalf("Add A: %v", err)
	}
	if wsA.Name != filepath.Base(dirA) || wsA.Path != dirA || wsA.ID == "" {
		t.Fatalf("workspace A = %+v", wsA)
	}
	// Duplicate add is idempotent.
	dup, err := reg.Add(dirA + string(os.PathSeparator))
	if err != nil {
		t.Fatalf("duplicate Add: %v", err)
	}
	if dup != wsA {
		t.Fatalf("duplicate Add = %+v, want %+v", dup, wsA)
	}
	wsB, err := reg.Add(dirB)
	if err != nil {
		t.Fatalf("Add B: %v", err)
	}
	if got := reg.List(); len(got) != 2 {
		t.Fatalf("list length = %d, want 2", len(got))
	}

	// Re-open from disk: registry persists.
	reloaded, err := NewWorkspaceRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.List(); len(got) != 2 || got[0].ID != wsA.ID || got[1].ID != wsB.ID {
		t.Fatalf("reloaded list = %+v", got)
	}

	if err := reloaded.Remove(wsA.ID); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if got := reloaded.List(); len(got) != 1 || got[0].ID != wsB.ID {
		t.Fatalf("after remove = %+v", got)
	}
}

func TestWorkspaceRegistryRejectsInvalidPaths(t *testing.T) {
	reg, err := NewWorkspaceRegistry(filepath.Join(t.TempDir(), "workspaces.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Add(""); err == nil {
		t.Fatal("Add(\"\") succeeded, want error")
	}
	if _, err := reg.Add(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("Add(missing) succeeded, want error")
	}
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Add(file); err == nil {
		t.Fatal("Add(file) succeeded, want error")
	}
}
