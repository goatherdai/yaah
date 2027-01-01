package config

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/goatherdai/yaah/internal/permissionrules"
	"github.com/goatherdai/yaah/internal/yaahhome"
	"gopkg.in/yaml.v3"
)

// Provider holds connection details for a model provider.
type Provider struct {
	API            string            `yaml:"api,omitempty"`  // "openai" (default) or "anthropic"
	Auth           string            `yaml:"auth,omitempty"` // "api_key" (default) or "oauth"
	BaseURL        string            `yaml:"base_url"`
	APIKey         string            `yaml:"api_key"`
	Name           string            `yaml:"name,omitempty"`
	Models         []ModelEntry      `yaml:"models,omitempty"`
	TimeoutSeconds int               `yaml:"timeout,omitempty"`
	Headers        map[string]string `yaml:"headers,omitempty"` // extra headers sent on every request

	// ReasoningReplay selects how assistant thinking that lacks a
	// provider signature is replayed: "auto" (default) re-sends it as a
	// plain text block so the model keeps its chain-of-thought, "omit"
	// drops it, and "text" re-sends even signed reasoning as text for
	// endpoints that reject valid thinking replay.
	ReasoningReplay string `yaml:"reasoning_replay,omitempty"`

	// SupportsCacheControl opts this provider into Anthropic-style
	// cache_control breakpoints on the OpenAI-compatible wire. cache_control
	// is an Anthropic concept: strict OpenAI-compatible endpoints (Mistral,
	// ZAI/GLM) reject it as an unknown field (422 extra_forbidden), so only
	// providers that accept it should set this. It is independent of
	// agents.default.prompt_caching, which merely decides whether the
	// middleware stamps breakpoints. The native Anthropic API ignores this
	// key: cache_control is always legal there.
	SupportsCacheControl bool `yaml:"supports_cache_control,omitempty"`

	// MaxTokens caps the output tokens for every request this provider
	// serves when the request does not set its own cap. Anthropic-
	// compatible reasoning endpoints count thinking tokens against this
	// budget, so the default (16384) can still be exhausted before any
	// content is emitted; the client retries once with a doubled cap, and
	// this field raises that starting point for reasoning-heavy models.
	MaxTokens int `yaml:"max_tokens,omitempty"`

	// MaxInflight caps concurrent in-flight chat requests per credential
	// (base_url + api_key) across every client instance in the process, so
	// a sub-agent fan-out on one key stays under the provider's concurrency
	// limit (ZAI answers 429 [1302] when it is exceeded). Zero (the
	// default) leaves requests uncapped — the historical behavior.
	MaxInflight int `yaml:"max_inflight,omitempty"`

	// OAuth fields (used when auth: oauth).
	OAuthClientID string `yaml:"oauth_client_id,omitempty"`
	OAuthScope    string `yaml:"oauth_scope,omitempty"`
	OAuthDomain   string `yaml:"oauth_domain,omitempty"` // authorization server domain
}

// ModelEntry is a single model in a provider's model list. It supports two
// YAML forms for backward compatibility:
//
//	models:
//	  - gpt-4o                          # plain string
//	  - name: deepseek-r1              # structured entry
//	    thinking: true
type ModelEntry struct {
	Name     string `yaml:"name"`
	Thinking *bool  `yaml:"thinking,omitempty"` // override auto-detection; nil = use registry
}

// UnmarshalYAML accepts either a plain string or a structured mapping.
func (m *ModelEntry) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		m.Name = value.Value
		return nil
	}
	type raw ModelEntry
	var r raw
	if err := value.Decode(&r); err != nil {
		return err
	}
	*m = ModelEntry(r)
	return nil
}

// ModelNames returns the list of model name strings.
func (p Provider) ModelNames() []string {
	names := make([]string, len(p.Models))
	for i, m := range p.Models {
		names[i] = m.Name
	}
	return names
}

// ThinkingOverride returns the per-model thinking override for the given
// model name, or nil if no override is configured.
func (p Provider) ThinkingOverride(modelName string) *bool {
	for _, m := range p.Models {
		if m.Name == modelName {
			return m.Thinking
		}
	}
	return nil
}

// Default intent-repetition thresholds (epic yaah-v378): the model is
// steered after this many consecutive same-plan turns and the run halts at
// the second. The pipeline and the load-time validation share these.
//
// The steer threshold is 3 rather than 4 because a model that finally acts
// on its fourth announcement makes progress in PostTool, which resets the
// streak before the next PrepareStep can deliver the steer. Steer one turn
// earlier so the nudge lands before the acting turn
// (sess-1793664395632406535, 2026-11-02).
const (
	DefaultIntentSteerAfter = 3
	DefaultIntentHaltAfter  = 8
)

