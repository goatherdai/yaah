package tools

// supervise_test.go covers yaah-fy28's acceptance at the tool boundary: the
// binding (descendants only, the root never a target, one batch per calling
// loop), the TickResult -> reply mapping for both wait modes, the arbiter
// lifetime the tool owns (arm on bind, release on Done, re-arm on reuse), the
// busy path, and a tool-level end-to-end against the REAL registry, the REAL
// scope tree and the REAL Batch (a runner-level dispatch would additionally
// need the parallel bead's runner/delegate changes, so the fake run bridges
// here stand in for workers: their steering channels and handoff callbacks are
// what an intervention actually reaches).

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"

	"github.com/goatherdai/yaah/internal/agent/supervision"
	"github.com/goatherdai/yaah/internal/supervisionapi"
)

type superviseFixture struct {
	t     *testing.T
	store *kerneltrace.SQLiteTraceStore
	mgr   *goatherd.ScopeManager
	runs  *supervision.Registry
	wait  func(ctx context.Context, d time.Duration) error
}

func newSuperviseFixture(t *testing.T) *superviseFixture {
	t.Helper()
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	return &superviseFixture{
		t:     t,
		store: store,
		mgr:   goatherd.NewScopeManager(store),
		runs:  supervision.NewRegistry(),
		// An instant tick: the batch's wait is the only sleep, and injected it
		// makes every test here deterministic.
		wait: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	}
}

func (f *superviseFixture) root(owner string) string {
	f.t.Helper()
	scope, err := f.mgr.Create(owner, nil)
	if err != nil {
		f.t.Fatalf("create scope %s: %v", owner, err)
	}
	return scope.ID()
}

func (f *superviseFixture) fork(parent, owner string) string {
	f.t.Helper()
	scope, err := f.mgr.Fork(parent, owner, nil)
	if err != nil {
		f.t.Fatalf("fork %s under %s: %v", owner, parent, err)
	}
	return scope.ID()
}

// arbiterHooks counts the binding's arm/release calls: the tool owns when the
// rules engine is routed into the batch and when it goes back to direct
// delivery, and these numbers are the only way to see it from outside.
type arbiterHooks struct {
	arms     int
	releases int
}

// tool builds the tool the composition root builds: the same snapshot source
// chain, the same descendant filter, the same batch config (no-op wait, the
// documented one-tick cooldown, production's superviseBatchConfig selector).
func (f *superviseFixture) tool(caller string) *SuperviseTool {
	return f.toolWithHooks(caller, nil)
}

func (f *superviseFixture) toolWithHooks(caller string, hooks *arbiterHooks) *SuperviseTool {
	src := &supervision.Snapshotter{Runs: f.runs, Store: f.store}
	return &SuperviseTool{
		CallerScopeID: caller,
		NewBatch: func(callerScopeID string) *SuperviseBinding {
			binding := &SuperviseBinding{
				Batch: supervision.NewBatch(f.runs,
					&DescendantSnapshot{Source: src, Scopes: f.mgr, Caller: callerScopeID},
					supervision.BatchConfig{
						RootScopeID:   callerScopeID,
						CooldownTicks: -1, // the documented default: one tick
						Wait:          f.wait,
					}),
			}
			if hooks != nil {
				binding.Arm = func() { hooks.arms++ }
				binding.Release = func() { hooks.releases++ }
			}
			return binding
		},
	}
}

func steerRun() supervision.Run {
	return supervision.Run{SteerCh: make(chan string, supervision.SteerBuffer)}
}

// handoffRun is a redirectable run whose handoff callback counts deliveries:
// the count is how "exactly once per accepted decision" is asserted.
func handoffRun() (supervision.Run, *int) {
	calls := 0
	return supervision.Run{
		SteerCh:      make(chan string, supervision.SteerBuffer),
		Redirectable: true,
		Handoff:      func() { calls++ },
	}, &calls
}

func executeSupervise(t *testing.T, tool *SuperviseTool, args string) (superviseResult, error) {
	t.Helper()
	out, err := tool.Execute(context.Background(), args)
	if err != nil {
		return superviseResult{}, err
	}
	var res superviseResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("reply is not the documented JSON shape: %v\n%s", err, out)
	}
	return res, nil
}

// stubBatch is the tool's SuperviseBatch contract for the two cases the real
// batch cannot produce on demand: a refused tick, and a tick held open across a
// second call.
type stubBatch struct {
	next      func(ctx context.Context, decisions []supervisionapi.Decision) (supervisionapi.TickResult, error)
	text      string
	calls     int
	textCalls int
}

func (s *stubBatch) Next(ctx context.Context, decisions []supervisionapi.Decision) (supervisionapi.TickResult, error) {
	s.calls++
	return s.next(ctx, decisions)
}

func (s *stubBatch) SnapshotText(int) string {
	s.textCalls++
	return s.text
}

func stubTool(batch SuperviseBatch) *SuperviseTool {
	return &SuperviseTool{
		CallerScopeID: "scope:root",
		NewBatch: func(string) *SuperviseBinding {
			return &SuperviseBinding{Batch: batch}
		},
	}
}

// TestSuperviseTool_BindsToCallingScopesDescendants pins the membership
// boundary: only the calling scope's strict descendants are in the batch, a
// sibling subtree's worker is not addressable, and the root is never a target.
func TestSuperviseTool_BindsToCallingScopesDescendants(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	siblingRoot := f.root("other") // a second top-level scope: not a descendant
	worker := f.fork(root, "sub-a")
	otherWorker := f.fork(siblingRoot, "sub-o")

	workerCh := make(chan string, supervision.SteerBuffer)
	f.runs.Register(root, supervision.Run{SteerCh: make(chan string, supervision.SteerBuffer)})
	f.runs.Register(siblingRoot, supervision.Run{SteerCh: make(chan string, supervision.SteerBuffer)})
	f.runs.Register(worker, supervision.Run{SteerCh: workerCh})
	f.runs.Register(otherWorker, steerRun())

	tool := f.tool(root)
	decisions, err := json.Marshal(map[string]any{"decisions": []map[string]string{
		{"scope": worker, "action": "steer", "reason": "drift", "guidance": "use the helper"},
		{"scope": otherWorker, "action": "steer", "reason": "drift", "guidance": "not yours"},
		{"scope": root, "action": "steer", "reason": "self", "guidance": "not a target"},
	}})
	if err != nil {
		t.Fatalf("marshal decisions: %v", err)
	}
	res, err := executeSupervise(t, tool, string(decisions))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if len(res.Applied) != 1 || res.Applied[0].Scope != worker || res.Applied[0].Action != "steer" || res.Applied[0].Outcome != "applied" {
		t.Fatalf("applied = %+v, want exactly the descendant's steer applied", res.Applied)
	}
	got := <-workerCh
	if got != "use the helper" {
		t.Errorf("worker received %q, want the decision's guidance", got)
	}

	reasons := map[string]string{}
	for _, rec := range res.Results {
		if rec.DropReason != "" {
			reasons[rec.Scope] = rec.DropReason
		}
	}
	if reasons[otherWorker] != "stale" {
		t.Errorf("sibling worker's drop reason = %q, want stale — it must not even resolve inside this batch", reasons[otherWorker])
	}
	if reasons[root] != "root_scope" {
		t.Errorf("root's drop reason = %q, want root_scope", reasons[root])
	}
	if strings.Contains(res.Snapshot, otherWorker) {
		t.Errorf("rendered snapshot names %s, which is not a descendant of %s:\n%s", otherWorker, root, res.Snapshot)
	}
}

