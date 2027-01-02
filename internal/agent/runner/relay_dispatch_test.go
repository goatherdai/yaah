package runner

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/coop"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// This file pins the relay's non-perturbation property where it can actually be
// observed: the dispatch's OWN message list, the list its context is made of
// (docs/supervisor-policy-design.md §5). Delivery is pull-based, so an inbox
// call appends ONE tool result and never a role:"user" turn — a peer's note
// cannot arrive as something the worker did not ask for, and merely having a
// relay changes no worker's context until the worker looks.
//
// The tool-level test (internal/tools TestRelayInboxDoesNotTouchTheBusTranscript)
// only proves a read sends nothing; it would stay green if peer text were
// injected as a user turn, which is exactly the mutation these tests exist to
// kill. Nothing here guards for goroutine leaks because there is nothing to
// leak: the bus starts no goroutine (coop.Bus doc, internal/coop/relay.go), and
// the cancellation path of AwaitInbox is pinned by
// TestAwaitInboxReturnsOnArrivalAndOnCancellation.

// relayInboxProvider answers the first model call with one `relay` call and
// every later call with a plain report: an inbox-only dispatch, the shape the
// arm's baseline worker has.
type relayInboxProvider struct {
	args  string
	calls int
}

func (p *relayInboxProvider) Send(_ context.Context, _ types.ChatRequest) (*types.ChatResponse, error) {
	p.calls++
	if p.calls == 1 {
		return &types.ChatResponse{Choices: []types.Choice{{
			Message: types.Message{Role: "assistant", ToolCalls: []types.ToolCall{{
				ID:       "call-1",
				Type:     "function",
				Function: types.ToolCallFn{Name: "relay", Arguments: p.args},
			}}},
			FinishReason: "tool_calls",
		}}, Usage: types.Usage{TotalTokens: 5}}, nil
	}
	return &types.ChatResponse{Choices: []types.Choice{{
		Message:      types.Message{Role: "assistant", Content: "reporting without new notes"},
		FinishReason: "stop",
	}}}, nil
}

// relayDispatch runs one developer dispatch on bus and returns the dispatch's own
// message list (the loop's State.Messages, captured through the jobs transcript
// sink). It touches no *testing.T, so the cross-delivery case can run two
// dispatches at once.
func relayDispatch(ctx context.Context, bus *coop.Bus, args string) ([]types.Message, error) {
	opts := taskRunnerOpts{
		roles:        testRoles(),
		provider:     &relayInboxProvider{args: args},
		systemPrompt: "BASE",
		modelName:    "test-model",
		subCfg:       config.SubAgentConfig{Containment: "off"},
		coop:         bus,
	}
	var got []types.Message
	ctx = jobs.WithSubAgentTranscript(ctx, &got)
	if _, err := makeTaskRunner(opts, 0)(ctx, "do the thing", tools.SubAgentParams{Role: "developer"}); err != nil {
		return nil, err
	}
	return got, nil
}

// roleTexts returns the content of every message with the given role.
func roleTexts(msgs []types.Message, role string) []string {
	var out []string
	for _, m := range msgs {
		if m.Role == role {
			out = append(out, m.Content)
		}
	}
	return out
}

// relayBlock returns a system prompt from its relay section on, or "" when it
// has none. The block is the prompt's volatile tail (subagent_prompt.go), so
// trimming it isolates the ONE part of two workers' contexts that must differ.
func relayBlock(sys string) string {
	if i := strings.Index(sys, "\n\n## Relay"); i >= 0 {
		return sys[i:]
	}
	return ""
}

// allText concatenates every message's role and content, so "does this note
// appear ANYWHERE in the context" is one check rather than a role hunt.
func allText(msgs []types.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(m.Role)
		b.WriteString("\x00")
		b.WriteString(m.Content)
		b.WriteString("\x00")
	}
	return b.String()
}

