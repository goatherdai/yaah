package dispatch

import (
	"context"
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// hostChangedSinceBasis lists the paths that changed on the host after the
// dispatch basis was captured. The basis state carries the host's dirty tree at
// dispatch, so a pre-existing modification that the proposal also touches is
// not a collision — the proposal built on that exact content.
func (p *retainedProposal) hostChangedSinceBasis(ctx context.Context) ([]string, error) {
	if p.basisState.Backend == "" {
		return nil, fmt.Errorf("no recorded host basis; use discard")
	}
	if p.mgr == nil || p.parentID == "" {
		return nil, fmt.Errorf("the host root scope is no longer available")
	}
	parent, ok := p.mgr.Get(p.parentID)
	if !ok {
		return nil, fmt.Errorf("the host root scope is no longer available")
	}
	sb := parent.Sandbox()
	if sb == nil {
		return nil, fmt.Errorf("the host root has no workspace sandbox")
	}
	_, files, err := sb.Diff(ctx, p.basisState, 0)
	if err != nil {
		return nil, err
	}
	return normalizeHostDiffPaths(sb.Backend(), files)
}

// normalizeHostDiffPaths maps a host sandbox's diff output onto repo-relative
// slash paths for the collision guard. The git backend already reports
// workdir-relative paths; a snapshot-style backend reports absolute in-sandbox
// paths, which would compare unequal to every manifest path and silently empty
// the overlap set. Refuse anything but git rather than fail open.
func normalizeHostDiffPaths(backend string, paths []string) ([]string, error) {
	if backend != "git" {
		return nil, fmt.Errorf("host root backend is %q; basis-relative collision checks are only defined for the git backend", backend)
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, path.Clean(filepath.ToSlash(p)))
	}
	return out, nil
}

// hostChangedPaths lists the paths the host working tree has changed relative to
// its HEAD, including untracked files. It is a diagnostic/test helper, not
// apply's guard: apply compares against the dispatch basis (hostChangedSinceBasis),
// because pre-existing dirty paths are part of that basis. This helper's
// --untracked-files=all view is therefore broader than the guard's view.
//
// A repository git cannot read is an error rather than an empty list, so a
// caller cannot mistake an unreadable repository for "nothing changed".
func hostChangedPaths(ctx context.Context, repoPath string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", repoPath,
		"status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git status: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	fields := strings.Split(string(out), "\x00")
	var paths []string
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if f == "" {
			continue
		}
		if len(f) < 4 || f[2] != ' ' {
			return nil, fmt.Errorf("unexpected git status entry %q", f)
		}
		paths = append(paths, path.Clean(filepath.ToSlash(f[3:])))
		// --no-renames should make this unreachable, but a rename record
		// carries a second path and silently ignoring it would under-report
		// the host's changes.
		if f[0] == 'R' || f[0] == 'C' || f[1] == 'R' || f[1] == 'C' {
			if i+1 < len(fields) && fields[i+1] != "" {
				i++
				paths = append(paths, path.Clean(filepath.ToSlash(fields[i])))
			}
		}
	}
	return paths, nil
}

// overlappingPaths returns the manifest paths that the host has also changed,
// sorted. Comparison is on the cleaned slash path, the same normalization both
// producers emit.
func overlappingPaths(deltaPaths, hostPaths []string) []string {
	set := make(map[string]bool, len(hostPaths))
	for _, p := range hostPaths {
		set[PathKey(path.Clean(filepath.ToSlash(p)))] = true
	}
	var overlap []string
	for _, p := range deltaPaths {
		if set[PathKey(path.Clean(p))] {
			overlap = append(overlap, p)
		}
	}
	sort.Strings(overlap)
	return overlap
}

// unionPathLists merges two sorted-unique path lists into one, sorted.
func unionPathLists(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, p := range list {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}

// driftedApplyPaths lists the proposal-owned paths whose current content in
// the parent working tree no longer matches the dispatch basis. Content
// decides, not the tree-diff capture: the basis state records the exact
// dispatch-time tree (Capture stages the dirty working tree, so a
// pre-existing modification is part of the basis and never fires here),
// while the kernel-side drift/diff capture is documented unreliable for
// working-tree rewrites (yaah-610z: a same-size edit written moments after
// the dispatch was intermittently absent from the drift list). A
// path_disjoint apply whole-path overwrites whatever the parent has on disk,
// so a drifted owned path is silent data loss unless refused PRE-write —
// this is apply's guard, cloning the proven proposalPathDrifted authority
// from the three-way merge. The parentDrift hint only ever widens the set;
// a basis that cannot be read for a path counts that path as drifted (the
// proposal_merge.go unbasisable precedent: none of the strategies may run
// on a guess).
//
// Applicable where the parent world is a repository on disk — worktree
// outputs and host-target deltas. Where it is not (no repository path),
// the guard has no content to read and reports nothing: the kernel's own
// checks remain the authority there. Session-target deltas resolve
// against the session container and keep their sessionChangedSinceBasis
// guard.
func (p *retainedProposal) driftedApplyPaths(ctx context.Context) []string {
	if p.repoPath == "" {
		return nil
	}
	hints := make(map[string]bool)
	if drift, err := p.parentDrift(ctx); err == nil {
		for _, path := range drift {
			hints[PathKey(normalizeProposalPath(path))] = true
		}
	}
	eol := newEOLNormalization(ctx, p.repoPath)
	var drifted []string
	for _, rel := range p.changedFiles() {
		hinted := hints[PathKey(normalizeProposalPath(rel))]
		base, baseExists, err := p.baseContentFull(ctx, rel)
		if err != nil {
			drifted = append(drifted, rel)
			continue
		}
		current, currentExists, err := p.parentContentFull(ctx, rel)
		if err != nil {
			drifted = append(drifted, rel)
			continue
		}
		if proposalPathDrifted(hinted, rel, eol, base, baseExists, current, currentExists) {
			drifted = append(drifted, rel)
		}
	}
	return drifted
}
