package runner

// revert_ignored_test.go pins yaah-04fp: a revert on the git worktree lane also
// removes the IGNORED files the run created after the pre-run capture. The
// runtime's Apply preserves ignored content on purpose (its CleanPolicy is the
// untracked axis), so the revert's ignored half is yaah's own: the capture
// records the ignored set, the rollback removes what the set does not name, and
// both halves are confined to a worktree this dispatch OWNS — never the
// in-place repository root, whose ignored .yaah trees are host state.

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/sandboxfake"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/supervisionapi"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// newIgnoredRevertWorktree builds the worktree-lane substrate: a temp
// repository that ignores build output and node_modules, a detached worktree of
// it (what a workdir dispatch actually works in), and the scope that owns that
// worktree. The scope's sandbox is a REAL git worktree sandbox, so Capture and
// Apply move real files and the ignored listing runs on real git.
func newIgnoredRevertWorktree(t *testing.T) (wt string, scope *goatherd.Scope) {
	t.Helper()
	repo := newRunnerTestGitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("build/\nnode_modules/\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "pkg"), 0o755); err != nil {
		t.Fatalf("mkdir pkg: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "pkg", "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatalf("write pkg/keep.txt: %v", err)
	}
	mustRunnerGit(t, repo, "add", ".gitignore", "pkg/keep.txt")
	mustRunnerGit(t, repo, "commit", "-m", "ignore build output")

	wt = filepath.Join(t.TempDir(), "wt")
	sb := goatherdgit.NewWorktreeSandbox(repo, wt)
	if err := sb.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create worktree sandbox: %v", err)
	}

	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	scope, err = mgr.Create("sess-ignored-revert", sb)
	if err != nil {
		t.Fatalf("create scope over the worktree sandbox: %v", err)
	}
	if !revertOwnsSandbox(scope) {
		t.Fatal("the worktree sandbox must read as an owned isolated sandbox — the ignored rollback is gated on it")
	}
	return wt, scope
}

// readIgnoredCaseFile reads a file for the assertions, failing on error.
func readIgnoredCaseFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// TestRevertRollbackRemovesIgnoredFilesCreatedAfterCapture is the primary case:
// the run leaves an ignored build artifact AND edits a tracked file; the revert
// must rewind the tracked edit and remove the ignored artifact.
func TestRevertRollbackRemovesIgnoredFilesCreatedAfterCapture(t *testing.T) {
	wt, scope := newIgnoredRevertWorktree(t)
	ctx := context.Background()

	capture := preRunCapture{scope: scope}
	if err := capture.capture(ctx); err != nil {
		t.Fatalf("pre-run capture: %v", err)
	}
	if capture.ignored == nil {
		t.Fatal("the worktree capture must record an ignored set, even an empty one")
	}
	if len(capture.ignored) != 0 {
		t.Fatalf("a fresh worktree holds no ignored paths, capture recorded %v", capture.ignored)
	}

	// The run: an ignored build artifact plus a tracked edit, so one
	// assertion covers both halves of the revert.
	if err := os.MkdirAll(filepath.Join(wt, "build"), 0o755); err != nil {
		t.Fatalf("mkdir build: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "build", "out.o"), []byte("object"), 0o644); err != nil {
		t.Fatalf("write build/out.o: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "README.md"), []byte("# Changed by the run"), 0o644); err != nil {
		t.Fatalf("edit tracked README.md: %v", err)
	}

	if err := rollbackForRedirect(ctx, scope, &capture, scope.ID()); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	if got := readIgnoredCaseFile(t, filepath.Join(wt, "README.md")); got != "# Test" {
		t.Errorf("tracked file after the revert = %q, want the captured content %q", got, "# Test")
	}
	if _, err := os.Stat(filepath.Join(wt, "build")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the ignored build/ the run created survived the revert (stat err = %v)", err)
	}
}

// TestRevertRollbackKeepsIgnoredContentTheCaptureHeld pins the other half: an
// ignored directory the workspace ALREADY held (the bootstrapped node_modules a
// worktree checkout lacks and WorktreeBootstrap recreates) is not the run's to
// lose. The test also pins the residual honestly: `--directory` collapses a
// wholly-ignored directory to ONE entry in both listings, so content the run
// added INSIDE a pre-existing ignored directory is indistinguishable from the
// directory it landed in and therefore survives (design §9).
func TestRevertRollbackKeepsIgnoredContentTheCaptureHeld(t *testing.T) {
	wt, scope := newIgnoredRevertWorktree(t)
	ctx := context.Background()

	bootstrapped := filepath.Join(wt, "node_modules", "pkg", "index.js")
	if err := os.MkdirAll(filepath.Dir(bootstrapped), 0o755); err != nil {
		t.Fatalf("mkdir bootstrapped node_modules: %v", err)
	}
	if err := os.WriteFile(bootstrapped, []byte("module"), 0o644); err != nil {
		t.Fatalf("write bootstrapped module: %v", err)
	}

	capture := preRunCapture{scope: scope}
	if err := capture.capture(ctx); err != nil {
		t.Fatalf("pre-run capture: %v", err)
	}
	if !capture.ignored["node_modules"] {
		t.Fatalf("the capture must hold the bootstrapped node_modules, recorded %v", capture.ignored)
	}

	// The run installs a cache INSIDE the directory the capture already held.
	cache := filepath.Join(wt, "node_modules", ".cache", "x")
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		t.Fatalf("mkdir node_modules/.cache: %v", err)
	}
	if err := os.WriteFile(cache, []byte("cache"), 0o644); err != nil {
		t.Fatalf("write node_modules/.cache/x: %v", err)
	}

	if err := rollbackForRedirect(ctx, scope, &capture, scope.ID()); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	if got := readIgnoredCaseFile(t, bootstrapped); got != "module" {
		t.Errorf("bootstrapped node_modules content after the revert = %q, want %q — a captured ignored path is not the run's to delete", got, "module")
	}
	if _, err := os.Stat(cache); err != nil {
		t.Errorf("content inside a PRE-EXISTING ignored directory must survive the revert (stat err = %v); the collapsed listing cannot tell it apart, and this is the residual design §9 names", err)
	}
}

// TestRevertRollbackNeverTouchesIgnoredPathsOnTheInPlaceLane is the guard
// negative: the in-place sandbox is not revertible at all, so it must take NO
// ignored listing and NO removal. The repository root there holds the ignored
// .yaah/proposals and .yaah/goatherd-worktrees the host must keep, so the
// existing skip-with-note behavior is the correct one and is unchanged.
func TestRevertRollbackNeverTouchesIgnoredPathsOnTheInPlaceLane(t *testing.T) {
	repo := newRunnerTestGitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("build/\n.yaah/\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	mustRunnerGit(t, repo, "add", ".gitignore")
	mustRunnerGit(t, repo, "commit", "-m", "ignore build output and .yaah")

	// Host state the in-place lane must never lose: a build artifact and a
	// proposal artifact directory, both ignored at the repository root.
	artifact := filepath.Join(repo, "build", "out.o")
	proposal := filepath.Join(repo, ".yaah", "proposals", "p1", "manifest.json")
	for _, f := range []string{artifact, proposal} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(f), err)
		}
		if err := os.WriteFile(f, []byte("host state"), 0o644); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}

	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	// The production shared-lane sandbox: in-place over the repository with
	// the untracked-preserving policy, and never isolated.
	sb := goatherdgit.NewLocalGitSandbox(repo, goatherdgit.WithCleanPolicy(goatherdgit.CleanPreserveUntracked))
	scope, err := mgr.Create("sess-inplace-revert", sb)
	if err != nil {
		t.Fatalf("create scope over the in-place sandbox: %v", err)
	}
	if revertOwnsSandbox(scope) {
		t.Fatal("the in-place sandbox must not read as an owned isolated sandbox")
	}

	// The skipped-rollback note stays observable, not just emitted.
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	ctx := context.Background()
	capture := preRunCapture{scope: scope}
	if err := capture.capture(ctx); err != nil {
		t.Fatalf("pre-run capture on the in-place lane: %v", err)
	}
	if capture.ignored != nil {
		t.Fatalf("the in-place lane must take no ignored listing, recorded %v", capture.ignored)
	}
	if dir, ok := ignoredWorkdir(scope); ok {
		t.Fatalf("ignoredWorkdir named %q on the in-place lane; no listing or removal may run there", dir)
	}

	if err := rollbackForRedirect(ctx, scope, &capture, scope.ID()); err != nil {
		t.Fatalf("the in-place lane's rollback must skip, not fail: %v", err)
	}
	for _, f := range []string{artifact, proposal} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("the in-place lane lost %s: %v — ignored host state is not a revert's to remove", f, err)
		}
	}
	logged := buf.String()
	if !strings.Contains(logged, "live revert: workspace rollback skipped") {
		t.Errorf("the skipped rollback must surface a clear note, got: %q", logged)
	}
	if !strings.Contains(logged, "shares its sandbox") {
		t.Errorf("the note must say why the rollback was skipped, got: %q", logged)
	}
}

