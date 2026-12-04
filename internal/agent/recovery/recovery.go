// Package recovery rebuilds the goatherd scope registry from the
// durable trace at startup (adoption plan R1, decision D5): the trace
// is the registry — scope lifecycle events, checkpoint blobs, and
// settlement records are durably recorded, so a restarted process
// recovers its supervision state instead of forgetting it.
//
// Orphans are warn-only (D5, settled): an unadopted worktree may hold
// the only copy of unmerged agent work, so recovery lists it and
// leaves it on disk. Nothing is ever deleted here — the only deletion
// path is an explicit user command (R3's prune).
package recovery

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
)

// SchemaWorktreeProvisioned is yaah's pre-kernel-v0.14 worktree record,
// on the child's owner path. The kernel's fork record has carried the
// sandbox address itself since v0.14.0 (plan 06), so new forks write no
// yaah record; this schema is kept only to read traces written before the
// bump, and its fallback goes away at the next minor. A child with
// neither record recovers causal-only (deliberate non-adoption, not an
// error).
const SchemaWorktreeProvisioned = "yaah.worktree.provisioned.v1"

// legacySchemaScopeForked is the fork schema ref as the runtime wrote it
// before the goatherd rename (goatherd-runtime-go <= v0.18.0): the rename
// rebranded the runtime's own record vocabulary, so traces from pre-rename
// sessions carry the old value. Recovery scans it as a fallback so
// worktrees carved before the upgrade still list and prune — silently
// dropping them would strand live worktrees (the failure this file
// exists to prevent). Removable at the next minor together with the
// SchemaWorktreeProvisioned fallback above. The kernel's frozen
// KEEPgoatherd2KEEP.* vocabulary is unaffected and needs no fallback.
const legacySchemaScopeForked = "shepherd.scope.forked.v1"

// worktreeInfo is one recorded worktree provisioning: where it lives
// and which repository it was carved from. The repository is what
// makes adoption safe — an unrelated directory squatting on the path
// is not a worktree of that repo and is never adopted, because
// GitSandbox.Destroy falls back to RemoveAll and would delete user
// data.
type worktreeInfo struct {
	path string
	repo string
}

// Orphan is an unadopted worktree left on disk: the scope's work is
// terminal (merged or discarded — its lifecycle record outlived the
// crash window before the sandbox teardown), but the worktree still
// stands and may hold the only copy of unmerged work. Warn-only:
// recovery lists it and never deletes it.
type Orphan struct {
	ScopeID string
	Path    string
	// Repo is the repository the worktree was carved from — the prune
	// path's teardown needs it for git's administrative state.
	Repo string
	Size int64
}

// Missing is an active worktree child whose recorded path is gone: the
// crash lost its unmerged work. Reported with scope and path so the
// user knows what was lost; a terminal child whose worktree is gone is
// the expected post-teardown state and stays silent.
type Missing struct {
	ScopeID string
	Path    string
}

// Unadopted is an active worktree child whose recorded path exists but
// was not re-adopted — an unregistered occupant (the strict resolver
// refuses squatters), or a git-registry lookup failure. The scope
// recovers causal-only; any work in the directory is unreachable
// through the settlement, so it is reported rather than silenced.
type Unadopted struct {
	ScopeID string
	Path    string
	// Repo is the repository the worktree was carved from, so the janitor
	// can verify ownership before reclaiming a settled-but-unadopted
	// worktree (yaah-8esy). Empty for a construction that predates or
	// cannot resolve it; the janitor never reclaims without it.
	Repo string
}

// Report summarizes one recovery for the caller's startup output.
// Quarantined is one owner recovery dropped entirely: the trace holds
// contradictory lifecycle records for it (e.g. a halt beside a merge), or
// it descends from such an owner.
type Quarantined struct {
	// Owner is the trace owner the kernel refused to recover.
	Owner string
	// Path is the owner's recorded worktree, when its fork record
	// carried an address. The worktree is left on disk — it may hold the
	// only copy of unmerged work — and listed here, never deleted.
	Path string
}

