package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/goatherdai/yaah/internal/commandgate"
)

type recordingCommandTestTool struct{}

func (recordingCommandTestTool) Name() string            { return "record-only" }
func (recordingCommandTestTool) Description() string     { return "test tool" }
func (recordingCommandTestTool) Schema() json.RawMessage { return json.RawMessage(`{}`) }
func (recordingCommandTestTool) Execute(context.Context, string) (string, error) {
	return "ok", nil
}

func TestRecordingToolCommandAssessmentPresence(t *testing.T) {
	plain := NewRecordingTool(recordingCommandTestTool{}, nil)
	if _, ok := plain.CommandAssessment(`{}`); ok {
		t.Fatal("wrapper reported a command surface for an inner tool without an assessor")
	}
	assessment := plain.AssessCommand(`{}`)
	if assessment.Verdict != commandgate.Ask || !assessment.HumanOnly {
		t.Fatalf("direct assessment without an inner assessor = %+v, want human-only Ask", assessment)
	}

	wrappedBash := NewRecordingTool(&BashTool{}, nil)
	assessment, ok := wrappedBash.CommandAssessment(`{"command":"echo $(id)"}`)
	if !ok || assessment.Verdict != commandgate.Ask || !assessment.HumanOnly {
		t.Fatalf("wrapped bash assessment = %+v, %v; want forwarded human-only Ask", assessment, ok)
	}
}