// TestSuperviseTool_SecondCallerRefused pins "one batch per calling loop".
func TestSuperviseTool_SecondCallerRefused(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	other := f.root("other")
	f.runs.Register(f.fork(root, "sub-a"), steerRun())

	tool := f.tool(root)
	if _, err := executeSupervise(t, tool, `{}`); err != nil {
		t.Fatalf("first Execute: %v", err)
	}
	tool.CallerScope = func(context.Context) string { return other }
	_, err := executeSupervise(t, tool, `{}`)
	if err == nil || !strings.Contains(err.Error(), "already bound") {
		t.Fatalf("second caller err = %v, want the one-batch-per-loop refusal", err)
	}
}

// TestSuperviseTool_StrictArgs pins strict key handling at both levels.
func TestSuperviseTool_StrictArgs(t *testing.T) {
	tool := &SuperviseTool{CallerScopeID: "scope:root"}
	for _, tc := range []struct{ name, args string }{
		{"unknown top-level key", `{"decisons": []}`},
		{"unknown key inside a decision", `{"decisions":[{"scope":"w1","action":"steer","guidence":"x"}]}`},
		{"invalid wait mode", `{"wait":"later"}`},
	} {
		if _, err := tool.Execute(context.Background(), tc.args); err == nil {
			t.Errorf("%s: err = nil, want a refusal", tc.name)
		}
	}
}

// TestSuperviseTool_StopActionDroppedAsUnknownAction pins that the rules-only
// verb reaching the policy list is REPORTED, not silently ignored: stop is not
// in the decision vocabulary, so it is dropped with unknown_action — the one
// drop reason that fires before the scope is even resolved.
func TestSuperviseTool_StopActionDroppedAsUnknownAction(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	worker := f.fork(root, "sub-a")
	ch := make(chan string, supervision.SteerBuffer)
	f.runs.Register(worker, supervision.Run{SteerCh: ch})

	tool := f.tool(root)
	res, err := executeSupervise(t, tool, `{"decisions":[{"scope":"`+worker+`","action":"stop"}]}`)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(res.Applied) != 0 {
		t.Fatalf("applied = %+v, want nothing: stop is the rules engine's verb", res.Applied)
	}
	var drop string
	for _, rec := range res.Results {
		if rec.Scope == worker {
			drop = rec.DropReason
			if rec.Action != "stop" {
				t.Errorf("record action = %q, want the submitted %q", rec.Action, "stop")
			}
		}
	}
	if drop != supervisionapi.DropReasonUnknownAction {
		t.Errorf("drop reason = %q, want %q", drop, supervisionapi.DropReasonUnknownAction)
	}
	if len(ch) != 0 {
		t.Errorf("a steer reached the worker %d time(s) from a stop decision", len(ch))
	}
}

