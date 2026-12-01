package tui

import (
	"fmt"
	"sync"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/components/agentpicker"
	"github.com/goatherdai/yaah/internal/tui/components/approval"
	"github.com/goatherdai/yaah/internal/tui/components/command"
	"github.com/goatherdai/yaah/internal/tui/components/errdialog"
	"github.com/goatherdai/yaah/internal/tui/components/help"
	"github.com/goatherdai/yaah/internal/tui/components/mcpinfo"
	"github.com/goatherdai/yaah/internal/tui/components/modelpicker"
	"github.com/goatherdai/yaah/internal/tui/components/question"
	"github.com/goatherdai/yaah/internal/tui/components/workflowpicker"
)

// Modals — modal dialog wrappers.

// beginModal/endModal bracket every layered view. Global key handling reads
// App.focus to decide whether Escape means "dismiss this layer" or "stop the
// running turn", so each overlay must claim focusNormal while it is up — not
// just the ones that happened to set it before.
func (t *App) beginModal() {
	t.hideSuggestions()
	t.modalDepth++
	t.focus = focusModal
}

// endModal releases one layer. Layers nest — an error dialog can open over the
// model picker — so focus returns to normal only when the last one closes;
// otherwise closing an inner view would hand the keys to the composer behind a
// still-visible overlay.
func (t *App) endModal() {
	if t.modalDepth > 0 {
		t.modalDepth--
	}
	if t.modalDepth > 0 {
		return
	}
	t.focus = focusNormal
	t.App.SetFocus(t.Input)
}

// ShowQuestion displays a question modal and returns answers via channel.
// The returned expire dismisses the modal without answering when the asker
// stops waiting (yaah-i8a8); it is safe to call from any goroutine and is a
// no-op once the user has answered.
func (t *App) ShowQuestion(header, questionText string, opts []struct{ Label, Description string }, multiple bool, onAnswer func(question.Answer)) (expire func()) {
	// Same-type replacement reuses the modal layer: the replaced prompt's
	// answer/expiry never releases a layer, so a second beginModal would
	// leak one and strand focus in focusModal (Robin round 2, yaah-i8a8).
	if !t.Pages.HasPage(question.ModalPageName) {
		t.beginModal()
	}
	componentExpire := question.Show(t.App, t.Pages, header, questionText, opts, multiple, func(a question.Answer) {
		t.endModal()
		if onAnswer != nil {
			onAnswer(a)
		}
	}, t.Theme.SurroundFgColor())
	return t.promptExpire(componentExpire, "question expired — no answer is being waited for")
}

// ShowApproval displays an approval modal and returns via callback. The
// returned expire dismisses the modal when the asker stops waiting
// (yaah-i8a8); the late denial it may deliver is never read.
func (t *App) ShowApproval(name, args string, onAnswer func(bool)) (expire func()) {
	return t.showApprovalNotice(name, args, onAnswer,
		"approval expired — the call was denied by timeout", false)
}

// ShowContinue displays the continue-after-max-iterations prompt, which is
// the same yes/no modal an approval uses. The returned expire dismisses the
// modal when the asker stops waiting (yaah-3p8y); the expiry default is stop,
// and the notice says so, so a reader can tell "the run stopped because
// nobody answered" from "the user chose to stop".
func (t *App) ShowContinue(maxIter int, onAnswer func(bool)) (expire func()) {
	return t.showApprovalNotice("Max iterations",
		fmt.Sprintf("The agent reached the iteration limit (%d). Continue?", maxIter),
		onAnswer, "continue prompt expired — no answer, the run stopped", true)
}

// showApprovalNotice is the one implementation of the yes/no prompt modal:
// approvals and the max-iterations continue prompt share layering, activity
// ownership, and the expiry mark, and differ in wording and in what an expiry
// means. The built-in modal renders continue-specific wording via isContinue
// (yaah-ob9p); a custom ShowApprovalFn is a test-only seam that receives the
// continue prompt as a generic approval (name="Max iterations", args=message)
// and does not distinguish it, so the wording split applies to the built-in
// surface only.
func (t *App) showApprovalNotice(name, args string, onAnswer func(bool), expiredNotice string, isContinue bool) (expire func()) {
	done := func(ok bool) {
		t.endModal()
		if onAnswer != nil {
			onAnswer(ok)
		}
	}
	if t.ShowApprovalFn != nil {
		// A custom approval UI owns its page and layering contract: each
		// call takes one modal layer, released exactly once through its
		// done callback — the one-shot below plus the expiry watcher
		// guarantee it fires even if the embedder never answers. There is
		// no shared page to reuse, so a replacement stacks a layer until
		// the older callback fires (Robin round 3, yaah-i8a8).
		t.beginModal()
		var once sync.Once
		var byExpiry bool
		// Activity restoration is owned by the production onAnswer callback
		// (handleControlMsg restores before delivering the decision); settle
		// covers the nil-callback embedded case, so restoration happens
		// exactly once no matter who wins the one-shot (Robin round 6).
		settle := func(ok bool) {
			done(ok)
			if onAnswer == nil {
				t.restoreActivity()
			}
		}
		oneShot := func(ok bool) { once.Do(func() { settle(ok) }) }
		t.ShowApprovalFn(name, args, oneShot)
		return func() {
			t.queueUpdateCritical(func() {
				// Cleanup only when expiry wins the one-shot: a real
				// decision (even a denial) must not be relabeled expired.
				once.Do(func() { byExpiry = true; settle(false) })
				if byExpiry {
					t.SetEphemeral(expiredNotice)
				}
			})
		}
	}
	// Same-type layer reuse, as ShowQuestion (Robin round 2, yaah-i8a8).
	if !t.Pages.HasPage(approval.ModalPageName) {
		t.beginModal()
	}
	// The continue prompt shares the approval modal's layer/expiry logic but
	// renders continue-specific wording (yaah-ob9p); args carries its message.
	var componentExpire func() bool
	if isContinue {
		componentExpire = approval.ShowContinue(t.App, t.Pages, args, done,
			t.Theme.SurroundColor(), t.accentColor())
	} else {
		componentExpire = approval.Show(t.App, t.Pages, name, args, done,
			t.Theme.SurroundColor(), t.Theme.SurroundFgColor(), t.accentColor())
	}
	return t.promptExpire(componentExpire, expiredNotice)
}

