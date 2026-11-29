package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/types"
)

// recordedLoopPreambles are the assistant preambles from the 2026-10-26
// incident loop (session sess-1793068719220085309, PR #597 review rounds) —
// the exact shape this detector exists for: paraphrased re-announcements,
// each followed by read-only tool calls.
var recordedLoopPreambles = []string{
	"The review bot (kilo-code-bot) found **4 issues: 1 warning + 3 suggestions**. Let me verify each against the actual code before judging:",
	"The review has **1 warning + 3 suggestions**. Checking each against the code — all four look real. Let me confirm the exact code paths and the test helpers before fixing:",
	"All four findings are real. Verifying the remaining code paths and the test setup before fixing:",
	"All four findings verified as real. Reading the two report-lane tests and the construction sites before fixing:",
	"All four findings are real and actionable. Let me read the test helpers to plan the fixes precisely:",
	"All four findings verified as real. Now implementing the fixes. First, checking the envelope field naming for consistency:",
	"All four findings are legitimate. Fixing them now. First, checking the wiring construction and the delegate background test to complete the picture:",
	"All four findings are legitimate — let me verify the envelope's worktree field naming before fixing:",
	"All four findings verified as real code paths. Implementing the fixes now. Grabbing the exact current text of the edit regions:",
	"All four findings are legitimate. Implementing fixes now — first the exact classifyRunnerResult return statements (finding 1 hinges on them):",
	"All four findings confirmed real. Now implementing the fixes. Checking the bodyErr declaration first (fix 1 needs to reassign it):",
	"Now I have the full picture. Two quick reads to nail down the helper and the code between the body run and the report block:",
}

// loopTurn feeds one incident turn through the middleware: model preamble,
// then a batch of read-only tool results (the incident's shape).
func loopTurn(t *testing.T, m *IntentLoopMiddleware, preamble string) (*Step, error) {
	t.Helper()
	return loopTurnWith(t, m, preamble, []ToolResult{
		{Name: "bash", Args: `{"command":"gh pr view 597 --json comments"}`, Result: "comment batch"},
		{Name: "bash", Args: `{"command":"sed -n '1,40p' internal/tools/retained.go"}`, Result: "file body"},
	})
}

// loopTurnWith is loopTurn with caller-supplied tool results, for replaying
// the turn where the model finally mutates a file.
func loopTurnWith(t *testing.T, m *IntentLoopMiddleware, preamble string, results []ToolResult) (*Step, error) {
	t.Helper()
	step := &Step{Messages: []types.Message{types.SystemMsg("sys")}}
	msg := &types.Message{Role: "assistant", Content: preamble}
	step, err := m.PostModel(context.Background(), msg, step)
	if err != nil {
		t.Fatalf("PostModel: %v", err)
	}
	step, err = m.PostTool(context.Background(), results, step)
	return step, err
}

// TestIntentLoop_SteersThenHaltsTheRecordedLoop replays the real incident
// preambles: by the steer threshold the model is told to act, and by the
// halt threshold the run ends instead of burning another hour.
func TestIntentLoop_SteersThenHaltsTheRecordedLoop(t *testing.T) {
	m := NewIntentLoopMiddleware(4, 8)

	sawSteer := false
	halted := false
	for i, preamble := range recordedLoopPreambles {
		step, err := loopTurn(t, m, preamble)
		if err != nil {
			if !errors.Is(err, IntentLoopError{}) {
				t.Fatalf("turn %d: unexpected error %v", i, err)
			}
			halted = true
			if i+1 < 8 {
				t.Fatalf("halted at turn %d, want >= 8", i+1)
			}
			break
		}
		// PrepareStep is where steering lands.
		prep, prepErr := m.PrepareStep(context.Background(), step)
		if prepErr != nil {
			if !errors.Is(prepErr, IntentLoopError{}) {
				t.Fatalf("turn %d: unexpected prepare error %v", i, prepErr)
			}
			halted = true
			if i+1 < 8 {
				t.Fatalf("halted at turn %d, want >= 8", i+1)
			}
			break
		}
		for _, msg := range prep.Messages {
			if strings.Contains(msg.Content, "[STEER]") && strings.Contains(msg.Content, "re-announced the same plan") {
				sawSteer = true
			}
		}
	}
	if !sawSteer {
		t.Error("the recorded loop never produced a steer message")
	}
	if !halted {
		t.Error("the recorded loop ran past the halt threshold without halting")
	}
}