// TestSuperviseTool_SteerRedirectRevertExactlyOnce is the end-to-end: through
// the tool, one tick accepts four decisions and delivers each accepted action
// exactly once, reporting the one that could not be taken; the next tick's
// identical list is cooled out, so nothing is delivered twice.
func TestSuperviseTool_SteerRedirectRevertExactlyOnce(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	steered := f.fork(root, "sub-steer")
	redirected := f.fork(root, "sub-redirect")
	reverted := f.fork(root, "sub-revert")
	notReversible := f.fork(root, "sub-no-capture")

	steerCh := make(chan string, supervision.SteerBuffer)
	f.runs.Register(steered, supervision.Run{SteerCh: steerCh})
	redirectRun, redirectCalls := handoffRun()
	f.runs.Register(redirected, redirectRun)
	revertRun, revertCalls := handoffRun()
	f.runs.Register(reverted, revertRun)
	plainRun, plainCalls := handoffRun()
	f.runs.Register(notReversible, plainRun)

	// Reversible is marked post-capture, generation-checked — the same call the
	// runner makes once its pre-run snapshot has landed.
	gen, ok := f.runs.Generation(reverted)
	if !ok {
		t.Fatal("reverted worker has no live generation")
	}
	if !f.runs.MarkReversible(reverted, gen) {
		t.Fatal("MarkReversible did not land")
	}

	args := `{"decisions":[
		{"scope":"` + steered + `","action":"steer","reason":"drift","guidance":"use the helper"},
		{"scope":"` + redirected + `","action":"redirect","reason":"loop","guidance":"start over with the spec"},
		{"scope":"` + reverted + `","action":"revert","reason":"corrupt tree","guidance":"re-read the file you truncated"},
		{"scope":"` + notReversible + `","action":"revert","reason":"corrupt tree","guidance":"roll back"}]}`

	tool := f.tool(root)
	res, err := executeSupervise(t, tool, args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	want := map[string]string{steered: "applied", redirected: "claimed", reverted: "claimed"}
	if len(res.Applied) != len(want) {
		t.Fatalf("applied = %+v, want the three accepted actions", res.Applied)
	}
	for _, a := range res.Applied {
		if want[a.Scope] != a.Outcome {
			t.Errorf("%s outcome = %q, want %q", a.Scope, a.Outcome, want[a.Scope])
		}
	}
	var drop string
	for _, rec := range res.Results {
		if rec.Scope == notReversible {
			drop = rec.DropReason
		}
	}
	if drop != "not_reversible" {
		t.Errorf("non-reversible revert drop reason = %q, want not_reversible (never downgraded)", drop)
	}

	if got := len(steerCh); got != 1 {
		t.Errorf("steer delivered %d times, want 1", got)
	}
	if *redirectCalls != 1 || *revertCalls != 1 {
		t.Errorf("handoffs = %d/%d, want 1/1 (once per accepted decision)", *redirectCalls, *revertCalls)
	}
	if *plainCalls != 0 {
		t.Errorf("non-reversible scope's handoff ran %d times, want 0", *plainCalls)
	}
	// The revert's revert flag reaches the adoption payload.
	pending, ok := f.runs.ConsumeRedirectOrClose(reverted, gen)
	if !ok {
		t.Fatal("no pending redirect payload for the reverted scope")
	}
	if !pending.Revert {
		t.Error("revert decision deposited a redirect without the revert flag")
	}

	// The identical list on the next tick: cooled out, nothing re-delivered.
	again, err := executeSupervise(t, tool, args)
	if err != nil {
		t.Fatalf("second Execute: %v", err)
	}
	if len(again.Applied) != 0 {
		t.Fatalf("second tick applied = %+v, want nothing (cooldown)", again.Applied)
	}
	if len(steerCh) != 1 || *redirectCalls != 1 || *revertCalls != 1 {
		t.Error("second tick re-delivered an intervention the cooldown should have suppressed")
	}
}

// TestSuperviseTool_WaitSettledReturnsRecords pins wait:"settled": the call
// ticks until every scope has finished and returns the intervention records.
func TestSuperviseTool_WaitSettledReturnsRecords(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	worker := f.fork(root, "sub-a")
	ch := make(chan string, supervision.SteerBuffer)
	f.runs.Register(worker, supervision.Run{SteerCh: ch})

	// The worker finishes during the first tick's wait — the shape of a
	// dispatch that ends inside the interval.
	settled := false
	f.wait = func(ctx context.Context, _ time.Duration) error {
		if !settled {
			settled = true
			f.runs.Unregister(worker)
		}
		return ctx.Err()
	}

	tool := f.tool(root)
	out, err := tool.Execute(context.Background(),
		`{"wait":"settled","decisions":[{"scope":"`+worker+`","action":"steer","reason":"drift","guidance":"wrap up"}]}`)
	if err != nil {
		t.Fatalf("Execute(settled): %v", err)
	}
	var wire struct {
		Done     *bool            `json:"done"`
		Busy     *bool            `json:"busy"`
		Snapshot string           `json:"snapshot"`
		Applied  []map[string]any `json:"applied"`
		Results  []map[string]any `json:"results"`
		Ticks    int              `json:"ticks"`
	}
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatalf("reply is not JSON: %v\n%s", err, out)
	}
	if wire.Done == nil || !*wire.Done {
		t.Fatalf("done = %v, want true once every scope finished\n%s", wire.Done, out)
	}
	if wire.Busy == nil || *wire.Busy {
		t.Fatalf("busy = %v, want false\n%s", wire.Busy, out)
	}
	if wire.Ticks != 1 {
		t.Errorf("ticks = %d, want 1 (the decisions tick was the settling tick)", wire.Ticks)
	}
	if len(wire.Applied) != 1 {
		t.Fatalf("applied = %+v, want the steer", wire.Applied)
	}
	for _, key := range []string{"scope", "action", "outcome"} {
		if _, ok := wire.Applied[0][key]; !ok {
			t.Errorf("applied entry missing %q: %+v", key, wire.Applied[0])
		}
	}
	if len(wire.Results) != 1 {
		t.Fatalf("results = %+v, want the intervention record", wire.Results)
	}
	if wire.Results[0]["reason"] != "drift" || wire.Results[0]["outcome"] != "applied" {
		t.Errorf("record = %+v, want the decision's reason and outcome", wire.Results[0])
	}
	if len(ch) != 1 {
		t.Errorf("steer delivered %d times, want 1", len(ch))
	}
}

// TestSuperviseTool_SettledSpansMultipleTicks pins the accumulation loop: a
// batch that takes several ticks to settle reports every tick it ran, not just
// the last one.
func TestSuperviseTool_SettledSpansMultipleTicks(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	worker := f.fork(root, "sub-a")
	f.runs.Register(worker, steerRun())

	waits := 0
	f.wait = func(ctx context.Context, _ time.Duration) error {
		waits++
		if waits >= 3 {
			f.runs.Unregister(worker)
		}
		return ctx.Err()
	}

	tool := f.tool(root)
	res, err := executeSupervise(t, tool, `{"wait":"settled"}`)
	if err != nil {
		t.Fatalf("Execute(settled): %v", err)
	}
	if !res.Done {
		t.Fatal("done = false, want true: the worker finished on the third wait")
	}
	if res.Ticks != 3 {
		t.Errorf("ticks = %d, want 3 (two ticks saw a live worker, the third saw it finish)", res.Ticks)
	}
	if len(res.Applied) != 0 || len(res.Results) != 0 {
		t.Errorf("applied/results = %+v/%+v, want nothing: the call supplied no decisions", res.Applied, res.Results)
	}
}

// TestSuperviseTool_SettledWithNoLiveDescendants pins the honest empty reply:
// with nothing to supervise the batch is vacuously Done, so a settled call
// returns immediately instead of hanging on a universe that never had a worker.
func TestSuperviseTool_SettledWithNoLiveDescendants(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")

	tool := f.tool(root)
	res, err := executeSupervise(t, tool, `{"wait":"settled"}`)
	if err != nil {
		t.Fatalf("Execute(settled): %v", err)
	}
	if !res.Done {
		t.Error("done = false, want true: no live descendant is vacuously settled")
	}
	if res.Ticks != 1 {
		t.Errorf("ticks = %d, want 1", res.Ticks)
	}
	if len(res.Applied) != 0 || len(res.Results) != 0 {
		t.Errorf("applied/results = %+v/%+v, want empty", res.Applied, res.Results)
	}
	// The footer's example decision always names w1, so the honest check is the
	// header's own count: nothing may be reported as supervised.
	if !strings.Contains(res.Snapshot, "0 agents") {
		t.Errorf("snapshot does not report an empty membership:\n%s", res.Snapshot)
	}
}

