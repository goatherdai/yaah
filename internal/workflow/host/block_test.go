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
