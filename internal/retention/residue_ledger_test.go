package retention

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"

	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/janitor"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/residue"
	"github.com/goatherdai/yaah/internal/sessions"
	"github.com/goatherdai/yaah/internal/tracestore"
)

// yaah-8esy PR-B: session deletion evicts the trace paths that are the ONLY
// record of a retained dispatch's worktree. These tests pin the fix — the
// worktree survives the delete, the residue ledger keeps its address, and the
// janitor can still reclaim it under its provenance/liveness guards — and pin
// the guards themselves: a live worktree and an unprovable entry are never
// reclaimed.

const retentionSubOwner = "sub-worker-sess-main"

// newResidueFixture builds a real git repository with one registered worktree,
// a trace store holding the fork record that addresses it, and a state
// database whose session owns that sub-agent trace owner — everything a
// kernel-first delete touches.
type residueFixture struct {
	t         *testing.T
	dir       string
	repo      string
	worktree  string
	tracePath string
	store     *kerneltrace.SQLiteTraceStore
	db        *memory.DB
}

func newResidueFixture(t *testing.T) *residueFixture {
	t.Helper()
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	runGit(t, dir, "init", "-q", repo)
	runGit(t, repo, "config", "user.email", "t@t")
	runGit(t, repo, "config", "user.name", "t")
	writeFile(t, filepath.Join(repo, "README.md"), "x")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-qm", "init")

	worktree := filepath.Join(dir, "wt-retained")
	runGit(t, repo, "worktree", "add", "--detach", worktree, "HEAD")

	tracePath := filepath.Join(dir, "trace.db")
	store, err := kerneltrace.NewSQLiteTraceStore(tracePath)
	if err != nil {
		t.Fatalf("NewSQLiteTraceStore: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })

	// The fork record is the only place a retained worktree's address is
	// written down: recovery reads sandbox_path from it.
	if _, err := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: "intent:fork",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID: retentionSubOwner,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: goatherd.SchemaScopeForked,
				Payload: map[string]any{
					"child_owner":  retentionSubOwner,
					"sandbox_path": worktree,
				},
			}},
		}},
	}); err != nil {
		t.Fatalf("append fork record: %v", err)
	}

	db, err := memory.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("memory.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CreateSession(memory.Session{ID: "sess-main", StartedAt: 1730000000, CWD: dir}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := db.RecordTraceOwner(retentionSubOwner, "sess-main", "subagent"); err != nil {
		t.Fatalf("RecordTraceOwner: %v", err)
	}

	return &residueFixture{t: t, dir: dir, repo: repo, worktree: worktree, tracePath: tracePath, store: store, db: db}
}

// deleteSession runs the real kernel-first delete the CLI and ACP surfaces run.
func (f *residueFixture) deleteSession() {
	f.t.Helper()
	evictor := NewEvictor(tracestore.Config{DSN: f.tracePath}).WithResidueRepo(f.repo)
	reg := sessions.New(f.db).WithEvictor(evictor)
	if err := reg.Delete("sess-main"); err != nil {
		f.t.Fatalf("delete session: %v", err)
	}
}

// scanStore opens a second handle on the same trace file, the way `yaah
// janitor scan` opens it: read-only, after the delete.
func (f *residueFixture) scanStore() *kerneltrace.SQLiteTraceStore {
	f.t.Helper()
	store, err := kerneltrace.NewSQLiteTraceStore(f.tracePath)
	if err != nil {
		f.t.Fatalf("reopen trace store: %v", err)
	}
	f.t.Cleanup(func() { store.Close(context.Background()) })
	return store
}

