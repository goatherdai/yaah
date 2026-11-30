package input

import (
	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// Prompt is a single-line input row. The TextArea keeps the original
// bordered style with pink border and focus double-border.
type Prompt struct {
	*tview.TextArea
}

// BuildPrompt creates the prompt input. Returns a Prompt whose embedded
// TextArea is the focusable, bordered input field — identical to the
// original Build but with a placeholder that includes the ❯ glyph.
func BuildPrompt(th *colors.Theme) *Prompt {
	area := tview.NewTextArea().
		SetPlaceholder("❯ Type a message… (Enter to send, Ctrl+P commands)").
		SetMaxLength(10000)

	if th != nil && th.NoColor {
		area.SetBorder(true).
			SetBorderColor(tcell.ColorDefault)
		area.SetPlaceholderStyle(tcell.StyleDefault)
		area.SetTextStyle(tcell.StyleDefault)
	} else {
		borderColor := tcell.ColorGray
		if th != nil && th.InputBorder != "" {
			borderColor = tcell.GetColor(th.InputBorder)
		}
		// The typed text is untagged surround chrome, so its foreground is
		// the theme's surround_fg: a light surround made the old hardcoded
		// white invisible. A nil theme keeps the white fallback.
		textColor := tcell.ColorWhite
		// Both styles sit ON the theme's surround background. A
		// StyleDefault background (tcell.ColorDefault) punched the
		// terminal's own background — black on most terminals — straight
		// through the input's content row regardless of the theme.
		bgColor := tcell.ColorDefault
		// Placeholder text is the theme's Dim (faded chrome — the field the
		// theme designates for placeholder text). The old hardcoded
		// ColorGray is ANSI 8 (bright black), which many palettes render
		// black. A nil theme keeps the gray fallback.
		placeholderColor := tcell.ColorGray
		if th != nil {
			textColor = th.SurroundFgColor()
			bgColor = th.SurroundColor()
			if th.Dim != "" {
				placeholderColor = tcell.GetColor(th.Dim)
			}
		}
		area.SetBorder(true).
			SetBorderColor(borderColor)
		area.SetPlaceholderStyle(tcell.StyleDefault.Foreground(placeholderColor).Background(bgColor))
		area.SetTextStyle(tcell.StyleDefault.Foreground(textColor).Background(bgColor))
	}

	return &Prompt{TextArea: area}
}