// TestSuperviseTool_ReleasesArbiterWhenDoneAndRearms pins the arbiter lifetime:
// the rules engine is routed into the batch while the loop ticks, RELEASED back
// to direct delivery the moment a tick reports Done (so later rule firings are
// delivered rather than queued into a batch nothing drives), and re-armed when a
// new dispatch makes the same batch live again.
func TestSuperviseTool_ReleasesArbiterWhenDoneAndRearms(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	worker := f.fork(root, "sub-a")
	f.runs.Register(worker, steerRun())
	hooks := &arbiterHooks{}

	tool := f.toolWithHooks(root, hooks)
	res, err := executeSupervise(t, tool, `{}`)
	if err != nil {
		t.Fatalf("first Execute: %v", err)
	}
	if res.Done {
		t.Fatal("done = true, want false: a live worker remains")
	}
	if hooks.arms != 1 || hooks.releases != 0 {
		t.Fatalf("arms/releases = %d/%d, want 1/0: binding must route the rules engine into the batch", hooks.arms, hooks.releases)
	}

	// The worker finishes: the next tick settles the batch and releases.
	f.runs.Unregister(worker)
	res, err = executeSupervise(t, tool, `{}`)
	if err != nil {
		t.Fatalf("second Execute: %v", err)
	}
	if !res.Done {
		t.Fatalf("done = false, want true once the only worker finished\n%s", res.Snapshot)
	}
	if hooks.releases != 1 {
		t.Fatalf("releases = %d, want 1: a settled batch must hand the rules engine back to direct delivery", hooks.releases)
	}

	// A new dispatch appears: the same batch is live again, so the next call
	// re-arms the arbiter instead of ticking a batch the rules no longer reach.
	f.runs.Register(f.fork(root, "sub-b"), steerRun())
	res, err = executeSupervise(t, tool, `{}`)
	if err != nil {
		t.Fatalf("third Execute: %v", err)
	}
	if res.Done {
		t.Error("done = true, want false: a new dispatch is live")
	}
	if hooks.arms != 2 {
		t.Errorf("arms = %d, want 2 (re-armed after release)", hooks.arms)
	}
	if hooks.releases != 1 {
		t.Errorf("releases = %d, want 1: nothing settled on the third call", hooks.releases)
	}
}

// TestSuperviseTool_BatchBusyIsAStructuredReply pins the busy path's shape: a
// refused tick is a scheduling fact with nothing applied, reported as data, not
// as a failed turn.
func TestSuperviseTool_BatchBusyIsAStructuredReply(t *testing.T) {
	batch := &stubBatch{
		next: func(context.Context, []supervisionapi.Decision) (supervisionapi.TickResult, error) {
			return supervisionapi.TickResult{}, supervisionapi.ErrBatchBusy
		},
		text: "w1 ...",
	}
	tool := stubTool(batch)

	out, err := tool.Execute(context.Background(), `{"decisions":[{"scope":"w1","action":"steer","reason":"drift","guidance":"x"}]}`)
	if err != nil {
		t.Fatalf("Execute: %v, want the busy reply rather than an error", err)
	}
	var res superviseResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("reply is not JSON: %v\n%s", err, out)
	}
	if !res.Busy {
		t.Errorf("busy = false, want true\n%s", out)
	}
	if res.Ticks != 0 || len(res.Applied) != 0 || len(res.Results) != 0 {
		t.Errorf("ticks/applied/results = %d/%+v/%+v, want 0/nothing/nothing", res.Ticks, res.Applied, res.Results)
	}
	if res.Note == "" {
		t.Error("note is empty: the busy reply must say what to do next")
	}
}

// TestSuperviseTool_ConcurrentCallGetsBusyReply pins the single flight: the
// render is inside it (label stability), so a second call on the same session
// while one is in flight is refused rather than allowed to render, and it is
// refused immediately rather than queued behind a tick that can block for a
// whole interval or, on a settle, for the batch's life.
func TestSuperviseTool_ConcurrentCallGetsBusyReply(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	batch := &stubBatch{
		next: func(context.Context, []supervisionapi.Decision) (supervisionapi.TickResult, error) {
			once.Do(func() { close(entered) })
			<-release
			return supervisionapi.TickResult{Done: false}, nil
		},
		text: "w1 ...",
	}
	tool := stubTool(batch)

	var firstOut string
	var firstErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		firstOut, firstErr = tool.Execute(context.Background(), `{}`)
	}()
	<-entered

	res, err := executeSupervise(t, tool, `{}`)
	if err != nil {
		t.Fatalf("concurrent Execute: %v, want the busy reply", err)
	}
	if !res.Busy {
		t.Errorf("busy = false, want true for a call that arrived mid-flight")
	}
	if batch.calls != 1 {
		t.Errorf("batch.Next calls = %d, want 1: the refused call must not tick", batch.calls)
	}

	close(release)
	<-done
	if firstErr != nil {
		t.Fatalf("first Execute: %v", firstErr)
	}
	var first superviseResult
	if err := json.Unmarshal([]byte(firstOut), &first); err != nil {
		t.Fatalf("first reply is not JSON: %v\n%s", err, firstOut)
	}
	if first.Busy {
		t.Error("the call that held the flight is reported busy")
	}
}

// TestSuperviseTool_RefusesWithoutCallerOrFactory pins the two configuration
// refusals: no calling scope to bind (the documented failure at
// SuperviseTool.begin) and no batch factory (the supervision engine never
// started). Both are errors, not silent empty replies.
func TestSuperviseTool_RefusesWithoutCallerOrFactory(t *testing.T) {
	for _, tc := range []struct {
		name string
		tool *SuperviseTool
		want string
	}{
		{"no calling scope", &SuperviseTool{}, "no calling scope"},
		{"no batch factory", &SuperviseTool{CallerScopeID: "scope:root"}, "supervision engine is unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.tool.Execute(context.Background(), `{}`)
			if err == nil {
				t.Fatalf("err = nil, want a refusal")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to name %q", err, tc.want)
			}
		})
	}
}

// stubToolWithHooks is stubTool with the binding's arbiter hooks wired, so a
// test can see the tool arm and release the rules engine.
func stubToolWithHooks(batch SuperviseBatch, hooks *arbiterHooks) *SuperviseTool {
	return &SuperviseTool{
		CallerScopeID: "scope:root",
		NewBatch: func(string) *SuperviseBinding {
			return &SuperviseBinding{
				Batch:   batch,
				Arm:     func() { hooks.arms++ },
				Release: func() { hooks.releases++ },
			}
		},
	}
}

// TestSuperviseTool_CloseReleasesArbiterAndRefusesCalls pins the teardown seam
// (finding 1). A loop the model ABANDONS — an abandoned plan, an exhausted turn
// budget, a session ending with workers live — leaves the rules engine routed
// into a batch nothing ticks unless teardown releases it: firings would queue
// and then drop past the batch's queue cap. Close is that release; it is
// idempotent, and a call arriving afterwards refuses instead of re-arming a
// batch the session has already detached. In production Release is
// svc.SetArbiter(nil), whose direct-delivery behavior is pinned by
// TestService_RoutesRuleFiringsThroughArbiter (internal/agent/supervision).
func TestSuperviseTool_CloseReleasesArbiterAndRefusesCalls(t *testing.T) {
	batch := &stubBatch{
		next: func(context.Context, []supervisionapi.Decision) (supervisionapi.TickResult, error) {
			return supervisionapi.TickResult{Done: false}, nil
		},
		text: "w1 ...",
	}
	hooks := &arbiterHooks{}
	tool := stubToolWithHooks(batch, hooks)

	if _, err := executeSupervise(t, tool, `{}`); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if hooks.arms != 1 || hooks.releases != 0 {
		t.Fatalf("arms/releases = %d/%d, want 1/0: a live batch keeps the rules engine routed into it", hooks.arms, hooks.releases)
	}

	tool.Close()
	if hooks.releases != 1 {
		t.Fatalf("releases = %d, want 1: teardown must hand the rules engine back to direct delivery", hooks.releases)
	}
	tool.Close()
	if hooks.releases != 1 {
		t.Errorf("releases = %d, want 1: Close is idempotent", hooks.releases)
	}

	if _, err := executeSupervise(t, tool, `{}`); err == nil || !strings.Contains(err.Error(), "torn down") {
		t.Fatalf("err = %v, want the teardown refusal", err)
	}
	if hooks.arms != 1 {
		t.Errorf("arms = %d, want 1: a closed tool must not re-arm a detached batch", hooks.arms)
	}
	if batch.calls != 1 {
		t.Errorf("batch.Next calls = %d, want 1: the refused call must not tick", batch.calls)
	}
}

