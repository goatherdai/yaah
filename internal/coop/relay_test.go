package coop

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// The bus rules this file pins: a note is delivered exactly once, only to its
// recipient, only while both ends are joined, and the transcript records what
// was sent in seq order.

func TestInboxDeliversExactlyOnce(t *testing.T) {
	b := NewBus()
	a := b.Join("developer")
	c := b.Join("developer")
	if a == c {
		t.Fatalf("two joins got one address: %q", a)
	}
	if _, err := b.Send(a, c, "hello"); err != nil {
		t.Fatalf("send: %v", err)
	}
	first := b.Inbox(c)
	if len(first) != 1 || first[0].Text != "hello" {
		t.Fatalf("first inbox = %+v, want one message", first)
	}
	if again := b.Inbox(c); len(again) != 0 {
		t.Fatalf("second inbox = %+v, want nothing (a note is read exactly once)", again)
	}
}

func TestPerRecipientIsolation(t *testing.T) {
	b := NewBus()
	a := b.Join("a")
	c := b.Join("c")
	d := b.Join("d")
	if _, err := b.Send(a, c, "for c only"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got := b.Inbox(d); len(got) != 0 {
		t.Fatalf("a third worker saw %+v; mail is addressed", got)
	}
	if got := b.Inbox(c); len(got) != 1 {
		t.Fatalf("recipient saw %+v, want one message", got)
	}
}

func TestSendRefusesUnknownEnds(t *testing.T) {
	b := NewBus()
	a := b.Join("a")
	if _, err := b.Send(a, "nobody-9", "hi"); !errors.Is(err, ErrUnknownRecipient) {
		t.Fatalf("send to unknown recipient = %v, want ErrUnknownRecipient", err)
	}
	if _, err := b.Send("ghost-1", a, "hi"); !errors.Is(err, ErrUnknownSender) {
		t.Fatalf("send from unknown sender = %v, want ErrUnknownSender", err)
	}
	if _, err := b.Send(a, a, "   "); err == nil {
		t.Fatal("an empty note must be refused")
	}
}

func TestEmptyInbox(t *testing.T) {
	b := NewBus()
	a := b.Join("a")
	if got := b.Inbox(a); len(got) != 0 {
		t.Fatalf("inbox = %+v, want empty", got)
	}
}

func TestAwaitInboxReturnsOnArrivalAndOnCancellation(t *testing.T) {
	b := NewBus()
	a := b.Join("a")
	c := b.Join("c")

	arrived := make(chan []Message, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		arrived <- b.AwaitInbox(ctx, c)
	}()
	// Give the waiter a moment to block, then send.
	time.Sleep(20 * time.Millisecond)
	if _, err := b.Send(a, c, "wake up"); err != nil {
		t.Fatalf("send: %v", err)
	}
	select {
	case got := <-arrived:
		if len(got) != 1 || got[0].Text != "wake up" {
			t.Fatalf("awaited inbox = %+v, want the sent note", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AwaitInbox did not return on arrival")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	if got := b.AwaitInbox(ctx, c); len(got) != 0 {
		t.Fatalf("cancelled await = %+v, want empty", got)
	}
	if el := time.Since(start); el > time.Second {
		t.Fatalf("cancelled await took %v; it must return on ctx.Done", el)
	}
}

func TestTranscriptOrder(t *testing.T) {
	b := NewBus()
	// A pinned clock keeps the ordering assertions off wall time: Seq, text and
	// stamp all index off the same send, so a message that lands between the
	// others is visible in every field rather than only in the seq.
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	sends := 0
	b.SetClock(func() time.Time {
		sends++
		return base.Add(time.Duration(sends) * time.Second)
	})
	a := b.Join("a")
	c := b.Join("c")
	for i := range 3 {
		if _, err := b.Send(a, c, fmt.Sprintf("m%d", i)); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
	}
	tx := b.Transcript()
	if len(tx) != 3 {
		t.Fatalf("transcript has %d messages, want 3", len(tx))
	}
	for i, m := range tx {
		if m.Seq != i+1 {
			t.Errorf("transcript[%d].Seq = %d, want %d", i, m.Seq, i+1)
		}
		if want := fmt.Sprintf("m%d", i); m.Text != want {
			t.Errorf("transcript[%d] = %q, want %q", i, m.Text, want)
		}
		if want := base.Add(time.Duration(i+1) * time.Second); !m.At.Equal(want) {
			t.Errorf("transcript[%d].At = %v, want the pinned clock's %v", i, m.At, want)
		}
	}
	// The transcript is a snapshot: mutating it must not change the bus.
	tx[0].Text = "tampered"
	if b.Transcript()[0].Text != "m0" {
		t.Fatal("Transcript exposed the bus's own slice")
	}
}

func TestConcurrentSenders(t *testing.T) {
	b := NewBus()
	to := b.Join("to")
	const senders = 8
	froms := make([]string, senders)
	for i := range froms {
		froms[i] = b.Join(fmt.Sprintf("w%d", i))
	}
	var wg sync.WaitGroup
	for _, from := range froms {
		wg.Add(1)
		go func(from string) {
			defer wg.Done()
			for j := range 5 {
				if _, err := b.Send(from, to, fmt.Sprintf("%s-%d", from, j)); err != nil {
					t.Errorf("send: %v", err)
				}
			}
		}(from)
	}
	wg.Wait()
	got := b.Inbox(to)
	if len(got) != senders*5 {
		t.Fatalf("inbox has %d messages, want %d", len(got), senders*5)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Seq <= got[i-1].Seq {
			t.Fatalf("seq is not monotonic: %d then %d", got[i-1].Seq, got[i].Seq)
		}
	}
}

func TestLeaveRetiresTheAddress(t *testing.T) {
	b := NewBus()
	a := b.Join("a")
	c := b.Join("c")
	b.Leave(c)
	if b.Has(c) {
		t.Fatal("Leave left the address on the bus")
	}
	if _, err := b.Send(a, c, "are you there"); !errors.Is(err, ErrUnknownRecipient) {
		t.Fatalf("send to a departed worker = %v, want ErrUnknownRecipient", err)
	}
	// Leaving twice is not an error: a dispatch's teardown may run on a path
	// that already left.
	b.Leave(c)
}

func TestPeersListsOthersOnly(t *testing.T) {
	b := NewBus()
	a := b.Join("developer")
	c := b.Join("reviewer")
	peers := b.Peers(a)
	if len(peers) != 1 || peers[0].Address != c || peers[0].Label != "reviewer" {
		t.Fatalf("peers = %+v, want just the reviewer", peers)
	}
	if got := b.Peers(c); len(got) != 1 || got[0].Address != a {
		t.Fatalf("peers from c = %+v, want just the developer", got)
	}
}

func TestAddressSlug(t *testing.T) {
	cases := map[string]string{
		"developer":      "developer",
		"Code Reviewer":  "code-reviewer",
		"  researcher!!": "researcher",
		"":               "worker",
		"###":            "worker",
	}
	for in, want := range cases {
		if got := addressSlug(in); got != want {
			t.Errorf("addressSlug(%q) = %q, want %q", in, got, want)
		}
	}
}
