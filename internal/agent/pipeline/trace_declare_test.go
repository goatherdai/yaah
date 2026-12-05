package pipeline

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/types"
)

// The tests in this file pin intent-before-outcome (yaah-4nsi): a tool call
// declares itself when it STARTS (DeclareTool, from the dispatch goroutine) and
// is observed when it returns (PostTool), so a call that crashes, times out, or
// is killed still leaves a fact naming what it attempted.

func readSessionFacts(t *testing.T, store *kerneltrace.SQLiteTraceStore, owner string) kerneltrace.Slice {
	t.Helper()
	slice, err := store.ReadOwnerPrefix(context.Background(), kerneltrace.TrustedReadContext, owner, 999, kerneltrace.ModeBoth)
	if err != nil {
		t.Fatalf("read trace: %v", err)
	}
	return slice
}

func factRecord(t *testing.T, slice kerneltrace.Slice, id string) kerneltrace.Record {
	t.Helper()
	rec, ok := slice.FactsByID[id].(kerneltrace.Record)
	if !ok {
		t.Fatalf("fact %s is not a Record", id)
	}
	return rec
}

// TestDeclareTool_WritesDeclarationAtStart pins the declaration write on its
// own: one fact, at the call's start, naming the call — before any result
// exists.
func TestDeclareTool_WritesDeclarationAtStart(t *testing.T) {
	m := newTestTraceMiddleware(t)
	startOrdinal := m.Ordinal()

	decl := m.DeclareTool(context.Background(), "ls", `{"path":"."}`, "call-1")
	if decl == nil {
		t.Fatal("DeclareTool returned no token")
	}
	if decl.Ordinal != startOrdinal+1 || m.Ordinal() != startOrdinal+1 {
		t.Fatalf("ordinal = %d (middleware %d), want %d advanced once", decl.Ordinal, m.Ordinal(), startOrdinal+1)
	}

	slice := readSessionFacts(t, testStore(m), "test-session")
	ids := slice.FactIDs()
	if len(ids) != 1 {
		t.Fatalf("fact count = %d, want 1 (the declaration alone)", len(ids))
	}
	if len(decl.FactIDs) != 1 {
		t.Fatalf("token fact ids = %v, want the one declaration fact", decl.FactIDs)
	}
	rec := factRecord(t, slice, ids[0])
	if rec.Envelope.Mode != kerneltrace.Declaration {
		t.Error("the fact written at start must be a declaration")
	}
	if rec.View.KindLabel != "ls" || rec.Envelope.SchemaRef != types.ToolSchemaRef("ls") {
		t.Errorf("declaration = kind %q schema %q, want ls / %q", rec.View.KindLabel, rec.Envelope.SchemaRef, types.ToolSchemaRef("ls"))
	}
	if rec.Body.Payload["tool"] != "ls" {
		t.Errorf("declaration tool = %v, want ls", rec.Body.Payload["tool"])
	}
	if rec.Body.Payload["call_id"] != "call-1" {
		t.Errorf("declaration call_id = %v, want call-1", rec.Body.Payload["call_id"])
	}
}

