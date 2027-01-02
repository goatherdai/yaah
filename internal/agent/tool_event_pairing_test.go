package agent

import (
	"context"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/pubsub"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// tool_event_pairing_test.go — the calls the engine does not run still get a
// start and an end: one cancelled while it waited for a concurrency slot, and
// one a middleware removed before dispatch (yaah-77f1.2). A persisted row
// without a matching event pair leaves the live transcript silent about a call
// a resumed transcript shows.

// subscribeEvents subscribes to a loop's broker with room for every event a
// test publishes, so PublishMustDeliver never has to wait for a reader.
func subscribeEvents(t *testing.T, loop *Loop) (*runState, <-chan Event) {
	t.Helper()
	rs := loop.newRunState()
	rs.broker = pubsub.NewBroker[Event]()
	t.Cleanup(rs.broker.Close)
	return rs, rs.broker.Subscribe("test", 64)
}

// drainEvents returns the events published so far. PublishMustDeliver fans out
// synchronously, so everything published before the call is in the channel.
func drainEvents(sub <-chan Event) []Event {
	var out []Event
	for {
		select {
		case ev := <-sub:
			out = append(out, ev)
		default:
			return out
		}
	}
}

// toolEvents splits published events into the per-call-id starts and ends.
type toolEventLog struct {
	starts []*ToolStartEvent
	ends   []*ToolEndEvent
}

func newToolEventLog(events []Event) toolEventLog {
	var log toolEventLog
	for _, ev := range events {
		switch e := ev.(type) {
		case *ToolStartEvent:
			log.starts = append(log.starts, e)
		case *ToolEndEvent:
			log.ends = append(log.ends, e)
		}
	}
	return log
}

// forCall returns the starts and ends carrying the provider call id.
func (l toolEventLog) forCall(callID string) (starts []*ToolStartEvent, ends []*ToolEndEvent) {
	for _, s := range l.starts {
		if s.CallID == callID {
			starts = append(starts, s)
		}
	}
	for _, e := range l.ends {
		if e.CallID == callID {
			ends = append(ends, e)
		}
	}
	return starts, ends
}

// TestNeverStartedToolCallPublishesCancelledPair pins the queue-cancelled
// window: a call whose concurrency slot never arrived is still answered with a
// persisted result row, so the live view must see it too — exactly one start
// and one end, keyed the same way the executed path keys its calls, carrying
// the cancelled status and the error text of the cancellation.
func TestNeverStartedToolCallPublishesCancelledPair(t *testing.T) {
	const (
		sessionID = "sess-queued"
		scope     = "turn-queued"
	)
	var ran int
	var ranMu sync.Mutex
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "echo", result: "ok", callCnt: &ran, mu: &ranMu})

	loop := newTestLoopFromSpec(loopSpec{
		Config:    LoopConfig{SystemPrompt: "test", SessionID: sessionID},
		Registry:  reg,
		Persister: NewSessionPersister(newPersistTestDB(t, sessionID), nil, sessionID),
		Hooks:     &HookEmitter{},
	})
	rs, sub := subscribeEvents(t, loop)
	ctx := withToolCallScope(context.Background(), scope)

	// An executed call first: its key is the one the cancelled call must not
	// reuse, even though both belong to the same turn.
	var messages []types.Message
	rs.executeAndCollect(ctx, []types.ToolCall{{
		ID: "call-1", Type: "function",
		Function: types.ToolCallFn{Name: "echo", Arguments: `{}`},
	}}, &messages)

	// Now a dispatch whose slot never arrives. The only slot is held for the
	// duration, so the queued call cannot race the semaphore against a
	// cancelled context: ctx.Done() is the only ready case.
	loop.toolConcurrency = pipeline.NewToolConcurrencyMiddleware(1)
	if err := loop.toolConcurrency.Acquire(context.Background()); err != nil {
		t.Fatalf("holding the only tool slot: %v", err)
	}
	defer loop.toolConcurrency.Release()
	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()
	cancelledResults := rs.executeAndCollect(cancelledCtx, []types.ToolCall{{
		ID: "call-2", Type: "function",
		Function: types.ToolCallFn{Name: "echo", Arguments: `{"text":"x"}`},
	}}, &messages)

	if got := ran; got != 1 {
		t.Fatalf("tool ran %d time(s), want only the executed call", got)
	}
	if len(cancelledResults) != 1 || cancelledResults[0].Error == nil {
		t.Fatalf("cancelled call results = %+v, want one result carrying its error", cancelledResults)
	}

	log := newToolEventLog(drainEvents(sub))
	execStarts, execEnds := log.forCall("call-1")
	cancelledStarts, cancelledEnds := log.forCall("call-2")
	if len(execStarts) != 1 || len(execEnds) != 1 {
		t.Fatalf("executed call: %d start(s), %d end(s), want one of each", len(execStarts), len(execEnds))
	}
	if len(cancelledStarts) != 1 || len(cancelledEnds) != 1 {
		t.Fatalf("cancelled call: %d start(s), %d end(s), want exactly one of each", len(cancelledStarts), len(cancelledEnds))
	}
	if cancelledStarts[0].Key == "" || cancelledStarts[0].Key != cancelledEnds[0].Key {
		t.Fatalf("cancelled pair keys = %q/%q, want one non-empty key",
			cancelledStarts[0].Key, cancelledEnds[0].Key)
	}
	if cancelledStarts[0].Key == execStarts[0].Key {
		t.Fatalf("cancelled call reused the executed call's key %q", cancelledStarts[0].Key)
	}
	end := cancelledEnds[0]
	if end.Outcome != types.ToolOutcomeCancelled {
		t.Errorf("cancelled end outcome = %q, want %q", end.Outcome, types.ToolOutcomeCancelled)
	}
	if end.Error == "" {
		t.Error("cancelled end carries no error text")
	}
	if end.TurnID != scope || cancelledStarts[0].TurnID != scope {
		t.Errorf("cancelled pair turn ids = %q/%q, want %q", cancelledStarts[0].TurnID, end.TurnID, scope)
	}

	// Live and resume agree: the persisted row carries the same status.
	var outcome string
	var found bool
	for _, m := range messages {
		if m.ToolCallID == "call-2" {
			outcome, found = string(m.Outcome), true
		}
	}
	if !found {
		t.Fatal("no persisted row for the cancelled call")
	}
	if outcome != string(types.ToolOutcomeCancelled) {
		t.Errorf("persisted outcome = %q, want %q", outcome, types.ToolOutcomeCancelled)
	}
}

