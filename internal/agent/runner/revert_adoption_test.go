package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/sandboxfake"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/supervisionapi"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// revertAdoptionProvider wedges its first model call — the run a revert
// cancels — AFTER writing an artifact into the dispatch's workspace
// (standing in for the cancelled run's debris on disk), and answers the
// call that carries the deposited guidance with a canned report after
// probing whether the artifact survived: the file state the successor
// loop observes IS the rollback assertion (yaah-1050.1.3).
type revertAdoptionProvider struct {
	runs     *supervision.Registry
	sandbox  *sandboxfake.Sandbox // nil for the isolated (no-substrate) fixture
	started  chan struct{}        // buffered 1: signals the wedged call began
	guidance string

	// wroteRun1 records that run 1 mutated the workspace before it was
	// cancelled; fileStateAtRun2 records what the successor observed
	// ("gone", "present", "no-substrate", or "error: …"). Both are
	// written by the dispatch goroutine and read after it returns.
	wroteRun1       bool
	fileStateAtRun2 string
	genAt2          atomic.Uint64
}

func (p *revertAdoptionProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	for _, m := range req.Messages {
		if m.Role == "user" && strings.Contains(m.Content, p.guidance) {
			if ids := p.runs.ScopeIDs(); len(ids) == 1 {
				if gen, ok := p.runs.Generation(ids[0]); ok {
					p.genAt2.Store(gen)
				}
			}
			p.probeRun2(ctx)
			return &types.ChatResponse{
				Choices: []types.Choice{{
					Message:      types.Message{Role: "assistant", Content: "fresh-report"},
					FinishReason: "stop",
				}},
				Usage: types.Usage{TotalTokens: 5},
			}, nil
		}
	}
	// Run 1: leave workspace debris, then wedge until the handoff's
	// cancel arrives.
	if p.sandbox != nil {
		if err := p.sandbox.WriteFile(ctx, "/run1-artifact.txt", []byte("debris from run 1"), 0o644); err != nil {
			return nil, err
		}
		p.wroteRun1 = true
	}
	select {
	case p.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// probeRun2 records the workspace state the successor loop started on.
func (p *revertAdoptionProvider) probeRun2(ctx context.Context) {
	if p.sandbox == nil {
		p.fileStateAtRun2 = "no-substrate"
		return
	}
	switch _, err := p.sandbox.ReadFile(ctx, "/run1-artifact.txt"); {
	case err == nil:
		p.fileStateAtRun2 = "present"
	case errors.Is(err, fs.ErrNotExist):
		p.fileStateAtRun2 = "gone"
	default:
		p.fileStateAtRun2 = "error: " + err.Error()
	}
}

// revertHandoff builds the dispatch runner over the given root, starts
// it, waits for the first run to register and wedge, performs the
// supervisor's claim → deposit(guidance, revert) → cancel, and returns
// the dispatch outcome. It is the shared skeleton of the revert tests,
// so each test only asserts what makes its case distinct.
func revertHandoff(t *testing.T, mgr *goatherd.ScopeManager, store *kerneltrace.SQLiteTraceStore, rootID string, runs *supervision.Registry, provider *revertAdoptionProvider, revert bool) (string, error) {
	t.Helper()
	opts := taskRunnerOpts{
		roles:        testRoles(),
		provider:     provider,
		systemPrompt: "BASE",
		modelName:    "test-model",
		subCfg:       config.SubAgentConfig{},
		defaults:     config.Defaults{},
		rootScopeID:  rootID,
		runs:         runs,
		scopeManager: mgr,
		traceStore:   store,
	}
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

	// Wait for the dispatch to register its scope under the root.
	var scopeID string
	deadline := time.After(5 * time.Second)
	for {
		ids := runs.ScopeIDs()
		if len(ids) > 0 {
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

	// Wait until run 1 has written its artifact and is wedged, so the
	// pre-run snapshot provably predates the debris.
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the first model call never started")
	}

	// The supervisor's handoff path: claim publishes the complete
	// payload (including the revert mark) atomically, then cancel.
	gen1, ok := runs.Generation(scopeID)
	if !ok {
		t.Fatal("the live registration must report its generation")
	}
	if _, err := runs.Redirect(scopeID, gen1, supervisionapi.RedirectRequest{Guidance: provider.guidance, Revert: revert}); err != nil {
		t.Fatalf("Redirect: %v", err)
	}
	// The revert's generation-checked stop runs through Handoff —
	// plain cancellation, never the halt mark (finding #4).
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

// newRevertFixture returns an in-memory store, a scope manager, and a
// root scope carrying a created in-memory sandbox — the rollback
// substrate a shared-lane sub-agent scope inherits through the fork.
func newRevertFixture(t *testing.T, session string, isolated bool) (*goatherd.ScopeManager, *kerneltrace.SQLiteTraceStore, *goatherd.Scope, *sandboxfake.Sandbox) {
	t.Helper()
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	if isolated {
		root, err := CreateRootScope(mgr, session, "", true) // pure-causal root
		if err != nil {
			t.Fatalf("CreateRootScope: %v", err)
		}
		return mgr, store, root, nil
	}
	sb := sandboxfake.New()
	if err := sb.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create fake sandbox: %v", err)
	}
	root, err := mgr.Create(session, sb)
	if err != nil {
		t.Fatalf("create root scope with sandbox: %v", err)
	}
	return mgr, store, root, sb
}

// sharedFakeSandbox is the fake's storage with the SHARED capability
// report: capture and apply work, but the sandbox declares itself NOT
// isolated — the shape of the session sandbox a shared-lane dispatch
// inherits (a plain fork of a sandboxed root, or a container session's
// root): capture-capable, yet owned by the session rather than this
// dispatch, so a revert must not roll it back and the snapshot must not
// read the dispatch reversible.
type sharedFakeSandbox struct {
	*sandboxfake.Sandbox
}

func (s *sharedFakeSandbox) Capabilities() goatherdsandbox.SandboxCapabilities {
	caps := s.Sandbox.Capabilities()
	caps.Isolated = false
	return caps
}

// newSharedSandboxFixture is newRevertFixture's shared-lane variant: a root
// scope carrying a capture-capable sandbox that reports NOT isolated, so a
// plain fork inherits a shared workspace.
func newSharedSandboxFixture(t *testing.T, session string) (*goatherd.ScopeManager, *kerneltrace.SQLiteTraceStore, *goatherd.Scope, *sharedFakeSandbox) {
	t.Helper()
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	sb := &sharedFakeSandbox{Sandbox: sandboxfake.New()}
	if err := sb.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create fake sandbox: %v", err)
	}
	root, err := mgr.Create(session, sb)
	if err != nil {
		t.Fatalf("create root scope with shared sandbox: %v", err)
	}
	return mgr, store, root, sb
}

// TestTaskRunner_LiveRevertRollsWorkspaceBackBeforeFreshLoop pins
// yaah-1050.1.3 (a)+(b): run 1 writes an artifact, a revert claims the
// handoff, and the adoption loop applies the pre-run snapshot BEFORE
// the fresh loop — the successor observes no artifact — while the
// envelope carries the FRESH run's report.
func TestTaskRunner_LiveRevertRollsWorkspaceBackBeforeFreshLoop(t *testing.T) {
	initTestRoles(t)

	mgr, store, root, sb := newRevertFixture(t, "sess-live-revert", false)
	runs := supervision.NewRegistry()
	const guidance = "plan B: start over from the clean state"
	provider := &revertAdoptionProvider{
		runs:     runs,
		sandbox:  sb,
		started:  make(chan struct{}, 1),
		guidance: guidance,
	}

	result, err := revertHandoff(t, mgr, store, root.ID(), runs, provider, true)
	if err != nil {
		t.Fatalf("reverted dispatch: %v (result %q)", err, result)
	}

	// (b) The fresh loop ran after the rollback and its result is the
	// one the envelope carries.
	if result != "fresh-report" {
		t.Errorf("dispatch result = %q, want the fresh run's report %q", result, "fresh-report")
	}
	if gen := provider.genAt2.Load(); gen == 0 {
		t.Error("the successor loop never registered a fresh generation on the scope")
	}

	// (a) Run 1 really wrote the artifact, and it is gone before the
	// fresh run 2 observed it — the rollback landed between the two.
	if !provider.wroteRun1 {
		t.Fatal("run 1 must write its artifact before being cancelled")
	}
	if provider.fileStateAtRun2 != "gone" {
		t.Errorf("workspace state at the fresh run = %q, want %q — revert must roll back to the pre-run snapshot first", provider.fileStateAtRun2, "gone")
	}
}

// TestTaskRunner_RedirectWithoutRevertLeavesWorkspaceIntact pins the
// Revert=false half of the contract: the identical handoff with the
// flag unset is a plain redirect — the successor adopts the same scope
// and conversation replacement, but the workspace the cancelled run
// left on disk is NOT rolled back.
func TestTaskRunner_RedirectWithoutRevertLeavesWorkspaceIntact(t *testing.T) {
	initTestRoles(t)

	mgr, store, root, sb := newRevertFixture(t, "sess-plain-redir", false)
	runs := supervision.NewRegistry()
	const guidance = "plan B: switch strategy"
	provider := &revertAdoptionProvider{
		runs:     runs,
		sandbox:  sb,
		started:  make(chan struct{}, 1),
		guidance: guidance,
	}

	result, err := revertHandoff(t, mgr, store, root.ID(), runs, provider, false)
	if err != nil {
		t.Fatalf("redirected dispatch: %v (result %q)", err, result)
	}
	if result != "fresh-report" {
		t.Errorf("dispatch result = %q, want the fresh run's report %q", result, "fresh-report")
	}
	if !provider.wroteRun1 {
		t.Fatal("run 1 must write its artifact before being cancelled")
	}
	if provider.fileStateAtRun2 != "present" {
		t.Errorf("workspace state at the fresh run = %q, want %q — Revert=false must leave the workspace as the cancelled run left it", provider.fileStateAtRun2, "present")
	}
}

// TestTaskRunner_LiveRevertOnIsolatedScopeSkipsRollbackWithNote pins
// the nil-sandbox half of yaah-1050.1.3: an isolated session's
// sub-agent scope is pure-causal (no per-sub-agent rollback
// substrate), so a revert skips the rollback — with a clear note — and
// the fresh loop still runs to a normal result. The revert must never
// fail the run it hands off.
func TestTaskRunner_LiveRevertOnIsolatedScopeSkipsRollbackWithNote(t *testing.T) {
	initTestRoles(t)

	// Capture the default logger so the skipped-rollback note is
	// observable, not just emitted (mirrors the fork-degrade test).
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	mgr, store, root, sb := newRevertFixture(t, "sess-iso-revert", true)
	if sb != nil {
		t.Fatal("the isolated fixture must have no sandbox — that is the point")
	}
	runs := supervision.NewRegistry()
	const guidance = "plan B: start over"
	provider := &revertAdoptionProvider{
		runs:     runs,
		sandbox:  nil, // isolated scope: nothing to capture or apply
		started:  make(chan struct{}, 1),
		guidance: guidance,
	}

	result, err := revertHandoff(t, mgr, store, root.ID(), runs, provider, true)
	if err != nil {
		t.Fatalf("reverted dispatch on an isolated scope must not fail: %v (result %q)", err, result)
	}
	if result != "fresh-report" {
		t.Errorf("dispatch result = %q, want the fresh run's report %q", result, "fresh-report")
	}
	if provider.fileStateAtRun2 != "no-substrate" {
		t.Errorf("probe = %q, want %q (the fixture runs with no sandbox)", provider.fileStateAtRun2, "no-substrate")
	}
	logged := buf.String()
	if !strings.Contains(logged, "live revert: workspace rollback skipped") {
		t.Errorf("the skipped rollback must surface a clear note, got: %q", logged)
	}
	if !strings.Contains(logged, "no per-sub-agent rollback substrate") {
		t.Errorf("the note must say why the rollback was skipped, got: %q", logged)
	}
}

// TestTaskRunner_LiveRevertFailedApplyEndsWithoutSuccessor pins the
// failed-rollback branch (yaah-v7ce, the yaah-tgz5 residue — previously a
// revert of the branch left the suite green): a revert whose workspace
// Apply FAILS ends the dispatch with the explicit partially-reset error
// and no successor loop — a successor must not start "as if" rolled back
// against a workspace that may be half-reset.
func TestTaskRunner_LiveRevertFailedApplyEndsWithoutSuccessor(t *testing.T) {
	initTestRoles(t)

	mgr, store, root, sb := newRevertFixture(t, "sess-revert-fail", false)
	applyErr := errors.New("disk fell off the bus: apply aborted mid-reset")
	sb.ApplyHook = func(kerneltrace.WorkspaceState) error { return applyErr }

	runs := supervision.NewRegistry()
	const guidance = "plan B: start over from the clean state"
	provider := &revertAdoptionProvider{
		runs:     runs,
		sandbox:  sb,
		started:  make(chan struct{}, 1),
		guidance: guidance,
	}

	result, err := revertHandoff(t, mgr, store, root.ID(), runs, provider, true)
	if err == nil {
		t.Fatalf("a failed revert rollback must fail the dispatch, got result %q", result)
	}
	if !strings.Contains(err.Error(), "live revert failed") {
		t.Errorf("dispatch error = %v, want the live-revert-failed report", err)
	}
	if !strings.Contains(err.Error(), "partially reset") {
		t.Errorf("dispatch error = %v, want the inspect-before-retry warning", err)
	}
	if !errors.Is(err, applyErr) {
		t.Errorf("dispatch error = %v, want the Apply failure wrapped", err)
	}

	// No successor loop may start: the fresh generation never registered
	// its answer and the workspace probe never ran.
	if gen := provider.genAt2.Load(); gen != 0 {
		t.Errorf("a successor loop started at generation %d — a failed rollback must end the sequence", gen)
	}
	if provider.fileStateAtRun2 != "" {
		t.Errorf("the successor probed the workspace (%q) — no successor may run after a failed rollback", provider.fileStateAtRun2)
	}
	if result != "" {
		t.Errorf("dispatch result = %q, want empty — the cancelled run's report must not leak out", result)
	}

	// The teardown ran: the scope is gone from the registry, so a later
	// supervisor action on it reports no run instead of finding a corpse.
	if ids := runs.ScopeIDs(); len(ids) != 0 {
		t.Errorf("ScopeIDs after the failed revert = %v, want the dispatch unregistered", ids)
	}
}

// TestTaskRunner_RedirectClaimDuringRevertRollbackIsRefused pins the
// rollback's claim-safety ordering (PR #516 review finding): the successor
// generation registers only AFTER the workspace rollback succeeded, so
// during the rollback the only claimable generation is the adopted one —
// a second redirect there is refused with ErrAlreadyClaimed, never
// accepted as starting a successor and then silently dropped when the
// failed rollback ends the sequence.
func TestTaskRunner_RedirectClaimDuringRevertRollbackIsRefused(t *testing.T) {
	initTestRoles(t)

	mgr, store, root, sb := newRevertFixture(t, "sess-revert-claim-window", false)
	runs := supervision.NewRegistry()
	applyErr := errors.New("rollback substrate exploded mid-reset")
	claimDuringRollback := make(chan error, 1)
	sb.ApplyHook = func(kerneltrace.WorkspaceState) error {
		// Runs on the dispatch goroutine while the rollback is in
		// progress: no successor generation may be registered yet, and
		// a claim against the adopted generation must be refused.
		ids := runs.ScopeIDs()
		if len(ids) != 1 {
			claimDuringRollback <- fmt.Errorf("ScopeIDs during the rollback = %v, want the one scope", ids)
			return applyErr
		}
		gen, ok := runs.Generation(ids[0])
		if !ok {
			claimDuringRollback <- fmt.Errorf("the scope's registration vanished during the rollback")
			return applyErr
		}
		if _, err := runs.Redirect(ids[0], gen, supervisionapi.RedirectRequest{Guidance: "plan C"}); !errors.Is(err, supervision.ErrAlreadyClaimed) {
			claimDuringRollback <- fmt.Errorf("a second claim during the rollback (gen %d) = %v, want ErrAlreadyClaimed — a claimable successor here would be silently dropped when the rollback fails", gen, err)
			return applyErr
		}
		claimDuringRollback <- nil
		return applyErr
	}

	const guidance = "plan B: start over from the clean state"
	provider := &revertAdoptionProvider{
		runs:     runs,
		sandbox:  sb,
		started:  make(chan struct{}, 1),
		guidance: guidance,
	}

	result, err := revertHandoff(t, mgr, store, root.ID(), runs, provider, true)
	select {
	case cerr := <-claimDuringRollback:
		if cerr != nil {
			t.Fatal(cerr)
		}
	default:
		t.Fatal("the rollback's claim probe never ran — the ApplyHook was not invoked")
	}
	if err == nil {
		t.Fatalf("the failed rollback must end the dispatch, got result %q", result)
	}
	if !strings.Contains(err.Error(), "live revert failed") {
		t.Errorf("dispatch error = %v, want the live-revert-failed report", err)
	}
	if gen := provider.genAt2.Load(); gen != 0 {
		t.Errorf("a successor loop started at generation %d — a failed rollback must end the sequence", gen)
	}
	if ids := runs.ScopeIDs(); len(ids) != 0 {
		t.Errorf("ScopeIDs after the failed revert = %v, want the dispatch unregistered", ids)
	}
}

// ctxAwareSandbox makes the fake's Apply honor cancellation, like a real
// backend (a container rollback or worktree reset aborts on a cancelled
// context). The bare fake ignores its ctx argument, so a stale rollback
// context would go unnoticed against it.
type ctxAwareSandbox struct {
	*sandboxfake.Sandbox
}

func (s *ctxAwareSandbox) Apply(ctx context.Context, ws kerneltrace.WorkspaceState) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.Sandbox.Apply(ctx, ws)
}

// doubleRevertProvider drives a two-handoff sequence: run 1 writes an
// artifact and wedges, a revert hands off to run 2, run 2 writes a second
// artifact and wedges, a second revert hands off to run 3, which reports
// what the workspace looks like after the second rollback.
type doubleRevertProvider struct {
	runs      *supervision.Registry
	sandbox   *sandboxfake.Sandbox
	guidance1 string
	guidance2 string
	wedged    chan struct{} // buffered 2: signals each wedged run

	wroteRun1  bool
	wroteRun2  bool
	genAt3     atomic.Uint64
	art1AtRun3 string
	art2AtRun3 string
}

func (p *doubleRevertProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	report := func(text string) (*types.ChatResponse, error) {
		return &types.ChatResponse{
			Choices: []types.Choice{{Message: types.Message{Role: "assistant", Content: text}, FinishReason: "stop"}},
			Usage:   types.Usage{TotalTokens: 5},
		}, nil
	}
	for _, m := range req.Messages {
		if m.Role != "user" {
			continue
		}
		switch {
		case strings.Contains(m.Content, p.guidance2):
			// Run 3: the second rollback is what it starts on. Record the
			// generation it runs under and probe both artifacts.
			if ids := p.runs.ScopeIDs(); len(ids) == 1 {
				if gen, ok := p.runs.Generation(ids[0]); ok {
					p.genAt3.Store(gen)
				}
			}
			p.art1AtRun3 = probeFile(ctx, p.sandbox, "/run1-artifact.txt")
			p.art2AtRun3 = probeFile(ctx, p.sandbox, "/run2-artifact.txt")
			return report("third-report")
		case strings.Contains(m.Content, p.guidance1):
			// Run 2: leave second-generation debris, then wedge for the
			// second handoff.
			if err := p.sandbox.WriteFile(ctx, "/run2-artifact.txt", []byte("debris from run 2"), 0o644); err != nil {
				return nil, err
			}
			p.wroteRun2 = true
			p.wedged <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		}
	}
	// Run 1: leave workspace debris, then wedge until the first handoff.
	if err := p.sandbox.WriteFile(ctx, "/run1-artifact.txt", []byte("debris from run 1"), 0o644); err != nil {
		return nil, err
	}
	p.wroteRun1 = true
	p.wedged <- struct{}{}
	<-ctx.Done()
	return nil, ctx.Err()
}

func probeFile(ctx context.Context, sb *sandboxfake.Sandbox, path string) string {
	_, err := sb.ReadFile(ctx, path)
	switch {
	case err == nil:
		return "present"
	case errors.Is(err, fs.ErrNotExist):
		return "gone"
	default:
		return "error: " + err.Error()
	}
}

// TestTaskRunner_SecondRevertRollsBackOnALiveContext pins the sequence's
// context lifetime across chained handoffs (PR #516 review finding,
// rejected with this test as evidence): baseCtx is assigned once before
// the first registration and never reassigned, so a revert claimed
// against a SUCCESSOR generation — after the first handoff cancelled the
// predecessor's run context — still rolls back under a live context. The
// ctxAwareSandbox makes the rollback honor cancellation, so a stale
// baseCtx would surface as a context.Canceled Apply failure and the
// dispatch would end without run 3. The test also pins the chained
// rollback itself: both generations' debris is gone when run 3 starts.
func TestTaskRunner_SecondRevertRollsBackOnALiveContext(t *testing.T) {
	initTestRoles(t)

	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	sb := &ctxAwareSandbox{Sandbox: sandboxfake.New()}
	if err := sb.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create fake sandbox: %v", err)
	}
	root, err := mgr.Create("sess-double-revert", sb)
	if err != nil {
		t.Fatalf("create root scope: %v", err)
	}
	runs := supervision.NewRegistry()

	const guidance1 = "plan B: start over from the clean state"
	const guidance2 = "plan C: start over from the post-first-rollback state"
	provider := &doubleRevertProvider{
		runs:      runs,
		sandbox:   sb.Sandbox,
		guidance1: guidance1,
		guidance2: guidance2,
		wedged:    make(chan struct{}, 2),
	}

	opts := taskRunnerOpts{
		roles:        testRoles(),
		provider:     provider,
		systemPrompt: "BASE",
		modelName:    "test-model",
		subCfg:       config.SubAgentConfig{},
		defaults:     config.Defaults{},
		rootScopeID:  root.ID(),
		runs:         runs,
		scopeManager: mgr,
		traceStore:   store,
	}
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

	// Wait for the dispatch to register, then for run 1's wedge.
	waitRegistered := func() string {
		deadline := time.After(5 * time.Second)
		for {
			if ids := runs.ScopeIDs(); len(ids) > 0 {
				return ids[0]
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
	}
	scopeID := waitRegistered()
	select {
	case <-provider.wedged:
	case <-time.After(5 * time.Second):
		t.Fatal("run 1 never wedged")
	}

	handoff := func(gen uint64, guidance string) {
		t.Helper()
		if _, err := runs.Redirect(scopeID, gen, supervisionapi.RedirectRequest{Guidance: guidance, Revert: true}); err != nil {
			t.Fatalf("Redirect(gen %d): %v", gen, err)
		}
		if _, err := runs.CancelGeneration(scopeID, gen); err != nil {
			t.Fatalf("CancelGeneration(gen %d): %v", gen, err)
		}
	}

	// Handoff 1: revert to the pre-run snapshot, successor runs under a
	// fresh generation.
	gen1, ok := runs.Generation(scopeID)
	if !ok {
		t.Fatal("the live registration must report its generation")
	}
	handoff(gen1, guidance1)

	// Run 2 wedges after writing its artifact (so the first rollback
	// provably landed before its debris).
	select {
	case <-provider.wedged:
	case <-time.After(5 * time.Second):
		t.Fatal("run 2 never wedged after the first handoff")
	}
	gen2, ok := runs.Generation(scopeID)
	if !ok || gen2 == gen1 {
		t.Fatalf("Generation after the first handoff = %d/%v, want the successor's fresh incarnation", gen2, ok)
	}

	// Handoff 2: a revert claimed against the SUCCESSOR generation. This
	// is the case the review feared: the predecessor's context is
	// cancelled, so the rollback context must come from something still
	// live.
	handoff(gen2, guidance2)

	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("second reverted dispatch: %v (result %q)", res.err, res.result)
		}
		if res.result != "third-report" {
			t.Errorf("dispatch result = %q, want the third run's report %q", res.result, "third-report")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the twice-redirected dispatch never returned")
	}

	if gen := provider.genAt3.Load(); gen == 0 {
		t.Error("run 3 never registered — the second rollback must hand off to a successor")
	}
	if !provider.wroteRun1 || !provider.wroteRun2 {
		t.Fatalf("artifact writes: run1=%v run2=%v, want both before their respective handoffs", provider.wroteRun1, provider.wroteRun2)
	}
	// The second rollback restored run 2's pre-run snapshot — the
	// post-first-rollback workspace — so BOTH generations' debris is gone.
	if provider.art1AtRun3 != "gone" || provider.art2AtRun3 != "gone" {
		t.Errorf("artifacts at run 3 = (%q, %q), want (gone, gone) — the chained rollback must remove both generations' debris", provider.art1AtRun3, provider.art2AtRun3)
	}
}

// haltAfterApplySandbox applies the REAL snapshot and then lands a
// supervisor halt in the same instant: the halt flag flips after the
// adoption loop's pre-registration halt check read it as false, so only
// the post-registration branch can catch it. (The sandboxfake ApplyHook
// replaces the swap wholesale, so a wrapper is the seam that applies AND
// halts.)
type haltAfterApplySandbox struct {
	*sandboxfake.Sandbox
	halt func() error
}

func (s *haltAfterApplySandbox) Apply(ctx context.Context, ws kerneltrace.WorkspaceState) error {
	if err := s.Sandbox.Apply(ctx, ws); err != nil {
		return err
	}
	return s.halt()
}

// TestTaskRunner_HaltDuringRevertRollbackWinsAtRegistration pins the
// halt-after-registration branch (PR #523 review finding): a supervisor
// halt landing right AFTER the revert rollback completes — after the
// pre-registration halt check has passed, so only the post-registration
// branch can catch it — must end the sequence at the freshly registered
// successor: the generation is closed at the break before the stop
// capture, the deliberate "halted by supervisor" stop is reported, no
// successor loop runs, and the completed rollback's effect is what
// remains on disk. The closed generation's refusal (Redirect → ErrNoRun
// while the registration is live) is pinned at the registry level by
// TestRegistry_CloseGenerationRefusesRedirect.
func TestTaskRunner_HaltDuringRevertRollbackWinsAtRegistration(t *testing.T) {
	initTestRoles(t)

	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	runs := supervision.NewRegistry()

	// haltAfterApplySandbox performs the REAL rollback and lands the
	// supervisor halt in the same instant: the halt flag flips after the
	// pre-registration halt check read it as false, so only the branch
	// after registerBridge can win (ApplyHook replaces the swap
	// wholesale, so the wrapper is the seam that applies AND halts).
	haltAfterApply := func() error {
		ids := runs.ScopeIDs()
		if len(ids) != 1 {
			return fmt.Errorf("scope registry = %v after the rollback", ids)
		}
		if _, err := runs.Cancel(ids[0]); err != nil {
			return fmt.Errorf("halt after the rollback: %w", err)
		}
		return nil
	}
	inner := sandboxfake.New()
	haltingSandbox := &haltAfterApplySandbox{Sandbox: inner, halt: haltAfterApply}
	if err := haltingSandbox.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create fake sandbox: %v", err)
	}
	root, err := mgr.Create("sess-revert-halt-window", haltingSandbox)
	if err != nil {
		t.Fatalf("create root scope: %v", err)
	}

	const guidance = "plan B: start over from the clean state"
	provider := &revertAdoptionProvider{
		runs:     runs,
		sandbox:  inner,
		started:  make(chan struct{}, 1),
		guidance: guidance,
	}

	opts := taskRunnerOpts{
		roles:        testRoles(),
		provider:     provider,
		systemPrompt: "BASE",
		modelName:    "test-model",
		subCfg:       config.SubAgentConfig{},
		defaults:     config.Defaults{},
		rootScopeID:  root.ID(),
		runs:         runs,
		scopeManager: mgr,
		traceStore:   store,
	}
	runner := makeTaskRunner(opts, 0)

	ctx := context.Background()

	type runResult struct {
		result string
		stop   jobs.SubAgentStop
		err    error
	}
	done := make(chan runResult, 1)
	go func() {
		result, rerr := runner(ctx, jobs.SubAgentRun{}, "original task", tools.SubAgentParams{Role: "developer"})
		done <- runResult{result.Text, result.Stop, rerr}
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
	case <-provider.started:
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

	var haltedBySupervisor bool
	select {
	case res := <-done:
		if res.err == nil || !strings.Contains(res.err.Error(), "halted by supervisor") {
			t.Fatalf("dispatch error = %v (result %q), want the deliberate supervisor halt", res.err, res.result)
		}
		if res.result != "" {
			t.Errorf("dispatch result = %q, want empty — the cancelled run's report must not surface as completion", res.result)
		}
		haltedBySupervisor = res.stop.HaltedBySupervisor
	case <-time.After(10 * time.Second):
		t.Fatal("the halted dispatch never returned")
	}

	// The halt won at the post-registration branch: no successor loop
	// ever ran (the provider's guidance branch is the only thing that
	// could have set these).
	if gen := provider.genAt2.Load(); gen != 0 {
		t.Errorf("a successor loop started at generation %d — the halt must win before it runs", gen)
	}
	if provider.fileStateAtRun2 != "" {
		t.Errorf("the successor probed the workspace (%q) — no successor may run", provider.fileStateAtRun2)
	}
	// The stop fact reports the halt, re-captured by lateHalt.
	if !haltedBySupervisor {
		t.Error("stop fact HaltedBySupervisor = false, want the re-captured deliberate halt")
	}
	// The rollback completed before the halt won: the workspace keeps
	// the rolled-back state, proving the ordered path rollback →
	// registerBridge → halt branch.
	if got := probeFile(ctx, inner, "/run1-artifact.txt"); got != "gone" {
		t.Errorf("artifact after the halted sequence = %q, want gone — the rollback must complete before the halt wins", got)
	}
	// The sequence is torn down: nothing lingers in the registry.
	if runs.Has(scopeID) {
		t.Error("the registration must be gone after the halted sequence ends")
	}
}
