package toolcontract

import "testing"

func TestMutatingAction(t *testing.T) {
	cases := []struct {
		name string
		tool string
		args string
		want bool
	}{
		{"write", "write", `{"path":"f.txt","content":"x"}`, true},
		{"edit", "edit", `{"path":"f.txt"}`, true},
		{"patch", "patch", `{"path":"f.txt"}`, true},
		{"delete", "delete", `{"path":"f.txt"}`, true},
		{"replace real run", "replace", `{"pattern":"a","replacement":"b"}`, true},
		{"replace dry run", "replace", `{"pattern":"a","replacement":"b","dry_run":true}`, false},
		{"apply_out real apply", "apply_out", `{}`, true},
		{"apply_out empty args are a real apply", "apply_out", ``, true},
		{"apply_out dry run", "apply_out", `{"dry_run":true}`, false},
		{"bulk real run", "bulk_files", `{"action":"copy","pattern":"x","to":"out"}`, true},
		{"bulk dry run", "bulk_files", `{"action":"copy","pattern":"x","to":"out","dry_run":true}`, false},
		{"go_refactor format", "go_refactor", `{"action":"format","file":"f.go"}`, true},
		{"go_refactor info", "go_refactor", `{"action":"info"}`, false},
		{"go_mod add", "go_mod", `{"action":"add"}`, true},
		{"go_mod add dry run", "go_mod", `{"action":"add","dry_run":true}`, false},
		{"go_mod remove", "go_mod", `{"action":"remove"}`, true},
		{"go_mod upgrade", "go_mod", `{"action":"upgrade"}`, true},
		{"go_mod tidy", "go_mod", `{"action":"tidy"}`, true},
		{"go_mod verify", "go_mod", `{"action":"verify"}`, false},
		{"go_mod list", "go_mod", `{"action":"list"}`, false},
		{"json_query write", "json_query", `{"file":"d.json","action":"write","set":"1"}`, true},
		{"json_query delete", "json_query", `{"file":"d.json","action":"delete"}`, true},
		{"json_query write routed through set", "json_query", `{"file":"d.json","set":"1"}`, true},
		{"json_query read", "json_query", `{"file":"d.json","action":"read"}`, false},
		{"json_query explicit read ignores a stray set", "json_query", `{"file":"d.json","action":"read","set":"1"}`, false},
		{"proposal apply", "proposal", `{"action":"apply"}`, true},
		{"proposal select", "proposal", `{"action":"select"}`, true},
		{"proposal list", "proposal", `{"action":"list"}`, false},
		{"malformed JSON", "replace", `{"pattern":`, false},
		{"malformed JSON on the dry_run family", "bulk_files", `{"action":`, false},
		{"empty args", "json_query", ``, false},
		{"unknown tool", "some_mcp_tool", `{"action":"write"}`, false},
		{"git commit is repo state, not the workspace table", "git", `{"action":"commit"}`, false},
		{"background_process start is process state", "background_process", `{"action":"start"}`, false},
		{"plan create is plan state", "plan", `{"action":"create"}`, false},
		{"skill create is skill state", "skill", `{"action":"create"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MutatingAction(tc.tool, tc.args); got != tc.want {
				t.Errorf("MutatingAction(%q, %s) = %v, want %v", tc.tool, tc.args, got, tc.want)
			}
		})
	}
}

func TestDryRun(t *testing.T) {
	cases := []struct {
		name string
		args string
		want bool
	}{
		{"requested", `{"dry_run":true}`, true},
		{"explicitly off", `{"dry_run":false}`, false},
		{"absent", `{"action":"add"}`, false},
		{"empty", ``, false},
		{"malformed stays false so a negating approval gate fails closed", `{"dry_run":tru`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DryRun(tc.args); got != tc.want {
				t.Errorf("DryRun(%s) = %v, want %v", tc.args, got, tc.want)
			}
		})
	}
}
