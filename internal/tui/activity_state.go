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
// the agentActive flag. Must be called inside QueueUpdateDraw.
func (t *App) setActivity(s activity.State, detail string) {
	t.activityLine.SetState(s, detail)
	busy := s != activity.Idle
	t.activityBusy.Store(busy)
	t.agentActive = busy
	t.renderInfoPane()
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
	t.agentActive = busy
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
	t.agentActive = t.activityLine.Busy()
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
// first two, then a count: "bash", "bash, read", "bash, read +2 more".
func (t *App) toolActivityDetail() string {
	names := make([]string, 0, min(2, len(t.inFlightKeys)))
	for _, k := range t.inFlightKeys {
		if len(names) == 2 {
			break
		}
		names = append(names, t.inFlight[k])
	}
	if rest := len(t.inFlightKeys) - len(names); rest > 0 {
		return fmt.Sprintf("%s +%d more", strings.Join(names, ", "), rest)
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

// SetCurrentPrompt shows the user's prompt in the sticky header echo,
// pinned as the top line of the messages pane. Called by
// reconcilePromptPin when the scroll-derived pin changes; it no longer
// runs on submit (AddPrompt renders the prompt in the stream instead).
// The prompt is prefixed with a marker glyph and wraps to at most
// promptEchoMaxLines rows; a longer prompt is truncated with an
// ellipsis. An empty prompt hides the echo entirely.
//
// Draw-safe: it must not touch app-level state (no SetFocus, no
// redraw requests) because reconcilePromptPin runs from the AfterDraw
// hook while tview holds the application lock — taking that lock again
// deadlocks the UI. Widget mutations (SetText, flex ResizeItem) are
// plain data writes and become visible on the next frame.
func (t *App) SetCurrentPrompt(text string) {
	if strings.TrimSpace(text) == "" {
		t.hidePromptEcho()
		return
	}
	full := promptDisplay(text)

	// Literal brackets in user input must not parse as tview color
	// directives (the echo is dynamic-colors enabled).
	full = tview.Escape(full)

	w := t.echoWidth()
	lines := tview.WordWrap(full, w)
	if len(lines) > promptEchoMaxLines {
		full = t.truncateEcho(promptEchoPrefix, tview.Escape(strings.ReplaceAll(text, "\n\n", " ")), w)
	}

	t.promptEcho.SetText(t.Theme.Tag(t.Theme.User, full))
	t.resizePromptEcho(len(tview.WordWrap(full, w)))
}
