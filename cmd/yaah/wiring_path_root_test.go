package yaah

// wiring_path_root_test.go pins the fail-closed contract of sessionPathRoot
// (yaah-ypqn): the delegate tool strips a session root out of a dispatch brief
// only when that root IS the repository top level, because that is the anchor
// the child's own file tools resolve relative paths at. A session started in a
// subdirectory would otherwise rewrite the brief into a path relative to the
// wrong anchor — silently a different file, which is worse than the refusal the
// rewrite exists to spare. Anything unproven passes the brief through
// unchanged, which is the pre-rewrite behaviour.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goatherdai/yaah/internal/cwdpath"
	"github.com/goatherdai/yaah/internal/tools"
)

func TestSessionPathRootIsOnlyTheRepoTopLevel(t *testing.T) {
	// Spell the fixture root the way production canonicalizes it, so the
	// fixture and the code under test agree on every platform by construction
	// rather than by luck. cwdpath.Canonical is that spelling: sessionPathRoot's
	// gate compares cwdpath.Canonical(root) against dispatch.CanonicalRepoRoot's
	// answer — which is cwdpath.Canonical applied to git's own reply — and the
	// validator it reads canonicalizes a configured WorkspaceRoot with the same
	// filepath.Abs + filepath.EvalSymlinks. A canonical root is therefore a fixed
	// point of every half, and the cwd half, which sessionPathRoot returns
	// verbatim, is already the one spelling that comparison resolves to. Two
	// hosts need it: macOS, where the temp directory is a symlink (/var ->
	// /private/var), and Windows, where t.TempDir() is an 8.3 short name
	// (C:\Users\RUNNER~1) that EvalSymlinks resolves to the long spelling
	// (C:\Users\runneradmin).
	repo, err := cwdpath.Canonical(newCmdGitRepo(t))
	if err != nil {
		t.Fatalf("canonicalize fixture repo: %v", err)
	}
	sub := filepath.Join(repo, "internal", "tools")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", sub, err)
	}
	// A local session always carries a validator; its empty WorkspaceRoot is
	// the no-containment shape, which resolves relative paths at the cwd.
	validator := func(root string) *tools.PathValidator {
		return tools.NewPathValidator(root, false, nil)
	}

	t.Run("a cwd at the repo top level is the root", func(t *testing.T) {
		ws := &workspaceStage{cwd: repo, pathValidator: validator("")}
		if got := sessionPathRoot(ws); got != repo {
			t.Fatalf("sessionPathRoot = %q, want %q", got, repo)
		}
	})

	t.Run("a cwd in a repo subdirectory yields no root", func(t *testing.T) {
		ws := &workspaceStage{cwd: sub, pathValidator: validator("")}
		if got := sessionPathRoot(ws); got != "" {
			t.Fatalf("sessionPathRoot = %q, want empty: a subdirectory is not the child's anchor", got)
		}
	})

	t.Run("a configured workspace root at the top level is the root", func(t *testing.T) {
		ws := &workspaceStage{cwd: sub, pathValidator: validator(repo)}
		if got := sessionPathRoot(ws); got != repo {
			t.Fatalf("sessionPathRoot = %q, want %q", got, repo)
		}
	})

	t.Run("a configured workspace root below the top level yields no root", func(t *testing.T) {
		ws := &workspaceStage{cwd: repo, pathValidator: validator(sub)}
		if got := sessionPathRoot(ws); got != "" {
			t.Fatalf("sessionPathRoot = %q, want empty: a subdirectory is not the child's anchor", got)
		}
	})

	t.Run("a directory that is not a repo top level yields no root", func(t *testing.T) {
		ws := &workspaceStage{cwd: t.TempDir(), pathValidator: validator("")}
		if got := sessionPathRoot(ws); got != "" {
			t.Fatalf("sessionPathRoot = %q, want empty", got)
		}
	})

	t.Run("a container session yields no root", func(t *testing.T) {
		// The parent prints /workspace paths there, so no host directory
		// prefixes anything in the brief.
		ws := &workspaceStage{cwd: repo, sessionSandbox: &tools.SessionSandbox{}}
		if got := sessionPathRoot(ws); got != "" {
			t.Fatalf("sessionPathRoot = %q, want empty for a container session", got)
		}
	})

	t.Run("a session with no path validator yields no root", func(t *testing.T) {
		ws := &workspaceStage{cwd: repo}
		if got := sessionPathRoot(ws); got != "" {
			t.Fatalf("sessionPathRoot = %q, want empty", got)
		}
	})

	t.Run("a nil workspace yields no root", func(t *testing.T) {
		if got := sessionPathRoot(nil); got != "" {
			t.Fatalf("sessionPathRoot(nil) = %q, want empty", got)
		}
	})
}
