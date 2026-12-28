package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
		{Name: "bash", Args: `{"command":"sed -n '1,40p' internal/dispatch/retained_run.go"}`, Result: "file body"},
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
// advances the plan — a file mutation, or a coordination ACTION that moves
// delegated work forward (dispatch it, read its report, supervise it, settle a
// proposal, wait until a predicate fires). The inspection verbs of those same
// tools do not reset: list answers a nil error from a session with no
// proposals, no jobs and no watches, and an in-band wait timeout hands back a
// resumable handle the same way. The coordination fixtures are the tools' REAL
// result shapes, because the classification reads them rather than the name.
// A refused settlement or a failed call does not reset; a real go_mod add
// resets, a dry_run does not.
func TestIntentLoop_ProgressClassification(t *testing.T) {
	tests := []struct {
		name     string
		result   ToolResult
		progress bool
	}{
		{"edit", ToolResult{Name: "edit", Args: `{"filePath":"x.go"}`, Result: "ok"}, true},
		{"replace dry-run", ToolResult{Name: "replace", Args: `{"dry_run":true}`, Result: "Would replace"}, false},
		{"proposal list", ToolResult{Name: "proposal", Args: `{"action":"list"}`, Result: `{"status":"open","proposals":[],"conflicts":[],"duplicates":[],"next":["delegate"]}`}, false},
		{"proposal show", ToolResult{Name: "proposal", Args: `{"action":"show","proposal_id":"proposal:1","report_limit":4000}`, Result: `{"status":"proposal","proposal_id":"proposal:1","result":"## Report\n\nAll checks passed.","result_total_bytes":31,"result_offset":0,"result_limit":4000}`}, true},
		{"proposal show page past the end", ToolResult{Name: "proposal", Args: `{"action":"show","proposal_id":"proposal:1","report_offset":20000,"report_limit":4000}`, Result: `{"status":"proposal","proposal_id":"proposal:1","result_total_bytes":12345,"result_offset":12345,"result_limit":4000}`}, false},
		{"proposal show with no report", ToolResult{Name: "proposal", Args: `{"action":"show","proposal_id":"proposal:1"}`, Result: `{"status":"proposal","proposal_id":"proposal:1","diff":"diff --git a/x.go b/x.go"}`}, false},
		{"proposal select", ToolResult{Name: "proposal", Args: `{"action":"select","proposal_id":"proposal:1"}`, Result: `{"status":"settled","proposal_id":"proposal:1","action":"select","files":["a.go"]}`}, true},
		{"proposal release", ToolResult{Name: "proposal", Args: `{"action":"release","proposal_id":"proposal:1"}`, Result: `{"status":"settled","proposal_id":"proposal:1","action":"release","retained":"proposal:1.patch"}`}, true},
		{"proposal discard", ToolResult{Name: "proposal", Args: `{"action":"discard","proposal_id":"proposal:1"}`, Result: `{"status":"settled","proposal_id":"proposal:1","action":"discard"}`}, true},
		{"proposal continue", ToolResult{Name: "proposal", Args: `{"action":"continue","proposal_id":"proposal:1"}`, Result: `{"proposal_id":"proposal:2","result":"## Report\n\nContinued and sealed.","notes":"continued from proposal:1"}`}, true},
		{"proposal fork", ToolResult{Name: "proposal", Args: `{"action":"fork","proposal_id":"proposal:1"}`, Result: `{"proposal_id":"proposal:2","result":"## Report\n\nForked and sealed.","notes":"fork of proposal:1"}`}, true},
		{"proposal fork in-band error", ToolResult{Name: "proposal", Args: `{"action":"fork","proposal_id":"proposal:1"}`, Result: `{"status":"error","proposal_id":"proposal:2","error":"durable transcript: push refused"}`}, false},
		{"proposal recover", ToolResult{Name: "proposal", Args: `{"action":"recover","proposal_id":"proposal:1"}`, Result: `{"proposal_id":"proposal:2","result":"## Report\n\nRecovered and sealed.","notes":"continued from proposal:1"}`}, true},
		{"proposal recover seal failed", ToolResult{Name: "proposal", Args: `{"action":"recover","proposal_id":"proposal:1"}`, Result: `{"status":"seal_failed","proposal_id":"proposal:3","result":"## Report\n\nRecovered run output."}`}, false},
		{"proposal apply settled", ToolResult{Name: "proposal", Args: `{"action":"apply","proposal_id":"proposal:1"}`, Result: `{"status":"settled","proposal_id":"proposal:1","action":"apply","strategy":"path_disjoint"}`}, true},
		{"proposal apply conflict", ToolResult{Name: "proposal", Args: `{"action":"apply","proposal_id":"proposal:1"}`, Result: `{"status":"conflict","proposal_id":"proposal:1","action":"apply","error":"apply conflict: path overlap","conflicts":[]}`}, false},
		{"proposal apply conflict truncated", ToolResult{Name: "proposal", Args: `{"action":"apply","proposal_id":"proposal:1"}`, Result: `{"status":"conflict","conflicts":[{"paths":["` + strings.Repeat("x", 600)}, false},
		{"proposal apply error", ToolResult{Name: "proposal", Args: `{"action":"apply","proposal_id":"proposal:1"}`, Result: `{"status":"error","proposal_id":"proposal:1"}`}, false},
		{"json_query read", ToolResult{Name: "json_query", Args: `{"action":"query"}`, Result: "[]"}, false},
		{"json_query write", ToolResult{Name: "json_query", Args: `{"action":"write"}`, Result: "ok"}, true},
		{"go_mod list", ToolResult{Name: "go_mod", Args: `{"action":"list"}`, Result: "[]"}, false},
		{"go_mod add dry-run", ToolResult{Name: "go_mod", Args: `{"action":"add","dry_run":true}`, Result: "would run"}, false},
		{"go_mod add", ToolResult{Name: "go_mod", Args: `{"action":"add"}`, Result: "ok"}, true},
		{"git status", ToolResult{Name: "git", Args: `{"action":"status"}`, Result: "clean"}, false},
		{"git commit", ToolResult{Name: "git", Args: `{"action":"commit"}`, Result: "ok"}, true},
		{"bash mutating", ToolResult{Name: "bash", Args: `{"command":"rm -f x.go"}`, Result: "", Meta: map[string]any{types.SupervisionKeyShellMayMutate: true}}, true},
		{"powershell mutating", ToolResult{Name: "powershell", Args: `{"command":"git commit -m x"}`, Result: "", Meta: map[string]any{types.SupervisionKeyShellMayMutate: true}}, true},
		{"bash read-only", ToolResult{Name: "bash", Args: `{"command":"gh pr view 597"}`, Result: "comment batch", Meta: map[string]any{types.SupervisionKeyShellMayMutate: false}}, false},
		{"bash no fact", ToolResult{Name: "bash", Args: `{"command":"ls"}`, Result: "a.go"}, false},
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
		{"delegate empty content", ToolResult{Name: "delegate", Args: `{}`, Result: "  \n\t  "}, false},
		{"subagent_jobs list", ToolResult{Name: "subagent_jobs", Args: `{"action":"list"}`, Result: `{"jobs":[],"pending":0}`}, false},
		{"subagent_jobs status report", ToolResult{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"completed","result":"## Report\n\nAll checks passed.","result_available":true,"result_total_bytes":31,"result_limit":4000}`}, true},
		{"subagent_jobs status no output yet", ToolResult{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"running","still_running":true}`}, false},
		{"subagent_jobs status page past the end", ToolResult{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1","result_offset":40000,"result_limit":4000}`, Result: `{"id":"j1","role":"developer","status":"completed","result_available":true,"result_total_bytes":20000,"result_offset":20000,"result_limit":4000}`}, false},
		{"subagent_jobs wait", ToolResult{Name: "subagent_jobs", Args: `{"action":"wait","job_id":"j1","timeout_seconds":60}`, Result: `{"id":"j1","role":"developer","status":"completed","result":"## Report\n\nAll checks passed."}`}, true},
		{"subagent_jobs cancel", ToolResult{Name: "subagent_jobs", Args: `{"action":"cancel","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"cancelled","cancel":"cancelled"}`}, true},
		{"subagent_jobs cancel of a finished job", ToolResult{Name: "subagent_jobs", Args: `{"action":"cancel","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"completed","result":"## Report\n\nAll checks passed.","cancel":"already_finished"}`}, false},
		{"subagent_jobs cancel of an unknown job", ToolResult{Name: "subagent_jobs", Args: `{"action":"cancel","job_id":"j9"}`, Result: `{"cancel":"unknown","notes":"no such job: this id was never dispatched in this session, or its finished record was reaped"}`}, false},
		{"subagent_jobs cancel unreadable reply", ToolResult{Name: "subagent_jobs", Args: `{"action":"cancel","job_id":"j1"}`, Result: "cancellation requested"}, true},
		{"subagent_jobs cancel truncated reply", ToolResult{Name: "subagent_jobs", Args: `{"action":"cancel","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"cancelled","cance`, Truncated: true}, false},
		{"subagent_jobs cancel truncated, verdict readable before the notes", ToolResult{Name: "subagent_jobs", Args: `{"action":"cancel","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"cancelled","cancel":"cancelled","notes":"the jo`, Truncated: true}, true},
		{"subagent_jobs cancel truncated, already finished", ToolResult{Name: "subagent_jobs", Args: `{"action":"cancel","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"completed","cancel":"already_finished","not`, Truncated: true}, false},
		{"subagent_jobs error", ToolResult{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1"}`, Error: errSentinel}, false},
		{"supervise settled", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Result: "{\n  \"done\": true,\n  \"busy\": false,\n  \"snapshot\": \"2 workers settled\",\n  \"applied\": [],\n  \"results\": [],\n  \"ticks\": 3\n}"}, true},
		{"supervise busy", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Result: "{\n  \"done\": false,\n  \"busy\": true,\n  \"snapshot\": \"\",\n  \"applied\": [],\n  \"results\": [],\n  \"ticks\": 0,\n  \"note\": \"another supervise call was already in flight for this session, so this call applied nothing and ran no tick; use the snapshot from the reply that was in flight and call again on your next turn\"\n}"}, false},
		{"supervise error", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Error: errSentinel}, false},
		{"wait_for fired", ToolResult{Name: "wait_for", Args: `{"on":"file:.scratch/job.done","until":"contains:DONE","timeout_seconds":120}`, Result: `{"fired":true,"source":"file","on":"file:.scratch/job.done","evidence":{"kind":"file","status":"matched","detail":".scratch/job.done contains DONE"},"elapsed_ms":8123}`}, true},
		{"wait_for in-band timeout", ToolResult{Name: "wait_for", Args: `{"on":"file:.scratch/job.done","timeout_seconds":120}`, Result: `{"fired":false,"source":"file","on":"file:.scratch/job.done","elapsed_ms":120000,"timed_out":true,"handle":"h1","notes":"the predicate had not fired when timeout_seconds elapsed; call wait_for again with this handle to keep waiting from the same start"}`}, false},
		{"subagent_jobs wait in-band timeout", ToolResult{Name: "subagent_jobs", Args: `{"action":"wait","job_id":"j1","timeout_seconds":60}`, Result: `{"id":"j1","role":"developer","status":"running","still_running":true,"timed_out":true}`}, false},
		{"wait_for interrupted", ToolResult{Name: "wait_for", Args: `{"on":"file:.scratch/job.done","timeout_seconds":120}`, Result: `{"fired":false,"source":"file","on":"file:.scratch/job.done","elapsed_ms":4000,"interrupted":true,"notes":"wait interrupted by the caller's context (context canceled) before the predicate fired; the predicate was not changed"}`}, false},
		{"wait_for error", ToolResult{Name: "wait_for", Args: `{"on":"file:.scratch/job.done"}`, Error: errSentinel}, false},
		{"wait_for unreadable result", ToolResult{Name: "wait_for", Args: `{"on":"file:.scratch/job.done"}`, Result: "the predicate fired after 3s"}, true},
		{"wait_for truncated, fired readable in the kept head", ToolResult{Name: "wait_for", Args: `{"on":"job:7"}`, Result: `{"fired":true,"source":"job","on":"job:7","evidence":{"kind":"job","status":"fi`, Truncated: true}, true},
		{"wait_for truncated, fired false in the kept head", ToolResult{Name: "wait_for", Args: `{"on":"job:7","timeout_seconds":600}`, Result: `{"fired":false,"source":"job","on":"job:7","evidence":{"kind":"job","status":"run`, Truncated: true}, false},
		{"wait_for truncated, verdict cut away", ToolResult{Name: "wait_for", Args: `{"on":"job:7"}`, Result: `{"fired":tru`, Truncated: true}, false},
		{"subagent_jobs wait truncated before timed_out", ToolResult{Name: "subagent_jobs", Args: `{"action":"wait","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"running","still_run`, Truncated: true}, false},
		{"subagent_jobs wait truncated, terminal status in the kept head", ToolResult{Name: "subagent_jobs", Args: `{"action":"wait","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","description":"count files","model":"m","status":"completed","duration_ms":3391,"world":"worktree","result":"## Re`, Truncated: true}, true},
		{"subagent_jobs wait truncated, still running in the kept head", ToolResult{Name: "subagent_jobs", Args: `{"action":"wait","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","description":"count files","status":"running","still_running":true,"duration_ms":12`, Truncated: true}, false},
		{"cut-looking text without the flag is an unknown shape", ToolResult{Name: "wait_for", Args: `{"on":"job:7"}`, Result: `{"fired":tru` + "\n...[output truncated at 2000 lines / 262144 bytes — x]..."}, true},
		{"supervise unreadable reply", ToolResult{Name: "supervise", Args: `{"wait":"tick"}`, Result: "2 workers settled; nothing applied"}, true},
		{"supervise truncated, busy false in the kept head", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Result: `{"done":false,"busy":false,"snapshot":"2 work`, Truncated: true}, true},
		{"supervise truncated, busy true in the kept head", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Result: `{"done":false,"busy":true,"snapshot":"another call was`, Truncated: true}, false},
		{"supervise truncated, busy cut away", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Result: `{"done":false,"busy":fa`, Truncated: true}, false},
		{"unreadable args are not attributable", ToolResult{Name: "proposal", Args: `action=show`, Result: `{"status":"proposal","result":"## Report"}`}, false},
		{"watch list", ToolResult{Name: "watch", Args: `{"action":"list"}`, Result: `{"watches":[],"armed":0}`}, false},
		{"watch arm", ToolResult{Name: "watch", Args: `{"action":"arm","on":"process:3","expires_in_seconds":600}`, Result: `{"id":"w1","on":"process:3","state":"armed","armed_at":1795931000,"expires_at":1795931600}`}, true},
		{"watch cancel", ToolResult{Name: "watch", Args: `{"action":"cancel","id":"w1"}`, Result: `{"id":"w1","cancelled":true}`}, true},
		{"watch cancel truncated reply", ToolResult{Name: "watch", Args: `{"action":"cancel","id":"w1"}`, Result: `{"id":"w1","cancelled`, Truncated: true}, false},
		{"watch cancel truncated, verdict readable", ToolResult{Name: "watch", Args: `{"action":"cancel","id":"w1"}`, Result: `{"id":"w1","cancelled":true,"notes":"the wa`, Truncated: true}, true},
		{"watch cancel of nothing", ToolResult{Name: "watch", Args: `{"action":"cancel","id":"w9"}`, Result: `{"id":"w9","cancelled":false}`}, false},
		{"watch cancel unreadable reply", ToolResult{Name: "watch", Args: `{"action":"cancel","id":"w1"}`, Result: "watch cancelled"}, true},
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

