package tui

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/todo"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
	"github.com/goatherdai/yaah/internal/tui/components/command"
	"github.com/goatherdai/yaah/internal/tui/components/input"
	"github.com/goatherdai/yaah/internal/tui/components/mcpinfo"
	"github.com/goatherdai/yaah/internal/tui/components/subagent"
	"github.com/goatherdai/yaah/internal/tui/components/workflow"
	"github.com/goatherdai/yaah/internal/tui/transcript"
	"github.com/goatherdai/yaah/internal/worldinfo"
	"github.com/rivo/tview"
)

// DriverHooks groups everything the driver (cmd/yaah/tui.go) injects
// into the TUI: submit/steer/follow-up/stop seams, the workflow
// launcher, the model/agent/mode pickers' selection sinks, and the
// control-plane channel. They are one struct because they are one
// contract — none of them is state the TUI derives; they all hand a
// user intent to the session driver. Nil callbacks mean the driver did
// not wire that surface; every call site treats that as "unavailable
// in this session", never as a crash.
type DriverHooks struct {
	OnSubmit   func(prompt string)
	OnAbort    func()
	OnCompact  func()
	OnClear    func()
	OnSteer    func(text string)
	OnFollowUp func(text string)
	OnStop     func()

	// OnWorkflowRun receives a spec file path the user typed at
	// :workflow run; OnWorkflowList is invoked at :workflow list; and
	// OnWorkflowPicker when :workflow run is given no spec, where the
	// driver discovers the specs and opens the selector modal
	// (ShowWorkflowPicker). Bare :workflow prints usage (RequiresArg).
	OnWorkflowRun    func(specPath string)
	OnWorkflowList   func()
	OnWorkflowPicker func()

	OnModelSelect func(model string)
	// OnAgentSelect receives the persona the user picked in the :agent
	// palette. The driver validates it and switches the current
	// session to it (SetPersona).
	OnAgentSelect func(name string)
	// OnModeSelect receives the mode word the user picked in the :mode
	// picker (read-only or full). The driver switches this session's
	// mode axis, effective at the next run.
	OnModeSelect func(word string)
	// OnRolesReload is invoked at :roles (REPL /roles parity): the
	// driver hot-reloads the role registry from the session's search
	// paths and reports the outcome through the control channel.
	OnRolesReload func()

	// OnZoom receives the transcript zoom level after every SUCCESSFUL level
	// change (:zoom, ctrl+g, ctrl+n). The driver owns the config file, so it is
	// the side that persists the level as ui.zoom; the TUI never writes
	// preferences itself. A nil callback means "this session does not persist"
	// (tests, embedders).
	//
	// An error means the level changed in-session but could not be saved: the
	// TUI keeps the level and reports the failure on the status line, because a
	// display preference is never worth failing a session over.
	OnZoom func(level int) error
	// OnLogin and OnLogout receive the OAuth provider name typed at
	// :login / :logout, "" when none was. The driver resolves "": the
	// single configured provider is picked automatically; multiple
	// configured providers without a name are refused with the names
	// listed, since the TUI has no stdin to prompt on. The device-flow
	// status messages flow back through the control channel.
	OnLogin  func(provider string)
	OnLogout func(provider string)

	// ControlCh is the typed control-plane message channel (todos,
	// questions, approvals, usage); the driver creates it and consumes
	// its view side.
	ControlCh <-chan control.Msg
}

