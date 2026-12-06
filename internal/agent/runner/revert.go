package runner

// revert.go owns the live-revert substrate facts (yaah-1050.1.3,
// yaah-k0x1): whether a dispatch's workspace can be rolled back at all,
// the pre-run snapshot a rollback restores, and the rollback itself.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
)

// revertOwnsSandbox reports whether the dispatch's sub-agent scope owns
// an ISOLATED sandbox — a workspace a revert could reset wholesale
// because no other writer shares it. A shared-lane dispatch (a plain fork
// inherits the session's sandbox; a container session's root is every
// sub-agent's workspace) fails this: a full-tree Apply would remove OTHER
// writers' changes made after the capture (yaah-1050.1.3, PR #398 review
// finding #5).
func revertOwnsSandbox(subScope *goatherd.Scope) bool {
	return subScope != nil && subScope.Sandbox() != nil && subScope.Sandbox().Capabilities().Isolated
}

// revertCanRollBack is the one reversibility predicate (yaah-k0x1): a
// revert can restore this dispatch's workspace only when the pre-run
// capture succeeded AND the scope owns an isolated sandbox. It gates both
// MarkReversible calls and the adoption path's rollback, so the snapshot's
// Reversible flag and the revert's actual capability cannot drift apart:
// a dispatch on a shared sandbox proceeds with Reversible false (design
// §4.2), and a revert claimed against it is dropped as not reversible,
// never downgraded to a redirect (design §4.6).
func revertCanRollBack(subScope *goatherd.Scope, captured bool) bool {
	return captured && revertOwnsSandbox(subScope)
}

// preRunCapture is the live-revert snapshot state (yaah-1050.1.3): the
// pre-run workspace snapshot of the CURRENT generation — captured right
// after its bridge registration, before its runOnce, and re-captured after
// every adopted handoff, so it always names the state the workspace held
// before the run that is about to start. A scope with no sandbox
// (isolated/container session, pure-causal fork) has no rollback substrate:
// ok stays false and the adoption loop surfaces a note instead of failing
// the run.
type preRunCapture struct {
	scope *goatherd.Scope
	state kerneltrace.WorkspaceState
	// ignored names the git-ignored paths the isolated worktree held when
	// the capture was taken (ignoredKey form). The runtime's Apply
	// deliberately preserves ignored content — its CleanPolicy covers the
	// untracked axis only — so this set is the difference a revert removes:
	// the ignored files the cancelled run created that the pre-run workspace
	// did not contain (yaah-04fp).
	//
	// A nil map means NO listing was taken — never "nothing was ignored" —
	// and the rollback MUST skip the ignored half on it rather than sweep
	// against it, or every ignored path would read as new and the
	// bootstrapped node_modules would go with the run's leftovers. Three
	// states produce nil: the scope owns no isolated worktree (a shared or
	// in-place sandbox), it owns one that names no host worktree (an
	// in-memory or container backing — the capture warns about this
	// degradation), or the capture itself failed (ok is false). In each of
	// them the §9 ignored-file residual stands.
	ignored   map[string]bool
	ok        bool
	attempted bool
}

