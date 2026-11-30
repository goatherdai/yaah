// Package help renders the help overlay showing keybindings and commands.
//
// Triggered by ":help" (the palette's help entry).
package help

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/command"
	"github.com/goatherdai/yaah/internal/tui/components/modal"
	"github.com/rivo/tview"
)

// Binding is a keybinding entry for the help overlay.
type Binding struct {
	Label    string
	HelpText string
}

const modalPageName = "help_modal"

// CommandLines renders the ":command" reference from the command palette's
// entries. Deriving it from DefaultEntries keeps the help menu and the
// palette in lockstep: ":agent" and ":mode" used to be missing here because
// the list was hand-maintained. Usage() supplies the argument form for
// arg-taking commands, so ":model [name]" is accurate too. fg is the
// foreground the caller resolved for the command names
// (Theme.SurroundFgColor): the overlay carries no theme of its own, and a
// hardcoded white label was invisible on a light surround.
func CommandLines(entries []command.Entry, fg tcell.Color) []string {
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		spec := ":" + e.Label
		if u := command.Usage(e.Cmd); u != "" {
			spec = u
		}
		// Usage forms contain literal brackets (":model [name]",
		// ":mode [read-only|full]"). The text view has dynamic colours
		// on, so an unescaped "[name]" would be consumed as a style
		// tag and the argument hint would vanish on screen.
		lines = append(lines, fmt.Sprintf("  %s [dim]%s[-]", colors.FgTag(fg, tview.Escape(spec)), e.Desc))
	}
	return lines
}

// Show displays the help overlay with keybindings and command reference.
// fg is the foreground the caller resolved for the keybinding and command
// labels (Theme.SurroundFgColor) — the overlay carries no theme of its own,
// and a hardcoded white label was invisible on a light surround. The headers
// keep their yellow accent and the descriptions stay dim, both readable in
// every variant. onDismiss is called when the overlay is dismissed (Escape
// or Enter).
func Show(app *tview.Application, pages *tview.Pages, bindings []Binding, entries []command.Entry, fg tcell.Color, onDismiss func()) {
	var lines []string
	lines = append(lines, "[yellow]Keyboard Shortcuts[-]\n\n")
	for _, b := range bindings {
		lines = append(lines, fmt.Sprintf("  %s [dim]%s[-]", colors.FgTag(fg, b.Label), b.HelpText))
	}
	lines = append(lines, "\n[yellow]Commands (Ctrl+P → :command)[-]\n")
	lines = append(lines, CommandLines(entries, fg)...)

	textView := tview.NewTextView().
		SetDynamicColors(true).
		SetText(strings.Join(lines, "\n"))
	textView.SetBorder(true).
		SetTitle(" Help ").
		SetTitleColor(tcell.ColorYellow)

	flex := modal.Wrap(textView)

	flex.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		if ev.Key() == tcell.KeyEscape || ev.Key() == tcell.KeyEnter {
			pages.RemovePage(modalPageName)
			onDismiss()
			return nil
		}
		return ev
	})

	pages.AddPage(modalPageName, flex, true, true)
	app.SetFocus(textView)
}