// Defaults hold the default agent model and loop settings.
type Defaults struct {
	Provider string `yaml:"provider"`
	Model    string `yaml:"model"`
	// Agent names the persona the session's orchestrator runs as
	// (yaah-21uk D4): a role file with mode "primary" or "all", or a
	// built-in persona ("build", "plan"). Empty means the default
	// "build" persona. Deliberately not fail-fast validated here — the
	// value space is the dynamic role registry, which the config layer
	// cannot see — so a configured-but-missing or delegate-only name
	// warns and falls back to "build" at session wiring time (OpenCode
	// semantics), mirroring how a broken role file warns rather than
	// bricks startup.
	Agent string `yaml:"agent"`
	// CompactionModel summarizes old context when compaction runs. An
	// unset value means compaction runs on the main model, which is both
	// slower and worse at summarizing; a warning fires at resolution.
	CompactionModel string `yaml:"compaction_model"`
	// IntentSteerAfter / IntentHaltAfter tune the intent-repetition
	// detector: steer after N consecutive same-plan turns, halt at N.
	// Zero uses 3 / 8.
	IntentSteerAfter int    `yaml:"intent_steer_after"`
	IntentHaltAfter  int    `yaml:"intent_halt_after"`
	MaxLoopCycles    int    `yaml:"max_iterations"`
	MaxToolTurns     int    `yaml:"max_turns"`      // soft cap on tool-using turns; 0 = off
	ContextWindow    int    `yaml:"context_window"` // max context window; resolved window from model is capped by this value
	Approval         string `yaml:"approval"`
	MCPApproval      string `yaml:"mcp_approval"` // approval policy for MCP-served tools: ask (default), allow, deny
	// Mode is the session's default mode axis: whether sessions may mutate
	// the workspace. "full" (the default, and the empty value) allows
	// mutation; "read-only" withholds the mutating tools. Independent of
	// the persona: any persona can run in either mode, and the mode can be
	// switched mid-session (ACP session/set_mode, the mode config option).
	Mode         string `yaml:"mode"`
	WorkspaceAsk bool   `yaml:"workspace_ask"` // prompt before denying out-of-workspace access (with --workspace)
	// WorkspaceDenyPatterns are globs denied even inside the workspace
	// (with --workspace). When unset, a built-in secret-file default
	// applies (.env, *.pem, private keys). Set explicitly to override,
	// or to an empty list []... to disable.
	WorkspaceDenyPatterns []string `yaml:"workspace_deny_patterns"`
	MaxInlineToolsPerTurn int      `yaml:"max_inline_tools_per_turn"` // 0 = unlimited
	EstimateFactor        float64  `yaml:"estimate_factor"`           // 0 = default (1.3)

	// IdleWakeTurns allows an interactive session to start a turn when an
	// armed watch fires while it is idle. Unset or true = allow; false =
	// queue the digest as a follow-up instead. The tool belt remains the
	// hard off switch for the wait/watch tools themselves.
	IdleWakeTurns *bool `yaml:"idle_wake_turns"`

	// Tools is the main session's tool belt: when set, only these tools
	// are registered, and every other tool is left out of the request's
	// schema list. Empty means every registered tool (the default). The
	// belt is a per-call prompt cost — an unused tool still ships its
	// schema on every request — so a lane that only needs a few tools can
	// name them (yaah-w8x). The session is told which tools are absent so
	// it does not call them.
	Tools []string `yaml:"tools"`

	// Permissions is the global permission ruleset (parity W5): ordered
	// per-tool allow/allow_prefix/deny/ask rules, evaluated last-match-wins.
	// Resources are globs except for bash allow_prefix literal command
	// prefixes. It applies to every agent; a session persona's
	// own rules are appended after it, so the persona wins on overlap.
	// Parsed by the permissionrules package — an unknown effect fails the
	// config load (config-level floors are hard-validated, unlike role
	// files which only warn). The rules refine within the tool belt and
	// can never widen it; the mode axis (read-only) stays an
	// unbypassable floor above them.
	Permissions permissionrules.Rules `yaml:"permissions"`

	// Compaction controls context summarisation behaviour.
	CompactionThreshold    float64 `yaml:"compaction_threshold"`     // fraction of ContextWindow; 0 = 0.5
	RawCompactionThreshold float64 `yaml:"raw_compaction_threshold"` // fraction ignoring cache; 0 = 0.5
	CompactMaxMessages     int     `yaml:"compact_max_messages"`     // force compaction above N messages; 0 = off

	// Loop detection governs when the agent halts on repeated tool calls.
	LoopDetectCount  int `yaml:"loop_detect_count"`  // identical calls to trigger halt; 0 = default (5)
	LoopDetectWindow int `yaml:"loop_detect_window"` // sliding window size; 0 = default (10)

	// Evidence guard steers or halts when exploration stops producing new
	// evidence (repeated calls, unchanged re-reads). Nudge 0 = default (6),
	// negative = disabled; halt 0 = disabled.
	EvidenceGuardNudge int `yaml:"evidence_guard_nudge"`
	EvidenceGuardHalt  int `yaml:"evidence_guard_halt"`

	// Provider resilience: retry on transient errors with backoff.
	MaxRetries       int `yaml:"max_retries"`        // 0 = no retries (default)
	RetryBackoffSecs int `yaml:"retry_backoff_secs"` // seconds; 0 = default (1)

	// Concurrency and caching toggles.
	MaxToolConcurrency int  `yaml:"max_tool_concurrency"`    // concurrent tool goroutines; 0 = unlimited
	PromptCaching      bool `yaml:"prompt_caching"`          // inject Anthropic cache-control breakpoints
	ReasoningProtect   int  `yaml:"reasoning_protect_turns"` // preserve reasoning in recent N turns; 0 = default (2)
	WrapUpThreshold    int  `yaml:"wrap_up_turns"`           // inject a wrap-up notice this many turns before the cap; 0 = default (1), negative = off

	// Tool result truncation caps.
	ToolResultMaxLines int `yaml:"tool_result_max_lines"` // 0 = default (500)
	ToolResultMaxBytes int `yaml:"tool_result_max_bytes"` // 0 = default (20480)

	// Soft-prune tuning (yaah-waxn.3). The pressure fraction gates the whole
	// pass on how full the context is; the other three tune what it takes.
	PruneProtectTokens    int     `yaml:"prune_protect_tokens"`    // recent tool tokens shielded; 0 = default (20000)
	PruneMinReclaim       int     `yaml:"prune_min_reclaim"`       // min net tokens to commit a prune; 0 = default (500)
	PruneMinTurns         int     `yaml:"prune_min_turns"`         // recent turns always kept; 0 = default (2)
	PrunePressureFraction float64 `yaml:"prune_pressure_fraction"` // share of context_window before pruning is considered; 0 = default (0.35), negative = gate disabled

	// Consolidation "nudge" (docs/compaction-as-sleep.md §7): fire the
	// consolidate middleware every N turns or every N tool results so the
	// loop consolidates durable state to long-term memory out-of-band.
	// Both 0 = disabled (default).
	ConsolidateTurnsInterval int `yaml:"consolidate_turns_interval"`
	ConsolidateItersInterval int `yaml:"consolidate_iters_interval"`

	// ConsolidateDeepEvery throttles the expensive deep-sleep fork: run the
	// consolidator sub-agent on every Nth nudge, and take the cheap "light
	// sleep" path (skip the fork; conversation pruning/compaction already
	// reclaim cheaply elsewhere) on the nudges in between. 0 or 1 = every
	// nudge is deep (the default).
	ConsolidateDeepEvery int `yaml:"consolidate_deep_every"`

	// Directives are session-level policy statements injected into the
	// top-level agent's system prompt, immediately after the identity
	// block. Sub-agents do NOT inherit these; they receive per-role
	// directives via SubAgentConfig.Roles[name].Directives instead.
	Directives []string `yaml:"directives"`

	// GoatherdTracePath is the file path of the Goatherd trace store.
	// Tracing is integral: sub-agent tool calls are always recorded, the
	// scope_ops tool is registered, and per-turn checkpointing is
	// available to roles that opt in (`turn_checkpoints`). Empty resolves to the
	// default trace store under the yaah home — see TracePath.
	//
	// DEPRECATED flat form of GoatherdTrace.DSN for the SQLite backend: it
	// still resolves exactly as before (TraceStore falls back to it
	// when the stanza carries no DSN), but new configuration uses
	// goatherd_trace.{backend,dsn}. See GoatherdTrace.
	GoatherdTracePath string `yaml:"goatherd_trace_path"`

	// GoatherdTrace configures where traces live — the storage backend
	// and its data source. The zero value is the default: an SQLite file
	// under the yaah home (TracePath). Backend "postgres" moves the trace
	// ledger to a PostgreSQL server; dsn is then a connection URL and is
	// required. The record and context id spaces do not depend on the
	// backend, but a store's contents do not migrate automatically — use
	// a deliberate export/import to move sessions between backends.
	GoatherdTrace struct {
		// Backend is "sqlite" (default) or "postgres".
		Backend string `yaml:"backend"`
		// DSN is the backend data source name. For SQLite it is a file
		// path (empty falls back to goatherd_trace_path, then the yaah
		// home default); for PostgreSQL it is a connection URL and is
		// required.
		DSN string `yaml:"dsn"`
	} `yaml:"goatherd_trace"`

	// Janitor configures the dispatch-residue reclaimer (`yaah janitor`).
	// The zero value reclaims only the always-safe scratch; worktree
	// reclamation is opt-in via the age threshold — the human-review
	// window a landed delta deserves before its shadow is swept.
	Janitor struct {
		// SettledWorktreeAge is how long a settled worktree must be
		// untouched before `janitor run` reclaims it (a duration, e.g.
		// "168h"). Empty disables worktree reclamation — only scratch is
		// swept, which is safe unconditionally.
		SettledWorktreeAge string `yaml:"settled_worktree_age"`
	} `yaml:"janitor"`

	// Supervisor configures the advisory supervision rules engine
	// (adoption plan B1). It is not gated on tracing: tracing is always
	// on.
	Supervisor SupervisorConfig `yaml:"supervisor"`

	// SupervisorHaltRoot is the DEPRECATED flat form of
	// Supervisor.HaltRoot (it shipped with the A3 halt bridge before
	// the plan §7 stanza existed). HaltRootEnabled resolves it: the
	// stanza's explicit value wins, unset falls back to this key, so
	// existing configurations keep gating the same switch. New
	// configuration uses supervisor.halt_root.
	SupervisorHaltRoot bool `yaml:"supervisor_halt_root"`

	// RetainedRepoPath is the git repository sub-agent worktrees are cut from,
	// and the repository per-turn checkpoints operate on. Empty (unset)
	// defaults to the working directory at execution time.
	RetainedRepoPath string `yaml:"retained_repo_path"`

	// RetainedWorktreeRoot is the parent directory for sub-agent worktrees.
	// Empty (unset) uses a ".yaah/goatherd-worktrees" directory inside the
	// repository working tree (project-local).
	RetainedWorktreeRoot string `yaml:"retained_worktree_root"`

	// RetainedWorktreeBootstrap is a shell command run inside each sub-agent
	// worktree after it is created. A git worktree checks out tracked files
	// only, so a repo whose build needs gitignored artifacts (node_modules,
	// build caches, .env) must recreate them here, for example "npm ci".
	RetainedWorktreeBootstrap string `yaml:"retained_worktree_bootstrap"`

	// WorkUnits configures the isolated root worktree a session's subagent
	// proposals are cut from. Enabling it binds retained dispatches to that
	// root instead of the process cwd's repository.
	WorkUnits WorkUnitsConfig `yaml:"work_units"`

	// TurnCheckpointMax caps live turn checkpoints per sub-agent run;
	// the oldest are pruned when the cap is reached. 0 = unlimited.
	// (Per-turn checkpointing itself is enabled per role via
	// subagent.roles.<name>.turn_checkpoints.)
	TurnCheckpointMax int `yaml:"turn_checkpoint_max"`

	// MaxTurnRestores caps turn-level restores per sub-agent run so a
	// deterministically failing turn cannot rewind forever. 0 = default (3).
	MaxTurnRestores int `yaml:"max_turn_restores"`
}

