package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// deltaStep is one validated host write. Validation of the whole manifest
// happens before any step runs, so a bad path cannot leave a partial apply.
type deltaStep struct {
	abs    string
	change DeltaChange
}

// planGitDelta validates a manifest against a host repository root and resolves
// every destination. It does not touch the filesystem.
func planGitDelta(repoPath string, delta *GitDelta) ([]deltaStep, error) {
	if err := validateDelta(delta); err != nil {
		return nil, err
	}
	root, err := filepath.Abs(repoPath)
	if err != nil {
		return nil, err
	}
	steps := make([]deltaStep, 0, len(delta.Changes))
	for _, c := range delta.Changes {
		p, err := safeDeltaPath(c.Path)
		if err != nil {
			return nil, err
		}
		abs := filepath.Join(root, filepath.FromSlash(p))
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return nil, fmt.Errorf("git delta: resolve %q: %w", c.Path, err)
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) || !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("git delta: path %q resolves outside the repository root", c.Path)
		}
		steps = append(steps, deltaStep{abs: abs, change: c})
	}
	return steps, nil
}

// applyGitDelta writes a manifest onto the host tree. Whole-path replacement and
// deletion only; the git index is never touched (the orchestrator commits, as
// with every other settlement).
func applyGitDelta(_ context.Context, repoPath string, delta *GitDelta) error {
	steps, err := planGitDelta(repoPath, delta)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(repoPath)
	if err != nil {
		return err
	}
	for _, step := range steps {
		switch step.change.Kind {
		case deltaKindDelete:
			// A delete must not traverse a symlinked parent out of the repo
			// either. A missing parent makes the delete a no-op.
			if err := checkExistingParentInsideRoot(root, step.abs); err != nil {
				return fmt.Errorf("git delta: delete %s: %w", step.change.Path, err)
			}
			if err := os.Remove(step.abs); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("git delta: delete %s: %w", step.change.Path, err)
			}
		case deltaKindAdd, deltaKindModify:
			if err := ensureParentInsideRoot(root, step.abs); err != nil {
				return fmt.Errorf("git delta: write %s: %w", step.change.Path, err)
			}
			if err := atomicWriteFile(step.abs, step.change.Content, step.change.Mode.Perm()); err != nil {
				return fmt.Errorf("git delta: write %s: %w", step.change.Path, err)
			}
			// atomicWriteFile preserves an existing file's mode by design.
			// Settlement is the opposite case: the manifest is the authority,
			// so a mode-only change must land.
			if err := os.Chmod(step.abs, step.change.Mode.Perm()); err != nil {
				return fmt.Errorf("git delta: chmod %s: %w", step.change.Path, err)
			}
		}
	}
	return nil
}

// committedInTree returns which of rels are present in the tree named by
// treeish, answering "was this path committed at dispatch" for a batch of
// delete paths in one git invocation per chunk. The treeish is the recorded
// dispatch basis HEAD — never settle-time HEAD, which may have moved after the
// dispatch. A path absent from that tree is content the parent had not
// committed when the dispatch ran: a settle delete for it is spurious, because
// it reached the manifest only via the basis capture staging the parent's
// untracked files (yaah-3gxh).
//
// rels are manifest paths and are matched literally, never as globs; the batch
// is chunked so a 10,000-file manifest cannot overflow the argument vector.
func committedInTree(ctx context.Context, repoPath, treeish string, rels []string) (map[string]bool, error) {
	set := make(map[string]bool, len(rels))
	if len(rels) == 0 {
		return set, nil
	}
	const chunk = 500
	for start := 0; start < len(rels); start += chunk {
		end := start + chunk
		if end > len(rels) {
			end = len(rels)
		}
		args := append([]string{"-C", repoPath, "--literal-pathspecs", "ls-tree", "-r", "-z", treeish, "--"}, rels[start:end]...)
		cmd := exec.CommandContext(ctx, "git", args...)
		out, lerr := cmd.CombinedOutput()
		if lerr != nil {
			return nil, fmt.Errorf("classify untracked deletes: list committed paths in %s: %w: %s", treeish, lerr, strings.TrimSpace(string(out)))
		}
		for _, entry := range bytes.Split(out, []byte{0}) {
			if i := bytes.IndexByte(entry, '\t'); i >= 0 {
				set[string(entry[i+1:])] = true
			}
		}
	}
	return set, nil
}

// stripUntrackedDeletes drops delete changes for paths the parent had not
// committed at dispatch, returning the filtered manifest and the skipped paths
// so the settlement envelope can name what it deliberately did not remove. The
// caller applies the filtered manifest; the original remains the honest record
// of the proposal's declared changes.
//
// headSHA is the dispatch basis HEAD commit; it is the authority for "committed
// at dispatch". A missing basis HEAD fails closed: settlement has no tree to
// classify against, so it must not guess.
func stripUntrackedDeletes(ctx context.Context, repoPath, headSHA string, delta *GitDelta) (*GitDelta, []string, error) {
	if delta == nil || repoPath == "" {
		return delta, nil, nil
	}
	if headSHA == "" {
		return nil, nil, fmt.Errorf("no dispatch basis HEAD to classify deletes against")
	}
	var deletePaths []string
	for _, c := range delta.Changes {
		if c.Kind == deltaKindDelete {
			deletePaths = append(deletePaths, c.Path)
		}
	}
	if len(deletePaths) == 0 {
		return delta, nil, nil
	}
	committed, err := committedInTree(ctx, repoPath, headSHA, deletePaths)
	if err != nil {
		return nil, nil, err
	}
	filtered := &GitDelta{BasisRevision: delta.BasisRevision, Changes: make([]DeltaChange, 0, len(delta.Changes))}
	var skipped []string
	for _, c := range delta.Changes {
		if c.Kind == deltaKindDelete && !committed[c.Path] {
			skipped = append(skipped, c.Path)
			continue
		}
		filtered.Changes = append(filtered.Changes, c)
	}
	return filtered, skipped, nil
}

// ensureParentInsideRoot refuses to create or write through a symlinked parent
// that resolves outside the repository root, then creates the parents. The check
// runs before MkdirAll (so a symlinked ancestor cannot be followed to create
// directories outside) and again after it (so a concurrent swap cannot slip
// through).
func ensureParentInsideRoot(root, abs string) error {
	dir := filepath.Dir(abs)
	probe := dir
	for {
		if _, err := os.Lstat(probe); err == nil {
			break
		}
		next := filepath.Dir(probe)
		if next == probe {
			break
		}
		probe = next
	}
	if err := checkResolvedInsideRoot(root, probe); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return checkResolvedInsideRoot(root, dir)
}

// checkExistingParentInsideRoot guards a delete: removing a symlinked parent's
// child would otherwise delete outside the repository. A parent that does not
// exist makes the delete a no-op, which is safe.
func checkExistingParentInsideRoot(root, abs string) error {
	parent := filepath.Dir(abs)
	if _, err := os.Lstat(parent); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	return checkResolvedInsideRoot(root, parent)
}

// checkResolvedInsideRoot compares a path's resolved form with the resolved
// repository root.
func checkResolvedInsideRoot(root, p string) error {
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("resolve repo root: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return err
	}
	if !withinRoot(resolved, resolvedRoot) {
		return fmt.Errorf("path resolves outside the repository root (%s)", resolvedRoot)
	}
	return nil
}
