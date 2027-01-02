package dispatch

// report_retention_test.go is the yaah-tv32 gate: a report-lane or shared-lane
// report must never be truncated without a retrieval route, and a generator
// stopped by its own output token limit must never be stamped `completed`.
//
// The retention route is the session's jobs registry, so "retained" is a fact
// about what `subagent_jobs status` can page — not about a string this package
// kept in memory. The long-report tests therefore page the text back through
// the manager after the dispatch world has already been torn down.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/tools/substrate"
)

// reportLaneRuntime builds a report-lane runtime whose body returns report and
// records stop through the runner's typed stop sink, exactly as the agent loop
// does.
func reportLaneRuntime(t *testing.T, fx *sessionFixtures, repo, rootID, report string, stop jobs.SubAgentStop) RetainedRuntime {
	t.Helper()
	return RetainedRuntime{
		Runner: func(_ context.Context, _ SubAgentRun, _ string, _ SubAgentParams) (SubAgentResult, error) {
			return SubAgentResult{Text: report, Stop: stop}, nil
		},
		RepoPath:     repo,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		Proposals:    NewProposalRegistry(),
	}
}

// pageAll reads a retained record end to end through the paging surface
// `subagent_jobs status` uses.
func pageAll(t *testing.T, bg *jobs.BackgroundJobs, id string, limit int) string {
	t.Helper()
	var got strings.Builder
	offset := 0
	for pages := 0; ; pages++ {
		if pages > 400 {
			t.Fatalf("paging never reached the end (offset %d)", offset)
		}
		page, ok := bg.ResultPage(id, offset, limit)
		if !ok {
			t.Fatalf("retained record %q is not in the jobs registry", id)
		}
		got.WriteString(page.Text)
		if !page.Truncated() {
			return got.String()
		}
		offset = page.Next()
	}
}

