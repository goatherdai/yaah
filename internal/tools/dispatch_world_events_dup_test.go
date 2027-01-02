package tools

import (
	"context"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/jobs"
)

// TestDelegateSharedLaneRecordsWorld pins the per-dispatch world for a
// dispatch that never reaches the retained resolver: it runs on the session
// tree, so the start event must say "shared" rather than staying empty.
func TestDelegateSharedLaneRecordsWorld(t *testing.T) {
	var got SubAgentWorld
	d := &DelegateTool{
		Runner: func(ctx context.Context, run jobs.SubAgentRun, prompt string, p jobs.SubAgentParams) (jobs.SubAgentResult, error) {
			// The runner must see the world already published: a
			// start-notifier fired from here would carry it.
			return jobs.SubAgentResult{Text: "ok"}, nil
		},
		LaneForRole: func(role string) DelegateLane { return LaneShared },
		// A retained runtime exists but the lane bypasses it.
		Retained: &RetainedRuntime{},
	}
	if _, err := d.ExecuteRun(context.Background(), jobs.SubAgentRun{World: &got}, `{"role":"developer","description":"d","prompt":"p"}`); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got.Resolved != "shared" {
		t.Fatalf("world = %+v, want shared", got)
	}
}

// TestDelegateSharedModeRecordsWorld covers the direct lane when no retained
// runtime exists at all (agents.subagent.mode: shared).
func TestDelegateSharedModeRecordsWorld(t *testing.T) {
	var got SubAgentWorld
	d := &DelegateTool{
		Runner: func(ctx context.Context, run jobs.SubAgentRun, prompt string, p jobs.SubAgentParams) (jobs.SubAgentResult, error) {
			return jobs.SubAgentResult{Text: "ok"}, nil
		},
	}
	if _, err := d.ExecuteRun(context.Background(), jobs.SubAgentRun{World: &got}, `{"role":"developer","description":"d","prompt":"p"}`); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got.Resolved != "shared" {
		t.Fatalf("world = %+v, want shared", got)
	}
}

// TestDelegateBackgroundSharedLaneSeedsWorld pins the background half of the
// shared lane: a background call has no dispatch writer yet (setupSubAgent is
// foreground-only), so the world must ride the launch context the manager
// seeds its job from.
func TestDelegateBackgroundSharedLaneSeedsWorld(t *testing.T) {
	mgr := jobs.NewBackgroundJobs()
	defer mgr.Close()

	startCh := make(chan SubAgentWorld, 1)
	mgr.SetSessionHooks(
		func(id, role, model, prompt string, world SubAgentWorld) { startCh <- world },
		nil,
	)
	d := &DelegateTool{
		Runner: func(ctx context.Context, run jobs.SubAgentRun, prompt string, p jobs.SubAgentParams) (jobs.SubAgentResult, error) {
			run.NotifyStart("test-model")
			return jobs.SubAgentResult{Text: "ok"}, nil
		},
		LaneForRole:    func(role string) DelegateLane { return LaneShared },
		BackgroundJobs: mgr,
	}
	if _, err := d.Execute(context.Background(), `{"role":"developer","description":"d","prompt":"p","background":true}`); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	select {
	case got := <-startCh:
		if got.Resolved != "shared" {
			t.Fatalf("background start world = %+v, want shared", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("session start hook did not fire")
	}
}