// App is the tview-based terminal UI prototype.
//
// Concurrency: fields are grouped into three categories:
//   - Set before Run() — safe to read from any goroutine after setup
//   - QueueUpdateDraw only — MUST only be accessed inside QueueUpdateDraw/QueueUpdate callbacks
//   - Atomic / immutable — safe to access from any goroutine
type App struct {
	App   *tview.Application
	Pages *tview.Pages
	Root  *tview.Flex

	Theme *colors.Theme

	// spillRoot is the tool-result spill directory (see SetSpillRoot): the
	// directory every reported ToolEndEvent.SpillPath must resolve inside
	// before the TUI reads it. Set before Run by the driver and read-only
	// afterwards, so it needs no locking.
	spillRoot string

	// Hooks is the driver contract; see DriverHooks.
	Hooks DriverHooks

	// Transcript: tr owns the conversation log and every derived
	// painting table (window, rows, anchors); pane paints tr's rows
	// into its rect and owns the viewport offset. Both are
	// QueueUpdateDraw-only state, with the documented pre-Run seeding
	// exception (see transcript.Model).
	tr   *transcript.Model
	pane *transcript.Pane

	// scrollDrag is the live thumb-drag anchor while a scrollbar drag
	// is active; nil when none is. UI-goroutine only
	// (scrollbar_input.go).
	scrollDrag *thumbDrag

	Banner     *tview.TextView
	Input      *tview.TextArea
	promptEcho *tview.TextView
	prompt     *input.Prompt

	// bannerLines is the banner TextView's fixed line count (figlet art
	// plus tagline); headerHeight derives the header's grid size from
	// it, padding row included.
	bannerLines int

	// Typeahead: suggestionsView is a strip above the composer that appears
	// while a colon command name is being typed. suggestionIdx highlights the
	// match Tab will accept; Up/Down cycle, Esc dismisses. Touched only from the
	// UI goroutine — the composer's changed handler and the key capture.
	suggestionsView    *tview.TextView
	suggestions        []command.Completion
	suggestionIdx      int
	screenHeight       int // last drawn screen height; zero until first draw
	messagesCol        *tview.Flex
	body               *tview.Flex
	InfoPane           *tview.TextView
	TodoPane           *tview.TextView
	BackgroundJobsPane *tview.TextView
	WorkflowPane       *tview.TextView
	rightPane          *tview.Flex
	Header             *tview.Grid

	McpServers []mcpinfo.Server

	// --- QueueUpdateDraw ONLY fields below ---
	//
	// Exception: the history seed mutates the transcript model
	// directly on the setup goroutine before App.Run starts. No queued
	// callback executes until App.Run drains them, so the seed cannot
	// race with a live event.

	activityLine *activity.Row
	focus        focusState
	// modalDepth counts open layered views so nested overlays release focus in
	// order; it is paired with focus and touched only from the UI goroutine.
	modalDepth int

	// agentUsage and subUsage carry the session-cumulative usage split
	// pushed via control.UsageInfo. agentUsage is the orchestrator's own
	// spend; subUsage is the sub-agent share (foreground + background).
	agentUsage control.Usage
	subUsage   control.Usage

	// Protects pendingTokens during concurrent writes from the
	// forwarder goroutine (HandleEvent) and reads on the main
	// thread (flushPendingTokens).
	tokenMu       sync.Mutex
	pendingTokens strings.Builder

	// ShowApprovalFn overrides the approval modal for testing.
	// If nil (default), the tview-based approval.Show modal is used.
	ShowApprovalFn func(name, args string, onAnswer func(bool))

	bgMu      sync.Mutex
	bgDone    chan struct{}
	uiEventCh chan uiEvent

	coalesceMu           sync.Mutex
	thinkingQueued       bool
	thinkingSeq          uint64
	pendingThinkingLabel string
	// Live reasoning phase state (yaah-ztz5), guarded by coalesceMu. A
	// thinking phase is one run of ThinkingEvent deltas bounded by any other
	// event; the deltas are CHUNKS, not snapshots (see reasoning_live.go), so
	// thinkingText is their concatenation. thinkingPhase stamps the block's
	// id, so a phase's updates land on its own block in place and the next
	// phase opens a new one.
	thinkingOpen  bool
	thinkingPhase uint64
	// thinkingCutoff is the highest phase a :clear discarded: every phase at or
	// below it is dead, and applyReasoningText refuses it. It exists because a
	// seal write can already be ON the UI queue when the clear runs, which no
	// reset of the open phase can reach (reasoning_live.go resetThinkingPhase).
	thinkingCutoff       uint64
	thinkingText         strings.Builder
	contextQueued        bool
	contextSeq           uint64
	pendingContextTokens int
	pendingContextWindow int

	// inFlight is the set of tool calls whose block was drawn and whose
	// end has not arrived (key -> name, in start order). The activity
	// line's Tool overlay is derived from it (syncToolActivity); it is
	// only touched on the UI goroutine.
	inFlight      map[string]string
	inFlightKeys  []string
	contextTokens int
	contextWindow int
	lastProvider  string
	lastModel     string
	lastMode      string
	cwd           string
	todoItems     []todo.Item
	// workflowRun is the live workflow-run progress model for the dedicated
	// Workflow pane; nil until the first progress fact arrives. The pane keeps
	// the finished run's rows until the next run's "started" resets them.
	workflowRun  *workflow.Run
	showBanner   bool
	ephemeralMsg string
	// infoPaneWidth is the text width the info pane was last rendered at, so
	// the after-draw resize seam knows when the rendered status line is wrapped
	// for a width the pane no longer has.
	infoPaneWidth int
	// ephemeralGen guards SetEphemeral: each call invalidates the
	// previous timer so a stale clear cannot stomp a newer message.
	ephemeralGen         atomic.Int64
	subAgentsEnabled     bool
	subAgentsProvider    string
	subAgentsConcurrency int
	subAgentsModel       string
	embeddingEnabled     bool
	embeddingModel       string
	worldStatus          worldinfo.Status
	agentActive          bool
	// activeTurnGen is the generation of the turn the UI goroutine currently
	// considers active: pinned when agentActive becomes true (setAgentActive),
	// and what the stop echo stamps its row with. turnGen is a forwarder-owned
	// value that can already read the NEXT turn's generation while this turn's
	// end-of-turn closure is still queued, so the stop row must not use it
	// (yaah-e4j8).
	activeTurnGen uint64
	// stopArmedAt is the instant the first Esc of a stop arm was
	// pressed (see stop.go); the zero time is disarmed.
	stopArmedAt time.Time
	// stopEchoFlushed reports that the stop echo's flush painted the
	// interrupted partial, so the turn's DoneEvent must not render
	// DoneEvent.Response over it a second time (see stop.go EchoStop).
	// Cleared at DoneEvent with stopArmedAt.
	stopEchoFlushed     atomic.Bool
	subAgents           []*subagent.Block
	subAgentsBusy       atomic.Bool
	workflowBusy        atomic.Bool
	activityBusy        atomic.Bool
	tokensRx            atomic.Int64
	charsWritten        atomic.Int64
	uiEventDrops        atomic.Int64
	uiEventFallbacks    atomic.Int64
	uiEventFallbackSat  atomic.Int64
	lastRefreshUnixNano atomic.Int64
	// renderMinDelay is the adaptive throttle (see requestRefresh),
	// written by refreshMessages on the UI goroutine.
	renderMinDelay atomic.Int64

	// slowLog persists slow-render diagnostics; stderr is silenced while
	// the TUI is on the alt screen (see slowlog.go). slowThreshold is the
	// refresh duration above which a SLOW line is recorded.
	slowLog       slowLogger
	slowThreshold time.Duration

	isStreaming   atomic.Bool
	needsRefresh  atomic.Bool
	refreshQueued atomic.Bool

	fallbackSem     chan struct{}
	fallbackWaiters chan struct{}

	// toolOrphanMu guards toolOrphans, the in-process tally of tool-block
	// orphan kinds (see recordToolOrphan): the OTel counter is the durable
	// record, the tally is what a test or a crash report can read.
	toolOrphanMu sync.Mutex
	toolOrphans  map[string]int

	// turnGen is the current turn's generation (see toolLedger). It is read
	// when a tool event is handled — on the broker's forwarder goroutine, in
	// event order — and bumped when a DoneEvent is handled, so a turn's
	// records are stamped before the next turn's events can be. Atomic
	// because the reading handlers and the bumping DoneEvent branch can run
	// on different goroutines during a handover.
	turnGen atomic.Uint64
	// ledger records each tool call's fate for its turn: the end that
	// arrived before its block, the update that could never be scheduled,
	// and the start that never will be. It replaces the former
	// unmatched-end stash, lost-end slice and re-add rule (yaah-ol3r).
	ledger *toolLedger

	// delegateMu guards the delegate marker pairing state below. The marker
	// appends run on the UI goroutine, but a start whose update could not
	// be scheduled is settled from the event forwarder (proxy.go), so the
	// maps take the same lock discipline the tool ledger's records do.
	delegateMu sync.Mutex
	// delegateStarted marks dispatch keys whose start marker's fate is
	// settled — appended, or lost with a dropped update. delegateAppended
	// marks the keys whose start marker actually rendered; the turn-end
	// sweep settles appended-but-unended pairs the way sweepTurn seals a
	// still-Running block. Keys retire when their pair completes.
	delegateStarted  map[string]bool
	delegateAppended map[string]bool
	// delegateHeldEnds holds end-marker text for dispatches whose end
	// update ran before the start update (the saturated-queue fallback
	// can apply an end first). delegateEndLost records dispatches whose
	// end update could not be scheduled at all, for the turn-end sweep
	// to settle (sweepDanglingDelegateEnds). Keys retire when their pair
	// completes, so all three maps hold only in-flight or lost dispatches
	// — the marker analogue of the tool ledger's per-turn records.
	delegateHeldEnds map[string]string
	delegateEndLost  map[string]bool

	availableModels []string
	providerNames   map[string]string

	// agentNames/agentDescs back the :agent persona picker; the driver
	// installs them once at startup — the persona set is static per
	// process (role reloads are followed by a restart of the picker
	// data on the next launch).
	agentNames []string
	agentDescs map[string]string

	// Sticky prompt-header state (QueueUpdateDraw ONLY). pinnedPrompt
	// caches what the echo last showed so unchanged pins cost one
	// binary search per draw (see reconcilePromptPin).
	pinnedPrompt string
	// pinnedPending tracks whether the pinned prompt is still a steer/follow-up
	// the loop has not ingested. It is compared alongside pinnedPrompt so a row
	// that SETTLES under an unchanged pin text still repaints its icon.
	pinnedPending bool

	version string

	// initialPrompt is a prompt submitted through OnSubmit once the event
	// loop starts. It is the launcher seam for `yaah tui workflow run
	// <spec>` (workflow-in-session Scope B, piece C): set via
	// SetInitialPrompt before Run, read on the Run goroutine.
	initialPrompt string

	// history is the restored conversation seeded before Run. Consumed by
	// restoreHistory on the setup goroutine, then cleared; see history.go.
	history []HistoryItem
}

