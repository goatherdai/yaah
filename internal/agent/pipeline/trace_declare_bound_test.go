package pipeline

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/types"
)

// blockingSink hangs its FIRST Append until the append context ends, standing
// in for a slow or wedged trace backend — the condition the start-of-call
// declaration must not be able to impose on the dispatch path.
type blockingSink struct {
	inner TraceSink
	mu    sync.Mutex
	calls int
}

func (s *blockingSink) Append(ctx context.Context, auth kerneltrace.AppendContext, batch kerneltrace.AppendBatch) (kerneltrace.AppendReceipt, error) {
	s.mu.Lock()
	s.calls++
	first := s.calls == 1
	s.mu.Unlock()
	if first {
		<-ctx.Done()
		return kerneltrace.AppendReceipt{}, ctx.Err()
	}
	return s.inner.Append(ctx, auth, batch)
}

func (s *blockingSink) PublishFrontier(ctx context.Context, auth kerneltrace.AppendContext, spec kerneltrace.FrontierSpec) (kerneltrace.Frontier, error) {
	return s.inner.PublishFrontier(ctx, auth, spec)
}

func (s *blockingSink) Close(ctx context.Context) error { return s.inner.Close(ctx) }

// TestDeclareTool_BoundedByTimeout pins the bound on the start-of-call
// declaration (yaah-4nsi review r2): the write runs on the DISPATCH path, so a
// backend that never answers must cost the trace this one fact — never the tool
// call its start. DeclareTool returns nil promptly, the call proceeds, and
// PostTool's fallback still records the call as a declaration+capture pair.
func TestDeclareTool_BoundedByTimeout(t *testing.T) {
	// Shorten the production bound for this test only.
	prev := declareAppendTimeout
	declareAppendTimeout = 20 * time.Millisecond
	t.Cleanup(func() { declareAppendTimeout = prev })

	store, err := kerneltrace.NewSQLiteTraceStore(filepath.Join(t.TempDir(), "trace.sqlite"))
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })

	m := NewGoatherdTraceMiddleware(&blockingSink{inner: kernelTraceSink{store: store}}, "test-session")

	declared := make(chan *ToolDecl, 1)
	go func() {
		declared <- m.DeclareTool(context.Background(), "write", `{"filePath":"a.go"}`, "call-1")
	}()

	select {
	case decl := <-declared:
		if decl != nil {
			t.Fatalf("token = %+v, want nil: the declaration append timed out", decl)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("DeclareTool did not return: the declaration append is unbounded on the dispatch path")
	}

	// The call ran anyway. A result without a token writes the pair, so the
	// trace still holds intent-then-outcome for it.
	if _, err := m.PostTool(context.Background(), []ToolResult{{
		Name:    "write",
		Args:    `{"filePath":"a.go"}`,
		Result:  "ok",
		CallID:  "call-1",
		Outcome: types.ToolOutcomeOK,
	}}, &Step{}); err != nil {
		t.Fatalf("PostTool must swallow a trace failure: %v", err)
	}

	slice := readSessionFacts(t, store, "test-session")
	ids := slice.FactIDs()
	if len(ids) != 2 {
		t.Fatalf("fact count = %d, want 2 (the fallback declaration and its capture)", len(ids))
	}
	if got := factRecord(t, slice, ids[0]).Envelope.Mode; got != kerneltrace.Declaration {
		t.Errorf("first fact mode = %v, want the declaration", got)
	}
	if got := factRecord(t, slice, ids[1]).Envelope.Mode; got != kerneltrace.Capture {
		t.Errorf("second fact mode = %v, want the capture", got)
	}
}

// TestToolCapturePayload_ReservesMiddlewareOwnedKeys pins that the middleware's
// own payload names stay middleware-owned on the capture half too: a tool that
// attaches an observation called "args" or "cmd" must not be able to overwrite
// the call's args or its shell command (yaah-4nsi review r2). The observation it
// legitimately owns — file_existed — still rides the capture.
func TestToolCapturePayload_ReservesMiddlewareOwnedKeys(t *testing.T) {
	payload := toolCapturePayload(ToolResult{
		Name:    "write",
		Outcome: types.ToolOutcomeOK,
		Meta: map[string]any{
			"args":         `{"filePath":"someone-elses.go"}`,
			"cmd":          "rm -rf /tmp/x",
			"file_existed": true,
		},
	})
	if _, ok := payload["args"]; ok {
		t.Errorf("capture payload = %v, want no tool-supplied args key", payload)
	}
	if _, ok := payload["cmd"]; ok {
		t.Errorf("capture payload = %v, want no tool-supplied cmd key", payload)
	}
	if payload[types.SupervisionKeyFileExisted] != true {
		t.Errorf("capture payload = %v, want the tool's own observation kept", payload)
	}
}
