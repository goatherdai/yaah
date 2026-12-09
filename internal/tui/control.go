package tui

import (
	"fmt"
	"strings"

	"github.com/rivo/tview"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/todo"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
	"github.com/goatherdai/yaah/internal/tui/components/backgroundjobs"
	"github.com/goatherdai/yaah/internal/tui/components/infopane"
	"github.com/goatherdai/yaah/internal/tui/components/question"
	subagent "github.com/goatherdai/yaah/internal/tui/components/subagent"
	todoview "github.com/goatherdai/yaah/internal/tui/components/todo"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
	"github.com/goatherdai/yaah/internal/tui/components/workflow"
	"github.com/goatherdai/yaah/internal/tui/transcript"
)

// watchPromptDone dismisses a prompt's modal when the asker stops waiting
// (answer landed, decision timeout, cancelled run, surface gone). The wait
// is also bound to the App's background lifetime so a pending prompt's
// goroutine cannot outlive the app (Robin, yaah-i8a8). A nil Done keeps the
// pre-yaah-i8a8 behavior for producers that do not set one.
func (t *App) watchPromptDone(done <-chan struct{}, expire func()) {
	if done == nil || expire == nil {
		return
	}
	// bgDone is written under bgMu by the Run/Stop goroutine; read it the
	// same way (Robin round 2, yaah-i8a8).
	t.bgMu.Lock()
	stop := t.bgDone
	t.bgMu.Unlock()
	go func() {
		if stop == nil {
			// Embedded use before Run initialized bgDone: no app lifetime
			// to bind to. Wait on Done alone — selecting on a nil channel
			// would park this goroutine forever (Robin round 5, yaah-i8a8).
			<-done
			expire()
			return
		}
		select {
		case <-done:
			expire()
		case <-stop:
			// App shutdown: the prompt dies with the app.
		}
	}()
}