type Report struct {
	Scopes      int
	Roots       int
	Adopted     []string // paths of worktree children re-adopted (their work is live again)
	Orphans     []Orphan
	Missing     []Missing
	Unadopted   []Unadopted
	Quarantined []Quarantined
	// Resumed lists every ACTIVE scope recovery re-admitted from the
	// trace (yaah-95ri.7). Nothing runs under them in this process, so the
	// caller hands the set to the dispatch-cap accounting (they must not
	// hold capacity) and to the reaper (they are past grace from the
	// start). Sorted by scope ID.
	Resumed []Resumed
}

// Recover rebuilds the ScopeManager from the trace's durable records
// (adoption plan R1, D5):
//
//   - git roots re-adopt the in-place repository (repoPath) — but only
//     when adoptRoots is set: an isolated session's root is
//     deliberately pure-causal (the container is the substrate, D2),
//     and re-attaching a host git sandbox on restart would lie about
//     the tree exactly the way creation refused to. The kernel passes
//     the same empty backend for every root, so the host's session
//     mode is the only discriminator. Known limit: past sessions of
//     the OTHER mode in the same trace adopt with the current
//     session's rule — their roots are data, nothing dispatches
//     through them;
//   - worktree children re-adopt by the recorded path when it is on
//     disk — a crash mid-fork leaves live work recoverable — and land
//     on the orphan or missing report when the scope is terminal or
//     the path is gone;
//   - containerd scopes recover causal-only (the backend records no
//     re-adoptable identity yet).
//
// A resolver error fails the recovery loudly: half-adopted sandboxes
// are worse than none (the kernel's contract).
// WorktreeRepoResolver maps a recovered scope to the repository its
// worktree was cut from. Work units make this per-scope: a proposal cut from
// a root worktree W belongs to W, not to the session's canonical repo. A
// nil resolver keeps the single-repo behavior.
type WorktreeRepoResolver func(scopeID, path string) string