// IdleWakeTurnsEnabled reports whether an interactive session may start a
// turn when an armed watch fires while it is idle. Unset means enabled: the
// wait/watch tools are opt-in, and the tool belt is the hard off switch.
func (d Defaults) IdleWakeTurnsEnabled() bool {
	return d.IdleWakeTurns == nil || *d.IdleWakeTurns
}

// Hooks holds configuration for external integrations via JSONL hook events.
type Hooks struct {
	Dir string `yaml:"dir"` // directory for JSONL hook event files
}

// FallbackConfig configures the fallback provider/model used when the
// primary provider returns auth, billing, or rate-limit errors.
type FallbackConfig struct {
	Provider string `yaml:"provider"`
	Model    string `yaml:"model"`
}

// AgentConfig holds all agent-related configuration.
type AgentConfig struct {
	Default      Defaults            `yaml:"default"`
	Fallback     FallbackConfig      `yaml:"fallback"`
	SubAgent     SubAgentConfig      `yaml:"subagent"`
	QualityGates map[string][]string `yaml:"quality_gates"` // role → validator roles dispatched after completion

	// Path is a PATH-list-separated list of directories (the separator is
	// os.PathListSeparator: `:` on Unix, `;` on Windows) prepended to the
	// process PATH at startup, so the main agent's tools and every
	// sub-agent's tools inherit it. Each segment may begin with `~/` or
	// `$HOME/` (expanded like other path fields); empty segments are
	// dropped by the load-time normalization. Empty leaves PATH unchanged.
	// Prepending is idempotent, so a directory already on PATH is never
	// duplicated. Intended for toolchain dirs (Homebrew, ~/go/bin, fnm)
	// that a Finder/launchd-launched process does not otherwise see.
	Path string `yaml:"path"`
}

