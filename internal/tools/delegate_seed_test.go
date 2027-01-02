package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/jobs"
)

// TestDelegate_SeedFromValidation pins the threading guards: seed_from needs
// the retained lane, a proposal-lane role, and a known seed_mode. Each refusal
// must happen before any dispatch is provisioned.
func TestDelegate_SeedFromValidation(t *testing.T) {
	noop := func(context.Context, jobs.SubAgentRun, string, jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		return jobs.SubAgentResult{}, nil
	}
	args := func(extra string) string {
		return `{"description":"d","prompt":"p","role":"developer"` + extra + `}`
	}

	t.Run("requires the retained lane", func(t *testing.T) {
		tt := &DelegateTool{RoleNames: []string{"developer"}, Runner: noop}
		_, err := tt.Execute(context.Background(), args(`,"seed_from":"proposal:x"`))
		if err == nil || !strings.Contains(err.Error(), "retained lane") {
			t.Fatalf("err = %v, want a retained-lane refusal", err)
		}
	})

	t.Run("proposal lane only", func(t *testing.T) {
		rt := &RetainedRuntime{}
		tt := &DelegateTool{
			RoleNames:   []string{"developer"},
			Runner:      noop,
			Retained:    rt,
			LaneForRole: func(string) DelegateLane { return LaneReport },
		}
		_, err := tt.Execute(context.Background(), args(`,"seed_from":"proposal:x"`))
		if err == nil || !strings.Contains(err.Error(), "proposal-lane") {
			t.Fatalf("err = %v, want a proposal-lane refusal", err)
		}
	})

	t.Run("rejects an unknown seed_mode", func(t *testing.T) {
		rt := &RetainedRuntime{}
		tt := &DelegateTool{RoleNames: []string{"developer"}, Runner: noop, Retained: rt}
		_, err := tt.Execute(context.Background(), args(`,"seed_from":"proposal:x","seed_mode":"bogus"`))
		if err == nil || !strings.Contains(err.Error(), "seed_mode") {
			t.Fatalf("err = %v, want a seed_mode refusal", err)
		}
	})

	t.Run("rejects seed_mode without seed_from", func(t *testing.T) {
		rt := &RetainedRuntime{}
		tt := &DelegateTool{RoleNames: []string{"developer"}, Runner: noop, Retained: rt}
		_, err := tt.Execute(context.Background(), args(`,"seed_mode":"workspace"`))
		if err == nil || !strings.Contains(err.Error(), "requires seed_from") {
			t.Fatalf("err = %v, want a seed_mode-without-seed_from refusal", err)
		}
	})
}

// TestDelegate_BaseRefValidation pins the base_ref guards (yaah-witj increment
// B). Each refusal happens in the dispatch core before any world is resolved,
// which is why a hand-built tool with a noop runner is enough to observe them.
func TestDelegate_BaseRefValidation(t *testing.T) {
	noop := func(context.Context, jobs.SubAgentRun, string, jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		return jobs.SubAgentResult{}, nil
	}
	args := func(extra string) string {
		return `{"description":"d","prompt":"p","role":"developer"` + extra + `}`
	}

	t.Run("refuses base_ref with seed_from", func(t *testing.T) {
		rt := &RetainedRuntime{}
		tt := &DelegateTool{RoleNames: []string{"developer"}, Runner: noop, Retained: rt}
		_, err := tt.Execute(context.Background(), args(`,"base_ref":"side","seed_from":"proposal:x"`))
		if err == nil || !strings.Contains(err.Error(), "both name a basis") {
			t.Fatalf("err = %v, want a both-name-a-basis refusal", err)
		}
	})

	t.Run("refuses base_ref with seed_mode", func(t *testing.T) {
		rt := &RetainedRuntime{}
		tt := &DelegateTool{RoleNames: []string{"developer"}, Runner: noop, Retained: rt}
		_, err := tt.Execute(context.Background(), args(`,"base_ref":"side","seed_mode":"workspace"`))
		if err == nil || !strings.Contains(err.Error(), "seed_mode") || !strings.Contains(err.Error(), "base_ref") {
			t.Fatalf("err = %v, want a refusal naming both base_ref and seed_mode", err)
		}
	})

	t.Run("refuses base_ref on the shared lane", func(t *testing.T) {
		rt := &RetainedRuntime{}
		tt := &DelegateTool{
			RoleNames:   []string{"developer"},
			Runner:      noop,
			Retained:    rt,
			LaneForRole: func(string) DelegateLane { return LaneShared },
		}
		_, err := tt.Execute(context.Background(), args(`,"base_ref":"side"`))
		if err == nil {
			t.Fatal("base_ref on the shared lane = nil error, want a refusal")
		}
		// The two refusals are DISTINCT (PR #428 review finding 4): a shared
		// lane with a retained runtime must be told about the lane, never about
		// a missing runtime, and vice versa below. The negative assertions are
		// what fail if the two cases are folded back into one message.
		if !strings.Contains(err.Error(), "shared lane") {
			t.Fatalf("err = %v, want a refusal naming the shared lane", err)
		}
		if strings.Contains(err.Error(), "no retained runtime") || strings.Contains(err.Error(), "has none") {
			t.Fatalf("err = %v, want the LANE refusal — this fixture has a retained runtime", err)
		}
	})

	t.Run("refuses base_ref without a retained runtime", func(t *testing.T) {
		tt := &DelegateTool{RoleNames: []string{"developer"}, Runner: noop}
		_, err := tt.Execute(context.Background(), args(`,"base_ref":"side"`))
		if err == nil {
			t.Fatal("base_ref without a retained runtime = nil error, want a refusal")
		}
		if !strings.Contains(err.Error(), "needs a retained runtime") || !strings.Contains(err.Error(), "this session has none") {
			t.Fatalf("err = %v, want a refusal naming the missing retained runtime", err)
		}
		// The old folded message said "needs the retained lane (proposal lane
		// here)", which named a lane the caller already had and pointed at the
		// wrong fix.
		if strings.Contains(err.Error(), "shared lane") || strings.Contains(err.Error(), "lane here") {
			t.Fatalf("err = %v, want the RUNTIME refusal — this fixture has no retained runtime, not a shared-lane role", err)
		}
	})
}