// capture snapshots the workspace the current generation starts from. It
// returns the capture error instead of only warning, because a SUPERVISED
// dispatch treats it as fatal (design §4.2, yaah-ugtl): the caller decides,
// so an unsupervised dispatch keeps today's warn-and-continue behavior
// unchanged.
//
// A failed capture also CLEARS the snapshot it could not replace
// (review M4): the successor path re-captures on the same scope, so
// a stale state left behind by the prior generation is a tree some
// later read could apply — rolling the workspace back to a state an
// older incarnation started from. ok already gates every
// reader, and the state is zeroed anyway so the flag is not the only
// thing standing between a stale snapshot and an Apply.
//
// The snapshot has TWO halves, and a failure in either fails the capture
// (yaah-04fp): the kernel state, and — on an isolated worktree — the set of
// ignored paths the workspace holds. The runtime's Apply preserves ignored
// content, so without the second half a revert would restore tracked and
// untracked content and silently leave the build output the cancelled run
// created, which is the half-revert the set exists to rule out.
func (c *preRunCapture) capture(ctx context.Context) error {
	c.ok = false
	c.state = kerneltrace.WorkspaceState{}
	c.ignored = nil
	if c.scope == nil || c.scope.Sandbox() == nil {
		return nil
	}
	// Counted even when it fails: "attempted" is what the start gate
	// needs to tell a skipped capture from a successful one.
	c.attempted = true
	state, err := c.scope.Sandbox().Capture(ctx)
	if err != nil {
		slog.Warn("live revert: pre-run workspace capture failed; a revert handoff will have no snapshot to restore",
			"scope", c.scope.ID(), "err", err)
		return err
	}
	// Two git invocations, no shared snapshot: Capture above and the
	// listing below read the directory separately, so a path appearing
	// between them is recorded as pre-existing and survives the rollback.
	// That drift direction is CONSERVATIVE — the worst case is a leftover
	// file, never content the run did not own being deleted — so the
	// ordering is deliberate and must not be "fixed".
	ignored, ierr := capturedIgnoredPaths(ctx, c.scope)
	if ierr != nil {
		slog.Warn("live revert: pre-run ignored-file listing failed; a revert handoff would leave ignored files the run created",
			"scope", c.scope.ID(), "err", ierr)
		return ierr
	}
	if ignored == nil && revertOwnsSandbox(c.scope) {
		// An isolated sandbox that names no host directory (an in-memory
		// double, a container) can honour no listing at all. The capture
		// still succeeds — there is nothing to list, which is not a
		// failure — but the degradation is made visible here, and the
		// rollback skips the ignored half rather than sweeping against a
		// nil set.
		slog.Warn("live revert: no ignored-file listing was taken for this capture — this dispatch owns an isolated sandbox that names no host worktree, so a revert cannot remove the ignored files the run creates; the ignored-file residual stands",
			"scope", c.scope.ID())
	}
	c.state = state
	c.ignored = ignored
	c.ok = true
	return nil
}

