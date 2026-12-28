package dispatch

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/goatherdai/yaah/internal/tools/substrate"
)

// retainedWorktreeRoot returns the absolute parent directory for retained
// worktrees.
func retainedWorktreeRoot(rt RetainedRuntime) string {
	root := rt.WorktreeRoot
	if root == "" {
		root = filepath.Join(rt.RepoPath, ".yaah", "goatherd-worktrees")
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	return root
}

// retainedWorktreePath returns the worktree directory for a proposal.
func retainedWorktreePath(rt RetainedRuntime, id string) string {
	safe := strings.NewReplacer(":", "-", "/", "-", "\\", "-").Replace(id)
	return filepath.Join(retainedWorktreeRoot(rt), safe)
}

// ensureWorktreeRootExcluded makes the retained-worktree root invisible to the
// target repo's git status. The .yaah/ entry in yaah's own .gitignore only
// protects yaah's checkout; when retained_repo_path points at a different repo,
// that repo would otherwise see the worktrees as untracked content (and could
// sweep them into a commit — the kernel's CleanPreserveUntracked policy would
// evacuate them). We append the
// root — relative to that repo — to its .git/info/exclude, a local, uncommitted
// exclusion.
func ensureWorktreeRootExcluded(ctx context.Context, rt RetainedRuntime) error {
	repoPath, err := filepath.Abs(rt.RepoPath)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(repoPath, retainedWorktreeRoot(rt))
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil // root is outside the repo; nothing to exclude
	}
	return appendGitInfoExclude(ctx, repoPath, filepath.ToSlash(rel))
}

// ensureWorktreeScratchExcluded hides yaah's in-worktree bookkeeping paths from
// the worktree's own git staging. The runtime's basis capture and seal stage
// the tree (`git add -A` into a scratch index), which honours the standard
// ignore machinery: confinement redirects (the .yaah-scratch tree — housekeeping
// writes, HOME shims, a worker-seeded GOMODCACHE) and any .yaah state inside the
// worktree are bookkeeping, never deliverables, so without this exclude they
// sweep into the sealed proposal diff (yaah-2sxa). Fail-closed where
// ensureWorktreeRootExcluded is best-effort: without these lines the seal is
// wrong, so a refusal is better than a silent sweep.
func ensureWorktreeScratchExcluded(ctx context.Context, wtPath string) error {
	for _, rel := range []string{substrate.ConfinementScratchName + "/", ".yaah/"} {
		if err := appendGitInfoExcludeLiteral(ctx, wtPath, rel); err != nil {
			return err
		}
	}
	return nil
}

// appendGitInfoExclude appends a relative path (gitignore syntax, directory
// semantics) to the target repo's .git/info/exclude, unless already present.
func appendGitInfoExclude(ctx context.Context, repoPath, rel string) error {
	return appendGitInfoExcludeLiteral(ctx, repoPath, strings.TrimSuffix(rel, "/")+"/")
}

// appendGitInfoExcludeLiteral appends a literal gitignore pattern (a file
// path must not get the directory slash appendGitInfoExclude adds).
func appendGitInfoExcludeLiteral(ctx context.Context, repoPath, line string) error {
	excludePath, err := gitInfoExcludePath(ctx, repoPath)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(excludePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	for _, existing := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(existing) == line {
			return nil // already present
		}
	}

	f, err := os.OpenFile(excludePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
		if _, err := f.WriteString("\n"); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(f, "%s\n", line)
	return err
}

// gitInfoExcludePath resolves the absolute path of the target repo's
// .git/info/exclude, handling linked worktrees (where .git is a file).
func gitInfoExcludePath(ctx context.Context, repoPath string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	cmd.Dir = repoPath
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// runWorktreeBootstrap runs the configured bootstrap command inside a freshly
// created worktree. A git worktree checks out tracked files only, so a repo
// whose build needs gitignored artifacts (node_modules, caches, .env) recreates
// them here.
func runWorktreeBootstrap(ctx context.Context, dir, command string) error {
	shell, shellArg := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, shellArg = "pwsh", "-Command"
		if _, err := exec.LookPath("pwsh"); err != nil {
			shell, shellArg = "powershell", "-Command"
		}
	}
	cmd := exec.CommandContext(ctx, shell, shellArg, command)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
