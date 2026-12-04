package host

// telemetry.go is the host-side OTel projection of a workflow run. The
// scheduler's event stream stays deterministic and stdlib-only; this observer
// consumes the same ProgressEvent a view consumes and turns node lifecycle
// facts into spans that can be queried in SigNoz.

import (
	"context"

	"go.opentelemetry.io/otel/trace"

	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/workflow/exec"
)

// startRunTelemetry opens the run span and returns a progress callback that
// chains the caller's own callback. The returned finish function ends every
// node span that a cancelled or aborted run left open.
func startRunTelemetry(ctx context.Context, caller func(exec.ProgressEvent), specPath string) (context.Context, func(exec.ProgressEvent), func(exec.Result, error)) {
	runCtx, runSpan := observability.StartWorkflowRun(ctx, specPath)
	observability.RecordWorkflowRunActive(runCtx, 1)

	spans := map[string]nodeSpan{}
	finished := false

	progress := func(p exec.ProgressEvent) {
		if caller != nil {
			caller(p)
		}
		attrs := observability.WorkflowNodeAttrs{
			RunID:      p.RunID,
			NodePath:   p.NodePath,
			NodeID:     p.NodeID,
			NodeKind:   p.NodeKind,
			ScopeID:    p.ScopeID,
			Lane:       p.Lane,
			DispatchID: p.DispatchID,
		}
		switch p.Kind {
		case exec.EventNodeReady:
			if prev, exists := spans[p.NodePath]; exists {
				observability.FinishWorkflowNode(prev.span, "cancelled", "retry")
				prev.span.End()
			}
			_, span := observability.StartWorkflowNode(runCtx, attrs)
			spans[p.NodePath] = nodeSpan{span: span}
		case exec.EventDispatchStarted:
			attrs.Attempt = p.Attempt
			if cur, ok := spans[p.NodePath]; ok {
				cur.span.SetAttributes(observability.DispatchAttributes(attrs)...)
				spans[p.NodePath] = cur
			}
		case exec.EventNodeSucceeded, exec.EventNodeFailed, exec.EventNodeSkipped, exec.EventNodeCancelled:
			if cur, ok := spans[p.NodePath]; ok {
				observability.FinishWorkflowNode(cur.span, nodeStatus(p.Kind), p.Reason)
				cur.span.End()
				delete(spans, p.NodePath)
			}
		}
	}

	finish := func(res exec.Result, err error) {
		if finished {
			return
		}
		finished = true
		for _, cur := range spans {
			observability.FinishWorkflowNode(cur.span, "cancelled", "run ended")
			cur.span.End()
		}
		observability.FinishWorkflowRun(runSpan, res.RunID, string(res.Status), res.Reason, res.Dispatches, res.Elapsed, err)
		runSpan.End()
		observability.RecordWorkflowRunActive(runCtx, -1)
	}

	return runCtx, progress, finish
}

type nodeSpan struct {
	span trace.Span
}

func nodeStatus(kind exec.EventKind) string {
	switch kind {
	case exec.EventNodeSucceeded:
		return "succeeded"
	case exec.EventNodeFailed:
		return "failed"
	case exec.EventNodeSkipped:
		return "skipped"
	case exec.EventNodeCancelled:
		return "cancelled"
	default:
		return ""
	}
}