// rollbackForRedirect rolls the workspace back to the previous generation's
// pre-run snapshot, the rollback that separates revert from plain redirect.
// Ownership of the workspace this rollback would touch (review finding #5):
// only an isolated worktree belongs to THIS dispatch. A container or
// shared-root sandbox is shared with other writers — a wholesale Apply would
// roll THEIR changes back too. The gate is revertCanRollBack, the same
// predicate both MarkReversible sites use, so the snapshot's Reversible flag
// and this rollback cannot drift apart; the cases below only choose WHICH
// note to surface when it does not hold.
//
// A missing substrate or snapshot skips the rollback with a warning and
// returns nil: the successor starts on the workspace as it is. A non-nil
// return is a FAILED Apply, which may already have reset part of the tree
// (the runtime resets before restore): a successor must not start "as if"
// rolled back against a partially reset workspace (review finding). The
// caller ends the dispatch and leaves the workspace for explicit inspection.
func rollbackForRedirect(baseCtx context.Context, subScope *goatherd.Scope, capture *preRunCapture, scopeID string) error {
	switch {
	case subScope == nil || subScope.Sandbox() == nil:
		slog.Warn("live revert: workspace rollback skipped — the sub-agent scope has no sandbox (isolated/container sessions have no per-sub-agent rollback substrate); the successor loop starts on the workspace as it is",
			"scope", scopeID)
	case !revertOwnsSandbox(subScope):
		// A shared sandbox is not ours to roll back: the
		// snapshot covers the full tree and applying it would
		// remove OTHER writers' changes made after capture
		// (PR #398 review finding).
		slog.Warn("live revert: workspace rollback skipped — this dispatch shares its sandbox with the root workspace and a full-tree rollback could remove other writers' changes; the successor loop starts on the workspace as it is",
			"scope", scopeID)
	case !revertCanRollBack(subScope, capture.ok): // the capture is the missing half
		slog.Warn("live revert: workspace rollback skipped — no pre-run snapshot was captured for this run; the successor loop starts on the workspace as it is",
			"scope", scopeID)
	default:
		// A fresh context for the rollback: the handoff
		// already cancelled the current generation's run
		// context, and the successor's does not exist yet,
		// so the rollback runs on its own slice of baseCtx.
		rollbackCtx, cancelRollback := context.WithCancel(baseCtx)
		err := subScope.Sandbox().Apply(rollbackCtx, capture.state)
		cancelRollback()
		if err != nil {
			return err
		}
		// The Apply above deliberately keeps ignored content (the
		// runtime's CleanPolicy is the untracked axis only), so the
		// ignored files the cancelled run created are still on disk
		// after a successful restore — build output the successor would
		// inherit and, worse, read as the pre-run state. Removing them is
		// the second half of the revert, confined to a worktree this
		// dispatch OWNS (the primitive re-checks that itself, so the
		// ownership test cannot be forgotten by a caller); the in-place
		// sandbox's repository root holds the ignored .yaah/proposals and
		// .yaah/goatherd-worktrees the host must keep (yaah-04fp).
		//
		// A nil set is "no listing was taken", NEVER "nothing was
		// ignored": sweeping against it would treat every ignored path as
		// new and delete content the workspace bootstrapped. Skip with a
		// note instead — the residual in design §9 stands, which is
		// honest, whereas deleting the worker's node_modules is not.
		if capture.ignored == nil {
			slog.Warn("live revert: ignored-file cleanup skipped — no ignored listing was taken for this capture, so the ignored files the run created (build output and the like) stay on disk; the successor loop starts on that workspace",
				"scope", scopeID)
		} else if rerr := removeIgnoredWorktreeSince(baseCtx, subScope, capture.ignored); rerr != nil {
			return rerr
		}
	}
	return nil
}

// capturedIgnoredPaths lists the ignored paths of the sandbox's worktree, in
// ignoredKey form, for the pre-run capture. A sandbox that names no host
// worktree answers nil with no error: there is nothing to list there, and the
// nil map is what tells the rollback that no listing was taken.
func capturedIgnoredPaths(ctx context.Context, subScope *goatherd.Scope) (map[string]bool, error) {
	dir, ok := ignoredWorkdir(subScope)
	if !ok {
		return nil, nil
	}
	entries, err := listIgnoredPaths(ctx, dir)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(entries))
	for _, entry := range entries {
		set[ignoredKey(entry)] = true
	}
	return set, nil
}

// ignoredWorkdir returns the host worktree that the capture's listing and the
// rollback's removal run in. It answers for exactly one shape: a sandbox this
// dispatch OWNS (revertOwnsSandbox — an isolated worktree) that can also name
// its directory. A shared or in-place sandbox is refused twice over: it is not
// revertible at all, and its directory is the repository root, where the
// ignored .yaah trees are host state rather than a worker's scratch. An
// isolated sandbox with no address (an in-memory double, a container) has no
// `git ls-files` to run, so it degrades to no listing instead of a failure.
//
// The address is whatever the sandbox RECORDS: goatherdgit.NewWorktreeSandbox
// normalizes it with filepath.Abs and does not resolve symlinks, so a caller
// that hands the constructor a worktree path whose final component is a symlink
// gets a symlinked address (yaah's own retained lane builds the worktree path
// under the repository, so it does not produce that shape). No gate here: this
// function only NAMES the directory. The sweep's own Lstat refusal is what
// makes such a dispatch non-revertable on the ignored half — a refusal instead
// of a silent sweep through the tree the link names.
func ignoredWorkdir(subScope *goatherd.Scope) (string, bool) {
	if !revertOwnsSandbox(subScope) {
		return "", false
	}
	addressed, ok := subScope.Sandbox().(goatherdsandbox.Addressed)
	if !ok {
		return "", false
	}
	dir := addressed.Address()
	if dir == "" {
		return "", false
	}
	return dir, true
}

