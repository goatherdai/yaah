package tui

import (
	"github.com/gdamore/tcell/v2"
)

// globalInputCapture handles global keybindings (before tview routing).
func (t *App) globalInputCapture(ev *tcell.EventKey) *tcell.EventKey {
	// Typeahead owns Tab, Up and Down while its strip is visible over the
	// composer, so those keys complete and cycle instead of editing or scrolling.
	// Only when the composer actually holds the keys: Tab and the arrows belong
	// to whatever pane has focus, and typeahead must not capture them from there.
	if t.hasSuggestions() && t.focus == focusNormal && t.App.GetFocus() == t.Input {
		switch ev.Key() {
		case tcell.KeyTab:
			if t.acceptSuggestion() {
				return nil
			}
		case tcell.KeyUp:
			t.cycleSuggestion(-1)
			return nil
		case tcell.KeyDown:
			t.cycleSuggestion(1)
			return nil
		}
	}
	action := Translate(ev, DefaultBindings())
	switch action {
	case ActionQuit:
		// A layered view keeps tview's built-in Ctrl-C: passing the key
		// through lets the focused modal dismiss, and an unhandled
		// Ctrl-C ends the app — the escape hatch stays armed behind
		// every dialog. In normal focus, Ctrl-C confirms first.
		if t.focus != focusNormal {
			return ev
		}
		t.confirmQuit()
		return nil
	case ActionCommand:
		t.toggleCommandPalette()
		return nil
	case ActionClear:
		t.doClear()
		return nil
	case ActionToggleReasoning:
		t.toggleAllReasoning()
		return nil
	case ActionToggleTools:
		t.toggleAllTools()
		return nil
	case ActionToggleBlockAtView:
		t.toggleBlockAtView()
		return nil
	case ActionZoomIn:
		t.zoomBy(1)
		return nil
	case ActionZoomOut:
		t.zoomBy(-1)
		return nil
	case ActionSend:
		if t.App.GetFocus() != t.Input {
			return ev
		}
		// A partial ":command" prefix is completed from the highlighted
		// typeahead row on Enter; a fully typed command still dispatches
		// as before. Argument-taking completions consume Enter and leave
		// ":name " in the composer for the argument.
		if t.acceptSuggestionOnEnter() {
			return nil
		}
		// Gate on the run, not on the token stream. isStreaming is only true
		// between the first content token and the next flush, so it is false
		// while the model is thinking, while tools run, and between
		// iterations. Treating those windows as idle started a second
		// concurrent RunPrompt on the same session, whose stale message
		// snapshot lost the turn in flight and wedged message persistence.
		if t.agentActive {
			t.submitFollowUp()
		} else {
			t.submitInput()
		}
		return nil
	case ActionCancel:
		// A layered view owns Escape: the palette, dialogs and pickers dismiss
		// themselves with it, and stopping the turn underneath them would be a
		// surprise. Every overlay claims focusModal via beginModal, so this check
		// must come first — including before the typeahead strip, which would
		// otherwise eat the Escape meant for the layer above it.
		if t.focus != focusNormal {
			return ev
		}
		// Typeahead is next: while the strip is open the user is editing a
		// command name, not asking to stop the turn.
		if t.dismissSuggestions() {
			return nil
		}
		// Nothing runs: Esc is a no-op instead of firing the stop hooks
		// at nothing.
		if !t.agentActive {
			return nil
		}
		// Arming (yaah-ny97): the first Esc arms, the second within the
		// window fires. A stray Esc can no longer interrupt the turn by
		// accident, and the armed hint says what the next Esc does.
		if t.stopArmed() {
			t.requestStop()
			return nil
		}
		t.armStop()
		return nil
	case ActionScrollUp:
		// The composer owns the arrows while it holds text to edit; an
		// empty composer has nothing to move, so its Up/Down scroll
		// the transcript. PgUp/PgDn/Home/End scroll either way.
		if t.focus != focusNormal || t.composerOwnsArrows() {
			return ev
		}
		t.tr.SetScrolled(true)
		t.pane.ScrollBy(-1)
		// Keyboard scroll paths hit the seam like the mouse wheel does:
		// backfill the collapsed older items when the viewport is at the
		// top of the painted window.
		t.maybeBackfillAtSeam()
		return nil
	case ActionScrollDown:
		if t.focus != focusNormal || t.composerOwnsArrows() {
			return ev
		}
		t.scrollPaneDown(1)
		return nil
	case ActionPageUp:
		if t.focus != focusNormal {
			return ev
		}
		t.tr.SetScrolled(true)
		t.pane.PageUp()
		t.maybeBackfillAtSeam()
		return nil
	case ActionPageDown:
		if t.focus != focusNormal {
			return ev
		}
		t.pane.PageDown()
		t.returnToTailAtBottom()
		return nil
	case ActionTop:
		if t.focus != focusNormal {
			return ev
		}
		t.tr.SetScrolled(true)
		t.pane.ScrollToBeginning()
		t.maybeBackfillAtSeam()
		return nil
	case ActionBottom:
		if t.focus != focusNormal {
			return ev
		}
		t.pane.ScrollToEnd()
		t.returnToTail()
		return nil
	}
	return ev
}

// composerOwnsArrows reports whether the composer holds text the arrow
// keys would edit. An empty composer has no cursor to move, so its
// Up/Down scroll the transcript; with text the arrows edit it.
func (t *App) composerOwnsArrows() bool {
	return t.Input.GetText() != ""
}