// TestIntentLoop_MutationResets: a successful edit is progress — the streak
// (and the anchor) reset, so a long but productive session never trips.
func TestIntentLoop_MutationResets(t *testing.T) {
	m := NewIntentLoopMiddleware(4, 8)

	for i := 0; i < 3; i++ {
		if _, err := loopTurn(t, m, recordedLoopPreambles[2]); err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
	}
	// A successful edit.
	step := &Step{}
	if _, err := m.PostTool(context.Background(), []ToolResult{
		{Name: "edit", Args: `{"filePath":"x.go"}`, Result: "Replaced 1 occurrence(s)"},
	}, step); err != nil {
		t.Fatalf("PostTool: %v", err)
	}
	if m.streak != 0 {
		t.Errorf("streak = %d after a successful mutation, want 0", m.streak)
	}
}

// TestIntentLoop_UnrelatedPreamblesDoNotChain: healthy turns with different
// plans must never accumulate a streak.
func TestIntentLoop_UnrelatedPreamblesDoNotChain(t *testing.T) {
	m := NewIntentLoopMiddleware(4, 8)

	preambles := []string{
		"Let me read the failed test output to see which assertion fired.",
		"Now I need to update the configuration docs table for the renamed key.",
		"Next I will run the full test suite before committing anything further.",
		"The config loader needs a validation walk for the new reasoning parameter.",
		"Inspecting the auth middleware to understand how the login fallback resolves.",
		"Running gofmt and staticcheck across the changed packages now.",
	}
	for i, p := range preambles {
		step, err := loopTurn(t, m, p)
		if err != nil {
			t.Fatalf("turn %d halted unexpectedly: %v", i, err)
		}
		prep, err := m.PrepareStep(context.Background(), step)
		if err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
		for _, msg := range prep.Messages {
			if strings.Contains(msg.Content, "[STEER]") {
				t.Fatalf("turn %d steered on unrelated preambles: %q", i, msg.Content)
			}
		}
	}
}

// TestIntentLoop_ShortPreamblesAreIgnored: "Let me read the tests" carries no
// plan; similarity on it is noise.
func TestIntentLoop_ShortPreamblesAreIgnored(t *testing.T) {
	m := NewIntentLoopMiddleware(4, 8)
	for i := 0; i < 10; i++ {
		if _, err := loopTurn(t, m, "Let me read the tests."); err != nil {
			t.Fatalf("short preamble halted a run: %v", err)
		}
	}
	if m.streak != 0 {
		t.Errorf("streak = %d from short preambles, want 0 (ignored)", m.streak)
	}
}