// SubAgentConfig configures the task tool's sub-agent lifecycle:
// nesting depth, concurrency, default timeout, provider/model, and
// per-role overrides. When provider and model are unset, sub-agents
// inherit the planner's provider and model.
type SubAgentConfig struct {
	// Provider selects which provider sub-agents use (default: main provider).
	Provider string `yaml:"provider"`

	// Model selects which model sub-agents use (default: main model).
	Model string `yaml:"model"`

	// MaxConcurrency caps simultaneous task tool calls per iteration.
	// 0 means unlimited.
	MaxConcurrency int `yaml:"max_concurrency"`

	// DefaultTimeout is applied when a task call supplies no timeout
	// and the role profile has none. Seconds. 0 means no timeout.
	// Slow local models can take 30s+ for a trivial completion, so tune
	// per-role timeouts (role file or roles.<role>.timeout) for them
	// rather than raising this global default (#319).
	DefaultTimeout int `yaml:"default_timeout"`

	// StuckChildTimeout is the duration without a heartbeat before a
	// sub-agent is declared stuck and force-cancelled. The timer resets
	// on every iteration (heartbeat), so this is a per-iteration liveness
	// guard, not a total budget. Seconds. 0 disables.
	StuckChildTimeout int `yaml:"stuck_child_timeout"`

	// DefaultMaxTurns is the fallback soft turn cap when no role-specific
	// override is set. 0 means unlimited (off).
	DefaultMaxToolTurns int `yaml:"default_max_turns"`

	// DefaultMinToolTurns is the global floor for tool-using turns: no
	// per-call override or role budget may drop below it. 0 means no
	// floor.
	DefaultMinToolTurns int `yaml:"default_min_turns"`

	// JSONMode enables structured output via response_format json_object.
	// Individual roles may override with their own json_mode setting.
	JSONMode bool `yaml:"json_mode"`

	// OutputLimit caps the final synthesized result from a sub-agent in
	// bytes before it reaches the orchestrator. 0 means unlimited.
	OutputLimit int `yaml:"output_limit"`

	// Containment selects the syscall jail for workdir sub-agent dispatches
	// (Plan 7). "" / "auto" (the default) jail on the platform backend (Landlock
	// on Linux, Seatbelt on macOS, winacl on Windows) and fall back to
	// advisory elsewhere; "off"
	// (or "none"/"advisory") leaves the host path; "paddock" (alias "jail")
	// fails closed when the host cannot
	// jail. The orchestrator's own commands are never jailed either way, only a
	// dispatched sub-agent's.
	//
	// A confined dispatch cannot run git WRITE commands (add/commit/stash): it
	// works in a `git worktree`, whose index and object store live in the
	// original repository, outside the jail's sole writable root. Read-only git
	// is unaffected, and nothing is lost — the sub-agent prepares changes and
	// the orchestrator commits when it settles the proposal. A denied write says
	// so (see internal/tools/substrate/workspace.go ConfinementHint), and the sub-agent's
	// prompt states the rule up front.
	//
	// A confined dispatch also records the resolved placement (paddock vs
	// advisory, the backend, whether the jail was really established, the
	// writable root) on the sub-agent's trace.
	Containment string `yaml:"containment"`

	// Network selects the confined dispatch's egress posture (Plan 7 Phase 3,
	// alongside Containment). "allow_all" (the default) leaves the network
	// ungoverned; "deny_all" refuses TCP egress entirely; "broker" pins egress
	// to the session's egress broker, which admits only NetworkHosts — so a
	// sub-agent can reach an allowlisted host and nothing else.
	//
	// The two restrictive modes need network-rule support (Linux: Landlock ABI
	// >= 4; winacl has no network axis and refuses them). Where the
	// host cannot enforce them the dispatch FAILS rather than silently running
	// with open egress — a policy that cannot be applied is not applied quietly.
	// Only confined dispatches are governed: with Containment off there is no
	// jail to put the rule in, and the config is reported as unenforced.
	Network string `yaml:"network"`

	// NetworkHosts is the broker's allowlist (exact host names), used only when
	// Network is "broker". Empty means the broker admits nothing, so "broker"
	// with no hosts is a deny-all that still runs the broker.
	NetworkHosts []string `yaml:"network_hosts"`

	// Mode selects the dispatch lane (Plan 7 Phase 2). "retained" (the default)
	// runs each sub-agent in an isolated worktree and returns a sealed proposal
	// the orchestrator settles with the proposal tool; nothing touches the
	// working tree until then. "shared" keeps the older direct-to-host lane.
	Mode string `yaml:"mode"`

	// Coop switches on the worker-to-worker relay for this session (yaah-cny5,
	// the CooperBench coop arm): the session owns an in-process bus, and a
	// dispatch whose role names `relay` in its tool list joins it and can post
	// notes to, and read notes from, the other workers of the same session.
	//
	// False — the default — is today's posture: no bus, no relay tool, no
	// address in any prompt. Delivery is pull-based (a note arrives only as the
	// result of the recipient's own inbox call), so a relay never changes a
	// worker's context on its own; that is what keeps the supervision track's
	// non-perturbation property true. Bench infrastructure for sub-agents, not a
	// chat integration: the relay is never on the orchestrator's own surface,
	// and it carries text between dispatches only.
	Coop bool `yaml:"coop"`

	// World selects the dispatch world (yaah-ihfh.3). "auto" (the default)
	// takes a per-dispatch container when one is available and steps down to a
	// worktree when it is not, recording every degradation. "container" fails
	// closed; "worktree" never uses a container. Orthogonal to Mode (whether
	// the dispatch is settled), Containment (what bounds it), and Network.
	World string `yaml:"world"`

	// Grants narrows the dispatch world's write authority (yaah-ihfh.2):
	// an ordered set of world-relative roots, each read-only or read-write.
	// Empty means the whole world is writable (the legacy single root).
	// Roots must be disjoint; a read-only root is declared but not writable.
	Grants []GrantConfig `yaml:"grants"`

	// Retry configures the dispatch-boundary retry policy (yaah-dgkh): how
	// many attempts one dispatch may take, the backoff between them, and the
	// failure classes eligible for a re-run. The zero value is one attempt —
	// no retry — so an absent stanza changes nothing. A role may override it
	// with roles.<role>.retry.
	Retry RetryConfig `yaml:"retry"`

	// Roles holds per-role overrides keyed by role name, including the
	// built-in review specialists ("functional-reviewer",
	// "maintainability-reviewer", "interface-impact-reviewer",
	// "meta-reviewer").
	Roles map[string]RoleConfig `yaml:"roles"`

	// ACPAgents names external ACP agents that roles may dispatch to with
	// backend: acp. The agent is launched as a child process and driven over
	// stdio; its own credentials and configuration stay with that agent.
	ACPAgents map[string]ACPAgentConfig `yaml:"acp_agents,omitempty"`
}

