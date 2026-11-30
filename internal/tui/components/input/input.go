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
		if th != nil {
			textColor = th.SurroundFgColor()
		}
		area.SetBorder(true).
			SetBorderColor(borderColor)
		area.SetPlaceholderStyle(tcell.StyleDefault.Foreground(tcell.ColorGray))
		area.SetTextStyle(tcell.StyleDefault.Foreground(textColor))
	}

	return &Prompt{TextArea: area}
}
