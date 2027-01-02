package host

// workflow_otel_extra_test.go pins the retry and Resume telemetry paths with
// deterministic fixtures: a retry re-ready is driven through the progress
// observer directly, and Resume uses a checkpoint stopped after its first save.

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/workflow/exec"
)

func installTestTraces(t *testing.T) *observability.BufferingSpanProcessor {
	t.Helper()
	bp := observability.NewBufferingSpanProcessor()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(bp))
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(old)
		_ = tp.Shutdown(context.Background())
	})
	return bp
}

func TestWorkflowRetrySpansAreEndedAndExported(t *testing.T) {
	bp := installTestTraces(t)
	ctx, progress, finish := startRunTelemetry(context.Background(), nil, "/workflows/retry.yaml")
	require.NotNil(t, ctx)

	p := exec.ProgressEvent{Kind: exec.EventNodeReady, RunID: "otel-retry", NodePath: "steps.flaky", NodeID: "flaky", NodeKind: "delegate", Lane: "proposal"}
	progress(p)
	p.Attempt, p.DispatchID = 1, "steps.flaky#1"
	progress(p)
	progress(exec.ProgressEvent{Kind: exec.EventNodeFailed, RunID: "otel-retry", NodePath: "steps.flaky", Reason: "timeout"})
	progress(p)
	p.Attempt, p.DispatchID = 2, "steps.flaky#2"
	progress(p)
	progress(exec.ProgressEvent{Kind: exec.EventNodeSucceeded, RunID: "otel-retry", NodePath: "steps.flaky"})
	finish(exec.Result{RunID: "otel-retry", Status: exec.RunSucceeded}, nil)

	spans := bp.Traces()
	counts := map[string]int{}
	for _, s := range spans {
		counts[s.Name]++
		if s.Name == "workflow.node" {
			assert.NotEmpty(t, s.End, "retry span must be ended and exported")
		}
	}
	assert.Equal(t, 4, counts["workflow.node"])
	assert.Equal(t, 1, counts["workflow.run"])
}

func TestWorkflowResumeEmitsSpan(t *testing.T) {
	bp := installTestTraces(t)
	g := graphFromYAML(t, strings.Replace(specHead, "%s", "workflow-otel-resume", 1)+`  steps:
    - id: done
      kind: emit
      value: done
`)
	store := newKilledStore(1)
	runner := func(context.Context, jobs.SubAgentRun, string, jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		return jobs.SubAgentResult{}, nil
	}
	_, err := Execute(context.Background(), Options{
		Graph:        g,
		RunID:        "otel-resume",
		Runner:       runner,
		Store:        store,
		ArtifactRoot: t.TempDir(),
	})
	require.Error(t, err, "the first checkpoint must simulate a process kill")

	_, err = Resume(context.Background(), Options{
		Graph:        g,
		Runner:       runner,
		Store:        store,
		ArtifactRoot: t.TempDir(),
	}, "otel-resume")
	require.NoError(t, err)

	counts := map[string]int{}
	for _, s := range bp.Traces() {
		counts[s.Name]++
		assert.NotEmpty(t, s.End, "resumed spans must be ended")
	}
	assert.GreaterOrEqual(t, counts["workflow.run"], 1)
}
