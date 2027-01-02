package engine

import (
	"context"
	"errors"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/providers"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

// OpenTodoCount reports the session's non-terminal todo count for the
// run-start notice (yaah-dax8). It resolves through the registry, so a
// session without the todowrite tool (belt-refused, or a hand-built
// session with no registry) reports zero and the loop injects nothing.
func (s *AgentSession) OpenTodoCount() int {
	if s.toolReg == nil {
		return 0
	}
	if tt := s.toolReg.Get("todowrite"); tt != nil {
		if ttp, ok := tt.(*tools.TodoWriteTool); ok {
			return ttp.Store.OpenCount()
		}
	}
	return 0
}

// runPrompt executes a single agent prompt with the session's shared
// infrastructure. The caller must set a view via SetView before calling.
// parts (multimodal prompt members) attach to the user row; nil is the
// ordinary text-only turn.
func (s *AgentSession) runPrompt(ctx context.Context, prompt string, parts []types.ContentPart) (string, bool, error) {
	compactProvider, compactModel, fallbackProvider, fallbackModel, fallbackProviderName := s.AuxProviders()

	s.mu.RLock()
	prov := s.provider
	mName := s.modelName
	ctrl := s.ctrlCh
	appr := s.approveFn
	apprCall := s.approveCallFn
	s.mu.RUnlock()

	v := s.events.View()
	if v == nil {
		v = agent.NoopView{}
	}

	b := s.LoopBuilder(prov, mName, compactProvider, compactModel, fallbackProvider, fallbackModel, fallbackProviderName)

	otelEnabled := s.cfg.Observability.Otel.Enabled
	// Assemble every per-run callback into the build options so the returned
	// Loop is immutable after construction (yaah-82w6). The closures that need
	// the built loop capture the `loop` variable, which Run assigns before any
	// callback is invoked.
	var loop *agent.Loop
	var buildOpts agent.LoopBuildOptions
	buildOpts.View = v
	buildOpts.ApprovalMode = s.ApprovalMode()
	buildOpts.OtelEnabled = &otelEnabled
	buildOpts.OtelVerbose = s.cfg.Observability.Otel.Verbose
	// Replay events buffered while no broker was live on this run's view
	// forwarder, before it starts delivering live broker events.
	buildOpts.BeforeViewEvents = s.deliverPendingEvents

	// Live occupancy belongs to this interactive loop only. In particular,
	// the shared builder also serves compact loops, whose summarizer prompt
	// must never become the session's context size. Exact provider counts
	// only; the existing end-of-run estimate remains the fallback. Cache-only
	// Anthropic prompts have zero uncached input but positive inclusive occupancy.
	if ctrl != nil {
		baseOnUsage := b.OnUsage
		buildOpts.OnUsage = func(running types.Usage) {
			s.mu.Lock()
			s.pendingStreamUsage = types.Usage{}
			s.mu.Unlock()
			if baseOnUsage != nil {
				baseOnUsage(running)
			}
			s.mu.Lock()
			s.PublishLiveUsageLocked(running, types.Usage{})
			s.mu.Unlock()
		}
		buildOpts.OnStreamUsage = func(pending types.Usage) {
			running := loop.RunningUsage()
			s.mu.Lock()
			s.pendingStreamUsage = pending
			s.PublishLiveUsageLocked(running, pending)
			s.mu.Unlock()
		}
		buildOpts.OnContextUsage = func(u types.Usage) {
			if u.InclusivePromptTokens() <= 0 {
				return
			}
			select {
			case ctrl <- &control.ContextInfo{
				Window:                    loop.Config.ContextWindow,
				LastPromptTokens:          u.PromptTokens,
				LastPromptTokensInclusive: u.InclusivePromptTokens(),
			}:
			default:
			}
		}
	}

	switch {
	case apprCall != nil:
		buildOpts.ApproveCallFn = apprCall
	default:
		if appr != nil || StdinIsInteractive() {
			// The loop never touches the terminal (yaah-jft9): with no approval
			// surface attached it denies. A one-shot `yaah "<prompt>"` run from a
			// real terminal has no control-plane UI, so the composition root
			// supplies the interactive prompt — the attached handler when there
			// is one, else the same stdin prompt PromptWorkspaceAccess uses. A
			// headless run (piped stdin) gets no wrapper, so the loop reports
			// that no approval surface exists instead of a refusal nobody made.
			buildOpts.ApproveFn = s.ApproveWithStdinFallback(appr)
		}
	}

	// External ACP sub-agents (yaah-mow8): in an ask session with an
	// approval bridge attached, route their permission requests through
	// the same control-plane path as a yaah tool ask. Every other posture
	// leaves the hook off the dispatch context, which acpclient treats as
	// deny — allowing an unsandboxed agent's tools stays the explicit
	// per-agent opt-in (agents.subagent.acp_agents.<name>.auto_approve).
	ctx = s.DispatchApproveCtx(ctx)

	// Wire continuation callback for max iterations (UI modes: TUI, Web, ACP).
	// REPL mode handles this differently (inline prompt in repl_loop.go).
	if v != nil && ctrl != nil {
		// The continue prompt rides the same surface the question/approval
		// bridges use, so on web it is teardown-aware (sseSurface): an SSE
		// disconnect releases the wait immediately — even one that lands
		// before the prompt is drained from the channel — instead of
		// parking the run for the full AnswerTimeout (Robin, yaah-3p8y).
		// Frontends that install no bridges keep the channel-only surface.
		s.mu.RLock()
		surface := s.promptSurface
		s.mu.RUnlock()
		if surface == nil {
			surface = CtrlSurface{Ch: ctrl}
		}
		buildOpts.ContinueAfterMaxIter = func() bool {
			// The effective cap — the persona-applied budget the loop
			// was built with — not the raw config value (yaah-21uk.8).
			maxIter := loop.Config.MaxLoopCycles
			return control.AskContinue(ctx, surface, maxIter, control.AnswerTimeout)
		}
	}

	loop = b.Build(buildOpts)

	s.mu.Lock()
	s.runningUsage = loop.RunningUsage
	s.pendingStreamUsage = types.Usage{}
	s.mu.Unlock()

	var response string
	var err error
	if len(parts) > 0 {
		response, err = loop.RunWithParts(ctx, prompt, parts)
	} else {
		response, err = loop.Run(ctx, prompt)
	}

	// s.messages / s.msgIdx are read concurrently (History under
	// s.mu.RLock); guard the post-run swap the same way the usage
	// counters below are guarded.
	s.mu.Lock()
	s.messages = loop.State.Messages
	s.msgIdx = loop.Persister.MsgIdx()
	s.previousSummary = loop.State.PreviousSummary
	s.turnBudgetExhausted = loop.State.TurnBudgetExhausted
	s.lastFinishReason = loop.State.LastFinishReason
	s.mu.Unlock()

	s.mu.Lock()
	s.totalUsage.Accumulate(loop.State.TotalTokens)
	s.runningUsage = nil
	s.pendingStreamUsage = types.Usage{}
	s.flushUsage()
	s.PublishUsageLocked()
	s.mu.Unlock()

	if ctrl != nil {
		if loop.ActiveModel() != mName && fallbackProviderName != "" {
			select {
			case ctrl <- &control.Fallback{Provider: fallbackProviderName, Model: loop.ActiveModel()}:
			default:
			}
		}
		if err != nil {
			// A deliberate stop is not an error: the DoneEvent carries
			// the interrupted classification, and the error pane must
			// not follow it with a "context canceled" dialog
			// (yaah-ny97).
			if !errors.Is(err, agent.ErrRunHalted) {
				select {
				case ctrl <- &control.Error{Err: err}:
				default:
				}
			}
		}
		select {
		case ctrl <- &control.ContextInfo{
			Tokens:                    loop.EstimatedTokens(),
			Window:                    loop.Config.ContextWindow,
			LastPromptTokens:          loop.State.LastPromptTokens,
			LastPromptTokensInclusive: loop.State.LastPromptTokensInclusive,
		}:
		default:
		}
	}

	streamed := false
	if sv, ok := v.(interface{ Streamed() bool }); ok {
		streamed = sv.Streamed()
	}

	return response, streamed, err
}

// LoopBuilder constructs a LoopBuilder populated with the session's shared
// infrastructure. Prompt and compaction call sites use this to avoid
// duplicating the ~20-field option construction.
func (s *AgentSession) LoopBuilder(
	prov agent.Provider,
	modelName string,
	compactProvider agent.Provider,
	compactModel string,
	fallbackProvider agent.Provider,
	fallbackModel string,
	fallbackProviderName string,
) *agent.LoopBuilder {
	// Sample the persona and the mode axes once (decouple plan Phase 1):
	// the advertised tools, the gate, the approval posture, and the
	// prompt's regime sentence must describe the same axes even if /agent,
	// session/set_mode or the approval option lands concurrently with this
	// build.
	s.mu.RLock()
	persona := s.persona
	readOnly := s.readOnly
	reportedWindow := s.modelContextWindow
	s.mu.RUnlock()
	// The usage hooks are installed on the builder so EVERY loop this
	// session builds — interactive, ACP, and compact — flushes
	// incrementally. usageBeforeRun anchors the
	// per-call hook: it sees the loop's running totals, so the
	// session-cumulative spend at any moment is before-run + running.
	s.mu.RLock()
	usageBeforeRun := s.totalUsage
	// Reasoning is snapshotted as a scalar: usageBeforeRun copies the
	// CompletionTokensDetails pointer, and a background dispatch folding
	// reasoning into totalUsage mid-run would otherwise retroactively
	// inflate this "before" value at flush time.
	reasoningBeforeRun := s.totalUsage.ReasoningTokens()
	s.mu.RUnlock()

	// OnUsage flushes the session's usage row per LLM call, so a session
	// killed mid-run (harness timeout, crash) still reports its spend.
	// It must NOT write the session's live totals: background dispatches
	// fold their usage into totalUsage concurrently, and overwriting it
	// here would erase their contribution. The flushed value is computed
	// (before-run + the loop's running total) and written straight to
	// the DB; the session's post-Run accumulation remains authoritative.
	// The flush is monotonic (flushUsageValues), so a compact loop's
	// small totals or an out-of-order snapshot can never shrink the row.
	onUsage := func(running types.Usage) {
		s.mu.Lock()
		s.flushUsageValues(
			usageBeforeRun.PromptTokens+running.PromptTokens,
			usageBeforeRun.CompletionTokens+running.CompletionTokens,
			usageBeforeRun.CachedPromptTokens+running.CachedPromptTokens,
			reasoningBeforeRun+running.ReasoningTokens(),
			s.subUsage.PromptTokens, s.subUsage.CompletionTokens,
			SumInclusivePromptTokens(usageBeforeRun, running),
			PersistedInclusivePromptTokens(s.subUsage), s.subUsage.CachedPromptTokens)
		s.mu.Unlock()
	}
	// OnSubUsage attributes sub-agent usage to the session's subUsage
	// counter (the fold into the loop totals happens regardless).
	onSubUsage := func(sub types.Usage) {
		s.mu.Lock()
		s.subUsage.Accumulate(sub)
		// Do not publish from this hook: the loop's fold has not reached
		// s.totalUsage yet, so Agent = session total - sub would under-count
		// the orchestrator. The immediately following OnUsage hook publishes
		// a consistent snapshot that includes the running loop totals.
		s.flushUsageValues(
			s.totalUsage.PromptTokens, s.totalUsage.CompletionTokens,
			s.totalUsage.CachedPromptTokens, s.totalUsage.ReasoningTokens(),
			s.subUsage.PromptTokens, s.subUsage.CompletionTokens,
			PersistedInclusivePromptTokens(s.totalUsage), PersistedInclusivePromptTokens(s.subUsage),
			s.subUsage.CachedPromptTokens)
		s.mu.Unlock()
	}

	// Isolated sessions must not spill oversized tool results to the
	// host: the truncation hint points the model at the spill file to
	// `read` it back, and a sandboxed read cannot reach a host path —
	// the loop falls back to the bare truncation marker instead. The
	// live sandbox is the single source of truth, the same predicate
	// the sub-agent wiring keys off, so the session loop and the
	// sub-agent loops can never disagree about host spilling.
	spillDir := ToolSpillDir()
	if s.sessionSandbox != nil {
		spillDir = ""
	}
	var debouncer *memory.DebouncedWriter
	if s.db != nil {
		debouncer = memory.NewDebouncedWriter(s.db)
	}
	persister := agent.NewSessionPersister(s.db, debouncer, s.sessionID)
	// Title bookkeeping: the store owns the one-shot rule (TouchSession
	// adopts the first derived title). Cache the known title (a cheap
	// store read only while untitled), cache transitions on the persist
	// hook, and let the loop forward the event to its broker view.
	// titlePublished is guarded by mu (see agentSession) — read and write
	// under it, same overlap the message snapshot below allows for.
	s.mu.RLock()
	titleKnown := s.titlePublished
	sessID := s.sessionID
	s.mu.RUnlock()
	if titleKnown == "" && s.db != nil {
		if row, err := s.db.GetSession(sessID); err == nil {
			s.mu.Lock()
			s.titlePublished = row.Title
			s.mu.Unlock()
		}
	}
	onTitle := func(title string, updatedAt int64) {
		s.mu.Lock()
		s.titlePublished = title
		s.mu.Unlock()
	}
	// Snapshot the conversation state under the read lock: prompt runs
	// swap both fields under the write lock while this builder runs.
	s.mu.RLock()
	msgs := s.messages
	msgIdx := s.msgIdx
	s.mu.RUnlock()
	persister.SetMsgIdx(msgIdx)
	persister.KnownTitle = func() string {
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.titlePublished
	}()
	hooks := agent.NewHookEmitter(s.cfg.Hooks.Dir, s.sessionID)

	// The orchestrator loop budget (yaah-21uk.8): the session persona's
	// max_iterations/max_turns fill the gaps agents.default leaves,
	// config-authoritative. Zero-budget personas — the built-ins —
	// resolve to today's limits unchanged. Resolved from the persona
	// sampled above, not a fresh read, so budget and tools describe the
	// same persona.
	loopBudget := ResolveOrchestratorBudget(s.cfg, persona)

	b := &agent.LoopBuilder{
		OnUsage:    onUsage,
		OnSubUsage: onSubUsage,
		OnTitle:    onTitle,
		// Sampling overrides from the persona file (parity W1.4): zero
		// on both means no WithSampling and the request stays as it was.
		Temperature:                persona.Temperature,
		TopP:                       persona.TopP,
		ReasoningEffort:            s.ReasoningEffort(),
		ConsolidateFn:              s.ConsolidateFn(),
		Provider:                   prov,
		Breaker:                    ProviderBreaker(),
		Registry:                   s.toolReg,
		ToolsLevel:                 ToolsLevel(readOnly),
		PersonaTools:               NormalizeToolNames(persona.Tools),
		Permissions:                MergePermissions(s.GlobalPermissionRules(), persona.Permissions),
		SavedAllow:                 SavedAllowConsult(s.db, s.cwd),
		Model:                      modelName,
		SystemPrompt:               s.modeDirective(persona),
		Messages:                   msgs,
		PreviousSummary:            s.previousSummary,
		SessionID:                  s.sessionID,
		TraceStore:                 agent.TraceSinkOf(s.traceStore),
		Persister:                  persister,
		Hooks:                      hooks,
		Steer:                      s.steerCh,
		FollowUps:                  s.followupCh,
		SteerQueue:                 s.steerQueue,
		FollowUpQueue:              s.followUpQueue,
		BackgroundJobs:             s.backgroundJobs,
		ConflictTracker:            s.tracker,
		CompactProvider:            compactProvider,
		CompactModel:               compactModel,
		FallbackProvider:           fallbackProvider,
		FallbackModel:              fallbackModel,
		MCPApproval:                ResolveMCPApproval(s.cfg),
		MCPToolNames:               s.mcpToolNames,
		SubAgentMaxConcurrency:     s.cfg.Agent.SubAgent.MaxConcurrency,
		SubAgentStuckChildTimeout:  time.Duration(s.cfg.Agent.SubAgent.StuckChildTimeout) * time.Second,
		SubAgentStuckChildTimeouts: BuildStuckChildTimeouts(s.cfg.Agent.SubAgent),
		Cfg: agent.AgentConfig{
			ProviderName:             s.ProviderName(),
			FallbackProviderName:     fallbackProviderName,
			MaxLoopCycles:            loopBudget.Iterations,
			MaxToolTurns:             loopBudget.Turns,
			MaxRetries:               s.cfg.Agent.Default.MaxRetries,
			RetryBackoffSecs:         s.cfg.Agent.Default.RetryBackoffSecs,
			ContextWindow:            providers.ResolveWindowWithReported(modelName, s.cfg.Agent.Default.ContextWindow, reportedWindow),
			CompactionThreshold:      s.cfg.Agent.Default.CompactionThreshold,
			RawCompactionThreshold:   s.cfg.Agent.Default.RawCompactionThreshold,
			CompactMaxMessages:       s.cfg.Agent.Default.CompactMaxMessages,
			EstimateFactor:           s.cfg.Agent.Default.EstimateFactor,
			QualityGates:             s.cfg.Agent.QualityGates,
			LoopDetectCount:          s.cfg.Agent.Default.LoopDetectCount,
			LoopDetectWindow:         s.cfg.Agent.Default.LoopDetectWindow,
			IntentSteerAfter:         s.cfg.Agent.Default.IntentSteerAfter,
			IntentHaltAfter:          s.cfg.Agent.Default.IntentHaltAfter,
			EvidenceGuardNudge:       s.cfg.Agent.Default.EvidenceGuardNudge,
			EvidenceGuardHalt:        s.cfg.Agent.Default.EvidenceGuardHalt,
			MaxToolConcurrency:       s.cfg.Agent.Default.MaxToolConcurrency,
			WrapUpThreshold:          s.cfg.Agent.Default.WrapUpThreshold,
			MaxInlineToolsPerTurn:    s.cfg.Agent.Default.MaxInlineToolsPerTurn,
			PromptCaching:            s.cfg.Agent.Default.PromptCaching,
			ConsolidateTurnsInterval: s.cfg.Agent.Default.ConsolidateTurnsInterval,
			ConsolidateItersInterval: s.cfg.Agent.Default.ConsolidateItersInterval,
			ToolSpillDir:             spillDir,
			ReasoningProtectTurns:    s.cfg.Agent.Default.ReasoningProtect,
			ToolResultMaxLines:       s.cfg.Agent.Default.ToolResultMaxLines,
			ToolResultMaxBytes:       s.cfg.Agent.Default.ToolResultMaxBytes,
			PruneProtectTokens:       s.cfg.Agent.Default.PruneProtectTokens,
			PruneMinReclaim:          s.cfg.Agent.Default.PruneMinReclaim,
			PruneMinTurns:            s.cfg.Agent.Default.PruneMinTurns,
			PrunePressureFraction:    s.cfg.Agent.Default.PrunePressureFraction,
			// The run-start open-todo notice reads the session's store
			// through the tool (yaah-dax8): no store (a belt-refused or
			// one-shot session without the tool) means no hook and no
			// notice.
			OpenTodos: s.OpenTodoCount,
		},
	}
	// RoleRegistry is the session's own role registry (yaah-1000): the loop's
	// quality-gate verdict check reads role contracts from it, never from the
	// process-wide default.
	b.RoleRegistry = s.roleRegistry
	return b
}
