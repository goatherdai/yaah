package tui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
	"github.com/goatherdai/yaah/internal/tui/components/banner"
	"github.com/goatherdai/yaah/internal/tui/components/infopane"
	"github.com/goatherdai/yaah/internal/tui/components/input"
	localTodo "github.com/goatherdai/yaah/internal/tui/components/todo"
	"github.com/rivo/tview"
)

// buildUI wires the component tree and layout.
func (t *App) buildUI() {
	// Surround background: an explicit grey from the theme, not whatever
	// the terminal's default happens to be, so the conversation's black
	// keeps its contrast on a terminal whose background is anything but
	// black. It must be assigned before the chrome below: every tview
	// primitive captures the global at construction, so a later
	// assignment would only reach primitives built afterwards.
	//
	// Theme resolves the empty sentinel and NO_COLOR to tcell.ColorDefault
	// (see Theme.SurroundColor), so the opt-outs — and NO_COLOR in
	// particular — leave the terminal's own background alone instead of
	// imposing the grey. The same value reaches the pane's outside-the-fill
	// cells below.
	surround := t.Theme.SurroundColor()
	tview.Styles.PrimitiveBackgroundColor = surround
	// The default foreground for untagged chrome — input text, todo
	// content, picker items, modals — is the theme's surround_fg, not
	// tcell.ColorWhite: a light surround rendered white-on-white. Like the
	// background it must be assigned HERE, before the chrome below, because
	// tview captures Styles.PrimaryTextColor at construction (the todo and
	// echo TextViews included), so a later assignment would only reach
	// primitives built afterwards. NO_COLOR resolves to the terminal's own
	// foreground, the same opt-out the surround background takes.
	tview.Styles.PrimaryTextColor = t.Theme.SurroundFgColor()

	var bannerLines int
	bannerLines, t.Banner = banner.Build(t.Theme.Dim)
	// The transcript pane replaces a TextView: the model's wrapped-row
	// table is painted per visible row (transcript.Pane.Draw), so the
	// paint cost is O(viewport) instead of O(buffer) per frame. The
	// mouse capture (scroll.go paneMouseCapture) rides the pane's Box
	// seam; tview forwards wheel actions to every child's handler, so
	// it fires wherever the wheel spins — the same exposure the
	// TextView path had.
	t.pane.SetMouseCapture(t.paneMouseCapture)
	// Frameless true black (#000000 by default, from the theme): the fill
	// runs to the pane's full rect — out to where a border line would
	// sit. Terminal themes may remap ANSI color 0, so the pane uses RGB
	// black; the echo keeps ANSI ColorBlack, whose terminal-rendered
	// shade the owner prefers for the pin.
	convoBg := t.Theme.ConversationColor()
	// The empty ConversationBg sentinel resolves to tcell.ColorDefault — a
	// transparent conversation pane, the 0.223.0 regression class — so the
	// consumer refuses it and keeps the pane a surface of its own. Configuring
	// the sentinel stays legal (an opt-out of the fill); rendering it is not.
	if convoBg == tcell.ColorDefault {
		convoBg = tcell.NewRGBColor(0, 0, 0)
	}
	t.pane.SetBackgroundColor(convoBg)
	// Cells outside the fill — the half-block edges, and any border ring
	// — blend into the surrounding chrome instead of a hardcoded black,
	// so the frame reads as the boundary of the grey surround.
	t.pane.SetSurroundBg(surround)
	// Top/bottom padding rows become half-block edges (Pane.Draw), so the
	// black starts and ends at mid-cell — level with the Info pane's
	// border glyphs, which sit at the cell center rather than its edge.
	t.pane.SetBorderPadding(1, 1, 0, 0)

	// Prompt input: bordered TextArea with pink border. Grows up to
	// promptMaxContentLines content rows as the user types, then the
	// TextArea scrolls internally.
	prompt := input.BuildPrompt(t.Theme)
	t.Input = prompt.TextArea
	t.prompt = prompt
	prompt.TextArea.SetChangedFunc(func() {
		t.growPromptInput()
		t.updateSuggestions()
	})

	// Activity line: spinner/gauge + state label, always reserved.
	t.activityLine = activity.NewRow(t.Theme)

	// Typeahead strip: zero height until a colon command name is being typed,
	// then grows to fit the matches.
	t.suggestionsView = tview.NewTextView().
		SetDynamicColors(true).
		SetWrap(false)

	// Sticky prompt echo: shows the current user prompt at the top of
	// the messages pane so it never scrolls away. Wraps up to
	// promptEchoMaxLines rows; longer prompts truncate with "…".
	t.promptEcho = tview.NewTextView().
		SetDynamicColors(true).
		SetWrap(true).
		SetWordWrap(true)
	// The pin is chrome: it sits in the frame around the conversation, so it
	// carries the SURROUND background, not the conversation fill (owner
	// feedback, yaah-wuny). Not ANSI ColorBlack either — terminal palettes
	// remap ANSI color 0 (Ubuntu renders it purple-tinted).
	t.promptEcho.SetBackgroundColor(surround)

	t.InfoPane = infopane.Build(t.Theme.InfoPaneBorder)
	t.TodoPane = localTodo.Build(nil, t.Theme.TasksPaneBorder)
	// Two fixed rows per dispatch: a title and a structured model/timer row.
	// No wrapping — a long model name clips at the pane edge instead of
	// creating a third row the fixed height would clip away.
	t.BackgroundJobsPane = tview.NewTextView().
		SetDynamicColors(true).
		SetWrap(false)
	t.BackgroundJobsPane.SetBorder(true)
	t.BackgroundJobsPane.SetTitle(" Subagents ")
	t.BackgroundJobsPane.SetBorderColor(tcell.GetColor(t.Theme.SubAgentsBorder))
	t.BackgroundJobsPane.SetTitleColor(tcell.GetColor(t.Theme.SubAgentsBorder))

	// Workflow pane: live per-node progress for an in-session workflow run.
	// Its size tracks the run dynamically (see renderWorkflowPane), like the
	// Subagents and Tasks panes, and it is hidden (0 rows) until a run starts.
	// No wrapping: the pane's height budget is one row per node, so a long
	// path or reason clips at the pane edge instead of wrapping into rows the
	// fixed height would clip away (the full reason stays in the run report /
	// expanded tool result).
	t.WorkflowPane = tview.NewTextView().
		SetDynamicColors(true).
		SetWrap(false)
	t.WorkflowPane.SetBorder(true)
	t.WorkflowPane.SetTitle(" Workflow ")
	t.WorkflowPane.SetBorderColor(tcell.GetColor(t.Theme.WorkflowPaneBorder))
	t.WorkflowPane.SetTitleColor(tcell.GetColor(t.Theme.WorkflowPaneBorder))

	t.bannerLines = bannerLines
	headerRows := bannerLines + 1 // + the padding row below the tagline
	rows := make([]int, headerRows)
	for i := range rows {
		rows[i] = 1
	}

	t.Header = tview.NewGrid().
		SetRows(rows...).
		SetColumns(-1).
		SetBorders(false)

	// The banner spans its own lines only; the last grid row stays
	// empty — the blank seam between the tagline and whatever sits
	// below the header, gone together with the banner on :banner.
	t.Header.AddItem(t.Banner, 0, 0, bannerLines, 1, 0, 0, false)

	messagesCol := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(t.pane, 0, 1, false)
	t.messagesCol = messagesCol

	rightPane := tview.NewFlex().
		SetDirection(tview.FlexRow)
	rightPane.AddItem(t.InfoPane, 0, 3, false)
	rightPane.AddItem(t.BackgroundJobsPane, 0, 0, false)
	rightPane.AddItem(t.WorkflowPane, 0, 0, false)
	rightPane.AddItem(t.TodoPane, 0, 1, false)
	t.rightPane = rightPane

	columns := tview.NewFlex().
		SetDirection(tview.FlexColumn).
		AddItem(messagesCol, 0, 4, true).
		AddItem(rightPane, 0, 1, false)

	// The sticky pin spans the full body width, above both columns.
	body := tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(t.promptEcho, 0, 0, false).
		AddItem(columns, 0, 1, true)
	t.body = body

	t.Root = tview.NewFlex().
		SetDirection(tview.FlexRow).
		SetFullScreen(true)

	t.Root.AddItem(t.Header, t.headerHeight(), 0, false)
	t.Root.AddItem(body, 0, 1, true)
	// Blank seam between the body and the activity line: when the
	// conversation fills the viewport, its leading edge — and the
	// scrollbar, whose track ends with the pane — never sits flush
	// against the activity line. The right column ends here too.
	// Blank seam between the body and the activity line: when the
	// conversation fills the viewport, its leading edge — and the
	// scrollbar, whose track ends with the pane — never sits flush
	// against the activity line. The right column ends here too.
	t.Root.AddItem(tview.NewBox(), 1, 0, false)
	t.Root.AddItem(t.activityLine, 1, 0, false)
	t.Root.AddItem(t.suggestionsView, 0, 0, false)
	t.Root.AddItem(prompt, 3, 0, true)

	t.Pages = tview.NewPages()
	t.Pages.AddPage("main", t.Root, true, true)
	t.App.SetRoot(t.Pages, true).EnableMouse(true)

	// The sticky prompt header is scroll-derived: re-evaluate it after
	// every draw so pin swaps track both auto-scroll and manual scrolling.
	// The resize seam rides the same hook: the transcript's rows are
	// wrapped once at the painted width, not re-wrapped by every draw the
	// way a TextView is, so after a resize (which lays out inside
	// root.Draw, below) the pane's width and the model's painted width
	// diverge — re-wrap and queue one more frame. The correction is
	// one frame late by construction: BeforeDraw cannot see the new
	// layout, and the rows cannot be wrapped before it exists.
	t.App.SetAfterDrawFunc(func(screen tcell.Screen) {
		// Track the real screen height so the typeahead can bound its
		// rendered window on short terminals. Zero until the first draw
		// means "unknown", and the strip shows every match.
		if _, h := screen.Size(); h > 0 {
			t.screenHeight = h
		}
		t.repaintOnResize(screen)
		t.reconcilePromptPin()
	})

	t.App.SetInputCapture(t.globalInputCapture)

	// PrimitiveBackgroundColor and PrimaryTextColor are assigned at the
	// top of buildUI, before the chrome exists (see there). The remaining
	// globals below touch only attributes no theme field owns.
	tview.Styles.BorderColor = tcell.ColorGray
	tview.Styles.TitleColor = tcell.ColorYellow
	tview.Styles.ContrastBackgroundColor = tcell.ColorDarkCyan
	tview.Styles.MoreContrastBackgroundColor = tcell.ColorDarkCyan
	tview.Styles.ContrastSecondaryTextColor = tcell.ColorWhite
}