// TestDeclareTool_ThenPostToolWritesOnlyCapture pins the split: a result
// carrying the token writes ONLY the capture, parented to the declaration, and
// spends no second ordinal.
func TestDeclareTool_ThenPostToolWritesOnlyCapture(t *testing.T) {
	m := newTestTraceMiddleware(t)
	startOrdinal := m.Ordinal()

	decl := m.DeclareTool(context.Background(), "read", `{"filePath":"a.go"}`, "call-7")
	if decl == nil {
		t.Fatal("DeclareTool returned no token")
	}
	if _, err := m.PostTool(context.Background(), []ToolResult{{
		Name:    "read",
		Args:    `{"filePath":"a.go"}`,
		Result:  "body",
		CallID:  "call-7",
		Outcome: types.ToolOutcomeOK,
		Decl:    decl,
	}}, &Step{}); err != nil {
		t.Fatalf("PostTool: %v", err)
	}

	if got := m.Ordinal(); got != startOrdinal+1 {
		t.Fatalf("ordinal = %d, want %d: the capture reuses the declaration's ordinal", got, startOrdinal+1)
	}

	slice := readSessionFacts(t, testStore(m), "test-session")
	ids := slice.FactIDs()
	if len(ids) != 2 {
		t.Fatalf("fact count = %d, want 2 (declaration + capture)", len(ids))
	}
	declRec := factRecord(t, slice, ids[0])
	capRec := factRecord(t, slice, ids[1])
	if declRec.Envelope.Mode != kerneltrace.Declaration {
		t.Error("first fact should be the declaration written at start")
	}
	if len(declRec.Envelope.CausedByIDs) != 0 {
		t.Errorf("declaration parents = %v, want none (it opens the chain)", declRec.Envelope.CausedByIDs)
	}
	if capRec.Envelope.Mode != kerneltrace.Capture {
		t.Error("second fact should be the capture")
	}
	if capRec.View.KindLabel != "read:result" {
		t.Errorf("capture kind = %q, want read:result", capRec.View.KindLabel)
	}
	if len(capRec.Envelope.CausedByIDs) != 1 || capRec.Envelope.CausedByIDs[0] != ids[0] {
		t.Errorf("capture parents = %v, want the declaration receipt %v", capRec.Envelope.CausedByIDs, ids[:1])
	}
	if capRec.Body.Payload["success"] != true {
		t.Errorf("capture success = %v, want true", capRec.Body.Payload["success"])
	}
	if capRec.Body.Payload["tool_call_id"] != "call-7" {
		t.Errorf("capture tool_call_id = %v, want call-7", capRec.Body.Payload["tool_call_id"])
	}
	if _, present := capRec.Body.Payload["args"]; present {
		t.Error("a capture carries the observation, not the request args")
	}
}

// TestPostTool_NoTokenWritesTogetherPair pins the fallback that keeps every
// un-tokened result in the trace exactly as before: declaration then capture,
// for a call the run cancelled before it started.
func TestPostTool_NoTokenWritesTogetherPair(t *testing.T) {
	m := newTestTraceMiddleware(t)
	startOrdinal := m.Ordinal()

	if _, err := m.PostTool(context.Background(), []ToolResult{{
		Name:    "bash",
		Args:    `{"command":"ls"}`,
		Result:  "cancelled",
		Error:   context.Canceled,
		CallID:  "call-9",
		Outcome: types.ToolOutcomeCancelled,
	}}, &Step{}); err != nil {
		t.Fatalf("PostTool: %v", err)
	}

	if got := m.Ordinal(); got != startOrdinal+1 {
		t.Fatalf("ordinal = %d, want %d", got, startOrdinal+1)
	}

	slice := readSessionFacts(t, testStore(m), "test-session")
	ids := slice.FactIDs()
	if len(ids) != 2 {
		t.Fatalf("fact count = %d, want 2 (declaration + capture)", len(ids))
	}
	declRec := factRecord(t, slice, ids[0])
	capRec := factRecord(t, slice, ids[1])
	if declRec.Envelope.Mode != kerneltrace.Declaration || capRec.Envelope.Mode != kerneltrace.Capture {
		t.Fatalf("fact modes = %v / %v, want declaration then capture", declRec.Envelope.Mode, capRec.Envelope.Mode)
	}
	if capRec.Envelope.CausedByIDs[0] != ids[0] {
		t.Errorf("capture parents = %v, want the declaration %v", capRec.Envelope.CausedByIDs, ids[:1])
	}
	if capRec.Body.Payload["outcome"] != "cancelled" {
		t.Errorf("capture outcome = %v, want cancelled", capRec.Body.Payload["outcome"])
	}
	if _, present := capRec.Body.Payload["success"]; present {
		t.Error("a cancelled capture must not carry success (it is neither): the fallback pair keeps today's payload")
	}
}

