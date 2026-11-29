package tui

import (
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/tui/transcript"
	"github.com/rivo/tview"
)

// Prompt echo / prompt input growth limits (text lines, excluding the
// input's border rows).
const (
	promptEchoMaxLines   = 3
	promptMaxContentLine = 3
)

// truncateEcho shortens the echo body until prefix+body+"…" wraps into
// promptEchoMaxLines rows at width w.
func (t *App) truncateEcho(prefix, body string, w int) string {
	runes := []rune(body)
	for i := len(runes) - 1; i > 0; i-- {
		candidate := prefix + string(runes[:i]) + "…"
		if len(tview.WordWrap(candidate, w)) <= promptEchoMaxLines {
			return candidate
		}
	}
	return prefix + "…"
}

// echoWidth returns the wrapping width for the prompt echo: its current
// inner rect when laid out, otherwise the messages column width, else a
// sane default.
func (t *App) echoWidth() int {
	if _, _, w, _ := t.promptEcho.GetRect(); w > 4 {
		return w - 1
	}
	if _, _, w, _ := t.messagesCol.GetRect(); w > 4 {
		return w - 3
	}
	return 78
}

// resizePromptEcho grows/shrinks the echo row to fit its wrapped line
// count, capped at promptEchoMaxLines.
func (t *App) resizePromptEcho(lines int) {
	rows := lines
	if rows < 1 {
		rows = 1
	}
	if rows > promptEchoMaxLines {
		rows = promptEchoMaxLines
	}
	t.body.ResizeItem(t.promptEcho, rows, 0)
}

// hidePromptEcho collapses the pin: with no pinned prompt there is
// nothing to draw, and the conversation meets the header's own padding
// row directly.
func (t *App) hidePromptEcho() {
	t.promptEcho.SetText("")
	t.body.ResizeItem(t.promptEcho, 0, 0)
}

// growPromptInput resizes the prompt row to fit the TextArea's visual
// content — explicit newlines plus soft-wrapped long lines — up to
// promptMaxContentLine content rows; beyond that the TextArea scrolls
// internally. Runs on the main goroutine via SetChangedFunc.
func (t *App) growPromptInput() {
	n := t.promptVisualLines()
	rows := n + 2 // border
	maxRows := promptMaxContentLine + 2
	if rows < 3 {
		rows = 3
	}
	if rows > maxRows {
		rows = maxRows
	}
	t.Root.ResizeItem(t.prompt, rows, 0)
}

// promptVisualLines counts how many rows the TextArea content occupies
// once soft-wrapped to the field's inner width.
func (t *App) promptVisualLines() int {
	_, _, w, _ := t.Input.GetInnerRect()
	if w <= 4 {
		w = 76 // pre-layout fallback; border subtracts 2 from ~80 cols
	}
	total := 0
	for _, ln := range strings.Split(t.Input.GetText(), "\n") {
		total += len(tview.WordWrap(ln, w))
	}
	if total < 1 {
		total = 1
	}
	return total
}

// promptDisplay renders the shared user-prompt display text: the sticky
// header and the in-stream prompt item both use it.
const promptEchoPrefix = "🍖 "

// promptPendingPrefix marks input the agent loop has NOT taken yet: a mid-turn
// steer or a queued follow-up, echoed where it was typed but still queued. It
// settles to promptEchoPrefix once the loop reports the input ingested
// (yaah-1616.7).
const promptPendingPrefix = "👉 "

func promptDisplay(input string) string {
	return promptEchoPrefix + strings.ReplaceAll(input, "\n\n", " ")
}

// promptPendingDisplay is promptDisplay's pending counterpart: same body and
// the same single-row geometry, a different leading icon.
func promptPendingDisplay(input string) string {
	return promptPendingPrefix + strings.ReplaceAll(input, "\n\n", " ")
}