// ACPAgentConfig describes one external ACP agent executable.
type ACPAgentConfig struct {
	Command string   `yaml:"command"`
	Args    []string `yaml:"args,omitempty"`
	Env     []string `yaml:"env,omitempty"`
	Cwd     string   `yaml:"cwd,omitempty"`

	// AutoApprove answers the agent's permission requests with allow_once
	// without asking the session's approval policy. Default off: the agent
	// runs unsandboxed by yaah's tool layer, so granting this is an
	// explicit per-agent trust decision. allow_always is never selected
	// from configuration.
	AutoApprove bool `yaml:"auto_approve,omitempty"`
}

// GrantConfig is one declared root inside a dispatch world.
type GrantConfig struct {
	// Path is relative to the dispatch world root (the worktree). Absolute
	// paths, "." , and ".." segments are refused.
	Path string `yaml:"path"`
	// Access is "readwrite" (the root becomes writable) or "readonly"
	// (declared, but writes under it are refused).
	Access string `yaml:"access"`
}

// RoleConfig overrides a single role's default timeout, iteration cap,
// turn cap, provider, model, concurrency, output format, directives, and
// per-turn checkpointing (`turn_checkpoints`).
type RoleConfig struct {
	Timeout           int      `yaml:"timeout"`             // seconds; 0 = use role default
	MaxLoopCycles     int      `yaml:"max_iterations"`      // 0 = use role default
	MinLoopCycles     int      `yaml:"min_iterations"`      // iteration floor; 0 = none
	MaxToolTurns      int      `yaml:"max_turns"`           // soft turn cap; 0 = use role default
	MinToolTurns      int      `yaml:"min_turns"`           // turn floor; 0 = none
	JSONMode          bool     `yaml:"json_mode"`           // structured output toggle
	ContextWindow     int      `yaml:"context_window"`      // 0 = inherit halved parent default
	OutputLimit       int      `yaml:"output_limit"`        // bytes; 0 = use config default
	Provider          string   `yaml:"provider"`            // per-role provider override; "" = inherit
	Model             string   `yaml:"model"`               // per-role model override; "" = inherit
	MaxConcurrency    int      `yaml:"max_concurrency"`     // per-role max sub-agent spawns; 0 = use config default
	StuckChildTimeout int      `yaml:"stuck_child_timeout"` // seconds; 0 = use global default
	Directives        []string `yaml:"directives"`          // injected into this role's sub-agent prompt; empty = none

	// World overrides the dispatch world for this role (auto | worktree |
	// container); empty inherits agents.subagent.world.
	World string `yaml:"world"`

	// Retry overrides the dispatch-boundary retry policy for this role
	// (yaah-dgkh). nil inherits agents.subagent.retry; a present stanza is the
	// whole policy for the role (it does not merge field by field), so a role
	// can tighten a global `max_attempts: 3` back to 1.
	Retry *RetryConfig `yaml:"retry"`

	// Grants overrides the sub-agent grant set for this role; empty inherits
	// agents.subagent.grants.
	Grants []GrantConfig `yaml:"grants"`

	// TurnCheckpoints enables per-turn checkpoint/restore inside this
	// role's sub-agent loop. Default false. Only meaningful where a shared
	// goatherd scope manager is configured.
	TurnCheckpoints bool `yaml:"turn_checkpoints"`

	// AllowCommands is this role's allowlist for the blocking sub-agent
	// shell guard (supervisor.rules.destructive_guard): patterns matched
	// in full against the raw command, `*`/`?` globs, e.g. "git status*".
	// Nil inherits the role file's `allow_commands`, then the global
	// supervisor default; an explicit empty list stays deny-all (a shell
	// can execute anything a pattern matcher cannot see).
	AllowCommands []string `yaml:"allow_commands"`

	// Backend selects the dispatch backend: empty or "loop" runs yaah's
	// in-process agent loop; "acp" runs an external agent named by ACPAgent.
	Backend string `yaml:"backend,omitempty"`

	// ACPAgent names the entry in agents.subagent.acp_agents when Backend
	// is "acp".
	ACPAgent string `yaml:"acp_agent,omitempty"`
}

