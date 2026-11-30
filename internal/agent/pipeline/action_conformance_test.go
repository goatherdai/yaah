package pipeline

import (
	"testing"

	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/tools"
)

// TestMutatingActionConformance cross-checks every tool/action/dry_run pair
// against all three consumers of the workspace-mutation classification:
// the shared toolcontract.MutatingAction table, the tool's own
// IsDangerous, and both pipeline classifiers (mutationSucceeded — the
// evidence guard's read-invalidation trigger — and madeProgress). The
// three verdicts measure different questions and legitimately differ
// (danger fails closed on unknown actions, progress counts plan and
// process state). This table pins every tool the shared MutatingAction
// table classifies, plus the tools deliberately outside it (git, plan,
// skill, background_process): a tool whose IsDangerous changes without
// the shared table, or a table edit that silently reclassifies a tool,
// fails here (yaah-70ay.15). The unconditionally dangerous file tools
// (copy, move, append, mkdir, and friends) predate the table's scope and
// are tracked for follow-up.
func TestMutatingActionConformance(t *testing.T) {
	cases := []struct {
		name string
		tool toolcontract.Tool
		args string
		// result is the tool's structured/plain output for the
		// pipeline classifiers; "ok" carries no verdict envelope.
		result        string
		wantMutating  bool
		wantDangerous bool
		wantMutation  bool
		wantProgress  bool
	}{
		// Always-mutating file tools. Their IsDangerous is hardcoded
		// true: approval does not distinguish actions.
		{"write", &tools.WriteTool{}, `{"path":"f.txt","content":"x"}`, "ok", true, true, true, true},
		{"edit", &tools.EditTool{}, `{"path":"f.txt"}`, "ok", true, true, true, true},
		{"patch", &tools.PatchTool{}, `{"path":"f.txt"}`, "ok", true, true, true, true},
		{"delete", &tools.DeleteTool{}, `{"path":"f.txt"}`, "ok", true, true, true, true},

		// replace: unconditional approval, mutation only on a real run
		// that matched something.
		{"replace real run", &tools.ReplaceTool{}, `{"pattern":"a","replacement":"b"}`, "Replaced 2 match(es)", true, true, true, true},
		{"replace dry run still needs approval", &tools.ReplaceTool{}, `{"pattern":"a","replacement":"b","dry_run":true}`, "DRY RUN", false, true, false, false},
		{"replace zero matches is a read in disguise", &tools.ReplaceTool{}, `{"pattern":"a","replacement":"b"}`, "Replaced 0 match(es)", true, true, false, false},

		// apply_out and bulk delegate their dry_run consult to the
		// shared table and fail closed on malformed args.
		{"apply_out real apply", &tools.ApplyOutTool{}, `{}`, "ok", true, true, true, true},
		{"apply_out empty args are a real apply", &tools.ApplyOutTool{}, ``, "ok", true, true, true, true},
		{"apply_out dry run", &tools.ApplyOutTool{}, `{"dry_run":true}`, "ok", false, false, false, false},
		{"apply_out malformed args fail closed", &tools.ApplyOutTool{}, `{"job":`, "ok", false, true, false, false},
		{"bulk real run", &tools.BulkFilesTool{}, `{"action":"copy","pattern":"x","to":"out"}`, "ok", true, true, true, true},
		{"bulk real run matching nothing is a read in disguise", &tools.BulkFilesTool{}, `{"action":"copy","pattern":"x","to":"out"}`, "No matches.", true, true, false, false},
		{"bulk dry run", &tools.BulkFilesTool{}, `{"action":"copy","pattern":"x","to":"out","dry_run":true}`, "ok", false, false, false, false},
		{"bulk malformed args fail closed", &tools.BulkFilesTool{}, `{"action":`, "ok", false, true, false, false},

		// go_refactor: approval is unconditional, mutation is the
		// format action alone.
		{"go_refactor format", &tools.GoRefactorTool{}, `{"action":"format","file":"f.go"}`, "ok", true, true, true, true},
		{"go_refactor format no-op is a read in disguise", &tools.GoRefactorTool{}, `{"action":"format","file":"f.go"}`, "f.go: already formatted", true, true, false, false},
		{"go_refactor info is approved but not mutating", &tools.GoRefactorTool{}, `{"action":"info"}`, "ok", false, true, false, false},

		// go_mod: the four write actions mutate go.mod/go.sum and are
		// dangerous; the read actions are neither; unknown actions
		// stay dangerous even though the table cannot attribute them.
		{"go_mod add", &tools.GoModTool{}, `{"action":"add"}`, "ok", true, true, true, true},
		{"go_mod add dry run", &tools.GoModTool{}, `{"action":"add","dry_run":true}`, "ok", false, false, false, false},
		{"go_mod verify", &tools.GoModTool{}, `{"action":"verify"}`, "ok", false, false, false, false},
		{"go_mod unknown action stays dangerous", &tools.GoModTool{}, `{"action":"purge"}`, "ok", false, true, false, false},
		{"go_mod malformed args fail closed", &tools.GoModTool{}, `{"action":`, "ok", false, true, false, false},

		// json_query: the set path is mutating — the drift this bead
		// closed. Malformed args are neither mutating nor dangerous,
		// matching the tool's own historical default.
		{"json_query write", &tools.JSONQueryTool{}, `{"file":"d.json","action":"write","set":"1"}`, "ok", true, true, true, true},
		{"json_query delete", &tools.JSONQueryTool{}, `{"file":"d.json","action":"delete"}`, "ok", true, true, true, true},
		{"json_query write routed through set", &tools.JSONQueryTool{}, `{"file":"d.json","set":"1"}`, "ok", true, true, true, true},
		{"json_query read", &tools.JSONQueryTool{}, `{"file":"d.json","action":"read"}`, "ok", false, false, false, false},
		{"json_query explicit read ignores a stray set", &tools.JSONQueryTool{}, `{"file":"d.json","action":"read","set":"1"}`, "ok", false, false, false, false},
		{"json_query malformed args", &tools.JSONQueryTool{}, `{"file":`, "ok", false, false, false, false},

		// proposal: apply/select mutate through settlement (result-
		// refined), list only reads. Malformed args fail closed on the
		// approval gate even though the table cannot attribute them.
		{"proposal apply accepted", &dispatch.ProposalTool{}, `{"action":"apply"}`, "ok", true, true, true, true},
		{"proposal apply refused is not evidence", &dispatch.ProposalTool{}, `{"action":"apply"}`, `{"status":"conflict"}`, true, true, false, false},
		{"proposal select", &dispatch.ProposalTool{}, `{"action":"select"}`, "ok", true, true, true, true},
		{"proposal list", &dispatch.ProposalTool{}, `{"action":"list"}`, "ok", false, false, false, false},
		{"proposal malformed args fail closed", &dispatch.ProposalTool{}, `{"action":`, "ok", false, true, false, false},

		// git: repo state, not the workspace table. add/commit/push/
		// pull are dangerous and count as progress; reads are neither.
		{"git add", &tools.GitTool{}, `{"action":"add","paths":["f.txt"]}`, "ok", false, true, false, true},
		{"git commit", &tools.GitTool{}, `{"action":"commit"}`, "ok", false, true, false, true},
		{"git status", &tools.GitTool{}, `{"action":"status"}`, "ok", false, false, false, false},

		// plan and skill documents: progress for the plan, approval
		// only where the tool says so.
		{"plan create", &tools.PlanTool{}, `{"action":"create","name":"p"}`, "ok", false, false, false, true},
		{"plan delete", &tools.PlanTool{}, `{"action":"delete","name":"p"}`, "ok", false, true, false, true},
		{"skill create", &tools.SkillTool{}, `{"action":"create","name":"s"}`, "ok", false, true, false, true},
		{"skill load", &tools.SkillTool{}, `{"action":"load","name":"s"}`, "ok", false, false, false, false},

		// background_process: process state, not the workspace. start
		// and restart run a shell command and are dangerous; stop only
		// signals — the pinned split: not dangerous, still progress.
		{"background_process start", &tools.BackgroundProcessTool{}, `{"action":"start","command":"x"}`, "ok", false, true, false, true},
		{"background_process stop", &tools.BackgroundProcessTool{}, `{"action":"stop","id":"p1"}`, "ok", false, false, false, true},
		{"background_process restart", &tools.BackgroundProcessTool{}, `{"action":"restart","id":"p1"}`, "ok", false, true, false, true},
		{"background_process list", &tools.BackgroundProcessTool{}, `{"action":"list"}`, "ok", false, false, false, false},
		{"background_process malformed args fail closed", &tools.BackgroundProcessTool{}, `{"action":`, "ok", false, true, false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name := tc.tool.Name()
			if got := toolcontract.MutatingAction(name, tc.args); got != tc.wantMutating {
				t.Errorf("MutatingAction = %v, want %v", got, tc.wantMutating)
			}
			dc, ok := tc.tool.(toolcontract.DangerClassifier)
			if !ok {
				t.Fatalf("%s does not implement DangerClassifier", name)
			}
			if got := dc.IsDangerous(tc.args); got != tc.wantDangerous {
				t.Errorf("IsDangerous = %v, want %v", got, tc.wantDangerous)
			}
			r := ToolResult{Name: name, Args: tc.args, Result: tc.result}
			if got := mutationSucceeded(r); got != tc.wantMutation {
				t.Errorf("mutationSucceeded = %v, want %v", got, tc.wantMutation)
			}
			if got := madeProgress(r); got != tc.wantProgress {
				t.Errorf("madeProgress = %v, want %v", got, tc.wantProgress)
			}
		})
	}
}