// TestPostTool_NoTokenCancelledContextWritesTogetherPair pins that the fallback
// pair is cancel-free like the token path: it is exactly the path a call the
// run cancelled before it started takes, so a cancelled context must not
// swallow either half — the declaration is the only record that the call was
// attempted, and the capture is the record of how it ended.
func TestPostTool_NoTokenCancelledContextWritesTogetherPair(t *testing.T) {
	m := newTestTraceMiddleware(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := m.PostTool(ctx, []ToolResult{{
		Name:    "bash",
		Args:    `{"command":"sleep 60"}`,
		Result:  "cancelled",
		Error:   context.Canceled,
		CallID:  "call-9",
		Outcome: types.ToolOutcomeCancelled,
	}}, &Step{}); err != nil {
		t.Fatalf("PostTool: %v", err)
	}

	slice := readSessionFacts(t, testStore(m), "test-session")
	ids := slice.FactIDs()
	if len(ids) != 2 {
		t.Fatalf("fact count = %d, want 2 (a cancelled context must not swallow the fallback pair)", len(ids))
	}
	declRec := factRecord(t, slice, ids[0])
	capRec := factRecord(t, slice, ids[1])
	if declRec.Envelope.Mode != kerneltrace.Declaration || capRec.Envelope.Mode != kerneltrace.Capture {
		t.Fatalf("fact modes = %v / %v, want declaration then capture", declRec.Envelope.Mode, capRec.Envelope.Mode)
	}
	if capRec.Body.Payload["outcome"] != "cancelled" {
		t.Errorf("capture outcome = %v, want cancelled", capRec.Body.Payload["outcome"])
	}
}

// TestDeclareTool_ConcurrentInterleave runs the shape the dispatch actually
// produces: several calls declare from their own goroutines, then their
// captures land from whichever dispatch finished first. Each capture must stay
// parented to its OWN declaration, the intent ids must not collide, and the
// causal graph must stay acyclic. Run under -race.
func TestDeclareTool_ConcurrentInterleave(t *testing.T) {
	m := newTestTraceMiddleware(t)

	const calls = 2
	tools := []string{"read", "write"}
	decls := make([]*ToolDecl, calls)

	var wg sync.WaitGroup
	for i := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decls[i] = m.DeclareTool(context.Background(), tools[i], `{"filePath":"x"}`, "call-"+tools[i])
		}()
	}
	wg.Wait()

	// Captures land in the opposite order, concurrently.
	for i := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.PostTool(context.Background(), []ToolResult{{
				Name:    tools[i],
				Args:    `{"filePath":"x"}`,
				Result:  "ok",
				CallID:  "call-" + tools[i],
				Outcome: types.ToolOutcomeOK,
				Decl:    decls[i],
			}}, &Step{}); err != nil {
				t.Errorf("PostTool: %v", err)
			}
		}()
	}
	wg.Wait()

	for i, d := range decls {
		if d == nil {
			t.Fatalf("declaration %d is nil: the concurrent interleave lost a token", i)
		}
	}
	if decls[0].Ordinal == decls[1].Ordinal {
		t.Fatalf("ordinals collided (%d): two calls shared one append intent", decls[0].Ordinal)
	}

	slice := readSessionFacts(t, testStore(m), "test-session")
	ids := slice.FactIDs()
	if len(ids) != 2*calls {
		t.Fatalf("fact count = %d, want %d (each call declared AND captured)", len(ids), 2*calls)
	}

	declByID := map[string]string{}
	for _, id := range ids {
		rec := factRecord(t, slice, id)
		if rec.Envelope.Mode == kerneltrace.Declaration {
			declByID[id] = rec.View.KindLabel
		}
	}
	if len(declByID) != calls {
		t.Fatalf("declarations = %d, want %d", len(declByID), calls)
	}

	parents := map[string]string{}
	for _, id := range ids {
		rec := factRecord(t, slice, id)
		if rec.Envelope.Mode != kerneltrace.Capture {
			continue
		}
		if len(rec.Envelope.CausedByIDs) != 1 {
			t.Fatalf("capture %s parents = %v, want exactly its declaration", id, rec.Envelope.CausedByIDs)
		}
		parent := rec.Envelope.CausedByIDs[0]
		if _, ok := declByID[parent]; !ok {
			t.Fatalf("capture %s is parented to %s, which is not a declaration", id, parent)
		}
		if got, want := rec.View.KindLabel, declByID[parent]+":result"; got != want {
			t.Errorf("capture %s kind = %q, parented to declaration %q: a capture observed another call's declaration", id, got, declByID[parent])
		}
		parents[parent] = id
	}
	if len(parents) != calls {
		t.Fatalf("captures cover %d declarations, want %d", len(parents), calls)
	}

	if cycle := causalCycle(slice); cycle != "" {
		t.Fatalf("causal graph has a cycle through %s", cycle)
	}

	// The chain tail must belong to the HIGHEST ordinal. Ordering the tail by
	// append completion let a lower ordinal's late receipt move it backwards
	// and strand the higher-ordinal fact outside the frontier cut, which takes
	// the tail's last id (publishFrontier).
	ordinalByFact := map[string]int{}
	for _, d := range decls {
		for _, id := range d.FactIDs {
			ordinalByFact[id] = d.Ordinal
		}
	}
	maxOrdinal, tailFact := -1, ""
	for _, id := range ids {
		rec := factRecord(t, slice, id)
		ord := ordinalByFact[id]
		if rec.Envelope.Mode == kerneltrace.Capture && len(rec.Envelope.CausedByIDs) == 1 {
			ord = ordinalByFact[rec.Envelope.CausedByIDs[0]]
		}
		// >= so a declaration's own capture (same ordinal, later in fact
		// order) is the tail its ordinal advanced to.
		if ord >= maxOrdinal {
			maxOrdinal, tailFact = ord, id
		}
	}
	if tail := m.chainTail(); len(tail) != 1 || tail[0] != tailFact {
		t.Errorf("chain tail = %v, want the highest-ordinal fact %s (ordinal %d)", tail, tailFact, maxOrdinal)
	}
}

