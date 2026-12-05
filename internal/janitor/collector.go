package janitor

// Collector and sweep: the reclamation mode's implementation. The safe
// set comes from Classify (janitor.go); this file turns it into concrete
// deletions and executes them.
//
// Every deletion re-verifies its target immediately before removing
// anything (ownership of the directory, live-ness in git's registry), and
// removal itself goes through goatherd-runtime's worktree sandbox — the
// same implementation provisioning and goatherd prune use, with the
// runtime's proven ownership/adoption rule and NUL-safe registry parsing
// (yaah's own RegisteredWorktreePaths is line-based and can miss paths
// git quotes; the runtime's `-z` split does not).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"

	shepherdtrace "github.com/goatherdai/goatherd-kernel"

	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/residue"
)

// SweepOptions configures a reclamation run. The zero value reclaims only
// scratch (always safe); worktree reclamation is opt-in via the age
// threshold, because a settled worktree past the threshold has had its
// chance to be claimed by a human reviewing the landed delta.
type SweepOptions struct {
	// Now overrides the clock for age computations (tests). Zero uses
	// time.Now.
	Now func() time.Time
	// SettledWorktreeAge is how long a settled worktree's directory must
	// be untouched before reclamation. Zero or negative disables worktree
	// reclamation entirely — the safe default. Callers must reject
	// negative config values before they reach here; a negative duration
	// arriving anyway is treated as disabled.
	SettledWorktreeAge time.Duration
	// Force bypasses the age gate for deliberate same-day cleanup and
	// enables reclamation of interrupted proposal artifacts. It does NOT
	// bypass the ownership, provenance or liveness checks: a live or
	// unproven occupant is never touched, and an applying-only artifact
	// whose marker is fresh enough to belong to a running settlement is
	// refused. Do not run --force alongside an active dispatch
	// settlement; stop dispatch work first.
	Force bool
	// MaxWorktrees caps worktree deletions per run; zero means no cap.
	MaxWorktrees int
}

// SweepTarget is one deletion the collector selected: what to remove and
// the evidence chain that justified it.
type SweepTarget struct {
	Kind    Kind
	Path    string
	ScopeID string
	// Repo is the recorded repository for a worktree target — the provenance
	// the delete-time ownership check needs. Empty for a scratch or artifact
	// target, which resolve their own context.
	Repo  string
	Bytes int64
	// Terminal records that recovery classified the scope as done
	// (Orphans) — the load-bearing fact for worktree reclamation.
	Terminal bool
	Reason   string
}

// SweepResult reports what one run reclaimed. DeletedPaths names every
// successfully removed path (the audit trail's per-path record), Failed
// carries the ones that errored — non-fatal by design, retried next run.
type SweepResult struct {
	DeletedWorktrees int
	DeletedScratch   int
	DeletedArtifacts int
	ReclaimedBytes   int64
	DeletedPaths     []string
	Failed           []SweepFailure
}

// SweepFailure records one deletion that errored.
type SweepFailure struct {
	Path string
	Err  error
}

// Collector reclaims the safe set. repoPath is the target repository
// whose worktree registry vouches for (or disowns) a path.
type Collector struct {
	store    *shepherdtrace.SQLiteTraceStore
	registry *recovery.Report
	repoPath string
	opts     SweepOptions
	now      func() time.Time
}

// NewCollector builds a collector over a classified registry.
func NewCollector(store *shepherdtrace.SQLiteTraceStore, registry *recovery.Report, repoPath string, opts SweepOptions) *Collector {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	if opts.SettledWorktreeAge < 0 {
		opts.SettledWorktreeAge = 0 // negative is disabled, never "immediate"
	}
	if registry == nil {
		// A caller with no recovery pass (a filesystem-only run, or a read-only
		// listing over one repository) still gets the artifact and residue-ledger
		// classes; only the trace-derived worktree buckets are empty.
		registry = &recovery.Report{}
	}
	return &Collector{store: store, registry: registry, repoPath: repoPath, opts: opts, now: now}
}

// worktreeEnabled reports whether worktree reclamation is active: an
// explicit force, or a strictly positive age threshold. Force enables it
// even when no threshold is configured — see SweepOptions.Force.
func (c *Collector) worktreeEnabled() bool {
	return c.opts.Force || c.opts.SettledWorktreeAge > 0
}