// MCPServerConfig holds the configuration for a single MCP server,
// mirroring the fields of mcp.Manifest with yaml tags for config.yaml.
type MCPServerConfig struct {
	Command   string            `yaml:"command,omitempty"`
	Args      []string          `yaml:"args,omitempty"`
	Env       map[string]string `yaml:"env,omitempty"`
	URL       string            `yaml:"url,omitempty"`
	Transport string            `yaml:"transport,omitempty"` // "stdio" (default) or "http"
	Framing   string            `yaml:"framing,omitempty"`   // stdio only: "" (auto), "newline", "framed"
	Headers   map[string]string `yaml:"headers,omitempty"`   // HTTP transport only
}

// Resolve returns a copy of the MCP server config with ${VAR} references
// in its connection fields substituted from the environment, mirroring
// Provider.Resolve: Load keeps the raw references so the config file
// round-trips, and the consumer resolves at use time. Without this the
// literal `${VAR}` reaches the wire — an `Authorization: Bearer
// ${GITHUB_TOKEN}` header is rejected by the server and the server never
// registers its tools.
//
// Map values are substituted; keys are not. An env var name or a header
// name is structure, not data, and templating it would silently rename
// what the child process or server receives.
func (m MCPServerConfig) Resolve() MCPServerConfig {
	out := m
	out.Command = SubstituteEnv(m.Command)
	out.URL = SubstituteEnv(m.URL)
	if len(m.Args) > 0 {
		out.Args = make([]string, len(m.Args))
		for i, arg := range m.Args {
			out.Args[i] = SubstituteEnv(arg)
		}
	}
	if len(m.Env) > 0 {
		out.Env = make(map[string]string, len(m.Env))
		for k, v := range m.Env {
			out.Env[k] = SubstituteEnv(v)
		}
	}
	if len(m.Headers) > 0 {
		out.Headers = make(map[string]string, len(m.Headers))
		for k, v := range m.Headers {
			out.Headers[k] = SubstituteEnv(v)
		}
	}
	return out
}

// Config is the full yaah configuration loaded from ~/.yaah/config.yaml.
type Config struct {
	Providers     map[string]Provider        `yaml:"providers"`
	Agent         AgentConfig                `yaml:"agents"`
	MCPServers    map[string]MCPServerConfig `yaml:"mcp_servers"`
	Hooks         Hooks                      `yaml:"hooks"`
	Editor        string                     `yaml:"editor"`
	Observability ObservabilityConfig        `yaml:"observability"`
	Embedding     EmbeddingConfig            `yaml:"embedding"`
	Workspace     WorkspaceConfig            `yaml:"workspace"`
	Review        ReviewConfig               `yaml:"review"`

	// UI holds the terminal UI's persisted display preferences (`ui:` in
	// config.yaml). The TUI writes them itself when the user changes one —
	// today the transcript zoom level — so the next launch opens at the same
	// detail (SetUIZoom).
	UI UIConfig `yaml:"ui"`

	// Theme selects the TUI colour theme: a builtin name ("dark" or "light")
	// or a file base name under ~/.yaah/themes (e.g. "aurora" loads
	// ~/.yaah/themes/aurora.yml). Empty uses the environment-detected default.
	// Resolved by the TUI at startup, not here — a bad theme fails the TUI
	// launch and never blocks a non-TUI command.
	Theme string `yaml:"theme"`

	// ExplicitDefaultBudget mirrors the agents.default budget keys the
	// config file set explicitly (yaah-21uk.8). Not a file key: the
	// decode above merges the file into the shipped defaults, which
	// erases exactly this distinction, so Load re-captures the raw
	// values from the bytes. Persona budget resolution (cmd/yaah
	// resolveOrchestratorBudget) needs it — an explicit agents.default
	// value must win over a persona file's, while an unset key lets
	// the persona file fill the gap. The zero value (nothing explicit)
	// is also what a hand-built Config carries, so test sessions
	// resolve today's limits unchanged.
	ExplicitDefaultBudget ExplicitDefaultBudget `yaml:"-"`
}

// Embedding backends supported by EmbeddingConfig.Backend.
const (
	// EmbeddingBackendHTTP (default) calls an OpenAI-compatible
	// /v1/embeddings endpoint.
	EmbeddingBackendHTTP = "http"
	// EmbeddingBackendGGUF embeds in-process from a local GGUF model via
	// yzma's prebuilt llama.cpp bindings (no daemon, no cgo).
	EmbeddingBackendGGUF = "gguf"
)

// EmbeddingConfig configures semantic memory search via an embedding model.
type EmbeddingConfig struct {
	// Backend selects the embedder: "http" (default) or "gguf".
	Backend string `yaml:"backend"`

	// Provider is the provider name (key in the providers map) whose
	// base URL hosts the embeddings endpoint. When empty, semantic
	// search is disabled. Only used by the http backend.
	Provider string `yaml:"provider"`

	// Model is the embedding model name sent to the /v1/embeddings
	// endpoint. Required when Provider is set. Only used by the http
	// backend.
	Model string `yaml:"model"`

	// ModelPath is the GGUF model file for the gguf backend (e.g. a
	// nomic-embed GGUF under ~/.lmstudio/models). Required for gguf.
	ModelPath string `yaml:"model_path"`

	// LibPath is the prebuilt llama.cpp shared library the gguf backend
	// loads via yzma (e.g. libllama.so). Empty uses the loader default.
	LibPath string `yaml:"lib_path"`

	// QueryPrefix and DocumentPrefix are the asymmetric prefixes applied
	// for nomic-style models: "search_query: " and "search_document: ".
	// Applied by both the gguf and http backends. Empty for symmetric
	// models.
	QueryPrefix    string `yaml:"query_prefix"`
	DocumentPrefix string `yaml:"document_prefix"`
}

// ObservabilityConfig holds OpenTelemetry tracing and metrics settings.
type ObservabilityConfig struct {
	Otel OtelConfig `yaml:"otel"`
}

