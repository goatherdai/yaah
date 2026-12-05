package tools

import "testing"

// TestScopeOpsRecordReasonsNameTheTool pins the reason strings the scope_ops
// tool writes into supervision records. They are prose — nothing filters on
// them — which is exactly why the supervisor -> scope_ops rename (yaah-avwl)
// could half-land: the dispatch-side fixtures still said "supervisor tool
// halt" while the tool said "scope_ops tool halt". A rename that misses these
// fails here, and the fixtures that render them stay honest.
func TestScopeOpsRecordReasonsNameTheTool(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"inject", injectReason, "scope_ops tool inject"},
		{"halt", haltReason, "scope_ops tool halt"},
		{"revert", rootReason(true), "scope_ops tool revert"},
		{"redirect", rootReason(false), "scope_ops tool redirect"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("reason = %q, want %q", tc.got, tc.want)
			}
		})
	}
}
