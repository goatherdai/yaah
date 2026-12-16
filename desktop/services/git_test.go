package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func initGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test User"},
	} {
		if _, err := runGit(dir, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := GitStage(dir, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := GitCommit(dir, "initial"); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestGitStatusStageCommitLog(t *testing.T) {
	dir := initGitRepo(t)
	status, err := GitStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if status.Branch != "main" || len(status.Files) != 0 {
		t.Fatalf("initial status = %+v", status)
	}

	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\nworld\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err = GitStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Files) != 2 {
		t.Fatalf("status files = %+v, want 2", status.Files)
	}
	foundA, foundB := false, false
	for _, f := range status.Files {
		if f.Path == "a.txt" && f.Status == "M" && !f.Staged {
			foundA = true
		}
		if f.Path == "b.txt" && f.Status == "??" && !f.Staged {
			foundB = true
		}
	}
	if !foundA || !foundB {
		t.Fatalf("status files = %+v, want modified a.txt and untracked b.txt", status.Files)
	}

	diff, err := GitDiff(dir, "a.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "+world") {
		t.Fatalf("diff = %q, want added line", diff)
	}

	if err := GitStage(dir, []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	status, err = GitStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range status.Files {
		if f.Path == "a.txt" && !f.Staged {
			t.Fatalf("a.txt not staged: %+v", f)
		}
	}
	if err := GitCommit(dir, "second commit"); err != nil {
		t.Fatal(err)
	}
	log, err := GitLog(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 || log[0].Subject != "second commit" || log[1].Subject != "initial" {
		t.Fatalf("log = %+v", log)
	}

	if err := GitStage(dir, []string{"b.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := GitUnstage(dir, []string{"b.txt"}); err != nil {
		t.Fatal(err)
	}
	status, err = GitStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range status.Files {
		if f.Path == "b.txt" && f.Staged {
			t.Fatalf("b.txt still staged: %+v", f)
		}
	}

	branches, err := GitBranches(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(branches) != 1 || branches[0].Name != "main" || !branches[0].Current {
		t.Fatalf("branches = %+v", branches)
	}
}

func TestGitStatusPreservesSpecialPaths(t *testing.T) {
	dir := initGitRepo(t)
	tabName := "tab\tname.txt"
	cafeName := "café.txt"
	for _, name := range []string{tabName, cafeName} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := GitStage(dir, []string{name}); err != nil {
			t.Fatalf("stage %q: %v", name, err)
		}
	}
	if err := GitCommit(dir, "special names"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, tabName), []byte("y\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	renamed := "café-renamed.txt"
	if _, err := runGit(dir, "mv", cafeName, renamed); err != nil {
		t.Fatal(err)
	}

	status, err := GitStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]GitFile{}
	for _, f := range status.Files {
		byPath[f.Path] = f
	}
	if _, ok := byPath[tabName]; !ok {
		t.Fatalf("missing tab path in %+v", status.Files)
	}
	if _, ok := byPath[renamed]; !ok {
		t.Fatalf("missing renamed path in %+v", status.Files)
	}
	if _, ok := byPath[cafeName]; ok {
		t.Fatalf("original rename path should not appear: %+v", status.Files)
	}

	list, err := ListFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, f := range list.Files {
		found[f] = true
	}
	if !found[tabName] || !found[renamed] {
		t.Fatalf("ListFiles paths = %v, want tab and renamed entries", list.Files)
	}
}
