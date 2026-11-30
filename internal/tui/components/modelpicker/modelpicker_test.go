package modelpicker

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// Escape calls dismiss without calling onSelect, so dismissal must report
// itself or the caller can never restore focus (Esc would stop working
// afterwards). Both the Escape branch and the item-selected branch route
// through this same closure.
func TestShow_DismissNotifiesAndLeavesNoPage(t *testing.T) {
	app := tview.NewApplication()
	pages := tview.NewPages()

	var selected bool
	dismissed := 0
	dismiss := Show(app, pages,
		[]string{"provider/model"}, map[string]string{"provider/model": "Provider"},
		func(string) { selected = true },
		func(string) { dismissed++ },
		nil,
		tcell.ColorDefault, tcell.ColorDefault,
	)

	if got := pages.GetPageCount(); got != 1 {
		t.Fatalf("page count after Show = %d, want 1", got)
	}
	dismiss()

	if dismissed != 1 {
		t.Fatalf("onDismiss called %d times, want exactly 1", dismissed)
	}
	if selected {
		t.Error("onSelect fired on dismissal")
	}
	if got := pages.GetPageCount(); got != 0 {
		t.Fatalf("page count after dismiss = %d, want 0", got)
	}
}

// Escape and selection share the dismiss closure, and it is the documented
// programmatic path, so a second call must not release another focus layer.
func TestShow_DismissIsIdempotent(t *testing.T) {
	app := tview.NewApplication()
	pages := tview.NewPages()

	dismissed := 0
	dismiss := Show(app, pages,
		[]string{"provider/model"}, map[string]string{"provider/model": "Provider"},
		nil,
		func(string) { dismissed++ },
		nil,
		tcell.ColorDefault, tcell.ColorDefault,
	)

	dismiss()
	dismiss()

	if dismissed != 1 {
		t.Fatalf("onDismiss called %d times, want exactly 1 across two dismissals", dismissed)
	}
}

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
		[]string{"provider/model"}, map[string]string{"provider/model": "Provider"},
		nil, nil, nil, want, tcell.ColorDefault,
	)

	_, bg, _ := filterField(t, pages).GetFieldStyle().Decompose()
	if bg != want {
		t.Errorf("filter field background = %v, want the caller's %v (the live global was %v)",
			bg, want, tview.Styles.PrimitiveBackgroundColor)
	}
}