// TestSessionDeleteKeepsWorktreeReclaimable is the safety core of PR-B: the
// delete does NOT tear the worktree down (that stays the janitor's job, under
// its own guards), and after the trace path is evicted the ledger is the only
// thing that can still name it — so the janitor must classify it and reclaim
// it.
func TestSessionDeleteKeepsWorktreeReclaimable(t *testing.T) {
	f := newResidueFixture(t)
	before := dirSizeOf(t, f.worktree)

	f.deleteSession()

	// 1. The worktree survives the delete: eviction is a pure trace operation.
	if _, err := os.Stat(f.worktree); err != nil {
		t.Fatalf("worktree did not survive session delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.repo, ".git", "worktrees")); err != nil {
		t.Fatalf("git's worktree administration was removed by the delete: %v", err)
	}
	// 2. The trace path that addressed it is gone — nothing but the ledger names
	//    the worktree any more.
	if _, err := f.store.ReadOwnerPrefix(context.Background(), kerneltrace.TrustedReadContext, retentionSubOwner, 0, kerneltrace.ModeBoth); !errors.Is(err, kerneltrace.ErrOwnerEvicted) {
		t.Fatalf("sub-agent trace owner after delete = %v, want ErrOwnerEvicted", err)
	}
	// 3. The ledger recorded it, with the trusted repository, BEFORE eviction.
	entries, err := residue.Load(f.repo)
	if err != nil {
		t.Fatalf("load residue ledger: %v", err)
	}
	if len(entries) != 1 || entries[0].Path != f.worktree || entries[0].Repo != f.repo || entries[0].Owner != retentionSubOwner {
		t.Fatalf("ledger = %#v, want one entry naming the worktree and its repository", entries)
	}

	store := f.scanStore()
	ctx := context.Background()

	// 4. The janitor finds it, from the ledger alone.
	findings := janitor.ScanDeletedSessionResidue(ctx, store, f.repo)
	if len(findings) != 1 {
		t.Fatalf("classify findings = %#v, want one deleted-session-residue", findings)
	}
	if findings[0].Kind != janitor.KindDeletedSessionResidue || findings[0].Repo != f.repo || !findings[0].SafeToDelete {
		t.Errorf("finding = %+v, want a reclaimable-in-principle deleted-session-residue", findings[0])
	}

	// 5. Age it past the review window, but leave it REGISTERED: a live worktree
	//    is never reclaimed, and the scan must not call it reclaimable-now.
	ageDir(t, f.worktree, 72*time.Hour)
	opts := janitor.SweepOptions{Now: time.Now, SettledWorktreeAge: 24 * time.Hour}
	report, err := janitor.Scan(ctx, janitor.ScanOptions{Store: store, RepoPath: f.repo, Sweep: opts})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if report.ReclaimableBytes != 0 {
		t.Errorf("ReclaimableBytes = %d with a live registered worktree, want 0", report.ReclaimableBytes)
	}
	collector := janitor.NewCollector(store, &recovery.Report{}, f.repo, opts)
	targets, err := collector.Targets(ctx)
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 0 {
		t.Fatalf("targets = %#v, want none — the worktree is still live (registered with git)", targets)
	}

	// 6. Deregister it (the teardown-missed shape) and the janitor reclaims it
	//    through the ledger, auditing the provenance again at delete time.
	deregisterWorktree(f.t, f.repo, f.worktree)
	// git's bookkeeping may touch directories; the age gate judges the
	// worktree's own mtime, so re-assert it after deregistration.
	ageDir(t, f.worktree, 72*time.Hour)
	targets, err = collector.Targets(ctx)
	if err != nil {
		t.Fatalf("Targets after deregister: %v", err)
	}
	if len(targets) != 1 || targets[0].Kind != janitor.KindDeletedSessionResidue || targets[0].Repo != f.repo {
		t.Fatalf("targets = %#v, want one deleted-session-residue target", targets)
	}
	if targets[0].Bytes != before {
		t.Errorf("target bytes = %d, want %d", targets[0].Bytes, before)
	}
	res := collector.Execute(ctx, targets)
	if res.DeletedWorktrees != 1 || len(res.Failed) != 0 {
		t.Fatalf("execute = %+v, want one clean worktree deletion", res)
	}
	if _, err := os.Stat(f.worktree); !os.IsNotExist(err) {
		t.Errorf("worktree still exists after reclamation: %v", err)
	}
	// 7. The ledger no longer names a directory that is gone.
	if entries, err := residue.Load(f.repo); err != nil || len(entries) != 0 {
		t.Errorf("ledger after reclamation = %#v, %v; want empty", entries, err)
	}
}

// TestResidueLedgerEntryWithoutRepoIsReportOnly pins the provenance rule: the
// collector refuses to delete a worktree whose repository it cannot name, so
// the finding must not claim it is reclaimable either.
func TestResidueLedgerEntryWithoutRepoIsReportOnly(t *testing.T) {
	f := newResidueFixture(t)
	f.deleteSession()
	otherJSON := filepath.Join(f.dir, "wt-unprovable")
	runGit(t, f.repo, "worktree", "add", "--detach", otherJSON, "HEAD")
	ageDir(t, otherJSON, 72*time.Hour)
	if err := residue.Append(f.repo, []residue.Entry{{Owner: "sub-gone", Path: otherJSON}}); err != nil {
		t.Fatalf("residue.Append: %v", err)
	}

	store := f.scanStore()
	ctx := context.Background()
	findings := janitor.ScanDeletedSessionResidue(ctx, store, f.repo)
	var unproven *janitor.Finding
	for i := range findings {
		if findings[i].Path == otherJSON {
			unproven = &findings[i]
		}
	}
	if unproven == nil {
		t.Fatalf("findings = %#v, want the unprovable entry", findings)
	}
	if unproven.SafeToDelete {
		t.Error("a ledger entry with no recorded repository was reported reclaimable")
	}

	collector := janitor.NewCollector(store, &recovery.Report{}, f.repo, janitor.SweepOptions{
		Now: time.Now, SettledWorktreeAge: 24 * time.Hour,
	})
	targets, err := collector.Targets(ctx)
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	for _, tg := range targets {
		if tg.Path == otherJSON {
			t.Fatalf("targets = %#v, want the unprovable worktree skipped", targets)
		}
	}
	if _, err := os.Stat(otherJSON); err != nil {
		t.Errorf("unprovable worktree was removed: %v", err)
	}
}

// TestSessionDeleteWritesNoLedgerEntryForATornDownWorktree pins the reverse:
// a worktree that is already gone is nothing to reclaim, so the delete must not
// leave a ledger line that outlives its subject.
func TestSessionDeleteWritesNoLedgerEntryForATornDownWorktree(t *testing.T) {
	f := newResidueFixture(t)
	deregisterWorktree(t, f.repo, f.worktree)
	if err := os.RemoveAll(f.worktree); err != nil {
		t.Fatalf("remove worktree: %v", err)
	}
	f.deleteSession()
	entries, err := residue.Load(f.repo)
	if err != nil {
		t.Fatalf("load ledger: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("ledger = %#v, want no entry for a worktree that was already gone", entries)
	}
}

// helpers

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// deregisterWorktree models the teardown-missed shape: the checkout stays on
// disk, git's registry no longer lists it.
func deregisterWorktree(t *testing.T, repo, path string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(path, ".git"))
	if err != nil {
		t.Fatalf("read .git file: %v", err)
	}
	gitdir := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(data)), "gitdir: "))
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(path, gitdir)
	}
	if err := os.RemoveAll(gitdir); err != nil {
		t.Fatalf("remove worktree admin dir: %v", err)
	}
	runGit(t, repo, "worktree", "prune")
}

// ageDir backdates only the directory (never the .git file, whose own mtime
// the ownership proof does not consult but which other tests rely on).
func ageDir(t *testing.T, path string, age time.Duration) {
	t.Helper()
	old := time.Now().Add(-age)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("age %s: %v", path, err)
	}
}

func dirSizeOf(t *testing.T, path string) int64 {
	t.Helper()
	var total int64
	err := filepath.WalkDir(path, func(_ string, entry os.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, ierr := entry.Info(); ierr == nil {
				total += info.Size()
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("size %s: %v", path, err)
	}
	return total
}