// addressedFakeSandbox is the in-memory double with a workspace ADDRESS: the
// shape the capture's ignored listing runs against, and the only part of the
// worktree lane a dispatch-level test needs when the assertion is about the
// listing rather than about real git file motion.
type addressedFakeSandbox struct {
	*sandboxfake.Sandbox
	dir string
}

func (s *addressedFakeSandbox) Address() string { return s.dir }

// newAddressedFakeSandbox creates the double over dir.
func newAddressedFakeSandbox(t *testing.T, dir string) *addressedFakeSandbox {
	t.Helper()
	sb := &addressedFakeSandbox{Sandbox: sandboxfake.New(), dir: dir}
	if err := sb.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create addressed fake sandbox: %v", err)
	}
	return sb
}

// ignoredWriterProvider leaves an ignored directory in the worktree the sandbox
// NAMES during run 1, then wedges until the handoff cancels it; the call
// carrying the supervisor's guidance marks that a successor ran. It is
// revertAdoptionProvider's sibling for the cases where the files on disk are
// the assertion and the sandbox is the in-memory double that only names them.
type ignoredWriterProvider struct {
	worktree string
	// ignored is the worktree-relative directory the run creates; the file
	// inside it is what a successful removal must take away.
	ignored string
	// prepare, when set, runs after the artifact exists (the removal-failure
	// case uses it to make the artifact unremovable).
	prepare  func(artifactDir string) error
	started  chan struct{} // buffered 1: signals the wedged call began
	guidance string

	successorRan atomic.Bool
}