// Targets classifies the safe set into concrete deletions: settled
// worktrees past the age threshold (never adopted, quarantined, or still
// live) — both terminal orphans and stranded settled-but-unadopted
// worktrees — then deleted-session residue from the residue ledger, then
// settled proposal artifact directories, then scratch inside settled
// worktrees. Orphans, unadopted paths and residue entries whose repo is
// unknown or whose registry lookup fails are skipped — unverifiable
// provenance never deletes. When worktree reclamation is disabled, only
// scratch is selected.
func (c *Collector) Targets(ctx context.Context) ([]SweepTarget, error) {
	return c.TargetsWithResidue(ctx, nil)
}

// TargetsWithResidue is Targets with the orphaned-residue ledger entries
// already resolved by the caller. The read-only scan resolves them once and
// shares them here, so it does not pay the ledger read and per-entry owner
// check twice; a nil slice resolves them here (the reclamation run's path).
func (c *Collector) TargetsWithResidue(ctx context.Context, orphaned []residue.Entry) ([]SweepTarget, error) {
	// The lifecycle index joins the trace facts; without a trace store (a
	// filesystem-only reclamation run) there are no worktree facts, but the
	// proposal-artifact pass below still runs. A nil store yields the zero
	// index, whose lookups report lifecycleUnknown.
	var index lifecycleIndex
	if c.store != nil {
		idx, err := proposalLifecycle(ctx, c.store)
		if err != nil {
			return nil, fmt.Errorf("read proposal lifecycle: %w", err)
		}
		index = idx
	}

	var targets []SweepTarget
	worktreeCount := 0
	// size is a function so an Unadopted tree is only measured once every gate
	// below has accepted it — dirSize walks the whole directory, and a tree the
	// kind/age/provenance/liveness gates discard must not be walked
	// (yaah-8esy review, F3). Orphans pass their precomputed Size.
	consider := func(scopeID, path, repo string, size func() int64, terminal bool) {
		f := worktreeFinding(index, scopeID, path, repo, 0, terminal)
		if f.Kind != KindSettledWorktree && f.Kind != KindStrandedSettled {
			return
		}
		if !c.worktreeEnabled() {
			return
		}
		// Age gate: untouched since before the threshold. Force lifts
		// the review window, but nothing else — liveness, ownership and
		// provenance are still checked below.
		if !c.opts.Force && c.age(path) < c.opts.SettledWorktreeAge {
			return
		}
		// Provenance: a reclaimable worktree needs a recorded repo to prove
		// the occupant is the worktree this repo's administration created.
		if repo == "" {
			return
		}
		// Live-ness: the adoption rule (owned AND listed). Unverifiable
		// provenance (repo unknown, lookup failed) skips.
		live, liveErr := c.liveInRegistry(ctx, repo, path)
		if liveErr != nil || live {
			return
		}
		if c.opts.MaxWorktrees > 0 && worktreeCount >= c.opts.MaxWorktrees {
			return
		}
		worktreeCount++
		targets = append(targets, SweepTarget{
			Kind: f.Kind, Path: path, ScopeID: scopeID, Repo: repo,
			Bytes: size(), Terminal: terminal,
			Reason: "settled proposal, teardown missed, past the age threshold, no longer a live worktree of its repo",
		})
	}

	for _, o := range c.registry.Orphans {
		consider(o.ScopeID, o.Path, o.Repo, func() int64 { return o.Size }, true)
	}
	// Stranded settled-but-unadopted worktrees: the work landed but the scope
	// was never torn down, and an unregistered path cannot serve a live scope
	// (yaah-8esy finding 1). Same safe removal path as an orphan.
	for _, u := range c.registry.Unadopted {
		consider(u.ScopeID, u.Path, u.Repo, func() int64 { return dirSize(u.Path) }, false)
	}

	// Deleted-session residue: a worktree whose owning session was deleted, so
	// the trace path that named it is gone and recovery can never classify it
	// again (yaah-8esy PR-B). The residue ledger is the surviving provenance,
	// and it earns the same gates as a stranded settled worktree: a recorded
	// repository, the age threshold, and a registry/ownership re-check that a
	// live worktree fails. A worktree that is STILL registered as a live git
	// worktree is therefore reported by the scan but never selected here — it
	// must be deregistered (git worktree remove / the runtime teardown) first.
	//
	// orphanedResidue returns the ledger entries with no size, so dirSize runs
	// only after the provenance, age and liveness gates accept one: a tree the
	// gates reject is not walked (yaah-8esy review LOW).
	if c.worktreeEnabled() {
		if orphaned == nil {
			orphaned = orphanedResidue(ctx, c.store, c.repoPath)
		}
		for _, e := range orphaned {
			if e.Repo == "" {
				continue // unverifiable provenance never deletes
			}
			// Ownership: the CURRENT occupant must still be this repository's
			// worktree. A path replaced by a plain directory or a squatter is not
			// owned (removeWorktree refuses it), so selecting it here would make
			// scan report reclaimable-now what run will not delete (yaah-8esy
			// PR-B review MEDIUM: scan/run agreement).
			if !recovery.WorktreeOwnedBy(e.Repo, e.Path) {
				continue
			}
			if !c.opts.Force && c.age(e.Path) < c.opts.SettledWorktreeAge {
				continue
			}
			live, liveErr := c.liveInRegistry(ctx, e.Repo, e.Path)
			if liveErr != nil || live {
				continue
			}
			if c.opts.MaxWorktrees > 0 && worktreeCount >= c.opts.MaxWorktrees {
				continue
			}
			worktreeCount++
			targets = append(targets, SweepTarget{
				Kind: KindDeletedSessionResidue, Path: e.Path, ScopeID: e.Owner, Repo: e.Repo,
				Bytes: dirSize(e.Path),
				Reason: "the session that recorded this worktree was deleted, its recorded repository " +
					e.Repo + " still proves the occupant, and it is past the age threshold and no longer a live worktree",
			})
		}
	}

	// Proposal artifact directories: a settled artifact past the age
	// threshold, or an interrupted apply only under force. An open proposal is
	// never selected (ScanProposalArtifacts skips it).
	if c.worktreeEnabled() {
		for _, f := range ScanProposalArtifacts(c.repoPath) {
			cls := classifyProposalArtifact(f.Path)
			if cls == artifactInterrupted {
				if !c.opts.Force {
					continue // interrupted: never reclaimed without explicit force
				}
				if c.applyingMarkerFresh(f.Path) {
					// The marker is recent enough to belong to a running
					// settlement: force must not race a live apply.
					continue
				}
			}
			if !c.opts.Force && c.age(f.Path) < c.opts.SettledWorktreeAge {
				continue
			}
			targets = append(targets, SweepTarget{
				Kind: KindProposalArtifact, Path: f.Path, Bytes: f.Bytes,
				Reason: f.Reason,
			})
		}
	}

	// Worktree paths already selected for deletion this run: their scratch is
	// swept with them, so selecting it again would double-count the bytes and,
	// after the worktree is removed, spuriously fail. Scratch is selected here
	// only for settled worktrees that SURVIVE this run (still inside the age
	// window, or reclamation disabled) — that is the "scratch is always swept"
	// guarantee.
	removing := make(map[string]bool, len(targets))
	for _, t := range targets {
		removing[t.Path] = true
	}
	for _, f := range ScanScratchFrom(c.registry, index, c.worktreeEnabled()) {
		if removing[filepath.Dir(f.Path)] {
			continue
		}
		targets = append(targets, SweepTarget{
			Kind: KindScratch, Path: f.Path, ScopeID: f.ScopeID, Bytes: f.Bytes,
			Reason: "confinement redirect inside a settled worktree: housekeeping writes, scrubbed at seal on the normal path",
		})
	}
	return targets, nil
}

