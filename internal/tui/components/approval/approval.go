// Package approval renders the shared yes/no decision modal used by two
// prompts: tool-call approval (Show) and the max-iterations continue prompt
// (ShowContinue). Both share one modal core — layer, identity guard, and
// expiry contract — and differ only in wording, so they cannot drift in
// behavior (yaah-ob9p).
//
// Dispatched from CtrlApproval / continue events, the modal shows a header,
// a body, and two buttons; the result is returned via a callback.
package approval

import (
	"fmt"
	"sync/atomic"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// ModalPageName is the page the approval modal occupies; the App checks it
// to reuse the modal layer on same-type replacement (yaah-i8a8).
const ModalPageName = "approval_modal"

// current is the modal whose page is up — the same identity guard the
// question component carries: a stale expiry must not dismiss a newer
// prompt's page (Robin, yaah-i8a8).
var current atomic.Pointer[tview.Modal]

// Show displays the approval modal for a tool call.
//
//	name  — tool name (e.g. "bash")
//	args  — tool arguments (e.g. "rm -rf /")
//	onAnswer — called with true (approved) or false (denied)
//	bg — the chrome background the caller resolved from its theme
//	     (Theme.SurroundColor), like the other modals; the modal carries
//	     no theme of its own.
//	fg — the foreground for the untagged "Tool:"/"Args:" labels, resolved
//	     the same way (Theme.SurroundFgColor). A hardcoded white here was
//	     invisible on a light surround.
//	accent — the yellow-role accent the header takes (the caller's
//	     TasksPaneBorder: #ffff00 on the dark theme, the tuned yellow on a
//	     light one). tcell.ColorDefault, which NO_COLOR resolves it to,
//	     renders the header untagged instead of pinning a colour over the
//	     terminal's own.
//
// The returned expire removes the modal without deciding, reporting whether
// it was still open: the asker stopped waiting (timeout, cancelled run), so
// the dialog must not stay on screen looking decidable (yaah-i8a8). Call it
// on the UI goroutine; focus bookkeeping belongs to the caller.
//
// Show assumes a single live App per process: the stale-decision identity
// guard (current) is package-level, so two Apps sharing this component
// would interfere with each other's page bookkeeping (yaah runs one TUI
// App; Robin round 5, yaah-i8a8).
func Show(app *tview.Application, pages *tview.Pages, name, args string, onAnswer func(bool), bg, fg, accent tcell.Color) (expire func() bool) {
	text := fmt.Sprintf("%s\n\n"+
		"%s %s\n"+
		"%s %s\n\n"+
		"[dim]Enter: Approve  Esc: Deny[-]",
		colors.FgTag(accent, "Approve tool call?"),
		colors.FgTag(fg, "Tool:"), name,
		colors.FgTag(fg, "Args:"), args)
	return show(app, pages, text, []string{"Yes", "No"}, "Yes", " Approve ", onAnswer, bg)
}

// ShowContinue displays the max-iterations continue prompt with continue-specific
// wording — "Continue run?", a free-text message, and Continue/Stop buttons —
// while sharing the approval modal's layer, identity guard, and expiry logic
// (yaah-ob9p). The continue prompt is not a tool call, so it must not read as
// one ("Approve tool call?", "Tool:/Args:", "Enter: Approve Esc: Deny").
//
//	message — the prompt body (e.g. "The agent reached the iteration limit (5). Continue?")
//	bg — the chrome background, as Show's.
//	accent — the yellow-role accent the "Continue run?" header takes, as
//	     Show's. There is no fg parameter: the continue prompt has no
//	     "Tool:"/"Args:" labels to colour, so only the header is tagged.
//
// The returned expire behaves exactly as Show's.
func ShowContinue(app *tview.Application, pages *tview.Pages, message string, onAnswer func(bool), bg, accent tcell.Color) (expire func() bool) {
	text := fmt.Sprintf("%s\n\n"+
		"%s\n\n"+
		"[dim]Enter: Continue  Esc: Stop[-]",
		colors.FgTag(accent, "Continue run?"),
		message)
	return show(app, pages, text, []string{"Continue", "Stop"}, "Continue", " Continue ", onAnswer, bg)
}

// show is the one modal implementation behind Show and ShowContinue: the
// layer, the package-level identity guard, and the expiry contract are shared
// so the two prompts cannot drift in anything but wording (yaah-ob9p). The
// callers tag their own header/label colours into text before calling, so
// show only needs the chrome background. positive is the button label that
// decides true.
func show(app *tview.Application, pages *tview.Pages, text string, buttons []string, positive, borderTitle string, onAnswer func(bool), bg tcell.Color) (expire func() bool) {
	modal := tview.NewModal().
		SetText(text).
		AddButtons(buttons)
	modal.SetDoneFunc(func(buttonIndex int, buttonLabel string) {
		// Stale-callback guard, as question.dismiss (Robin round 4, yaah-i8a8).
		if current.Load() != modal {
			return
		}
		pages.RemovePage(ModalPageName)
		current.CompareAndSwap(modal, nil)
		if onAnswer != nil {
			onAnswer(buttonLabel == positive)
		}
	})

	// The modal is surround chrome (docs/tui-components.md): it takes the
	// caller's theme-resolved background rather than tcell.ColorDefault,
	// which punched a hole of terminal background through the grey, and
	// rather than tview's own default, which NewModal pins to the contrast
	// color. Modal.SetBackgroundColor delegates to the form and frame (its
	// tview source says so), NOT the outer Box — the Box paints the border
	// ring, so it is set explicitly. TestShow_BackgroundFollowsSurround
	// fails if either call is dropped.
	modal.SetBackgroundColor(bg)
	modal.Box.SetBackgroundColor(bg)
	modal.SetBorder(true).
		SetTitle(borderTitle).
		SetTitleColor(tcell.ColorYellow)

	pages.AddPage(ModalPageName, modal, false, true)
	app.SetFocus(modal)
	current.Store(modal)
	return func() bool {
		if current.Load() != modal || !pages.HasPage(ModalPageName) {
			return false
		}
		pages.RemovePage(ModalPageName)
		current.CompareAndSwap(modal, nil)
		return true
	}
}