func (t *App) handleControlMsg(msg control.Msg) {
	switch m := msg.(type) {
	case *control.Question:
		opts := make([]struct {
			Label       string
			Description string
		}, len(m.Options))
		for i, o := range m.Options {
			opts[i].Label = o.Label
			opts[i].Description = o.Description
		}
		t.setActivity(activity.Asking, "")
		expire := t.ShowQuestion(m.Header, m.Question, opts, m.Multiple,
			func(answer question.Answer) {
				t.restoreActivity()
				m.AnswerCh <- strings.Join(answer.Selected, ", ")
			})
		t.watchPromptDone(m.Done, expire)

	case *control.Approval:
		t.setActivity(activity.Approving, "")
		expire := t.ShowApproval(m.Name, m.Args, func(approved bool) {
			t.restoreActivity()
			m.ApproveCh <- approved
		})
		t.watchPromptDone(m.Done, expire)

	case *control.Continue:
		t.setActivity(activity.Approving, "")
		expire := t.ShowContinue(m.MaxIter, func(approved bool) {
			t.restoreActivity()
			m.AnswerCh <- approved
		})
		// The asker can stop waiting too — decision timeout, cancelled run —
		// and the prompt must not linger looking answerable then (yaah-3p8y).
		t.watchPromptDone(m.Done, expire)

	case *control.ModelList:
		t.availableModels = m.Models
		t.providerNames = m.ProviderNames

	case *control.Todos:
		t.todoItems = m.Items
		t.renderTodoPane()

	case *control.ContextInfo:
		ct := m.Tokens
		if m.LastPromptTokensInclusive > 0 {
			ct = m.LastPromptTokensInclusive
		} else if m.LastPromptTokens > 0 {
			ct = m.LastPromptTokens
		}
		t.contextTokens = ct
		t.contextWindow = m.Window
		t.renderInfoPane()

	case *control.UsageInfo:
		t.agentUsage = m.Agent
		t.subUsage = m.Sub
		t.renderInfoPane()

	case *control.Fallback:
		t.lastProvider = m.Provider
		t.lastModel = m.Model
		t.renderInfoPane()

	case *control.Status:
		t.SetEphemeral(m.Text)

	case *control.CompactionActivity:
		// Manual :compact busy state: the same Compacting label the
		// automatic path's CompactionStartedEvent drives. ForceCompact's
		// View-less loop emits no surface events, so the command announces
		// itself here (yaah-uite). The compaction row itself is added by
		// CompactionSummary below (yaah-auc6).
		if m.Active {
			t.setActivity(activity.Compacting, "")
		} else if t.activityLine.State() == activity.Compacting {
			// Guard the restore: if the start was dropped, or another
			// overlay replaced the gauge meanwhile, this finish must not
			// pop an unrelated overlay (Robin, yaah-uite).
			t.restoreActivity()
		}

	case *control.CompactionSummary:
		// Durable conversation entry, like a tool event (yaah-auc6):
		// render a sealed toolblock row with the compact icon and theme,
		// then the compacted context as normal markdown output. Render-only
		// — the summary is never persisted as a chat message.
		t.flushPendingTokens()
		tb := toolblock.New("compact", "compact", "", t.Theme)
		// m.Header is the one owner of the compacted wording (yaah-2q0c):
		// re-spelling it here made this the third copy of the ladder.
		tb.SealState(toolblock.Done, m.Header(), "", 0)
		t.tr.Append(transcript.ToolItem(tb))
		if m.Summary != "" {
			t.tr.Append(transcript.MarkdownItem(m.Summary))
		}
		t.markDirty()

	case *control.WorkflowRunReport:
		// A durable conversation entry, like CompactionSummary: the run's
		// report is worth reading in place. Render-only — the report lives
		// in the run record, so it is never persisted as a chat message.
		t.flushPendingTokens()
		theme := t.Theme.Dim
		if !m.OK {
			theme = t.Theme.Error
		}
		status := "ok"
		if !m.OK {
			status = "failed"
		}
		t.tr.Append(transcript.TextItem(fmt.Sprintf("[%s]workflow %s: %s[-]", theme, tview.Escape(m.Path), status)))
		if m.Report != "" {
			// The markdown renderer emits its own color tags; wrapping
			// this item in tview tags would render them literally.
			t.tr.Append(transcript.MarkdownItem(m.Report))
		}
		t.markDirty()

	case *control.WorkflowProgress:
		// Live per-node progress renders in the dedicated Workflow pane, not
		// the transcript: the conversation keeps only the single workflow_run
		// tool block (yaah-aez5). The tool block's own end seal is the "the
		// call completed" signal; the per-node verdicts and their reasons live
		// here, where a reader can watch a run advance without the transcript
		// accumulating one dim line per transition.
		if t.workflowRun == nil {
			t.workflowRun = workflow.New()
		}
		t.workflowRun.Apply(m.NodePath, m.State, m.Attempt, m.Reason, m.RunStatus)
		t.syncWorkflowBusy()
		t.renderWorkflowPane()

	case *control.WorkflowList:
		// Durable dim entries, one per discovered spec (default-location
		// feature). Render-only, like WorkflowRunReport.
		t.flushPendingTokens()
		var b strings.Builder
		if len(m.Specs) == 0 {
			fmt.Fprintf(&b, "[%s]no workflow specs found[-]", t.Theme.Dim)
		} else {
			for i, s := range m.Specs {
				if i > 0 {
					b.WriteByte('\n')
				}
				fmt.Fprintf(&b, "[%s]%s  %s[-]", t.Theme.Dim, tview.Escape(s.Name), tview.Escape(s.Path))
			}
		}
		t.tr.Append(transcript.TextItem(b.String()))
		t.markDirty()

	case *control.Error:
		errText := ""
		if m.Err != nil {
			errText = m.Err.Error()
		}
		t.flushPendingTokens()
		t.setActivity(activity.Idle, "")
		t.tr.Append(transcript.TextItem(fmt.Sprintf("[%s]error: %s[-]", t.Theme.Error, errText)))
		t.markDirty()
		t.showErrorDialog("Error", errText)
	}
}

// setPaneText replaces a side pane's content while keeping the vertical
// scroll position the reader was on. The horizontal offset is reset to
// zero so a pane cannot stay scrolled sideways across a refresh; the row
// is clamped by TextView.Draw when the new content is shorter.
func setPaneText(tv *tview.TextView, text string) {
	row, _ := tv.GetScrollOffset()
	tv.SetText(text)
	tv.ScrollTo(row, 0)
}

