package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/pubsub"
	"github.com/goatherdai/yaah/internal/types"
)

// TestBuildTurnRequestOpenTodoNotice pins the run-start notice (yaah-dax8):
// a run whose first request is built while the session's todo list holds
// non-terminal items tells the model, once, how many remain open — the
// notice is transient (appended to the request only, never to the working
// messages) and fires only on the first iteration of the run.
func TestBuildTurnRequestOpenTodoNotice(t *testing.T) {
	messages := []types.Message{types.UserMsg("hello")}

	l := NewLoop(nil, personaSeamRegistry(t), WithMessages(messages))
	l.CtxMgr = &ContextManager{}
	l.Config.OpenTodos = func() int { return 2 }

	ctx := context.Background()
	step, req, err := l.buildTurnRequest(ctx, 0, messages, pipeline.NewPipeline(), nil)
	if err != nil {
		t.Fatalf("buildTurnRequest() error: %v", err)
	}
	if len(req.Messages) == 0 {
		t.Fatal("the request carries no messages")
	}
	last := req.Messages[len(req.Messages)-1]
	if !strings.Contains(last.Content, "2 todo item(s)") {
		t.Fatalf("the open-todo notice is missing from the first request: %q", last.Content)
	}
	if !strings.HasPrefix(last.Content, "[system] Todo notice:") {
		t.Fatalf("the notice does not read as a harness notice: %q", last.Content)
	}

	// Transient: the working messages the loop keeps are untouched, so the
	// notice is never persisted and never seen by the second iteration.
	if len(step.Messages) != 1 || step.Messages[0].Content != "hello" {
		t.Fatalf("the notice leaked into the working messages: %+v", step.Messages)
	}

	// Only the run's first request carries it.
	_, req2, err := l.buildTurnRequest(ctx, 1, messages, pipeline.NewPipeline(), nil)
	if err != nil {
		t.Fatalf("buildTurnRequest(iter 1) error: %v", err)
	}
	for _, m := range req2.Messages {
		if strings.Contains(m.Content, "Todo notice") {
			t.Fatal("the open-todo notice fired on a later iteration")
		}
	}
}

// TestBuildTurnRequestNoOpenTodosNoNotice pins the quiet cases: an empty or
// all-terminal list injects nothing, and a session without the hook (no
// todo surface) never consults one.
func TestBuildTurnRequestNoOpenTodosNoNotice(t *testing.T) {
	messages := []types.Message{types.UserMsg("hello")}

	for name, open := range map[string]int{"all terminal": 0} {
		t.Run(name, func(t *testing.T) {
			l := NewLoop(nil, personaSeamRegistry(t), WithMessages(messages))
			l.CtxMgr = &ContextManager{}
			l.Config.OpenTodos = func() int { return open }
			_, req, err := l.buildTurnRequest(context.Background(), 0, messages, pipeline.NewPipeline(), nil)
			if err != nil {
				t.Fatalf("buildTurnRequest() error: %v", err)
			}
			for _, m := range req.Messages {
				if strings.Contains(m.Content, "Todo notice") {
					t.Fatalf("a %s list injected a notice", name)
				}
			}
		})
	}

	t.Run("no hook", func(t *testing.T) {
		l := NewLoop(nil, personaSeamRegistry(t), WithMessages(messages))
		l.CtxMgr = &ContextManager{}
		_, req, err := l.buildTurnRequest(context.Background(), 0, messages, pipeline.NewPipeline(), nil)
		if err != nil {
			t.Fatalf("buildTurnRequest() error: %v", err)
		}
		for _, m := range req.Messages {
			if strings.Contains(m.Content, "Todo notice") {
				t.Fatal("a session with no todo hook injected a notice")
			}
		}
	})
}

// TestPublishDoneCarriesOpenTodos pins the run-end count's source
// (yaah-dax8, Robin r2): publishDone reads the session's store through the
// loop's own hook — after the run's last todowrite executed — and rides
// the count on the event, because a view reading its control-plane copy
// races the final Todos update across the two queues. No hook, no count.
func TestPublishDoneCarriesOpenTodos(t *testing.T) {
	capture := func(hook func() int) *DoneEvent {
		broker := pubsub.NewBroker[Event]()
		t.Cleanup(broker.Close)
		ch := broker.Subscribe("test", 4)
		l := &Loop{}
		l.broker = broker
		l.brokerView = NewBrokerView(broker, NoopView{})
		t.Cleanup(l.brokerView.Close)
		l.Config.OpenTodos = hook
		response := "done"
		var runErr error
		l.publishDone(&response, &runErr)
		select {
		case ev := <-ch:
			done, ok := ev.(*DoneEvent)
			if !ok {
				t.Fatalf("publishDone delivered %T, want *DoneEvent", ev)
			}
			return done
		default:
			t.Fatal("publishDone delivered no DoneEvent")
			return nil
		}
	}

	if got := capture(func() int { return 3 }); got.OpenTodos != 3 {
		t.Fatalf("DoneEvent.OpenTodos = %d, want the hook's 3", got.OpenTodos)
	}
	if got := capture(nil); got.OpenTodos != 0 {
		t.Fatalf("DoneEvent.OpenTodos = %d with no hook, want 0", got.OpenTodos)
	}
}
