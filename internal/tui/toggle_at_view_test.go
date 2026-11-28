package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// toggle_at_view_test.go — Ctrl+O's meaning: the block the viewport's top row
// belongs to, and only that one.

// TestToggleBlockAtViewTogglesTheBlockAtTheTopRow pins the whole path: the
// pane's offset is read as a row, the row is resolved to a block, and only
// that block flips. A top row that holds no block falls forward to the next
// one; a top row below every block toggles nothing.
func TestToggleBlockAtViewTogglesTheBlockAtTheTopRow(t *testing.T) {
	ui := New("test")
	ui.appendMessage("a note")                       // 0: no block
	ui.AddToolStart("1", "bash", "ls")               // 1
	ui.AddToolStart("2", "read", "a.txt")            // 2
	ui.appendMessage(strings.Repeat("filler\n", 40)) // 3: keeps the pane scrollable
	ui.refreshMessages()

	// Manual scroll mode: a repaint must leave the viewport where the reader
	// put it. This key exists for a reader scrolled up, so it must not yank the
	// transcript to the tail as a side effect.
	ui.tr.SetScrolled(true)

	firstRow, ok := ui.tr.ItemRow(1)
	if !ok {
		t.Fatal("the first tool block is outside the painted window")
	}
	ui.pane.ScrollTo(firstRow)
	if !ui.ToggleBlockAtView() {
		t.Fatal("a tool block at the top row toggled nothing")
	}
	if blocks := toolBlocks(ui, "1"); len(blocks) != 1 || !blocks[0].IsExpanded() {
		t.Fatalf("the block at the top row did not expand: %+v", blocks)
	}
	if blocks := toolBlocks(ui, "2"); len(blocks) != 1 || blocks[0].IsExpanded() {
		t.Error("the block below the top row was expanded")
	}

	// A text row falls forward to the next block: it is what the reader means
	// when the block's own first row is the header they scrolled past.
	noteRow, ok := ui.tr.ItemRow(0)
	if !ok {
		t.Fatal("the leading text item is outside the painted window")
	}
	ui.pane.ScrollTo(noteRow)
	if !ui.ToggleBlockAtView() {
		t.Fatal("a text top row did not fall forward to the block below it")
	}
	if blocks := toolBlocks(ui, "1"); len(blocks) != 1 || blocks[0].IsExpanded() {
		t.Error("the fall-forward toggle did not collapse the same block")
	}

	// Below every block there is nothing to toggle, and the key must say so
	// rather than repainting for nothing.
	belowRow, ok := ui.tr.ItemRow(3)
	if !ok {
		t.Fatal("the trailing text item is outside the painted window")
	}
	ui.pane.ScrollTo(belowRow)
	if ui.ToggleBlockAtView() {
		t.Error("a top row below every block toggled something")
	}
}

// TestToggleBlockAtViewWithoutBlocksIsInert pins the empty case: a transcript
// holding no block (or nothing at all) reports no toggle, so the key is
// visibly inert instead of appearing to work.
func TestToggleBlockAtViewWithoutBlocksIsInert(t *testing.T) {
	ui := New("test")
	if ui.ToggleBlockAtView() {
		t.Error("an empty transcript reported a toggle")
	}

	ui.appendMessage("just a note")
	ui.refreshMessages()
	if ui.ToggleBlockAtView() {
		t.Error("a transcript with no blocks reported a toggle")
	}
}

// TestTranslate_CtrlOTogglesTheBlockAtTheView pins the key itself, and the
// neighbouring binding it must not disturb: Ctrl+R keeps the reasoning toggle
// it had, and Ctrl+O is the per-block counterpart to Ctrl+T's all-blocks one.
func TestTranslate_CtrlOTogglesTheBlockAtTheView(t *testing.T) {
	if got := Translate(tcell.NewEventKey(tcell.KeyCtrlO, 0, tcell.ModCtrl), DefaultBindings()); got != ActionToggleBlockAtView {
		t.Errorf("Ctrl+O translated to %v, want ActionToggleBlockAtView", got)
	}
	if got := Translate(tcell.NewEventKey(tcell.KeyCtrlR, 0, tcell.ModCtrl), DefaultBindings()); got != ActionToggleReasoning {
		t.Errorf("Ctrl+R translated to %v, want ActionToggleReasoning", got)
	}
}

// Ctrl+O must claim manual scroll before repainting: in follow mode
// refreshMessages re-snaps to the tail and the block just toggled leaves the
// top of the view.
func TestToggleBlockAtViewClaimsManualScroll(t *testing.T) {
	ui := New("test")
	ui.AddToolStart("1", "read", "a.go")
	ui.appendMessage("a note")
	ui.refreshMessages() // lays the rows out; the draw below only sizes the pane
	// A real draw sizes the pane; without it the follow-mode tail offset is an
	// artifact (ClampOffset against height 0 parks it past the last row). The
	// short log fits the page, so follow mode is at offset 0 with the block at
	// row 0 — the state in which a repaint used to re-snap and scroll the
	// toggle off the top.
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(80, 24)
	ui.Root.SetRect(0, 0, 80, 24)
	ui.Root.Draw(sim)
	if ui.tr.UserScrolled() {
		t.Fatal("setup: view already manual")
	}
	if !ui.ToggleBlockAtView() {
		t.Fatal("no block toggled")
	}
	if !ui.tr.UserScrolled() {
		t.Error("a toggle in follow mode did not claim manual scroll")
	}
}