// liveInRegistry reports whether path is currently live work: still
// owned by its recorded repo AND still listed in git's registry. Both
// halves come from the runtime sandbox's proven checks (ownership via
// WorktreeOwnedBy, registry via the NUL-safe git worktree list). A
// lookup error is returned so the caller skips — unverifiable never
// deletes.
func (c *Collector) liveInRegistry(ctx context.Context, repo, path string) (live bool, err error) {
	owned := recovery.WorktreeOwnedBy(repo, path)
	registered, rerr := c.registered(ctx, repo, path)
	if rerr != nil {
		return false, rerr
	}
	return owned && registered, nil
}

// registered reports whether git's registry currently lists path as a
// worktree of repo, using the runtime's NUL-safe listing (paths with
// newlines survive; the porcelain line form does not). A lookup failure
// is an error, not a false — the caller skips on error.
func (c *Collector) registered(ctx context.Context, repo, path string) (bool, error) {
	if repo == "" {
		return false, fmt.Errorf("no repository to check the worktree registry against")
	}
	sb := goatherdgit.NewWorktreeSandbox(repo, path)
	return sb.IsRegisteredWorktree(ctx)
}

func (c *Collector) age(path string) time.Duration {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return c.now().Sub(fi.ModTime())
}

// Execute reclaims the targets in order, collecting per-path failures
// instead of aborting. Each target is re-verified immediately before
// deletion — the classification ran earlier and the world may have moved
// (a path replaced by a live checkout, a registry that changed): ownership
// and live-ness are checked again, and a target that fails re-verification
// is skipped (recorded as failed with the reason), never force-deleted.
func (c *Collector) Execute(ctx context.Context, targets []SweepTarget) SweepResult {
	var res SweepResult
	for _, t := range targets {
		var err error
		switch t.Kind {
		case KindSettledWorktree, KindStrandedSettled, KindDeletedSessionResidue:
			err = c.removeWorktree(ctx, t)
			if err == nil {
				res.DeletedWorktrees++
				res.ReclaimedBytes += t.Bytes
				res.DeletedPaths = append(res.DeletedPaths, t.Path)
				if t.Kind == KindDeletedSessionResidue {
					// The ledger named a directory that is now gone; drop the
					// entry so the next scan does not report a dead path.
					pruneResidueLedger(c.repoPath, []string{t.Path})
				}
			}
		case KindProposalArtifact:
			err = c.removeProposalArtifact(t)
			if err == nil {
				res.DeletedArtifacts++
				res.ReclaimedBytes += t.Bytes
				res.DeletedPaths = append(res.DeletedPaths, t.Path)
			}
		case KindScratch:
			err = c.removeScratch(ctx, t)
			if err == nil {
				res.DeletedScratch++
				res.ReclaimedBytes += t.Bytes
				res.DeletedPaths = append(res.DeletedPaths, t.Path)
			}
		}
		if err != nil {
			res.Failed = append(res.Failed, SweepFailure{Path: t.Path, Err: err})
		}
	}
	sort.Strings(res.DeletedPaths)
	return res
}