// OtelConfig controls the OpenTelemetry OTLP exporter.
type OtelConfig struct {
	Enabled     bool   `yaml:"enabled"`      // must be true to activate
	Endpoint    string `yaml:"endpoint"`     // OTLP/HTTP endpoint (e.g. "localhost:4318")
	ServiceName string `yaml:"service_name"` // displayed in the tracing UI
	Traces      bool   `yaml:"traces"`       // enable trace spans
	Metrics     bool   `yaml:"metrics"`      // enable OTLP metrics
	// Verbose enables detailed span attributes/events: full model content,
	// reasoning, tool-call arguments, and conversation context. Off by
	// default to keep Jaeger payloads light; turn on when diagnosing
	// agent-loop behaviour. Only effective when Enabled is true.
	Verbose bool `yaml:"verbose"`
}

// defaultConfig returns the built-in defaults used when no config file exists.
func defaultConfig() *Config {
	return &Config{
		Agent: AgentConfig{
			Default: Defaults{
				Model:                  "deepseek/deepseek-v4-pro",
				CompactionModel:        "deepseek/deepseek-v4-flash",
				MaxLoopCycles:          50,
				ContextWindow:          1048576,
				Approval:               "ask",
				MCPApproval:            "ask",
				CompactionThreshold:    0.5,
				RawCompactionThreshold: 0.5,
				LoopDetectCount:        5,
				LoopDetectWindow:       10,
				EvidenceGuardNudge:     6,
				RetryBackoffSecs:       1,
				ReasoningProtect:       2,
				WorkUnits:              WorkUnitsConfig{Root: DefaultWorkUnitsRoot},
			},
			SubAgent: SubAgentConfig{
				MaxConcurrency:    3,
				StuckChildTimeout: 60,
				OutputLimit:       51200,
			},
		},
		Workspace: WorkspaceConfig{
			Backend: BackendLocal,
			Root:    "/workspace",
		},
		Review: ReviewConfig{
			PassesPerRound: DefaultReviewPassesPerRound,
		},
		UI: UIConfig{
			// Zoom 1 (summary) is the ladder's default rung: the pre-ladder
			// rendering with one deliberate exception, reasoning is detail
			// content (internal/tui/colors.DefaultLevel). Seeded here, not left
			// to the zero value, because 0 is the real "output" rung.
			Zoom: 1,
		},
		Observability: ObservabilityConfig{
			Otel: OtelConfig{
				Enabled:     false,
				Endpoint:    "localhost:4318",
				ServiceName: "yaah",
				Traces:      true,
				Metrics:     false,
				Verbose:     false,
			},
		},
	}
}

// envVarRe matches ${VAR_NAME} patterns for env substitution.
var envVarRe = regexp.MustCompile(`\$\{([A-Z_][A-Z0-9_]*)\}`)

// SubstituteEnv replaces ${VAR} patterns with the corresponding env var.
func SubstituteEnv(s string) string {
	return envVarRe.ReplaceAllStringFunc(s, func(match string) string {
		varName := match[2 : len(match)-1] // strip ${ and }
		return os.Getenv(varName)
	})
}

// Resolve returns a copy of the Provider with ${VAR} references
// in APIKey, BaseURL, and OAuth fields substituted by environment variables.
func Resolve(p Provider) Provider {
	return Provider{
		API:             p.API,
		Auth:            p.Auth,
		BaseURL:         SubstituteEnv(p.BaseURL),
		APIKey:          SubstituteEnv(p.APIKey),
		Name:            p.Name,
		Models:          p.Models,
		TimeoutSeconds:  p.TimeoutSeconds,
		Headers:         p.Headers,
		MaxTokens:       p.MaxTokens,
		MaxInflight:     p.MaxInflight,
		ReasoningReplay: p.ReasoningReplay,

		SupportsCacheControl: p.SupportsCacheControl,
		OAuthClientID:        SubstituteEnv(p.OAuthClientID),
		OAuthScope:           SubstituteEnv(p.OAuthScope),
		OAuthDomain:          SubstituteEnv(p.OAuthDomain),
	}
}

// Load reads the config file from ConfigPath(). If the file doesn't exist,
// it returns a Config populated with built-in defaults. Environment variable
// references in the form ${VAR_NAME} are substituted after parsing.
func Load() (*Config, error) {
	return load(true)
}

// LoadSilent performs the same read, decode, validation, and normalization as
// Load, but suppresses the advisory warnings the load would otherwise log:
// the unknown-key, retired-key, and legacy-key notices. It is for callers
// that load the config ahead of the command's own load (the agents.path
// pre-run), so a warning is reported once rather than twice. Errors are
// unchanged.
func LoadSilent() (*Config, error) {
	return load(false)
}

// load is the shared body of Load and LoadSilent; warnings controls the
// advisory notices only, never validation.
func load(warnings bool) (*Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return decodeConfig(nil, warnings)
		}
		return nil, fmt.Errorf("cannot read config %s: %w", path, err)
	}
	cfg, err := decodeConfig(data, warnings)
	if err != nil {
		return nil, fmt.Errorf("cannot parse config %s: %w", path, err)
	}
	return cfg, nil
}

