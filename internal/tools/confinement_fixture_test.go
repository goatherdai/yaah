package tools

// confinement_fixture_test.go holds the shared fixtures of the two
// confinement acceptance tests (yaah-aujs): the linked-worktree layout both
// probe — the shape a retained dispatch actually runs in — and the generic
// out-of-root boundary denial both close with. Before this file, each test
// hand-rolled its own copy, so a change to the retained layout had to be
// made twice or the probes would silently drift apart; one helper now keeps
// them pinned to the same world.
//
// The git-index refusal (and its [yaah] hint) is deliberately NOT here: that
// leg asserts a design rule of the retained lane (the orchestrator commits
// at settlement), and it belongs to the build acceptance that documents it.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// linkedWorktreeFixture builds the real retained layout: a main repository
// plus a LINKED worktree, whose git dir (<repo>/.git/worktrees/<name>) and
// object store (<repo>/.git/objects) live outside the worktree — outside the
// jail's writable root. A plain `git init` fixture would keep .git inside the
// root and hide the confinement rules that ride on that split.
func linkedWorktreeFixture(t *testing.T) (repo, worktree string) {
	t.Helper()
	repo = filepath.Join(t.TempDir(), "repo")
	worktree = filepath.Join(t.TempDir(), "worktree")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	hostGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, gerr := cmd.CombinedOutput(); gerr != nil {
			t.Fatalf("git %v: %v\n%s", args, gerr, out)
		}
	}
	hostGit("init", "-q", "-b", "main", ".")
	hostGit("-c", "user.email=fixture@example.com", "-c", "user.name=Fixture", "commit", "-q", "--allow-empty", "-m", "seed")
	hostGit("worktree", "add", "-q", "-b", "retained", worktree, "main")
	return repo, worktree
}

// seedWorktreeFile writes one fixture file into the worktree. Fatal, not
// error: a fixture that failed to seed invalidates every leg that follows.
func seedWorktreeFile(t *testing.T, worktree, rel, body string) {
	t.Helper()
	if werr := os.WriteFile(filepath.Join(worktree, rel), []byte(body), 0o644); werr != nil {
		t.Fatalf("seed %s: %v", rel, werr)
	}
}

// assertOutOfRootWriteRefused runs one shell redirection at an outside path
// through the jailed workspace and asserts the kernel refused it — the
// boundary check both acceptance tests close with. The refusal must be a
// DENIAL, not a launch failure (ExitCode -1 means the jail never established,
// and the leg would pass vacuously by never writing the file), the kernel's
// "Permission denied" must be on stderr so an unrelated non-zero exit cannot
// pass for a denial, and the file must not exist. outside must be a path
// outside the workspace's writable root, which the caller derives.
func assertOutOfRootWriteRefused(t *testing.T, ctx context.Context, ws *localWorkspace, outside string) {
	t.Helper()
	shell, flag := ws.Shell()
	res, rerr := ws.Exec(ctx, ExecRequest{
		Command: shell, Args: []string{flag, "echo no > " + outside}, SeparateStreams: true,
	})
	if res.ExitCode == -1 {
		t.Fatalf("the jail must establish, so the refusal is a denial and not a launch failure: %v", rerr)
	}
	if res.ExitCode == 0 {
		t.Fatalf("the boundary must hold; %s was written", outside)
	}
	if !strings.Contains(res.Stderr, "Permission denied") {
		t.Fatalf("the refusal must be a kernel denial, got exit=%d stderr=%q", res.ExitCode, res.Stderr)
	}
	if _, statErr := os.Stat(outside); !os.IsNotExist(statErr) {
		t.Fatalf("the out-of-root file must not exist (stat err = %v)", statErr)
	}
}