// causalCycle returns a fact id that closes a causal cycle, or "" when the
// graph is acyclic. A concurrent declaration must never parent a fact to
// another fact that cites it back.
func causalCycle(slice kerneltrace.Slice) string {
	const (
		unvisited = 0
		open      = 1
		done      = 2
	)
	state := map[string]int{}
	var walk func(id string) string
	walk = func(id string) string {
		switch state[id] {
		case open:
			return id
		case done:
			return ""
		}
		state[id] = open
		for _, parent := range slice.FactsByID[id].GetEnvelope().CausedByIDs {
			if _, ok := slice.FactsByID[parent]; !ok {
				continue
			}
			if cycle := walk(parent); cycle != "" {
				return cycle
			}
		}
		state[id] = done
		return ""
	}
	for _, id := range slice.FactIDs() {
		if cycle := walk(id); cycle != "" {
			return cycle
		}
	}
	return ""
}

// failingSink is a TraceSink whose Nth Append fails, so a test can prove what
// survives a half-written call. Every other call reaches the real store.
type failingSink struct {
	inner  TraceSink
	failAt int

	mu    sync.Mutex
	calls int
}

func (s *failingSink) Append(ctx context.Context, auth kerneltrace.AppendContext, batch kerneltrace.AppendBatch) (kerneltrace.AppendReceipt, error) {
	s.mu.Lock()
	s.calls++
	fail := s.calls == s.failAt
	s.mu.Unlock()
	if fail {
		return kerneltrace.AppendReceipt{}, errors.New("forced append failure")
	}
	return s.inner.Append(ctx, auth, batch)
}

func (s *failingSink) PublishFrontier(ctx context.Context, auth kerneltrace.AppendContext, spec kerneltrace.FrontierSpec) (kerneltrace.Frontier, error) {
	return s.inner.PublishFrontier(ctx, auth, spec)
}

func (s *failingSink) Close(ctx context.Context) error { return s.inner.Close(ctx) }

