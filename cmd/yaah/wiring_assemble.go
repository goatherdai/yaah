package yaah

// wiring_assemble.go holds the assemble-stage concern split (yaah-mp04):
// isolated-workspace enforcement, prompt assembly, the D4 session-record
// write, the embedding backfill launch, session construction, and the
// post-construction hook wiring. Each is one concern; assemble() in
// wiring_stages.go sequences them and preserves their ordering contract.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// enforceIsolatedWorkspace hands the registry the sandbox workspace only after
// every tool is registered. SetWorkspace is the enforcement point — a refusal
// fails the session loudly rather than half-isolating it, so nothing below can
// believe a contained run is in effect when it is not. The destroy joins the
// error: a teardown failure means the container may still be running.
func enforceIsolatedWorkspace(ws *workspaceStage, tr *toolRegistryStage) error {
	if ws.sessionSandbox == nil {
		return nil
	}
	if err := tr.reg.SetWorkspace(ws.sessionSandbox.Workspace()); err != nil {
		// Teardown failure joins the returned error — a destroy that
		// failed means the container may still be running. The guard
		// is then stood down: reporting one failure on two channels
		// (and destroying twice through the once-guard) helps no one.
		err = fmt.Errorf("isolated workspace: %w", err)
		destroyCtx, cancelDestroy := context.WithTimeout(context.Background(), engine.WorkspaceSandboxDestroyTimeout)
		defer cancelDestroy()
		if derr := ws.sessionSandbox.Destroy(destroyCtx); derr != nil {
			err = errors.Join(err, fmt.Errorf("workspace sandbox teardown: %w", derr))
		}
		ws.teardownHandled = true
		return err
	}
	return nil
}

// appendToolGuidance appends the model-facing guidance to the base prompt. The
// prompt must never advertise a tool that is not registered, so the tool
// sections come after the last registration — the belt's list is only final
// there. Isolated mode gets the §2.2 delta instead of the per-tool guidance.
func appendToolGuidance(opts SessionOptions, ws *workspaceStage, tr *toolRegistryStage, mcps *mcpSkillsStage, loop *loopInfra, beltRemoved []string) string {
	mainPrompt := loop.transcript.mainPrompt
	if ws.sessionSandbox != nil {
		slices.Sort(tr.omittedTools)
		mainPrompt += "\n\n" + prompts.IsolatedWorkspaceGuidance(tr.omittedTools, mcps.omittedMCP, beltRemoved)
	} else {
		// The guidance must never advertise a tool the belt excluded.
		if tr.reg.Get("delegate") != nil {
			mainPrompt += "\n\n" + prompts.SubAgentToolsGuidance()
		}
		// RetainedModeGuidance names the proposal tool, so it is gated on the
		// same signal as that tool's registration — taskTool.Retained — rather
		// than on the config key alone. A store-open failure or an
		// uncapturable root makes the lane unavailable, and advertising
		// settlement then would promise work the runtime refuses.
		if loop.supervision.taskTool.Retained != nil && tr.reg.Get("proposal") != nil {
			mainPrompt += "\n\n" + prompts.RetainedModeGuidance()
		}
		// The belt notice is a sentence, not a list: the exact set is in
		// the request's schemas.
		if len(beltRemoved) > 0 {
			mainPrompt += "\n\n" + prompts.ToolBeltGuidance(len(beltRemoved))
		}
	}
	// The lazy toolbelt's stub block (yaah-6mi9.5): the recognition
	// surface for the folded families, one line each with full
	// membership. Both branches — an isolated session can mount its
	// workspace-contained families too. Keyed on the loader actually
	// registering, so an explicit agents.default.tools list that omits
	// toolbelt never advertises mounts it cannot make (the belt refused
	// the loader, and the session keeps its configured shape).
	if tr.reg.Get("toolbelt") != nil {
		families := tools.ToolFamilies()
		mf := make([]prompts.MountableFamily, 0, len(families))
		for _, f := range families {
			mf = append(mf, prompts.MountableFamily{
				Name:        f.Name,
				Description: f.Description,
				Tools:       f.Tools,
			})
		}
		mainPrompt += "\n\n" + prompts.MountableToolFamilies(mf)
	}
	if opts.OneShot {
		mainPrompt += "\n\n" + prompts.OneShotGuidance()
	}
	// Unknown allowlist names warn here, at prompt-assembly time, when
	// the belt's know/refuse accounting is final. unknownToolWarnings
	// keeps the configured belt's wording and adds persona names the
	// intersection dropped (yaah-21uk.7).
	for _, line := range unknownToolWarnings(tr) {
		fmt.Fprintln(os.Stderr, line)
	}
	return mainPrompt
}

