package tui

// activity_state.go — activity line state management.
//
// ShowThinking/HideThinking keep their exported names so
// cmd/yaah/tui.go needs no changes.

import (
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/tui/components/activity"
	"github.com/rivo/tview"
)

// setActivity transitions the activity line to a new state and updates
// the agentActive flag. Idle is a turn boundary — Done, a control error
// and the stop hook all land here — so it also empties the in-flight
// set: a stopped run must not resurrect a "Running …" label (and, with
// it, the stop gate) when a lingering end is delivered afterwards. Must
// be called inside QueueUpdateDraw.
func (t *App) setActivity(s activity.State, detail string) {
	if s == activity.Idle {
		t.inFlightClear()
	}
	t.activityLine.SetState(s, detail)
	busy := s != activity.Idle
	t.activityBusy.Store(busy)
	t.setAgentActive(busy)
	t.renderInfoPane()
}

// setAgentActive records whether a turn is running and, on the crossing from
// idle to active, pins the generation of the turn that just started
// (yaah-e4j8, review M2). The pin is what EchoStop stamps the stop row with.
//
// turnGen alone cannot serve as that stamp. It is bumped on the broker's
// forwarder when the DoneEvent is handled — in event order, deliberately, so a
// turn's records cannot bleed into the next turn — which happens BEFORE this
// turn's end-of-turn closure runs on the UI goroutine. In that window
// agentActive still reads true, so a stop request passes the run gate while
// turnGen already names the NEXT turn: the row would be stamped with a
// generation this turn's settle can never claim, leaving "interrupting" on
// screen and appending a second fallback marker. Pinning at the turn's start
// keeps the row on the generation of the turn the operator is looking at.
//
// Only the idle→active crossing re-pins: within a turn the forwarder's
// generation cannot change, so a re-pin would only ever capture a value that
// has already advanced past the turn.
func (t *App) setAgentActive(busy bool) {
	if busy && !t.agentActive {
		t.activeTurnGen = t.turnGen.Load()
	}
	t.agentActive = busy
}

// restoreActivity pops the activity line's restore stack and re-derives
// the tool overlay, so an overlay that ended while tools were still in
// flight lands on "Running …", not on the base state underneath them.
func (t *App) restoreActivity() {
	t.activityLine.Restore()
	t.syncToolActivity()
}

// setBaseActivity records a base-state change (thinking, reasoning,
// responding). While an overlay is up the base beneath it is updated
// instead: the overlay is still true, and it is what Restore reveals.
// Must be called inside QueueUpdateDraw.
func (t *App) setBaseActivity(s activity.State, detail string) {
	t.activityLine.SetBase(s, detail)
	busy := s != activity.Idle
	t.activityBusy.Store(busy)
	t.setAgentActive(busy)
	t.renderInfoPane()
}

// syncToolActivity makes the Tool overlay tell the truth about the
// in-flight set. The overlay is derived from the set on every change
// rather than pushed once at a start: with N concurrent calls the label
// survives every end but the last, and nothing else has to remember it.
// Must be called on the UI goroutine.
func (t *App) syncToolActivity() {
	if len(t.inFlight) > 0 {
		switch s := t.activityLine.State(); {
		case s == activity.Tool:
			t.activityLine.SetDetail(t.toolActivityDetail())
		case !s.Overlay():
			if len(t.subAgents) > 0 {
				// A delegate is the more prominent fact and owns the SubAgent
				// state: with both in flight the label must not depend on which
				// event happened last. The tool detail returns when it ends.
				t.setActivity(activity.SubAgent,
					activity.FormatSubAgentDetail(t.subAgents[len(t.subAgents)-1].Role(), len(t.subAgents)))
				return
			}
			t.setActivity(activity.Tool, t.toolActivityDetail())
			return
		default:
			// Another overlay (approval, question, sub-agent, compaction)
			// is showing; it pops through restoreActivity, which syncs.
		}
	} else if t.activityLine.State() == activity.Tool {
		t.activityLine.Restore()
	}
	t.activityBusy.Store(t.activityLine.Busy())
	t.setAgentActive(t.activityLine.Busy())
	t.renderInfoPane()
}