// AddPrompt renders a submitted user prompt into the conversation
// stream. The sticky header pin is derived from scroll position by
// reconcilePromptPin — this deliberately does not pin the prompt: it
// takes over the header only once it crosses the top seam.
func (t *App) AddPrompt(input string) {
	t.tr.Append(transcript.PromptItem(
		t.Theme.Tag(t.Theme.User, tview.Escape(promptDisplay(input))),
		input,
	))
	t.markDirty()
	t.App.SetFocus(t.Input)
}

// EchoPrompt flushes any pending streamed tokens into the conversation
// and then renders the submitted text as a user prompt. Steer and
// follow-up handlers run on the UI goroutine, so flushing here lands the
// in-flight assistant text ahead of the echo instead of letting queued
// flush callbacks render it after the prompt.
func (t *App) EchoPrompt(input string) {
	t.flushPendingTokens()
	t.AddPrompt(input)
}

// AddPendingPrompt renders a steer or queued follow-up into the stream as
// PENDING input: it is echoed when queued, which is before the loop ingests it,
// so it must not look like a delivered prompt. Same geometry as AddPrompt; the
// leading icon differs and the row settles on the ingestion event
// (settlePendingPrompt, yaah-1616.7).
func (t *App) AddPendingPrompt(input string, class transcript.PromptClass) {
	t.tr.Append(transcript.PendingPromptItem(
		t.Theme.Tag(t.Theme.User, tview.Escape(promptPendingDisplay(input))),
		t.Theme.Tag(t.Theme.User, tview.Escape(promptDisplay(input))),
		input,
		class,
	))
	t.markDirty()
	t.App.SetFocus(t.Input)
}

// EchoPendingPrompt is the steer/follow-up counterpart of EchoPrompt: it flushes
// in-flight streamed text first (so the echo lands after the assistant text it
// interrupted) and then appends the PENDING row.
func (t *App) EchoPendingPrompt(input string, class transcript.PromptClass) {
	t.flushPendingTokens()
	t.AddPendingPrompt(input, class)
}

// settlePendingPrompt settles the echoed steer or follow-up rows the loop
// reports it ingested. It runs from the event queue, on the UI goroutine.
func (t *App) settlePendingPrompt(class transcript.PromptClass) {
	if t.tr.SettlePendingPrompts(class) == 0 {
		return
	}
	t.markDirty()
}

// watchFireIcon marks a fired-watch transcript row — the 👀 that was watching
// the condition come true, the fire counterpart to the watch invocation's
// watchface icon.
const watchFireIcon = "👀"

// watchFireItem renders a fired watch as a tool-style one-line transcript row:
// the fire icon, a dim separator, and the hot-pink condition-only summary. It
// is deliberately NOT a user-prompt row — a fire is a completed harness
// notification that arrived on its own, not something the operator typed. The
// same renderer serves the live WakeEvent and a restored transcript, so the
// row is identical after resume.
func (t *App) watchFireItem(summary string) transcript.Item {
	if summary == "" {
		summary = "watch fired"
	}
	th := t.Theme
	line := fmt.Sprintf("  %s%s%s %s· %s%s",
		th.ColorTag(th.WatchFire), watchFireIcon, th.ResetTag(),
		th.DimTag(), th.Tag(th.WatchFire, tview.Escape(summary)), th.ResetTag())
	return transcript.TextItem(line)
}

// addWatchFire appends a fired watch to the conversation stream. It runs from
// the event queue, not the input handler, so it deliberately does not steal
// focus the way AddPrompt does.
func (t *App) addWatchFire(summary string) {
	t.tr.Append(t.watchFireItem(summary))
	t.markDirty()
}

// addAssistantResponse stores raw markdown in the transcript. Markdown
// renders at display width through transcript.RenderMarkdown, which
// produces valid tview tags — no raw brackets survive to confuse the
// row painter.
func (t *App) addAssistantResponse(md string) {
	t.tr.Append(transcript.MarkdownItem(md))
	t.markDirty()
	t.App.SetFocus(t.Input)
}

// appendMessage adds plain tagged text to the transcript and refreshes.
func (t *App) appendMessage(text string) {
	t.tr.Append(transcript.TextItem(text))
	t.markDirty()
	t.App.SetFocus(t.Input)
}
