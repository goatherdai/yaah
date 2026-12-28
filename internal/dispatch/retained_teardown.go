package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
	"github.com/goatherdai/yaah/internal/agent/recovery"
)

// worktreeOnDisk reports whether a worktree directory still exists.
func worktreeOnDisk(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// teardownReportScratch tears a report dispatch's scratch down and describes
// what it could not remove. A report dispatch registers no proposal, so a
// worktree that does not come down has no record to be recovered through
// later — the caller receives a note instead (yaah-atn). discard reports
// (handled, err); handled=false means the scope was already gone.
func teardownReportScratch(ctx context.Context, rt RetainedRuntime, wt string, discard func() (bool, error)) string {
	handled, err := discard()
	if !handled {
		// The scope went away before we could discard it. A worktree still
		// registered with the repo can be destroyed directly; one that is not
		// registered has no owner left to remove it, so it must be reported.
		if !recovery.IsRegisteredWorktree(ctx, rt.RepoPath, wt) {
			if !worktreeOnDisk(wt) {
				return ""
			}
			return fmt.Sprintf("the report dispatch could not discard its isolated scope; it left the worktree at %s", wt)
		}
		err = goatherdgit.NewWorktreeSandbox(rt.RepoPath, wt).Destroy(context.WithoutCancel(ctx))
		if err == nil {
			return ""
		}
	}
	if err == nil {
		return ""
	}
	if worktreeOnDisk(wt) {
		return fmt.Sprintf("worktree teardown failed: %v; the worktree is still on disk at %s", err, wt)
	}
	return fmt.Sprintf("worktree teardown reported an error (%v) but the worktree at %s is gone", err, wt)
}

// strandedWorktreeError reports a worktree a settlement could not tear down
// because the scope that owned it is gone. It is NOT a settlement failure —
// the work already landed — but the residue must be named so the caller
// records the stranded path and the janitor's settled-worktree classes can
// reclaim it (yaah-8esy finding 1).
type strandedWorktreeError struct {
	path   string
	reason string
}

func (e *strandedWorktreeError) Error() string {
	return fmt.Sprintf("worktree at %s was not torn down: %s", e.path, e.reason)
}

// strandedWorkdir returns the recorded workdir when it still exists on disk,
// or "" when nothing is stranded (empty path, or already removed). The disk
// check keeps a repeat teardown idempotent: a scope whose worktree was already
// removed reports no residue. Only a CONFIRMED absence (fs.ErrNotExist) counts
// as removed; a permission or transient stat error must not be read as "gone"
// and silently skip the residue.
func strandedWorkdir(workdir string) string {
	if strings.TrimSpace(workdir) == "" {
		return ""
	}
	if _, err := os.Stat(workdir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ""
		}
		return workdir
	}
	return workdir
}

// teardownReleasedProposal discards the isolated child scope a released
// proposal owned, removing its worktree. It returns an error when teardown
// could not complete, in which case the worktree is left stranded: either the
// parent.Discard failed, or the scopes that owned the worktree are already
// gone and the worktree still stands on disk. The gone-scope case used to
// return nil, reporting success over on-disk residue — it now returns a
// stranded-worktree error naming the path so the caller records it and the
// janitor can reclaim it.
func teardownReleasedProposal(p *retainedProposal) error {
	if p.mgr == nil {
		return nil
	}
	parent, parentOK := p.mgr.Get(p.parentID)
	scope, scopeOK := p.mgr.Get(p.scopeID)
	if !parentOK || !scopeOK {
		// The scopes that owned this worktree are gone (a restart reaped the
		// child, or the parent root was discarded), so parent.Discard cannot
		// run. If the recorded worktree still stands, teardown did NOT
		// happen — report it rather than pretending success.
		if wt := strandedWorkdir(p.workdir); wt != "" {
			return &strandedWorktreeError{path: wt, reason: "the scope that owned it is gone"}
		}
		return nil
	}
	return parent.Discard(scope)
}

// exportReleasedDelta writes the sealed delta of a released proposal to a
// retention path next to its worktree, so release is honest about preserving
// the work before the worktree is torn down. It returns the path written.
func exportReleasedDelta(p *retainedProposal) (string, error) {
	if p.output == nil {
		return "", fmt.Errorf("no sealed output to export")
	}
	dir := filepath.Join(filepath.Dir(p.workdir), "releases")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, sanitizeRetainedID(p.id)+".release.patch")

	var b strings.Builder
	fmt.Fprintf(&b, "release record for proposal %s\n", p.id)
	if p.result != "" {
		fmt.Fprintf(&b, "\nresult:\n%s\n", p.result)
	}
	if files := changesPaths(p.output.Changes()); len(files) > 0 {
		fmt.Fprintf(&b, "\nfiles:\n%s\n", strings.Join(files, "\n"))
	}
	// The sealed output retains the diff, so a recovered proposal exports
	// the same review text it was sealed with.
	fmt.Fprintf(&b, "\ndiff:\n%s\n", p.reviewDiff())

	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	return path, nil
}
