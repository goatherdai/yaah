package dispatch

import (
	"strings"
	"testing"
)

// TestApplyTranscriptRecovery_RespectsNonRetryableStopReasons pins Robin #648
// r2: a retained transcript must not flip a deliberately non-retryable stop
// reason (halted, completed) into an automatic retry — continuing a
// supervisor-halted run is a deliberate decision, not a recovery default.
func TestApplyTranscriptRecovery_RespectsNonRetryableStopReasons(t *testing.T) {
	t.Run("halted keeps its contract", func(t *testing.T) {
		e := &proposalEnvelope{
			StopReason:   "halted",
			Recovery:     RecoveryFor("halted"),
			TranscriptID: "sha256:abc",
		}
		want := e.Recovery.Recommended
		e.applyTranscriptRecovery()
		if e.Recovery.Retryable {
			t.Error("a halted run with a transcript must stay non-retryable")
		}
		if e.Recovery.Recommended != want {
			t.Errorf("halted advice changed: %q -> %q", want, e.Recovery.Recommended)
		}
	})
	t.Run("timeout gains the continuation route", func(t *testing.T) {
		e := &proposalEnvelope{
			StopReason:   "timeout",
			Recovery:     RecoveryFor("timeout"),
			TranscriptID: "sha256:abc",
		}
		e.applyTranscriptRecovery()
		if !e.Recovery.Retryable {
			t.Error("a timeout stays retryable")
		}
		if !strings.Contains(e.Recovery.Recommended, "continue_from") {
			t.Errorf("timeout advice must name the continuation route: %q", e.Recovery.Recommended)
		}
	})
	t.Run("omitted transcript on a retryable stop stays honest", func(t *testing.T) {
		e := &proposalEnvelope{
			StopReason:        "timeout",
			Recovery:          RecoveryFor("timeout"),
			TranscriptOmitted: true,
		}
		e.applyTranscriptRecovery()
		if !strings.Contains(e.Recovery.Recommended, "too large to retain") {
			t.Errorf("omitted advice must say nothing was kept: %q", e.Recovery.Recommended)
		}
	})
}