// recordSessionWorkspace is the D4 write: the workspace substrate and the
// omitted tool names go into the session record, so "the model didn't use
// background_process" and "the model couldn't" stay distinguishable for any
// reader of the transcript. Written only after the SetWorkspace gate has
// passed — a run the gate refused never started, and must not overwrite the
// record of the last one that did. A resume that changed mode overwrites,
// describing the most recent actual run.
func recordSessionWorkspace(lc *sessionConfig, tr *toolRegistryStage, mcps *mcpSkillsStage, sessionID string, beltRemoved []string) {
	if tr.db == nil {
		return
	}
	backend := lc.cfg.Workspace.Backend
	if backend == "" {
		backend = config.BackendLocal
	}
	recorded := append(slices.Clone(tr.omittedTools), mcps.omittedMCP...)
	recorded = append(recorded, beltRemoved...)
	slices.Sort(recorded)
	if werr := tr.db.UpdateSessionWorkspace(sessionID, backend, strings.Join(recorded, ",")); werr != nil {
		slog.Warn("recording workspace metadata failed", "err", werr)
	}
}

// launchEmbeddingBackfill starts backfilling embeddings for memory entries
// and session messages created before the embedding server was configured, and
// heals rows left at a stale width after a model swap. It must run only after
// the last fallible step has passed: the startup ownership guard can no longer
// fire, so the backfill cannot race the guard's db.Close.
func launchEmbeddingBackfill(tr *toolRegistryStage) {
	if tr.db == nil || !tr.embedderAttached {
		return
	}
	// Memory and messages reconcile in separate goroutines, each with its own
	// window: a large message sweep must not be starved by the memory sweep (or
	// vice versa) under one shared 30s context.
	backfill := func(label string, run func(context.Context) (int, error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if n, err := run(ctx); err != nil {
				slog.Warn("embedding backfill failed", "kind", label, "err", err)
			} else if n > 0 {
				fmt.Fprintf(os.Stderr, "embedded %d existing %s\n", n, label)
			}
		}()
	}
	backfill("memory", tr.db.ReconcileEmbeddings)
	backfill("session message", tr.db.ReconcileMessageEmbeddings)
}

// newSessionFromStages builds the agentSession from the completed stages. The
// wake engine is attached but not rehydrated here: durable watches are resumed
// by Start, after the driver has installed its view and its idle-wake policy.
// Rehydrating during construction would race both.
func newSessionFromStages(lc *sessionConfig, opts SessionOptions, ws *workspaceStage, tr *toolRegistryStage, mcps *mcpSkillsStage, loop *loopInfra, mainPrompt, promptGuidance string) *agentSession {
	// Wrap the provider with OTel instrumentation if enabled.
	provider := wrapProviderWithOtel(lc.provider, lc.otelActive, lc.cfg.Observability.Otel.Verbose)

	// The constructor owns the session's own post-construction wiring (the
	// close signal, the wake-manager callback, the background-job wake hook,
	// and the restored usage seed); the composition root supplies only the
	// inputs and the seams it owns: the session's own role registry and role
	// search directories (yaah-1000 — no union, per session) and the workflow
	// run itself.
	init := engine.Init{
		Cfg:                lc.cfg,
		PermRules:          engine.NewPermissionRulesCache(lc.cfg),
		Opts:               opts,
		Provider:           provider,
		ProviderName:       lc.providerName,
		ModelName:          lc.modelName,
		Persona:            lc.persona.Persona,
		ReadOnly:           lc.readOnly,
		ApprovalMode:       engine.ResolveApproval(lc.cfg, opts),
		ClientSystemPrompt: opts.ClientSystemPrompt,
		PromptLayers:       mcps.layers,
		PromptMemory:       mcps.promptMemory,
		SystemPrompt:       loop.transcript.systemPrompt,
		MainPrompt:         mainPrompt,
		PromptGuidance:     promptGuidance,
		IdentityEnd:        loop.transcript.identityEnd,
		ToolReg:            tr.reg,
		DB:                 tr.db,
		MCPClients:         mcps.mcpClients,
		MCPInfos:           mcps.mcpInfos,
		MCPToolNames:       mcps.mcpToolNames,
		ProcMgr:            mcps.procMgr,
		SessionID:          loop.transcript.sessionID,
		Messages:           loop.transcript.messages,
		MsgIdx:             loop.transcript.msgIdx,
		PreviousSummary:    loop.transcript.previousSummary,
		OtelShutdown:       lc.otelShutdown,
		Tracker:            loop.runtime.tracker,
		BackgroundJobs:     loop.runtime.backgroundJobs,
		WakeMgr:            loop.runtime.wakeMgr,
		WakeHooks:          loop.runtime.wakeHooks,
		SessionSandbox:     ws.sessionSandbox,
		WorldStatus:        loop.supervision.worldStatus,
		Cwd:                ws.cwd,
		SteerCh:            loop.runtime.steerCh,
		FollowupCh:         loop.runtime.followupCh,
		SteerQueue:         loop.runtime.steerQueue,
		FollowUpQueue:      loop.runtime.followUpQueue,
		RootScopeID:        loop.goatherd.rootScopeID,
		Runs:               loop.supervision.runs,
		Scopes:             loop.goatherd.scopeMgr,
		TraceStore:         loop.goatherd.traceStore,
		TraceBus:           loop.goatherd.traceBus,
		Supervisor:         engine.RulesServiceOf(loop.supervision.supervisorSvc),
		Reaper:             loop.supervision.reaper,
		Headless:           loop.supervision.headless,
		RoleWatcher:        loop.supervision.roleWatcher,
		EgressBroker:       loop.supervision.egressBroker,
		Usage:              loop.transcript.usage,
		RoleDirs:           func() []string { return ws.roleDirs },
		WorkflowRun:        sessionWorkflowRun,
	}
	// RoleRegistry is the session's OWN role registry (yaah-1000): the
	// dispatch path, the session's /reload-roles, its role tool and its
	// hot-reload watcher all read and rebuild this one registry, never the
	// process-wide default.
	init.RoleRegistry = ws.roleRegistry
	return engine.NewAgentSession(init)
}

