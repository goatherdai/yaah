package yaah

import "testing"

// TestSessionReasoningEffort pins the axis vocabulary: the four wire values
// round-trip, anything else is refused rather than clamped, and the
// zero value reads as the provider default.
func TestSessionReasoningEffort(t *testing.T) {
	s := &agentSession{}
	if got := s.ReasoningEffort(); got != "" {
		t.Fatalf("fresh session reasoning effort = %q, want the empty default", got)
	}
	for _, valid := range []string{"", "low", "medium", "high"} {
		if err := s.SetReasoningEffort(valid); err != nil {
			t.Fatalf("SetReasoningEffort(%q): %v", valid, err)
		}
		if got := s.ReasoningEffort(); got != valid {
			t.Errorf("ReasoningEffort() = %q, want %q", got, valid)
		}
	}
	// The picker's display name is not a wire value; "default" is spelled
	// as the empty string.
	for _, invalid := range []string{"default", "minimal", "extreme", "HIGH"} {
		if err := s.SetReasoningEffort(invalid); err == nil {
			t.Errorf("SetReasoningEffort(%q) accepted an invalid value", invalid)
		}
	}
}
