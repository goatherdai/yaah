package tui

// delegate_marker.go — the conversation trace of a delegate call (yaah-3j3r).
// A dispatch is harness work the conversation record should name: one dim
// line when the call starts and one when it settles, with no agent names
// and no task text. The Subagents pane still shows only running work; the
// marker pair is the durable record the pane deliberately is not.

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/textclip"
	"github.com/goatherdai/yaah/internal/tui/transcript"
	"github.com/rivo/tview"
)

// delegateMarkerClip bounds the error and warning text an end marker
// carries. The line is a trace, not a report: the envelope's full text
// stays in the conversation for the model, and in the spill for the human.
const delegateMarkerClip = 120

// delegateRoleFromArgs reads the role out of a delegate call's full argument
// JSON exactly the way the engine's own argument parsing does
// (parseTaskArgs: json.Unmarshal, not a text match), so the marker can never
// show a fragment of the task text and an unparseable call resolves to the
// same "default" the runner uses.
func delegateRoleFromArgs(args string) string {
	var p struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal([]byte(args), &p); err != nil {
		return ""
	}
	return p.Role
}

// delegateStartLine renders the start marker's text: the role the dispatch
// runs as, and nothing else. An empty role renders the same "default" the
// engine's own argument parsing resolves to, so the marker never names a
// role the runner did not.
func delegateStartLine(role string) string {
	if role == "" {
		role = "default"
	}
	return "delegate → " + role
}

// delegateEndLine renders the end marker's text from the settled facts the
// live event or the restored row carries. The outcome is authoritative and
// never re-derived from the result text; a successful result is read
// through the dispatch envelope's own vocabulary — proposal id, report,
// shared, background — plus the warnings the envelope recorded, which is
// where a supervision intervention surfaces (yaah-3j3r AC2). A result that
// is not a parseable envelope (a direct-lane report, or one the loop's
// truncation cap cut) renders as done: the marker states that the dispatch
// settled, not what the model can still read in full.
func delegateEndLine(res, errText string, interrupted bool) string {
	switch {
	case interrupted:
		return "delegate → interrupted"
	case errText != "":
		return "delegate → failed: " + clipMarkerLine(errText)
	}
	line := "delegate → done"
	if env, ok := dispatch.ParseEnvelopeResult(res); ok {
		switch env.Status {
		case dispatch.EnvelopeStatusProposal:
			line = "delegate → proposal"
			if env.ProposalID != "" {
				line += " " + env.ProposalID
			}
		case dispatch.EnvelopeStatusReport:
			line = "delegate → report"
		case dispatch.EnvelopeStatusShared:
			line = "delegate → shared workspace"
		case dispatch.EnvelopeStatusRunning:
			line = "delegate → running in background"
		case dispatch.EnvelopeStatusSealFailed:
			line = "delegate → seal failed"
		case dispatch.EnvelopeStatusError:
			// The engine delivers failures as tool errors; an error status
			// that still parses as an envelope keeps its own words.
			line = "delegate → failed"
			if env.Error != "" {
				line += ": " + clipMarkerLine(env.Error)
			}
		}
		if len(env.Warnings) > 0 {
			line += " — ⚠ " + clipMarkerLine(strings.Join(env.Warnings, "; "))
		}
	}
	return line
}

// clipMarkerLine reduces one fact to a single clipped line for a marker.
func clipMarkerLine(text string) string {
	first, _, _ := strings.Cut(text, "\n")
	return textclip.HeadRunes(first, delegateMarkerClip, "…")
}

// delegateNotice wraps a marker line in the theme's dim colour and escapes
// its text — the same in-band treatment the persona, mode, and compaction
// notices get. Escaping happens here, once, because every marker append
// path goes through it: the role, the error text, and the envelope warnings
// all come from model- or runner-authored strings.
func (t *App) delegateNotice(line string) transcript.Item {
	return transcript.TextItem(fmt.Sprintf("[%s]%s[-]", t.Theme.Dim, tview.Escape(line)))
}

// appendDelegateStart appends the start marker for the dispatch keyed key.
// It runs on the UI goroutine, inside the update HandleEvent scheduled.
//
// A start can be applied AFTER its own end: the critical-update fallback
// runs an end directly when the UI queue is saturated while the start still
// waits in the queue (internal/tui/event_queue.go). The end marker is held
// under the call's key in that case and lands here — immediately after the
// start line it belongs to — so the pair renders in event order no matter
// which order the updates ran in (yaah-3j3r AC4). An end whose update was
// dropped is recorded under the same key and settles the pair here the way
// a block is created terminal from the ledger's endLost record. Either way
// the pair is complete, so the key retires: the pairing state holds only
// dispatches whose pair has not finished (yaah-3j3r review r1).
func (t *App) appendDelegateStart(key, role string) {
	t.flushPendingTokens()
	t.delegateStartSettled(key)
	t.tr.Append(t.delegateNotice(delegateStartLine(role)))
	t.delegateMarkAppended(key)
	pairDone := false
	if end, ok := t.delegateTakeHeldEnd(key); ok {
		t.tr.Append(t.delegateNotice(end))
		pairDone = true
	} else if t.delegateTakeEndLost(key) {
		t.tr.Append(t.delegateNotice(delegateEndLine("", "", true)))
		pairDone = true
	}
	if pairDone {
		t.delegateRetireStart(key)
	}
	t.markDirty()
}

