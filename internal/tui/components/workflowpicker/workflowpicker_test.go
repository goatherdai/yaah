package workflowpicker

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// filterField digs the filter input out of the picker's page so a test can
// read the style the picker set on it. The shape is modal.Wrap's centered
// column around the inner flex; a layout change fails loudly rather than
// silently skipping the assertions.
func filterField(t *testing.T, pages *tview.Pages) *tview.InputField {
	t.Helper()
	page := pages.GetPage(modalPageName)
	if page == nil {
		t.Fatalf("page %q not found", modalPageName)
	}
	outer, ok := page.(*tview.Flex)
	if !ok {
		t.Fatalf("page primitive = %T, want *tview.Flex (modal.Wrap)", page)
	}
	center, ok := outer.GetItem(1).(*tview.Flex)
	if !ok {
		t.Fatalf("modal center = %T, want *tview.Flex", outer.GetItem(1))
	}
	inner, ok := center.GetItem(1).(*tview.Flex)
	if !ok {
		t.Fatalf("modal content = %T, want *tview.Flex", center.GetItem(1))
	}
	field, ok := inner.GetItem(0).(*tview.InputField)
	if !ok {
		t.Fatalf("filter row = %T, want *tview.InputField", inner.GetItem(0))
	}
	return field
}

// TestShow_FilterBackgroundComesFromTheCaller pins the filter's field
// background to the color the caller passed in — the theme's surround — and
// not to the live tview global, which knows nothing about the theme and
// ignores NO_COLOR. The ambient global is deliberately loud (red): a picker
// that reads it at Show time paints red, which is exactly what the theme
// handoff exists to stop. tview v0.42.0 exposes no GetFieldBackgroundColor,
// but SetFieldBackgroundColor writes through to the field's text style, so
// GetFieldStyle is where the value is observable.
func TestShow_FilterBackgroundComesFromTheCaller(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })

	app := tview.NewApplication()
	pages := tview.NewPages()
	want := tcell.ColorGreen
	Show(app, pages,
		[]Entry{{Name: "spec", Path: "/tmp/spec.yml"}},
		nil, nil, nil, want, tcell.ColorDefault,
	)

	_, bg, _ := filterField(t, pages).GetFieldStyle().Decompose()
	if bg != want {
		t.Errorf("filter field background = %v, want the caller's %v (the live global was %v)",
			bg, want, tview.Styles.PrimitiveBackgroundColor)
	}
}

// The programmatic dismiss path (the returned closure) must notify without
// selecting: the caller restores focus in onDismiss, so a picker that
// swallowed dismissal would leave the modal layer claimed forever.
func TestShow_ProgrammaticDismissNotifies(t *testing.T) {
	app := tview.NewApplication()
	pages := tview.NewPages()
	dismissed := 0
	selected := ""
	dismiss := Show(app, pages,
		[]Entry{{Name: "spec", Path: "/tmp/spec.yml"}},
		func(n string) { selected = n },
		func() { dismissed++ },
		nil, tcell.ColorDefault, tcell.ColorDefault,
	)
	if got := pages.GetPageCount(); got != 1 {
		t.Fatalf("page count after Show = %d, want 1", got)
	}
	dismiss()
	if dismissed != 1 {
		t.Fatalf("onDismiss called %d times, want 1", dismissed)
	}
	if selected != "" {
		t.Errorf("onSelect fired on dismissal with %q", selected)
	}
	if got := pages.GetPageCount(); got != 0 {
		t.Fatalf("page count after dismiss = %d, want 0", got)
	}
}

// TestShow_EscapeKeyDismisses exercises the REAL Escape path: a key event
// dispatched through the list's and the filter's input captures, not the
// programmatic closure. A regression removing either Escape handler must
// fail here — the picker would leave the modal layer claimed forever.
func TestShow_EscapeKeyDismisses(t *testing.T) {
	for _, target := range []string{"list", "filter"} {
		t.Run(target, func(t *testing.T) {
			app := tview.NewApplication()
			pages := tview.NewPages()
			dismissed := 0
			selected := ""
			Show(app, pages,
				[]Entry{{Name: "spec", Path: "/tmp/spec.yml"}},
				func(n string) { selected = n },
				func() { dismissed++ },
				nil, tcell.ColorDefault, tcell.ColorDefault,
			)

			// Same traversal as filterField: modal.Wrap's centered column
			// around the inner flex (filter row 0, list row 1). tview has no
			// InputCapture getter, so the key goes through InputHandler —
			// the public path that runs the capture, exactly as a real
			// keypress does.
			outer := pages.GetPage(modalPageName).(*tview.Flex)
			center := outer.GetItem(1).(*tview.Flex)
			inner := center.GetItem(1).(*tview.Flex)
			var handler func(*tcell.EventKey, func(tview.Primitive))
			if target == "list" {
				handler = inner.GetItem(1).(*tview.List).InputHandler()
			} else {
				handler = inner.GetItem(0).(*tview.InputField).InputHandler()
			}
			handler(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone), func(tview.Primitive) {})

			if dismissed != 1 {
				t.Fatalf("onDismiss called %d times after Escape, want 1", dismissed)
			}
			if selected != "" {
				t.Errorf("onSelect fired on Escape with %q", selected)
			}
			if got := pages.GetPageCount(); got != 0 {
				t.Fatalf("page count after Escape = %d, want 0", got)
			}
		})
	}
}
