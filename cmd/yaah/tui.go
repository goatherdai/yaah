package yaah

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/cwdpath"
	"github.com/goatherdai/yaah/internal/tui"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/mcpinfo"
	"github.com/goatherdai/yaah/internal/tui/components/workflowpicker"
	"github.com/goatherdai/yaah/internal/tui/transcript"
	"github.com/goatherdai/yaah/internal/workflow/discover"
	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/spf13/cobra"
)

// Removed with the bubbletea TUI: the TUI session is no longer exposed as
// an MCP server. The flags remain (hidden) as deprecation stubs so scripts
// get a migration hint instead of "unknown flag".
var (
	tuiMCPDeprecated     bool
	tuiMCPHTTPDeprecated string
)

func init() {
	rootCmd.AddCommand(tuiCmd)
	tuiCmd.Flags().BoolVar(&tuiMCPDeprecated, "mcp", false, "removed: use `yaah serve` for MCP over stdio")
	tuiCmd.Flags().StringVar(&tuiMCPHTTPDeprecated, "mcp-http", "", "removed: use `yaah serve --http <addr>`")
	_ = tuiCmd.Flags().MarkHidden("mcp")
	_ = tuiCmd.Flags().MarkHidden("mcp-http")

	tuiCmd.AddCommand(tuiWorkflowCmd)
	tuiWorkflowCmd.AddCommand(tuiWorkflowRunCmd)
}

var tuiCmd = &cobra.Command{
	Use:   "tui",
	Short: "Launch the terminal UI",
	Long:  `Launch the interactive terminal UI with rich chat display, streaming, and tool call visualization.`,
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := refuseDeprecatedTUIFlags(); err != nil {
			return err
		}
		return runTUI("")
	},
}

// tuiWorkflowCmd groups the TUI workflow launchers (workflow-in-session Scope
// B, piece C). The run subcommand is the CLI form of Scope A's :workflow run:
// it seeds a session that invokes the workflow_run tool as its first action
// instead of the fire-and-forget command path.
var tuiWorkflowCmd = &cobra.Command{
	Use:   "workflow",
	Short: "Workflow operations for a TUI session",
}