// TestStrippedCallsPublishOnePairEach pins the middleware-stripped window: a
// call removed before dispatch (approval denial, supervisor-guard denial,
// inline-limit drop) is answered by a synthesized result row, so it also gets
// its start/end pair — published once, keyed through the same helper, and
// carrying the status that row does. A refusal is a failure to the model; a
// capacity drop is not.
func TestStrippedCallsPublishOnePairEach(t *testing.T) {
	const (
		sessionID = "sess-stripped"
		scope     = "turn-stripped"
	)
	tests := []struct {
		name       string
		message    func() types.Message
		apply      func(t *testing.T, step *pipeline.Step, msg *types.Message)
		strippedID string
		want       types.ToolOutcome
		wantError  bool
	}{
		{
			name: "approval denial",
			message: func() types.Message {
				return types.AssistantMsg("", []types.ToolCall{{
					ID: "deny-1", Type: "function",
					Function: types.ToolCallFn{Name: "bash", Arguments: `{"command":"ls"}`},
				}})
			},
			apply: func(t *testing.T, step *pipeline.Step, msg *types.Message) {
				t.Helper()
				l := newTestLoopFromSpec(loopSpec{CtxMgr: &ContextManager{}, Registry: tools.NewRegistry(), Config: LoopConfig{ApprovalMode: "deny"}})
				if _, err := l.buildPipeline().RunPostModel(context.Background(), msg, step); err != nil {
					t.Fatalf("approval PostModel: %v", err)
				}
			},
			strippedID: "deny-1",
			want:       types.ToolOutcomeError,
			wantError:  true,
		},
		{
			name: "supervisor guard denial",
			message: func() types.Message {
				return types.AssistantMsg("", []types.ToolCall{{
					ID: "guard-1", Type: "function",
					Function: types.ToolCallFn{Name: "read", Arguments: `{"path":"a"}`},
				}})
			},
			apply: func(t *testing.T, step *pipeline.Step, msg *types.Message) {
				t.Helper()
				guard := pipeline.NewSupervisorGuardMiddleware(
					func(ownerID, toolName, argsJSON string) string { return "denied by the test guard" },
					"owner-1", nil)
				if _, err := guard.PostModel(context.Background(), msg, step); err != nil {
					t.Fatalf("supervisor guard PostModel: %v", err)
				}
			},
			strippedID: "guard-1",
			want:       types.ToolOutcomeError,
			wantError:  true,
		},
		{
			// Two calls, a limit of one: the second never runs, and nothing
			// was wrong with it.
			name: "inline limit drop",
			message: func() types.Message {
				return types.AssistantMsg("", []types.ToolCall{
					{ID: "read-1", Type: "function", Function: types.ToolCallFn{Name: "read", Arguments: `{"path":"a"}`}},
					{ID: "read-2", Type: "function", Function: types.ToolCallFn{Name: "read", Arguments: `{"path":"b"}`}},
				})
			},
			apply: func(t *testing.T, step *pipeline.Step, msg *types.Message) {
				t.Helper()
				if _, err := pipeline.NewInlineLimitMiddleware(1).PostModel(context.Background(), msg, step); err != nil {
					t.Fatalf("inline limit PostModel: %v", err)
				}
			},
			strippedID: "read-2",
			want:       types.ToolOutcomeCancelled,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reg := tools.NewRegistry()
			reg.Register(&fakeTool{name: "read", result: "contents"})
			loop := newTestLoopFromSpec(loopSpec{
				Config:    LoopConfig{SystemPrompt: "test", SessionID: sessionID},
				Registry:  reg,
				Persister: NewSessionPersister(newPersistTestDB(t, sessionID), nil, sessionID),
				Hooks:     &HookEmitter{},
			})
			rs, sub := subscribeEvents(t, loop)

			msg := tc.message()
			step := &pipeline.Step{}
			tc.apply(t, step, &msg)

			ctx := withToolCallScope(context.Background(), scope)
			var messages []types.Message
			if err := rs.executeToolPhase(ctx, 1, msg, &messages, &step, pipeline.NewPipeline(), trace.Span(nil)); err != nil {
				t.Fatalf("executeToolPhase: %v", err)
			}

			log := newToolEventLog(drainEvents(sub))
			starts, ends := log.forCall(tc.strippedID)
			if len(starts) != 1 || len(ends) != 1 {
				t.Fatalf("%d start(s) and %d end(s) for the stripped call, want exactly one pair",
					len(starts), len(ends))
			}
			if starts[0].Key == "" || starts[0].Key != ends[0].Key {
				t.Fatalf("stripped pair keys = %q/%q, want one non-empty key", starts[0].Key, ends[0].Key)
			}
			end := ends[0]
			if end.Outcome != tc.want {
				t.Errorf("end outcome = %q, want %q", end.Outcome, tc.want)
			}
			if gotErr := end.Error != ""; gotErr != tc.wantError {
				t.Errorf("end error = %q, want error present = %v", end.Error, tc.wantError)
			}
			if starts[0].TurnID != scope || end.TurnID != scope {
				t.Errorf("stripped pair turn ids = %q/%q, want %q", starts[0].TurnID, end.TurnID, scope)
			}

			// Every call of the turn has its own key: a stripped call must not
			// share one with an executed call (the inline case dispatches one).
			seen := map[string]string{}
			for _, s := range log.starts {
				if prev, dup := seen[s.Key]; dup {
					t.Fatalf("key %q used by both %q and %q", s.Key, prev, s.CallID)
				}
				seen[s.Key] = s.CallID
			}

			// The persisted row carries the same status the event does.
			var outcome string
			var found bool
			for _, m := range messages {
				if m.ToolCallID == tc.strippedID {
					outcome, found = string(m.Outcome), true
				}
			}
			if !found {
				t.Fatalf("no persisted row for the stripped call %q", tc.strippedID)
			}
			if outcome != string(tc.want) {
				t.Errorf("persisted outcome = %q, want %q", outcome, tc.want)
			}
		})
	}
}