// listIgnoredPaths runs the one listing both halves share, in dir, and returns
// git's raw entries. Three flags are load-bearing: `--ignored` with
// `--others` is what selects ignored content at all, `--exclude-standard` is
// what makes the standard excludes (.gitignore, .git/info/exclude) apply, and
// `-z --directory` collapses a WHOLLY-ignored directory to a single entry with
// a trailing slash — a node_modules costs one entry, not one per file — while
// keeping the paths byte-exact (no quoting, no newline ambiguity).
func listIgnoredPaths(ctx context.Context, dir string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", dir,
		"ls-files", "--others", "--ignored", "--exclude-standard", "-z", "--directory").Output()
	if err != nil {
		return nil, fmt.Errorf("list ignored paths in %s: %w", dir, err)
	}
	var entries []string
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) > 0 {
			entries = append(entries, string(p))
		}
	}
	return entries, nil
}

// ignoredKey is an entry's set key: the path with the collapsing directory
// slash trimmed, so the same ignored directory keys equal whether it is read
// as a capture entry or as a rollback entry.
func ignoredKey(entry string) string { return strings.TrimSuffix(entry, "/") }

// removeIgnoredWorktreeSince deletes the ignored paths the sub-agent scope's
// worktree now holds that the captured set does not name — the ignored content
// the run created. A path the capture already held is left alone: it is
// pre-existing workspace/bootstrapped content (node_modules and friends,
// recreated by WorktreeBootstrap), not the run's to lose. An empty difference
// is a no-op.
//
// PRECONDITION, and the reason the ownership guard lives INSIDE this primitive
// rather than in its caller: the directory swept must be an isolated worktree
// this dispatch OWNS — a sandbox revertOwnsSandbox accepts that also names a
// host directory. It is NEVER the repository root, whose ignored .yaah trees
// are host state. A scope that fails the guard is an error, not a silent skip,
// so no future caller can turn a revert into a sweep of a shared tree.
//
// A nil captured set is refused for the same reason: nil means no listing was
// taken, so every ignored path would read as new and the whole ignored tree —
// including the bootstrapped node_modules — would be deleted.
//
// The removals are FD-RELATIVE, through a root handle on the owned worktree
// opened once per sweep. A string containment check is inherently TOCTOU here:
// it resolves the parent, returns the lexical target, and the unlink happens
// afterwards, so a concurrent process in the worktree (a background task the
// cancelled run started) could swap that parent for an out-of-tree symlink in
// between and have a trusted cleanup delete outside the worktree. os.Root
// resolves every component from the already-open directory and refuses a path
// that leaves the root by construction, so the race is closed rather than
// narrowed. The lexical pre-filter below still runs — it names the specific
// reason for a refusal — but the root handle is what performs the deletion.
//
// The ROOT IDENTITY is pinned before anything is listed, in this order (review
// r2, MEDIUM — the fd-relative guarantee only starts once a handle exists):
//
//  1. Lstat the addressed root and REFUSE a symlinked one. A worktree root is
//     a real directory; a symlink standing in for it is either a misconfigured
//     dispatch or a re-pointing of the sweep, and resolving it is what would
//     hand the whole sweep to the tree it names.
//  2. Resolve the root ONCE to its canonical real path, so a later swap of the
//     lexical address cannot redirect what is opened or listed.
//  3. Open the root handle BEFORE the listing: the handle pins the inode.
//  4. List through the CANONICAL path — never the raw address.
//  5. Verify the handle and the canonical path still name the SAME directory
//     (os.SameFile of the handle's own Stat against a fresh Lstat of the path).
//     A path re-pointed under the listing makes the listing describe a tree the
//     handle does not own, so the WHOLE sweep is refused rather than act on it.
//  6. Remove only through the handle, fd-relative (removeIgnoredEntry).
//
// The residual is named rather than papered over: git has no portable
// fd-relative entry point, so step 4's listing stays PATH-based on the
// canonical path. It is not prevented from describing a swapped tree; step 5 is
// what refuses to act on that listing before a single removal happens. A
// symlinked root is therefore a NON-REVERTABLE dispatch on the ignored half
// (refusal, not a silent sweep) — see ignoredWorkdir.
//
// Any removal failure is returned as a revert failure naming the paths, on the
// same contract as a failed Apply: the workspace may be half-cleaned, so the
// caller ends the dispatch instead of starting a successor on it.
func removeIgnoredWorktreeSince(ctx context.Context, subScope *goatherd.Scope, captured map[string]bool) error {
	if captured == nil {
		return errors.New("no captured ignored set — refusing to sweep ignored paths, which would treat every one as created by the run")
	}
	dir, ok := ignoredWorkdir(subScope)
	if !ok {
		return errors.New("refusing to sweep ignored paths: this scope does not own an isolated worktree naming a host directory (a shared or in-place sandbox's root is the repository, not a worker's scratch)")
	}
	// Step 1: a symlinked root is refused, not resolved. Lstat, not Stat: the
	// question is what the address NAMES, and resolving it here is exactly the
	// escape this gate exists to stop.
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("remove ignored files created after the capture: inspect the owned worktree %s: %w", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("remove ignored files created after the capture: the owned worktree root %s is a symlink — refusing to sweep ignored paths (a worktree root must be a real directory, not a symlink)", dir)
	}
	// Step 2: one canonical spelling for everything below.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("remove ignored files created after the capture: resolve the owned worktree %s: %w", dir, err)
	}
	// Step 3: the handle is opened BEFORE the listing, so it pins the inode the
	// listing will be checked against. A worktree that cannot be opened is a
	// sweep failure, not a silent skip — nothing was cleaned.
	root, err := os.OpenRoot(real)
	if err != nil {
		return fmt.Errorf("remove ignored files created after the capture: open the owned worktree %s: %w", real, err)
	}
	defer func() { _ = root.Close() }()
	// Step 4: list through the canonical path.
	entries, err := listIgnoredPaths(ctx, real)
	if err != nil {
		return err
	}
	// Step 5: the listing is path-based, so verify it still describes the tree
	// the handle owns before acting on a single entry.
	if err := verifyWorktreeRootIdentity(root, real); err != nil {
		return fmt.Errorf("remove ignored files created after the capture: %w", err)
	}
	var removed, problems []string
	for _, entry := range entries {
		if captured[ignoredKey(entry)] {
			continue
		}
		target, terr := ignoredRemovalTarget(real, entry)
		if terr != nil {
			problems = append(problems, terr.Error())
			continue
		}
		// The path removed is exactly the one the pre-filter vetted, expressed
		// relative to the worktree root: no absolute string is handed to a
		// path-based removal, which would re-resolve it after the check.
		rel, rerr := filepath.Rel(real, target)
		if rerr != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", entry, rerr))
			continue
		}
		if rerr := removeIgnoredEntry(root, rel); rerr != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", entry, rerr))
			continue
		}
		removed = append(removed, entry)
	}
	if len(removed) > 0 {
		slog.Debug("live revert: removed ignored files created after the capture",
			"worktree", real, "paths", removed)
	}
	if len(problems) > 0 {
		return fmt.Errorf("remove ignored files created after the capture: %s", strings.Join(problems, "; "))
	}
	return nil
}