// removeWorktree deletes one worktree, re-verifying first: the directory
// must still be a settled worktree's shadow (owned by its repo's
// administration), must not be live (owned AND registered), and git must
// still be able to remove it. The removal itself goes through the runtime
// sandbox's Destroy — the same path goatherd prune uses, with the
// runtime's ownership enforcement — and a failure there NEVER falls back
// to a raw tree removal: an unproven occupant must not be erased by the
// fallback.
func (c *Collector) removeWorktree(ctx context.Context, t SweepTarget) error {
	if !c.worktreeEnabled() {
		return fmt.Errorf("worktree reclamation is disabled (no age threshold configured)")
	}
	repo := t.Repo
	if repo == "" {
		orphan, ok := c.orphanFor(t.Path)
		if !ok {
			return fmt.Errorf("no recorded repository for %s — refusing", t.Path)
		}
		repo = orphan.Repo
	}
	if repo == "" {
		return fmt.Errorf("no recorded repository for %s — refusing", t.Path)
	}
	live, liveErr := c.liveInRegistry(ctx, repo, t.Path)
	if liveErr != nil {
		return fmt.Errorf("registry check: %w", liveErr)
	}
	if live {
		return fmt.Errorf("%s is live work (owned and registered) — refusing", t.Path)
	}
	// Ownership re-check at delete time: the shape check at classify time
	// is not enough after a possible replacement.
	if !recovery.WorktreeOwnedBy(repo, t.Path) {
		return fmt.Errorf("%s is no longer owned by its repo — refusing (the occupant changed since classification)", t.Path)
	}
	// Removal through the runtime sandbox's orphan path: the registry
	// entry is gone (that is what makes it an orphan), so Destroy's
	// fail-closed unregistered rule does not apply — but the ownership
	// check above has already proven the occupant is the worktree this
	// repo's administration created.
	sb := goatherdgit.NewWorktreeSandbox(repo, t.Path)
	if err := sb.RemoveOrphanDeregistered(ctx); err != nil {
		return fmt.Errorf("remove orphan worktree: %w", err)
	}
	return nil
}

