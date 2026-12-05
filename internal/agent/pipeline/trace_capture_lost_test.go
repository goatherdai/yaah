package pipeline_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/agent/supervision"
	"github.com/goatherdai/yaah/internal/types"
)

// loseCaptureSink fails the SECOND append — the call's capture — and passes
// everything else through, so a test can force exactly the trace failure the
// advisory rules must survive (yaah-4nsi review r2).
type loseCaptureSink struct {
	inner pipeline.TraceSink
	mu    sync.Mutex
	calls int
}

func (s *loseCaptureSink) Append(ctx context.Context, auth kerneltrace.AppendContext, batch kerneltrace.AppendBatch) (kerneltrace.AppendReceipt, error) {
	s.mu.Lock()
	s.calls++
	call := s.calls
	s.mu.Unlock()
	if call == 2 {
		return kerneltrace.AppendReceipt{}, errors.New("forced capture append failure")
	}
	return s.inner.Append(ctx, auth, batch)
}

func (s *loseCaptureSink) PublishFrontier(ctx context.Context, auth kerneltrace.AppendContext, spec kerneltrace.FrontierSpec) (kerneltrace.Frontier, error) {
	return s.inner.PublishFrontier(ctx, auth, spec)
}

func (s *loseCaptureSink) Close(ctx context.Context) error { return s.inner.Close(ctx) }

// TestLostWriteCaptureStillWarns pins the end-to-end contract of a lost write
// observation: the write's destructive classification rides the CAPTURE, so when
// that capture cannot be written the middleware reports the loss
// (PipelineConfig.CaptureLost) and the supervision service re-classifies the call
// conservatively — the guidance reaches the sub-agent's steering channel exactly
// as a landed capture would have delivered it. The write here observed
// file_existed=false, which a landed capture PASSES (first-time creation); the
// loss is precisely what makes the advisory conservative.
func TestLostWriteCaptureStillWarns(t *testing.T) {
	store, err := kerneltrace.NewSQLiteTraceStore(filepath.Join(t.TempDir(), "trace.sqlite"))
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	bus := kerneltrace.NewEffectBus(64)
	t.Cleanup(bus.Close)
	store.WithBus(bus)

	mgr := goatherd.NewScopeManager(store)
	if _, err := mgr.Create("sess-root", nil); err != nil {
		t.Fatalf("create root scope: %v", err)
	}
	if _, err := mgr.Create("sub-worker", nil); err != nil {
		t.Fatalf("create scope: %v", err)
	}

	runs := supervision.NewRegistry()
	steer := make(chan string, supervision.SteerBuffer)
	runs.Register("scope:sub-worker", supervision.Run{SteerCh: steer})

	svc := supervision.NewService(mgr, bus, runs, supervision.AdvisoryRules{DestructiveTool: true}, false, false, "scope:sess-root")
	svc.Start("test-supervisor")
	t.Cleanup(svc.Close)

	pipe := pipeline.NewSubAgentPipeline(pipeline.PipelineConfig{
		TraceStore:  &loseCaptureSink{inner: pipeline.TraceSinkOf(store)},
		SessionID:   "sub-worker",
		CaptureLost: svc.NoteLostCapture,
	})
	mw := pipe.GoatherdTraceMiddleware()
	if mw == nil {
		t.Fatal("sub-agent pipeline carries no goatherd_trace middleware")
	}

	decl := mw.DeclareTool(context.Background(), "write", `{"filePath":"a.go","content":"x"}`, "call-1")
	if decl == nil {
		t.Fatal("DeclareTool returned no token")
	}
	if _, err := mw.PostTool(context.Background(), []pipeline.ToolResult{{
		Name:    "write",
		Args:    `{"filePath":"a.go","content":"x"}`,
		Result:  "wrote a.go",
		CallID:  "call-1",
		Outcome: types.ToolOutcomeOK,
		Decl:    decl,
		Meta:    map[string]any{types.SupervisionKeyFileExisted: false},
	}}, &pipeline.Step{}); err != nil {
		t.Fatalf("PostTool must swallow a capture-append failure: %v", err)
	}

	select {
	case g := <-steer:
		if !strings.Contains(g, "destructive") {
			t.Errorf("guidance = %q, want the conservative destructive advisory", g)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a lost write capture produced no advisory: the conservative warn never reached the steering channel")
	}

	// The firing is recorded the same way a rule firing always is: the fact is
	// the record, so the delivery above cannot have invented an unrecorded one.
	slice, err := store.ReadOwnerPrefix(context.Background(), kerneltrace.TrustedReadContext, "sub-worker", 999, kerneltrace.ModeBoth)
	if err != nil {
		t.Fatalf("read trace: %v", err)
	}
	recorded := false
	for _, id := range slice.FactIDs() {
		if slice.FactsByID[id].GetEnvelope().SchemaRef == goatherd.SchemaSupervisorInject {
			recorded = true
		}
	}
	if !recorded {
		t.Error("rule firing not recorded in the trace (want a supervisor:inject fact)")
	}
}

// TestLostCaptureOfPlainToolStaysSilent pins the other side: the report is not
// itself an advisory. A tool nothing classifies destructively (here a read) whose
// capture is lost must not steer the sub-agent, and must not bend the error rate
// either — a trace-store failure is not a tool outcome.
func TestLostCaptureOfPlainToolStaysSilent(t *testing.T) {
	store, err := kerneltrace.NewSQLiteTraceStore(filepath.Join(t.TempDir(), "trace.sqlite"))
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	bus := kerneltrace.NewEffectBus(64)
	t.Cleanup(bus.Close)
	store.WithBus(bus)

	mgr := goatherd.NewScopeManager(store)
	if _, err := mgr.Create("sess-root", nil); err != nil {
		t.Fatalf("create root scope: %v", err)
	}
	if _, err := mgr.Create("sub-worker", nil); err != nil {
		t.Fatalf("create scope: %v", err)
	}
	runs := supervision.NewRegistry()
	steer := make(chan string, supervision.SteerBuffer)
	runs.Register("scope:sub-worker", supervision.Run{SteerCh: steer})

	// Every advisory rule on: a lost capture must still not match them.
	svc := supervision.NewService(mgr, bus, runs, supervision.AdvisoryRules{
		DestructiveTool: true, HighErrorRate: true, StuckDetection: true,
		ErrorRateThreshold: 0.5, ErrorRateWindow: 2,
	}, false, false, "scope:sess-root")
	svc.Start("test-supervisor")
	t.Cleanup(svc.Close)

	for i := 0; i < 4; i++ {
		svc.NoteLostCapture("sub-worker", "read")
	}
	select {
	case g := <-steer:
		t.Fatalf("a lost read capture steered the sub-agent: %q", g)
	case <-time.After(300 * time.Millisecond):
	}
}
