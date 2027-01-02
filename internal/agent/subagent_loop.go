package agent

import (
	"context"
	"strings"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/providerhealth"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/types"
)

// SubAgentConfig holds the tuning parameters for a sub-agent loop.
// Unlike the main agent loop, sub-agents skip persistence, compaction,
// sub-agent spawning, quality gates, and hooks — they are ephemeral
// workers with a fixed turn budget.
type SubAgentConfig struct {
	// Breaker is the session-shared provider-health registry. Nil disables
	// health accounting for directly-built sub-agent loops and tests.
	Breaker *providerhealth.Registry
	// ProviderName labels the sub-agent's serving provider in error
	// envelopes. Empty means unknown; callers resolve it at dispatch.
	ProviderName  string
	MaxLoopCycles int
	MaxToolTurns  int
	// BudgetIterationsSource / BudgetTurnsSource record which precedence
	// branch resolved the two budgets, so traces and exhaustion errors can
	// answer "who set this?" (subagent-turn-budget-floors §4.7).
	BudgetIterationsSource string
	BudgetTurnsSource      string
	MaxRetries             int
	RetryBackoffSecs       int
	// Temperature and TopP are the dispatch's sampling overrides (parity
	// W1.4 — from the role file): passed through to the request
	// verbatim. nil leaves the provider's default; an explicit 0 is sent.
	Temperature        *float64
	TopP               *float64
	MaxToolConcurrency int
	EvidenceGuardNudge int
	EvidenceGuardHalt  int
	JSONMode           bool
	// SeedMessages, when non-empty, pre-populates the loop's conversation so a
	// continuation resumes from the prior run's context. Run still appends its
	// prompt as the next user message.
	SeedMessages       []types.Message
	ToolResultMaxLines int
	ToolResultMaxBytes int

	// ToolSpillDir is the directory where oversized tool results are
	// spilled to disk (mirrors LoopConfig.ToolSpillDir). Empty disables
	// spilling; the truncation hint then carries no file path.
	ToolSpillDir string

	PruneProtectTokens    int
	PruneMinReclaim       int
	PruneMinTurns         int
	PrunePressureFraction float64
	// Permissions is the sub-agent's permission ruleset (parity W5.7):
	// the role file's own rules with the parent's inherited ceiling
	// APPENDED AFTER, so under last-match-wins an inherited deny wins
	// over any role-file rule for the same tool and resource — a ceiling
	// narrows, never widens. The sub-agent loop runs at ApprovalMode
	// "allow" with no approval middleware, so admitTool's always-on gate
	// is the enforcement point: it denies a deny rule and refuses an ask
	// rule outright (a dispatch cannot prompt, so ask has no enforcement
	// point there — refusing keeps the declared boundary from silently
	// becoming an allow). The parent's inherited ceiling never carries ask
	// rules in the first place; ask rules named here are the role file's
	// own. Nil/empty behaves exactly as before this field existed.
	Permissions     permissions.Rules
	ContextWindow   int
	OtelEnabled     bool
	OtelVerbose     bool
	WrapUpThreshold int
	// TurnCheckpointer, when non-nil and TurnCheckpointEnabled is set,
	// records a single-use git checkpoint before each model turn; on a
	// failed turn (hard tool-phase error, iteration exhaustion) the loop
	// rewinds workspace and conversation to the last checkpoint and
	// retries with guidance. TurnCheckpointMax caps the number of live
	// turn checkpoints (0 = unlimited). MaxTurnRestores bounds restores
	// per run (0 = default 3). See docs/sub-agents.md.
	TurnCheckpointer      TurnCheckpointer
	TurnCheckpointEnabled bool
	TurnCheckpointMax     int
	MaxTurnRestores       int

	// SessionID is the trace owner ID for this sub-agent's Goatherd
	// trace records (e.g. "sub-worker-sess-...-123"). The sub-agent
	// pipeline's goatherd_trace middleware records under this owner via
	// the session-shared store, so the parent can inspect the sub-agent's
	// execution history on failure. When empty, or when no shared store
	// is configured, tracing is a no-op.
	SessionID string

	// SteerCh, when non-nil, is the supervision inject channel
	// (goatherd-adoption plan A2): the scope_ops tool's inject action
	// delivers guidance here, and the loop's steer middleware turns it
	// into a high-priority user message between turns. Nil disables
	// steering for this run — the run is unreachable by inject.
	//
	// Delivery is between-turn and best-effort by construction: guidance
	// that arrives after the final turn's drain is never consumed (a
	// response without tool calls ends the run). The runner unregisters
	// the run the moment the loop returns, so a finished run answers
	// inject with "no active run" instead of claiming delivery — the
	// loss window is only the final turn itself.
	SteerCh chan string

	// EventObserver, when non-nil, receives every event this loop
	// publishes, in publish order, on the broker's forwarder goroutine —
	// the same stream a View sees. The dispatch runner attaches one that
	// forwards this run's tool start/end events into its scope's
	// in-flight table (yaah-k0x1); events carry no scope ID, so the
	// observer closure supplies it. The observer must be cheap and
	// non-blocking, and must not write to the worker's context,
	// workspace, or conversation: observing changes nothing about the
	// worker's execution — no extra turns, no side effects. Nil leaves
	// the loop exactly as before, on a bare NoopView.
	EventObserver func(Event)

	// DestructiveGuard, when non-nil, is the supervision service's
	// blocking pre-dispatch check (goatherd-adoption plan B2): the
	// loop's pipeline consults it before a tool call executes, and a
	// non-empty reason denies the call with a synthesized result —
	// sub-agent loops run at ApprovalMode "allow", so this is the only
	// net their calls pass through. Nil when tracing is off or the
	// guard is disabled in config; every call then dispatches.
	DestructiveGuard func(ownerID, toolName, argsJSON string) string

	// ShellGuardAllow, when non-nil, is this dispatch's role's
	// shell-command allowlist for the guard above: patterns matched in
	// full against the raw command. The runner resolves it at dispatch
	// time (config role entry > role file > global default) because the
	// guard's owner ID is the trace session, not the role. Nil inherits
	// the global default; an explicitly empty list is deny-all.
	ShellGuardAllow []string

	// CaptureLost, when non-nil, is told about a call whose trace
	// capture could not be written (the goatherd_trace middleware's
	// failure path). The pipeline reports the loss; the supervision
	// service turns it into the conservative advisory a landed capture
	// would have produced. Nil (tracing off, or supervision off) reports
	// nothing and every call behaves as before.
	CaptureLost func(ownerID, toolName string)

	// ShellGuardDenyRec, when non-nil, records a refusal the role's own
	// allowlist made, so a per-role deny is as legible on the
	// supervision status and trace surfaces as the global guard's. Nil
	// leaves the refusal unrecorded; the deny itself is unchanged.
	ShellGuardDenyRec supervision.DenyRecorder

	// TraceStore is the session's Goatherd trace store (plan 07, H4),
	// injected by the wiring through the task runner: the sub-agent
	// pipeline's goatherd_trace middleware writes through it. Nil when
	// tracing is disabled.
	TraceStore TraceSink

	// TraceCWD is the working directory recorded in the session-context
	// fact. Empty falls back to the process cwd.
	TraceCWD string

	// RetainedContext binds the sub-agent's transcript to its dispatch
	// substrate, containment, and role tool belt. The runner builds it from
	// the resolved world and registry; nil leaves the kernel default.
	RetainedContext *kerneltrace.RetainedContext

	// OnUsage, when non-nil, is installed as the loop's per-call usage
	// observer at assembly (the runner's live sub-agent usage reporter).
	OnUsage func(types.Usage)

	// Heartbeat, when non-nil, is installed as the loop's per-iteration
	// heartbeat hook at assembly (the dispatch's stuck-child watchdog beat).
	Heartbeat func(ctx context.Context)

	// Approve, when non-nil, is the caller's approval bridge for permission
	// requests a sub-agent raised with its caller. Installed on the loop at
	// assembly so a nested dispatch inherits it; nil is the deny posture.
	Approve jobs.SubAgentApproveFn
}