// wireSessionHooks installs the post-construction wiring: the root-scope
// bridge, the workspace-ask approval prompt, background sub-agent usage
// attribution, and the session-scoped sub-agent lifecycle events.
func wireSessionHooks(lc *sessionConfig, opts SessionOptions, ws *workspaceStage, loop *loopInfra, sess *agentSession) {
	// Root-scope bridge registration (adoption plan A2/A3): inject into
	// the root steers the session (its own steering channel); halting it
	// cancels the session's current run — the supervisor.halt_root
	// opt-in the ScopeOpsTool carries. Registered after the session
	// literal because the cancel is the session's method.
	if loop.goatherd.rootScopeID != "" && loop.supervision.runs != nil {
		// The root registers no quiesce signal: its sandbox (in-place
		// git, or none at all in isolated mode) is never destroyed by a
		// halt, so there is nothing a still-running prompt could race.
		loop.supervision.runs.Register(loop.goatherd.rootScopeID, supervision.Run{
			SteerCh: loop.runtime.steerCh,
			Cancel:  sess.HaltCurrentRun,
		})
	}

	// Ask fallback for out-of-workspace access: prompts route through
	// the session's approval UI (TUI/web) or stdin in plain REPL mode.
	if ws.pathValidator != nil && (opts.WorkspaceAsk || lc.cfg.Agent.Default.WorkspaceAsk) {
		ws.pathValidator.AskFn = sess.PromptWorkspaceAccess
	}

	// Harness-configuration asks are NOT gated on workspace_ask: that
	// option governs out-of-workspace access, while a role-file write is
	// inside the workspace and must still reach a human. Attaching the
	// surface unconditionally is also what keeps the guard independent of
	// approval mode: "allow" suppresses dangerous-call prompts, not this.
	if ws.harness != nil {
		ws.harness.Ask = sess.PromptWorkspaceAccess
	}

	// Attribute background sub-agent usage to the session total and to
	// the session's sub-agent counter (session-scoped, so never lost
	// across turns/runs) so orchestrator and sub-agent spend are
	// separately reportable. The live hook attributes each dispatch
	// incrementally while it runs; the completion hook covers any
	// unreported remainder.
	loop.runtime.backgroundJobs.OnUsage = func(u types.Usage) {
		sess.AddBackgroundUsage(u)
	}
	loop.runtime.backgroundJobs.OnUsageDelta = func(u types.Usage) {
		sess.AddBackgroundUsage(u)
	}

	// Session-scoped sub-agent lifecycle events keep the UI's Subagents pane
	// honest for background jobs that outlive the loop that dispatched them.
	// While a loop is live its broker hooks win (no duplicate events); once
	// the loop clears them, these fallbacks deliver the completion directly
	// to the current view.
	loop.runtime.backgroundJobs.SetSessionHooks(
		func(id, role, model, prompt string, world jobs.SubAgentWorld) {
			sess.DispatchEvent(&agent.SubAgentStartEvent{
				SubAgentID:    id,
				Role:          role,
				Model:         model,
				Prompt:        prompt,
				World:         world.Resolved,
				WorldDegraded: world.Degraded,
				WorldReason:   world.Reason,
			})
		},
		func(id, role, model, prompt, result string, dur time.Duration, err string, world jobs.SubAgentWorld) {
			sess.DispatchEvent(&agent.SubAgentEndEvent{
				SubAgentID:    id,
				Role:          role,
				Model:         model,
				Prompt:        prompt,
				Duration:      dur,
				Error:         err,
				Result:        result,
				World:         world.Resolved,
				WorldDegraded: world.Degraded,
				WorldReason:   world.Reason,
			})
		},
	)

	// Runner-side lifecycle events (yaah-waxn.10): review_panel's per-pass
	// dispatches and a proposal continue/fork take the session runner
	// directly — no loop dispatch to emit their sa-N events — so the runner
	// decorator's rt-N pairs land here, on the same session-scoped delivery
	// path as the background-job fallbacks above. Set is nil-receiver safe,
	// so hand-built tools without a sink need no guard here.
	loop.supervision.taskTool.RunnerEvents.Set(sess.DispatchEvent)
}