// Recover takes at most one resolver; extra resolvers are ignored. The
// variadic form keeps the many existing five-argument call sites unchanged.
func Recover(ctx context.Context, store *kerneltrace.SQLiteTraceStore, repoPath string, adoptRoots bool, stats *goatherd.RecoveryStats, resolvers ...WorktreeRepoResolver) (*goatherd.ScopeManager, *Report, error) {
	if repoPath == "" {
		return nil, nil, fmt.Errorf("no repository to re-adopt onto")
	}
	var resolve WorktreeRepoResolver
	if len(resolvers) > 0 {
		resolve = resolvers[0]
	}
	repoFor := func(scopeID, path string) string {
		if resolve != nil {
			if repo := resolve(scopeID, path); repo != "" {
				return repo
			}
		}
		return repoPath
	}
	paths, err := scanWorktreePaths(ctx, store, repoPath, repoFor, nil)
	if err != nil {
		return nil, nil, err
	}

	resolver := func(scopeID, backend, path string) (goatherdsandbox.Sandbox, error) {
		switch {
		case backend == "":
			// Roots resolve with empty backend and path by the
			// kernel's recovery contract ("empty for roots, which
			// have no record") — not the "git" both local
			// sandboxes report. The plan re-adopts the in-place
			// git repository — unless the session is isolated
			// (adoptRoots off), where a host git sandbox would
			// break D2's pure-causal root.
			if !adoptRoots {
				return nil, nil
			}
			rootRepo := repoFor(scopeID, "")
			return goatherdgit.NewLocalGitSandbox(rootRepo, goatherdgit.WithCleanPolicy(goatherdgit.CleanPreserveUntracked)), nil
		case backend == "containerd":
			// Deliberate non-adoption (D5): no re-adoptable identity.
			return nil, nil
		case backend == "git":
			// An isolated worktree child. The kernel hands the
			// recorded address over directly since v0.14.0 (plan
			// 06); traces written before the bump carry no address
			// in the fork record, and yaah's own provision record
			// (still scanned, below) is the fallback for them.
			owner := strings.TrimPrefix(scopeID, "scope:")
			info, ok := paths[owner]
			if !ok {
				return nil, nil
			}
			if path != "" && path != info.path {
				// The kernel's record is the authority for the
				// address; the scan's entry supplies the repo.
				info.path = path
			}
			// Adoption is strict: the recorded path must be a
			// worktree registered with the recorded repository —
			// the trace directory is shared across runs, an
			// unrelated directory can squat on the path, and
			// Destroy falls back to RemoveAll, so a squatter
			// adopted as an owned sandbox is user data a later
			// teardown would delete. Anything less stays
			// unadopted; the classification below reports every
			// refusal outcome.
			//
			// On disk AND registered: `git worktree list` keeps
			// stale administrative entries after the directory is
			// gone, so the registry alone would adopt a phantom.
			if _, serr := os.Stat(info.path); serr != nil {
				return nil, nil
			}
			if !IsRegisteredWorktree(ctx, info.repo, info.path) {
				return nil, nil
			}
			return goatherdgit.NewWorktreeSandbox(info.repo, info.path), nil
		default:
			return nil, nil
		}
	}

	// The kernel's scan stats ride the recovery. A caller that did not
	// ask for them still gets the quarantine list: a dropped scope must
	// be visible in the report even when nobody framed the stats.
	if stats == nil {
		stats = &goatherd.RecoveryStats{}
	}
	mgr, err := goatherd.RecoverScopes(store, goatherd.RecoverOptions{Resolver: resolver, Stats: stats})
	if err != nil {
		return nil, nil, err
	}
	// Quarantined owners carry no scope in the manager: their worktree
	// addresses are captured into report.Quarantined below, so the
	// worktree loop's no-scope skip cannot lose them.

	// Orphans stay inert (warn-only means never deletable): a terminal
	// scope's worktree must not carry an owned sandbox handle a later
	// kernel teardown path would destroy it through. The resolver is
	// state-blind by contract, so detach what it attached to terminal
	// scopes here.
	for owner := range paths {
		scope, ok := mgr.Get("scope:" + owner)
		if !ok || scope.State() == goatherd.ScopeActive {
			continue
		}
		if scope.Sandbox() != nil {
			scope.WithSandbox(nil, false)
		}
	}

	report := &Report{}
	for _, owner := range stats.Quarantined {
		q := Quarantined{Owner: owner}
		if info, ok := paths[owner]; ok {
			q.Path = info.path
		}
		report.Quarantined = append(report.Quarantined, q)
	}
	for _, scope := range mgr.AllScopes() {
		report.Scopes++
		if scope.Parent() == nil {
			report.Roots++
		}
	}
	// Resumed scopes (yaah-95ri.7): recovery runs before this process
	// forks anything, so every ACTIVE entry in the rebuilt manager is a
	// scope re-admitted from the trace — registered in the tree, with its
	// parent re-hung, but with no run behind it. Listing them here is what
	// lets the composition root keep them out of the dispatch-cap count
	// and hand them to the reaper instead of discovering, one refused
	// dispatch at a time, that the trace's dead work owns the capacity.
	report.Resumed = ResumedScopes(mgr)
	for owner, info := range paths {
		scope, ok := mgr.Get("scope:" + owner)
		if !ok {
			// No scope: either the fork failed before it happened (the
			// provisioning path destroys the worktree in that case) or
			// the owner was quarantined — its worktree is already listed
			// with its address in report.Quarantined, not re-classified
			// here.
			continue
		}
		_, statErr := os.Stat(info.path)
		onDisk := statErr == nil
		switch {
		case !onDisk && scope.State() == goatherd.ScopeActive:
			report.Missing = append(report.Missing, Missing{ScopeID: scope.ID(), Path: info.path})
		case onDisk && scope.State() == goatherd.ScopeActive:
			// Adopted means adopted: the strict resolver refuses an
			// unregistered occupant, and the report must not claim it —
			// the refusal is reported as unadopted instead.
			if scope.Sandbox() != nil {
				report.Adopted = append(report.Adopted, info.path)
			} else {
				report.Unadopted = append(report.Unadopted, Unadopted{ScopeID: scope.ID(), Path: info.path, Repo: info.repo})
			}
		case onDisk:
			// Terminal scope, worktree still standing: unmerged work
			// may live in it. List it, never delete it.
			report.Orphans = append(report.Orphans, Orphan{ScopeID: scope.ID(), Path: info.path, Repo: info.repo, Size: dirSize(info.path)})
		}
	}
	return mgr, report, nil
}

