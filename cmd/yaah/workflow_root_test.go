package yaah

import "testing"

// TestWorkflowRootOrRecorded pins the resume/replay workspace-root fallback
// (yaah-vzsw, Robin round 1): the caller's explicit root wins, else the run's
// recorded root is used, and only a record that carries none leaves the result
// empty for the host's process-cwd fallback. A regression that returned
// opts.workdir unconditionally — ignoring the record — would scatter a resumed
// run's dispatches and artifacts across two trees; this pins the selection the
// resume and replay glue both call.
func TestWorkflowRootOrRecorded(t *testing.T) {
	cases := []struct {
		name      string
		requested string
		recorded  string
		want      string
	}{
		{"explicit caller root wins over the record", "/caller/tree", "/recorded/tree", "/caller/tree"},
		{"the record is used when the caller names none", "", "/recorded/tree", "/recorded/tree"},
		{"a record with no root leaves the cwd fallback in charge", "", "", ""},
		{"an explicit root wins even when the record is empty", "/caller/tree", "", "/caller/tree"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := workflowRootOrRecorded(tc.requested, tc.recorded); got != tc.want {
				t.Errorf("workflowRootOrRecorded(%q, %q) = %q, want %q", tc.requested, tc.recorded, got, tc.want)
			}
		})
	}
}