// removeProposalArtifact deletes one settled or interrupted proposal artifact
// directory, re-verifying first that it is still under this collector's
// .yaah/proposals root and still carries the marker that justified its
// selection — an open proposal (no marker) or a directory that moved out of
// the root is refused. An interrupted artifact additionally requires Force,
// because the host tree may already carry partial writes.
func (c *Collector) removeProposalArtifact(t SweepTarget) error {
	root := filepath.Clean(filepath.Join(c.repoPath, proposalArtifactsSubdir, proposalArtifactsDir))
	cleanPath := filepath.Clean(t.Path)
	if cleanPath == root || !strings.HasPrefix(cleanPath, root+string(os.PathSeparator)) {
		return fmt.Errorf("%s is not under the proposal artifact root %s — refusing", t.Path, root)
	}
	// Symbolic-link-safe containment: the lexical check above cannot see a
	// symlinked .yaah/proposals (or a symlinked parent) that redirects the
	// path outside the repository, which would let os.RemoveAll destroy
	// arbitrary host data. Resolve the repository, the artifact root and the
	// target, then require the resolved root to sit INSIDE the resolved
	// repository and the resolved target to sit inside the resolved root. Any
	// resolution failure refuses (the directory may have moved or vanished).
	repoReal, err := filepath.EvalSymlinks(filepath.Clean(c.repoPath))
	if err != nil {
		return fmt.Errorf("resolve repository root for %s: %w", t.Path, err)
	}
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("resolve artifact root %s: %w", root, err)
	}
	if !withinDir(repoReal, rootReal) {
		return fmt.Errorf("artifact root %s resolves outside the repository (%s) — refusing", root, rootReal)
	}
	targetReal, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		return fmt.Errorf("resolve artifact path %s: %w", t.Path, err)
	}
	if !withinDir(rootReal, targetReal) {
		return fmt.Errorf("%s resolves outside the proposal artifact root — refusing", t.Path)
	}
	switch classifyProposalArtifact(t.Path) {
	case artifactSettled:
		// safe: the host write landed; only the directory removal was missed
	case artifactInterrupted:
		if !c.opts.Force {
			return fmt.Errorf("%s is an interrupted settlement; reclamation requires force", t.Path)
		}
		if c.applyingMarkerFresh(t.Path) {
			return fmt.Errorf("%s has a fresh applying marker (a running settlement may still be using it) — refusing force deletion", t.Path)
		}
	default:
		return fmt.Errorf("%s is not a settled or interrupted artifact (may be an open proposal) — refusing", t.Path)
	}
	if err := os.RemoveAll(t.Path); err != nil {
		return fmt.Errorf("remove proposal artifact: %w", err)
	}
	return nil
}