// TestReportLane_LongReportIsRetainedAndPageable pins R1 for the report lane:
// the envelope carries a bounded head naming the total and the route, the full
// text survives the dispatch's teardown on the jobs registry, and consecutive
// pages concatenate to it exactly.
func TestReportLane_LongReportIsRetainedAndPageable(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	report := bigReport("retain")
	bg := jobs.NewBackgroundJobs()
	t.Cleanup(bg.Close)
	rt := reportLaneRuntime(t, fx, repo, rootID, report, jobs.SubAgentStop{})

	out, err := Run(context.Background(), DispatchRequest{
		Description:    "retain check",
		Prompt:         "do the work",
		Lane:           LaneReport,
		Params:         jobs.SubAgentParams{Role: "review-role"},
		Timeout:        30 * time.Second,
		Runner:         rt.Runner,
		Retained:       &rt,
		BackgroundJobs: bg,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Status != DispatchCompleted {
		t.Fatalf("status = %q, want %q (%v)", out.Status, DispatchCompleted, out.Err)
	}
	if out.RetainedResultID == "" {
		t.Fatal("a report past the head window must be retained on the jobs registry")
	}
	env := out.Envelope()
	if env.Status != EnvelopeStatusReport {
		t.Errorf("status = %q, want %q", env.Status, EnvelopeStatusReport)
	}
	if env.StopReason != "completed" {
		t.Errorf("stop_reason = %q, want completed", env.StopReason)
	}
	if env.Partial {
		t.Error("a report that ran to its own end is not partial")
	}
	if env.ResultTotalBytes != len(report) {
		t.Errorf("result_total_bytes = %d, want the true total %d", env.ResultTotalBytes, len(report))
	}
	if env.ResultNextOffset == 0 || env.ResultNextOffset >= len(report) {
		t.Errorf("result_next_offset = %d, want an in-range offset past the head", env.ResultNextOffset)
	}
	for _, want := range []string{
		"[report truncated",
		"subagent_jobs status",
		out.RetainedResultID,
	} {
		if !strings.Contains(env.Result, want) {
			t.Errorf("the truncation marker must name %q; got:\n%s", want, tailOf(env.Result, 300))
		}
	}
	if head := bigReportHead(env.Result); !strings.HasPrefix(report, head) {
		t.Error("the envelope result must be the report's head verbatim")
	}
	// The dispatch world is gone by now; the registry is the only copy left.
	if got := pageAll(t, bg, out.RetainedResultID, 9001); got != report {
		t.Fatalf("paged bytes (%d) do not reproduce the %d-byte report", len(got), len(report))
	}
}

// TestSharedLane_LongReportIsRetainedAndPageable is the shared lane's half of
// R1. The shared lane runs directly on the workspace through the direct runner,
// so it has no retained world and no other durable copy at all.
func TestSharedLane_LongReportIsRetainedAndPageable(t *testing.T) {
	report := bigReport("shared")
	bg := jobs.NewBackgroundJobs()
	t.Cleanup(bg.Close)

	out, err := Run(context.Background(), DispatchRequest{
		Description: "shared retain check",
		Prompt:      "do the work",
		Lane:        LaneShared,
		Params:      jobs.SubAgentParams{Role: "review-role"},
		Timeout:     30 * time.Second,
		Runner: func(context.Context, SubAgentRun, string, jobs.SubAgentParams) (SubAgentResult, error) {
			return SubAgentResult{Text: report}, nil
		},
		BackgroundJobs: bg,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.RetainedResultID == "" {
		t.Fatal("a shared-lane report past the head window must be retained")
	}
	env := out.Envelope()
	if env.Status != EnvelopeStatusShared {
		t.Errorf("status = %q, want %q", env.Status, EnvelopeStatusShared)
	}
	if !strings.Contains(env.Result, "subagent_jobs status") || !strings.Contains(env.Result, out.RetainedResultID) {
		t.Errorf("the marker must name the jobs route; got:\n%s", tailOf(env.Result, 300))
	}
	if env.ResultTotalBytes != len(report) {
		t.Errorf("result_total_bytes = %d, want %d", env.ResultTotalBytes, len(report))
	}
	if got := pageAll(t, bg, out.RetainedResultID, 7001); got != report {
		t.Fatalf("paged bytes (%d) do not reproduce the %d-byte report", len(got), len(report))
	}
}

// TestReportAndSharedLanes_NoRegistryCarriesReportWhole pins the qualifier the
// tool docs state (PR #657 review finding 2): retention on these two lanes is a
// fact about the session's jobs registry, and a dispatch built without one — a
// hand-constructed tool, a test harness — retains nothing.
//
// What it must NOT do is leave the caller holding a truncated report with
// nowhere to go. Retention is what buys the head-plus-route shape, so with no
// copy to page the envelope carries the report whole: nothing is withheld, no
// marker is written, and no `subagent_jobs status` route is named for a record
// that does not exist. The report-lane case runs under a max_tokens stop so the
// recovery advice is covered too — it appends the paging route only when an id
// was retained.
func TestReportAndSharedLanes_NoRegistryCarriesReportWhole(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	report := bigReport("no-registry")

	for _, tc := range []struct {
		name string
		run  func(t *testing.T) DispatchResult
	}{
		{
			name: "report lane",
			run: func(t *testing.T) DispatchResult {
				rt := reportLaneRuntime(t, fx, repo, rootID, report, jobs.SubAgentStop{FinishReason: "length"})
				out, err := Run(context.Background(), DispatchRequest{
					Description: "no registry",
					Prompt:      "do the work",
					Lane:        LaneReport,
					Params:      jobs.SubAgentParams{Role: "review-role"},
					Timeout:     30 * time.Second,
					Runner:      rt.Runner,
					Retained:    &rt,
					// BackgroundJobs is nil: this session has no jobs registry.
				})
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return out
			},
		},
		{
			name: "shared lane",
			run: func(t *testing.T) DispatchResult {
				out, err := Run(context.Background(), DispatchRequest{
					Description: "no registry",
					Prompt:      "do the work",
					Lane:        LaneShared,
					Params:      jobs.SubAgentParams{Role: "review-role"},
					Timeout:     30 * time.Second,
					Runner: func(context.Context, SubAgentRun, string, jobs.SubAgentParams) (SubAgentResult, error) {
						return SubAgentResult{Text: report}, nil
					},
				})
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return out
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := tc.run(t)
			if out.RetainedResultID != "" {
				t.Fatalf("no registry, so nothing can be retained; got id %q", out.RetainedResultID)
			}
			env := out.Envelope()
			if env.Result != report {
				t.Fatalf("result = %d bytes, want the %d-byte report verbatim: with no copy to page, nothing is withheld",
					len(env.Result), len(report))
			}
			for _, unwanted := range []string{"[report truncated", "subagent_jobs status", "not retained"} {
				if strings.Contains(env.Result, unwanted) {
					t.Errorf("the envelope must not carry %q — nothing was withheld and there is no route; got:\n%s",
						unwanted, tailOf(env.Result, 300))
				}
			}
			if env.ResultTotalBytes != 0 || env.ResultLimit != 0 || env.ResultNextOffset != 0 {
				t.Errorf("an unretained report pages nothing, so it must carry no paging fields: %+v", env)
			}
			if env.Recovery != nil && strings.Contains(env.Recovery.Recommended, "subagent_jobs") {
				t.Errorf("recovery must not name a jobs route that cannot serve it: %q", env.Recovery.Recommended)
			}
		})
	}
}

// TestReportAndSharedLanes_MaxTokensStopIsPartialNotCompleted pins R2 on both
// lanes: the generator stopped at the provider's output token limit, so the
// envelope says partial with the real stop reason and never claims completion.
func TestReportAndSharedLanes_MaxTokensStopIsPartialNotCompleted(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	// The incident's shape: text that ends mid-sentence, no error.
	fragment := "the review found three issues, the third of which is in mergeInto (plain union) — for"
	cut := jobs.SubAgentStop{FinishReason: "length"}

	for _, tc := range []struct {
		name  string
		run   func(t *testing.T, bg *jobs.BackgroundJobs) DispatchResult
		lane  string
		world bool
	}{
		{
			name: "report lane",
			lane: EnvelopeStatusReport,
			run: func(t *testing.T, bg *jobs.BackgroundJobs) DispatchResult {
				rt := reportLaneRuntime(t, fx, repo, rootID, fragment, cut)
				out, err := Run(context.Background(), DispatchRequest{
					Prompt: "do the work", Lane: LaneReport,
					Params:  jobs.SubAgentParams{Role: "review-role"},
					Timeout: 30 * time.Second, Runner: rt.Runner, Retained: &rt,
					BackgroundJobs: bg,
				})
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return out
			},
			world: true,
		},
		{
			name: "shared lane",
			lane: EnvelopeStatusShared,
			run: func(t *testing.T, _ *jobs.BackgroundJobs) DispatchResult {
				out, err := Run(context.Background(), DispatchRequest{
					Prompt: "do the work", Lane: LaneShared,
					Params:  jobs.SubAgentParams{Role: "review-role"},
					Timeout: 30 * time.Second,
					Runner: func(_ context.Context, _ SubAgentRun, _ string, _ jobs.SubAgentParams) (SubAgentResult, error) {
						return SubAgentResult{Text: fragment, Stop: cut}, nil
					},
				})
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return out
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bg := jobs.NewBackgroundJobs()
			t.Cleanup(bg.Close)
			out := tc.run(t, bg)
			env := out.Envelope()
			if env.Status != tc.lane {
				t.Errorf("status = %q, want %q", env.Status, tc.lane)
			}
			if env.StopReason != "max_tokens" {
				t.Errorf("stop_reason = %q, want max_tokens", env.StopReason)
			}
			if !env.Partial {
				t.Error("a report cut at max_tokens must be partial")
			}
			if env.Status == EnvelopeStatusCompleted || env.StopReason == "completed" {
				t.Errorf("a fragment must never be stamped completed: %+v", env)
			}
			if env.FailureClass != FailureClassConfiguration {
				t.Errorf("failure_class = %q, want %q: nothing was sealed to continue",
					env.FailureClass, FailureClassConfiguration)
			}
			if env.Recovery == nil || !env.Recovery.Retryable {
				t.Fatalf("recovery = %+v, want retryable advice naming a complete re-dispatch", env.Recovery)
			}
			if strings.Contains(env.Recovery.Recommended, "proposal") {
				t.Errorf("advice must not point at a proposal this lane never sealed: %q", env.Recovery.Recommended)
			}
			if env.Result != fragment {
				t.Errorf("result = %q, want the fragment verbatim", env.Result)
			}
		})
	}
}

// TestReportLane_ShortReportIsVerbatimWithNoPagingRoute keeps the existing
// setReport contract: a report that fits the head window is carried verbatim,
// adds no paging fields, and registers nothing to page.
func TestReportLane_ShortReportIsVerbatimWithNoPagingRoute(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	report := "short report: ship it."
	bg := jobs.NewBackgroundJobs()
	t.Cleanup(bg.Close)
	rt := reportLaneRuntime(t, fx, repo, rootID, report, jobs.SubAgentStop{})

	out, err := Run(context.Background(), DispatchRequest{
		Prompt: "do the work", Lane: LaneReport,
		Params:  jobs.SubAgentParams{Role: "review-role"},
		Timeout: 30 * time.Second, Runner: rt.Runner, Retained: &rt,
		BackgroundJobs: bg,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	env := out.Envelope()
	if env.Result != report {
		t.Errorf("result = %q, want the report verbatim", env.Result)
	}
	if env.ResultTotalBytes != 0 || env.ResultLimit != 0 || env.ResultNextOffset != 0 {
		t.Errorf("a short report must add no paging fields: %+v", env)
	}
	if out.RetainedResultID != "" || len(bg.List()) != 0 {
		t.Errorf("a short report has no tail to retrieve, so nothing should be retained (id %q, %d records)",
			out.RetainedResultID, len(bg.List()))
	}
}

// retainStore is the narrow jobs.Store seam with no SQLite behind it, so the
// durability test says what it claims: the retained text survives a registry
// rebuilt from the store, not merely the manager instance that kept it.
type retainStore struct {
	mu   sync.Mutex
	rows map[string]jobs.StoredJob
}

func newRetainStore() *retainStore {
	return &retainStore{rows: map[string]jobs.StoredJob{}}
}

func (s *retainStore) SaveFinished(_ string, job jobs.StoredJob) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[job.ID] = job
	return nil
}

func (s *retainStore) ListFinished(string) ([]jobs.StoredJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]jobs.StoredJob, 0, len(s.rows))
	for _, row := range s.rows {
		out = append(out, row)
	}
	return out, nil
}

func (s *retainStore) DeleteFinished(_, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.rows, id)
	return nil
}

func (s *retainStore) MarkDelivered(_, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	row := s.rows[id]
	row.Delivered = true
	s.rows[id] = row
	return nil
}

// TestReportLane_RetainedReportSurvivesRegistryRehydration pins the durability
// the route implicitly claims: the same job id pages the same bytes after a
// restart rebuilt the registry from the store.
func TestReportLane_RetainedReportSurvivesRegistryRehydration(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	report := bigReport("durable")
	store := newRetainStore()
	bg := jobs.NewSessionBackgroundJobs("sess-1", store)
	t.Cleanup(bg.Close)
	rt := reportLaneRuntime(t, fx, repo, rootID, report, jobs.SubAgentStop{})

	out, err := Run(context.Background(), DispatchRequest{
		Prompt: "do the work", Lane: LaneReport,
		Params:  jobs.SubAgentParams{Role: "review-role"},
		Timeout: 30 * time.Second, Runner: rt.Runner, Retained: &rt,
		BackgroundJobs: bg,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.RetainedResultID == "" {
		t.Fatal("nothing was retained, so there is no route to test")
	}

	restored := jobs.NewSessionBackgroundJobs("sess-1", store)
	t.Cleanup(restored.Close)
	if err := restored.Rehydrate(context.Background()); err != nil {
		t.Fatalf("rehydrate: %v", err)
	}
	if _, ok := restored.Status(out.RetainedResultID); !ok {
		t.Fatalf("retained record %q did not survive rehydration", out.RetainedResultID)
	}
	if got := pageAll(t, restored, out.RetainedResultID, 11_000); got != report {
		t.Fatalf("pages after rehydration (%d bytes) do not reproduce the %d-byte report", len(got), len(report))
	}
}

// sessionFallbackReportRuntime is the degraded-path fixture: an auto report
// resolves to a per-dispatch container that cannot be opened, so the dispatch
// steps down into the session container and its body runs unretained there
// (sessionContainerFallback).
func sessionFallbackReportRuntime(t *testing.T, fx *sessionFixtures, repo, rootID string, runner TaskRunner) RetainedRuntime {
	t.Helper()
	rt := containerReportRuntime(t, fx, repo, rootID, t.TempDir(), runner, "auto", nil)
	rt.DispatchWorlds.SessionSandbox = &substrate.SessionSandbox{}
	return rt
}

// TestReportLane_SessionContainerFallbackMaxTokensIsPartialNotCompleted pins R2
// on the degraded path too: the session-container fallback installs the
// runner's typed-stop sink, so a report the provider cut at its output token
// limit is a fragment there as well — never a completed run (PR #657 review).
func TestReportLane_SessionContainerFallbackMaxTokensIsPartialNotCompleted(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	fragment := "the review found three issues, the third of which is in mergeInto (plain union) — for"
	cut := jobs.SubAgentStop{FinishReason: "length"}
	var calls int
	run := func(_ context.Context, _ SubAgentRun, _ string, _ SubAgentParams) (SubAgentResult, error) {
		calls++
		return SubAgentResult{Text: fragment, Stop: cut}, nil
	}
	bg := jobs.NewBackgroundJobs()
	t.Cleanup(bg.Close)
	rt := sessionFallbackReportRuntime(t, fx, repo, rootID, run)

	out, err := Run(context.Background(), DispatchRequest{
		Prompt: "do the work", Lane: LaneReport,
		Params:  jobs.SubAgentParams{Role: "review-role"},
		Timeout: 30 * time.Second, Runner: rt.Runner, Retained: &rt,
		BackgroundJobs: bg,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if calls != 1 {
		t.Fatalf("runner called %d times, want 1 (the fallback attempt)", calls)
	}
	if !out.MutableWorld {
		t.Error("the session-container fallback must still report a mutable world")
	}
	env := out.Envelope()
	if env.Status != EnvelopeStatusReport {
		t.Errorf("status = %q, want %q", env.Status, EnvelopeStatusReport)
	}
	if env.StopReason != "max_tokens" {
		t.Errorf("stop_reason = %q, want max_tokens: the fallback must read the runner's typed stop", env.StopReason)
	}
	if !env.Partial {
		t.Error("a report cut at max_tokens must be partial on the fallback path too")
	}
	if env.Status == EnvelopeStatusCompleted || env.StopReason == "completed" {
		t.Errorf("a fragment must never be stamped completed: %+v", env)
	}
	if env.Recovery == nil || !env.Recovery.Retryable {
		t.Fatalf("recovery = %+v, want retryable advice naming a complete re-dispatch", env.Recovery)
	}
	// The degradation facts are unchanged: the fallback still says which world
	// the body actually ran in.
	for _, want := range []string{fragment, "dispatch world degraded"} {
		if !strings.Contains(env.Result, want) {
			t.Errorf("result must carry %q; got:\n%s", want, env.Result)
		}
	}
}

// TestSessionContainerFallback_TypedStopReachesErrorReturn pins the fallback's
// other body return: an error keeps its own classification at the dispatch
// boundary, but the runner's typed stop still reaches the result with the same
// precedence the retained body applies (a budget end can surface as a nil or a
// non-nil error).
func TestSessionContainerFallback_TypedStopReachesErrorReturn(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	run := func(_ context.Context, _ SubAgentRun, _ string, _ SubAgentParams) (SubAgentResult, error) {
		return SubAgentResult{Stop: jobs.SubAgentStop{TurnBudgetExhausted: true}}, errors.New("provider exploded")
	}
	rt := sessionFallbackReportRuntime(t, fx, repo, rootID, run)

	res, err := startRetainedRun(context.Background(), context.Background(), rt, "do the work",
		jobs.SubAgentParams{Role: "review-role"}, 30*time.Second, 30*time.Second, true, SubAgentRun{})
	if err == nil {
		t.Fatal("the body's error must still be returned")
	}
	if !res.SessionFallback {
		t.Error("the fallback fact must ride the error return too")
	}
	if res.StopReason != "turn_budget" {
		t.Errorf("stop_reason = %q, want turn_budget: the runner's typed stop must reach the fallback result", res.StopReason)
	}
}