func (p *ignoredWriterProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	for _, m := range req.Messages {
		if m.Role == "user" && strings.Contains(m.Content, p.guidance) {
			p.successorRan.Store(true)
			return &types.ChatResponse{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "fresh-report"},
					FinishReason: "stop",
				}},
				Usage: types.Usage{TotalTokens: 5},
			}, nil
		}
	}
	dir := filepath.Join(p.worktree, p.ignored)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "out.o"), []byte("object"), 0o644); err != nil {
		return nil, err
	}
	if p.prepare != nil {
		if err := p.prepare(dir); err != nil {
			return nil, err
		}
	}
	select {
	case p.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// ignoredRevertHandoff is revertHandoff's provider-agnostic skeleton: start the
// dispatch, wait for its registration and for run 1 to wedge, perform the
// supervisor's claim → deposit(guidance, revert) → cancel, and return the
// dispatch outcome.
func ignoredRevertHandoff(t *testing.T, opts taskRunnerOpts, runs *supervision.Registry, guidance string, started <-chan struct{}) (string, error) {
	t.Helper()
	runner := makeTaskRunner(opts, 0)

	type runResult struct {
		result string
		err    error
	}
	done := make(chan runResult, 1)
	go func() {
		result, rerr := runner(context.Background(), jobs.SubAgentRun{}, "original task", tools.SubAgentParams{Role: "developer"})
		done <- runResult{result.Text, rerr}
	}()

	var scopeID string
	deadline := time.After(5 * time.Second)
	for {
		if ids := runs.ScopeIDs(); len(ids) > 0 {
			scopeID = ids[0]
			break
		}
		select {
		case <-deadline:
			t.Fatal("the dispatch never registered its run")
		case <-done:
			t.Fatal("the run ended before it could be redirected")
		default:
			time.Sleep(time.Millisecond)
		}
	}

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the first model call never started")
	}

	gen1, ok := runs.Generation(scopeID)
	if !ok {
		t.Fatal("the live registration must report its generation")
	}
	if _, err := runs.Redirect(scopeID, gen1, supervisionapi.RedirectRequest{Guidance: guidance, Revert: true}); err != nil {
		t.Fatalf("Redirect: %v", err)
	}
	if _, err := runs.CancelGeneration(scopeID, gen1); err != nil {
		t.Fatalf("CancelGeneration: %v", err)
	}

	select {
	case res := <-done:
		return res.result, res.err
	case <-time.After(10 * time.Second):
		t.Fatal("the redirected dispatch never returned")
		return "", nil
	}
}

// TestTaskRunner_LiveRevertRemovalFailureEndsWithoutSuccessor pins the failure
// contract of the ignored half: a revert whose ignored removal fails ends the
// dispatch naming the paths and starts NO successor — the same contract a
// failed Apply has (revert_adoption_test.go's
// TestTaskRunner_LiveRevertFailedApplyEndsWithoutSuccessor), because
// dispatch_run.go ends the sequence on either failure without distinguishing
// them.
func TestTaskRunner_LiveRevertRemovalFailureEndsWithoutSuccessor(t *testing.T) {
	if runtime.GOOS == "windows" {
		// The injection is a read-only directory, which does not stop a
		// removal on Windows the way it does on POSIX.
		t.Skip("making a directory read-only does not fail os.RemoveAll on Windows")
	}
	initTestRoles(t)

	// The double names a REAL worktree, so the capture takes a real listing
	// and the rollback removes real paths; only Capture and Apply are the
	// double's in-memory ones.
	wt, _ := newIgnoredRevertWorktree(t)
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(wt, "pkg", "build"), 0o755) })

	sb := newAddressedFakeSandbox(t, wt)
	runs := supervision.NewRegistry()
	mgr, store, root := newStartGateFixture(t, "sess-revert-removal-fail", sb)

	const guidance = "plan B: start over from the clean state"
	provider := &ignoredWriterProvider{
		worktree: wt,
		ignored:  filepath.Join("pkg", "build"),
		// A directory the removal cannot empty: without write permission on
		// it, os.RemoveAll fails on the entries inside.
		prepare:  func(dir string) error { return os.Chmod(dir, 0o500) },
		started:  make(chan struct{}, 1),
		guidance: guidance,
	}

	result, err := ignoredRevertHandoff(t, startGateOpts(mgr, store, root.ID(), runs, provider, false), runs, guidance, provider.started)
	if err == nil {
		t.Fatalf("a revert whose ignored removal failed must fail the dispatch, got result %q", result)
	}
	if !strings.Contains(err.Error(), "live revert failed") {
		t.Errorf("dispatch error = %v, want the live-revert-failed report", err)
	}
	if !strings.Contains(err.Error(), "partially reset") {
		t.Errorf("dispatch error = %v, want the inspect-before-retry warning", err)
	}
	if !strings.Contains(err.Error(), "remove ignored files created after the capture") {
		t.Errorf("dispatch error = %v, want the ignored removal named as the failure (not the Apply or the listing)", err)
	}
	if !strings.Contains(err.Error(), filepath.Join("pkg", "build")) {
		t.Errorf("dispatch error = %v, want the unremovable path named", err)
	}
	if provider.successorRan.Load() {
		t.Error("a successor loop started — a failed ignored removal must end the sequence")
	}
	if result != "" {
		t.Errorf("dispatch result = %q, want empty — the cancelled run's report must not leak out", result)
	}
	if ids := runs.ScopeIDs(); len(ids) != 0 {
		t.Errorf("ScopeIDs after the failed revert = %v, want the dispatch unregistered", ids)
	}
}