// TestIntentLoop_ProgressClassification: the reset must follow what actually
// advances the plan — a file mutation, or a coordination call (dispatching a
// sub-agent, reading its report, supervising it, inspecting or settling a
// proposal, waiting on external work). A refused settlement or a failed call
// does not reset; a real go_mod add resets, a dry_run does not.
func TestIntentLoop_ProgressClassification(t *testing.T) {
	tests := []struct {
		name     string
		result   ToolResult
		progress bool
	}{
		{"edit", ToolResult{Name: "edit", Args: `{"filePath":"x.go"}`, Result: "ok"}, true},
		{"replace dry-run", ToolResult{Name: "replace", Args: `{"dry_run":true}`, Result: "Would replace"}, false},
		{"proposal list", ToolResult{Name: "proposal", Args: `{"action":"list"}`, Result: "{}"}, true},
		{"proposal select", ToolResult{Name: "proposal", Args: `{"action":"select"}`, Result: "settled"}, true},
		{"proposal apply settled", ToolResult{Name: "proposal", Args: `{"action":"apply"}`, Result: `{"status":"settled"}`}, true},
		{"proposal apply conflict", ToolResult{Name: "proposal", Args: `{"action":"apply"}`, Result: `{"status":"conflict"}`}, false},
		{"proposal apply conflict truncated", ToolResult{Name: "proposal", Args: `{"action":"apply"}`, Result: `{"status":"conflict","conflicts":[{"paths":["` + strings.Repeat("x", 600)}, false},
		{"proposal apply error", ToolResult{Name: "proposal", Args: `{"action":"apply"}`, Result: `{"status":"error"}`}, false},
		{"json_query read", ToolResult{Name: "json_query", Args: `{"action":"query"}`, Result: "[]"}, false},
		{"json_query write", ToolResult{Name: "json_query", Args: `{"action":"write"}`, Result: "ok"}, true},
		{"go_mod list", ToolResult{Name: "go_mod", Args: `{"action":"list"}`, Result: "[]"}, false},
		{"go_mod add dry-run", ToolResult{Name: "go_mod", Args: `{"action":"add","dry_run":true}`, Result: "would run"}, false},
		{"go_mod add", ToolResult{Name: "go_mod", Args: `{"action":"add"}`, Result: "ok"}, true},
		{"git status", ToolResult{Name: "git", Args: `{"action":"status"}`, Result: "clean"}, false},
		{"git commit", ToolResult{Name: "git", Args: `{"action":"commit"}`, Result: "ok"}, true},
		{"plan list", ToolResult{Name: "plan", Args: `{"action":"list"}`, Result: "[]"}, false},
		{"plan create", ToolResult{Name: "plan", Args: `{"action":"create"}`, Result: "ok"}, true},
		{"memory add", ToolResult{Name: "memory_add", Args: `{}`, Result: "ok"}, false},
		{"delegate proposal", ToolResult{Name: "delegate", Args: `{"role":"developer"}`, Result: `{"status":"proposal","proposal_id":"p1"}`}, true},
		{"delegate truncated proposal", ToolResult{Name: "delegate", Args: `{"role":"developer"}`, Result: `{"status":"proposal","proposal_id":"p1","diff":"` + strings.Repeat("x", 30000) + `"}`}, true},
		{"delegate report", ToolResult{Name: "delegate", Args: `{"role":"reviewer"}`, Result: `{"status":"report"}`}, true},
		{"delegate plain report", ToolResult{Name: "delegate", Args: `{"role":"reviewer"}`, Result: "## Report\n\nEverything passed."}, true},
		{"delegate error", ToolResult{Name: "delegate", Args: `{}`, Result: `{"status":"error"}`}, false},
		{"delegate timed out", ToolResult{Name: "delegate", Args: `{}`, Result: `{"error":"timed out","role":"developer","timeout":"600s"}`}, false},
		{"delegate background", ToolResult{Name: "delegate", Args: `{}`, Result: `{"job_id":"j1"}`}, true},
		{"delegate running", ToolResult{Name: "delegate", Args: `{}`, Result: `{"status":"running","job_id":"j1","label":"developer"}`}, true},
		{"delegate seal failed", ToolResult{Name: "delegate", Args: `{}`, Result: `{"status":"seal_failed","seal_error":"push refused"}`}, false},
		{"subagent_jobs report", ToolResult{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1"}`, Result: "## Report\n\nAll checks passed."}, true},
		{"subagent_jobs error", ToolResult{Name: "subagent_jobs", Args: `{"action":"status"}`, Error: errSentinel}, false},
		{"supervise settled", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Result: `{"settled":true}`}, true},
		{"supervise error", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Error: errSentinel}, false},
		{"wait_for matched", ToolResult{Name: "wait_for", Args: `{"kind":"file"}`, Result: "matched"}, true},
		{"wait_for error", ToolResult{Name: "wait_for", Args: `{"kind":"file"}`, Error: errSentinel}, false},
		{"watch list", ToolResult{Name: "watch", Args: `{"action":"list"}`, Result: "[]"}, true},
		{"watch error", ToolResult{Name: "watch", Args: `{"action":"list"}`, Error: errSentinel}, false},
		{"failed edit", ToolResult{Name: "edit", Args: `{}`, Error: errSentinel}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := madeProgress(tt.result); got != tt.progress {
				t.Errorf("madeProgress(%s) = %v, want %v", tt.name, got, tt.progress)
			}
		})
	}
}

var errSentinel = errors.New("tool failed")

// designSettledPreambles are the assistant preambles from the 2026-11-02
// loop (session sess-1793664395632406535): the model re-announced a settled
// design across several read-only turns. Each permutation keeps the same
// leading plan statement but swaps the "next step" tail, which is exactly
// the drift the anchor-only comparison missed.
var designSettledPreambles = []string{
	"Yes — per-provider pricing in the provider model config is the right call, and here's why: the same model can price differently depending on which provider hosts it (official API vs. a proxy vs. a self-hosted endpoint), and the current design can't express that at all.",
	"This is a real feature (config schema + protocol + TUI + tests), so let me map the exact plumbing before writing anything.",
	"The design is confirmed — now let me find the integration points (who calls `SetModel`/`SetConfig`) so pricing rides along with the model names:",
	"Design confirmed. Now let me see the exact call sites where model names enter the TUI so pricing rides along:",
	"Design settled. Let me look at the remaining pieces — `ModelEntry`, the `SetProvider`/`lastProvider` fields in the TUI, and existing tests:",
	"The design is confirmed and I have all the integration points. Implementing now — config schema first:",
}