// decodeConfig decodes data over the shipped defaults and applies the shared
// validation and normalization pipeline. warnings controls advisory
// unknown/legacy-key notices; validation is identical in both modes so an
// editor candidate cannot drift from startup behavior. It performs no I/O.
func decodeConfig(data []byte, warnings bool) (*Config, error) {
	cfg := defaultConfig()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}

	// The agents.default budget keys were just flattened: the decode
	// above merged them into the shipped defaults, so an explicit
	// max_iterations: 50 is now indistinguishable from the default 50.
	// Re-capture the raw values (yaah-21uk.8) before anything consumes
	// the config.
	cfg.ExplicitDefaultBudget = captureExplicitDefaultBudget(data)

	if warnings {
		// The `tui:` stanza was removed with the bubbletea TUI (2026-08-21);
		// warn once so upgraded configs know the key is dead.
		var rawKeys map[string]yaml.Node
		if err := yaml.Unmarshal(data, &rawKeys); err == nil {
			if _, ok := rawKeys["tui"]; ok {
				slog.Warn("config key `tui:` is no longer used; adjust transcript detail inside the TUI with :zoom")
			}
		}
		warnUnknownConfigKeys(data)
		warnRetiredPermissionRules(cfg.Agent.Default.Permissions)
	}

	if cfg.Hooks.Dir != "" {
		cfg.Hooks.Dir = expandHomeDir(cfg.Hooks.Dir)
	}

	if warnings {
		// `small_model` was renamed to `compaction_model` (yaah-v378.4);
		// warn so an upgraded config knows the old key is ignored and
		// context compaction fell back to the main model.
		var legacySmallModel struct {
			Agents struct {
				Default struct {
					SmallModel *string `yaml:"small_model"`
				} `yaml:"default"`
			} `yaml:"agents"`
		}
		if err := yaml.Unmarshal(data, &legacySmallModel); err == nil && legacySmallModel.Agents.Default.SmallModel != nil {
			slog.Warn("config key `agents.default.small_model` was renamed to `compaction_model`; the old key is ignored — compaction uses the default compaction_model unless you set `compaction_model` explicitly")
		}
	}

	// The intent-loop knobs must be coherent: both non-negative (0 =
	// default) and, when both are set, a halt after the steer.
	if cfg.Agent.Default.IntentSteerAfter < 0 || cfg.Agent.Default.IntentHaltAfter < 0 {
		return nil, fmt.Errorf("agents.default.intent_steer_after / intent_halt_after must not be negative")
	}
	// Both knobs fall back to the middleware defaults (3 / 8) when unset;
	// validate the EFFECTIVE pair so neither a low halt nor a high steer can
	// slip through and be silently clamped later.
	steer := cfg.Agent.Default.IntentSteerAfter
	if steer <= 0 {
		steer = DefaultIntentSteerAfter
	}
	halt := cfg.Agent.Default.IntentHaltAfter
	if halt <= 0 {
		halt = DefaultIntentHaltAfter
	}
	if halt <= steer {
		return nil, fmt.Errorf("agents.default.intent_halt_after (%d) must be greater than intent_steer_after (%d)", halt, steer)
	}

	// reasoning_replay must name one of the three strategies; anything
	// else would silently degrade to the default at replay time.
	for name, p := range cfg.Providers {
		switch strings.ToLower(strings.TrimSpace(p.ReasoningReplay)) {
		case "", "auto", "text", "omit":
		default:
			return nil, fmt.Errorf("provider %s: reasoning_replay must be one of auto, text, omit (got %q)", name, p.ReasoningReplay)
		}
	}

	if cfg.Agent.Default.GoatherdTracePath != "" {
		cfg.Agent.Default.GoatherdTracePath = expandHomeDir(cfg.Agent.Default.GoatherdTracePath)
	}
	if cfg.Agent.Default.GoatherdTrace.DSN != "" {
		cfg.Agent.Default.GoatherdTrace.DSN = expandHomeDir(cfg.Agent.Default.GoatherdTrace.DSN)
	}
	if cfg.Agent.Default.RetainedRepoPath != "" {
		cfg.Agent.Default.RetainedRepoPath = expandHomeDir(cfg.Agent.Default.RetainedRepoPath)
	}
	if cfg.Agent.Default.RetainedWorktreeRoot != "" {
		cfg.Agent.Default.RetainedWorktreeRoot = expandHomeDir(cfg.Agent.Default.RetainedWorktreeRoot)
	}
	if cfg.Agent.Path != "" {
		cfg.Agent.Path = expandPathList(cfg.Agent.Path)
	}
	if cfg.Embedding.ModelPath != "" {
		cfg.Embedding.ModelPath = expandHomeDir(cfg.Embedding.ModelPath)
	}
	if cfg.Embedding.LibPath != "" {
		cfg.Embedding.LibPath = expandHomeDir(cfg.Embedding.LibPath)
	}

	normalizeWorkspace(&cfg.Workspace)
	normalizeWorkUnits(&cfg.Agent.Default.WorkUnits)
	// The persisted zoom level folds into the ladder as it is read (yaah-fhot):
	// a hand-edited number, or a 4 left by a build that still had the fifth
	// rung, becomes the top NAMED rung here rather than travelling further as a
	// level the TUI would have to remember to clamp. Read-side only — the file
	// keeps whatever it holds until the TUI writes a change back.
	cfg.UI.Zoom = ClampUIZoom(cfg.UI.Zoom)

	return cfg, nil
}

// HasOldConfig checks a raw config file for old-style top-level "default:"
// or singular "agent:" keys that need migration to "agents:".
func HasOldConfig(data []byte) bool {
	s := string(data)
	return strings.Contains(s, "\ndefault:") || strings.Contains(s, "\nagent:")
}

// ResolveEditor returns the editor command to use, with this priority:
//  1. cfg.Editor (config file)
//  2. $EDITOR environment variable
//  3. $VISUAL environment variable
//  4. "vi" (hardcoded fallback)
//
// If cfg is nil, only environment variables and the fallback are checked.
func ResolveEditor(cfg *Config) string {
	if cfg != nil && cfg.Editor != "" {
		return cfg.Editor
	}
	if editor := os.Getenv("EDITOR"); editor != "" {
		return editor
	}
	if visual := os.Getenv("VISUAL"); visual != "" {
		return visual
	}
	return "vi"
}

func expandHomeDir(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, err := yaahhome.UserDir()
		if err != nil || home == "" {
			return path
		}
		return filepath.Join(home, path[2:])
	}
	if strings.HasPrefix(path, "$HOME/") {
		home, err := yaahhome.UserDir()
		if err != nil || home == "" {
			return path
		}
		return filepath.Join(home, path[6:])
	}
	return path
}