// awaitPeer blocks until bus shows at least want peers other than self and
// returns the first of them.
func awaitPeer(bus *coop.Bus, self string, want int, within time.Duration) (string, error) {
	deadline := time.Now().Add(within)
	for {
		if peers := bus.Peers(self); len(peers) >= want {
			return peers[0].Address, nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("relay: %d of %d workers joined within %v", len(bus.Peers(self)), want, within)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestRelayInboxAppendsOneToolResultNotAUserTurn is the load-bearing
// non-perturbation case: a note addressed to this worker arrives as the result
// of the call it made, once, and never as a turn.
func TestRelayInboxAppendsOneToolResultNotAUserTurn(t *testing.T) {
	initTestRoles(t)
	bus := coop.NewBus()
	peer := bus.Join("reviewer")
	const note = "the shared parser lives in internal/jsonobject"

	sent := make(chan error, 1)
	go func() {
		addr, err := awaitPeer(bus, peer, 1, 5*time.Second)
		if err != nil {
			sent <- err
			return
		}
		_, err = bus.Send(peer, addr, note)
		sent <- err
	}()

	msgs, err := relayDispatch(context.Background(), bus, `{"action":"inbox","wait_seconds":5}`)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if err := <-sent; err != nil {
		t.Fatalf("the peer never reached the dispatch: %v", err)
	}

	if got := len(roleTexts(msgs, "tool")); got != 1 {
		t.Fatalf("the dispatch appended %d tool results, want exactly the one inbox call: %+v", got, msgs)
	}
	if got := len(roleTexts(msgs, "user")); got != 1 {
		t.Fatalf("the dispatch has %d user turns, want the brief alone: a peer's note is never a turn: %+v", got, msgs)
	}
	// The note arrives as the RESULT of the call the worker made...
	if got := strings.Join(roleTexts(msgs, "tool"), "\n"); !strings.Contains(got, note) {
		t.Fatalf("the tool result does not carry the note: %q", got)
	}
	// ...and in no turn, because injecting it as one is the mutation this test
	// exists to kill: that is a message the worker never asked for.
	for _, turn := range roleTexts(msgs, "user") {
		if strings.Contains(turn, note) {
			t.Fatalf("the note arrived as a user turn: %q", turn)
		}
	}
}

// TestRelayNoPullLeavesTheWorkerContextUnchanged pins the other half: two
// identical dispatches where nothing is pulled differ only in the address each
// worker was given, which is the one fact that must differ.
func TestRelayNoPullLeavesTheWorkerContextUnchanged(t *testing.T) {
	initTestRoles(t)
	bus := coop.NewBus()
	first, err := relayDispatch(context.Background(), bus, `{"action":"inbox"}`)
	if err != nil {
		t.Fatalf("first dispatch: %v", err)
	}
	second, err := relayDispatch(context.Background(), bus, `{"action":"inbox"}`)
	if err != nil {
		t.Fatalf("second dispatch: %v", err)
	}

	// Both looked, found nothing, and said so in one tool result with no extra
	// turn.
	for i, msgs := range [][]types.Message{first, second} {
		if got := strings.Join(roleTexts(msgs, "tool"), "\n"); !strings.Contains(got, "no new messages") {
			t.Fatalf("dispatch %d tool result = %q, want the empty mailbox", i, got)
		}
		if got := len(roleTexts(msgs, "tool")); got != 1 {
			t.Fatalf("dispatch %d appended %d tool results, want 1", i, got)
		}
		if got := len(roleTexts(msgs, "user")); got != 1 {
			t.Fatalf("dispatch %d has %d user turns, want the brief alone", i, got)
		}
	}

	// Everything the workers' own calls built is byte-identical. The system
	// prompt (index 0) is compared below, because it carries the address.
	conversation := func(msgs []types.Message) []types.Message {
		if len(msgs) == 0 {
			t.Fatal("dispatch returned no messages")
		}
		return msgs[1:]
	}
	a, b := conversation(first), conversation(second)
	if len(a) != len(b) {
		t.Fatalf("the two dispatches built %d and %d messages; an identical run must build the same list: %+v vs %+v", len(a), len(b), a, b)
	}
	for i := range a {
		if a[i].Role != b[i].Role || a[i].Content != b[i].Content {
			t.Fatalf("message %d differs between two identical dispatches: %q/%q vs %q/%q", i, a[i].Role, a[i].Content, b[i].Role, b[i].Content)
		}
	}

	// The prompts differ in the relay block and nothing else: the address is
	// per-dispatch BY DESIGN (the prompt's volatile tail), so a second
	// difference would mean having a relay perturbed more than identity.
	blockA, blockB := relayBlock(first[0].Content), relayBlock(second[0].Content)
	if blockA == "" || blockB == "" {
		t.Fatalf("a dispatch on the coop arm has no relay block: %q / %q", blockA, blockB)
	}
	if blockA == blockB {
		t.Fatalf("two workers on one relay were given the same block %q", blockA)
	}
	if got, want := strings.TrimSuffix(first[0].Content, blockA), strings.TrimSuffix(second[0].Content, blockB); got != want {
		t.Fatalf("the two contexts differ outside the relay address line:\n%q\n%q", got, want)
	}
}

// TestRelayNotesReachOnlyTheirOwnAddress pins addressed delivery across two
// CONCURRENT dispatches on one relay: a note sent to one worker is read by that
// worker alone, and the other one's context never sees a byte of it.
func TestRelayNotesReachOnlyTheirOwnAddress(t *testing.T) {
	initTestRoles(t)
	bus := coop.NewBus()
	peer := bus.Join("reviewer")
	const note = "only one of the two workers may read this"

	type sendOutcome struct {
		to  string
		err error
	}
	sent := make(chan sendOutcome, 1)
	go func() {
		// Wait for BOTH dispatches: the note is addressed to one of two live
		// workers, and the bus refuses an unknown recipient.
		addr, err := awaitPeer(bus, peer, 2, 5*time.Second)
		if err != nil {
			sent <- sendOutcome{err: err}
			return
		}
		_, err = bus.Send(peer, addr, note)
		sent <- sendOutcome{to: addr, err: err}
	}()

	const args = `{"action":"inbox","wait_seconds":3}`
	msgs := make([][]types.Message, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range msgs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			msgs[i], errs[i] = relayDispatch(context.Background(), bus, args)
		}(i)
	}
	wg.Wait()

	out := <-sent
	if out.err != nil {
		t.Fatalf("the peer never reached either dispatch: %v", out.err)
	}
	carrying := -1
	for i, m := range msgs {
		if errs[i] != nil {
			t.Fatalf("dispatch %d: %v", i, errs[i])
		}
		if got := len(roleTexts(m, "tool")); got != 1 {
			t.Fatalf("dispatch %d appended %d tool results, want exactly its one inbox call", i, got)
		}
		if got := len(roleTexts(m, "user")); got != 1 {
			t.Fatalf("dispatch %d has %d user turns, want the brief alone", i, got)
		}
		if strings.Contains(strings.Join(roleTexts(m, "tool"), "\n"), note) {
			if carrying >= 0 {
				t.Fatalf("both dispatches read a note addressed to %q: %d and %d", out.to, carrying, i)
			}
			carrying = i
		}
	}
	if carrying < 0 {
		t.Fatalf("neither dispatch read the note addressed to %q", out.to)
	}
	// The other worker's whole context is untouched by it.
	other := 1 - carrying
	if strings.Contains(allText(msgs[other]), note) {
		t.Fatalf("a note addressed to another worker reached this dispatch's context: %+v", msgs[other])
	}
	if got := strings.Join(roleTexts(msgs[other], "tool"), "\n"); !strings.Contains(got, "no new messages") {
		t.Fatalf("the other worker's tool result = %q, want an empty mailbox", got)
	}
}