var tuiWorkflowRunCmd = &cobra.Command{
	Use:   "run <spec>",
	Short: "Launch a TUI session seeded to run a workflow",
	Long: `Launch the interactive terminal UI with the session seeded to run the
workflow at <spec> as its first action, through the workflow_run tool.

This is the in-session form of "yaah workflow run": the workflow executes
inside the orchestrator session, so its per-node progress streams into the TUI
and its report lands in the conversation.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := refuseDeprecatedTUIFlags(); err != nil {
			return err
		}
		return runTUI(args[0])
	},
}

// refuseDeprecatedTUIFlags refuses the removed --mcp/--mcp-http flags on any
// TUI entry point. The refusal lives here so the plain tui command and its
// subcommands share one answer.
func refuseDeprecatedTUIFlags() error {
	if tuiMCPDeprecated {
		return fmt.Errorf("tui --mcp was removed; use `yaah serve` for MCP over stdio")
	}
	if tuiMCPHTTPDeprecated != "" {
		return fmt.Errorf("tui --mcp-http was removed; use `yaah serve --http %s`", tuiMCPHTTPDeprecated)
	}
	return nil
}

// submitUI is the slice of the TUI the submit and stop paths need. Narrow,
// so a test can drive them without building a live tview app.
type submitUI interface {
	AddPrompt(string)
	ShowThinking()
	HideThinking()
}

// promptSession is the slice of the session the submit and stop paths need.
type promptSession interface {
	RunPrompt(ctx context.Context, prompt string) (string, bool, error)
	HaltCurrentRun()
}

// submitStopHooks wires the TUI's submit and stop paths as a pair, because
// they share one piece of state: the cancel of the context the last submit
// handed the session.
//
// A stop has two things to reach. A prompt still queued behind the running
// turn: RunPrompt waits on the run gate, so a queued prompt has no run to
// cancel yet. Its context is cancelled first, so it aborts as soon as it
// gets the gate — even if that is the instant the running turn releases
// it. And the run in flight, through the session's HaltCurrentRun: it is
// registered for every run — including wake-started turns, which never
// pass through a submit — and cleared when the run returns, so a stop lands
// on the run actually in flight and is a no-op when none is. Before this
// the queued prompt's cancel was the only one, which is why a stop could
// not reach a wake-started turn (yaah-l2z1).
func submitStopHooks(app submitUI, sess promptSession) (onSubmit func(string), onStop func()) {
	var cancelSubmit context.CancelCauseFunc
	onSubmit = func(input string) {
		ctx, cancel := context.WithCancelCause(context.Background())
		cancelSubmit = cancel
		app.AddPrompt(input)
		app.ShowThinking()
		go sess.RunPrompt(ctx, input)
	}
	onStop = func() {
		app.HideThinking()
		if cancelSubmit != nil {
			// The queued prompt's cancel fires before HaltCurrentRun,
			// and the first cancellation wins the cause: it must carry
			// the halt sentinel, or the classified stop degrades to a
			// plain cancel (see agent.ErrRunHalted).
			cancelSubmit(agent.ErrRunHalted)
			cancelSubmit = nil
		}
		sess.HaltCurrentRun()
	}
	return onSubmit, onStop
}

// pendingEchoUI is the slice of the TUI the steer and follow-up paths need.
type pendingEchoUI interface {
	EchoPendingPrompt(string, transcript.PromptClass)
}

// promptQueue is the slice of the session the steer and follow-up paths need:
// each reports whether the message was enqueued.
type promptQueue interface {
	Steer(string) bool
	FollowUp(string) bool
}

// steerFollowUpHooks wires the TUI's steer and follow-up paths. Each echoes the
// input as PENDING input — so what woke the turn is visible where the response
// lands, after the assistant text that was streaming when it was sent — but
// only when the session ACCEPTED it. A full queue drops the message (the
// session reports the drop), and a dropped message must not render as
// permanently pending input that a later drain would falsely settle
// (yaah-1616.7). Gating at this seam is what makes that testable.
func steerFollowUpHooks(app pendingEchoUI, sess promptQueue) (onSteer, onFollowUp func(string)) {
	onSteer = func(text string) {
		if sess.Steer(text) {
			app.EchoPendingPrompt(text, transcript.PromptSteer)
		}
	}
	onFollowUp = func(text string) {
		if sess.FollowUp(text) {
			app.EchoPendingPrompt(text, transcript.PromptFollowUp)
		}
	}
	return onSteer, onFollowUp
}

// resolveTUITheme resolves the TUI theme before the App is built. An explicit
// config `theme:` (a builtin dark/light or a file under ~/.yaah/themes) wins;
// otherwise the environment default applies via colors.DetectTheme. Resolving
// here — and failing fast on a bad selection — mirrors the construction-time
// capture buildUI performs, and keeps theme concerns out of config.Validate so
// a bad theme can never block a non-TUI command.
func resolveTUITheme(cfg *config.Config) (colors.Theme, error) {
	if cfg == nil || cfg.Theme == "" {
		return colors.DetectTheme(), nil
	}
	return colors.FromName(cfg.Theme, filepath.Join(config.HomeDir(), "themes"))
}

// resolveTUIZoom resolves the transcript zoom level the TUI opens at from the
// persisted ui.zoom. An out-of-range value clamps into the ladder instead of
// failing: unlike a theme, which is a hard error because a theme that does not
// load paints something wrong everywhere, a zoom level one rung past the top
// still means "as much detail as there is", and a display preference must never
// block a session. The ladder is 0 output / 1 summary / 2 detail / 3 full
// (yaah-fhot retired the fifth rung), so a ui.zoom of 4 — hand-edited, or left
// by a build that still offered "everything" — opens at full.
//
// The clamp is applied TWICE on purpose, and the duplication is pinned rather
// than trusted: config.Load already folds the value through its own
// ClampUIZoom (internal/config cannot import the TUI's colours), and this is
// the TUI's own bound (colors.ClampLevel). tui_zoom_test.go asserts the two
// agree at every rung, so config's copy cannot drift below the ladder's top and
// silently cost a rung.
//
// A nil config opens at the default rung (1). A non-nil Config that did not
// come through config.Load carries the zero UIConfig, and zoom 0 is the real
// "output" rung, so it reads as level 0 rather than the default 1. Load seeds
// the default, which is why every production caller passes a loaded config.
func resolveTUIZoom(cfg *config.Config) int {
	if cfg == nil {
		return colors.DefaultLevel
	}
	return colors.ClampLevel(cfg.UI.Zoom)
}

// wireZoomPersistence seeds the App with the level the session opens at and
// installs the write-back sink for every later change.
//
// It is one function, not two statements inline in runTUI, because the halves
// are useless apart and neither was reachable from a test that way: a seeded app
// with no sink silently forgets every change, a sink with no seed repaints the
// default on the first change, and hand-copying the two lines into a test (as it
// used to) stayed green with the wiring deleted from production.
//
// The seed is the loaded config's level, clamped by resolveTUIZoom; the sink
// resolves ConfigPath per call, so the TUI holds no path state and the driver
// owns the file. The write is a node splice (config.SetUIZoom): the rest of the
// file's keys and comments survive, and a failed write is reported by the TUI
// without undoing the level.
func wireZoomPersistence(app *tui.App, cfg *config.Config) {
	app.SeedZoomLevel(resolveTUIZoom(cfg))
	app.Hooks.OnZoom = func(level int) error {
		path, err := config.ConfigPath()
		if err != nil {
			return err
		}
		return config.SetUIZoom(path, level)
	}
}

func runTUI(initialSpec string) error {
	// Interactive surface: honor bare --resume before building the
	// session (stderr is hijacked later; this runs on the real terminal).
	if err := maybeResolveResumePicker(os.Stdout, os.Stdin); err != nil {
		return fmt.Errorf("resume: %v", err)
	}
	sess, err := newAgentSession()
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	defer sess.close()
	// A termination signal never reaches the deferred close — the process dies
	// where it stands, leaving the session row open. The funnel closes the
	// session first, then exits. Installed before the TUI takes the terminal:
	// in raw mode Ctrl+C is a key event (tview's quit), so the funnel only
	// fires for the signals that would otherwise bypass the close entirely.
	defer sess.CloseOnInterrupt()()

	controlCh := make(chan control.Msg, 64)
	sess.SetCtrlCh(controlCh)

	// The theme must resolve before the App is built: buildUI captures the
	// colours at construction, so it cannot be applied afterwards.
	th, err := resolveTUITheme(sess.cfg)
	if err != nil {
		// Load and FromName already prefix their errors with the theme source
		// ("theme: read <path>", "theme <path>: <key> ..."), so wrapping again
		// would read "theme: theme /home/...". The error is returned as-is.
		return err
	}
	app := tui.NewWithTheme(version, th)

	// The transcript zoom level is a display preference, not a mode: seed it
	// before the first frame so a session reopens at the detail it was left at,
	// and write every later change back to the same config file. ONE helper owns
	// both halves (wireZoomPersistence), so a caller cannot install the seed
	// without the sink and silently forget every change, and deleting the wiring
	// deletes testable code rather than two untested statements.
	wireZoomPersistence(app, sess.cfg)

	// The top zoom level paints a tool result's FULL output, so the TUI needs
	// the directory those spool files land in: it validates every reported spill
	// path against it before reading (internal/tui/spool.go). Same single source
	// the loop spills into — a different root here would refuse every read, and
	// level 4 would silently paint the truncated bodies.
	app.SetSpillRoot(toolSpillDir())

	// A resumed session carries its transcript in the agent, not in the
	// TUI's live event stream. Seed the conversation pane from
	// DisplayHistory — the agent's history PLUS the pre-rollover rows the
	// compaction archive kept — so a resume lands the user back in the
	// scrollback they had, cards included, instead of at the last rollover.
	// History() stays the model's context (and ACP's replay), which is
	// deliberately narrower: compaction evicted those messages from the
	// prompt (yaah-mxly).
	app.SetHistory(tuiHistoryFromMessages(sess.DisplayHistory()))

	app.SetProvider(sess.ProviderName())
	app.SetModel(sess.ModelName())
	app.SetMode(sess.Mode())
	// The session's resolved cwd, not a fresh os.Getwd: caller-supplied
	// session cwds (ACP) are never applied with os.Chdir, so the process
	// cwd can differ. CanonicalStored spells it the way the session store
	// and `yaah sessions` filters do.
	app.SetCwd(cwdpath.CanonicalStored(sess.cwd))

	infos := sess.MCPInfos()
	mcpServers := make([]mcpinfo.Server, 0, len(infos))
	for _, info := range infos {
		mcpServers = append(mcpServers, mcpinfo.Server{
			Name:      info.Name,
			Connected: info.Connected,
		})
	}
	app.SetMCPServers(mcpServers)

	cfg := sess.cfg
	subModel := cfg.Agent.SubAgent.Model
	if subModel == "" {
		subModel = cfg.Agent.Default.Model
	}
	subProvider := cfg.Agent.SubAgent.Provider
	if subProvider == "" {
		subProvider = sess.ProviderName()
	}
	app.SetConfig(
		cfg.Agent.SubAgent.Provider != "" || cfg.Agent.SubAgent.Model != "",
		subProvider,
		cfg.Agent.SubAgent.MaxConcurrency,
		subModel,
		cfg.EmbeddingSearchLive(),
		cfg.Embedding.Model,
	)
	app.SetWorld(sess.WorldStatus())

	// Warm the shared model catalog in the background so a slow or
	// unreachable provider endpoint never delays TUI launch; the control
	// channel is buffered and the control loop starts inside app.Run().
	catalog := newModelCatalog(cfg, nil)
	go warmModelList(catalog, func(snap modelSnapshot) { sendModelList(controlCh, snap) })

	app.Hooks.OnModelSelect = func(model string) {
		parts := strings.SplitN(model, "/", 2)
		var providerName, modelName string
		if len(parts) == 2 {
			providerName = parts[0]
			modelName = parts[1]
		} else {
			providerName = parts[0]
		}
		// A refused switch (provider not defined or unusable) keeps the
		// session's routing: say so instead of updating the header to
		// a model the next run will not use.
		if !sess.SetModel(providerName, modelName) {
			app.SetEphemeral(fmt.Sprintf("cannot switch to %s/%s: provider not usable — keeping %s/%s",
				providerName, modelName, sess.ProviderName(), sess.ModelName()))
			return
		}
		app.SetProvider(providerName)
		app.SetModel(modelName)
	}
	// Persona palette (yaah-21uk.12): pick validates and SWITCHES the
	// current session — the persona body, budget and tool gate land on
	// the next run. The ephemeral line is the confirmation and the
	// info-pane mode badge re-derives from the persona.
	app.SetAgentPicker(personaNames(), personaDescriptions())
	app.Hooks.OnAgentSelect = func(name string) {
		reply, _ := sess.switchPersona(name)
		app.SetMode(sess.Mode())
		// A routing persona re-points the session's provider/model
		// (parity W1): the header must show the model the next run uses.
		app.SetProvider(sess.ProviderName())
		app.SetModel(sess.ModelName())
		app.SetEphemeral(reply)
	}
	// Mode picker (W6): selection switches the CURRENT session's mode axis
	// (read-only/full), the interactive parity surface for ACP
	// session/set_mode. The word is already validated vocabulary; the reply
	// is the confirmation and the info-pane badge re-derives.
	app.Hooks.OnModeSelect = func(word string) {
		reply, _ := sess.switchMode(word)
		app.SetMode(sess.Mode())
		app.SetEphemeral(reply)
	}
	// :roles (REPL /roles parity): the reload reports through the control
	// channel, which the control loop renders as ephemeral status.
	app.Hooks.OnRolesReload = func() {
		go sess.reloadRoles()
	}
	// :login / :logout (REPL /login,/logout parity). Both run in a
	// goroutine — the device flow waits on the user's browser for up to
	// five minutes — and report through the control channel, including
	// the device-flow progress messages ("visit URL, enter code").
	oauthStatus := func(text string) {
		sendCtrlMsg(controlCh, nil, &control.Status{Text: text}, tuiSendTimeout)
	}
	app.Hooks.OnLogin = func(name string) {
		go func() {
			// The device flow reports its own progress and success (the
			// "visit URL, enter code" line included) through oauthStatus.
			providerName, err := resolveOAuthProvider(sess.cfg, name)
			if err == nil {
				err = loginOAuth(sess.cfg, providerName, oauthStatus)
			}
			if err != nil {
				oauthStatus("login: " + err.Error())
			}
		}()
	}
	app.Hooks.OnLogout = func(name string) {
		go func() {
			providerName, err := resolveOAuthProvider(sess.cfg, name)
			if err == nil {
				err = logoutOAuth(sess.cfg, providerName, oauthStatus)
			}
			if err != nil {
				oauthStatus("logout: " + err.Error())
			}
		}()
	}

	onSubmit, onStop := submitStopHooks(app, sess)
	app.Hooks.OnSubmit = onSubmit
	// OnAbort is OnStop's fallback twin: internal/tui only calls it when
	// OnStop is nil, so the two must never diverge.
	app.Hooks.OnAbort = onStop
	app.Hooks.OnCompact = func() {
		go sess.Compact()
	}
	app.Hooks.OnWorkflowRun = func(specPath string) {
		// A bare name resolves against the search dirs (default-location
		// feature) before the read guard; a path passes through unchanged.
		if resolved, err := resolveWorkflowSpec(specPath, nil); err != nil {
			sendCtrlMsg(controlCh, nil, &control.WorkflowRunReport{
				Path:   specPath,
				OK:     false,
				Report: err.Error(),
			}, tuiSendTimeout)
			return
		} else {
			specPath = resolved
		}
		// Read-only guard before we spend anything.
		st, err := os.Stat(specPath)
		if err != nil {
			sendCtrlMsg(controlCh, nil, &control.WorkflowRunReport{
				Path:   specPath,
				OK:     false,
				Report: fmt.Sprintf("cannot read spec: %v", err),
			}, tuiSendTimeout)
			return
		}
		if st.IsDir() {
			sendCtrlMsg(controlCh, nil, &control.WorkflowRunReport{
				Path:   specPath,
				OK:     false,
				Report: fmt.Sprintf("cannot read spec: %s is a directory, not a file", specPath),
			}, tuiSendTimeout)
			return
		}
		// Single-flight: the runner exchanges its run-specific retained
		// runtime through a process-global pointer, so two overlapping runs
		// would cross wires on proposal-lane work. Refuse rather than race.
		if !workflowRunGate.TryLock() {
			sendCtrlMsg(controlCh, nil, &control.WorkflowRunReport{
				Path:   specPath,
				OK:     false,
				Report: "a workflow run is already in progress",
			}, tuiSendTimeout)
			return
		}
		go func() { // do not block the UI; a run can take minutes
			defer workflowRunGate.Unlock()
			var buf bytes.Buffer
			c := &cobra.Command{Use: "workflow run"}
			c.SetOut(&buf) // capture the CLI's own report text
			c.SetErr(&buf)
			err := runWorkflowRun(c, specPath, workflowRunOptions{
				// Feed each committed node/run transition to the TUI's Workflow
				// pane as a control-plane message: the conversation keeps only
				// the tool block (when the run came from the tool) or the
				// durable report (the :workflow run path), and the live
				// per-node progress shows in the right column (yaah-aez5).
				progress: func(p exec.ProgressEvent) {
					if msg := workflowProgressMsg(p); msg != nil {
						sendCtrlMsg(controlCh, nil, msg, tuiSendTimeout)
					}
				},
			})
			report := buf.String()
			if err != nil && strings.TrimSpace(report) == "" {
				// The run failed before it could write a report; surface the
				// error rather than an empty body under a "failed" header.
				report = err.Error()
			}
			sendCtrlMsg(controlCh, nil, &control.WorkflowRunReport{
				Path:   specPath,
				OK:     err == nil,
				Report: report,
			}, tuiSendTimeout)
		}()
	}
	app.Hooks.OnWorkflowList = func() {
		go func() {
			cwd, err := os.Getwd()
			if err != nil {
				sendCtrlMsg(controlCh, nil, &control.Status{Text: err.Error()}, tuiSendTimeout)
				return
			}
			specs, err := discover.List(cwd)
			if err != nil {
				sendCtrlMsg(controlCh, nil, &control.Status{Text: err.Error()}, tuiSendTimeout)
				return
			}
			entries := make([]control.WorkflowListEntry, 0, len(specs))
			for _, s := range specs {
				entries = append(entries, control.WorkflowListEntry{Name: s.Name, Path: s.Path})
			}
			sendCtrlMsg(controlCh, nil, &control.WorkflowList{Specs: entries}, tuiSendTimeout)
		}()
	}
	app.Hooks.OnWorkflowPicker = func() {
		// Runs on the UI goroutine from HandleCommand; discovery is a local
		// read of two directories, so it is safe to do inline.
		cwd, err := os.Getwd()
		if err != nil {
			app.SetEphemeral(err.Error())
			return
		}
		specs, err := discover.List(cwd)
		if err != nil {
			app.SetEphemeral(err.Error())
			return
		}
		if len(specs) == 0 {
			app.SetEphemeral("no workflow specs found")
			return
		}
		entries := make([]workflowpicker.Entry, 0, len(specs))
		for _, s := range specs {
			entries = append(entries, workflowpicker.Entry{Name: s.Name, Path: s.Path})
		}
		app.ShowWorkflowPicker(entries, func(name string) {
			if app.Hooks.OnWorkflowRun != nil {
				app.Hooks.OnWorkflowRun(name)
			}
		})
	}
	app.Hooks.OnClear = func() {}
	app.Hooks.OnSteer, app.Hooks.OnFollowUp = steerFollowUpHooks(app, sess)
	app.Hooks.OnStop = onStop

	app.Hooks.ControlCh = controlCh
	sess.SetView(app)
	// The TUI accepts harness-initiated turns: a watch that fires while the
	// terminal is idle starts a turn through the session's run gate. The
	// policy lives here, in the driver, so headless surfaces can differ.
	if sess.IdleWakeTurnsEnabled() {
		sess.SetWakeTurnRequester(sess.StartWakeTurn)
	} else {
		app.SetEphemeral("idle wake turns disabled (agents.default.idle_wake_turns: false)")
	}

	// One shared bridge for questions and approvals (internal/control): the
	// TUI's only job is to be the transport.
	installControlBridges(sess, ctrlSurface{ch: controlCh})

	// Resume durable watches only now that the view, control channel and
	// wake policy are installed; a missed wake must render, not run unheard.
	sess.Start()

	// A workflow launcher (yaah tui workflow run <spec>) seeds the session's
	// first prompt instead of running the command fire-and-forget: the run
	// then executes inside the session, so progress streams and the report
	// lands in the conversation.
	if initialSpec != "" {
		app.SetInitialPrompt(workflowSeedPrompt(initialSpec))
	}

	// Suppress stderr while the TUI is on the alt screen. Anything written
	// to stderr (slow-refresh logs, MCP warnings, tool output) would bleed
	// through and corrupt the layout.
	origStderr := os.Stderr
	devNull, devNullErr := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if devNullErr == nil {
		os.Stderr = devNull
		log.SetOutput(devNull)
	}
	defer func() {
		// Land queued slow-render diagnostics before the alt screen is
		// torn down and stderr is restored.
		app.FlushSlowLog()
		os.Stderr = origStderr
		log.SetOutput(origStderr)
		if devNull != nil {
			devNull.Close()
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(origStderr, "TUI panic: %v\n", r)
		}
	}()

	return app.Run()
}

// workflowSeedPrompt is the v1 prompt-seed for `yaah tui workflow run <spec>`:
// it asks the orchestrator to invoke the workflow_run tool on the given spec
// as its first action, then report the result. A later iteration (v2) will
// pre-seed the tool call deterministically rather than asking the model to
// make it, but the outcome is the same composition: the tool, not a mode
// switch, drives the run.
func workflowSeedPrompt(spec string) string {
	return fmt.Sprintf("Run the workflow at %q with the workflow_run tool, then report the result.", spec)
}

// modelListAttempts bounds how many discovery retries the warm loop runs. A
// provider that never answers is not worth a session-long probe: the next
// process start runs discovery again from scratch.
const modelListAttempts = 3

// warmModelList publishes the model catalog and keeps it honest.
//
// The first Load is bounded by the catalog's warm budget, so a provider that
// misses that window is absent from the snapshot. While the snapshot is
// unsettled, re-read it after the catalog's cooldown and deliver it again when it
// changed, so a provider slower than the budget does not stay absent for the life
// of the process.
//
// deliver is called once per snapshot worth showing. A caller pushing to a lane
// that can be replaced (the web's SSE stream) resolves the current lane inside
// deliver, so a retry lands wherever the client is by the time it fires.
func warmModelList(catalog *modelCatalog, deliver func(modelSnapshot)) {
	ctx := context.Background()
	snap := catalog.Load(ctx)
	deliver(snap)
	for attempt := 0; attempt < modelListAttempts && !snap.Settled; attempt++ {
		time.Sleep(catalog.retry)
		next := catalog.Current(ctx)
		if !slices.Equal(next.IDs, snap.IDs) {
			deliver(next)
		}
		// Adopt the result either way: a retry that finished discovery without
		// changing the ids is still terminal, and keeping the old snapshot would
		// sleep through the remaining attempts for nothing. A settled snapshot is
		// authoritative, so it may replace the shown list even when the provider
		// now offers fewer models.
		snap = next
	}
}

func sendModelList(ch chan<- control.Msg, snap modelSnapshot) {
	msg := &control.ModelList{Models: snap.IDs, ProviderNames: snap.ProviderNames}
	sendCtrlMsg(ch, nil, msg, tuiSendTimeout)
}