// subAgentView is a sub-agent loop's view: NoopView's swallow-everything
// behavior, plus the dispatch's event observer when one was attached. A
// dedicated forwarding type rather than a branch at each publish site, so
// the loop's event path is untouched and no new event type is needed — the
// observer sees the stream as-is and filters what it cares about.
type subAgentView struct{ observer func(Event) }

func (v subAgentView) HandleEvent(evt Event) {
	if v.observer != nil {
		v.observer(evt)
	}
}

// newSubAgentView returns a sub-agent loop's View for the optional event
// observer: a bare NoopView when there is none, so an unobserved loop is
// byte-for-byte what it was before the seam existed.
func newSubAgentView(observer func(Event)) View {
	if observer == nil {
		return NoopView{}
	}
	return subAgentView{observer: observer}
}

// withSubAgentAssembly applies the sub-agent loop's immutable assembly to a
// Loop before the single constructor finalizes defaults. Extracted from the
// former struct literal so NewSubAgentLoop goes through the same validating
// constructor as every other construction path.
func withSubAgentAssembly(model, systemPrompt string, cfg SubAgentConfig, view View) Option {
	return func(l *Loop) {
		l.Breaker = cfg.Breaker
		// The loop's view: NoopView, unless the dispatch attached an event
		// observer — then a forwarder that hands each event to the
		// observer and otherwise swallows everything, exactly like
		// NoopView. HandleEvent runs sequentially on the broker's
		// forwarder goroutine (see View), so the observer cannot run
		// concurrently with itself.
		l.View = view
		l.Config = LoopConfig{
			Model:                  model,
			Temperature:            cfg.Temperature,
			TopP:                   cfg.TopP,
			ProviderName:           cfg.ProviderName,
			SystemPrompt:           systemPrompt,
			MaxLoopCycles:          cfg.MaxLoopCycles,
			MaxToolTurns:           cfg.MaxToolTurns,
			BudgetIterationsSource: cfg.BudgetIterationsSource,
			BudgetTurnsSource:      cfg.BudgetTurnsSource,
			MaxRetries:             cfg.MaxRetries,
			RetryBackoff:           time.Duration(cfg.RetryBackoffSecs) * time.Second,
			MaxToolConcurrency:     cfg.MaxToolConcurrency,
			EvidenceGuardNudge:     cfg.EvidenceGuardNudge,
			EvidenceGuardHalt:      cfg.EvidenceGuardHalt,
			JSONMode:               cfg.JSONMode,
			ToolSpillDir:           cfg.ToolSpillDir,
			Permissions:            cfg.Permissions,
			ContextWindow:          cfg.ContextWindow,
			OtelEnabled:            cfg.OtelEnabled,
			OtelVerbose:            cfg.OtelVerbose,
			ApprovalMode:           "allow",
			ToolsLevel:             FullTools,
			WrapUpThreshold:        cfg.WrapUpThreshold,
			SessionID:              cfg.SessionID,
			TraceCWD:               cfg.TraceCWD,
			RetainedContext:        cfg.RetainedContext,
			IsSubAgent:             true,
			DestructiveGuard:       cfg.DestructiveGuard,
			ShellGuardAllow:        cfg.ShellGuardAllow,
			ShellGuardDenyRec:      cfg.ShellGuardDenyRec,
			CaptureLost:            cfg.CaptureLost,
			TraceStore:             cfg.TraceStore,

			TurnCheckpointer:      cfg.TurnCheckpointer,
			TurnCheckpointEnabled: cfg.TurnCheckpointEnabled,
			TurnCheckpointMax:     cfg.TurnCheckpointMax,
			MaxTurnRestores:       cfg.MaxTurnRestores,
		}
		// Context manager tuning is part of assembly (the former post-constructor
		// block is folded into the option so the validated constructor returns a
		// final Loop).
		l.CtxMgr = NewContextManager(l.Provider, model)
		l.CtxMgr.ToolResultMaxLines = cfg.ToolResultMaxLines
		l.CtxMgr.ToolResultMaxBytes = cfg.ToolResultMaxBytes
		l.CtxMgr.PruneProtectTokens = cfg.PruneProtectTokens
		l.CtxMgr.PruneMinReclaim = cfg.PruneMinReclaim
		l.CtxMgr.PruneMinTurns = cfg.PruneMinTurns
		l.CtxMgr.PrunePressureFraction = cfg.PrunePressureFraction
		// Supervision steering (adoption plan A2): the channel the
		// supervisor injects into; the loop's steer middleware drains it.
		l.Steer = cfg.SteerCh
		if cfg.OnUsage != nil {
			l.OnUsage = cfg.OnUsage
		}
		l.Heartbeat = cfg.Heartbeat
		l.SubAgentApprove = cfg.Approve
	}
}