// TestSuperviseTool_CancelledCallReleasesArbiter pins the other abandonment
// (finding 1): a call the ctx cancels mid-tick (Ctrl-C, an exhausted turn
// budget) leaves the batch live but undriven, so the call releases the rules
// engine rather than leaving it queueing into a batch nothing drives. Both wait
// modes are covered because both block on Next.
func TestSuperviseTool_CancelledCallReleasesArbiter(t *testing.T) {
	for _, args := range []string{`{}`, `{"wait":"settled"}`} {
		t.Run(args, func(t *testing.T) {
			batch := &stubBatch{
				next: func(context.Context, []supervisionapi.Decision) (supervisionapi.TickResult, error) {
					return supervisionapi.TickResult{}, context.Canceled
				},
				text: "w1 ...",
			}
			hooks := &arbiterHooks{}
			tool := stubToolWithHooks(batch, hooks)
			if _, err := tool.Execute(context.Background(), args); err == nil {
				t.Fatal("err = nil, want the cancellation reported")
			}
			if hooks.arms != 1 {
				t.Fatalf("arms = %d, want 1", hooks.arms)
			}
			if hooks.releases != 1 {
				t.Errorf("releases = %d, want 1: a cancelled call must hand the rules engine back", hooks.releases)
			}
		})
	}
}

// TestSuperviseTool_InterruptedTickKeepsPartialRecords pins review r3 finding 2:
// a tick the ctx cancels mid-call is not a tick that did nothing. The batch
// returns the records its completed pass made BESIDE the cancellation (batch.go
// keeps results and applied interventions on a cancelled wait, and bumps the
// ages), so dropping them would fail the call while erasing the only report of
// what the decisions did — a steer already delivered, a revert already claimed.
// They therefore ride the error the way a cancelled settle's do, named scope by
// scope, with the dropped ones keeping their reason. A refused Next (the zero
// TickResult) keeps the plain message, and neither path renders the snapshot: no
// text reaches the caller, so a render would only repoint the label map.
func TestSuperviseTool_InterruptedTickKeepsPartialRecords(t *testing.T) {
	t.Run("partial pass survives", func(t *testing.T) {
		applied := supervisionapi.InterventionRecord{
			Tick: 1, Scope: "scope:sub-a", Source: supervisionapi.SourcePolicy,
			Action: supervisionapi.ActionSteer, Outcome: "applied",
		}
		batch := &stubBatch{
			next: func(context.Context, []supervisionapi.Decision) (supervisionapi.TickResult, error) {
				return supervisionapi.TickResult{
					Results: []supervisionapi.InterventionRecord{
						applied,
						{
							Tick: 1, Scope: "scope:sub-b", Source: supervisionapi.SourcePolicy,
							Action: supervisionapi.ActionRevert, Outcome: "dropped",
							DropReason: supervisionapi.DropReasonNotReversible,
						},
					},
					Applied: []supervisionapi.InterventionRecord{applied},
				}, context.Canceled
			},
			text: "w1 ...",
		}
		out, err := stubTool(batch).Execute(context.Background(), `{}`)
		if err == nil {
			t.Fatal("err = nil, want the interruption reported: the tick did not finish")
		}
		if out != "" {
			t.Errorf("result = %q, want empty: the error text replaces the tool result, so anything else is discarded", out)
		}
		for _, want := range []string{
			"the tick was interrupted",
			"after 1 tick(s)",
			"2 decision record(s)",
			"1 applied intervention(s)",
			"scope:sub-a steer applied",
			"scope:sub-b revert dropped (not_reversible)",
			"context canceled",
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not carry %q: a cancelled tick's records must survive the interruption", err, want)
			}
		}
		if batch.textCalls != 0 {
			t.Errorf("SnapshotText calls = %d, want 0: an interrupted call's payload rides the error, so rendering would repoint the label map for a text nobody reads", batch.textCalls)
		}
	})

	t.Run("refused tick keeps the plain message", func(t *testing.T) {
		batch := &stubBatch{
			next: func(context.Context, []supervisionapi.Decision) (supervisionapi.TickResult, error) {
				return supervisionapi.TickResult{}, context.Canceled
			},
			text: "w1 ...",
		}
		_, err := stubTool(batch).Execute(context.Background(), `{}`)
		if err == nil {
			t.Fatal("err = nil, want the cancellation reported")
		}
		if !strings.Contains(err.Error(), "the tick did not complete") {
			t.Errorf("error = %q, want the plain did-not-complete message for a tick that made no records", err)
		}
		if strings.Contains(err.Error(), "records:") {
			t.Errorf("error = %q, want no record list for a tick that made none", err)
		}
	})
}

// TestSuperviseTool_SettleBusyIsTheBusyReply pins finding 3: a settle call that
// arrives while another tick driver holds the batch applied nothing, so it must
// report the busy reply — not a failure that reads as an internal error and
// tells the model to wait for the very call it just made.
func TestSuperviseTool_SettleBusyIsTheBusyReply(t *testing.T) {
	batch := &stubBatch{
		next: func(context.Context, []supervisionapi.Decision) (supervisionapi.TickResult, error) {
			return supervisionapi.TickResult{}, supervisionapi.ErrBatchBusy
		},
		text: "w1 ...",
	}
	res, err := executeSupervise(t, stubTool(batch), `{"wait":"settled"}`)
	if err != nil {
		t.Fatalf("Execute(settled): %v, want the busy reply rather than a failed call", err)
	}
	if !res.Busy {
		t.Fatal("busy = false, want true: nothing of a refused settle ran")
	}
	if res.Ticks != 0 || len(res.Applied) != 0 || len(res.Results) != 0 {
		t.Errorf("ticks/applied/results = %d/%+v/%+v, want 0/nothing/nothing", res.Ticks, res.Applied, res.Results)
	}
	if !strings.Contains(res.Note, "in flight") {
		t.Errorf("note = %q, want the busy note saying what to do next", res.Note)
	}
}