// scanWorktreePaths reads every isolated child's worktree address into an
// owner → info map. The kernel's fork record is the source since
// v0.14.0: it carries sandbox_path. The repository is the session's
// trustedRepo — the fork carved the worktree from the parent's
// repository — and never anything derived from the path's current
// occupant: a squatter's self-reported repository would make the
// ownership check circular, and a later teardown would destroy the
// squatter as if it were ours. yaah's own provision records (pre-bump
// traces) stay the fallback for children the kernel record does not
// cover; that fallback is deleted at the next minor. The kernel record
// wins on collision — last-write per child is deterministic either way.
// A legacy record without a usable path or repo is a corrupt registry
// entry — the exact "a worktree the trace cannot find is an orphan
// recovery would never list" failure this design fights — and fails the
// recovery loudly rather than being skipped.
//
// only, when non-nil, restricts the scan to those owner IDs: unrelated records
// are skipped rather than read into the map (the eviction's residue write knows
// exactly which owners it is about to evict). A nil only scans every owner.
func scanWorktreePaths(ctx context.Context, store *kerneltrace.SQLiteTraceStore, trustedRepo string, repoFor func(string, string) string, only map[string]bool) (map[string]worktreeInfo, error) {
	paths := make(map[string]worktreeInfo)

	forks, err := kerneltrace.ScanRecordsBySchema(ctx, store, goatherd.SchemaScopeForked)
	if err != nil {
		return nil, fmt.Errorf("scan fork records: %w", err)
	}
	for _, rec := range forks {
		child, _ := rec.Payload["child_owner"].(string)
		path, _ := rec.Payload["sandbox_path"].(string)
		if child == "" || path == "" {
			continue // shared forks and unaddressed children have no record to read
		}
		if only != nil && !only[child] {
			continue // not a candidate owner
		}
		paths[child] = worktreeInfo{path: path, repo: repoFor(child, path)}
	}

	// Pre-rename traces carry the old fork ref (see
	// legacySchemaScopeForked): scan them too so worktrees carved before
	// the upgrade stay owned. The current ref wins on collision — same
	// last-write rule as the fallback below.
	legacyForks, err := kerneltrace.ScanRecordsBySchema(ctx, store, legacySchemaScopeForked)
	if err != nil {
		return nil, fmt.Errorf("scan legacy fork records: %w", err)
	}
	for _, rec := range legacyForks {
		child, _ := rec.Payload["child_owner"].(string)
		path, _ := rec.Payload["sandbox_path"].(string)
		if child == "" || path == "" {
			continue
		}
		if only != nil && !only[child] {
			continue // not a candidate owner
		}
		if _, covered := paths[child]; covered {
			continue // the current-ref record owns this child
		}
		paths[child] = worktreeInfo{path: path, repo: repoFor(child, path)}
	}

	records, err := kerneltrace.ScanRecordsBySchema(ctx, store, SchemaWorktreeProvisioned)
	if err != nil {
		return nil, fmt.Errorf("scan worktree records: %w", err)
	}
	for _, rec := range records {
		if only != nil && !only[rec.OwnerID] {
			continue // not a candidate owner
		}
		if _, covered := paths[rec.OwnerID]; covered {
			continue // the kernel record owns this child
		}
		path, pok := rec.Payload["path"].(string)
		repo, rok := rec.Payload["repo"].(string)
		if !pok || path == "" || !rok || repo == "" {
			return nil, fmt.Errorf("worktree record %s on %s has no usable path/repo", rec.RecordID, rec.OwnerID)
		}
		paths[rec.OwnerID] = worktreeInfo{path: path, repo: repo}
	}
	return paths, nil
}

// RecordedWorktree is one recorded worktree provisioning: the durable
// address and the repository it was carved from.
type RecordedWorktree struct {
	Path string
	Repo string
}

