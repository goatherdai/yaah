package yaah

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

// TestServeSteerHandler_HonoursTheEnqueueResult pins the MCP steer tool against
// a FULL steer queue: the session reports the message was not enqueued, and the
// tool must not answer "steered" — the caller would keep believing the running
// turn will see guidance the queue dropped. A free queue is unchanged.
func TestServeSteerHandler_HonoursTheEnqueueResult(t *testing.T) {
	args := json.RawMessage(`{"text":"keep it short"}`)
	var mu sync.Mutex

	t.Run("free queue steers", func(t *testing.T) {
		sess := &agentSession{steerCh: make(chan string, 1)}
		out, err := serveSteerHandler(&mu, &sess)(context.Background(), args)
		if err != nil {
			t.Fatalf("steer with a free queue errored: %v", err)
		}
		if !strings.Contains(out, `"steered"`) {
			t.Fatalf("result = %q, want the steered result", out)
		}
		if got := len(sess.steerCh); got != 1 {
			t.Fatalf("queue holds %d messages, want the steer", got)
		}
	})

	t.Run("full queue reports the drop", func(t *testing.T) {
		// An unbuffered channel with no reader is full by construction.
		sess := &agentSession{steerCh: make(chan string)}
		out, err := serveSteerHandler(&mu, &sess)(context.Background(), args)
		if err == nil {
			t.Fatalf("a dropped steer reported success: %q", out)
		}
		if !strings.Contains(err.Error(), "steer queue is full") {
			t.Fatalf("error = %v, want it to name the full queue", err)
		}
	})
}