// TestIntentLoop_DesignSettledLoopIsSteered replays the 2026-11-02 incident:
// the model re-announced a settled design for several read-only turns before
// finally editing. The anchor-only comparison reset on the third
// announcement (0.27 overlap, below the 0.30 threshold); comparing against
// the previous turn as well keeps the streak alive so the steer lands before
// the model acts.
func TestIntentLoop_DesignSettledLoopIsSteered(t *testing.T) {
	m := NewIntentLoopMiddleware(3, 8)

	steerAt := -1
	for i, preamble := range designSettledPreambles {
		results := []ToolResult{
			{Name: "bash", Args: `{"command":"sed -n '1,40p' internal/tools/retained.go"}`, Result: "file body"},
		}
		if i == len(designSettledPreambles)-1 {
			// The final turn is the one that actually edits. PostTool
			// resets the streak on that progress, so a steer that only
			// arrives at this turn would be wiped before PrepareStep —
			// exactly the race this test guards.
			results = []ToolResult{
				{Name: "edit", Args: `{"filePath":"config.go"}`, Result: "Replaced 1 occurrence(s)"},
			}
		}
		step, err := loopTurnWith(t, m, preamble, results)
		if err != nil {
			t.Fatalf("turn %d: unexpected halt: %v", i, err)
		}
		if i == len(designSettledPreambles)-1 && m.streak != 0 {
			t.Fatalf("turn %d: edit did not reset the streak (streak=%d)", i, m.streak)
		}
		prep, err := m.PrepareStep(context.Background(), step)
		if err != nil {
			t.Fatalf("turn %d: PrepareStep: %v", i, err)
		}
		for _, msg := range prep.Messages {
			if strings.Contains(msg.Content, "[STEER]") && steerAt < 0 {
				steerAt = i
			}
		}
	}
	if steerAt < 0 {
		t.Fatal("the design-settled loop never produced a steer")
	}
	// The steer must arrive before the "Implementing now" turn (index 5),
	// i.e. before the model finally changes a file.
	if steerAt >= len(designSettledPreambles)-1 {
		t.Errorf("steer delivered at turn %d, after the model already acted", steerAt)
	}
}

// TestIntentLoop_PreviousTurnKeepsParaphraseDrift: a preamble that scores
// below threshold against the streak anchor but matches the immediately
// preceding turn still extends the streak. This is the 0.27/0.33 pair from
// the 2026-11-02 loop.
func TestIntentLoop_PreviousTurnKeepsParaphraseDrift(t *testing.T) {
	m := NewIntentLoopMiddleware(3, 8)
	preambles := designSettledPreambles[2:5]
	for i, p := range preambles {
		step := &Step{}
		if _, err := m.PostModel(context.Background(), &types.Message{Role: "assistant", Content: p}, step); err != nil {
			t.Fatal(err)
		}
		if want := i + 1; m.streak != want {
			t.Fatalf("turn %d: streak = %d, want %d", i, m.streak, want)
		}
	}
}

// tokenSet builds the token maps sameIntent compares.
func tokenSet(words ...string) map[string]struct{} {
	s := make(map[string]struct{}, len(words))
	for _, w := range words {
		s[w] = struct{}{}
	}
	return s
}

// TestIntentLoop_PrevOnlyDriftIsBounded: consecutive preambles that only
// match their predecessor must not chain indefinitely. The 2026-11-02
// incident needed one prev-only extension; after maxPrevOnlyExtensions the
// streak must reset rather than drift to the halt on a legitimate read-only
// investigation. A return to the anchor refills the allowance.
func TestIntentLoop_PrevOnlyDriftIsBounded(t *testing.T) {
	m := &IntentLoopMiddleware{
		anchor: tokenSet("a", "b", "c", "d", "e", "f"),
		prev:   tokenSet("a", "b", "c", "x", "y", "z"),
		streak: 2,
	}

	drift := []map[string]struct{}{
		tokenSet("x", "y", "z", "u", "v", "w"),
		tokenSet("u", "v", "w", "p", "q", "r"),
		tokenSet("p", "q", "r", "s", "t", "u"),
		tokenSet("s", "t", "u", "m", "n", "o"),
		tokenSet("m", "n", "o", "i", "j", "k"),
		tokenSet("i", "j", "k", "g", "h", "l"),
	}
	for i, tokens := range drift {
		want := i < maxPrevOnlyExtensions
		if got := m.sameIntent(tokens); got != want {
			t.Fatalf("drift turn %d: sameIntent = %v, want %v (prevOnly=%d)", i, got, want, m.prevOnly)
		}
		m.prev = tokens
	}
	if m.prevOnly != maxPrevOnlyExtensions {
		t.Errorf("prevOnly = %d after the bound, want %d", m.prevOnly, maxPrevOnlyExtensions)
	}

	if !m.sameIntent(tokenSet("a", "b", "c", "d", "e", "g")) {
		t.Fatal("a preamble back on the anchor was not recognized")
	}
	if m.prevOnly != 0 {
		t.Errorf("anchor match did not reset prevOnly: %d", m.prevOnly)
	}
}

