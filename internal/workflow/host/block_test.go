package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/workflow/exec"
)

// Block does not use Runner; these tests exercise only the door's wake seam.
func blockTestRuntime() *Runtime { return NewRuntime(nil) }

func TestBlock_ConsumesCompletionStoredBeforeArming(t *testing.T) {
	rt := blockTestRuntime()
	rt.store("call-1", exec.Completion{Status: "completed"})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := rt.Block(ctx, time.Time{}); err != nil {
		t.Fatalf("Block after pre-arm store = %v, want nil", err)
	}

	// The store is consumed once: the next Block must really wait.
	done := make(chan error, 1)
	go func() { done <- rt.Block(ctx, time.Time{}) }()
	select {
	case err := <-done:
		t.Fatalf("second Block returned before a store: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	rt.store("call-2", exec.Completion{Status: "completed"})
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Block after store = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Block did not wake on the stored completion")
	}
}

func TestBlock_ConsumesOutstandingStoresTogether(t *testing.T) {
	rt := blockTestRuntime()
	rt.store("one", exec.Completion{})
	rt.store("two", exec.Completion{})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := rt.Block(ctx, time.Time{}); err != nil {
		t.Fatalf("Block after two stores = %v, want nil", err)
	}
	// Both stores are reported by that one nil; the driver re-samples every
	// completion, so a second Block must not replay a stale wake.
	done := make(chan error, 1)
	go func() { done <- rt.Block(ctx, time.Time{}) }()
	select {
	case err := <-done:
		t.Fatalf("second Block consumed a stale store: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	rt.store("three", exec.Completion{})
	if err := <-done; err != nil {
		t.Fatalf("Block after third store = %v", err)
	}
}

func TestBlock_DeadlineBoundsWaitWithoutWake(t *testing.T) {
	rt := blockTestRuntime()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	deadline := time.Now().Add(40 * time.Millisecond)
	if err := rt.Block(ctx, deadline); err != nil {
		t.Fatalf("Block to deadline = %v, want nil", err)
	}
	if elapsed := time.Since(deadline); elapsed > time.Second {
		t.Fatalf("Block returned %v after its deadline", elapsed)
	}
}

func TestBlock_ContextCancelReleasesWait(t *testing.T) {
	rt := blockTestRuntime()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- rt.Block(ctx, time.Time{}) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Block = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel did not release Block")
	}
}

// advanceStore simulates a store the scheduler observed directly through
// Completed before it called Block — the sequence is bumped but no waiter
// remains to be woken by the channel.
func advanceStore(rt *Runtime) {
	rt.mu.Lock()
	rt.storeSeq++
	rt.mu.Unlock()
}

func TestBlock_DeadlinePathDoesNotLeaveStaleWake(t *testing.T) {
	rt := blockTestRuntime()
	advanceStore(rt)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := rt.Block(ctx, time.Now().Add(20*time.Millisecond)); err != nil {
		t.Fatalf("Block to deadline = %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- rt.Block(ctx, time.Time{}) }()
	select {
	case err := <-done:
		t.Fatalf("Block replayed a stale store after the deadline: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	rt.store("after", exec.Completion{})
	if err := <-done; err != nil {
		t.Fatalf("Block after fresh store = %v", err)
	}
}

func TestBlock_ElapsedDeadlineDoesNotLeaveStaleWake(t *testing.T) {
	rt := blockTestRuntime()
	advanceStore(rt)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := rt.Block(ctx, time.Now().Add(-time.Second)); err != nil {
		t.Fatalf("Block to elapsed deadline = %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- rt.Block(ctx, time.Time{}) }()
	select {
	case err := <-done:
		t.Fatalf("Block replayed a stale store after elapsed deadline: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	rt.store("after", exec.Completion{})
	if err := <-done; err != nil {
		t.Fatalf("Block after fresh store = %v", err)
	}
}

func registerCancel(rt *Runtime, id string) {
	rt.mu.Lock()
	rt.cancels[id] = func() {}
	rt.mu.Unlock()
}

// assertBlockWaits pins the door's silence after a store that must not wake
// it — the source (a cancelled attempt, an observed completion) names the
// stale-wake class under test — and then that a fresh live store still does.
func assertBlockWaits(t *testing.T, rt *Runtime, wakeSource string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- rt.Block(ctx, time.Time{}) }()
	select {
	case err := <-done:
		t.Fatalf("Block returned on a %s's stale wake: %v", wakeSource, err)
	case <-time.After(30 * time.Millisecond):
	}
	rt.store("live", exec.Completion{})
	if err := <-done; err != nil {
		t.Fatalf("Block after live store = %v", err)
	}
}

// TestBlock_ObservedCompletionDoesNotLeaveStaleWake pins the uwgz contract:
// the scheduler consumes stored envelopes through Completed too — a head
// commit at the top of the driver's loop, clearOrphanItem's drain of a
// decided join's item — not only through Block. An envelope read that way
// must consume its wake generation, or the next Block reports news nobody
// can act on and the driver aborts a healthy head with "Runtime.Block
// returned with no completable attempt" — the recurring CI flake.
func TestBlock_ObservedCompletionDoesNotLeaveStaleWake(t *testing.T) {
	rt := blockTestRuntime()
	rt.store("drained", exec.Completion{Status: "completed"})
	if _, ok := rt.Completed(exec.Handle{DispatchID: "drained"}); !ok {
		t.Fatal("the stored completion is not observable")
	}
	assertBlockWaits(t, rt, "observed completion")
}

// TestBlock_CoarseConsumeAbsorbsOtherPendingWake pins the consume's
// coarseness: reading one stored envelope syncs seenSeq to the current
// storeSeq, absorbing a second unseen envelope's wake with it. The second
// envelope's news is not lost — it stays observable through Completed,
// which is what the scheduler polls — but its wake is gone, and only a
// fresh store wakes a waiting Block.
func TestBlock_CoarseConsumeAbsorbsOtherPendingWake(t *testing.T) {
	rt := blockTestRuntime()
	rt.store("one", exec.Completion{Status: "completed"})
	rt.store("two", exec.Completion{Status: "completed"})
	if _, ok := rt.Completed(exec.Handle{DispatchID: "one"}); !ok {
		t.Fatal("the first stored completion is not observable")
	}
	assertBlockWaits(t, rt, "absorbed wake")
	if _, ok := rt.Completed(exec.Handle{DispatchID: "two"}); !ok {
		t.Fatal("the second stored completion lost its news with its wake")
	}
}

func TestBlock_LateCompletionAfterCancelDoesNotWake(t *testing.T) {
	rt := blockTestRuntime()
	registerCancel(rt, "cancelled")
	if err := rt.Cancel(exec.Handle{DispatchID: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	rt.store("cancelled", exec.Completion{})
	if _, ok := rt.Completed(exec.Handle{DispatchID: "cancelled"}); !ok {
		t.Fatal("late envelope was not recorded")
	}
	assertBlockWaits(t, rt, "cancelled attempt")
}

func TestBlock_CompletionStoredJustBeforeCancelDoesNotWake(t *testing.T) {
	rt := blockTestRuntime()
	registerCancel(rt, "cancelled")
	rt.store("cancelled", exec.Completion{})
	if err := rt.Cancel(exec.Handle{DispatchID: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	assertBlockWaits(t, rt, "cancelled attempt")
}
