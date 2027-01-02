package dispatch

// report_continue_test.go covers D-lite report-native continuation (yaah-szyp):
// a report dispatch that stops early keeps its conversation, the envelope names
// it, and continue_from reseeds that conversation on a fresh world instead of
// paying for the same exploration twice.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/types"
)

// setContinueRoles installs the role registry the continue_from role gate
// reads, with one report-output role and one proposal-output role, and RETURNS
// it for the test's RetainedRuntime to carry as RoleRegistry (yaah-1000): the
// gate resolves a role's output contract from the session's own registry, so a
// test that expects a continuation to be allowed has to declare a profile — an
// unregistered role resolves to the zero profile (proposal) and is refused.
// The process-wide install is only for the assertions that still read it.
func setContinueRoles(t *testing.T) *subagent.RoleRegistry {
	t.Helper()
	reg := subagent.NewRoleRegistry()
	if err := reg.LoadBytes(map[string][]byte{
		"report-role.md":   []byte("---\noutput: report\ntools: [read, bash]\n---\nbody"),
		"proposal-role.md": []byte("---\ntools: [read, write]\n---\nbody"),
	}); err != nil {
		t.Fatalf("load role registry: %v", err)
	}
	prev := subagent.DefaultRegistry()
	subagent.SetDefaultRoleRegistry(reg)
	t.Cleanup(func() { subagent.SetDefaultRoleRegistry(prev) })
	return reg
}

// persistTestTranscript writes a durable attempt transcript exactly as the
// report lane does and returns its fact id.
func persistTestTranscript(t *testing.T, fx *sessionFixtures, rootID string, attempt string, messages []types.Message) string {
	t.Helper()
	data, err := json.Marshal(messages)
	if err != nil {
		t.Fatalf("marshal transcript: %v", err)
	}
	id, perr := fx.mgr.PersistAttemptTranscript(context.Background(), attempt, rootID, data)
	if perr != nil {
		t.Fatalf("persist attempt transcript: %v", perr)
	}
	if id == "" {
		t.Fatal("persist attempt transcript returned no fact id")
	}
	return id
}

// dispatchErr normalises a dispatch outcome to the error a caller reads: a
// refusal that returns before the attempt loop is a Go error, while one that
// fails inside a lane is the classified envelope's error.
func dispatchErr(res DispatchResult, err error) error {
	if err != nil {
		return err
	}
	return res.Err
}

// TestReportLane_TimeoutPersistsTranscript pins item 1 and 2 of yaah-szyp: a
// report dispatch that hits its wall-clock budget keeps the conversation it had
// captured, the envelope names the durable transcript, and the recovery advice
// points at the continuation route instead of telling the caller to start over.
func TestReportLane_TimeoutPersistsTranscript(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	seed := []types.Message{
		types.SystemMsg("analyst sys"),
		types.UserMsg("review the thing"),
		types.AssistantMsg("gathering findings", nil),
	}
	rt := RetainedRuntime{
		Runner: func(ctx context.Context, _ SubAgentRun, _ string, _ SubAgentParams) (SubAgentResult, error) {
			<-ctx.Done()
			return SubAgentResult{Text: "partial findings", Transcript: seed}, ctx.Err()
		},
		RepoPath:     repo,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		Proposals:    NewProposalRegistry(),
		Transcripts:  NewTraceTranscriptSource(fx.store),
	}

	out, err := Run(context.Background(), DispatchRequest{
		Prompt:   "review the thing",
		Lane:     LaneReport,
		Params:   jobs.SubAgentParams{Role: "review-role"},
		Timeout:  60 * time.Millisecond,
		Runner:   rt.Runner,
		Retained: &rt,
	})
	if err != nil {
		t.Fatalf("report timeout must classify, not error out: %v", err)
	}
	if out.Status != DispatchTimedOut {
		t.Fatalf("status = %q, want %q", out.Status, DispatchTimedOut)
	}
	env := out.Envelope()
	if env.TranscriptID == "" {
		t.Fatalf("a timed-out report dispatch must name its durable transcript: %+v", env)
	}
	if env.TranscriptOmitted {
		t.Error("a small transcript must not be reported as omitted")
	}
	if env.Recovery == nil || !strings.Contains(env.Recovery.Recommended, "continue_from") {
		t.Errorf("timeout recovery must name the continuation route, got %+v", env.Recovery)
	}
	if !strings.Contains(env.Recovery.Recommended, env.TranscriptID) {
		t.Errorf("recovery must name the transcript id %q, got %q", env.TranscriptID, env.Recovery.Recommended)
	}

	// The fact is readable through the same seam continue_from uses, and it is
	// the conversation the body captured — not a truncation of it.
	data, lerr := NewTraceTranscriptSource(fx.store).LoadAttemptTranscript(context.Background(), env.TranscriptID)
	if lerr != nil {
		t.Fatalf("load attempt transcript: %v", lerr)
	}
	var got []types.Message
	if uerr := json.Unmarshal(data, &got); uerr != nil {
		t.Fatalf("decode transcript: %v", uerr)
	}
	if !reflect.DeepEqual(got, seed) {
		t.Errorf("durable transcript = %+v, want %+v", got, seed)
	}
}