// RecordedWorktrees reads every isolated child's recorded worktree address
// from the trace, keyed by trace owner. It is the same scan recovery itself
// runs (scanWorktreePaths), with trustedRepo standing in for the per-scope
// work-unit resolver, so a caller with no scope manager — the session
// eviction's residue ledger, which must copy these paths BEFORE they are
// evicted — sees exactly the paths recovery tracks and none it does not.
//
// The repository is the trusted one, never anything derived from the path's
// current occupant: that recorded provenance is what a later delete-time
// ownership check is made against, and a squatter's self-reported repository
// would make the check circular (yaah-8esy PR-B). Read-only.
//
// SINGLE-REPOSITORY ASSUMPTION: trustedRepo stands in for EVERY owner, so a
// work-unit child forked from a DIFFERENT repository is recorded under the
// session repository, not its own. The residue ledger then names the session
// repo as that worktree's provenance; at reclamation
// recovery.WorktreeOwnedBy(sessionRepo, path) is false, so the janitor REFUSES
// it — the SAFE direction (a live or foreign worktree is never deleted), but
// the directory goes unreclaimed and the refusal reports the wrong reason. The
// runtime's per-owner repoFor resolver lives on the scope manager and is
// unavailable here at eviction time, so the resolver cannot be threaded
// through; this is documented rather than fixed. A same-repo session — the
// common case — records the correct provenance (yaah-8esy PR-B review).
func RecordedWorktrees(ctx context.Context, store *kerneltrace.SQLiteTraceStore, trustedRepo string) (map[string]RecordedWorktree, error) {
	paths, err := scanWorktreePaths(ctx, store, trustedRepo, func(string, string) string { return trustedRepo }, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]RecordedWorktree, len(paths))
	for owner, info := range paths {
		out[owner] = RecordedWorktree{Path: info.path, Repo: info.repo}
	}
	return out, nil
}

// RecordedWorktreesFor is RecordedWorktrees restricted to the given owner IDs:
// the eviction already knows which owners it is about to evict, so it need not
// pay a full-trace scan for every other owner's records. The recorded set for
// the candidate owners is identical to RecordedWorktrees' — only unrelated
// records are skipped (yaah-8esy PR-B review LOW).
func RecordedWorktreesFor(ctx context.Context, store *kerneltrace.SQLiteTraceStore, trustedRepo string, owners []string) (map[string]RecordedWorktree, error) {
	only := make(map[string]bool, len(owners))
	for _, o := range owners {
		only[o] = true
	}
	paths, err := scanWorktreePaths(ctx, store, trustedRepo, func(string, string) string { return trustedRepo }, only)
	if err != nil {
		return nil, err
	}
	out := make(map[string]RecordedWorktree, len(paths))
	for owner, info := range paths {
		out[owner] = RecordedWorktree{Path: info.path, Repo: info.repo}
	}
	return out, nil
}

// RegisteredWorktreePaths runs git's worktree registry for repoPath
// and returns the registered worktree paths. A lookup failure is an
// error, not an empty registry: callers that must not delete on a
// broken registry (the prune path) refuse on it, while callers that
// only refuse adoption treat it as nothing-registered.
func RegisteredWorktreePaths(ctx context.Context, repoPath string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", repoPath, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return nil, fmt.Errorf("git worktree list: %w", err)
	}
	var paths []string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "worktree ") {
			paths = append(paths, strings.TrimPrefix(line, "worktree "))
		}
	}
	return paths, nil
}

