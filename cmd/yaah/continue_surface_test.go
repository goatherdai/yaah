package yaah

// continue_surface_test.go — yaah-3p8y (Robin round 1): the web continue ask
// must ride the teardown-aware sseSurface, not the channel-only ctrlSurface.
// The defect these pin: a disconnect that lands BEFORE forwardCtrl drains the
// Continue message from the channel buffer left nobody to send the stop, so
// the run parked for the full AnswerTimeout. With sseSurface the asker waits
// on the stream's own gone channel and returns the instant it closes.

import (
	"context"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/engine"
)

// askContinueAsync runs AskContinue against the surface and reports its
// result, failing the test if it parks past the deadline.
func askContinueAsync(t *testing.T, surface control.Surface) <-chan bool {
	t.Helper()
	out := make(chan bool, 1)
	go func() { out <- control.AskContinue(context.Background(), surface, 5, control.AnswerTimeout) }()
	return out
}

func TestAskContinueWebDisconnectBeforeDeliveryStopsPromptly(t *testing.T) {
	// The prompt is delivered into the stream's buffered channel but no
	// forwardCtrl runs — nobody will ever send the stop. The disconnect
	// alone must release the asker.
	ch := make(chan control.Msg, 64)
	done := make(chan struct{})
	ws := &webServer{ctrlCh: ch, sseDone: done}

	out := askContinueAsync(t, sseSurface{ws: ws})
	select {
	case <-ch: // the prompt reached the stream buffer
	case <-time.After(2 * time.Second):
		t.Fatal("continue prompt never delivered to the stream")
	}

	close(done) // SSE disconnect, prompt still undrained
	select {
	case cont := <-out:
		if cont {
			t.Fatal("a disconnected stream told the loop to continue")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("asker parked past the disconnect — the gone channel is not wired")
	}
}

func TestAskContinueWebNoStreamStops(t *testing.T) {
	// No client connected: sseSurface.Send reports undeliverable and the
	// ask stops immediately rather than waiting for a browser that is not
	// there.
	ws := &webServer{}
	out := askContinueAsync(t, sseSurface{ws: ws})
	select {
	case cont := <-out:
		if cont {
			t.Fatal("a stream-less web session told the loop to continue")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("asker parked with no stream attached")
	}
}

func TestAskContinueWebAnswered(t *testing.T) {
	ch := make(chan control.Msg, 64)
	done := make(chan struct{})
	defer close(done)
	ws := &webServer{ctrlCh: ch, sseDone: done}

	out := askContinueAsync(t, sseSurface{ws: ws})
	var msg control.Msg
	select {
	case msg = <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("continue prompt never delivered")
	}
	cont, ok := msg.(*control.Continue)
	if !ok {
		t.Fatalf("delivered %T, want *control.Continue", msg)
	}
	cont.AnswerCh <- true
	select {
	case cont := <-out:
		if !cont {
			t.Fatal("the user's continue decision was not honored")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("answer never reached the asker")
	}
	// Done closed on the answered exit too.
	select {
	case <-cont.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("Done not closed after the answer")
	}
}

func TestInstallControlBridgesRecordsPromptSurface(t *testing.T) {
	// runPrompt's continue ask reads sess.PromptSurface(); the install must
	// record the same surface the bridges ride so web gets sseSurface.
	s := engine.NewAgentSession(engine.Init{})
	ws := &webServer{}
	surface := sseSurface{ws: ws}
	installControlBridges(s, surface)
	got := s.PromptSurface()
	if _, ok := got.(sseSurface); !ok {
		t.Fatalf("promptSurface = %T, want the installed sseSurface", got)
	}
}
