package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/coop"
)

// relayFixture returns a bus with this worker (the tool's `from`) and one peer.
func relayFixture(t *testing.T) (*coop.Bus, *RelayTool, string) {
	t.Helper()
	bus := coop.NewBus()
	self := bus.Join("developer")
	peer := bus.Join("reviewer")
	return bus, &RelayTool{Bus: bus, From: self}, peer
}

func TestRelayToolRejectsUnknownArguments(t *testing.T) {
	_, tool, _ := relayFixture(t)
	_, err := tool.Execute(context.Background(), `{"action":"peers","nope":1}`)
	var unknown *UnknownArgumentError
	if !errors.As(err, &unknown) {
		t.Fatalf("unknown argument = %v, want UnknownArgumentError", err)
	}
}

func TestRelayToolWithoutBusIsHonest(t *testing.T) {
	tool := &RelayTool{}
	out, err := tool.Execute(context.Background(), `{"action":"peers"}`)
	if err == nil {
		t.Fatalf("a relay with no bus returned %q; it must report unavailability, never an empty success", out)
	}
	if !strings.Contains(err.Error(), "no relay is available") {
		t.Fatalf("error = %v, want it to name the missing relay", err)
	}
}

func TestRelaySendThenInboxOnceOnly(t *testing.T) {
	bus, tool, peer := relayFixture(t)
	out, err := tool.Execute(context.Background(), `{"action":"send","to":"`+peer+`","text":"use the shared parser"}`)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if !strings.Contains(out, peer) {
		t.Errorf("send result = %q, want it to name the recipient", out)
	}
	// The note is for the PEER, not the sender.
	if got, _ := tool.Execute(context.Background(), `{"action":"inbox"}`); !strings.Contains(got, "no new messages") {
		t.Fatalf("sender inbox = %q, want nothing", got)
	}
	peerTool := &RelayTool{Bus: bus, From: peer}
	first, err := peerTool.Execute(context.Background(), `{"action":"inbox"}`)
	if err != nil {
		t.Fatalf("inbox: %v", err)
	}
	if !strings.Contains(first, "use the shared parser") || !strings.Contains(first, tool.From) {
		t.Fatalf("inbox = %q, want the relayed text", first)
	}
	second, err := peerTool.Execute(context.Background(), `{"action":"inbox"}`)
	if err != nil {
		t.Fatalf("second inbox: %v", err)
	}
	if !strings.Contains(second, "no new messages") {
		t.Fatalf("second inbox = %q; a note is delivered exactly once", second)
	}
}

func TestRelaySelfSendRefused(t *testing.T) {
	_, tool, _ := relayFixture(t)
	_, err := tool.Execute(context.Background(), `{"action":"send","to":"`+tool.From+`","text":"note to self"}`)
	if err == nil || !strings.Contains(err.Error(), "your own address") {
		t.Fatalf("self send = %v, want a refusal naming the address", err)
	}
}

func TestRelaySendValidatesArguments(t *testing.T) {
	_, tool, peer := relayFixture(t)
	if _, err := tool.Execute(context.Background(), `{"action":"send","text":"x"}`); err == nil {
		t.Error("send without to must fail")
	}
	if _, err := tool.Execute(context.Background(), `{"action":"send","to":"`+peer+`"}`); err == nil {
		t.Error("send without text must fail")
	}
	if _, err := tool.Execute(context.Background(), `{"action":"send","to":"nobody-1","text":"x"}`); !errors.Is(err, coop.ErrUnknownRecipient) {
		t.Errorf("send to an unknown peer = %v, want ErrUnknownRecipient", err)
	}
	if _, err := tool.Execute(context.Background(), `{"action":"explode"}`); err == nil {
		t.Error("unknown action must fail")
	}
}

func TestRelaySendCapsText(t *testing.T) {
	bus, tool, peer := relayFixture(t)
	long := strings.Repeat("x", MaxRelayMessageBytes+500)
	out, err := tool.Execute(context.Background(), `{"action":"send","to":"`+peer+`","text":"`+long+`"}`)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if !strings.Contains(out, "clipped") {
		t.Errorf("result = %q, want it to report the clip", out)
	}
	tx := bus.Transcript()
	if len(tx) != 1 {
		t.Fatalf("transcript has %d messages, want 1", len(tx))
	}
	if len(tx[0].Text) != MaxRelayMessageBytes {
		t.Fatalf("stored text is %d bytes, want the %d cap", len(tx[0].Text), MaxRelayMessageBytes)
	}
}