// TestNewIntentLoopMiddlewareClampsHalt: a halt at or below the steer
// threshold would end the run before the model ever saw the steer.
func TestNewIntentLoopMiddlewareClampsHalt(t *testing.T) {
	m := NewIntentLoopMiddleware(6, 6)
	if m.haltAfter != 7 {
		t.Errorf("haltAfter = %d, want 7 (steer+1)", m.haltAfter)
	}
}

// orchestratorPlan is the plan statement a coordinator re-announces while it
// dispatches, reads reports, supervises, and settles. Every turn appends a
// different tail, so the preambles are near-identical rather than identical —
// the shape this detector exists to catch — and the plan phrase dominates the
// 24-word signature, so the detector definitely chains them (the control
// subtest proves it with read-only bash results).
const orchestratorPlan = "All eight dispatches are live and I am keeping the sub-agent reports coming before settling anything."

// orchestratorPreamble returns turn i's coordinator preamble: the same plan,
// a different next step.
func orchestratorPreamble(i int) string {
	tails := []string{
		"Checking the first report now.",
		"Paging the second sub-agent report now.",
		"Waiting for the third dispatch to settle.",
		"Reading the fourth report page now.",
		"Settling the fifth proposal now.",
		"Supervising the sixth dispatch until it settles.",
		"Watching the seventh dispatch for completion.",
		"Inspecting the eighth proposal now.",
		"Waiting on the review dispatch before reporting back.",
		"Reading the last report page before reporting back.",
	}
	return orchestratorPlan + " " + tails[i%len(tails)]
}