// verifyWorktreeRootIdentity is step 5 of the sweep's root-identity pin: the
// open handle and the canonical path must still name the same directory before
// any removal acts on the listing taken through that path. The handle's own
// Stat is the PINNED inode (it was opened before the listing), so a fresh Lstat
// of the path answers the one question the listing cannot: was the path
// re-pointed while git was reading it? Lstat rather than Stat is deliberate — a
// path swapped for a symlink must compare unequal to the pinned directory, not
// resolve through the link to whatever it now names.
//
// This is a GATE, not a race-free attribution: a swap after this check cannot
// redirect a removal (those are fd-relative through the handle), so the only
// unsafe window is the path-based listing this refuses when it has moved.
func verifyWorktreeRootIdentity(root *os.Root, real string) error {
	rootStat, err := root.Stat(".")
	if err != nil {
		return fmt.Errorf("stat the opened worktree handle for %s: %w", real, err)
	}
	pathStat, err := os.Lstat(real)
	if err != nil {
		return fmt.Errorf("re-inspect the worktree path %s after the listing: %w", real, err)
	}
	if !os.SameFile(rootStat, pathStat) {
		return fmt.Errorf("the worktree path %s no longer names the directory the sweep opened — refusing to remove from a listing that may describe a different tree", real)
	}
	return nil
}