// WorktreeOwnedBy verifies the CURRENT occupant of path is a git
// worktree belonging to repoPath: its .git file's gitdir must point
// under the repository's worktree administration. Git's registry can
// keep stale entries after the original directory is gone, and a
// directory can be replaced with unrelated data — the registry alone
// is not ownership, and neither is a user-supplied path.
func WorktreeOwnedBy(repoPath, path string) bool {
	data, err := os.ReadFile(filepath.Join(path, ".git"))
	if err != nil {
		return false // no .git file: not a worktree (a clone has a directory)
	}
	const prefix = "gitdir: "
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(line, prefix) {
		return false
	}
	gitdir := strings.TrimSpace(strings.TrimPrefix(line, prefix))
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(path, gitdir)
	}
	gitdir = filepath.Clean(gitdir)

	// Ownership is a filesystem-identity question, not a string-prefix
	// one. Git writes the gitdir in the physical form (macOS temp dirs
	// resolve /var through /private/var; Windows git writes the long
	// path while the recorded repo path may be the 8.3 short-name form),
	// so the two paths we compare are routinely spelled differently.
	// No amount of filepath.EvalSymlinks fixes that: EvalSymlinks fails
	// once the deregistered worktree's admin dir is gone, and on Windows
	// it does not expand 8.3 aliases at all. A lexical prefix check is
	// therefore unsound on both platforms.
	//
	// Instead, assert two things:
	//   1. shape: the gitdir is a worktree admin entry, i.e. of the form
	//      <gitdir-parent>/.git/worktrees/<name> — its parent directory
	//      is literally named "worktrees".
	//   2. identity: that "worktrees" directory's parent (the repository's
	//      .git directory) IS the same directory as repoPath/.git, compared
	//      by os.SameFile (device+inode on Unix, volume+file-index on
	//      Windows). Both .git directories still exist for a deregistered
	//      orphan — only the worktrees/<name> admin entry is removed — so
	//      this stays checkable and is spelling-independent.
	admin := filepath.Dir(gitdir)
	if filepath.Base(admin) != "worktrees" {
		return false // gitdir does not point into a git worktrees admin dir
	}
	gitDirOfWorktree := filepath.Dir(admin)
	// The repo may itself be a linked worktree, where <repoPath>/.git is a
	// FILE pointing into a shared admin dir. Compare against git's common
	// directory instead; otherwise nested worktrees fail the ownership proof
	// and janitor/prune refuse to reclaim them.
	wantGitDir, err := gitCommonDir(context.Background(), repoPath)
	if err != nil || wantGitDir == "" {
		// A deregistered orphan's fake/minimal repo may not answer git
		// rev-parse at all; fall back to the lexical .git directory, which
		// still compares by filesystem identity through symlinked roots.
		wantGitDir = filepath.Join(repoPath, ".git")
	}
	gotInfo, gerr := os.Stat(gitDirOfWorktree)
	wantInfo, werr := os.Stat(wantGitDir)
	if gerr != nil || werr != nil {
		return false // the owning .git dir is gone: no longer a worktree of repoPath
	}
	return os.SameFile(gotInfo, wantInfo)
}

// gitCommonDir returns the absolute common .git directory for repoPath,
// resolving linked worktrees whose .git is a file.
func gitCommonDir(ctx context.Context, repoPath string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	cmd.Dir = repoPath
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		return "", fmt.Errorf("git common dir is empty for %s", repoPath)
	}
	return filepath.Abs(dir)
}

// IsRegisteredWorktree reports whether path is currently registered as
// a git worktree of repoPath. A worktree left behind by a killed run
// still appears in `git worktree list`; unrelated data in a
// user-configurable worktree root does not — which is what makes both
// clearing a stale path (provisioning) and adopting a recovered one
// (recovery) safe: the git registry, not the filesystem, decides
// what yaah may own or destroy.
func IsRegisteredWorktree(ctx context.Context, repoPath, path string) bool {
	out, err := exec.CommandContext(ctx, "git", "-C", repoPath, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return false
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	wantStat, statErr := os.Stat(abs)
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(line, "worktree ") {
			continue
		}
		wt, err := filepath.Abs(strings.TrimPrefix(line, "worktree "))
		if err != nil {
			continue
		}
		// Windows paths differ in case; a lexical compare there would
		// miss the registered entry. Temp dirs also differ lexically
		// on other platforms — macOS resolves /var through a symlink
		// to /private/var, Windows may hand out an 8.3 short name —
		// so after the string compare, os.SameFile compares the
		// directories themselves, which no naming quirk can fool.
		if runtime.GOOS == "windows" {
			if strings.EqualFold(filepath.Clean(wt), filepath.Clean(abs)) {
				return true
			}
		} else if filepath.Clean(wt) == filepath.Clean(abs) {
			return true
		}
		if statErr == nil {
			if wtStat, werr := os.Stat(wt); werr == nil && os.SameFile(wantStat, wtStat) {
				return true
			}
		}
	}
	return false
}

// dirSize sums a directory tree's file sizes — the orphan report's
// "how much is on the line" number.
func dirSize(path string) int64 {
	var total int64
	_ = fs.WalkDir(os.DirFS(path), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // best effort: the report is a warning, not an audit
		}
		if info, ierr := d.Info(); ierr == nil && !d.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}
