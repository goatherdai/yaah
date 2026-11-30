// Package coop implements the worker-to-worker relay for the CooperBench
// `coop` arm (yaah-cny5): two workers on one repository share a message bus
// the way the paper's pair does, so the arm that adds a relay can be measured
// against the arm that does not.
//
// It is host-owned and in-process on purpose. Every dispatch runs under a
// syscall jail whose only writable root is its worktree, and a restrictive
// egress posture (deny_all) refuses network egress outright — which is exactly
// the configuration the coop arm runs in. A relay that needed a listener would
// therefore be unmeasurable in its own arm, so the bus is a mutex, a map and
// some slices: no sockets, no goroutines, nothing a jail can refuse.
//
// Delivery is PULL-based. A message reaches a worker only as the result of
// that worker's own inbox call (internal/tools.RelayTool); nothing here
// injects a turn. Two reasons, both load-bearing:
//
//   - The supervision track rests on the non-perturbation property — a
//     worker's context is byte-identical with and without a supervisor
//     (design docs/supervisor-policy-design.md §5). An injected peer turn
//     would make the message change the context for reasons outside the
//     worker's own calls.
//   - SteerMiddleware already owns the "text inserted into a running loop"
//     seam and wraps it as [STEER]; a second injector would be indistinguishable
//     from guidance at the transcript.
//
// It is also what coop semantics mean: peers see only what peers chose to
// send, when they choose to look.
//
// This package is bench infrastructure for sub-agents, not a chat integration:
// nothing in it is registered on the orchestrator's own tool surface.
package coop

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ErrUnknownRecipient is returned by Send when the recipient is not on the
// bus. A worker that never joined (a role that did not opt in, or a dispatch
// that has already finished) is not addressable.
var ErrUnknownRecipient = errors.New("coop: unknown recipient")

// ErrUnknownSender is returned by Send for an address the bus does not know:
// a message must come from a joined worker, so a fabricated `from` cannot
// appear in the transcript.
var ErrUnknownSender = errors.New("coop: unknown sender")

