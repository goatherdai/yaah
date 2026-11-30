package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/coop"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/textclip"
)

// Relay delivery limits. A relayed note is prompt-register text, not a report:
// it lands in the recipient's context as a tool result and stays there for the
// rest of the run, so both ends are bounded. The wait cap exists because a
// blocking receive stalls an iteration — two workers waiting on each other
// serialises the pair and corrupts the wall-clock comparison the coop arm is
// measured on.
const (
	// MaxRelayMessageBytes caps one relayed note.
	MaxRelayMessageBytes = 4096
	// MaxRelayWaitSeconds caps an explicit inbox wait.
	MaxRelayWaitSeconds = 10
)

// RelayTool is the worker-facing half of the coop relay (yaah-cny5): `send`,
// `inbox`, `peers` over a host-owned, in-process coop.Bus.
//
// It is a RUNTIME-WIRED tool, not a leaf tool. It needs two things a leaf
// constructor cannot supply — the bus and the calling worker's own address — and
// it must not exist on the orchestrator's surface at all. A role opts in by
// naming "relay" in its tool list; the runner registers this instance only when
// the coop arm is on, bound to that dispatch's address. With the arm off the
// name is skipped silently (like a memory_* tool with no store), so nothing
// about the default posture changes.
//
// Delivery is PULL-based and that is a design contract, not an implementation
// detail: a peer's note reaches this worker only as the result of this worker's
// own inbox call. Nothing here writes to a conversation, so having a relay
// leaves the run's context byte-identical until the worker asks for mail —
// which is what keeps the supervision track's non-perturbation property true
// (docs/supervisor-policy-design.md §5), and why this must never grow an
// "inject" seam.
type RelayTool struct {
	// Bus is the session's relay. Nil means the dispatch has no relay (the
	// coop arm is off, or the role asked for a tool this arm does not wire);
	// Execute says so instead of silently succeeding.
	Bus *coop.Bus

	// From is this worker's own address on the bus. The tool never trusts a
	// caller-supplied sender.
	From string
}

func (t *RelayTool) Name() string { return "relay" }
func (t *RelayTool) Description() string {
	return prompts.ToolDescription("relay")
}

func (t *RelayTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {"type": "string", "enum": ["send", "inbox", "peers"], "description": "send a note to a peer, pull your unread notes, or list the peers on the relay"},
			"to": {"type": "string", "description": "Recipient peer address (required for send)"},
			"text": {"type": "string", "description": "The note to send (required for send)"},
			"wait_seconds": {"type": "integer", "description": "For inbox: how long to wait for mail before returning empty (0 = do not wait; max 10)"}
		},
		"required": ["action"]
	}`)
}

func (t *RelayTool) Execute(ctx context.Context, args string) (string, error) {
	var params struct {
		Action      string `json:"action"`
		To          string `json:"to"`
		Text        string `json:"text"`
		WaitSeconds int    `json:"wait_seconds"`
	}
	if err := StrictToolArgs("relay", t.Schema(), args, &params); err != nil {
		return "", err
	}
	if t.Bus == nil || t.From == "" {
		// Honest unavailability: a silent empty result would read as "nobody
		// wrote to me" and cost the worker the whole arm's coordination.
		return "", errors.New("relay: no relay is available in this dispatch (the coop arm is off); report this rather than retrying")
	}

	switch params.Action {
	case "send":
		return t.send(params.To, params.Text)
	case "inbox":
		return t.inbox(ctx, params.WaitSeconds)
	case "peers":
		return t.peers()
	default:
		return "", fmt.Errorf("relay: unknown action %q (want send, inbox, or peers)", params.Action)
	}
}

func (t *RelayTool) send(to, text string) (string, error) {
	to = strings.TrimSpace(to)
	if to == "" {
		return "", errors.New("relay: to is required for send")
	}
	if to == t.From {
		// A self-send is a no-op that costs an iteration and pollutes the
		// transcript; the worker's own notes belong in its own reasoning.
		return "", fmt.Errorf("relay: %s is your own address; send to a peer", t.From)
	}
	if strings.TrimSpace(text) == "" {
		return "", errors.New("relay: text is required for send")
	}
	body, clipped := textclip.Bytes(text, MaxRelayMessageBytes)
	msg, err := t.Bus.Send(t.From, to, body)
	if err != nil {
		return "", fmt.Errorf("relay: %w", err)
	}
	out := fmt.Sprintf("sent to %s (seq %d)", msg.To, msg.Seq)
	if clipped {
		out += fmt.Sprintf("; text clipped to %d bytes", MaxRelayMessageBytes)
	}
	return out + "\n\nThe note is not pushed to anyone: the recipient reads it only if it calls relay inbox.", nil
}

func (t *RelayTool) inbox(ctx context.Context, waitSeconds int) (string, error) {
	wait := waitSeconds
	if wait < 0 {
		return "", errors.New("relay: wait_seconds must not be negative")
	}
	if wait > MaxRelayWaitSeconds {
		return "", fmt.Errorf("relay: wait_seconds %d is above the cap of %d seconds; a longer wait stalls the iteration and inflates the arm's wall clock", wait, MaxRelayWaitSeconds)
	}

	// A cancel-first drain keeps the non-blocking default non-blocking: with
	// no wait requested, mail already sitting in the mailbox is returned and
	// nothing blocks.
	var msgs []coop.Message
	if wait == 0 {
		msgs = t.Bus.Inbox(t.From)
	} else {
		wctx, cancel := context.WithTimeout(ctx, time.Duration(wait)*time.Second)
		defer cancel()
		msgs = t.Bus.AwaitInbox(wctx, t.From)
		// A cancelled parent is not an empty mailbox: AwaitInbox returns nil
		// on cancellation, and reporting "no new messages" here would make a
		// supervisor halt read to the model as a successful empty inbox
		// (Robin on PR #589). Check the ORIGINAL ctx, not the timeout child.
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	if len(msgs) == 0 {
		if wait > 0 {
			return fmt.Sprintf("no new messages (waited %ds)", wait), nil
		}
		return "no new messages", nil
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%d new message%s:", len(msgs), plural(len(msgs)))
	for _, m := range msgs {
		fmt.Fprintf(&b, "\n\n[seq %d from %s]\n%s", m.Seq, m.From, m.Text)
	}
	return b.String(), nil
}

func (t *RelayTool) peers() (string, error) {
	peers := t.Bus.Peers(t.From)
	var b strings.Builder
	fmt.Fprintf(&b, "you are %s", t.From)
	if len(peers) == 0 {
		b.WriteString("; no other worker is on the relay right now")
		return b.String(), nil
	}
	b.WriteString("; peers:")
	for _, p := range peers {
		b.WriteString("\n- " + p.Address)
		if p.Label != "" && p.Label != p.Address {
			b.WriteString(" (" + p.Label + ")")
		}
	}
	return b.String(), nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