// inFlightAdd records a tool call whose block was drawn and whose end
// has not arrived. Keys are unique per call for the whole session, so a
// re-delivered start is a no-op rather than a second entry.
func (t *App) inFlightAdd(key, name string) {
	if t.inFlight == nil {
		t.inFlight = make(map[string]string)
	}
	if _, dup := t.inFlight[key]; dup {
		return
	}
	t.inFlight[key] = name
	t.inFlightKeys = append(t.inFlightKeys, key)
}

// inFlightRemove forgets a call; the key of a start that was never
// drawn (dropped update) is simply absent.
func (t *App) inFlightRemove(key string) {
	if _, ok := t.inFlight[key]; !ok {
		return
	}
	delete(t.inFlight, key)
	for i, k := range t.inFlightKeys {
		if k == key {
			t.inFlightKeys = append(t.inFlightKeys[:i], t.inFlightKeys[i+1:]...)
			break
		}
	}
}

// inFlightClear empties the set at a turn boundary: Done and a control
// error seal every block, so no call of the finished turn may leak into
// the next turn's label.
func (t *App) inFlightClear() {
	t.inFlight = nil
	t.inFlightKeys = nil
}

// toolActivityDetail names the in-flight calls in start order — the
// first two, then a bracketed count: "bash", "bash, read", "bash, read
// (+2 more)". The count is bracketed so it cannot read as a qualifier of
// the last name, and names are raw model-supplied strings, so nothing
// here parses them back out.
func (t *App) toolActivityDetail() string {
	names := make([]string, 0, min(2, len(t.inFlightKeys)))
	for _, k := range t.inFlightKeys {
		if len(names) == 2 {
			break
		}
		names = append(names, t.inFlight[k])
	}
	if rest := len(t.inFlightKeys) - len(names); rest > 0 {
		return fmt.Sprintf("%s (+%d more)", strings.Join(names, ", "), rest)
	}
	return strings.Join(names, ", ")
}

// ShowThinking shows the animated thinking indicator.
func (t *App) ShowThinking() {
	t.setBaseActivity(activity.Thinking, "")
}

// HideThinking hides the animated thinking indicator.
func (t *App) HideThinking() {
	t.setActivity(activity.Idle, "")
}

// ActivityState returns the current activity state (test hook).
func (t *App) ActivityState() activity.State {
	return t.activityLine.State()
}

// SetCurrentPrompt shows the prompt in the sticky header echo, pinned as the
// top line of the messages pane. Called by reconcilePromptPin when the
// scroll-derived pin changes; it no longer runs on submit (AddPrompt renders the
// prompt in the stream instead). pending renders the still-queued icon so a
// steer the loop has not ingested does not claim delivery in the pin while its
// in-stream row still says it is pending. The prompt is prefixed with a marker
// glyph and wraps to at most promptEchoMaxLines rows; a longer prompt is
// truncated with an ellipsis. An empty prompt hides the echo entirely.
//
// Draw-safe: it must not touch app-level state (no SetFocus, no
// redraw requests) because reconcilePromptPin runs from the AfterDraw
// hook while tview holds the application lock — taking that lock again
// deadlocks the UI. Widget mutations (SetText, flex ResizeItem) are
// plain data writes and become visible on the next frame.
func (t *App) SetCurrentPrompt(text string, pending bool) {
	if strings.TrimSpace(text) == "" {
		t.hidePromptEcho()
		return
	}
	prefix := promptEchoPrefix
	full := promptDisplay(text)
	if pending {
		prefix = promptPendingPrefix
		full = promptPendingDisplay(text)
	}

	// Literal brackets in user input must not parse as tview color
	// directives (the echo is dynamic-colors enabled).
	full = tview.Escape(full)

	w := t.echoWidth()
	lines := tview.WordWrap(full, w)
	if len(lines) > promptEchoMaxLines {
		full = t.truncateEcho(prefix, tview.Escape(strings.ReplaceAll(text, "\n\n", " ")), w)
	}

	t.promptEcho.SetText(t.Theme.Tag(t.Theme.User, full))
	t.resizePromptEcho(len(tview.WordWrap(full, w)))
}