// TestSuperviseTool_SettleIsBoundedByTheTickCap pins finding 2: a batch that
// never settles must still give the turn back. The cap is a RESULT — the
// partial payload an interrupted settle would have reported, done:false, with
// the cap in the note — not an error, because nothing went wrong; and the
// retained tick records are bounded while `ticks` still reports the work done.
func TestSuperviseTool_SettleIsBoundedByTheTickCap(t *testing.T) {
	batch := &stubBatch{
		next: func(context.Context, []supervisionapi.Decision) (supervisionapi.TickResult, error) {
			return supervisionapi.TickResult{
				Done:    false,
				Results: []supervisionapi.InterventionRecord{{Scope: "scope:w", Outcome: "dropped"}},
			}, nil
		},
		text: "w1 ...",
	}
	res, err := executeSupervise(t, stubTool(batch), `{"wait":"settled"}`)
	if err != nil {
		t.Fatalf("Execute(settled): %v, want the capped partial reply rather than an error", err)
	}
	if res.Done {
		t.Error("done = true, want false: the batch never settled")
	}
	if res.Ticks != maxSettleTicks {
		t.Errorf("ticks = %d, want the cap %d", res.Ticks, maxSettleTicks)
	}
	if batch.calls != maxSettleTicks {
		t.Errorf("batch.Next calls = %d, want the cap %d: the loop must stop at the cap", batch.calls, maxSettleTicks)
	}
	if len(res.Results) != maxReportedTicks {
		t.Errorf("results retained = %d, want the window %d", len(res.Results), maxReportedTicks)
	}
	if !strings.Contains(res.Note, "settle cap") || !strings.Contains(res.Note, "earlier tick(s) are not repeated") {
		t.Errorf("note = %q, want both the cap and the truncation stated", res.Note)
	}
}

// TestSuperviseTool_RanksDuplicateScopesAndTruncatesWordCaps pins finding 5 at
// the boundary where it is actually enforced: the decoder validates SHAPE and
// leaves these two invariants to the arbiter, which ranks two decisions on one
// scope by action (revert > redirect > steer) and reports the loser as duplicate
// rather than silently last-winning, and truncates reason/guidance to
// supervisionapi.MaxReasonWords / MaxGuidanceWords whole words before anything
// is recorded or delivered.
func TestSuperviseTool_RanksDuplicateScopesAndTruncatesWordCaps(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	worker := f.fork(root, "sub-a")
	chatty := f.fork(root, "sub-b")
	workerCh := make(chan string, supervision.SteerBuffer)
	// Redirectable so the revert passes the handoff precondition and drops on
	// the fact the test is about: the run registered no pre-run capture, so
	// Reversible is false and the honest drop reason is not_reversible.
	f.runs.Register(worker, supervision.Run{SteerCh: workerCh, Redirectable: true})
	chattyCh := make(chan string, supervision.SteerBuffer)
	f.runs.Register(chatty, supervision.Run{SteerCh: chattyCh})

	long := strings.Repeat("word ", supervisionapi.MaxGuidanceWords+40)
	args, err := json.Marshal(map[string]any{"decisions": []map[string]string{
		{"scope": worker, "action": "steer", "reason": "drift", "guidance": "cheap"},
		{"scope": worker, "action": "revert", "reason": "corrupt", "guidance": "rollback"},
		{"scope": chatty, "action": "steer", "reason": "drift", "guidance": long},
	}})
	if err != nil {
		t.Fatalf("marshal decisions: %v", err)
	}
	res, err := executeSupervise(t, f.tool(root), string(args))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	drops := map[string]string{}
	for _, rec := range res.Results {
		if rec.DropReason != "" {
			drops[rec.Scope+"/"+rec.Action] = rec.DropReason
		}
	}
	if got := drops[worker+"/steer"]; got != supervisionapi.DropReasonDuplicate {
		t.Errorf("the lower-ranked steer on %s dropped as %q, want %q: two decisions on one scope are ranked, not last-won", worker, got, supervisionapi.DropReasonDuplicate)
	}
	if got := drops[worker+"/revert"]; got != supervisionapi.DropReasonNotReversible {
		t.Errorf("the revert dropped as %q, want not_reversible (the scope has no pre-run capture)", got)
	}
	if len(workerCh) != 0 {
		t.Errorf("a steer reached %s %d time(s) from a decision the ranking rejected", worker, len(workerCh))
	}

	select {
	case got := <-chattyCh:
		if words := len(strings.Fields(got)); words != supervisionapi.MaxGuidanceWords {
			t.Errorf("delivered guidance carries %d words, want it truncated to the cap %d", words, supervisionapi.MaxGuidanceWords)
		}
	default:
		t.Fatal("the oversized steer was never delivered")
	}
}

// TestDescendantSnapshot_FailsClosed pins the filter's conservative failure:
// without a scope tree nothing is provably a descendant, so the batch sees an
// empty membership instead of the whole session's workers.
func TestDescendantSnapshot_FailsClosed(t *testing.T) {
	f := newSuperviseFixture(t)
	worker := f.root("lonely")
	f.runs.Register(worker, steerRun())
	src := &supervision.Snapshotter{Runs: f.runs, Store: f.store}

	for _, tc := range []struct {
		name string
		snap *DescendantSnapshot
	}{
		{"no scope tree", &DescendantSnapshot{Source: src, Caller: "scope:root"}},
		{"no caller", &DescendantSnapshot{Source: src, Scopes: f.mgr}},
	} {
		if got := tc.snap.Snapshot(); len(got.Agents) != 0 {
			t.Errorf("%s: kept %d agent(s), want none", tc.name, len(got.Agents))
		}
		// The cheap read must fail CLOSED for the same inputs: with no tree or
		// no caller it cannot name a descendant, so it reports "cannot say"
		// (ok=false) rather than an authoritative empty set the batch would
		// trust to release routing over workers it merely could not see
		// (yaah-e5ef review).
		if set, ok := tc.snap.ScopeSet(); ok || set != nil {
			t.Errorf("%s: ScopeSet = (%v, %v), want (nil, false): a source that cannot see the tree cannot claim an empty set", tc.name, set, ok)
		}
	}
}

// blindScopeSource is a SnapshotSource that CANNOT name its scopes cheaply
// (ScopeSet reports "cannot say" — the fail-closed answer DescendantSnapshot
// gives with no scope tree) while its Snapshot still sees the session. It pins
// what Batch.Settled does with that answer: consult the snapshot instead of
// releasing on an empty scope set (yaah-e5ef review).
type blindScopeSource struct {
	inner supervisionapi.SnapshotSource
	calls int
}

