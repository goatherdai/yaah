// Package approval renders interactive approval modals for tool calls.
//
// Dispatched from CtrlApproval events, the modal shows the tool name,
// arguments, and Yes/No buttons. The result is returned via a callback.
package approval

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const modalPageName = "approval_modal"

// Show displays the approval modal for a tool call.
//
//	name  — tool name (e.g. "bash")
//	args  — tool arguments (e.g. "rm -rf /")
//	onAnswer — called with true (approved) or false (denied)
//	bg — the chrome background the caller resolved from its theme
//	     (Theme.SurroundColor), like the other modals; the modal carries
//	     no theme of its own.
func Show(app *tview.Application, pages *tview.Pages, name, args string, onAnswer func(bool), bg tcell.Color) {
	text := fmt.Sprintf("[yellow]Approve tool call?[-]\n\n"+
		"[white]Tool:[-] %s\n"+
		"[white]Args:[-] %s\n\n"+
		"[dim]Enter: Approve  Esc: Deny[-]", name, args)

	modal := tview.NewModal().
		SetText(text).
		AddButtons([]string{"Yes", "No"}).
		SetDoneFunc(func(buttonIndex int, buttonLabel string) {
			pages.RemovePage(modalPageName)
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

	pages.AddPage(modalPageName, modal, false, true)
	app.SetFocus(modal)
}