// promptExpire wraps a component's expire into a goroutine-safe dismissal:
// it runs on the UI queue, releases the modal layer and the activity overlay
// only if the dialog was actually still open, and says so ephemerally. A
// dialog the user already answered is untouched (yaah-i8a8).
func (t *App) promptExpire(componentExpire func() bool, notice string) func() {
	return func() {
		// Critical: a dropped dismissal would leave the modal on screen
		// looking answerable after the asker gave up — the exact defect
		// yaah-i8a8 eliminates (Robin round 2).
		t.queueUpdateCritical(func() {
			if componentExpire() {
				t.endModal()
				t.restoreActivity()
				t.SetEphemeral(notice)
			}
		})
	}
}

// accentColor is the yellow-role accent the modals use for their headers: the
// tasks-pane border, which is #ffff00 on the dark theme and a tuned yellow on a
// light one. NO_COLOR resolves it to the terminal default, which the modals
// render untagged rather than pinning a colour over the terminal's own.
func (t *App) accentColor() tcell.Color {
	if t.Theme.NoColor {
		return tcell.ColorDefault
	}
	return tcell.GetColor(t.Theme.TasksPaneBorder)
}

// ShowModelPicker displays a model picker modal.
func (t *App) ShowModelPicker(models []string, providerNames map[string]string, onSelect func(string)) {
	t.beginModal()
	// Esc and selection both route through dismiss, which calls endModal — an
	// Escape that only removed the page would leave focusModal stuck and Esc
	// permanently unable to stop the turn.
	modelpicker.Show(t.App, t.Pages, models, providerNames, onSelect, func(string) {
		t.endModal()
	}, t.Input, t.Theme.SurroundColor(), t.Theme.SurroundFgColor())
}

// SetAgentPicker installs the persona list the :agent palette entry
// offers: names in display order with their one-line descriptions.
func (t *App) SetAgentPicker(names []string, descriptions map[string]string) {
	t.agentNames = names
	t.agentDescs = descriptions
}

// ShowAgentPicker displays the persona picker modal (yaah-21uk.10).
func (t *App) ShowAgentPicker(names []string, descriptions map[string]string, onSelect func(string)) {
	t.beginModal()
	agentpicker.Show(t.App, t.Pages, names, descriptions, onSelect, t.endModal, t.Theme.SurroundFgColor())
}

// ShowWorkflowPicker displays the workflow selector modal (default-location
// feature): the discovered specs as a filterable list. Selecting one routes
// the bare name to onSelect, which the driver forwards to :workflow run.
func (t *App) ShowWorkflowPicker(entries []workflowpicker.Entry, onSelect func(string)) {
	t.beginModal()
	workflowpicker.Show(t.App, t.Pages, entries, onSelect, t.endModal, t.Input, t.Theme.SurroundColor(), t.Theme.SurroundFgColor())
}

// ShowHelp displays the help overlay.
func (t *App) ShowHelp() {
	var bindings []help.Binding
	for _, b := range DefaultBindings() {
		bindings = append(bindings, help.Binding{Label: b.Label, HelpText: b.HelpText})
	}
	t.beginModal()
	help.Show(t.App, t.Pages, bindings, command.DefaultEntries(), t.Theme.SurroundFgColor(), t.endModal)
}

// ShowMCPInfo displays the MCP server status overlay (:mcp). The data is
// TUI-local (SetMCPServers), so this needs no driver seam.
func (t *App) ShowMCPInfo() {
	t.beginModal()
	mcpinfo.Show(t.App, t.Pages, t.McpServers, t.Theme, t.endModal)
}

// showErrorDialog displays an error dialog using tvxwidgets.MessageDialog.
// The conversation log line (if any) should be appended separately — the
// dialog is the user-visible notification, the log line is the durable
// record.
func (t *App) showErrorDialog(title, msg string) {
	t.beginModal()
	errdialog.Show(t.App, t.Pages, title, msg, t.endModal)
}