func (s *blindScopeSource) Snapshot() supervisionapi.Snapshot {
	s.calls++
	return s.inner.Snapshot()
}

func (s *blindScopeSource) ScopeSet() (map[string]bool, bool) { return nil, false }

// TestBatch_SettledFallsBackWhenScopeSetCannotSay pins the fail-closed path the
// DescendantSnapshot fix opens: a source that cannot name its scopes must not
// leave Settled trusting an empty set (which would release routing over a live
// worker it could not see). Settled falls back to one full snapshot instead, and
// that snapshot keeps the routing armed while a worker is live.
func TestBatch_SettledFallsBackWhenScopeSetCannotSay(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	src := &blindScopeSource{inner: &supervision.Snapshotter{Runs: f.runs, Store: f.store}}
	batch := supervision.NewBatch(f.runs, src,
		supervision.BatchConfig{RootScopeID: root, CooldownTicks: -1, Wait: f.wait})

	// Ingest with no worker live: the cached membership is empty, so only the
	// fallback read can see a worker that forks after it.
	if batch.ShouldDecide() {
		t.Fatal("ShouldDecide = true with no worker, want false")
	}
	if src.calls == 0 {
		t.Fatal("the bootstrap ingest took no snapshot: the test is not exercising the fallback")
	}

	// A worker forks after the ingest. The cheap read cannot say what is in
	// play, so Settled must fall back to a snapshot, which sees it live.
	worker := f.fork(root, "sub-a")
	f.runs.Register(worker, steerRun())
	snapshots := src.calls
	if batch.Settled() {
		t.Error("Settled = true via the fallback with a live worker, want false: a source that cannot name its scopes must not release on an empty set")
	}
	if src.calls <= snapshots {
		t.Error("Settled took no snapshot, want the fallback: a source without a usable scope set is confirmed by a full read, not released on an empty one")
	}
}

// settledStubBatch is stubBatch plus the OPTIONAL auto-release capability the
// completion trigger asks for (yaah-e5ef): whether every worker the batch was
// driving has finished. The flag stands in for the real batch's fresh read.
type settledStubBatch struct {
	*stubBatch
	settled bool
}

func (s *settledStubBatch) Settled() bool { return s.settled }

// The real batch must answer the optional question (yaah-e5ef). Without this
// assertion a rename of Batch.Settled would silently revert the trigger to the
// pre-e5ef lifetime: the type assertion in ScopeFinished would stop matching and
// nothing else would complain.
var _ settledBatch = (*supervision.Batch)(nil)

// countingSource counts the snapshots a batch takes, so a test can pin that a
// read did NOT build one: the auto-release trigger's confirmation comes from the
// descendant scope set plus the run registry, and a snapshot there would be the
// per-agent trace work the finish hook's "must be cheap" contract rules out
// (yaah-e5ef).
type countingSource struct {
	inner supervisionapi.SnapshotSource
	calls int
}

func (c *countingSource) Snapshot() supervisionapi.Snapshot {
	c.calls++
	return c.inner.Snapshot()
}

// TestBatch_SettledReadsTheDescendantScopeSet pins the auto-release read against
// the PRODUCTION chain — the real DescendantSnapshot over the real Snapshotter,
// the real scope tree and the real run registry — including the edge the
// cached membership cannot answer: a worker dispatched AFTER the last ingest.
//
// It also pins the cost. Settled must answer from metadata alone (the descendant
// scope set intersected with the registry), because the finish hook runs it on a
// worker's teardown goroutine; a new snapshot call would be O(session) trace
// reads there.
func TestBatch_SettledReadsTheDescendantScopeSet(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	worker := f.fork(root, "sub-a")
	f.runs.Register(root, steerRun())
	f.runs.Register(worker, steerRun())

	src := &countingSource{inner: &supervision.Snapshotter{Runs: f.runs, Store: f.store}}
	batch := supervision.NewBatch(f.runs,
		&DescendantSnapshot{Source: src, Scopes: f.mgr, Caller: root},
		supervision.BatchConfig{RootScopeID: root, CooldownTicks: -1, Wait: f.wait})

	// One ingest with the worker live: the cached membership now names it.
	if !batch.ShouldDecide() {
		t.Fatal("ShouldDecide = false with a live worker, want true")
	}
	if src.calls == 0 {
		t.Fatal("the bootstrap ingest took no snapshot: the test is not exercising the production chain")
	}
	if batch.Settled() {
		t.Fatal("Settled = true with a live worker, want false")
	}

	// A sibling forks and registers after the ingest: it is absent from the
	// cached membership, so only a fresh read can see it. It must keep the
	// routing armed (yaah-e5ef criterion 4).
	sibling := f.fork(root, "sub-b")
	f.runs.Register(sibling, steerRun())
	f.runs.Unregister(worker)
	snapshots := src.calls
	if batch.Settled() {
		t.Error("Settled = true while a worker dispatched after the last ingest is live, want false: the cached membership cannot see it and the fresh read must")
	}

	// The last worker finishes: the scope set still names both (it keeps
	// finished descendants), the registry does not, so the answer is settled.
	f.runs.Unregister(sibling)
	if !batch.Settled() {
		t.Error("Settled = false after every worker finished, want true")
	}
	if src.calls != snapshots {
		t.Errorf("Settled took %d snapshot(s), want none: the confirmation must come from the scope set and the registry, not a per-agent snapshot", src.calls-snapshots)
	}
}