// SetInitialPrompt queues a prompt for submission through OnSubmit once the
// event loop starts. It is the launcher seam for `yaah tui workflow run
// <spec>` (workflow-in-session Scope B, piece C): set it before Run, and the
// seeded prompt runs through the exact same path a typed prompt does.
func (t *App) SetInitialPrompt(text string) {
	t.initialPrompt = text
}

func New(version string) *App { return NewWithTheme(version, colors.DetectTheme()) }

// NewWithTheme builds the UI for an explicitly resolved theme. It is the
// construction path for a theme selected in config or loaded from
// ~/.yaah/themes: buildUI captures the theme's colours at construction, so a
// caller cannot mutate App.Theme afterwards to change them — the theme has to
// arrive here. New is the environment-driven wrapper around it.
func NewWithTheme(version string, th colors.Theme) *App { return newApp(version, th) }

// newApp builds the UI for a given theme. NewWithTheme is the production entry
// point; the seam exists because buildUI's theme handoff has properties the
// environment cannot produce (an empty ConversationBg sentinel, say), and a
// test that only mutates App.Theme after construction misses them: buildUI has
// already captured the values.
func newApp(version string, th colors.Theme) *App {
	t := &App{
		App:             tview.NewApplication(),
		Theme:           &th,
		version:         version,
		showBanner:      true,
		fallbackSem:     make(chan struct{}, uiMaxDirectFallbacks),
		fallbackWaiters: make(chan struct{}, uiMaxDirectWaiters),
		ledger:          newToolLedger(),
		slowThreshold:   50 * time.Millisecond,
	}
	t.tr = transcript.NewModel(t.Theme)
	t.pane = transcript.NewPane(t.tr)
	// Scrollbar colors follow the theme; NO_COLOR keeps the terminal's
	// default foreground so the chrome stays visible but unstyled.
	track, thumb := tcell.ColorDefault, tcell.ColorDefault
	if !t.Theme.NoColor {
		track = tcell.GetColor(t.Theme.Dim)
		thumb = tcell.GetColor(t.Theme.Heading)
	}
	t.pane.SetScrollbarColors(track, thumb)
	t.buildUI()
	// The info pane is rendered once here, before any setter runs, so the
	// "yaah" section already names the level the transcript starts at. It is
	// the zoom ladder's only indicator (the activity line paints none), and it
	// reads the level from the model at every render — there is no copied value
	// to keep in sync, which is what the old activity-row SetZoom call here
	// existed to guard.
	t.renderInfoPane()
	return t
}