// withinDir reports whether child is strictly inside parent, comparing
// CLEANED, symlink-resolved absolute paths: the relative path must be neither
// the parent itself (".") nor an escape (".." or a ".." prefix).
func withinDir(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == "." {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// removeScratch deletes one scratch directory, re-verifying that its
// parent worktree is still a settled, owned worktree — an unrelated
// checkout that replaced the recorded path must not lose its own
// .yaah-scratch to this sweep.
func (c *Collector) removeScratch(ctx context.Context, t SweepTarget) error {
	parent := filepath.Dir(t.Path)
	repo, ok := c.repoForWorktree(parent)
	if !ok || repo == "" {
		return fmt.Errorf("no recorded repository for %s — refusing", t.Path)
	}
	if !recovery.WorktreeOwnedBy(repo, parent) {
		return fmt.Errorf("parent of %s is no longer owned by its repo — refusing", t.Path)
	}
	// Live-ness re-check: an Unadopted entry is an ACTIVE scope whose path was
	// not a registered worktree at classification. If it has become a live,
	// registered worktree since (the scope is live again), its scratch may be
	// in use and must not be swept. A terminal settled orphan's scratch stays
	// housekeeping — the scope is done — so the liveness refusal applies only
	// to the non-orphan (active/stranded) parent, preserving the "scratch is
	// always swept" guarantee for settled terminal worktrees.
	if _, isOrphan := c.orphanFor(parent); !isOrphan {
		live, liveErr := c.liveInRegistry(ctx, repo, parent)
		if liveErr != nil {
			return fmt.Errorf("registry check for %s: %w", t.Path, liveErr)
		}
		if live {
			return fmt.Errorf("parent of %s is live work (owned and registered) — refusing", t.Path)
		}
	}
	if err := os.RemoveAll(t.Path); err != nil {
		return fmt.Errorf("remove scratch: %w", err)
	}
	return nil
}

// orphanFor finds the registry entry that recorded path.
func (c *Collector) orphanFor(path string) (recovery.Orphan, bool) {
	for _, o := range c.registry.Orphans {
		if o.Path == path {
			return o, true
		}
	}
	return recovery.Orphan{}, false
}

// repoForWorktree finds the recorded repository for a worktree path in either
// registry bucket the collector reclaims from: settled orphans and stranded
// (settled, unadopted) worktrees. Both share the safe removal path, so scratch
// inside either resolves its provenance through this helper.
func (c *Collector) repoForWorktree(path string) (string, bool) {
	if o, ok := c.orphanFor(path); ok {
		return o.Repo, true
	}
	for _, u := range c.registry.Unadopted {
		if u.Path == path {
			return u.Repo, true
		}
	}
	return "", false
}

// proposalArtifactLiveWindow bounds how recently an applying.json marker may
// have been written before force treats an artifact as interrupted rather than
// in-flight. A settlement writes applying.json when the apply begins and
// removes it when the apply completes, so a marker modified within this window
// may belong to a still-running apply: force refuses it until the window
// passes. The window is deliberately generous — a manual --force can wait, but
// a race with live settlement cannot be undone.
const proposalArtifactLiveWindow = time.Hour

// applyingMarkerFresh reports whether dir carries an applying marker modified
// within proposalArtifactLiveWindow of now — the signal that an apply may still
// be in flight, in which case force must not delete the artifact.
func (c *Collector) applyingMarkerFresh(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, proposalApplyingMarker))
	if err != nil {
		return false
	}
	return c.now().Sub(fi.ModTime()) < proposalArtifactLiveWindow
}

// ScanScratchFrom classifies scratch directories for the collector from
// the registry + lifecycle index, without re-reading the store. Restricted
// to SETTLED worktrees: terminal settled orphans and stranded
// settled-but-unadopted worktrees (the work landed, so their confinement
// scratch is disposable). Scratch is always swept age-independently — the
// enabled flag only gates worktree deletion, never scratch. Unadopted entries
// with no recorded repository are skipped: reclamation needs the repo to prove
// ownership, and an unprovable entry would only fail at delete time.
func ScanScratchFrom(registry *recovery.Report, index lifecycleIndex, _ bool) []Finding {
	findings := make([]Finding, 0, len(registry.Orphans)+len(registry.Unadopted))
	for _, o := range registry.Orphans {
		findings = append(findings, worktreeFinding(index, o.ScopeID, o.Path, o.Repo, o.Size, true))
	}
	for _, u := range registry.Unadopted {
		if u.Repo == "" {
			continue // unverifiable provenance: cannot prove scratch ownership
		}
		// Terminal=false: an unadopted path is not a done scope, so this
		// classifies as stranded-settled only when the settle fact exists and
		// the directory still looks like a worktree (which ScanScratch then
		// sweeps); non-settled unadopted entries fall into other kinds and are
		// ignored by ScanScratch.
		findings = append(findings, worktreeFinding(index, u.ScopeID, u.Path, u.Repo, 0, false))
	}
	return ScanScratch(findings)
}

// LogResult emits the audit trail: one line per deleted path (the
// per-path record), one summary line with counts and bytes, and one
// warning per failure. Enough to reconstruct any sweep from the logs.
func LogResult(res SweepResult) {
	for _, p := range res.DeletedPaths {
		slog.Info("janitor: reclaimed", "path", p)
	}
	slog.Info("janitor: sweep complete",
		"worktrees", res.DeletedWorktrees,
		"artifacts", res.DeletedArtifacts,
		"scratch", res.DeletedScratch,
		"reclaimed_bytes", res.ReclaimedBytes,
		"failed", len(res.Failed))
	for _, f := range res.Failed {
		slog.Warn("janitor: deletion failed; will retry next sweep", "path", f.Path, "err", f.Err)
	}
}

// ErrNothingToReclaim is returned by callers when the target set is
// empty; the command treats it as success with a message.
var ErrNothingToReclaim = errors.New("nothing to reclaim")