// TestSuperviseTool_AutoReleaseOnBatchCompletion pins the routing lifetime the
// completion trigger owns (yaah-e5ef): the moment the last supervised worker
// reaches a terminal state, the rules engine goes back to direct delivery — with
// no further supervise call at all, which is the defect this closes.
//
// The invariants that make it safe are pinned here too: a live worker keeps the
// routing armed (intervention semantics while jobs are live are untouched), the
// release rides the SAME releaseLocked a done:true call uses (so there is one
// disarm path, not two), it is idempotent against a repeated notification, a
// closed tool cannot release twice, and the documented "call until done" pattern
// still works afterwards.
func TestSuperviseTool_AutoReleaseOnBatchCompletion(t *testing.T) {
	live := func(context.Context, []supervisionapi.Decision) (supervisionapi.TickResult, error) {
		return supervisionapi.TickResult{Done: false}, nil
	}
	text := "w1 ..."
	// bindAndArm runs one ordinary tick and asserts the pre-conditions every
	// subtest starts from: one arm, no release while the batch is live.
	bindAndArm := func(t *testing.T, tool *SuperviseTool, hooks *arbiterHooks) {
		t.Helper()
		if _, err := executeSupervise(t, tool, `{}`); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if hooks.arms != 1 || hooks.releases != 0 {
			t.Fatalf("arms/releases = %d/%d, want 1/0: a live batch keeps the rules engine routed into it", hooks.arms, hooks.releases)
		}
	}

	t.Run("releases when the last worker finished", func(t *testing.T) {
		batch := &settledStubBatch{stubBatch: &stubBatch{next: live, text: text}, settled: true}
		hooks := &arbiterHooks{}
		tool := stubToolWithHooks(batch, hooks)
		bindAndArm(t, tool, hooks)

		tool.ScopeFinished("scope:sub-a")
		if hooks.releases != 1 {
			t.Fatalf("releases = %d, want 1: the last worker's completion must hand the rules engine back without another supervise call", hooks.releases)
		}
		// A second worker's completion for the same batch is not a second
		// release: the flag is already down.
		tool.ScopeFinished("scope:sub-b")
		if hooks.releases != 1 {
			t.Errorf("releases = %d, want 1: the trigger is idempotent", hooks.releases)
		}
	})

	t.Run("keeps the routing while a worker is live", func(t *testing.T) {
		batch := &settledStubBatch{stubBatch: &stubBatch{next: live, text: text}, settled: false}
		hooks := &arbiterHooks{}
		tool := stubToolWithHooks(batch, hooks)
		bindAndArm(t, tool, hooks)

		tool.ScopeFinished("scope:sub-a")
		if hooks.releases != 0 {
			t.Errorf("releases = %d, want 0: a completion with a worker still live must not release the routing", hooks.releases)
		}
	})

	t.Run("a batch that cannot answer keeps the routing", func(t *testing.T) {
		// The optional capability is absent: the batch has no liveness read, so
		// the pre-e5ef lifetime stands rather than guessing a release.
		batch := &stubBatch{next: live, text: text}
		hooks := &arbiterHooks{}
		tool := stubToolWithHooks(batch, hooks)
		bindAndArm(t, tool, hooks)

		tool.ScopeFinished("scope:sub-a")
		if hooks.releases != 0 {
			t.Errorf("releases = %d, want 0: the trigger must not fire for a batch it cannot question", hooks.releases)
		}
	})

	t.Run("a closed tool does not release twice", func(t *testing.T) {
		batch := &settledStubBatch{stubBatch: &stubBatch{next: live, text: text}, settled: true}
		hooks := &arbiterHooks{}
		tool := stubToolWithHooks(batch, hooks)
		bindAndArm(t, tool, hooks)

		tool.Close()
		if hooks.releases != 1 {
			t.Fatalf("releases after Close = %d, want 1", hooks.releases)
		}
		tool.ScopeFinished("scope:sub-a")
		if hooks.releases != 1 {
			t.Errorf("releases = %d, want 1: teardown already released, so a late notification finds nothing armed", hooks.releases)
		}
	})

	// The documented pattern — "call with no decisions until done is true" — has
	// to keep working, and it now arrives AFTER an automatic release rather than
	// being the only way to get one. It re-arms the routing for its own tick and
	// releases again on the way out; no error, no refusal.
	t.Run("the explicit final call after an auto-release is idempotent", func(t *testing.T) {
		done := false
		batch := &settledStubBatch{
			stubBatch: &stubBatch{
				next: func(context.Context, []supervisionapi.Decision) (supervisionapi.TickResult, error) {
					return supervisionapi.TickResult{Done: done}, nil
				},
				text: text,
			},
			settled: true,
		}
		hooks := &arbiterHooks{}
		tool := stubToolWithHooks(batch, hooks)
		bindAndArm(t, tool, hooks)

		tool.ScopeFinished("scope:sub-a")
		if hooks.releases != 1 {
			t.Fatalf("releases = %d, want 1", hooks.releases)
		}

		done = true
		res, err := executeSupervise(t, tool, `{}`)
		if err != nil {
			t.Fatalf("Execute after an auto-release: %v (the final call must be optional, not refused)", err)
		}
		if !res.Done {
			t.Error("Done = false, want true: the final call still reports the batch's state")
		}
		if hooks.arms != 2 {
			t.Errorf("arms = %d, want 2: the final call re-arms the routing for its own tick", hooks.arms)
		}
		if hooks.releases != 2 {
			t.Errorf("releases = %d, want 2: a done:true tick releases through the same path", hooks.releases)
		}
	})
}

// TestSuperviseTool_AutoReleaseEndToEnd pins the trigger against the REAL
// registry, the REAL scope tree and the REAL batch, wired the way the
// composition root wires them (Registry.SetFinishHook(tool.ScopeFinished) beside
// the batch's Arm/Release pair).
//
// It is the acceptance test for the bug: the orchestrator ticks once and then
// walks away — no further supervise call — and the routing still comes back to
// direct delivery as the workers finish, at exactly the point the last one does.
// The mid-batch case is the control: while a sibling is live the routing stays
// armed, so nothing about supervision changes for workers that are still running.
func TestSuperviseTool_AutoReleaseEndToEnd(t *testing.T) {
	f := newSuperviseFixture(t)
	root := f.root("root")
	worker := f.fork(root, "sub-a")
	sibling := f.fork(root, "sub-b")
	f.runs.Register(root, steerRun())
	f.runs.Register(worker, steerRun())
	f.runs.Register(sibling, steerRun())

	hooks := &arbiterHooks{}
	tool := f.toolWithHooks(root, hooks)
	f.runs.SetFinishHook(tool.ScopeFinished)

	if _, err := executeSupervise(t, tool, `{}`); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if hooks.arms != 1 || hooks.releases != 0 {
		t.Fatalf("arms/releases = %d/%d, want 1/0 after the first tick", hooks.arms, hooks.releases)
	}

	// One worker finishes: the batch is still driving its sibling, so the
	// routing stays armed and firings keep queuing for the next tick.
	f.runs.Unregister(worker)
	if hooks.releases != 0 {
		t.Fatalf("releases = %d with a worker still live, want 0: a mid-batch completion must not release the routing", hooks.releases)
	}

	// The last worker finishes. Nothing calls the tool — the registry's finish
	// hook is the only actor — and the routing goes back to direct delivery.
	f.runs.Unregister(sibling)
	if hooks.releases != 1 {
		t.Fatalf("releases = %d after the last worker finished, want 1: a finished batch must not hold the rules path", hooks.releases)
	}

	// The documented pattern still works afterwards: the final call is optional
	// but not an error, and it reports the state the auto-release already left.
	res, err := executeSupervise(t, tool, `{}`)
	if err != nil {
		t.Fatalf("Execute after the auto-release: %v", err)
	}
	if !res.Done {
		t.Error("Done = false after every worker finished, want true")
	}
	if hooks.arms != 2 || hooks.releases != 2 {
		t.Errorf("arms/releases = %d/%d, want 2/2: the final call re-arms and releases through the same path", hooks.arms, hooks.releases)
	}
}
