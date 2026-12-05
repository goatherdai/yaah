package dispatch

import (
	"strings"
	"testing"
)

// TestRecoveryFor_HaltedNamesTheLiveTool pins the halted advice on both
// surfaces that emit it: the proposal lane's RecoveryFor and the report/shared
// lane's reportStopRecovery. The tool was renamed supervisor -> scope_ops
// (yaah-avwl) and these strings are the only place a caller is told which tool
// to inspect the halted run with — nothing filters on them, so a partial revert
// would leave a registry that answers "unknown tool: supervisor" as the named
// next step. Rejected name: the RETIRED tool name as a tool reference
// ("supervisor tool"); the component prose ("the supervisor halted the run")
// stays.
func TestRecoveryFor_HaltedNamesTheLiveTool(t *testing.T) {
	cases := []struct {
		name string
		got  string
	}{
		{"proposal lane", RecoveryFor("halted").Recommended},
		{"report lane", reportStopRecovery("halted", "").Recommended},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(tc.got, "scope_ops tool") {
				t.Errorf("halted advice must name the scope_ops tool: %q", tc.got)
			}
			if strings.Contains(tc.got, "supervisor tool") {
				t.Errorf("halted advice still names the retired supervisor tool: %q", tc.got)
			}
		})
	}

	// The two variants stay distinct: the proposal lane can re-dispatch into a
	// sealed proposal, the report lane only dispatches again.
	if p, r := RecoveryFor("halted").Recommended, reportStopRecovery("halted", "").Recommended; p == r {
		t.Errorf("proposal and report halted advice must keep their distinct wording, both = %q", p)
	}
	if !strings.Contains(reportStopRecovery("halted", "").Recommended, "dispatching again") {
		t.Errorf("report-lane halted advice lost its dispatching-again wording: %q", reportStopRecovery("halted", "").Recommended)
	}
}
