package modelpicker

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/components/modal"
	"github.com/rivo/tview"
)

const modalPageName = "modelpicker_modal"

// Show displays the model picker. onDismiss is called whenever the picker goes
// away — on selection AND on Escape — so callers can restore their own focus
// bookkeeping; it runs before onSelect. The returned func dismisses the picker
// programmatically, which is also how tests exercise the Escape path. bg is the
// chrome background the caller resolved from its theme (Theme.SurroundColor):
// the picker carries no theme of its own, and reading the live tview global at
// Show time would ignore NO_COLOR and any future theme change. mainText is the
// foreground the caller resolved for the item text (Theme.SurroundFgColor), for
// the same reason — the old hardcoded white was invisible on a light surround.
// The filter's own text and the selected-item colors keep fixed values that
// read in both variants.
func Show(app *tview.Application, pages *tview.Pages, models []string, providerNames map[string]string, onSelect, onDismiss func(model string), focusAfter tview.Primitive, bg, mainText tcell.Color) func() {
	// Idempotent: the Escape capture and the item-selected callback share this
	// closure, and the returned func is also the programmatic path, so a second
	// call (double Escape, or a dismissal racing a selection) must not release a
	// second layer of the caller's focus bookkeeping.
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
			onDismiss("")
		}
	}

	list := tview.NewList().
		ShowSecondaryText(true)
	list.SetMainTextColor(mainText).
		SetSecondaryTextColor(tcell.ColorGray).
		SetSelectedTextColor(tcell.ColorWhite).
		SetSelectedBackgroundColor(tcell.ColorDarkCyan)

	for _, m := range models {
		model := m
		provider := ""
		if idx := strings.Index(model, "/"); idx >= 0 {
			provider = model[:idx]
		}
		if name, ok := providerNames[model]; ok {
			provider = name
		}
		desc := provider
		if desc == "" {
			desc = "model"
		}

		list.AddItem(model, desc, 0, func() {
			dismiss()
			if onSelect != nil {
				onSelect(model)
			}
		})
	}

	list.SetBorder(true).
		SetTitle(" Model Picker ").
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
		SetPlaceholder("filter models...").
		SetPlaceholderTextColor(tcell.ColorGray)

	type pair struct {
		model string
		desc  string
	}

	var allItems []pair
	for _, m := range models {
		p := ""
		if idx := strings.Index(m, "/"); idx >= 0 {
			p = m[:idx]
		}
		if name, ok := providerNames[m]; ok {
			p = name
		}
		if p == "" {
			p = "model"
		}
		allItems = append(allItems, pair{m, p})
	}

	filter.SetChangedFunc(func(text string) {
		list.Clear()
		text = strings.ToLower(text)
		for _, item := range allItems {
			if text == "" || strings.Contains(strings.ToLower(item.model), text) || strings.Contains(strings.ToLower(item.desc), text) {
				list.AddItem(item.model, item.desc, 0, func() {
					dismiss()
					if onSelect != nil {
						onSelect(item.model)
					}
				})
			}
		}
	})

	inner := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(filter, 1, 0, false).
		AddItem(list, 0, 1, true)

	inner.SetBorder(true).
		SetTitle(" Model Picker ").
		SetTitleColor(tcell.ColorYellow)

	pages.AddPage(modalPageName, modal.Wrap(inner), true, true)
	app.SetFocus(list)
	return dismiss
}