// coordinationResult is the tool result of one coordination turn, cycling the
// whole dispatch pattern: start delegated work, read it, supervise it, settle
// it, block on external work.
func coordinationResult(turn int) []ToolResult {
	calls := [][]ToolResult{
		{{Name: "delegate", Args: `{"role":"developer"}`, Result: `{"status":"proposal","proposal_id":"proposal:1"}`}},
		{{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1"}`, Result: "## Report\n\nAll checks passed."}},
		{{Name: "supervise", Args: `{"wait":"settled"}`, Result: `{"settled":true,"workers":8}`}},
		{{Name: "proposal", Args: `{"action":"list"}`, Result: `{"status":"open","proposals":[{"id":"proposal:1"}]}`}},
		{{Name: "wait_for", Args: `{"kind":"file","path":".scratch/job.done"}`, Result: "matched: .scratch/job.done"}},
		{{Name: "watch", Args: `{"action":"list"}`, Result: "[]"}},
	}
	return calls[turn%len(calls)]
}

// assertNotSteered replays coordinator turns and asserts the detector never
// steers or halts: every turn's tool result is progress, so the streak stays
// at zero however many turns the plan is re-announced.
func assertNotSteered(t *testing.T, steer, halt, turns int, results func(turn int) []ToolResult) {
	t.Helper()
	m := NewIntentLoopMiddleware(steer, halt)
	for i := 0; i < turns; i++ {
		step, err := loopTurnWith(t, m, orchestratorPreamble(i), results(i))
		if err != nil {
			t.Fatalf("turn %d: PostTool: %v", i, err)
		}
		prep, err := m.PrepareStep(context.Background(), step)
		if err != nil {
			t.Fatalf("turn %d: coordinator work halted the run: %v", i, err)
		}
		for _, msg := range prep.Messages {
			if strings.Contains(msg.Content, "[STEER]") {
				t.Fatalf("turn %d: coordinator work was steered as an intent loop: %q", i, msg.Content)
			}
		}
		if m.streak != 0 {
			t.Fatalf("turn %d: streak = %d after coordination progress, want 0", i, m.streak)
		}
	}
}

// assertHalted replays coordinator turns whose tool result is NOT progress and
// asserts the streak accumulates until the halt threshold.
func assertHalted(t *testing.T, steer, halt, turns int, result ToolResult) {
	t.Helper()
	m := NewIntentLoopMiddleware(steer, halt)
	haltedAt := 0
	for i := 0; i < turns; i++ {
		step, err := loopTurnWith(t, m, orchestratorPreamble(i), []ToolResult{result})
		if err != nil {
			t.Fatalf("turn %d: PostTool: %v", i, err)
		}
		if _, err := m.PrepareStep(context.Background(), step); err != nil {
			if !errors.Is(err, IntentLoopError{}) {
				t.Fatalf("turn %d: unexpected error %v", i, err)
			}
			haltedAt = i + 1
			break
		}
	}
	if haltedAt == 0 {
		t.Fatal("the streak never reached the halt threshold")
	}
	if haltedAt < halt {
		t.Errorf("halted at turn %d, want >= %d", haltedAt, halt)
	}
}

// TestIntentLoop_OrchestratorCoordinationIsProgress: a coordinator that never
// edits a file must not be steered or halted for it. Each subtest re-announces
// one plan for more turns than the halt threshold while doing one kind of
// coordination work every turn. The control subtest proves the same preambles
// DO halt when the turns are read-only bash calls, so the assertions are about
// the classification and not about preambles that never resembled each other.
func TestIntentLoop_OrchestratorCoordinationIsProgress(t *testing.T) {
	const (
		steer = 3
		halt  = 8
		turns = 10
	)

	for _, call := range []struct {
		name   string
		result ToolResult
	}{
		{"delegate", ToolResult{Name: "delegate", Args: `{"role":"developer"}`, Result: `{"status":"proposal","proposal_id":"proposal:1"}`}},
		{"delegate background", ToolResult{Name: "delegate", Args: `{"role":"developer"}`, Result: `{"status":"running","job_id":"j1","label":"developer"}`}},
		{"subagent_jobs", ToolResult{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1"}`, Result: "## Report\n\nAll checks passed."}},
		{"supervise", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Result: `{"settled":true,"workers":8}`}},
		{"proposal inspect", ToolResult{Name: "proposal", Args: `{"action":"list"}`, Result: `{"status":"open","proposals":[]}`}},
		{"wait_for", ToolResult{Name: "wait_for", Args: `{"kind":"file","path":".scratch/job.done"}`, Result: "matched"}},
		{"watch", ToolResult{Name: "watch", Args: `{"action":"list"}`, Result: "[]"}},
	} {
		t.Run(call.name, func(t *testing.T) {
			assertNotSteered(t, steer, halt, turns, func(int) []ToolResult {
				return []ToolResult{call.result}
			})
		})
	}

	t.Run("mixed orchestration", func(t *testing.T) {
		assertNotSteered(t, steer, halt, turns, coordinationResult)
	})

	t.Run("read-only bash control still halts", func(t *testing.T) {
		assertHalted(t, steer, halt, turns, ToolResult{
			Name:   "bash",
			Args:   `{"command":"gh pr view 597 --json comments"}`,
			Result: "comment batch",
		})
	})
}

// TestIntentLoop_FailedCoordinationDoesNotCount is the other half of the
// classification: a failed call is never progress, however coordination-shaped
// the verb is. Each subtest re-announces the same plan while every turn's
// coordination attempt fails, so the streak must accumulate to the halt.
func TestIntentLoop_FailedCoordinationDoesNotCount(t *testing.T) {
	const (
		steer = 3
		halt  = 8
		turns = 10
	)

	for _, call := range []struct {
		name   string
		result ToolResult
	}{
		{"tool error", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Error: errSentinel}},
		{"subagent_jobs error", ToolResult{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1"}`, Error: errSentinel}},
		{"delegate timed out", ToolResult{Name: "delegate", Args: `{"role":"developer"}`, Result: `{"error":"timed out","role":"developer","timeout":"600s"}`}},
		{"delegate error envelope", ToolResult{Name: "delegate", Args: `{"role":"developer"}`, Result: `{"status":"error","stop_reason":"timeout"}`}},
		{"delegate seal failed", ToolResult{Name: "delegate", Args: `{"role":"developer"}`, Result: `{"status":"seal_failed"}`}},
		{"proposal conflict", ToolResult{Name: "proposal", Args: `{"action":"apply"}`, Result: `{"status":"conflict","conflicts":[]}`}},
	} {
		t.Run(call.name, func(t *testing.T) {
			assertHalted(t, steer, halt, turns, call.result)
		})
	}
}