// AcceptsEventsBetweenRuns reports that HandleEvent is safe to call from the
// background-job goroutine: it marshals every mutation onto the tview event
// queue rather than writing to the terminal directly.
func (t *App) AcceptsEventsBetweenRuns() bool { return true }

// FlushSlowLog waits for queued slow-render diagnostics to land on disk.
// The driver calls it on shutdown, before stderr is restored from the
// alt-screen silencing.
func (t *App) FlushSlowLog() { t.slowLog.flush() }

func (t *App) SetProvider(name string) {
	t.lastProvider = name
	t.renderInfoPane()
}

func (t *App) SetModel(name string) {
	t.lastModel = name
	t.renderInfoPane()
}

// SetMode updates the info pane's session-mode line.
func (t *App) SetMode(mode string) {
	t.lastMode = mode
	t.renderInfoPane()
}

// SetCwd populates the info pane's working-directory row. Must be called
// before Run(); the path is read by renderInfoPane from the UI thread.
func (t *App) SetCwd(path string) {
	t.cwd = path
	t.renderInfoPane()
}

// SetMCPServers populates the info pane's MCP server list. Must be
// called before Run(); McpServers is read by renderInfoPane from the
// UI thread.
func (t *App) SetMCPServers(servers []mcpinfo.Server) {
	t.McpServers = servers
	t.renderInfoPane()
}

// SetWorld populates the info pane's World section. Must be called before
// Run(); the status is read by renderInfoPane from the UI thread.
func (t *App) SetWorld(s worldinfo.Status) {
	t.worldStatus = s
	t.renderInfoPane()
}

func (t *App) SetConfig(subAgentsEnabled bool, subAgentsProvider string, subAgentsConcurrency int, subAgentsModel string, embeddingEnabled bool, embeddingModel string) {
	t.subAgentsEnabled = subAgentsEnabled
	t.subAgentsProvider = subAgentsProvider
	t.subAgentsConcurrency = subAgentsConcurrency
	t.subAgentsModel = subAgentsModel
	t.embeddingEnabled = embeddingEnabled
	t.embeddingModel = embeddingModel
	t.renderInfoPane()
}