// TestRevertCaptureFailsWhenIgnoredListingFails pins the capture half: the
// ignored set is part of the snapshot, so a listing that cannot be taken fails
// the capture exactly like a failed Capture — the snapshot is zeroed, ok is
// cleared, Reversible reads false, and (end to end) a supervised dispatch is
// refused at start instead of running with a revert that could not clean up.
func TestRevertCaptureFailsWhenIgnoredListingFails(t *testing.T) {
	initTestRoles(t)

	// An isolated, ADDRESSED sandbox whose address is a directory git cannot
	// enter (a worktree that vanished): Capture — the double's in-memory one —
	// succeeds, the listing cannot. The address is deliberately NOT an empty
	// temp dir: git walks up from a directory to find its repository, and a
	// temp dir on this host sits inside one, which would make the listing
	// succeed for the wrong reason.
	sb := newAddressedFakeSandbox(t, filepath.Join(t.TempDir(), "vanished-worktree"))
	runs := supervision.NewRegistry()
	mgr, store, root := newStartGateFixture(t, "sess-revert-listing-fail", sb)

	capture := preRunCapture{scope: root}
	cerr := capture.capture(context.Background())
	if cerr == nil {
		t.Fatal("a failed ignored listing must fail the capture")
	}
	if !strings.Contains(cerr.Error(), "list ignored paths") {
		t.Errorf("capture error = %v, want the failed listing named", cerr)
	}
	if capture.ok {
		t.Error("a failed ignored listing left capture.ok true — the snapshot would advertise a revert that cannot clean up")
	}
	if capture.ignored != nil {
		t.Errorf("a failed listing left an ignored set behind: %v", capture.ignored)
	}
	if capture.state.Backend != "" || capture.state.Revision != "" || len(capture.state.Data) != 0 {
		t.Errorf("a failed listing left a stale snapshot state behind: %+v", capture.state)
	}
	if revertCanRollBack(root, capture.ok) {
		t.Error("a failed ignored listing must leave the dispatch not revertible")
	}

	// End to end: the same failure refuses a SUPERVISED dispatch at start,
	// through the existing gate rather than through a new envelope note.
	provider := &countingProvider{}
	runner := makeTaskRunner(startGateOpts(mgr, store, root.ID(), runs, provider, false), 0)
	_, rerr := runner(tools.WithSupervisedDispatch(context.Background(), true), jobs.SubAgentRun{}, "fix the widget", tools.SubAgentParams{Role: "developer"})
	if !errors.Is(rerr, ErrSupervisedCaptureFailed) {
		t.Fatalf("supervised dispatch with a failed ignored listing = %v, want ErrSupervisedCaptureFailed", rerr)
	}
	if got := provider.calls.Load(); got != 0 {
		t.Errorf("the refused dispatch reached the model %d time(s); it must fail at start", got)
	}
}