// TestIntentLoop_ModelFacingWordingStatesTheRule pins the rule the code actually
// applies — NO file mutation AND no coordination progress — in both strings the
// model sees. The earlier wording ("without changing any files … make the edit")
// told an orchestrator to do the work it had delegated, which is the pressure
// the bead was filed about. The second assertion keeps the substring
// TestIntentLoop_SteersThenHaltsTheRecordedLoop matches on, so the two cannot
// drift apart again.
func TestIntentLoop_ModelFacingWordingStatesTheRule(t *testing.T) {
	const rule = "without changing the workspace or advancing delegated work"
	steer := intentSteerMessage(5)
	err := IntentLoopError{Streak: 5, Steer: 3, Halt: 8}.Error()

	if !strings.Contains(steer, "re-announced the same plan") {
		t.Errorf("the steer lost the phrase other tests match on: %q", steer)
	}
	for _, msg := range []string{steer, err} {
		if !strings.Contains(msg, rule) {
			t.Errorf("message does not state the rule %q: %q", rule, msg)
		}
		if strings.Contains(msg, "make the edit") {
			t.Errorf("message still tells the coordinator to edit: %q", msg)
		}
		// The caveat is half the rule: a coordinator that follows the steer
		// with a timed-out wait or a page past the end of a report gets no
		// reset and is steered again, so both strings must say which results
		// do NOT count.
		if !strings.Contains(strings.ToLower(msg), "timed") {
			t.Errorf("message does not name the timed-out wait as non-progress: %q", msg)
		}
		if !strings.Contains(msg, "page past the end") {
			t.Errorf("message does not name an empty report page as non-progress: %q", msg)
		}
	}
}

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
			{Name: "bash", Args: `{"command":"sed -n '1,40p' internal/dispatch/retained_run.go"}`, Result: "file body"},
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
// it, wait on external work, arm a watch. Every entry is a real result shape
// from a real ACTION — the inspection verbs (list) are exercised by
// inspectionResult below, because they are NOT progress.
func coordinationResult(turn int) []ToolResult {
	calls := [][]ToolResult{
		{{Name: "delegate", Args: `{"role":"developer"}`, Result: `{"status":"proposal","proposal_id":"proposal:1"}`}},
		{{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"completed","result":"## Report\n\nAll checks passed.","result_available":true,"result_total_bytes":31,"result_limit":4000}`}},
		{{Name: "supervise", Args: `{"wait":"settled"}`, Result: "{\n  \"done\": true,\n  \"busy\": false,\n  \"snapshot\": \"2 workers settled\",\n  \"applied\": [],\n  \"results\": [],\n  \"ticks\": 3\n}"}},
		{{Name: "proposal", Args: `{"action":"show","proposal_id":"proposal:1","report_limit":4000}`, Result: `{"status":"proposal","proposal_id":"proposal:1","result":"## Report\n\nAll checks passed."}`}},
		{{Name: "wait_for", Args: `{"on":"job:job-1","timeout_seconds":120}`, Result: `{"fired":true,"source":"job","on":"job:job-1","elapsed_ms":45000}`}},
		{{Name: "watch", Args: `{"action":"arm","on":"process:3","expires_in_seconds":600}`, Result: `{"id":"w1","on":"process:3","state":"armed","armed_at":1795931000}`}},
	}
	return calls[turn%len(calls)]
}

// inspectionResult is the loop the ACTION-keyed classification exists to catch:
// the coordinator re-announces one plan while rotating the cheap list calls.
// Each answers a nil error from a session with nothing in it, so a rule keyed on
// the tool NAME resets the streak every turn and neither the steer nor the halt
// ever arrives.
func inspectionResult(turn int) []ToolResult {
	calls := [][]ToolResult{
		{{Name: "watch", Args: `{"action":"list"}`, Result: `{"watches":[],"armed":0}`}},
		{{Name: "subagent_jobs", Args: `{"action":"list"}`, Result: `{"jobs":[],"pending":0}`}},
		{{Name: "proposal", Args: `{"action":"list"}`, Result: `{"status":"open","proposals":[],"conflicts":[],"duplicates":[]}`}},
	}
	return calls[turn%len(calls)]
}

// TestIntentLoop_InspectionRotationIsSteered: three zero-cost inspection calls
// must not buy a coordinator permanent immunity. This is the regression pin for
// the action-keyed classification — with the tool NAME as the discriminator all
// three would be progress, the streak would never reach the steer threshold, and
// this loop would run forever on the exact shape the detector was built for.
func TestIntentLoop_InspectionRotationIsSteered(t *testing.T) {
	const (
		steer = 3
		halt  = 8
		turns = 12
	)
	m := NewIntentLoopMiddleware(steer, halt)
	steeredAt := -1
	haltedAt := 0
	for i := 0; i < turns; i++ {
		step, err := loopTurnWith(t, m, orchestratorPreamble(i), inspectionResult(i))
		if err != nil {
			t.Fatalf("turn %d: PostTool: %v", i, err)
		}
		prep, prepErr := m.PrepareStep(context.Background(), step)
		if prepErr != nil {
			if !errors.Is(prepErr, IntentLoopError{}) {
				t.Fatalf("turn %d: unexpected error %v", i, prepErr)
			}
			haltedAt = i + 1
			break
		}
		for _, msg := range prep.Messages {
			if steeredAt < 0 && strings.Contains(msg.Content, "[STEER]") {
				steeredAt = i + 1
			}
		}
	}
	if steeredAt < 0 {
		t.Fatal("rotating watch list / subagent_jobs list / proposal list was classified as progress, so the loop was never steered")
	}
	if steeredAt > steer {
		t.Errorf("steered at turn %d, want %d", steeredAt, steer)
	}
	if haltedAt == 0 {
		t.Fatal("the inspection rotation never reached the halt threshold")
	}
}

// pastEndPage is the second unbounded rotation this classification exists to
// catch: the SAME report read at a fresh offset every turn. reportpage CLAMPS an
// out-of-range offset to the empty page at the end of the report — it does not
// refuse it — so every one of these answers a nil error with no bytes, and the
// offsets differ, so loop_detection's name+args+result hash never repeats. Both
// paged reads (proposal show, subagent_jobs status) route through reportpage;
// proposal show stands for both here.
func pastEndPage(turn int) []ToolResult {
	offsets := []int{20000, 24000, 28000}
	offset := offsets[turn%len(offsets)]
	return []ToolResult{{
		Name:   "proposal",
		Args:   fmt.Sprintf(`{"action":"show","proposal_id":"proposal:1","report_offset":%d,"report_limit":4000}`, offset),
		Result: `{"status":"proposal","proposal_id":"proposal:1","result_total_bytes":12345,"result_offset":12345,"result_limit":4000}`,
	}}
}

// TestIntentLoop_PagedOffsetRotationIsSteered: rotating the byte offset of a
// paged read must not buy a coordinator permanent immunity. An empty page is
// not progress — nothing came back that was not already known — so the streak
// accumulates and the steer lands.
func pastEndJobPage(turn int) []ToolResult {
	offsets := []int{20000, 24000, 28000}
	offset := offsets[turn%len(offsets)]
	return []ToolResult{{
		Name:   "subagent_jobs",
		Args:   fmt.Sprintf(`{"action":"status","job_id":"j1","result_offset":%d,"result_limit":4000}`, offset),
		Result: `{"id":"j1","role":"developer","status":"completed","result_available":true,"result_total_bytes":12345,"result_offset":12345,"result_limit":4000}`,
	}}
}

// TestIntentLoop_PagedOffsetRotationIsSteered: rotating the byte offset of a
// paged read must not buy a coordinator permanent immunity. An empty page is
// not progress — nothing came back that was not already known — so the streak
// accumulates and the steer lands. Both paged readers are covered: proposal
// show and subagent_jobs status share reportpage, but the latter's snapshot
// shape has no "status":"proposal" wrapper (yaah-udvz).
func TestIntentLoop_PagedOffsetRotationIsSteered(t *testing.T) {
	const (
		steer = 3
		halt  = 8
		turns = 12
	)
	for _, tc := range []struct {
		name string
		page func(int) []ToolResult
	}{
		{"proposal show", pastEndPage},
		{"subagent_jobs status", pastEndJobPage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewIntentLoopMiddleware(steer, halt)
			steeredAt := -1
			haltedAt := 0
			for i := 0; i < turns; i++ {
				step, err := loopTurnWith(t, m, orchestratorPreamble(i), tc.page(i))
				if err != nil {
					t.Fatalf("turn %d: PostTool: %v", i, err)
				}
				prep, prepErr := m.PrepareStep(context.Background(), step)
				if prepErr != nil {
					if !errors.Is(prepErr, IntentLoopError{}) {
						t.Fatalf("turn %d: unexpected error %v", i, prepErr)
					}
					haltedAt = i + 1
					break
				}
				for _, msg := range prep.Messages {
					if steeredAt < 0 && strings.Contains(msg.Content, "[STEER]") {
						steeredAt = i + 1
					}
				}
			}
			if steeredAt < 0 {
				t.Fatal("a paged read past the end of the report was classified as progress, so the loop was never steered")
			}
			if steeredAt != steer {
				t.Errorf("steered at turn %d, want %d", steeredAt, steer)
			}
			if haltedAt == 0 {
				t.Fatal("the paged-offset rotation never reached the halt threshold")
			}
		})
	}
}

// TestPageAdvanced_EscapedNestedResultIsNotProgress pins the anti-forgery
// property the classifier's comment claims: an embedded `"result":"x"` inside
// model-controlled text is JSON-escaped, so the raw regex cannot mistake it
// for a top-level report field (yaah-udvz).
func TestPageAdvanced_EscapedNestedResultIsNotProgress(t *testing.T) {
	forged, err := json.Marshal(struct {
		ID          string `json:"id"`
		Description string `json:"description"`
		Result      string `json:"result,omitempty"`
	}{
		ID:          "j1",
		Description: `note: "result":"forged progress"`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pageAdvanced(string(forged)) {
		t.Errorf("forged nested result was classified as a report page: %s", forged)
	}
	r := ToolResult{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1"}`, Result: string(forged)}
	if madeProgress(r) {
		t.Errorf("forged snapshot was classified as progress: %s", forged)
	}
	genuine := `{"id":"j1","status":"completed","result":"real report"}`
	if !pageAdvanced(genuine) {
		t.Error("a genuine top-level result was not classified as progress")
	}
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
		{"subagent_jobs status", ToolResult{Name: "subagent_jobs", Args: `{"action":"status","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"completed","result":"## Report\n\nAll checks passed.","result_available":true,"result_total_bytes":31,"result_limit":4000}`}},
		{"subagent_jobs wait", ToolResult{Name: "subagent_jobs", Args: `{"action":"wait","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"completed","result":"## Report\n\nAll checks passed.","result_available":true,"result_total_bytes":31,"result_limit":4000}`}},
		{"supervise", ToolResult{Name: "supervise", Args: `{"wait":"settled"}`, Result: "{\n  \"done\": true,\n  \"busy\": false,\n  \"snapshot\": \"2 workers settled\",\n  \"applied\": [],\n  \"results\": [],\n  \"ticks\": 3\n}"}},
		{"proposal show", ToolResult{Name: "proposal", Args: `{"action":"show","proposal_id":"proposal:1"}`, Result: `{"status":"proposal","proposal_id":"proposal:1","result":"## Report\n\nAll checks passed."}`}},
		{"proposal settle", ToolResult{Name: "proposal", Args: `{"action":"select","proposal_id":"proposal:1"}`, Result: `{"status":"settled","proposal_id":"proposal:1","action":"select"}`}},
		{"wait_for", ToolResult{Name: "wait_for", Args: `{"on":"file:.scratch/job.done","until":"contains:DONE"}`, Result: `{"fired":true,"source":"file","on":"file:.scratch/job.done","elapsed_ms":8123}`}},
		{"watch arm", ToolResult{Name: "watch", Args: `{"action":"arm","on":"process:3"}`, Result: `{"id":"w1","on":"process:3","state":"armed","armed_at":1795931000}`}},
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
		{"proposal conflict", ToolResult{Name: "proposal", Args: `{"action":"apply","proposal_id":"proposal:1"}`, Result: `{"status":"conflict","proposal_id":"proposal:1","conflicts":[]}`}},
		{"wait_for in-band timeout", ToolResult{Name: "wait_for", Args: `{"on":"file:.scratch/job.done","timeout_seconds":120}`, Result: `{"fired":false,"source":"file","on":"file:.scratch/job.done","elapsed_ms":120000,"timed_out":true,"handle":"h1"}`}},
		{"subagent_jobs wait in-band timeout", ToolResult{Name: "subagent_jobs", Args: `{"action":"wait","job_id":"j1","timeout_seconds":60}`, Result: `{"id":"j1","role":"developer","status":"running","still_running":true,"timed_out":true}`}},
		{"subagent_jobs cancel of a finished job", ToolResult{Name: "subagent_jobs", Args: `{"action":"cancel","job_id":"j1"}`, Result: `{"id":"j1","role":"developer","status":"completed","cancel":"already_finished"}`}},
		{"subagent_jobs cancel of an unknown job", ToolResult{Name: "subagent_jobs", Args: `{"action":"cancel","job_id":"j9"}`, Result: `{"cancel":"unknown","notes":"no such job: this id was never dispatched in this session, or its finished record was reaped"}`}},
		{"proposal show page past the end", ToolResult{Name: "proposal", Args: `{"action":"show","proposal_id":"proposal:1","report_offset":20000}`, Result: `{"status":"proposal","proposal_id":"proposal:1","result_total_bytes":12345,"result_offset":12345}`}},
		{"delegate empty content", ToolResult{Name: "delegate", Args: `{"role":"developer"}`, Result: "  \n\t "}},
	} {
		t.Run(call.name, func(t *testing.T) {
			assertHalted(t, steer, halt, turns, call.result)
		})
	}
}

// TestIntentLoop_FreshBackgroundDispatchIsNotProgress pins yaah-hffa: a job id
// that changes every turn makes loop_detection blind, so the intent-loop must
// refuse to treat "another worker started" as advancement. Reading one of the
// finished jobs remains progress (pinned by the subagent_rows above).
func TestIntentLoop_FreshBackgroundDispatchIsNotProgress(t *testing.T) {
	const (
		steer = 3
		halt  = 8
		turns = 10
	)
	m := NewIntentLoopMiddleware(steer, halt)
	haltedAt := 0
	for i := 0; i < turns; i++ {
		result := ToolResult{
			Name:   "delegate",
			Args:   `{"role":"developer","background":true}`,
			Result: fmt.Sprintf(`{"status":"running","job_id":"bg-%d","label":"developer"}`, i+1),
		}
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
		t.Fatal("a fresh background dispatch every turn was treated as progress forever")
	}
	if haltedAt < halt {
		t.Errorf("halted at turn %d, want >= %d", haltedAt, halt)
	}
}