// TestPostTool_CaptureAppendFailureKeepsDeclaration pins the whole point of
// declaring first: when the capture cannot be written, the declaration is still
// there, readable, and the middleware keeps its chain tail instead of forking
// the next fact off the root.
func TestPostTool_CaptureAppendFailureKeepsDeclaration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.sqlite")
	store, err := kerneltrace.NewSQLiteTraceStore(path)
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })

	sink := &failingSink{inner: kernelTraceSink{store: store}, failAt: 2}
	m := NewGoatherdTraceMiddleware(sink, "test-session")

	decl := m.DeclareTool(context.Background(), "bash", `{"command":"go build"}`, "call-1")
	if decl == nil {
		t.Fatal("DeclareTool returned no token")
	}

	// PostTool logs and continues: a trace failure must never fail the call.
	if _, err := m.PostTool(context.Background(), []ToolResult{{
		Name:    "bash",
		Args:    `{"command":"go build"}`,
		Result:  "ok",
		CallID:  "call-1",
		Outcome: types.ToolOutcomeOK,
		Decl:    decl,
	}}, &Step{}); err != nil {
		t.Fatalf("PostTool must swallow a capture-append failure: %v", err)
	}

	slice := readSessionFacts(t, store, "test-session")
	ids := slice.FactIDs()
	if len(ids) != 1 {
		t.Fatalf("fact count = %d, want 1 (the declaration survives; the capture failed)", len(ids))
	}
	rec := factRecord(t, slice, ids[0])
	if rec.Envelope.Mode != kerneltrace.Declaration || rec.View.KindLabel != "bash" {
		t.Errorf("surviving fact = %v %q, want the bash declaration", rec.Envelope.Mode, rec.View.KindLabel)
	}
	if got, want := m.chainTail(), ids; len(got) != len(want) || got[0] != want[0] {
		t.Errorf("chain tail = %v, want the declaration %v (a failed append must not clear it)", got, want)
	}

	// The next fact still chains onto the surviving declaration.
	if next := m.DeclareTool(context.Background(), "read", `{}`, "call-2"); next == nil {
		t.Fatal("the middleware stopped declaring after one failed capture")
	}
	slice = readSessionFacts(t, store, "test-session")
	last := factRecord(t, slice, slice.FactIDs()[len(slice.FactIDs())-1])
	if len(last.Envelope.CausedByIDs) != 1 || last.Envelope.CausedByIDs[0] != ids[0] {
		t.Errorf("second declaration parents = %v, want the surviving declaration %v", last.Envelope.CausedByIDs, ids)
	}
}

// TestDeclareAndCapture_SurviveCancellation pins that both halves are audit
// facts: a cancelled context still declares (the dispatch may be cancelled the
// instant it starts) and still captures (the capture is the record of why the
// call ended).
func TestDeclareAndCapture_SurviveCancellation(t *testing.T) {
	m := newTestTraceMiddleware(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	decl := m.DeclareTool(ctx, "bash", `{"command":"sleep 60"}`, "call-1")
	if decl == nil {
		t.Fatal("a cancelled context must still declare the call")
	}
	if _, err := m.PostTool(ctx, []ToolResult{{
		Name:    "bash",
		Args:    `{"command":"sleep 60"}`,
		Result:  "cancelled",
		Error:   context.Canceled,
		CallID:  "call-1",
		Outcome: types.ToolOutcomeCancelled,
		Decl:    decl,
	}}, &Step{}); err != nil {
		t.Fatalf("PostTool: %v", err)
	}

	slice := readSessionFacts(t, testStore(m), "test-session")
	ids := slice.FactIDs()
	if len(ids) != 2 {
		t.Fatalf("fact count = %d, want 2 (declaration and capture both land)", len(ids))
	}
	capRec := factRecord(t, slice, ids[1])
	if capRec.Envelope.Mode != kerneltrace.Capture || capRec.Body.Payload["outcome"] != "cancelled" {
		t.Errorf("capture = %v outcome %v, want a cancelled capture", capRec.Envelope.Mode, capRec.Body.Payload["outcome"])
	}
}

// TestRebuildTranscript_IgnoresUnpairedDeclaration pins the consumer side of the
// split: the transcript rebuilds from captures only, so a call that declared
// itself and never returned contributes no message — it cannot invent a result
// for a call that has none.
func TestRebuildTranscript_IgnoresUnpairedDeclaration(t *testing.T) {
	m := newTestTraceMiddleware(t)
	m.StartTurn(context.Background(), 0, "m", "do the thing")
	if decl := m.DeclareTool(context.Background(), "read", `{"filePath":"a.go"}`, "call-1"); decl == nil {
		t.Fatal("DeclareTool returned no token")
	}

	slice := readSessionFacts(t, testStore(m), "test-session")
	transcript := RebuildTranscriptFromSlice(slice, "test-session")
	for _, msg := range transcript.Messages {
		if msg.Role == "tool" {
			t.Fatalf("an unpaired declaration produced a transcript message: %#v", msg)
		}
	}
	if len(transcript.Messages) != 1 || transcript.Messages[0].Role != "user" {
		t.Fatalf("messages = %#v, want just the user turn", transcript.Messages)
	}
}