// TestToolEventsCarryTheRunTurnID pins the turn cross-link: both tool events
// carry the run's turn id — the same value the run's message rows carry as
// turn_id — so a consumer can join an event to the rows of the interaction
// that produced it. The key's scope half is that same value, so the identity
// an event carries and the turn it names can never disagree.
func TestToolEventsCarryTheRunTurnID(t *testing.T) {
	const sessionID = "sess-turnid"
	reg := tools.NewRegistry()
	reg.Register(&fakeTool{name: "echo", result: "ok"})

	view := &recordingView{}
	loop := newTestLoopFromSpec(loopSpec{
		Config:    LoopConfig{SystemPrompt: "test", MaxLoopCycles: 5, SessionID: sessionID, ApprovalMode: "allow"},
		Provider:  &fakeProvider{responses: toolCallTurnResponses()},
		Registry:  reg,
		View:      view,
		Persister: NewSessionPersister(newPersistTestDB(t, sessionID), nil, sessionID),
		Hooks:     &HookEmitter{},
	})
	if _, err := loop.Run(context.Background(), "go"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	rows, err := loop.Persister.DB().GetMessages(sessionID)
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	var rowTurnID string
	for _, r := range rows {
		if r.TurnID != "" {
			rowTurnID = r.TurnID
			break
		}
	}
	if rowTurnID == "" {
		t.Fatal("no persisted row carries a turn id")
	}

	log := newToolEventLog(view.eventsOfType())
	if len(log.starts) != 1 || len(log.ends) != 1 {
		t.Fatalf("%d start(s) and %d end(s), want one of each", len(log.starts), len(log.ends))
	}
	for _, ev := range []struct {
		kind, key, turnID string
	}{
		{"start", log.starts[0].Key, log.starts[0].TurnID},
		{"end", log.ends[0].Key, log.ends[0].TurnID},
	} {
		if ev.turnID != rowTurnID {
			t.Errorf("%s TurnID = %q, want the rows' turn id %q", ev.kind, ev.turnID, rowTurnID)
		}
		// scopeOf is toolcall_test.go's reader of a key's scope half.
		if got := keyScope(ev.key); got != ev.turnID {
			t.Errorf("%s key %q names scope %q but carries TurnID %q", ev.kind, ev.key, got, ev.turnID)
		}
	}
}

// keyScope returns the scope half of a tool call key ("<scope>.<ordinal>").
func keyScope(key string) string {
	for i := len(key) - 1; i >= 0; i-- {
		if key[i] == '.' {
			return key[:i]
		}
	}
	return key
}

// An empty refusal reason is a legal strip (stripDecision); the end a
// consumer reads must still say the call failed, or a view settling from
// Error alone shows a refused call as a success (yaah-77f1).
func TestPublishStrippedCallNeverEmitsAnEmptyError(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{SystemPrompt: "test", MaxLoopCycles: 5}})
	rs, sub := subscribeEvents(t, loop)
	rs.publishStrippedCall(context.Background(), pipeline.StrippedCall{
		Call:    types.ToolCall{ID: "deny-empty", Function: types.ToolCallFn{Name: "bash", Arguments: "{}"}},
		Result:  types.ToolFailedMsg("deny-empty", "bash", ""),
		Outcome: types.ToolOutcomeError,
	})
	ends := newToolEventLog(drainEvents(sub)).ends
	if len(ends) != 1 {
		t.Fatalf("%d end(s), want one", len(ends))
	}
	if ends[0].Outcome != types.ToolOutcomeError || ends[0].Error == "" {
		t.Errorf("end = outcome %q, error %q; want an error end with a non-empty Error", ends[0].Outcome, ends[0].Error)
	}
}
