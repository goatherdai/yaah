// Package approval renders interactive approval modals for tool calls.
//
// Dispatched from CtrlApproval events, the modal shows the tool name,
// arguments, and Yes/No buttons. The result is returned via a callback.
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

	modal := tview.NewModal().
		SetText(text).
		AddButtons([]string{"Yes", "No"})
	modal.SetDoneFunc(func(buttonIndex int, buttonLabel string) {
		// Stale-callback guard, as question.dismiss (Robin round 4, yaah-i8a8).
		if current.Load() != modal {
			return
		}
		pages.RemovePage(ModalPageName)
		current.CompareAndSwap(modal, nil)
		if onAnswer != nil {
			onAnswer(buttonLabel == "Yes")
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
		SetTitle(" Approve ").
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