// appendDelegateEnd appends the end marker for the dispatch keyed key, or
// holds it when the start marker's fate is not settled yet (see
// appendDelegateStart). A start whose update was dropped never settles on
// its own — dropDelegateStart has already settled the key, so the end
// renders alone: one line beats a pair that waits forever for a start that
// is never coming. The append completes the pair, so the key retires.
func (t *App) appendDelegateEnd(key, end string) {
	if !t.delegateStartDone(key) {
		t.delegateHoldEnd(key, end)
		return
	}
	t.flushPendingTokens()
	t.tr.Append(t.delegateNotice(end))
	t.delegateRetireStart(key)
	t.markDirty()
}

// dropDelegateStart settles a dispatch key whose start update could never
// be scheduled: no start marker will exist, so the end must not hold behind
// it. It runs on the event forwarder goroutine (proxy.go), which is why the
// pairing maps take a mutex like the tool ledger's records do.
func (t *App) dropDelegateStart(key string) {
	t.delegateStartSettled(key)
}

// recordDelegateEndLost records a dispatch key whose end update could never
// be scheduled. It runs on the event forwarder goroutine (proxy.go), and is
// the marker analogue of the ledger's markEndLost: the turn-end sweep (or a
// start that lands later, in appendDelegateStart) settles the pair with an
// interrupted marker instead of leaving a start line with nothing coming
// after it.
func (t *App) recordDelegateEndLost(key string) {
	t.delegateMu.Lock()
	if t.delegateEndLost == nil {
		t.delegateEndLost = make(map[string]bool)
	}
	t.delegateEndLost[key] = true
	t.delegateMu.Unlock()
}

// sweepDanglingDelegateEnds is the marker pair's turn-end reconciliation,
// the analogue of the seal sweepTurn performs for blocks (yaah-ebhe): a
// dispatch whose end never lands — its update dropped, or its end event
// never arriving at all — leaves a start line with nothing coming after
// it, so the sweep settles the pair with an interrupted marker. Only
// settled starts are swept: an appended start renders the settlement
// behind its start line, a dropped start renders it alone (the end-alone
// convention), and a key whose start has not settled yet is left for the
// start itself to settle, exactly as a late start creates its block
// terminal. Keys carry toolBlockKey's identity scope: session-unique for
// engine events, the run-scoped ordinal fallback for the legacy keyless
// class, the same keying every per-key view state here already uses. It
// runs on the UI goroutine, from DoneEvent.
func (t *App) sweepDanglingDelegateEnds() {
	for range t.delegateSweepablePairs() {
		t.tr.Append(t.delegateNotice(delegateEndLine("", "", true)))
		t.markDirty()
	}
}

func (t *App) delegateStartSettled(key string) {
	t.delegateMu.Lock()
	if t.delegateStarted == nil {
		t.delegateStarted = make(map[string]bool)
	}
	t.delegateStarted[key] = true
	t.delegateMu.Unlock()
}

func (t *App) delegateMarkAppended(key string) {
	t.delegateMu.Lock()
	if t.delegateAppended == nil {
		t.delegateAppended = make(map[string]bool)
	}
	t.delegateAppended[key] = true
	t.delegateMu.Unlock()
}

func (t *App) delegateStartDone(key string) bool {
	t.delegateMu.Lock()
	defer t.delegateMu.Unlock()
	return t.delegateStarted[key]
}

func (t *App) delegateRetireStart(key string) {
	t.delegateMu.Lock()
	delete(t.delegateStarted, key)
	delete(t.delegateAppended, key)
	t.delegateMu.Unlock()
}

func (t *App) delegateHoldEnd(key, end string) {
	t.delegateMu.Lock()
	if t.delegateHeldEnds == nil {
		t.delegateHeldEnds = make(map[string]string)
	}
	t.delegateHeldEnds[key] = end
	t.delegateMu.Unlock()
}

func (t *App) delegateTakeHeldEnd(key string) (string, bool) {
	t.delegateMu.Lock()
	defer t.delegateMu.Unlock()
	end, ok := t.delegateHeldEnds[key]
	if ok {
		delete(t.delegateHeldEnds, key)
	}
	return end, ok
}

func (t *App) delegateTakeEndLost(key string) bool {
	t.delegateMu.Lock()
	defer t.delegateMu.Unlock()
	if t.delegateEndLost[key] {
		delete(t.delegateEndLost, key)
		return true
	}
	return false
}

// delegateSweepablePairs returns and retires the keys the turn-end sweep
// must settle: a start whose fate is settled (appended, or dropped with a
// lost end) whose pair cannot complete on its own — an end lost to a
// dropped update, or no end record at all. A key whose start has not
// settled stays recorded for the start itself.
func (t *App) delegateSweepablePairs() []string {
	t.delegateMu.Lock()
	defer t.delegateMu.Unlock()
	var keys []string
	for key := range t.delegateStarted {
		if t.delegateEndLost[key] || t.delegateAppended[key] {
			delete(t.delegateStarted, key)
			delete(t.delegateAppended, key)
			delete(t.delegateEndLost, key)
			keys = append(keys, key)
		}
	}
	return keys
}