// removeIgnoredEntry deletes one ignored path of the owned worktree through the
// root handle, relative to it. The deletion is fd-relative and
// traversal-resistant: os.Root walks the components from the directory it
// already holds and refuses a path that leaves it, so an entry whose parent is
// swapped for an out-of-tree symlink AFTER the lexical pre-filter still cannot
// reach anything the worktree does not contain. A root error is reported as the
// named failure it is — never a reason to fall back to a path-based removal,
// which would reopen exactly the race the handle closes.
func removeIgnoredEntry(root *os.Root, rel string) error {
	return root.RemoveAll(rel)
}

// ignoredRemovalTarget vets one git-reported ignored entry LEXICALLY and
// refuses anything that does not stay inside the worktree — a path that escapes
// is a loud failure, never a silent skip. A lexical check alone is not enough
// (the janitor's rule): a symlinked path segment moves the real target after
// the check, so the PARENT directory the removal unlinks from is resolved as
// well and must stay inside the resolved worktree. The entry itself is
// deliberately not resolved: the removal unlinks a symlink entry rather than
// following it, and git never lists a path beneath a symlinked directory.
//
// This is a PRE-FILTER, not the safety boundary: it names the specific reason a
// path is refused, and it runs before any syscall, but the value it returns is
// never handed to a path-based removal — the deletion itself is fd-relative
// through removeIgnoredEntry, which is what closes the window between this check
// and the unlink (the parent can be re-pointed in between; the root handle
// cannot be). Its resolution of dir is likewise not the sweep's root-identity
// gate: removeIgnoredWorktreeSince refuses a symlinked ROOT outright, so this
// function is only ever reached from the sweep with a real directory.
func ignoredRemovalTarget(dir, entry string) (string, error) {
	// A deletion path taken from a relative dir would resolve against the
	// process CWD, so the containment check and the removal could name
	// different trees. Require the absolute form the callers already pass.
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("worktree %q is not absolute — refusing to remove", dir)
	}
	if filepath.IsAbs(entry) {
		return "", fmt.Errorf("ignored path %q is absolute — refusing to remove", entry)
	}
	target := filepath.Clean(filepath.Join(dir, entry))
	rel, err := filepath.Rel(dir, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("ignored path %q escapes the worktree %s — refusing to remove", entry, dir)
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("resolve worktree %s: %w", dir, err)
	}
	realParent, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil {
		return "", fmt.Errorf("resolve parent of ignored path %q: %w", entry, err)
	}
	if preg, perr := filepath.Rel(realDir, realParent); perr != nil || preg == ".." || strings.HasPrefix(preg, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("ignored path %q resolves outside the worktree %s — refusing to remove", entry, dir)
	}
	return target, nil
}
