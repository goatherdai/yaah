// Package question renders interactive question modals in the TUI.
//
// Dispatched from CtrlQuestion events, the modal shows a question header,
// body text, and a list of selectable options. Answers are returned via
// a callback.
package question

import (
	"fmt"
	"sync/atomic"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/components/modal"
	"github.com/rivo/tview"
)

// Answer contains the user's response to a question.
type Answer struct {
	Selected []string
	Multiple bool
}

// Modal wraps a tview modal for asking structured questions.
type Modal struct {
	app      *tview.Application
	pages    *tview.Pages
	flex     *tview.Flex
	list     *tview.List
	onAnswer func(answer Answer)
	options  []option
	header   string
	question string
	multiple bool
	selected map[int]bool
	// mainText is the foreground the caller resolved for the option labels
	// (Theme.SurroundFgColor); the modal carries no theme of its own.
	mainText tcell.Color
}

type option struct {
	Label       string
	Description string
}

// ModalPageName is the page the question modal occupies; the App checks it
// to reuse the modal layer on same-type replacement (yaah-i8a8).
const ModalPageName = "question_modal"

// current is the instance whose page is up. Show replaces the page, and an
// older prompt's Done can close before its expire runs on the UI queue —
// without an identity check the stale expiry would dismiss the NEWER
// prompt's modal (Robin, yaah-i8a8). Atomic because tests drive Show off
// the UI goroutine; production reads/writes are UI-goroutine-confined.
var current atomic.Pointer[Modal]

// Show displays the question modal and returns answers via callback. mainText
// is the foreground the caller resolved for the option labels
// (Theme.SurroundFgColor): the old hardcoded white was invisible on a light
// surround. The header keeps its yellow accent and the selected-item colors
// stay fixed, both readable in every variant.
//
// Show assumes a single live App per process: the stale-expiry identity
// guard (current) is package-level, so two Apps sharing this component
// would interfere with each other's page bookkeeping (yaah runs one TUI
// App; Robin round 5, yaah-i8a8).
//
// The returned expire removes the modal without answering, reporting whether
// it was still open: the asker stopped waiting (timeout, cancelled run), so
// the dialog must not stay on screen looking answerable (yaah-i8a8). Call it
// on the UI goroutine; focus bookkeeping belongs to the caller.
func Show(app *tview.Application, pages *tview.Pages, header, questionText string, opts []struct{ Label, Description string }, multiple bool, onAnswer func(Answer), mainText tcell.Color) (expire func() bool) {
	m := &Modal{
		app:      app,
		pages:    pages,
		header:   header,
		question: questionText,
		multiple: multiple,
		onAnswer: onAnswer,
		selected: make(map[int]bool),
		mainText: mainText,
	}
	for _, o := range opts {
		m.options = append(m.options, option{Label: o.Label, Description: o.Description})
	}

	m.build()
	pages.AddPage(ModalPageName, m.flex, true, true)
	app.SetFocus(m.list)
	current.Store(m)
	return func() bool {
		if current.Load() != m || !pages.HasPage(ModalPageName) {
			return false
		}
		pages.RemovePage(ModalPageName)
		current.CompareAndSwap(m, nil)
		return true
	}
}

func (m *Modal) build() {
	titleText := fmt.Sprintf("[yellow]%s[-]\n\n%s", m.header, m.question)
	if m.multiple {
		titleText += "\n[dim](Space to select, Enter to confirm)[-]"
	} else {
		titleText += "\n[dim](Enter to select, Esc to cancel)[-]"
	}
	title := tview.NewTextView().
		SetDynamicColors(true).
		SetText(titleText)

	m.list = tview.NewList().
		ShowSecondaryText(true)
	m.list.SetMainTextColor(m.mainText).
		SetSecondaryTextColor(tcell.ColorGray).
		SetSelectedTextColor(tcell.ColorWhite).
		SetSelectedBackgroundColor(tcell.ColorDarkCyan)

	for i, o := range m.options {
		idx := i
		label := o.Label
		desc := o.Description
		if m.multiple {
			label = "☐ " + label
		}
		m.list.AddItem(label, desc, 0, func() {
			if m.multiple {
				m.toggle(idx)
			} else {
				m.dismiss([]string{o.Label})
			}
		})
	}

	m.list.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		switch ev.Key() {
		case tcell.KeyEscape:
			m.dismiss(nil)
			return nil
		case tcell.KeyEnter:
			if m.multiple {
				m.dismiss(nil)
				return nil
			}
		case tcell.KeyRune:
			if ev.Rune() == ' ' && m.multiple {
				idx := m.list.GetCurrentItem()
				m.toggle(idx)
				return nil
			}
		}
		return ev
	})

	inner := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(title, 0, 1, false).
		AddItem(m.list, 0, 3, true)
	inner.SetBorder(true).
		SetTitle(" Question ").
		SetTitleColor(tcell.ColorYellow)

	m.flex = modal.Wrap(inner)
}

func (m *Modal) toggle(idx int) {
	if m.selected[idx] {
		delete(m.selected, idx)
	} else {
		m.selected[idx] = true
	}
	o := m.options[idx]
	label := "☐ " + o.Label
	if m.selected[idx] {
		label = "☑ " + o.Label
	}
	m.list.SetItemText(idx, label, o.Description)
}

func (m *Modal) dismiss(labels []string) {
	// A stale answer callback from a replaced prompt must not remove the
	// newer page or release its reused layer (Robin round 4, yaah-i8a8).
	if current.Load() != m {
		return
	}
	m.pages.RemovePage(ModalPageName)
	current.CompareAndSwap(m, nil)
	if m.onAnswer != nil {
		ans := Answer{Multiple: m.multiple}
		if labels != nil {
			ans.Selected = labels
		} else if m.multiple {
			var sel []string
			for i, o := range m.options {
				if m.selected[i] {
					sel = append(sel, o.Label)
				}
			}
			ans.Selected = sel
		}
		m.onAnswer(ans)
	}
}
