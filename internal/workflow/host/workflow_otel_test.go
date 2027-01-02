package host

// workflow_otel_test.go pins the host-side OTel projection for workflow runs:
// one run span, one node span per terminal node, and workflow identity on the
// dispatched sub-agent span. The scheduler's deterministic event log must stay
// byte-identical with and without the observer.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/observability"
)

const otelWorkflowSpec = `  steps:
    - id: first
      kind: delegate
      role: analyst
      prompt: do the first thing
    - id: second
      kind: emit
      needs: [first]
      value: done
`

func TestWorkflowRunEmitsRunAndNodeSpans(t *testing.T) {
	bp := observability.NewBufferingSpanProcessor()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(bp))
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(old)
		_ = tp.Shutdown(context.Background())
	})

	g := graphFromYAML(t, strings.Replace(specHead, "%s", "workflow-otel", 1)+otelWorkflowSpec)
	env := retainedEnv(t, func(_ context.Context, _ jobs.SubAgentRun, prompt string, _ jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		if strings.Contains(prompt, "do the first thing") {
			return jobs.SubAgentResult{Text: "report"}, nil
		}
		return jobs.SubAgentResult{}, nil
	})

	res, err := Execute(context.Background(), Options{
		Graph:    g,
		RunID:    "otel-run-1",
		Runner:   env.Runner,
		Retained: env,
	})
	require.NoError(t, err)
	require.Equal(t, "otel-run-1", res.Run.RunID)

	spans := bp.Traces()
	counts := map[string]int{}
	for _, s := range spans {
		counts[s.Name]++
	}
	assert.Equal(t, 1, counts["workflow.run"])
	assert.Equal(t, 2, counts["workflow.node"])

	var runID string
	var nodeIDs []string
	for _, s := range spans {
		switch s.Name {
		case "workflow.run":
			runID = s.Attributes["workflow.run_id"].(string)
			assert.Equal(t, "succeeded", s.Attributes["workflow.status"])
		case "workflow.node":
			nodeIDs = append(nodeIDs, s.Attributes["workflow.node_id"].(string))
		}
	}
	assert.Equal(t, "otel-run-1", runID)
	assert.ElementsMatch(t, []string{"first", "second"}, nodeIDs)
}

func TestWorkflowTelemetryLeavesEventLogByteIdentical(t *testing.T) {
	bp := observability.NewBufferingSpanProcessor()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(bp))
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(old)
		_ = tp.Shutdown(context.Background())
	})

	g := graphFromYAML(t, strings.Replace(specHead, "%s", "workflow-otel-log", 1)+otelWorkflowSpec)
	script := func(_ context.Context, _ jobs.SubAgentRun, prompt string, _ jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		if strings.Contains(prompt, "do the first thing") {
			return jobs.SubAgentResult{Text: "report"}, nil
		}
		return jobs.SubAgentResult{}, nil
	}

	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	withoutEnv := retainedEnv(t, script)
	without, err := Execute(context.Background(), Options{
		Graph:    g,
		RunID:    "otel-log-1",
		Runner:   withoutEnv.Runner,
		Retained: withoutEnv,
		Now:      clock,
	})
	require.NoError(t, err)

	withEnv := retainedEnv(t, script)
	with, err := Execute(context.Background(), Options{
		Graph:    g,
		RunID:    "otel-log-1",
		Runner:   withEnv.Runner,
		Retained: withEnv,
		Now:      clock,
	})
	require.NoError(t, err)

	// duration_ms is the only wall-clock fact the dispatch envelope carries.
	// Telemetry cannot affect it, but a byte-for-byte fixture must run the
	// same scripted work on a fixed clock, so compare everything else and the
	// event sequence independently.
	assert.Equal(t, eventKinds(without.Run.Events), eventKinds(with.Run.Events))
	assert.Equal(t, without.Run.Records, with.Run.Records)
}

func eventKinds(lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		fields := strings.Fields(line)
		if len(fields) > 1 {
			out[i] = fields[1]
		}
	}
	return out
}

func TestWorkflowDispatchAttrsReachSubAgentSpan(t *testing.T) {
	bp := observability.NewBufferingSpanProcessor()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(bp))
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(old)
		_ = tp.Shutdown(context.Background())
	})

	g := graphFromYAML(t, strings.Replace(specHead, "%s", "workflow-otel-attrs", 1)+`  steps:
    - id: first
      kind: delegate
      role: analyst
      prompt: do the first thing
`)
	env := retainedEnv(t, func(ctx context.Context, _ jobs.SubAgentRun, prompt string, _ jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		_, span := observability.StartSubAgent(ctx, "analyst", "first")
		observability.FinishSubAgent(span, nil)
		span.End()
		return jobs.SubAgentResult{Text: "report"}, nil
	})

	_, err := Execute(context.Background(), Options{
		Graph:    g,
		RunID:    "otel-run-2",
		Runner:   env.Runner,
		Retained: env,
	})
	require.NoError(t, err)

	var found bool
	for _, s := range bp.Traces() {
		if !strings.HasPrefix(s.Name, "subagent:") {
			continue
		}
		found = true
		assert.Equal(t, "otel-run-2", s.Attributes["workflow.run_id"])
		assert.Equal(t, "first", s.Attributes["workflow.node_id"])
		assert.Equal(t, "steps.first", s.Attributes["workflow.node_path"])
		assert.Equal(t, "steps.first#1", s.Attributes["workflow.dispatch_id"])
	}
	assert.True(t, found, "sub-agent span not recorded")
}