// Message is one relayed note. Seq is bus-wide and monotonic, so the
// transcript is ordered, and a reader can tell what was sent around it.
type Message struct {
	Seq  int       `json:"seq"`
	From string    `json:"from"`
	To   string    `json:"to"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Peer is one other worker on the bus.
type Peer struct {
	Address string `json:"address"`
	Label   string `json:"label"`
}

// Bus is the host-owned relay: addressed mailboxes, a per-recipient cursor so
// a message is delivered exactly once, and an append-only transcript the bench
// can read after a run.
//
// The zero value is not usable; call NewBus.
type Bus struct {
	mu sync.Mutex

	// peers is address -> label in join order, so a peer listing is stable
	// and a reader can map an opaque address back to the role that joined.
	peers map[string]string
	order []string

	// boxes is address -> messages delivered to that address, in seq order.
	boxes map[string][]Message
	// cursors is address -> how many of the address's messages have been
	// delivered. It lives here rather than in the tool so a dispatch that
	// rebuilds its registry mid-run still cannot re-read a message: delivery
	// is exactly-once per RECIPIENT, not per tool instance.
	cursors map[string]int

	transcript []Message
	seq        int
	joined     int

	// wake is closed and replaced on every send. A waiter grabs the channel
	// BEFORE re-checking its mailbox, so a send that lands in the gap still
	// wakes it (the close happens after the append, under the same lock).
	wake chan struct{}

	// now stamps messages. Nil means time.Now; tests pin it.
	now func() time.Time
}

// NewBus returns an empty relay.
func NewBus() *Bus {
	return &Bus{
		peers:   make(map[string]string),
		boxes:   make(map[string][]Message),
		cursors: make(map[string]int),
		wake:    make(chan struct{}),
	}
}

// SetClock overrides the message clock. Tests use it to make seq/ordering
// assertions independent of wall time.
func (b *Bus) SetClock(now func() time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.now = now
}

// Join registers a worker under a readable, unique address derived from its
// label (the role name a peer can recognise): "developer-1", "developer-2".
// The returned address is what the worker is told in its Environment header
// and what a peer sends to.
func (b *Bus) Join(label string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.joined++
	addr := fmt.Sprintf("%s-%d", addressSlug(label), b.joined)
	// Addresses are minted from a counter, so a duplicate can only happen if
	// a caller hands in a label that slugs to an existing address AND the
	// counter wrapped. Belt and braces: never overwrite a live mailbox.
	for b.hasLocked(addr) {
		b.joined++
		addr = fmt.Sprintf("%s-%d", addressSlug(label), b.joined)
	}
	b.peers[addr] = label
	b.order = append(b.order, addr)
	if _, ok := b.boxes[addr]; !ok {
		b.boxes[addr] = nil
		b.cursors[addr] = 0
	}
	return addr
}

// Leave removes a worker's membership at the end of its dispatch. The mailbox
// and its cursor stay readable — the transcript is the bench's record — but the
// address is no longer sendable, so a peer cannot post into a finished run.
func (b *Bus) Leave(addr string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.peers[addr]; !ok {
		return
	}
	delete(b.peers, addr)
	for i, a := range b.order {
		if a == addr {
			b.order = append(b.order[:i], b.order[i+1:]...)
			break
		}
	}
}

// Send appends a message to the recipient's mailbox. Both ends must be joined:
// a message from an unknown sender would put an unattributable line in the
// transcript, and one to an unknown recipient is a typo or a finished peer.
func (b *Bus) Send(from, to, text string) (Message, error) {
	if strings.TrimSpace(text) == "" {
		return Message{}, errors.New("coop: empty message")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.hasLocked(from) {
		return Message{}, fmt.Errorf("%w: %q", ErrUnknownSender, from)
	}
	if !b.hasLocked(to) {
		return Message{}, fmt.Errorf("%w: %q; peers: %s", ErrUnknownRecipient, to, strings.Join(b.peerListLocked(from), ", "))
	}
	b.seq++
	msg := Message{Seq: b.seq, From: from, To: to, Text: text, At: b.stampLocked()}
	b.boxes[to] = append(b.boxes[to], msg)
	b.transcript = append(b.transcript, msg)
	// Wake every waiter: one close per send, and the replacement channel is
	// what the next waiter blocks on.
	close(b.wake)
	b.wake = make(chan struct{})
	return msg, nil
}

// Inbox returns the messages this address has not been given yet and advances
// its cursor, so a second call with no intervening send returns nothing. That
// is the exactly-once rule: a worker never reads the same note twice by
// polling again.
func (b *Bus) Inbox(addr string) []Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.takeLocked(addr)
}

// AwaitInbox blocks until the address has mail or ctx is done. It is the
// bounded-wait form the tool uses for an explicit wait_seconds: it returns
// promptly on arrival AND on cancellation, and spawns no goroutine, so a
// cancelled wait leaks nothing.
func (b *Bus) AwaitInbox(ctx context.Context, addr string) []Message {
	for {
		// Grab the wake channel before checking: a send between the check and
		// the select closes the channel we already hold, so the select cannot
		// miss it.
		wake := b.wakeChannel()
		if msgs := b.Inbox(addr); len(msgs) > 0 {
			return msgs
		}
		select {
		case <-wake:
		case <-ctx.Done():
			return nil
		}
	}
}

// Peers lists the other workers currently on the bus, in join order.
func (b *Bus) Peers(addr string) []Peer {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Peer, 0, len(b.order))
	for _, a := range b.order {
		if a == addr {
			continue
		}
		out = append(out, Peer{Address: a, Label: b.peers[a]})
	}
	return out
}

// Transcript returns every message sent, in seq order. The bench reads it after
// a pair finishes; it is the durable record of what the relay actually carried.
func (b *Bus) Transcript() []Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Message, len(b.transcript))
	copy(out, b.transcript)
	return out
}

// Has reports whether an address is currently on the bus.
func (b *Bus) Has(addr string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hasLocked(addr)
}

func (b *Bus) hasLocked(addr string) bool {
	_, ok := b.peers[addr]
	return ok
}

func (b *Bus) takeLocked(addr string) []Message {
	box := b.boxes[addr]
	cur := b.cursors[addr]
	if cur >= len(box) {
		return nil
	}
	fresh := make([]Message, len(box)-cur)
	copy(fresh, box[cur:])
	b.cursors[addr] = len(box)
	return fresh
}

func (b *Bus) peerListLocked(exclude string) []string {
	out := make([]string, 0, len(b.order))
	for _, a := range b.order {
		if a == exclude {
			continue
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return []string{"none"}
	}
	return out
}

func (b *Bus) wakeChannel() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.wake
}

func (b *Bus) stampLocked() time.Time {
	if b.now != nil {
		return b.now()
	}
	return time.Now()
}

// addressLabelRe is the characters an address keeps from a label: lowercase
// alphanumerics and single dashes. A role name is already a slug, but a role
// file may carry a display name, and the address is printed into a prompt.
var addressLabelRe = regexp.MustCompile(`[^a-z0-9]+`)

// addressSlug turns a label into an address-safe prefix. An empty or
// all-punctuation label becomes "worker", so an address is never "-1".
func addressSlug(label string) string {
	slug := addressLabelRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(label)), "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return "worker"
	}
	return slug
}