// NewSubAgentLoop creates a Loop optimized for sub-agent execution.
// Sub-agents are ephemeral workers with limited turn budgets — they
// skip persistence, compaction, sub-agent spawning, quality gates,
// approval dialogs, and hook emission.
func NewSubAgentLoop(provider Provider, registry ToolRegistry, model, systemPrompt string, cfg SubAgentConfig) *Loop {
	if cfg.MaxToolTurns <= 0 {
		// The tool-turn cap follows the iteration budget; when the caller
		// left that unset too, use the assembly default so the cap stays
		// aligned with the defaulted MaxLoopCycles.
		cfg.MaxToolTurns = cfg.MaxLoopCycles
		if cfg.MaxToolTurns <= 0 {
			cfg.MaxToolTurns = defaultMaxLoopCycles
		}
	}
	if cfg.RetryBackoffSecs <= 0 {
		cfg.RetryBackoffSecs = 5
	}
	if cfg.MaxToolConcurrency <= 0 {
		cfg.MaxToolConcurrency = 5
	}
	if cfg.WrapUpThreshold <= 0 {
		cfg.WrapUpThreshold = 5
	}

	opts := []Option{withSubAgentAssembly(model, systemPrompt, cfg, newSubAgentView(cfg.EventObserver))}
	if len(cfg.SeedMessages) > 0 {
		// Seed the continuation's conversation. Run appends its prompt to a
		// non-nil State.Messages instead of building a fresh system+user pair,
		// so the prior turns survive.
		//
		// Drop the seeded system message and prepend the CURRENT system prompt:
		// a continued/forked run gets a new workspace root, and the prior
		// system message's environment header advertises the old one. Re-sending
		// it tells the model the wrong tree (the sub-agent then writes to a
		// prior-run absolute path and is refused by containment).
		seed := cfg.SeedMessages
		// Only the leading system message is the identity/environment prompt.
		// Later system messages are compaction summaries or steering, carry no
		// stale workspace root, and must be kept.
		hasSystem := len(seed) > 0 && seed[0].Role == "system"
		// Only replace the system message when there is a current prompt to put
		// in its place; an empty prompt must not blank the role/environment
		// context the seed already carries.
		replaceSystem := hasSystem && strings.TrimSpace(systemPrompt) != ""
		if replaceSystem {
			seed = seed[1:]
		}
		seeded := make([]types.Message, 0, len(seed)+1)
		if strings.TrimSpace(systemPrompt) != "" {
			seeded = append(seeded, types.SystemMsg(systemPrompt))
		}
		seeded = append(seeded, seed...)
		opts = append(opts, WithMessages(seeded))
	}

	return NewLoop(provider, registry, opts...)
}
