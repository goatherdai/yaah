package observability

// workflow_otel_test.go pins the workflow span/metric helpers used by the
// host-side telemetry projection.

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestWorkflowSpansParentAndCarryIdentity(t *testing.T) {
	bp, cleanup := setupTestTracer(t)
	defer cleanup()

	runCtx, runSpan := StartWorkflowRun(context.Background(), "/workflows/pr-from-issue.yaml")
	_, nodeSpan := StartWorkflowNode(runCtx, WorkflowNodeAttrs{
		RunID:      "run-1",
		NodePath:   "steps.review",
		NodeID:     "review",
		NodeKind:   "delegate",
		Lane:       "report",
		Attempt:    2,
		DispatchID: "steps.review#2",
	})
	FinishWorkflowNode(nodeSpan, "succeeded", "")
	nodeSpan.End()
	FinishWorkflowRun(runSpan, "run-1", "succeeded", "all nodes terminated", 2, 1000000000, nil)
	runSpan.End()

	spans := bp.Traces()
	require.Len(t, spans, 2)
	byName := map[string]RecordedSpan{}
	for _, s := range spans {
		byName[s.Name] = s
	}
	run, ok := byName["workflow.run"]
	require.True(t, ok)
	node, ok := byName["workflow.node"]
	require.True(t, ok)

	assert.Equal(t, "run-1", run.Attributes["workflow.run_id"])
	assert.Equal(t, "/workflows/pr-from-issue.yaml", run.Attributes["workflow.spec_path"])
	assert.Equal(t, "succeeded", run.Attributes["workflow.status"])
	assert.Equal(t, int64(2), run.Attributes["workflow.dispatches"])
	assert.NotEmpty(t, node.SpanID)
	assert.Equal(t, run.SpanID, node.ParentID)
	assert.Equal(t, "run-1", node.Attributes["workflow.run_id"])
	assert.Equal(t, "review", node.Attributes["workflow.node_id"])
	assert.Equal(t, "steps.review", node.Attributes["workflow.node_path"])
	assert.Equal(t, "delegate", node.Attributes["workflow.node_kind"])
	assert.Equal(t, "report", node.Attributes["workflow.lane"])
	assert.Equal(t, int64(2), node.Attributes["workflow.attempt"])
	assert.Equal(t, "steps.review#2", node.Attributes["workflow.dispatch_id"])
}

func TestRecordWorkflowRunActive_UpDownCounter(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	defer func() { _ = mp.Shutdown(context.Background()) }()

	saved := workflowRunsActive
	workflowRunsActive, _ = mp.Meter("yaah").Int64UpDownCounter("yaah.workflow.runs.active")
	defer func() { workflowRunsActive = saved }()

	RecordWorkflowRunActive(context.Background(), 1)
	RecordWorkflowRunActive(context.Background(), 1)
	RecordWorkflowRunActive(context.Background(), -1)

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))
	var got metricdata.Sum[int64]
	found := false
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == "yaah.workflow.runs.active" {
				got, found = m.Data.(metricdata.Sum[int64])
			}
		}
	}
	require.True(t, found, "yaah.workflow.runs.active not collected")
	require.Len(t, got.DataPoints, 1)
	assert.False(t, got.IsMonotonic)
	assert.Equal(t, int64(1), got.DataPoints[0].Value)
}

func TestWorkflowTelemetryNilSafe(t *testing.T) {
	assert.NotPanics(t, func() {
		RecordWorkflowRunActive(context.Background(), 1)
	})
}