// renderInfoPane rebuilds the info pane from live state.
func (t *App) renderInfoPane() {
	// The width the status line is wrapped to: the pane's own text width, or 0
	// before the first layout (tview sizes children inside Draw). Recorded so
	// the resize seam can tell when the rendered wrapping is stale.
	t.infoPaneWidth = infoPaneTextWidth(t.InfoPane)

	agentPrompt := t.agentUsage.PromptTokens
	agentCompletion := t.agentUsage.CompletionTokens

	subPrompt := t.subUsage.PromptTokens
	subCompletion := t.subUsage.CompletionTokens

	setPaneText(t.InfoPane, infopane.Format(infopane.State{
		Provider:      t.lastProvider,
		Model:         t.lastModel,
		SessionMode:   t.lastMode,
		Version:       t.version,
		Cwd:           t.cwd,
		ContextTokens: t.contextTokens,
		ContextWindow: t.contextWindow,
		McpServers:    t.McpServers,
		EphemeralMsg:  t.ephemeralMsg,
		Width:         t.infoPaneWidth,
		SubAgents: infopane.SubAgentInfo{
			Enabled:     t.subAgentsEnabled,
			Provider:    t.subAgentsProvider,
			Concurrency: t.subAgentsConcurrency,
			Model:       t.subAgentsModel,
		},
		Embedding: infopane.EmbeddingInfo{
			Enabled: t.embeddingEnabled,
			Model:   t.embeddingModel,
		},
		World:                 t.worldStatus,
		AgentActive:           t.agentActive,
		AgentPromptTokens:     agentPrompt,
		AgentCompletionTokens: agentCompletion,
		AgentTotalTokens:      t.agentUsage.TotalTokens,
		AgentCachedTokens:     t.agentUsage.CachedTokens,
		SubPromptTokens:       subPrompt,
		SubCompletionTokens:   subCompletion,
		SubTotalTokens:        t.subUsage.TotalTokens,
		SubCachedTokens:       t.subUsage.CachedTokens,
		// Read live from the model, the render truth: the pane is the zoom
		// ladder's only indicator, and a copied level would be a second
		// source of truth for what the transcript is painting.
		Zoom: t.tr.Level(),
	}, t.Theme))
}

// renderTodoPane rebuilds the dedicated task pane from live todo items.
// The pane is hidden when the list is empty and when every item is
// terminal — an all-done list has no work to show and must not stay open
// as dead state (yaah-dax8) — and is sized proportionally to the item
// count when active.
func (t *App) renderTodoPane() {
	text := todoview.FormatList(t.todoItems)
	setPaneText(t.TodoPane, text)
	if len(t.todoItems) == 0 || allTodosTerminal(t.todoItems) {
		t.rightPane.ResizeItem(t.TodoPane, 0, 0)
	} else {
		t.rightPane.ResizeItem(t.TodoPane, len(t.todoItems)+2, 0)
	}
}

// allTodosTerminal reports whether every item is completed or cancelled.
func allTodosTerminal(items []todo.Item) bool {
	return todo.AllTerminal(items)
}

// renderWorkflowPane rebuilds the dedicated Workflow pane from the live run
// model. The pane is hidden (0 rows) until a run starts, then sized to its
// content (header + one row per node + border), capped so a large run cannot
// crowd out the Tasks pane.
func (t *App) renderWorkflowPane() {
	if t.workflowRun == nil {
		setPaneText(t.WorkflowPane, "")
		t.rightPane.ResizeItem(t.WorkflowPane, 0, 0)
		return
	}
	text := t.workflowRun.Format(t.Theme)
	setPaneText(t.WorkflowPane, text)
	t.rightPane.ResizeItem(t.WorkflowPane, t.workflowPaneRows(), 0)
}

// workflowPaneRows is the Workflow pane's fixed height: its content lines plus
// the top and bottom border, capped at 12 rows, and 0 when there is nothing to
// show.
func (t *App) workflowPaneRows() int {
	if t.workflowRun == nil {
		return 0
	}
	lines := t.workflowRun.LineCount()
	if lines == 0 {
		return 0
	}
	rows := lines + 2
	if rows > 12 {
		rows = 12
	}
	return rows
}

// collectSubagentBlocks returns the sub-agents shown in the dedicated pane.
func (t *App) collectSubagentBlocks() []*subagent.Block {
	return t.subAgents
}

func (t *App) renderBackgroundJobsPane() {
	subagentBlocks := t.collectSubagentBlocks()
	text := backgroundjobs.Format(subagentBlocks, t.Theme)
	setPaneText(t.BackgroundJobsPane, text)
	if text == "" {
		t.rightPane.ResizeItem(t.BackgroundJobsPane, 0, 0)
	} else {
		height := 0
		for _, b := range subagentBlocks {
			if b.S() == subagent.Active {
				height++
			}
		}
		rows := height*2 + 2 // header + 2 rows per agent (title + model/timer) + border
		// A review_panel fan-out can have six live passes; show them all
		// instead of clipping at three the way the old two-row task line did.
		if rows > 14 {
			rows = 14
		}
		t.rightPane.ResizeItem(t.BackgroundJobsPane, rows, 0)
	}
}