// TestIgnoredListingCollapsesIgnoredDirectories pins the listing's shape
// directly: `-z --directory` reports a wholly-ignored directory as ONE entry
// with a trailing slash, which is what keeps a node_modules from costing one
// entry per file, and the key form drops that slash so a capture entry and a
// rollback entry compare equal.
func TestIgnoredListingCollapsesIgnoredDirectories(t *testing.T) {
	wt, _ := newIgnoredRevertWorktree(t)
	nested := filepath.Join(wt, "node_modules", "a", "b", "c")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir nested ignored dir: %v", err)
	}
	for _, name := range []string{"one.js", "two.js", "three.js"} {
		if err := os.WriteFile(filepath.Join(nested, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	entries, err := listIgnoredPaths(context.Background(), wt)
	if err != nil {
		t.Fatalf("list ignored paths: %v", err)
	}
	if len(entries) != 1 || entries[0] != "node_modules/" {
		t.Fatalf("ignored listing = %v, want the single collapsed entry %q", entries, "node_modules/")
	}
	if ignoredKey(entries[0]) != "node_modules" {
		t.Errorf("ignoredKey(%q) = %q, want %q", entries[0], ignoredKey(entries[0]), "node_modules")
	}
}

// TestIgnoredRemovalTargetRefusesEscapes pins the containment gate on its own:
// a git-reported entry that does not stay inside the worktree is a LOUD
// failure, never a silent skip, because a silently skipped path is an ignored
// file a revert claims to have removed and did not.
func TestIgnoredRemovalTargetRefusesEscapes(t *testing.T) {
	wt, scope := newIgnoredRevertWorktree(t)
	ctx := context.Background()

	for _, entry := range []string{
		"../outside",
		filepath.Join("..", "..", "outside"),
		filepath.Join(string(filepath.Separator), "etc", "passwd"),
	} {
		if _, err := ignoredRemovalTarget(wt, entry); err == nil {
			t.Errorf("ignoredRemovalTarget(%q) accepted a path outside the worktree", entry)
		}
	}

	// The worktree directory itself must be ABSOLUTE: a deletion path
	// resolved against the process CWD would check one tree and remove
	// from another.
	if _, err := ignoredRemovalTarget(filepath.Join("relative", "wt"), "build/"); err == nil {
		t.Error("ignoredRemovalTarget accepted a non-absolute worktree directory")
	} else if !strings.Contains(err.Error(), "not absolute") {
		t.Errorf("relative worktree refusal = %v, want it to name the missing absolute form", err)
	}

	// An in-tree entry resolves, and the rollback then removes it.
	if err := os.MkdirAll(filepath.Join(wt, "build"), 0o755); err != nil {
		t.Fatalf("mkdir build: %v", err)
	}
	target, err := ignoredRemovalTarget(wt, "build/")
	if err != nil {
		t.Fatalf("ignoredRemovalTarget(build/): %v", err)
	}
	if want := filepath.Join(wt, "build"); target != want {
		t.Errorf("ignoredRemovalTarget(build/) = %q, want %q", target, want)
	}

	// A symlink INSIDE the worktree is the run's leftover and is removable
	// (os.RemoveAll unlinks the entry, never its target).
	if runtime.GOOS != "windows" {
		link := filepath.Join(wt, "build", "escape")
		if err := os.Symlink(filepath.Dir(wt), link); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if err := removeIgnoredWorktreeSince(ctx, scope, map[string]bool{}); err != nil {
			t.Fatalf("removeIgnoredWorktreeSince: %v", err)
		}
		if _, err := os.Stat(filepath.Join(wt, "build")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the ignored build/ (holding a symlink) survived removal (stat err = %v)", err)
		}
		if _, err := os.Stat(filepath.Dir(wt)); err != nil {
			t.Errorf("the symlink's TARGET was touched: %v", err)
		}

		// A symlink INSIDE the worktree that points OUTSIDE it: the lexical
		// check passes ("link/child" is in-tree), so only resolving the
		// parent catches it. This refusal is security-critical — without it
		// an ignored entry deletes an out-of-tree directory.
		outside := filepath.Join(filepath.Dir(wt), "outside-target")
		if err := os.MkdirAll(filepath.Join(outside, "child"), 0o755); err != nil {
			t.Fatalf("mkdir outside target: %v", err)
		}
		if err := os.Symlink(outside, filepath.Join(wt, "link")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if _, err := ignoredRemovalTarget(wt, filepath.Join("link", "child")); err == nil {
			t.Error("ignoredRemovalTarget accepted a path whose parent is a symlink out of the worktree")
		} else if !strings.Contains(err.Error(), "resolves outside the worktree") {
			t.Errorf("symlink escape refusal = %v, want it to name the resolution as outside", err)
		}

		// The refusal must also be true of the SWEEP, and it must cost the
		// outside tree nothing: an error return that still deleted the
		// outside content would be the defect, not the fix.
		outsideFile := filepath.Join(outside, "child", "keep.txt")
		if werr := os.WriteFile(outsideFile, []byte("outside"), 0o644); werr != nil {
			t.Fatalf("write outside content: %v", werr)
		}
		if serr := removeIgnoredWorktreeSince(ctx, scope, map[string]bool{}); serr != nil {
			t.Fatalf("removeIgnoredWorktreeSince over a worktree holding an out-of-tree symlink: %v", serr)
		}
		if got := readIgnoredCaseFile(t, outsideFile); got != "outside" {
			t.Errorf("outside content after the sweep = %q, want it intact — the escape is not the sweep's to delete", got)
		}

		// A SYMLINKED worktree directory is the sane case: resolution maps it
		// back onto the real tree, so containment still holds and an in-tree
		// entry still resolves.
		linkDir := filepath.Join(filepath.Dir(wt), "wt-link")
		if err := os.Symlink(wt, linkDir); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		target, terr := ignoredRemovalTarget(linkDir, filepath.Join("pkg", "keep.txt"))
		if terr != nil {
			t.Errorf("ignoredRemovalTarget through a symlinked worktree: %v", terr)
		} else if want := filepath.Join(linkDir, "pkg", "keep.txt"); target != want {
			t.Errorf("ignoredRemovalTarget through a symlinked worktree = %q, want %q", target, want)
		}
		if _, err := ignoredRemovalTarget(linkDir, "../outside"); err == nil {
			t.Error("a symlinked worktree let an escape through")
		}
	}
}

// TestIgnoredRemovalIsFdRelativeThroughTheWorktreeRoot pins the TOCTOU fix: the
// deletion is performed through a root handle on the owned worktree, not through
// the absolute path the lexical pre-check returned. A parent directory re-pointed
// at an out-of-tree symlink BETWEEN the check and the unlink would make a
// path-based removal delete outside the worktree; os.Root resolves every
// component from the directory it already holds and refuses the escape by
// construction. The case below deliberately bypasses the lexical pre-check (it
// calls the removal seam directly), which is exactly the post-check state the
// string check cannot see.
func TestIgnoredRemovalIsFdRelativeThroughTheWorktreeRoot(t *testing.T) {
	wt, scope := newIgnoredRevertWorktree(t)
	ctx := context.Background()

	outside := filepath.Join(filepath.Dir(wt), "outside-target")
	victim := filepath.Join(outside, "child", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(victim), 0o755); err != nil {
		t.Fatalf("mkdir outside target: %v", err)
	}
	if err := os.WriteFile(victim, []byte("outside"), 0o644); err != nil {
		t.Fatalf("write outside content: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(wt, "link")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	// The hazard is real, so the refusal below is load-bearing: a PATH-based
	// removal of link/child reaches the outside tree, because the kernel
	// resolves the symlinked parent after the string was vetted.
	if got := readIgnoredCaseFile(t, filepath.Join(wt, "link", "child", "keep.txt")); got != "outside" {
		t.Fatalf("the escape fixture does not reach the outside file, read %q", got)
	}

	root, err := os.OpenRoot(wt)
	if err != nil {
		t.Fatalf("open the worktree root: %v", err)
	}
	defer func() { _ = root.Close() }()
	if rerr := removeIgnoredEntry(root, filepath.Join("link", "child")); rerr == nil {
		t.Fatal("removeIgnoredEntry removed a path whose parent is a symlink out of the worktree")
	}
	if got := readIgnoredCaseFile(t, victim); got != "outside" {
		t.Errorf("the outside file after the refused removal = %q, want it intact", got)
	}

	// Through the worktree lane: a real in-tree removal still works on the same
	// handle, and the outside tree is still untouched afterwards — the fix is
	// not a refusal to delete anything.
	leftover := filepath.Join(wt, "build", "out.o")
	if err := os.MkdirAll(filepath.Dir(leftover), 0o755); err != nil {
		t.Fatalf("mkdir build: %v", err)
	}
	if err := os.WriteFile(leftover, []byte("object"), 0o644); err != nil {
		t.Fatalf("write build/out.o: %v", err)
	}
	if serr := removeIgnoredWorktreeSince(ctx, scope, map[string]bool{}); serr != nil {
		t.Fatalf("removeIgnoredWorktreeSince: %v", serr)
	}
	if _, err := os.Stat(filepath.Join(wt, "build")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the ignored build/ survived the fd-relative sweep (stat err = %v)", err)
	}
	if got := readIgnoredCaseFile(t, victim); got != "outside" {
		t.Errorf("the outside file after the sweep = %q, want it intact", got)
	}
}

// TestRollbackSkipsIgnoredSweepWhenNoSetWasCaptured pins the nil-set contract
// end to end: a capture with ok but NO ignored listing (a substrate that could
// not list) must skip the ignored half with a warning, never sweep against the
// nil map — sweeping would read every ignored path as new and delete the
// bootstrapped node_modules along with the run's leftovers.
func TestRollbackSkipsIgnoredSweepWhenNoSetWasCaptured(t *testing.T) {
	wt, scope := newIgnoredRevertWorktree(t)
	ctx := context.Background()

	bootstrapped := filepath.Join(wt, "node_modules", "pkg", "index.js")
	if err := os.MkdirAll(filepath.Dir(bootstrapped), 0o755); err != nil {
		t.Fatalf("mkdir bootstrapped node_modules: %v", err)
	}
	if err := os.WriteFile(bootstrapped, []byte("module"), 0o644); err != nil {
		t.Fatalf("write bootstrapped module: %v", err)
	}

	capture := preRunCapture{scope: scope}
	if err := capture.capture(ctx); err != nil {
		t.Fatalf("pre-run capture: %v", err)
	}
	if !capture.ok {
		t.Fatal("the capture must have succeeded — the nil set below stands for a substrate that took no listing")
	}

	// The run leaves an ignored artifact, and the snapshot arrives at the
	// rollback with no listing behind it (the shape a substrate that names no
	// host worktree produces).
	leftover := filepath.Join(wt, "build", "out.o")
	if err := os.MkdirAll(filepath.Dir(leftover), 0o755); err != nil {
		t.Fatalf("mkdir build: %v", err)
	}
	if err := os.WriteFile(leftover, []byte("object"), 0o644); err != nil {
		t.Fatalf("write build/out.o: %v", err)
	}
	capture.ignored = nil

	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	if err := rollbackForRedirect(ctx, scope, &capture, scope.ID()); err != nil {
		t.Fatalf("rollback with no captured set must skip, not fail: %v", err)
	}

	if got := readIgnoredCaseFile(t, bootstrapped); got != "module" {
		t.Errorf("bootstrapped node_modules content after the rollback = %q, want %q — a nil set is not \"everything is new\"", got, "module")
	}
	if _, err := os.Stat(leftover); err != nil {
		t.Errorf("the run's ignored leftover was removed or the stat failed (%v); with no listing the sweep must be skipped and the §9 residual stand", err)
	}
	logged := buf.String()
	if !strings.Contains(logged, "ignored-file cleanup skipped") {
		t.Errorf("the skipped ignored half must surface a note, got: %q", logged)
	}
	if !strings.Contains(logged, "no ignored listing was taken") {
		t.Errorf("the note must say why the ignored half was skipped, got: %q", logged)
	}
}

// TestRemoveIgnoredWorktreeSinceRefusesUnsafeSweeps pins the primitive's own
// two guards, which is the point of holding them there rather than in the
// caller: a nil captured set and a scope that owns no isolated worktree are
// both errors, and neither deletes anything.
func TestRemoveIgnoredWorktreeSinceRefusesUnsafeSweeps(t *testing.T) {
	wt, scope := newIgnoredRevertWorktree(t)
	ctx := context.Background()

	leftover := filepath.Join(wt, "build", "out.o")
	if err := os.MkdirAll(filepath.Dir(leftover), 0o755); err != nil {
		t.Fatalf("mkdir build: %v", err)
	}
	if err := os.WriteFile(leftover, []byte("object"), 0o644); err != nil {
		t.Fatalf("write build/out.o: %v", err)
	}

	t.Run("nil captured set", func(t *testing.T) {
		err := removeIgnoredWorktreeSince(ctx, scope, nil)
		if err == nil {
			t.Fatal("removeIgnoredWorktreeSince accepted a nil captured set; every ignored path would read as new")
		}
		if !strings.Contains(err.Error(), "no captured ignored set") {
			t.Errorf("nil-set refusal = %v, want it to name the missing captured set", err)
		}
		if _, serr := os.Stat(leftover); serr != nil {
			t.Errorf("the nil-set refusal deleted the ignored leftover: %v", serr)
		}
	})

	t.Run("scope owns no isolated worktree", func(t *testing.T) {
		repo := newRunnerTestGitRepo(t)
		sb := goatherdgit.NewLocalGitSandbox(repo, goatherdgit.WithCleanPolicy(goatherdgit.CleanPreserveUntracked))
		mgr, _, root := newStartGateFixture(t, "sess-ignored-sweep-guard", sb)
		_ = mgr
		if revertOwnsSandbox(root) {
			t.Fatal("the in-place sandbox must not read as an owned isolated sandbox")
		}
		if err := removeIgnoredWorktreeSince(ctx, root, map[string]bool{}); err == nil {
			t.Fatal("removeIgnoredWorktreeSince swept a scope that owns no isolated worktree")
		} else if !strings.Contains(err.Error(), "does not own an isolated worktree") {
			t.Errorf("ownership refusal = %v, want it to name the missing owned worktree", err)
		}
	})
}

// TestRevertCaptureWarnsWhenNoIgnoredListingIsPossible pins the third state of
// the ignored field: an isolated sandbox that names no host directory (an
// in-memory double, a container) can honour no listing, so the capture
// succeeds with a nil set — and says so, so the degradation is visible instead
// of reading as "nothing was ignored".
func TestRevertCaptureWarnsWhenNoIgnoredListingIsPossible(t *testing.T) {
	sb := sandboxfake.New()
	if err := sb.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create fake sandbox: %v", err)
	}
	_, _, root := newStartGateFixture(t, "sess-capture-unaddressed", sb)
	if !revertOwnsSandbox(root) {
		t.Fatal("the fake sandbox must report as isolated for this case")
	}
	if _, addressed := any(sb).(goatherdsandbox.Addressed); addressed {
		t.Fatal("the plain fake sandbox must not implement Addressed — this case is about no host worktree")
	}

	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	capture := preRunCapture{scope: root}
	if err := capture.capture(context.Background()); err != nil {
		t.Fatalf("capture: %v", err)
	}
	if !capture.ok {
		t.Error("no listing to take is not a capture failure — ok must stay true")
	}
	if capture.ignored != nil {
		t.Errorf("an un-addressed sandbox left an ignored set behind: %v", capture.ignored)
	}
	logged := buf.String()
	if !strings.Contains(logged, "no ignored-file listing was taken for this capture") {
		t.Errorf("the un-addressed degradation must be logged, got: %q", logged)
	}
}

// TestIgnoredListingHandlesOddFilenames pins the other half of the `-z` choice:
// byte-exact entries mean a filename holding a space, a quote or a newline is
// listed, captured and swept exactly, with no git quoting to decode. The
// captured-set comparison is the load-bearing part — a name captured by one
// listing must key equal in the rollback's, or a pre-existing ignored file is
// swept as if the run created it.
func TestIgnoredListingHandlesOddFilenames(t *testing.T) {
	wt, scope := newIgnoredRevertWorktree(t)
	ctx := context.Background()

	// The fixture ignores directories; per-file odd names need a pattern, so
	// ignore a suffix through the working-tree .gitignore. This test sweeps
	// directly rather than through an Apply, so nothing rewrites the file.
	gitignore := filepath.Join(wt, ".gitignore")
	data, err := os.ReadFile(gitignore)
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	if err := os.WriteFile(gitignore, append(data, []byte("*.log\n")...), 0o644); err != nil {
		t.Fatalf("extend .gitignore: %v", err)
	}

	odd := []string{"with space.log"}
	if runtime.GOOS != "windows" {
		// Windows forbids both a quote and a newline in a filename.
		odd = append(odd, `with"quote.log`, "with\nnewline.log")
	}

	preExisting := filepath.Join(wt, odd[0])
	if err := os.WriteFile(preExisting, []byte("kept"), 0o644); err != nil {
		t.Fatalf("write pre-existing odd name %q: %v", odd[0], err)
	}

	capture := preRunCapture{scope: scope}
	if err := capture.capture(ctx); err != nil {
		t.Fatalf("pre-run capture: %v", err)
	}
	if !capture.ignored[ignoredKey(odd[0])] {
		t.Fatalf("the capture must hold the pre-existing odd name %q, recorded %v", odd[0], capture.ignored)
	}

	created := make([]string, 0, len(odd))
	for _, name := range odd[1:] {
		path := filepath.Join(wt, name)
		if err := os.WriteFile(path, []byte("created"), 0o644); err != nil {
			t.Fatalf("write run-created odd name %q: %v", name, err)
		}
		created = append(created, path)
	}

	entries, err := listIgnoredPaths(ctx, wt)
	if err != nil {
		t.Fatalf("list ignored paths: %v", err)
	}
	if len(entries) != len(odd) {
		t.Fatalf("ignored listing = %q, want one entry per odd name (%d)", entries, len(odd))
	}

	if err := removeIgnoredWorktreeSince(ctx, scope, capture.ignored); err != nil {
		t.Fatalf("removeIgnoredWorktreeSince: %v", err)
	}
	if got := readIgnoredCaseFile(t, preExisting); got != "kept" {
		t.Errorf("pre-existing odd-named file after the sweep = %q, want %q — its capture key must compare equal", got, "kept")
	}
	for i, path := range created {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("run-created odd-named file %q survived the sweep (stat err = %v)", odd[i+1], err)
		}
	}
}

// TestRemoveIgnoredWorktreeSinceRefusesSymlinkedRoot pins step 1 of the sweep's
// root-identity pin (review r2, MEDIUM). The fd-relative guarantee only starts
// once a handle exists, so the addressed ROOT itself must be a real directory: a
// symlinked root makes the git listing, os.OpenRoot and EvalSymlinks agree on the
// tree the link names, and a sweep entry whose parent lives in that replaced tree
// would delete outside content. The refusal is fail-closed — the root is not
// resolved, and nothing is listed or removed.
func TestRemoveIgnoredWorktreeSinceRefusesSymlinkedRoot(t *testing.T) {
	ctx := context.Background()

	// The tree the link points at, holding ignored content a sweep would delete
	// if it ever reached it.
	realDir := filepath.Join(t.TempDir(), "real-wt")
	outsideArtifact := filepath.Join(realDir, "build", "out.o")
	if err := os.MkdirAll(filepath.Dir(outsideArtifact), 0o755); err != nil {
		t.Fatalf("mkdir real worktree build dir: %v", err)
	}
	if err := os.WriteFile(outsideArtifact, []byte("outside"), 0o644); err != nil {
		t.Fatalf("write outside ignored artifact: %v", err)
	}

	// The symlink is created explicitly: a sandbox address that IS a symlink,
	// which is the shape the gate has to refuse.
	link := filepath.Join(t.TempDir(), "wt-link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	sb := newAddressedFakeSandbox(t, link)
	_, _, scope := newStartGateFixture(t, "sess-revert-symlinked-root", sb)
	if dir, ok := ignoredWorkdir(scope); !ok || dir != link {
		t.Fatalf("ignoredWorkdir = (%q, %v), want the symlinked address %q", dir, ok, link)
	}

	err := removeIgnoredWorktreeSince(ctx, scope, map[string]bool{})
	if err == nil {
		t.Fatal("removeIgnoredWorktreeSince swept a SYMLINKED worktree root; the listing, the handle and EvalSymlinks would all agree on the tree the link names")
	}
	if !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlinked-root refusal = %v, want it to name the symlink as the reason", err)
	}
	if !strings.Contains(err.Error(), link) {
		t.Errorf("symlinked-root refusal = %v, want it to name the refused root %q", err, link)
	}
	// The refusal must come from the Lstat gate, not from a failed listing: a
	// listing error would mean the sweep had already run `git -C` on the root
	// identity it is supposed to reject.
	if strings.Contains(err.Error(), "list ignored paths") {
		t.Errorf("symlinked-root refusal = %v, want the root-identity gate to refuse BEFORE the listing", err)
	}
	if got := readIgnoredCaseFile(t, outsideArtifact); got != "outside" {
		t.Errorf("content behind the symlinked root after the refusal = %q, want %q — a refused sweep removes nothing", got, "outside")
	}
}

// TestRemoveIgnoredWorktreeSinceSweepsThroughCanonicalRoot pins the other side of
// the canonicalization: a root whose PARENT is a symlink is not a symlinked root
// (Lstat sees a real directory), so the sweep proceeds — and it must list,
// vet and remove through the canonical path, or the fd-relative removal would
// name a path the handle cannot express.
func TestRemoveIgnoredWorktreeSinceSweepsThroughCanonicalRoot(t *testing.T) {
	wt, _ := newIgnoredRevertWorktree(t)
	ctx := context.Background()

	linkParent := filepath.Join(filepath.Dir(wt), "parent-link")
	if err := os.Symlink(filepath.Dir(wt), linkParent); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	addressed := filepath.Join(linkParent, filepath.Base(wt))
	if info, err := os.Lstat(addressed); err != nil {
		t.Fatalf("lstat the symlinked-parent worktree: %v", err)
	} else if info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("%s reads as a symlink; this case is about a symlinked PARENT only", addressed)
	}

	sb := newAddressedFakeSandbox(t, addressed)
	_, _, scope := newStartGateFixture(t, "sess-revert-canonical-root", sb)

	leftover := filepath.Join(wt, "build", "out.o")
	if err := os.MkdirAll(filepath.Dir(leftover), 0o755); err != nil {
		t.Fatalf("mkdir build: %v", err)
	}
	if err := os.WriteFile(leftover, []byte("object"), 0o644); err != nil {
		t.Fatalf("write build/out.o: %v", err)
	}

	if err := removeIgnoredWorktreeSince(ctx, scope, map[string]bool{}); err != nil {
		t.Fatalf("removeIgnoredWorktreeSince through a symlinked parent: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wt, "build")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the ignored build/ survived the sweep through a canonical root (stat err = %v)", err)
	}
}

// TestVerifyWorktreeRootIdentityRefusesSwappedRoot pins step 5 of the sweep's
// root-identity pin (review r2, MEDIUM) on the GATE itself. The window it covers
// is the path-based `git ls-files` listing: the handle is opened first, the
// listing runs through the canonical path, and if that path stops naming the
// directory the handle owns, the listing may describe a different tree and the
// whole sweep must be refused before a removal acts on it. A true concurrent swap
// cannot be pinned deterministically; the swaps below are performed between the
// open and the verification, which is exactly the state the gate has to reject.
func TestVerifyWorktreeRootIdentityRefusesSwappedRoot(t *testing.T) {
	t.Run("same directory", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "wt")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatalf("open root: %v", err)
		}
		defer func() { _ = root.Close() }()
		if verr := verifyWorktreeRootIdentity(root, dir); verr != nil {
			t.Errorf("the gate refused the directory the handle was opened on: %v", verr)
		}
	})

	t.Run("path names a different directory", func(t *testing.T) {
		base := t.TempDir()
		owned := filepath.Join(base, "owned")
		other := filepath.Join(base, "other")
		for _, d := range []string{owned, other} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", d, err)
			}
		}
		root, err := os.OpenRoot(owned)
		if err != nil {
			t.Fatalf("open root: %v", err)
		}
		defer func() { _ = root.Close() }()
		verr := verifyWorktreeRootIdentity(root, other)
		if verr == nil {
			t.Fatal("the gate accepted a path naming a DIFFERENT directory than the opened handle")
		}
		if !strings.Contains(verr.Error(), "no longer names the directory") {
			t.Errorf("identity refusal = %v, want it to name the swapped path", verr)
		}
	})

	t.Run("path replaced by a different directory after the open", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows locks an open directory against rename, so the replaced-after-open state cannot be created while the handle is open; the gate is still pinned on Windows by the different-directory and vanished-path cases")
		}
		base := t.TempDir()
		owned := filepath.Join(base, "wt")
		outsider := filepath.Join(base, "outside")
		for _, d := range []string{owned, outsider} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", d, err)
			}
		}
		root, err := os.OpenRoot(owned)
		if err != nil {
			t.Fatalf("open root: %v", err)
		}
		defer func() { _ = root.Close() }()
		// The swap the gate exists for: the opened directory moves aside and a
		// different tree takes the same path while the listing would be running.
		if err := os.Rename(owned, filepath.Join(base, "wt-moved")); err != nil {
			t.Fatalf("move the opened directory aside: %v", err)
		}
		if err := os.Rename(outsider, owned); err != nil {
			t.Fatalf("put a different directory at the path: %v", err)
		}
		if verr := verifyWorktreeRootIdentity(root, owned); verr == nil {
			t.Fatal("the gate accepted a path whose directory was REPLACED after the handle was opened — the listing may describe the new tree")
		}
	})

	t.Run("path swapped for a symlink to the same directory", func(t *testing.T) {
		base := t.TempDir()
		dir := filepath.Join(base, "wt")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatalf("open root: %v", err)
		}
		defer func() { _ = root.Close() }()
		link := filepath.Join(base, "wt-link")
		if err := os.Symlink(dir, link); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		// Lstat, not Stat: the canonical path is never a symlink, so a symlink
		// standing at that path means the path was re-pointed after the open —
		// refuse it even though it resolves to the same tree today.
		if verr := verifyWorktreeRootIdentity(root, link); verr == nil {
			t.Error("the gate followed a symlink at the canonical path instead of refusing the re-pointed path")
		}
	})

	t.Run("path no longer exists", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "wt")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatalf("open root: %v", err)
		}
		defer func() { _ = root.Close() }()
		if verr := verifyWorktreeRootIdentity(root, filepath.Join(filepath.Dir(dir), "gone")); verr == nil {
			t.Error("the gate passed a path that no longer exists; a vanished path cannot vouch for the listing")
		}
	})
}
