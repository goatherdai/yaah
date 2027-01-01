package yaah

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/engine"
)

// TestLaunchWorkflowModeFloor pins the read-only guard: a plan-mode
// session refuses before any resolution or gating happens — the
// workflow_run tool is withheld from the belt in plan mode, and the
// command surfaces must not be a bypass around that floor.
func TestLaunchWorkflowModeFloor(t *testing.T) {
	s := &agentSession{}
	s.SetReadOnly(true)
	_, err := s.LaunchWorkflow("ci")
	if err == nil || !strings.Contains(err.Error(), "read-only session (plan mode)") {
		t.Fatalf("LaunchWorkflow in plan mode = %v, want the mode-floor refusal", err)
	}
}

// TestLaunchWorkflowRequiresSpec pins the argument guard.
func TestLaunchWorkflowRequiresSpec(t *testing.T) {
	s := &agentSession{}
	if _, err := s.LaunchWorkflow(""); err == nil || !strings.Contains(err.Error(), "spec is required") {
		t.Fatalf("LaunchWorkflow(\"\") = %v, want the required-spec refusal", err)
	}
}

// TestLaunchWorkflowUnresolvedSpec pins the resolution guard: a bare
// name no search directory carries is refused, not dispatched.
func TestLaunchWorkflowUnresolvedSpec(t *testing.T) {
	s := &agentSession{}
	_, err := s.LaunchWorkflow("definitely-not-a-workflow-spec-xyz")
	if err == nil {
		t.Fatal("LaunchWorkflow with an unknown name succeeded; want a resolution refusal")
	}
}

// TestLaunchWorkflowSingleFlight pins the gate: while one run holds the
// process-wide slot, a second launch is refused rather than racing the
// runner's run-specific retained runtime.
func TestLaunchWorkflowSingleFlight(t *testing.T) {
	if !workflowRunGate.TryLock() {
		t.Fatal("the workflow run gate was already held before the test")
	}
	defer workflowRunGate.Unlock()
	spec := filepath.Join(t.TempDir(), "spec.yaml")
	if err := os.WriteFile(spec, []byte("apiVersion: yaah.workflow/v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The single-flight gate lives inside the session's workflow-run hook
	// (the engine's LaunchWorkflow only reaches it past the not-wired guard),
	// so the session must carry the real hook for the busy refusal to fire.
	s := engine.NewAgentSession(engine.Init{WorkflowRun: sessionWorkflowRun})
	_, err := s.LaunchWorkflow(spec)
	if err == nil || !strings.Contains(err.Error(), "already in progress") {
		t.Fatalf("LaunchWorkflow while busy = %v, want the single-flight refusal", err)
	}
}