func TestRelayInboxWaitCapRefused(t *testing.T) {
	_, tool, _ := relayFixture(t)
	_, err := tool.Execute(context.Background(), `{"action":"inbox","wait_seconds":600}`)
	if err == nil || !strings.Contains(err.Error(), "above the cap") {
		t.Fatalf("over-cap wait = %v, want a refusal naming the cap", err)
	}
	if _, err := tool.Execute(context.Background(), `{"action":"inbox","wait_seconds":-1}`); err == nil {
		t.Fatal("a negative wait must be refused")
	}
}

func TestRelayInboxWaitReturnsOnArrival(t *testing.T) {
	bus, tool, peer := relayFixture(t)
	go func() {
		time.Sleep(20 * time.Millisecond)
		_, _ = bus.Send(peer, tool.From, "here is the answer")
	}()
	out, err := tool.Execute(context.Background(), `{"action":"inbox","wait_seconds":5}`)
	if err != nil {
		t.Fatalf("inbox: %v", err)
	}
	if !strings.Contains(out, "here is the answer") {
		t.Fatalf("waited inbox = %q, want the arrived note", out)
	}
}

func TestRelayInboxWaitTimesOutPromptly(t *testing.T) {
	_, tool, _ := relayFixture(t)
	start := time.Now()
	out, err := tool.Execute(context.Background(), `{"action":"inbox","wait_seconds":1}`)
	if err != nil {
		t.Fatalf("inbox: %v", err)
	}
	if !strings.Contains(out, "no new messages") {
		t.Fatalf("timed-out inbox = %q, want an empty result, not an error", out)
	}
	if el := time.Since(start); el < 900*time.Millisecond || el > 5*time.Second {
		t.Fatalf("wait returned after %v, want about the requested second", el)
	}
}

func TestRelayPeersListsPeersAndSelf(t *testing.T) {
	_, tool, peer := relayFixture(t)
	out, err := tool.Execute(context.Background(), `{"action":"peers"}`)
	if err != nil {
		t.Fatalf("peers: %v", err)
	}
	if !strings.Contains(out, tool.From) {
		t.Errorf("peers = %q, want it to name the caller's own address", out)
	}
	if !strings.Contains(out, peer) {
		t.Errorf("peers = %q, want the other worker", out)
	}
}

// TestRelayInboxDoesNotTouchTheBusTranscript pins the pull-based contract from
// the tool's side: reading mail delivers it to the caller and nothing else —
// no injected turn, no state another worker can observe.
func TestRelayInboxDoesNotTouchTheBusTranscript(t *testing.T) {
	bus, tool, peer := relayFixture(t)
	if _, err := bus.Send(peer, tool.From, "status"); err != nil {
		t.Fatalf("send: %v", err)
	}
	before := bus.Transcript()
	if _, err := tool.Execute(context.Background(), `{"action":"inbox"}`); err != nil {
		t.Fatalf("inbox: %v", err)
	}
	after := bus.Transcript()
	if len(before) != len(after) {
		t.Fatalf("transcript grew from %d to %d on a read; a read sends nothing", len(before), len(after))
	}
}

// TestRelayInboxCancelledContextIsNotAnEmptyMailbox pins that a cancelled
// parent context is reported as the cancellation, never as a successful empty
// inbox: a supervisor halt must not read to the model as "no new messages"
// (Robin on PR #589). AwaitInbox returns nil on cancellation, so the tool must
// check the original ctx before rendering a success result.
func TestRelayInboxCancelledContextIsNotAnEmptyMailbox(t *testing.T) {
	_, tool, _ := relayFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out, err := tool.Execute(ctx, `{"action":"inbox","wait_seconds":5}`)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled inbox err = %v (out %q), want context.Canceled", err, out)
	}
	if strings.Contains(out, "no new messages") {
		t.Fatalf("cancelled inbox rendered a success result: %q", out)
	}
}
