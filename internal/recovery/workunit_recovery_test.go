package recovery

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
)

func workUnitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "test"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", "-q", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return repo
}

// TestWorktreeOwnedByLinkedRepo pins the M4 ownership fix: a nested proposal
// worktree cut from a linked root worktree must be provably owned by that
// root, whose .git is a FILE rather than a directory.
func TestWorktreeOwnedByLinkedRepo(t *testing.T) {
	repo := workUnitRepo(t)
	root := filepath.Join(repo, ".yaah", "work-units", "alpha")
	rootSb := goatherdgit.NewWorktreeSandbox(repo, root)
	if err := rootSb.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create root worktree: %v", err)
	}
	t.Cleanup(func() { _ = rootSb.Destroy(context.Background()) })

	nested := filepath.Join(root, ".yaah", "goatherd-worktrees", "proposal-1")
	nestedSb := goatherdgit.NewWorktreeSandbox(root, nested)
	if err := nestedSb.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create nested worktree: %v", err)
	}
	t.Cleanup(func() { _ = nestedSb.Destroy(context.Background()) })

	if !IsRegisteredWorktree(context.Background(), root, nested) {
		t.Error("nested worktree is not registered with W")
	}
	if !WorktreeOwnedBy(root, nested) {
		t.Error("WorktreeOwnedBy(W, nested) = false; janitor/prune would refuse a valid nested worktree")
	}
	if !WorktreeOwnedBy(repo, nested) {
		t.Error("WorktreeOwnedBy(R, nested) = false; the shared common dir should prove ownership")
	}
}
