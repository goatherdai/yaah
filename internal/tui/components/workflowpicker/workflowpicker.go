package workflowpicker

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/components/modal"
	"github.com/rivo/tview"
)

const modalPageName = "workflowpicker_modal"

// Entry is one selectable workflow spec: the bare name (the run handle) and
// its absolute path.
type Entry struct {
	Name string
	Path string
}

// Show displays the workflow picker over the given pages. onSelect receives
// the chosen bare name; onDismiss runs before onSelect and is also invoked on
// Escape, so callers restore their focus bookkeeping in one place. The
// returned func dismisses the picker programmatically (and is how tests
// exercise the Escape path). bg is the chrome background the caller resolved
// from its theme (Theme.SurroundColor): the picker carries no theme of its own,
// and reading the live tview global at Show time would ignore NO_COLOR.
// mainText is the foreground the caller resolved for the item text
// (Theme.SurroundFgColor), for the same reason: the old hardcoded white was
// invisible on a light surround.
func Show(app *tview.Application, pages *tview.Pages, entries []Entry, onSelect func(name string), onDismiss func(), focusAfter tview.Primitive, bg, mainText tcell.Color) func() {
	closed := false
	dismiss := func() {
		if closed {
			return
		}
		closed = true
		pages.RemovePage(modalPageName)
		if focusAfter != nil {
			app.SetFocus(focusAfter)
		}
		if onDismiss != nil {
			onDismiss()
		}
	}

	list := tview.NewList().
		ShowSecondaryText(true)
	list.SetMainTextColor(mainText).
		SetSecondaryTextColor(tcell.ColorGray).
		SetSelectedTextColor(tcell.ColorWhite).
		SetSelectedBackgroundColor(tcell.ColorDarkCyan)

	add := func(e Entry) {
		list.AddItem(e.Name, e.Path, 0, func() {
			dismiss()
			if onSelect != nil {
				onSelect(e.Name)
			}
		})
	}
	for _, e := range entries {
		add(e)
	}

	list.SetBorder(true).
		SetTitle(" Workflow Picker ").
		SetTitleColor(tcell.ColorYellow)

	list.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		switch ev.Key() {
		case tcell.KeyEscape:
			dismiss()
			return nil
		}
		return ev
	})

	// The picker is surround chrome: it paints the caller's theme-resolved
	// background. A hardcoded black here would punch a hole in a grey (or
	// light) surround; the live tview global would ignore NO_COLOR.
	filter := tview.NewInputField().
		SetFieldBackgroundColor(bg).
		SetPlaceholder("filter workflows...").
		SetPlaceholderTextColor(tcell.ColorGray)

	filter.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		switch ev.Key() {
		case tcell.KeyEscape:
			dismiss()
			return nil
		case tcell.KeyDown, tcell.KeyEnter:
			// Hand off to the list so the picker is navigable from the filter.
			app.SetFocus(list)
			return nil
		}
		return ev
	})

	filter.SetChangedFunc(func(text string) {
		list.Clear()
		text = strings.ToLower(text)
		for _, e := range entries {
			if text == "" || strings.Contains(strings.ToLower(e.Name), text) || strings.Contains(strings.ToLower(e.Path), text) {
				add(e)
			}
		}
	})

	inner := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(filter, 1, 0, false).
		AddItem(list, 0, 1, true)

	inner.SetBorder(true).
		SetTitle(" Workflow Picker ").
		SetTitleColor(tcell.ColorYellow)

	pages.AddPage(modalPageName, modal.Wrap(inner), true, true)
	// Focus the filter so typing immediately filters (keyboard-first); ArrowDown
	// or Enter moves to the list.
	app.SetFocus(filter)
	return dismiss
}