// TestReportLane_OversizedTranscriptIsOmitted pins the honest half: a
// conversation over the durable cap is DROPPED, not truncated, the envelope
// says so, and there is therefore no id to continue.
func TestReportLane_OversizedTranscriptIsOmitted(t *testing.T) {
	reg := setContinueRoles(t)
	fx, repo, rootID := newSessionFixtures(t)
	big := []types.Message{types.UserMsg(strings.Repeat("x", maxDurableTranscriptBytes+1024))}
	rt := RetainedRuntime{
		Runner: func(_ context.Context, _ SubAgentRun, _ string, _ SubAgentParams) (SubAgentResult, error) {
			return SubAgentResult{Transcript: big}, errors.New("provider blew up")
		},
		RepoPath:     repo,
		RoleRegistry: reg,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		Proposals:    NewProposalRegistry(),
		Transcripts:  NewTraceTranscriptSource(fx.store),
	}

	out, err := Run(context.Background(), DispatchRequest{
		Prompt:   "review the thing",
		Lane:     LaneReport,
		Params:   jobs.SubAgentParams{Role: "report-role"},
		Timeout:  5 * time.Second,
		Runner:   rt.Runner,
		Retained: &rt,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	env := out.Envelope()
	if !env.TranscriptOmitted {
		t.Fatalf("an over-cap transcript must be reported omitted: %+v", env)
	}
	if env.TranscriptID != "" {
		t.Errorf("an omitted transcript must not name an id, got %q", env.TranscriptID)
	}
	if env.Recovery == nil || !strings.Contains(env.Recovery.Recommended, "too large to retain") {
		t.Errorf("recovery must say plainly that nothing was kept, got %+v", env.Recovery)
	}

	// Nothing was persisted, so a continuation has nothing to reseed from: the
	// refusal names the id the caller passed and fails closed.
	res2, cerr := Run(context.Background(), DispatchRequest{
		Prompt:   "review the thing",
		Lane:     LaneReport,
		Params:   jobs.SubAgentParams{Role: "report-role", ContinueFrom: "attempt-that-was-omitted"},
		Timeout:  5 * time.Second,
		Runner:   rt.Runner,
		Retained: &rt,
	})
	if got := dispatchErr(res2, cerr); got == nil || !strings.Contains(got.Error(), "attempt-that-was-omitted") {
		t.Fatalf("continue_from of an omitted transcript must refuse and name the id, got %v", got)
	}
}

// TestContinueFrom_ReseedsConversationAndReports pins item 4: the continuation
// re-enters the report lane with the retained conversation, on a fresh world at
// the parent's current tree, and returns a NORMAL report envelope.
func TestContinueFrom_ReseedsConversationAndReports(t *testing.T) {
	reg := setContinueRoles(t)
	fx, repo, rootID := newSessionFixtures(t)
	seed := []types.Message{
		types.SystemMsg("report sys"),
		types.UserMsg("review the thing"),
		types.AssistantMsg("half of the findings", nil),
	}
	transcriptID := persistTestTranscript(t, fx, rootID, "attempt-continue", seed)

	var gotSeed []types.Message
	var gotPrompt, gotWorkdir string
	rt := RetainedRuntime{
		Runner: func(_ context.Context, _ SubAgentRun, prompt string, sp SubAgentParams) (SubAgentResult, error) {
			gotSeed, gotPrompt, gotWorkdir = sp.SeedMessages, prompt, sp.Workdir
			return SubAgentResult{Text: "FINAL REPORT"}, nil
		},
		RepoPath:     repo,
		RoleRegistry: reg,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		Proposals:    NewProposalRegistry(),
		Transcripts:  NewTraceTranscriptSource(fx.store),
	}

	out, err := Run(context.Background(), DispatchRequest{
		// The prompt is replaced by the wrap-up ask: a continuation must not
		// re-send the original brief and start over.
		Prompt:   "review the thing",
		Lane:     LaneReport,
		Params:   jobs.SubAgentParams{Role: "report-role", ContinueFrom: transcriptID},
		Timeout:  5 * time.Second,
		Runner:   rt.Runner,
		Retained: &rt,
	})
	if err != nil {
		t.Fatalf("continue_from: %v", err)
	}
	env := out.Envelope()
	if out.Status != DispatchCompleted {
		t.Fatalf("status = %q, want completed (%+v)", out.Status, env)
	}
	if env.Result != "FINAL REPORT" {
		t.Errorf("continuation must return a normal report, got %q", env.Result)
	}
	if env.StopReason != "completed" {
		t.Errorf("stop_reason = %q, want completed", env.StopReason)
	}
	if !reflect.DeepEqual(gotSeed, seed) {
		t.Errorf("seeded conversation = %+v, want %+v", gotSeed, seed)
	}
	if !strings.Contains(gotPrompt, "SUPERVISOR: the previous attempt hit its wall-clock budget") {
		t.Errorf("continuation prompt must ask for the wrap-up report, got %q", gotPrompt)
	}
	if !strings.Contains(gotPrompt, "WORKSPACE:") {
		t.Errorf("a reseeded run must name the live workspace root, got %q", gotPrompt)
	}
	// The world is a fresh worktree at the parent's tree, torn down again.
	if gotWorkdir == "" || gotWorkdir == repo {
		t.Fatalf("a continuation must run in its own worktree, got %q", gotWorkdir)
	}
	if _, serr := os.Stat(gotWorkdir); !os.IsNotExist(serr) {
		t.Errorf("the continuation worktree must be torn down (stat err=%v)", serr)
	}
	// The caveat a reader must not have to infer.
	found := false
	for _, w := range env.Warnings {
		if strings.Contains(w, "continued from transcript "+transcriptID) {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings must disclose that only the conversation carried over, got %v", env.Warnings)
	}

	// Consume-once: the same transcript cannot be continued twice in a session.
	res2, err2 := Run(context.Background(), DispatchRequest{
		Prompt:   "review the thing",
		Lane:     LaneReport,
		Params:   jobs.SubAgentParams{Role: "report-role", ContinueFrom: transcriptID},
		Timeout:  5 * time.Second,
		Runner:   rt.Runner,
		Retained: &rt,
	})
	if got := dispatchErr(res2, err2); got == nil || !strings.Contains(got.Error(), "already been continued") {
		t.Fatalf("a spent transcript must refuse a second continuation, got %v", got)
	}
}

// TestContinueFrom_NonReportRoleRefuses pins item 3's role guard: the
// continuation route is for roles whose deliverable is a report.
func TestContinueFrom_NonReportRoleRefuses(t *testing.T) {
	reg := setContinueRoles(t)
	fx, repo, rootID := newSessionFixtures(t)
	transcriptID := persistTestTranscript(t, fx, rootID, "attempt-role", []types.Message{types.UserMsg("go")})

	rt := RetainedRuntime{
		Runner: func(context.Context, SubAgentRun, string, SubAgentParams) (SubAgentResult, error) {
			t.Error("a refused continuation must not run the body")
			return SubAgentResult{}, nil
		},
		RepoPath:     repo,
		RoleRegistry: reg,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		Proposals:    NewProposalRegistry(),
		Transcripts:  NewTraceTranscriptSource(fx.store),
	}

	out, err := Run(context.Background(), DispatchRequest{
		Prompt:   "go",
		Lane:     LaneReport,
		Params:   jobs.SubAgentParams{Role: "proposal-role", ContinueFrom: transcriptID},
		Timeout:  5 * time.Second,
		Runner:   rt.Runner,
		Retained: &rt,
	})
	if err == nil {
		if out.Status != DispatchFailed {
			t.Fatalf("status = %q, want a refusal", out.Status)
		}
		err = out.Err
	}
	if err == nil || !strings.Contains(err.Error(), "report-output role") {
		t.Fatalf("a proposal-output role must be refused with an honest reason, got %v", err)
	}
}

// TestContinueFrom_RefusesWorkspaceBasis pins the mutual exclusion: a
// continuation carries a conversation and no workspace basis, so combining it
// with seed_from (or base_ref) is refused at the dispatch boundary, before any
// world exists.
func TestContinueFrom_RefusesWorkspaceBasis(t *testing.T) {
	reg := setContinueRoles(t)
	rt := RetainedRuntime{
		Runner: func(context.Context, SubAgentRun, string, SubAgentParams) (SubAgentResult, error) {
			return SubAgentResult{}, nil
		},
		Proposals: NewProposalRegistry(),

		RoleRegistry: reg,
	}

	tests := []struct {
		name   string
		params jobs.SubAgentParams
		want   []string
	}{
		{
			name:   "seed_from",
			params: jobs.SubAgentParams{Role: "report-role", ContinueFrom: "attempt-1", SeedFrom: "proposal:1"},
			want:   []string{"continue_from", "seed_from"},
		},
		{
			name:   "base_ref",
			params: jobs.SubAgentParams{Role: "report-role", ContinueFrom: "attempt-1", BaseRef: "side"},
			want:   []string{"continue_from", "base_ref"},
		},
		{
			name:   "seed_mode",
			params: jobs.SubAgentParams{Role: "report-role", ContinueFrom: "attempt-1", SeedMode: jobs.SeedModeConversation},
			want:   []string{"continue_from", "seed_mode"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Run(context.Background(), DispatchRequest{
				Prompt:   "go",
				Lane:     LaneReport,
				Params:   tc.params,
				Timeout:  time.Second,
				Retained: &rt,
			})
			if err == nil {
				t.Fatalf("continue_from + %s must be refused", tc.name)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal should name %q, got %v", want, err)
				}
			}
		})
	}
}

// TestContinueFrom_ConcurrentClaimRefuses pins item 5: two callers cannot
// reseed one transcript at the same time, so a transcript produces at most one
// report per continuation.
func TestContinueFrom_ConcurrentClaimRefuses(t *testing.T) {
	reg := setContinueRoles(t)
	fx, repo, rootID := newSessionFixtures(t)
	transcriptID := persistTestTranscript(t, fx, rootID, "attempt-claim", []types.Message{types.UserMsg("go")})

	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	rt := RetainedRuntime{
		Runner: func(context.Context, SubAgentRun, string, SubAgentParams) (SubAgentResult, error) {
			once.Do(func() { close(entered) })
			<-release
			return SubAgentResult{Text: "FIRST REPORT"}, nil
		},
		RepoPath:     repo,
		RoleRegistry: reg,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		Proposals:    NewProposalRegistry(),
		Transcripts:  NewTraceTranscriptSource(fx.store),
	}

	type outcome struct {
		res DispatchResult
		err error
	}
	first := make(chan outcome, 1)
	go func() {
		res, err := Run(context.Background(), DispatchRequest{
			Prompt:   "go",
			Lane:     LaneReport,
			Params:   jobs.SubAgentParams{Role: "report-role", ContinueFrom: transcriptID},
			Timeout:  10 * time.Second,
			Runner:   rt.Runner,
			Retained: &rt,
		})
		first <- outcome{res: res, err: err}
	}()
	// Once the first continuation is inside its body, its claim is held.
	<-entered

	secondRes, secondErr := Run(context.Background(), DispatchRequest{
		Prompt:   "go",
		Lane:     LaneReport,
		Params:   jobs.SubAgentParams{Role: "report-role", ContinueFrom: transcriptID},
		Timeout:  10 * time.Second,
		Runner:   rt.Runner,
		Retained: &rt,
	})
	close(release)
	got := <-first

	if err := dispatchErr(secondRes, secondErr); err == nil || !strings.Contains(err.Error(), "already in progress") {
		t.Errorf("the second concurrent continuation must be refused, got %v", err)
	}
	if got.err != nil {
		t.Fatalf("the first continuation must complete: %v", got.err)
	}
	if got.res.Envelope().Result != "FIRST REPORT" {
		t.Errorf("first continuation result = %q", got.res.Envelope().Result)
	}
}
