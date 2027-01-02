# yaah Architecture

## High-level overview

```
┌──────────────────────────────────────────────────┐
│  CLI (cmd/yaah/)                                 │
│  root_cmd.go / tui.go / repl_loop.go / web.go    │
│  ─────────────                                   │
│  Parses config, wires providers, builds tool     │
│  registry, creates agent.Loop, calls Run()       │
└──────────────────┬───────────────────────────────┘
                   │
┌──────────────────▼───────────────────────────────┐
│  agent.Loop                                      │
│  loop.go / turn.go                               │
│  ─────────────                                   │
│  Manages conversation history, iteration loop,   │
│  tool execution, streaming, context compaction,  │
│  hook events, approval gates.                    │
└──────────────────┬───────────────────────────────┘
                   │
     ┌─────────────┼─────────────┐
     ▼             ▼             ▼
┌─────────┐ ┌──────────┐ ┌──────────────┐
│Provider │ │Tools     │ │Middleware    │
│(LLM)    │ │Registry  │ │Pipeline      │
└─────────┘ └──────────┘ └──────────────┘
```

yaah is structured as a single Go binary. The entry point is `main.go`, which delegates to `cmd/yaah.Execute()` (cobra). The CLI layer (`cmd/yaah/`) wires providers, tools, memory, MCP clients, and creates an `agent.Loop` for each conversation turn. `internal/agent/` contains the loop, middleware pipeline, tool dispatch, streaming, and context management.

### System-level view (retained dispatch)

The sketch above is the in-process loop. This is the same system at deployment
altitude: the orchestrator stays unconfined on the host, sub-agent runs are
retained in isolated worlds, and nothing reaches the parent tree before
settlement.

```mermaid
flowchart TD
  USER(["👤 Human / client<br/>CLI · TUI · web · ACP"])
  ORCH["<b>Orchestrator — host, unconfined</b><br/>provider-driven async streaming loop<br/>+ host-side deterministic workflow scheduler<br/>(not a retained run — D8)"]
  USER -->|"prompt / session"| ORCH

  subgraph Control["Control & observation plane"]
    SUP["Supervision<br/>advisory rules · Batch tick arbiter<br/>supervise tool: steer / redirect / revert<br/>policy: agent loop or headless decider<br/>scope_ops tool: inject / halt / list_scopes"]
    CTRL["Typed control<br/>todos · questions · approvals<br/>session/request_permission"]
    BROKER["Event broker<br/>pubsub.Broker[Event]<br/>→ TUI / REPL / web / ACP"]
  end
  ORCH --- SUP
  ORCH --- CTRL
  ORCH --- BROKER

  subgraph World["Dispatch worlds — retained lane is the default"]
    DEL["delegate / workflow fanout"]
    WT["World: linked git worktree"]
    CT["World: croft container<br/>seccomp · NoNewPrivileges"]
    JAIL["Syscall jail<br/>Landlock / Seatbelt / WinACL"]
    EGRESS["Egress<br/>allow_all / deny_all / broker"]
    DEL --> WT
    DEL --> CT
    WT --> JAIL
    CT --> JAIL
    JAIL --> EGRESS
  end
  ORCH -->|"delegate / subagent"| DEL

  subgraph Run["Retained sub-agent run"]
    RUN1["Sub-agent execution<br/>scratch → .yaah-scratch"]
    CKPT["Per-turn checkpoint/restore<br/>off by default · single-use · max 3<br/>(not a settlement mechanism)"]
    SEAL["Seal() → RetainedOutput<br/>snapshot · diff · metadata · lineage"]
    RUN1 -.-> CKPT
    RUN1 --> SEAL
  end
  WT --> RUN1
  CT --> RUN1

  subgraph Settlement["Proposal envelope + settlement — consume-once"]
    PROP["{status: proposal, diff, files,<br/>next: select · apply · release ·<br/>discard · continue · fork}"]
    DECIDE["Orchestrator or workflow gate decides<br/>(LLM judgment — narrows, does not remove)"]
    HOST["Host working tree<br/>untouched until apply"]
    DROP["Residue → janitor reclaim"]
    PROP --> DECIDE
    DECIDE -->|"select / apply / release"| HOST
    DECIDE -->|"discard"| DROP
    DECIDE -->|"continue / fork (worktree lane only)"| DEL
  end
  SEAL --> PROP
  HOST -.-> ORCH

  subgraph Record["Trace & evidence — goatherd-kernel abi.v0"]
    TRK["Trace ledger: witness chain · frontiers · cuts<br/>SQLite / PostgreSQL<br/>(goatherd-kernel abi.v0)"]
    OBS["Observability<br/>goatherd_trace · OTel"]
    JAN["Janitor<br/>trace-derived residue reclamation"]
    TRK --- OBS
    TRK --- JAN
  end
  DEL -.->|"records"| TRK
  SEAL -.->|"records"| TRK
  DROP -.-> TRK

  classDef host fill:#fff4e6,stroke:#d97706,color:#92400e
  classDef control fill:#e6f4f1,stroke:#187077,color:#187077
  classDef world fill:#eef2ff,stroke:#4f46e5,color:#3730a3
  classDef run fill:#f3e8ff,stroke:#8b5cf6,color:#6d28d9
  classDef settle fill:#ecfdf5,stroke:#16a34a,color:#166534
  classDef record fill:#f3f4f6,stroke:#6b7280,color:#374151
  class USER,ORCH,HOST host
  class SUP,CTRL,BROKER control
  class DEL,WT,CT,JAIL,EGRESS world
  class RUN1,CKPT,SEAL run
  class PROP,DECIDE,DROP settle
  class TRK,OBS,JAN record
```

The deterministic rules engine is only half of supervision. The
`supervise` tool (`internal/tools/supervise.go`, driven by
`internal/supervision.Batch`) turns the dispatching agent's turn cycle
into a meta-agent loop: one call renders a bounded snapshot of every live
worker and applies the caller's `steer` / `redirect` / `revert` decisions
through one arbiter (cooldowns, action masks, intervention caps, precedence,
and revert preconditions). `supervisor.policy: headless` substitutes a host
loop with a locked v1 meta-prompt, and every decision — taken or dropped — is
written into the dispatch envelope and the trace as an intervention record.
Supervised dispatches are revertible by construction: a mutating dispatch that
would run on the shared tree is upgraded to an isolated world with a pre-run
snapshot. See [configuration.md](./configuration.md#supervision) and
[supervisor-policy-design.md](./supervisor-policy-design.md).

---

## Agent loop

The loop lives in `internal/agent/loop.go`; turn processing is in `turn.go`. The entry point is `Loop.Run(ctx, userInput)`. A `Loop` has three groups of state:

| Group | Fields |
|---|---|
| `Config` (`LoopConfig`) | `Model`, `ProviderName`, `SystemPrompt`, `MaxLoopCycles`, `MaxToolTurns`, `ContextWindow`, `ApprovalMode`, `MaxToolConcurrency`, `MaxSubAgentConcurrency`, `MCPToolNames`, `MCPApproval`, `QualityGates`, `OtelEnabled` |
| `State` (`LoopState`) | `Messages`, token/usage totals, last finish reason/model, compaction counters, turn checkpoint IDs |
| Direct fields | `Provider`, `Registry`, `View`, `LLM`, `Persister`, `Hooks`, `Steer`, `FollowUps`, `ApproveFn`, `ContinueAfterMaxIter`, `ConflictTracker`, `CtxMgr`, `BackgroundJobs`, `OnUsage`, `OnSubUsage` |

`Persister` owns session persistence; `Persister.MsgIdx()` is the next message index. There is no `DB`/`MsgIdx`/`Pipe` on `Loop`, and MCP tools are registered in `Registry` (policy is `Config.MCPApproval` / `Config.MCPToolNames`).

### Agent loop (`runMiddleware`)

The agent loop runs via a single middleware pipeline. One iteration follows this sequence:

```
for iter := 0; iter < Config.MaxLoopCycles; iter++ {
    1. emitHook(TurnStart)
    2. Build Step{ Messages, Tools, Iteration, Model, SystemPrompt, ... }
    3. pipeline.RunPrepareStep(ctx, step)      ← middleware hook
    4. l.LLM.Call(turnCtx, req)                ← LLM call (+ retry/fallback)
    5. l.Persister.Persist(msg)                ← session persistence
    6. If no tool calls → return content       ← terminal
    7. If streamed → broker.PublishMustDeliver(&FlushEvent{...})
    8. pipeline.RunPostModel(ctx, &msg, step)  ← middleware hook
                                                  (approval / inline_limit strip calls here,
                                                   synthesizing results on step.SynthesizedResults)
    9. executeToolPhase: merge step.SynthesizedResults, then
       executeAndCollect(ctx, toolCalls, &messages)  ← fan out to toolDispatch
   10. pipeline.RunPostTool(ctx, results, step) ← middleware hook
       (conflict_detect appends reports here)
   11. Update messages ← step.Messages
   12. Persist any new messages from middleware (e.g. compaction summaries)
```

Current invariants:

- `executeAndCollect` returns `[]ToolResult` so middleware can inspect tool outcomes.
- Per-call lifecycle (semaphore acquisition, events, spans, truncation) lives in `toolDispatch.run` (`agent_dispatch.go`).
- `State.Messages` is updated inside `executeAndCollect` and again after `RunPostTool`; both copies stay in sync so compaction sees the latest messages.
- `Step` is the mutable per-iteration state bag. Middleware reads and writes it freely.

### Agent coordination model

Files: `internal/agent/loop.go`, `agent_dispatch.go`, `internal/tools/delegate.go`, `internal/agent/runner/runner.go`

yaah uses a two-layer orchestrator → sub-agent architecture. The
orchestrator sees the full tool set plus `delegate` and chooses per task
whether to work inline or dispatch a sub-agent.

**Properties:**

- **Per-action choice.** A turn may contain direct tool calls and
  `delegate` dispatches. Simple `glob`/`read`/`grep` calls skip the
  sub-agent roundtrip.
- **Sub-agents own tool execution.** `delegate(role, description, prompt)`
  runs the role's curated tool set. The orchestrator describes *what* to
  do, not *how*.
- **Role-constrained tool sets.** `analyst` has read/search/web tools,
  `developer` adds write/edit, `tester` has shell + test tools, and
  `reviewer` has inspection/analysis tools. No built-in role registers
  `delegate`; nesting is depth-limited for custom roles that opt in.
- **Model tiering.** Sub-agents can use a different provider/model than
  the orchestrator.
- **Approval.** Sub-agent loops run with approval `allow` (nobody is attached
  to prompt). The always-on dispatch gate (`Loop.admitTool`) still enforces
  the merged permission ruleset — deny strips the call, and an `ask` rule is
  refused rather than silently widened to allow.

Bash and command-running `background_process` actions share a Bash AST
assessment with authorization. An uncertain command asks even under
`approval: allow` and needs a grant for the exact call id and original raw
arguments; direct and sub-agent execution without that grant fails closed.
Certain deny matches remain terminal at the tool boundary. The ordered
`permissions` ruleset also exposes a bash-only `allow_prefix` effect for one
literal simple command; existing `allow` globs are unchanged. PowerShell keeps
its separate structural scan. See [command-gate.md](./command-gate.md).

**Dispatch flow:**

```
1. Orchestrator emits delegate(role, description, prompt)
2. makeTaskRunner resolves the role, budget, provider/model, and lane
3. Retained lane: fork an isolated dispatch world (worktree or per-dispatch
   container), run the sub-agent, seal a proposal
   Direct lane:  run the sub-agent on the host/shared workspace
4. Result returns as a tool result (or a proposal the orchestrator settles)
5. Orchestrator evaluates the result and may dispatch more sub-agents
```

### LLM call with retry (`llm.Client.Call`)

Files: `internal/agent/llm/client.go`, `internal/agent/llm/stream.go`

`Client.Call` owns the model call and the retry ladder:

1. Uses streaming when the provider implements `StreamProvider` **and**
   `OnToken` is non-nil (a broker/View is active); otherwise it calls
   `Provider.Send`.
2. On failure, classifies the error and applies the configured recovery:
   retry with exponential backoff, compact/trim on context overflow, strip
   reasoning on dialect errors, or rotate to the fallback provider on
   auth/billing/rate-limit failures.
3. Rejects responses where `finish_reason == "length"` and tool calls are
   present (truncated tool calls are unsafe to execute).
4. Maps `finish_reason=length` with no content to an output-budget error
   that names the serving provider/model.

---

## Middleware pipeline

File: `internal/agent/pipeline/pipeline.go`, `internal/agent/pipeline/middleware.go`

### Middleware interface

```go
type Middleware interface {
    Name() string
    PrepareStep(ctx context.Context, step *Step) (*Step, error)
    PostModel(ctx context.Context, msg *types.Message, step *Step) (*Step, error)
    PostTool(ctx context.Context, results []ToolResult, step *Step) (*Step, error)
}
```

Three hook points in each iteration:

| Hook | Called | Purpose |
|---|---|---|
| `PrepareStep` | Before LLM call | Message injection (steer, follow-ups), compaction |
| `PostModel` | After LLM response, before tool execution | Inspect/modify the assistant message |
| `PostTool` | After all tools complete | Inspect results, detect loops, modify messages |

The `Step` struct is the shared mutable state:

```go
type Step struct {
    Messages           []types.Message
    Tools              []types.ToolDef
    Iteration          int
    Model              string
    SystemPrompt       string
    SynthesizedResults []types.Message // tool results generated by middleware for stripped calls
    InlineDropped      int             // calls dropped by inline_limit this turn
}
```

### Pipeline architecture

`Pipeline` wraps an ordered list of `Middleware`. Each hook method iterates through every middleware in registration order. Errors are wrapped with the middleware name and halt the pipeline.

The middleware list is resolved from the `builtinBuilders` and `subAgentBuilders` registries (maps of `func(PipelineConfig) Middleware` in `config.go`; `permission` and `tool_concurrency` share named builder functions across both). Builders construct implementations from `PipelineConfig` fields, including injected callbacks (approval gating, conflict reporting) so the pipeline stays free of agent-package dependencies. The orchestrator order is the fixed `defaultPipelineNames` list; the sub-agent order is `subAgentPipelineNames` plus conditional prepends.

```go
func (p *Pipeline) RunPrepareStep(ctx context.Context, step *Step) (*Step, error) {
    for _, mw := range p.middleware {
        step, err = mw.PrepareStep(ctx, step)
        if err != nil { return step, fmt.Errorf("%s: %w", mw.Name(), err) }
    }
    return step, nil
}
```

The pipeline is built in `buildPipeline()` in a fixed order:
1. `steer` — high-priority mid-turn messages
2. `followup` — queued between-turn messages
3. `compaction` — context window enforcement (LLM summarization)
4. `soft_prune` — tier-0 tool-output elision (non-LLM, reclaims context)
5. `approval` — enforces the approval policy in `PostModel`: dangerous calls are stripped and replaced by synthesized denial tool-results (classification, user prompting, and hook emission are injected callbacks from `toPipelineConfig`)
6. `inline_limit` — caps calls dispatched per turn in `PostModel`, synthesizing drop results for calls beyond `MaxInlineToolsPerTurn`
7. `tool_concurrency` — shares the Loop-owned semaphore (`PipelineConfig.ToolConc`); one live instance per loop
8. `goatherd_trace` — records tool declarations, observations, and transcript facts in the kernel trace
9. `loop_detection` — detects identical-call loops
10. `intent_loop` — detects repeated cross-turn plans and can steer or halt
11. `evidence_guard` — nudges or halts exploration that stops producing new evidence
12. `conflict_detect` — `PostTool` conflict reports driven by the injected tracker via `DetectAndResetReport()`
13. `consolidate` — cadence-driven memory nudge; inert unless the consolidate intervals are set

The set is defined in `defaultPipelineNames` in `config.go` and is **fixed**:
every built-in middleware runs, because each one is either a safety net
(compaction, the evidence/loop/intent guards, and the approval pipeline,
which is the only layer that can prompt) or required plumbing (the
steer/followup channels and tracing). There is no general enable/disable
list and no arbitrary `Loop.Middleware` injection seam.

The two genuinely optional behaviours have their own knobs:

```yaml
agents:
  default:
    prompt_caching: true        # opt in: Anthropic cache-control breakpoints
    consolidate_turns_interval: 5   # opt in: cadence-driven memory nudge
```

`prompt_caching` appends its middleware when the boolean is set;
`consolidate` is always installed but does nothing until one of its
intervals is set.

`buildPipeline()` builds both the orchestrator and sub-agent pipelines from
the relevant builder registry; the sub-agent set is curated in
`subAgentPipelineNames`, not a subset chosen at runtime.

### Individual middleware

#### SteerMiddleware (`pipeline/steer.go`)

Drains the `Loop.Steer` channel in `PrepareStep`. Messages are appended as user messages prefixed with `[STEER]`. If a compaction hook is provided, it runs after injection.

#### FollowupMiddleware (`pipeline/followup.go`)

Drains the `Loop.FollowUps` channel in `PrepareStep`. Messages are injected as user messages. This is used for queuing follow-up prompts while the agent is busy.

#### CompactionMiddleware (`pipeline/compaction.go`)

Triggers context compaction at both `PrepareStep` (preflight) and `PostTool` (post-iteration) hooks when `ContextWindow > 0`. Delegates through `Loop.Compact` to `ContextManager`; `Loop.Config.CompactionThreshold` (default 0.5) controls what fraction of the window triggers compaction.

#### SoftPruneMiddleware (`pipeline/softprune.go`)

Soft-prune is a tier-0, non-LLM context-reclaim step. It runs in both
`PrepareStep` and `PostTool`: it walks the message history backwards from the
most recent message, marks stale tool-result messages whose output is large
enough and old enough to elide, and at request-build time `Loop.applyPruning`
stubs those messages' content with a compact placeholder before the provider
sees them.

Current behavior:

- **Non-mutating.** `State.Messages` and the database keep the full original
  content; only the ephemeral `ChatRequest` carries stubs.
- **Tool-call linkage preserved.** Tool messages are never removed — only
  their `Content` string is replaced, so every `tool_call_id` keeps its
  answer.
- **Defaults.** `ProtectTokens` 20000, `MinReclaim` 500, `MinTurns` 2,
  `PressureFraction` 0.35. The protect window, minimum reclaim and pressure
  fraction are configurable; `MinTurns` counts user messages or assistant
  messages with tool calls.
- **Protected tools.** `skill` (instruction payloads) and `delegate`
  (sub-agent results) are never pruned.
- **Walk termination.** The backward walk skips already-pruned messages and
  stops at a non-index-0 system message, bounding the per-turn cost to new
  messages.

`SoftPruneMiddleware` is always on (after `compaction`, before
`approval`); `prune_protect_tokens`, `prune_min_reclaim`,
`prune_min_turns`, and `prune_pressure_fraction` tune how aggressively it
marks stale results. The pressure fraction is the gate: while the request
payload is below `context_window * prune_pressure_fraction` the pass selects
no candidate at all, and that fraction must stay below
`compaction_threshold` or compaction reclaims first and the pruner never runs.

#### ApprovalMiddleware (`pipeline/approval.go`)

Enforces the approval policy in `PostModel`. For each dangerous tool call (classified via injected callback wired to `Loop.classifyGate` / the `tools.DangerClassifier` interface):

- **deny** mode: the call is stripped and a synthesized error tool-result (`error: tool %q requires approval but approval mode 'deny'`) is appended to `step.SynthesizedResults`.
- **ask** mode: the approve callback is wired only when an approval surface exists (a call-aware bridge or a plain handler); the loop itself never prompts on the terminal — the interactive prompt lives in the composition root (`cmd/yaah`) for terminal one-shot runs. An approval keeps the call; a refusal strips it with `error: tool %q was denied by user`, and when no surface exists at all `GateAsk` strips the call with `error: tool %q was denied: no approval surface is attached to ask, so it cannot be approved`.
- **allow** mode (and sub-agent loops): inert.

Stripped calls emit the `ToolStart`/`ToolEnd` hook pair, and every stripped `tool_call_id` receives a persisted synthesized result so the provider invariant (every tool call answered) holds. Approval runs before `inline_limit` in the default order, so only approved calls count against the per-turn cap.

#### InlineLimitMiddleware (`pipeline/inlinelimit.go`)

Caps tool calls dispatched per turn in `PostModel`. When a batch exceeds `MaxInlineToolsPerTurn`, calls beyond the cap are stripped and each receives a synthesized drop result on `step.SynthesizedResults` ("[dropped: this call exceeded the inline tool limit ...]"), preserving the provider invariant. A `max` of 0 means unlimited. The drop count is surfaced as the verbose OTel `inline.truncated` event via `Step.InlineDropped`.

#### LoopDetectionMiddleware (`pipeline/loopdetect.go`)

Tracks a sliding window of SHA-256 hashes of `(tool_name, tool_arguments, tool_result)` triples. If any hash appears `count` or more times within the last `window` executions, the pipeline halts with an error. Uses the package-level `toolCallHash()` function.

#### ConflictDetectMiddleware (`pipeline/conflictdetect.go`)

Runs after each tool batch in `PostTool`. When a `ConflictTracker` is configured, the middleware emits the `conflict.check` hook, calls `DetectAndResetReport()`, and — when a report is produced — emits `conflict.detect`, decorates the turn span (`conflict.files`), appends the structured `CONFLICT:` user message to `step.Messages`, and persists it. Appending in `PostTool` is safe because nothing overwrites `step.Messages` after `RunPostTool`; the loop adopts it at the end of the iteration. Inert when no tracker is configured (and absent from sub-agent pipelines).

#### ToolConcurrencyMiddleware (`pipeline/toolconcurrency.go`)

Limits concurrent tool goroutines via a buffered channel semaphore. The Loop creates exactly one instance in `applyDefaults()` (`Loop.toolConcurrency`) and passes it to the pipeline via `PipelineConfig.ToolConc`, so `buildPipeline()` shares the same semaphore rather than allocating a second one; `toolDispatch` acquires/releases it around each tool call. The middleware hooks themselves are no-ops — the semaphore is driven directly by the dispatch loop.

#### GoatherdTraceMiddleware (`pipeline/trace.go`, `pipeline/trace_content.go`)

Writes the session transcript and tool facts into the kernel trace ledger:
tool declarations, observations, assistant content plus reasoning content and
signature, and tool output bodies. Free-text fields are capped at 64KiB and
carry `*_truncated` markers; an oversized result carries its `output_spill`
path instead. A tool call's DECLARATION is written when the call starts
(`DeclareTool`, called from the dispatch goroutine after the concurrency
acquire) and its CAPTURE when it returns, so intent precedes outcome: a call
that crashed, timed out, or was cancelled before the capture still leaves a
declaration naming what it attempted, and an unpaired declaration means no
result was observed (in flight, died, cancelled before capture, or the append
failed) — never an empty result. Tracing is integral, so this middleware is
always on and runs in both the orchestrator and sub-agent pipelines. See
[storage.md](./storage.md).

#### IntentLoopMiddleware (`pipeline/intentloop.go`)

Tracks consecutive turns in which the assistant re-announces the same plan
without progress — no workspace change and no coordination step that advanced
delegated work. It steers after `intent_steer_after` (default 3) turns and
halts after `intent_halt_after` (default 8), catching the paraphrased,
read-only loops `loop_detection` cannot see. A coordinator loop is never
steered, and progress requires evidence: a shell command counts only when the
tool reports a possible workspace mutation, and a background `delegate` counts
only when its result is later consumed, not when it merely returns a job id.

#### EvidenceGuardMiddleware (`pipeline/evidence_guard.go`)

Counts calls that produce no new evidence — repeated identical calls or
unchanged re-reads — and steers after `evidence_guard_nudge` (default 6).
`evidence_guard_halt` (default 0 = never) can halt instead. It is the only
orchestrator guard that also runs in the curated sub-agent pipeline.

#### ConsolidateMiddleware (`pipeline/consolidate.go`)

Counts turns and tool results and, when either configured interval is crossed,
fires a fire-and-forget consolidation dispatch out of band, guarded so
overlapping nudges cannot race on memory writes. It never mutates the
conversation and is inert until `consolidate_turns_interval` or
`consolidate_iters_interval` is set. See
[compaction-as-sleep.md](./compaction-as-sleep.md).

#### SupervisorGuardMiddleware (`pipeline/supervisor_guard.go`)

Prepended to a sub-agent pipeline when a destructive guard is wired. It
consults the supervision service's synchronous check *before* execution and
synthesizes a denied-call result in the same shape the approval middleware
produces, so the model still sees a response for every call. A shell call is
denied unless the dispatching role's `allow_commands` admits its command
(an empty list denies every shell call); the structured `write`/`edit`/`delete`
tools remain the approved path for changes. This is the blocking net, not an
advisory `[STEER]`.

#### Sub-agent depth limiting (structural, no middleware)

Nesting depth is bounded structurally. No built-in role registers the
`delegate` tool, so built-in sub-agent loops cannot dispatch further
sub-agents at all. A custom role that lists `delegate` gets the task
tool only while `makeTaskRunner`'s `remainingDepth` is positive; the runner
decrements the remaining depth per level, so a nested sub-loop eventually
loses its `delegate` tool entirely (see
[Sub-Agent Lifecycle](#sub-agent-lifecycle)). Depth limiting is structural;
there is no middleware that drops excess `delegate` calls.

Sub-agent concurrency is enforced on `Loop.subAgentSem` (see
`executeAndCollect`), mirroring how `ToolConcurrencyMiddleware` relates to
`Loop.toolConcurrency`.

#### PromptCachingMiddleware (`pipeline/promptcaching.go`)

Injects Anthropic `cache_control: {type: "ephemeral"}` breakpoints on system messages and tool results in `PrepareStep`. When `PromptCaching` is `true`, the system message and the last tool result before a user turn are marked for caching. The middleware only decides **whether breakpoints are stamped** — never whether they are legal on the wire. `cache_control` is an Anthropic wire concept, not an OpenAI one, so the OpenAI-compatible client emits it only for providers that opt in via the `supports_cache_control` provider key (GitHub Copilot is opted in implicitly); the native Anthropic client always emits it. Strict compatible endpoints such as Mistral and ZAI/GLM answer `422 extra_forbidden` for the unknown field, which is why the gate lives in `lowerMessage`'s `lowerOptions.CacheControl` rather than in the middleware or in `omitempty`.

---

## Sub-agent lifecycle

Files: `internal/subagent/role_def.go`, `internal/tools/delegate.go`, `internal/jobs/` (`TaskRunner`, `SubAgentParams`, escalation contract, context-key helpers, `BackgroundJobs` manager), `internal/agent/runner/runner.go`

The `delegate` tool spawns a sub-agent: a fresh `agent.Loop` with a curated tool registry, its own iteration budget, deadline, and system prompt. Sub-agents let the main agent delegate isolated work and fan out independent subtasks in parallel.

### Roles and tool profiles

Each sub-agent runs under a **role** that selects its tool set and default limits.

| Role | Iterations | Turns (floor) | Timeout | Tools |
|---|---|---|---|---|
| `analyst` (Jack) | 75 | 24 (5) | 1200s | read/search/web + shell, git, diff, go_outline |
| `developer` (Charley) | 100 | 50 (6) | 900s | analyst set + write/edit/delete/patch + Go tools |
| `tester` (Casey) | 30 | 8 (4) | 300s | read/search + shell + go_test + git/diff |
| `reviewer` (Tim) | 25 | 12 (8) | 600s | read/search + git/diff/staticcheck; no shell or web |

Role iteration limits above the delegate schema's hard ceiling of 100 resolve
to 100 (`budget.SchemaMaxIterations`). The schema clamps per-call `max_turns`
to 1–50; final resolution bounds turns by the iteration ceiling, not by 50.

There is no default role and no full-tools fallback.
`(r *RoleRegistry).ProfileFor(role)` reads from the caller's threaded
registry (there is no process-global registry). Unknown roles return the
zero-value profile; a tool-less profile is valid. `delegate` rejects unknown
role names when the registry-supplied role list is available.

### RoleRegistry

File: `internal/subagent/role_def.go`

The `RoleRegistry` is the central store for role definitions. It holds built-in roles (embedded in the binary) and user-defined roles (discovered from the filesystem at startup), with built-in roles taking precedence on name conflict.

**Core types:**

- `RoleDef` — the persistent format for a role, parsed from YAML frontmatter: `Tools []string`, `MaxIterations`, `MaxTurns`, `Timeout` (seconds), `JSONMode`, `Mode` (`primary`/`subagent`/`all`; a missing key defaults to `all`, an unknown value fails closed to `subagent`), and `Body` (the markdown guidance text). Its `ToProfile()` method converts to the runtime `RoleProfile` struct. `mode: primary`/`all` roles are orchestrator personas — selectable via `agents.default.agent` and the `/agent` surfaces; primary-only roles are filtered from every dispatch-facing surface (the delegate schema, `list_subagents`), while `mode: all` stays delegatable; see [agents.md](./agents.md).
- `RoleRegistry` — a `sync.RWMutex`-protected `map[SubAgentRole]RoleDef`. Thread-safe for concurrent reads during sub-agent dispatch.

**Loading built-in roles:**

Built-in roles are embedded via `//go:embed roles/*.md` in `internal/prompts/prompts.go` as `BuiltinRolesFS` (an `embed.FS`). At startup, `runner.BuiltinRoleFiles()` in `internal/agent/runner/runner.go` reads the directory and passes each file's content to `reg.LoadBytes(files)`. The file name minus `.md` becomes the role name (e.g. `analyst.md` → `"analyst"`).

**Loading user-defined roles:**

`runner.RoleSearchPaths(cwd)` returns directories to scan: every `.agents/roles/` directory walked up from `cwd`, then `~/.agents/roles/`. `reg.LoadDir(dir)` reads every `.md` file in each directory, parses it with `parseRoleFile`, and adds the role — but only if the role name isn't already registered (built-in always wins).

**Parsing: `parseRoleFile`** splits the markdown at the first `---\n...\n---` YAML frontmatter block, unmarshals the YAML portion into `RoleDef`, and stores the remaining markdown in `Body`. It returns an error on missing or unterminated frontmatter.

**Construction and threading:**

There is no process-global registry. A `RoleRegistry` is constructed per
session (built-ins plus discovered user roles) and threaded explicitly
through the loop, runner, dispatch, doctor, and view layers. Its methods
(`ProfileFor`, `Guidance`, `Names`, `Personas`, `DelegatableRole`,
`DispatchLaneFor`, `RoleMutatesWorkspace`) return the zero-value profile,
empty string, or safe defaults when a role is unknown.

**Key methods:**

| Method | Purpose |
|---|---|
| `LoadBytes(files map[string][]byte)` | Parse and register built-in roles (takes precedence) |
| `LoadDir(dir string)` | Discover and register user-defined roles (skipped if name already registered) |
| `ProfileFor(role SubAgentRole) RoleProfile` | Return runtime profile; zero-value for unknown roles |
| `Guidance(role SubAgentRole) string` | Return role-specific system-prompt text (the markdown body) |
| `Names() []string` | All registered role names, for dynamic schema generation |

### Dynamic delegate schema

File: `internal/tools/delegate_schema.go`

`BuildDelegateSchema(roleNames []string, roleDescriptions map[string]string) json.RawMessage` constructs the `delegate` tool's JSON Schema at startup from the active role list and descriptions, using `encoding/json` marshalling to avoid injection. The role list excludes `mode: primary` roles (orchestrator-only personas); `mode: all` roles stay delegatable. When `RoleNames` is empty, `DelegateTool.Schema()` falls back to a static schema whose `role` field is an unconstrained string.

Wiring chain: `runner.RoleDescriptionsFor(reg.Names())` and `RoleNames` → `runner.NewDelegateTool(DelegateToolOpts{...})` → `DelegateTool.Schema()`. The tool also carries a live `RoleResolver` so roles created during a session are visible without a restart.

### CLI lifecycle display

Files: `internal/agent/agent_dispatch.go` (event publication), `internal/agent/events/events.go` (event types), `cmd/yaah/view_terminal.go` (rendering)

The REPL renders a sub-agent's lifetime with `╭─` / `╰─` box-drawing
corners:

```
╭─ sub-agent: Developer · Implement the retry backoff
╰─ sub-agent: Developer [zai/GLM-5.3-Flash] · completed (6.8s)
```

`SubAgentStartEvent` carries `SubAgentID`, role, model, and prompt;
`SubAgentEndEvent` carries the same identity plus duration, error, and the
result. `terminalView` prints ordinary tools as a single flat
`tool: <name>(<args>) (<duration>)` line on `ToolEndEvent`; it does not
indent sub-agent tool calls or track a context depth.

### TUI lifecycle display

Files: `cmd/yaah/tui.go`, `internal/tui/proxy.go`, `internal/tui/blocks.go`, `internal/tui/components/subagent/`, `internal/tui/components/backgroundjobs/`

The Subagents pane shows only running sub-agent work; terminal blocks are
pruned from it. The conversation keeps the durable trace of a dispatch: a
delegate call renders as a standard tool block (icon, indented, drawn once
at start and settled in place at end — the same path every other tool
takes). `SubAgentStartEvent` calls `AddSubAgentStart`,
which appends a `subagent.Block` to `App.subAgents`. `SubAgentEndEvent`
calls `AddSubAgentEnd` (or `AddSubAgentError`) and finds the block by
`SubAgentID` to transition it in place. `SubAgentModelEvent` updates the
model in place for direct-runner dispatches, whose start event precedes
provisioning. `backgroundjobs.Format` renders exactly two rows per active
block: a title (spinner, role, world) and a structured model/seconds row. The
task is deliberately absent — a review pass prompt is a multi-line sealed
diff, and a pane row is a label, not a payload. The 100ms activity ticker
calls `AdvanceSpinner` on each active block and repaints the pane. Terminal blocks are pruned from the pane. Background jobs
that complete after the loop retires use the session-scoped fallback hooks
(`SetSessionHooks`) to deliver `SubAgentEndEvent` directly to the current
view. Role colors come from `Theme.RoleHex` in
`internal/tui/colors/theme.go`.

### Timeout enforcement

`DelegateTool.Execute` (`internal/tools/delegate.go`) wraps the runner call
in `context.WithTimeout`. The effective timeout resolves in this order:
per-call `timeout_seconds` (values above 1800 are clamped), per-role
`agents.subagent.roles.<role>.timeout`, the role file's `timeout`, then
`agents.subagent.default_timeout`. On deadline or cancellation the tool
returns a structured JSON result
(`{"error":"timed out","role":"developer","timeout":"900s","partial":"..."}`)
instead of a Go error, so the parent can retry, continue, or report. The role
and resolved budget tell the orchestrator which timeout to raise; any partial
output is surfaced alongside the error.

The **report lane** keeps a little more than the partial: a report dispatch
(a role declaring `output: report`) that stops early persists the conversation
it captured — `persistProposalTranscript` before the world is torn down, on a
`context.WithoutCancel` — and the envelope carries it as `transcript_id`, with
`transcript_omitted` when the conversation exceeded the 8 MiB durable cap and
was dropped rather than truncated. `recovery.recommended` then names the
continuation route, and `delegate continue_from: "<transcript_id>"` re-enters
the SAME report lane with `SubAgentParams.SeedMessages` set from the transcript
and a fresh basis from `parent.CaptureWorkspace` (`freshForkSeed` +
`forkOptionsFor`, so the single fork-construction site holds), the prompt
replaced by the wrap-up ask and wrapped in `withWorkspaceNotice` — the
continuation's world is the parent's CURRENT tree, never the timed-out
attempt's worktree. The read half of the transcript is
`internal/dispatch/retained_transcript.go`: the kernel `ScopeManager` can only
write one, so the fact (`goatherd.attempt.transcript.v1`) is read back through
`SQLiteTraceStore.ReadFact` + `GetBlob` with its sha256 digest verified, and the
reader reaches the lane as `RetainedRuntime.Transcripts`
(`dispatch.NewTraceTranscriptSource(st.traceStore)` in the composition root).
Consume-once is a host-side claim on the session's `ProposalRegistry`
(`claimTranscript`/`consumeTranscript`), in-process only by design.

### Parallel dispatch and concurrency cap

Multiple `delegate` calls in one turn are dispatched concurrently by
`toolDispatch` like any other tool. Sub-agent fan-out is bounded by
`Loop.Config.MaxSubAgentConcurrency` (default 3), realised as a separate
`subAgentSem` acquired only for tool calls named `delegate`. This is
independent of `MaxToolConcurrency`.

### Interrupt propagation

The parent context flows through `toolDispatch` → `DelegateTool.Execute` →
`Runner` → `subLoop.Run`. Cancelling the parent (for example Ctrl-C)
propagates through the context; the provider call respects it. A cancelled
sub-agent returns the structured cancellation result rather than failing
the parent turn.

### Structured escalation

Sub-agents raise structured escalations when they hit a blocker. The
escalation is a fenced JSON block in the sub-agent's final output:

```
```escalation
{"severity":"blocker","summary":"...","detail":"...","suggestion":"..."}
```
```

`ParseSubAgentOutput` (`internal/jobs/output.go`) extracts it before the
result is truncated. `toolDispatch` publishes an `EscalationEvent`; the REPL
and TUI render a severity-colored card. The event is advisory: the
orchestrator prompt tells the model to consider halting siblings, but no
automatic sibling cancellation occurs.

### Quality gates

After a sub-agent completes, the orchestrator checks
`Loop.Config.QualityGates[role]` for validator roles. Each validator is
dispatched with the original output as context. The verdict comes from the
validator's contract `verdict` field, with a last-occurrence heuristic as
fallback. A failing verdict annotates the result with
`[quality-gate:FAIL]`. Gates also run when the sub-agent escalated.

### Session directives

Top-level directives come from `agents.default.directives` and the
repeatable `-d/--directive` flag; CLI directives are prepended to config
directives and injected into the orchestrator prompt after the identity
block. Sub-agents do not inherit them; use
`agents.subagent.roles.<role>.directives` for per-role policy.

### Nesting depth

Nesting is bounded structurally, hardcoded to depth 1 for built-in roles:
no built-in sub-agent role registers the `delegate` tool, so a
sub-agent loop cannot dispatch further sub-agents at all
(`buildSubAgentRegistry` omits `delegate` when `remainingDepth`
reaches 0). A custom role that lists `delegate` gets the delegate tool
only while the runner's remaining depth is positive. Depth limiting is
structural; there is no middleware that drops excess `delegate` calls.

### Configuration

```yaml
agents:
  subagent:
    max_concurrency: 3    # simultaneous delegate calls per turn
    default_timeout: 120  # seconds; used when no role default applies
    roles:
      analyst:
        timeout: 120
        max_iterations: 20
      developer:
        timeout: 180
        max_iterations: 25
      reviewer:
        timeout: 120
        max_iterations: 15
      tester:
        timeout: 180
        max_iterations: 20
```

### Agent conflict reconciliation

Files: `internal/tools/conflict_tracker.go`, `internal/tools/recording.go`, `internal/agent/loop.go`, `internal/agent/turn.go`, `internal/agent/agent_dispatch.go`

When an agent dispatches multiple parallel sub-agents in a single turn, those sub-agents may independently modify the same files. If sub-agent B's write clobbers sub-agent A's changes, the agent has no way of knowing without explicit conflict detection.

**Tracker:** `ConflictTracker` is a thread-safe evidence store on `Loop`. Sub-agent write/edit/delete tools and shell tools are wrapped with `RecordingTool` (via `buildSubAgentRegistry`). A file-tool call snapshots the target's before state through the workspace, runs the tool, then snapshots the after state; only a successful, non-no-op change is recorded. Records carry the normalized workspace-relative path, tool name, lane, unique dispatch id, and before/after content digest and mode where the workspace can provide them. A shell call that may mutate files is recorded as an unknown mutation because its paths are not observable.

**Label and lane propagation:** `DelegateTool.Execute` builds a label from the task's `role` and `description`, resolves whether the dispatch is shared or retained, and injects a unique dispatch id plus the lane via `WithConflictDispatch()`. Background jobs carry the same context into their runner, so records are attributed to the dispatching call rather than the turn that observes them.

**Detection:** After the tool batch completes, the `conflict_detect` middleware runs in `PostTool` and calls `ConflictTracker.DetectAndResetReport()`. Records on one normalized path are grouped by dispatch. Identical after-images are benign; divergent content/mode or delete-versus-write is a conflict; when content could not be inspected, the path is reported as `UNVERIFIED CHANGES` rather than a false `CONFLICT`. Writes to one path are serialized around the before/after snapshots so concurrent dispatches cannot borrow each other's after-image. Shared-lane records produce a real `CONFLICT:`/`UNVERIFIED CHANGES:` warning; retained-lane records produce separate `SPECULATIVE ...` warnings because the proposal registry is authoritative for settlement. Potentially-mutating shell calls — including ones that exit non-zero after writing — produce `UNKNOWN MUTATIONS:` sections rather than a false all-clear; shared and retained unknowns are grouped and labeled separately. The prose report is rendered from the typed report; the same records are available to callers that need structure.

**Observability:** Two hook event types are emitted: `conflict.check` (every turn when a tracker is present) and `conflict.detect` (when a report is produced, with `conflict_files` count). When OTel is enabled, `conflict.files` and a `conflict.detected` event are recorded on the current turn span.

### Retained sub-agents and workspace isolation

Files: `internal/dispatch/retained.go`, `internal/dispatch/proposal.go`, `internal/dispatch/proposal_conflict.go`, `internal/dispatch/proposal_merge.go`, `internal/tools/scope_ops.go`, `internal/agent/runner/checkpoint.go` (the dispatch-lane types are aliased into `internal/tools` via `dispatch_aliases.go`)

A retained dispatch runs the sub-agent in an **isolated dispatch world** — a git worktree, or a per-dispatch container when configured — and seals its output into a proposal; the orchestrator settles it. Nothing reaches the parent tree before settlement, so a rejected attempt is discarded rather than rolled back.

A **work unit** (`internal/dispatch/workunit.go`) can interpose a second layer: a registered root worktree `W` under the canonical repo's `.yaah/work-units/`, owned by its own root scope (`scope:wu:<slug>`). `NewDelegateTool` overrides the retained runtime's `RepoPath`, `WorktreeRoot` and `RootScopeID` with `W`'s values, so both sub-agent scopes and proposal worktrees are based on `W`, never on the process cwd's repository. The work-unit root is a protected anchor in every supervision component (batch, reaper, rules service, and the operator `scope_ops` tool), and recovery derives each nested worktree's provenance from the work-unit inventory rather than from a single trusted repo. See [configuration.md](./configuration.md#work-unit-root-worktrees) for the user-facing contract.

- **The world.** A local session's worktree lane uses `ScopeManager.ForkIsolated` with a `NewWorktreeSandbox`; the container lane uses the wired per-dispatch container setup and destroys it at seal. A container session uses its session container for proposals and a sibling container for report dispatches. Retained is the default whenever the session root can capture a workspace (the trace store and scope manager started); `agents.subagent.mode: shared` is the explicit opt-out that runs the sub-agent directly on the host.
- **The settlement.** `select` fast-forwards onto the dispatch basis and fails closed if the basis moved — which includes any dispatch seeded at a caller-named ref that is not the parent's HEAD, since that basis is a different commit; that is why `apply` is the settlement path for such a proposal, not a workaround for a broken `select` (a `base_ref` that names HEAD stays selectable, but only while the parent's working tree still matches that commit — the basis is the commit's tree and a ref carries no uncommitted state, so a parent holding an uncommitted edit makes `select` fail closed and `apply` the path); `apply` is path-disjoint and uses a three-way merge on the worktree lane or whole-path post-images on the container lane. `release` exports the sealed delta to a retention path before tearing a worktree down; a container world is already gone, so only its manifest is consumed. `discard` throws the work away and removes the worktree or manifest directory. A sealed output is consumed exactly once (`ErrOutputConsumed`), and a settlement that landed an effect but failed its causal merge reports the diagnostic instead of inviting a retry that would apply it twice.
- **The judgement.** It is the orchestrator's, not a sub-agent's: the retained lane returns a diff and the orchestrator decides. No reviewer sub-agent is inserted automatically.
- **The conflict view.** `proposal list` reports each open proposal's changed paths and post-image metadata (content digest and mode), the parent paths that moved since its dispatch basis, and a typed conflict view across open proposals. Identical post-images are `duplicates`, not conflicts; different content or mode is `same_path_divergent`; delete versus non-delete is `delete_modify`; a proposal path the parent moved is `parent_overlap`; `path_overlap` is the fallback when a post-image could not be inspected. Container post-images come from the persisted `GitDelta`; worktree post-images are read from the live worktree with a bounded hash. Detected conflicts are recorded as `yaah.proposal.conflict.v1` facts on the parent owner path; duplicates are not recorded as conflicts. Each conflict also carries bounded base/current/proposed excerpts where the content can be inspected. This is advisory evidence for choosing or discarding before settlement; `apply` remains authoritative and path-disjoint by default, so even a duplicate pair can only land one side. A refused apply returns a structured `status: "conflict"` envelope naming the overlap when it can be re-derived, and leaves the proposal open. An explicit `apply` with `strategy: "three_way"` is available only on the worktree lane: it runs Git's merge over overlapping text paths, records the strategy in the settled fact, and fails closed on a textual conflict without writing the parent. Container proposals remain whole-path. Preventive path claims and schedulers are declined for now; see [conflict-prevention-decision.md](./conflict-prevention-decision.md).

**Turn checkpoints.** `GoatherdTurnCheckpointer` (`internal/agent/runner/checkpoint.go`) adapts `goatherd.ScopeManager` to the loop's `TurnCheckpointer` interface. A checkpoint captures the workspace *and* the conversation, and a restore consumes it, so the two stay in step. This is per-attempt robustness inside a dispatch (a role sets `turn_checkpoints`), not a settlement mechanism — the worktree already makes the attempt disposable.

**Continuation.** An open worktree proposal can be carried forward instead of discarded. Its basis does not follow the ref it was seeded from: a continuation copies the source's params with `BaseRef`, `SeedFrom` and `SeedMode` cleared, and reseeds from the source's sealed workspace and recorded basis, exactly as `seed_from` threading does. `proposal continue` re-runs it for `extra_turns` more turns, seeded from its captured conversation and its sealed workspace state through `ForkFromOutput`, with the source proposal's recorded basis as the delta base, and seals a superseding proposal; the original is discarded so settlement stays consume-once. `proposal fork` re-runs the same way but leaves the original open, so one proposal can be branched into several continuations. The continuation is its own scope and world, so it cleans up at settlement like any other proposal. `ContinueRetainedRun` (`internal/dispatch/retained.go`) owns the path; the transcript is captured through a `jobs` context sink in `internal/agent/runner/task_runner.go` and seeded into the loop via `SubAgentConfig.SeedMessages`. Container-lane proposals cannot continue: their world ended at seal.

**Basis selection.** The basis — the state a proposal's delta is measured against and the state the child is seeded from — has three mutually exclusive sources: the parent's workspace captured at dispatch (the default), `seed_from` (a source proposal's sealed workspace and recorded basis), and `base_ref` (a caller-named ref). `base_ref` is resolved by `resolveBaseRef` (`internal/dispatch/baseref.go`) in the *parent's* repository before the worktree exists — `git rev-parse --verify --quiet <ref>^{commit}` for the peel, `git cat-file -e` to prove the object is present, `rev-parse <commit>^{tree}` for the tree — and that pair is turned into a `kerneltrace.WorkspaceState{Backend: "git", Revision: commit, Data: {head_sha, tree_sha}}`, the same shape a runtime `Capture` records. Seeding is not a checkout: the runtime creates every dispatch worktree with `git worktree add --detach <path> <HEAD>` and ignores its `SandboxSpec`, so the only reachable knob is the fork seed — `ForkOptions{Baseline, Seed}` is applied to the child's own sandbox (`reset --hard head_sha`, then `read-tree --reset -u tree_sha`) before the fork record exists. The synthesized state is therefore routed through `freshForkSeed`, which is what makes the seed and the baseline the same state by construction, so the recorded basis always describes the child's fork point. The ref name the caller used is persisted beside the resolved commit and tree, on the sealed basis record: it is a record of the REQUEST, so it does not go stale when the ref moves, and it is what lets a later reader see a caller-named basis as requested rather than as unexplained drift. Nothing re-resolves it.

**Threading.** `delegate(seed_from, seed_mode)` is the same seed with a different dispatch: a new role/prompt/toolset starts from the source proposal's sealed workspace (`seed_mode: workspace`, the default) or, same-role only, its captured conversation (`seed_mode: conversation`). The source proposal stays open. `resolveThreadSeed` (`internal/dispatch/retained.go`) resolves the source output, its recorded basis, and the optional conversation; provisioning forks through `ForkFromOutput`, so the child is seeded from the source workspace while its delta is measured against the source's basis. That makes threaded deltas cumulative and immune to host drift between the two dispatches. A workflow reaches the same threading through the host door: a proposal-lane delegate node that declares `seed_from` has its binding rendered to a proposal id the registry must hold OPEN (`internal/workflow/host/seed.go`, yaah-lsis), refused at the door before any world is provisioned otherwise; `continue_from`/`fork_from` stay declined on that surface. The workflow linearity proof (WF021) accepts a seeded repair arm — the source released after the seeded delegate, as the alternative to an arm that applies it — because a predecessor that another predecessor already waited for is dropped before exit states are combined (`incoming` in `internal/workflow/validate/proposal_flow.go`, yaah-m2b6). That is a change to the proof only: `seed_from` is a pinning read, so the source must be open at seed time and the run still owes it exactly one settle, ordered after the seeded reader; `incoming` never subsumes a `when:`-guarded predecessor, whose edge may be the only one still carrying its skip alternative, so a leak or a double settle behind a plain `when:` on that arm is still reported at the settle's own exit and wherever that state is unioned — every guarded join, and every run end it reaches directly.

**Durable proposals.** The sealed output is the durable record: the conversation rides in its execution snapshot, the result/failure note/stop reason/params/session id in its metadata, and the review diff is retained by the seal. At startup, `LoadProposalRegistry` rebuilds the registry from the kernel-recovered scopes + sealed outputs (`mgr.AllScopes()` / `mgr.OutputsForScope`) and reads those fields back, so a restarted session can list, show, settle, and continue the proposal. There is no sidecar; an output without proposal metadata is reported and skipped, and a transcript over the snapshot bound is omitted, never truncated. The review proposal half is recovered from the trace (`ScopeManager.MergeReview`), so settlement can still record its decision after a restart.

**Confinement.** Isolation is only real if the sub-agent's tools actually operate in the worktree, so the dispatch carries `SubAgentParams.Workdir`. `buildSubAgentRegistry` turns that into a per-scope `PathValidator` — rooted at the worktree, inheriting deny patterns and the approval callback, with a fresh approval cache — and `bash`/`powershell` use it as `cmd.Dir`. Confinement then rides that root: `agents.subagent.containment` jails writes to it, and `agents.subagent.network` governs egress from it.

**Teardown.** A worktree lives until settlement: `select`/`apply`/`discard` end the child scope and remove it, and `release` tears it down explicitly. A container world is destroyed at seal, so its manifest is the proposal and no live world remains to settle. A worktree left behind by a killed run is detected through the git worktree registry, cleared, and retried once on the next `Create`. Recovery reports stale entries instead of deleting them automatically.

**Limits.** A worktree checks out tracked files only, so gitignored build inputs must be recreated by `retained_worktree_bootstrap`. The worktree lane shares the host process, network, and object store; the container lane's boundary is the container. Egress is therefore a separate axis, not a side effect of isolation — see the [isolation vs egress matrix](./configuration.md#the-isolation-vs-egress-matrix) for what each lane governs and what it does not.

---

## Workflow execution

Files: `internal/workflow/spec`, `internal/workflow/ir`,
`internal/workflow/validate`, `internal/workflow/exec`,
`internal/workflow/host` (plus `discover`, `replay`, `store`, `trace`)

A workflow is one `yaah.workflow/v1` document taken through four stages, each
its own package with its own authority:

1. **Decode and resolve.** `spec` decodes and canonicalizes the document (YAML
   or JSON) and hashes it, so a run is identified by the bytes an author
   wrote. `ir` resolves that document into the immutable graph the executor
   walks: template paths expanded, ids scoped, node kinds fixed, the body of
   every container an ordinary sub-scope.
2. **Validate before anything runs.** `validate` judges the graph, not a run:
   WF001–WF037 across structure, values and binds, scope, reachability and
   cycles, authority, cost, and proposal linearity, plus the `Explain`
   summary (the authority union and the worst-case dispatch count) the CLI
   prints.
3. **Schedule.** `exec` is the deterministic core and nothing else: node
   lifecycle state, the ready queue, the concurrency cap, per-node attempts,
   join-all readiness, the fan-out/loop/branch/aggregate/select/gate rules,
   and the failure, skip and cancellation policy. `Apply` is the single state
   mutator — driver events go in, derived events (`node_ready`,
   `node_succeeded`, `retry_scheduled`) only ever come out — so there is no
   second in-memory graph to disagree with it, and no lock: one driver
   goroutine owns a `Run`. The package must never import `internal/tools`;
   every side effect leaves through the one narrow `Runtime` interface.
4. **Cross the door.** `host` is the door `exec` documents but cannot
   implement. It turns one `exec.Dispatch` into one `internal/dispatch.Run` on
   the report lane (role, prompt rendered from the compiled template segments,
   per-node model/turn/timeout overrides, typed output), mirrors the
   completion envelope back into the scheduler's `Completion` (pinned by
   `envelope_parity_test.go`), and performs the effects a deterministic core
   may not — writing an `emit` node's declared artifact path. A node the lane
   cannot honor is declined at the door with an error rather than run with a
   silently weaker meaning.

**Durability, resume, and replay.** With `--state`, the checkpoint is written
*inside* `Apply` — after folding the event, before returning — so an attempt, a
sealed proposal handle, and a settlement's intent each exist in the record
before the run can act past them. `resume` installs the reducer from that
checkpoint and dispatches only what the record does not show; a finished run is
final. `internal/workflow/replay` is an `exec.Runtime` built from a completed
run's checkpoint: it answers each dispatch from the record with zero model
calls, and refuses a missing record rather than filling the hole with one.

**Live progress.** `exec.Config.Progress` fires after every committed event
with a projection of it, so derived terminal states reach a view without
widening the sealed event set; the CLI maps those onto control-plane progress
and the TUI renders them as live node state. In session the whole surface is
two always-on tools: `workflow_list` names the discoverable documents and
`workflow_run` executes one behind the ordinary approval path.

---

## Tool execution

### Registry

File: `internal/tools/tools.go`

`NewRegistry()` pre-registers the built-in leaf tools. One shell tool is
platform-selected (`powershell` on Windows, `bash` elsewhere), so 35 of the
36 leaf tools register on a given OS:

| Category | Tools |
|---|---|
| Filesystem (read) | `read`, `ls`, `file_info`, `tail`, `checksum` |
| Filesystem (mutate — always need approval) | `write`, `append`, `edit`, `replace`, `delete`, `mkdir`, `rmdir`, `move`, `copy`, `move_tree`, `copy_tree`, `patch`, `bulk_files` |
| Search | `grep`, `glob`, `find` |
| Shell (always need approval) | `bash`, `powershell` |
| VCS / data (per-action approval) | `git`, `json_query` |
| Network | `webfetch` (read-only), `http` (per-action approval) |
| Go / dev tooling | `go_outline`, `go_test`, `go_mod`, `diff`, `staticcheck`, `bisect`, `go_refactor` (needs approval) |
| Utility | `calculate`, `question` |

Additional tools are registered by the CLI layer after `NewRegistry()`:
- `memory_search`, `memory_add`, `memory_delete`, `memory_update`, `memory_promote`, `memory_search_sessions`
- `skill`, `plan`, `todowrite`
- `delegate`, `list_subagents`, `subagent_jobs`
- `workflow_run`, `workflow_list` — the in-session workflow surface: list the
  discovered specs, then execute one through the same approval path as any
  other tool call (the search order is `internal/workflow/discover`, shared
  with the CLI, the TUI and ACP `workflow/list`)
- `toolbelt` — the lazy toolbelt's mount loader (see
  [lazy-toolbelt-design.md](./lazy-toolbelt-design.md))
- `wait_for`, `watch` — one predicate engine (`internal/wake`) with two faces:
  `wait_for` blocks inside the tool call (zero model turns); `watch` persists
  an armed predicate and delivers a batched wake follow-up when it fires, so
  a wait that outlives the turn needs no polling.
- `role` (host mode), `scope_ops` (single-scope control; registered when the scope manager is live), `supervise` (when `supervisor.policy: agent`), `proposal` (retained mode), `apply_out` (isolated workspace)
- Any MCP tools from connected servers

### The coop relay (`internal/coop`)

The CooperBench `coop` arm gives two workers a message channel; `internal/coop`
is yaah's (yaah-cny5, glossary §8 "Relay"). It is a host-owned, in-process bus —
addressed mailboxes keyed by a per-dispatch address (`developer-1`), a
per-recipient cursor so a note is read exactly once, and an append-only
transcript the bench reads after a run (`DelegateTool.CoopBus().Transcript()` —
the tool records the bus it created, and nil there means the arm was off). No
sockets and no goroutines: a
dispatch's jail admits only its worktree as writable and the arm runs under
`network: deny_all`, so a relay with a listener would be unmeasurable in its
own arm.

The worker-facing surface is the runtime-wired `relay` tool
(`internal/tools/relay.go`, actions `send`/`inbox`/`peers`), registered by
`buildSubAgentRegistry` only when `agents.subagent.coop` is on AND the role
names `relay` in its tool list — the `delegate`/`memory_*` precedent, not a
`leafTools` entry, because it needs the bus and the caller's own identity. With
the arm off, nothing is registered and no prompt names an address: the default
posture is unchanged, and the relay is never on the orchestrator's own surface.

Delivery is **pull-based**: a peer's note reaches a worker only as the result of
that worker's own `inbox` call, never as an injected user turn. That is what
keeps the run's context byte-identical until the worker asks for mail — the
non-perturbation property the supervision track rests on
([supervisor-policy-design.md](./supervisor-policy-design.md) §5) — and it keeps
peer text out of the `[STEER]` seam the guidance middleware owns.

Two environment gates then subtract from that set, because a tool that
cannot run in this session is per-call prompt cost that buys a failed
call later:

- **Go toolchain** — `go_test`, `go_mod`, `go_outline`, `go_refactor`,
  `staticcheck` are dropped when the project root is not inside a Go
  module (`GoToolAvailable`). The same rule already governed sub-agent
  registries; the main session now honours it too. `GoToolchainLeafTools()`
  and `IsGoToolchainTool` read one list, so the two paths cannot gate
  different tools.
- **Memory** — the four writers (`memory_add`, `memory_update`,
  `memory_delete`, `memory_promote`) are dropped in a one-shot session
  (`yaah "prompt"`): a single non-interactive turn whose store is typically
  discarded with its container, so a "saved finding" is output tokens spent
  on a note nobody will read. The two readers (`memory_search`,
  `memory_search_sessions`) are dropped only when the store holds nothing to
  recall — no live memory entry and no past session messages. Recall stays
  useful in one shot against a populated store, and the prompt preloads only
  50 entries with no query, so anything past that cap is reachable only
  through `memory_search`. A fresh `YAAH_HOME` (CI, benchmarks, a throwaway
  container) is empty, so all six drop there and the measured floor holds.
  The `## Memory Guidelines` prompt block is split the same way and rendered
  from what the registry actually holds, so the prompt never advertises a
  tool that is not registered — and a recall-only session is told it cannot
  save rather than being left to discover it by calling a writer.

Both gates resolve **once**, at wiring time. The tools array is part of
the cached prompt prefix, so a set that changed mid-session would
invalidate the provider's cache on every later call and cost more than
the schemas save. Dropped names are recorded in the session's
`workspace_omitted_tools`, keeping "the model didn't" distinguishable
from "the model couldn't".

### Workspace seam (`internal/tools/substrate/workspace.go`)

Every filesystem and process operation a tool performs goes through one interface, so a single tool implementation can run on the host during a normal session and inside an isolated substrate during an isolated run:

```go
type Workspace interface {
    ResolvePath(path string) (string, error)      // containment
    ResolveWritePath(path string) (string, error) // + harness-config guard
    WorkDir() string                              // cwd for relative paths and commands
    Join(elem ...string) string                   // sandbox uses POSIX syntax
    Local() bool                                  // is this the host filesystem?
    Shell() (string, string)                      // ("sh","-c") or ("pwsh","-Command")
    ReadFile(ctx, path) ([]byte, error)
    WriteFile(ctx, path, data, perm) error        // atomic
    Append(ctx, path, data, perm) error
    ReadRange(ctx, path, offset, length) ([]byte, error)
    Stat(ctx, path) (fs.FileInfo, error)
    Lstat(ctx, path) (fs.FileInfo, error)
    ReadDir(ctx, path) ([]fs.DirEntry, error)
    Remove(ctx, path) error
    RemoveAll(ctx, path) error
    MkdirAll(ctx, path, perm) error
    Move(ctx, src, dst) error
    Copy(ctx, src, dst) error
    Exec(ctx, ExecRequest) (ExecResult, error)
}
```

Two implementations; `WorkspaceSetter` is the separate port the registry
injects through:

| | Backing | Writes | Exec |
|---|---|---|---|
| `LocalWorkspace` | the host filesystem, through the session's `PathValidator` | temp file plus rename (crash-safe) | `exec.CommandContext`, combined output |
| `SandboxWorkspace` (`workspace_sandbox.go`) | a `goatherdsandbox.Sandbox` | temp file plus rename **inside** the sandbox | in-band through the sandbox |

**Injection.** `Registry` carries both a `PathValidator` and a `Workspace`. Setting only a validator — which every existing caller does — derives a `LocalWorkspace` from it, so migrating a tool needs no change at its construction site. Both are injected into each tool, because unmigrated tools still need the validator. `SetWorkspace` overrides the derived workspace with an isolated one.

**Why this is the prerequisite for a container backend.** Pointing the tools at a host-visible mount would isolate the *files* while leaving the *processes* on the host, which defeats the purpose of a container. `SandboxWorkspace` therefore routes commands through the sandbox, and `PowerShellTool` refuses a non-local workspace through `requireLocal` rather than silently running the command somewhere the caller did not intend.

Every filesystem tool routes its I/O through a `Workspace` — including the
process-spawning tools (`git`, `diff`, `go_mod`, `go_test`, `staticcheck`,
`bisect`), which run with the workspace as their working directory. A
sub-agent's tools therefore act on its worktree, not the yaah process's cwd.

**Host-only by design (3).** `role` (manages harness role files the host reads), `background_process` (drives the in-memory host process manager), and `go_refactor`, whose dependency view uses `imports.Process` and `importer.Default()` export data from the host toolchain. Its project-file reads and writes go through the injected `Workspace`; what keeps it host-only is dependency metadata, not source access. Isolating it means providing that metadata inside the sandbox, not swapping calls.

**Isolation gate.** `Registry.SetWorkspace` refuses a non-local workspace, reporting unmigrated and host-only tools as separate categories. The refusal is unconditional with respect to the markers, so a forgotten annotation cannot silently weaken it; the markers only produce those diagnostics. `TestRegistry_EveryToolIsClassified` requires every registered tool to be a `FilesystemTool`, a `HostOnlyTool`, or on a short deliberate non-filesystem allowlist, so an unclassified tool fails the build rather than becoming an isolation hole.

The gate turns on which host-only tools a registry holds. The default
`NewRegistry()` refuses an isolated workspace because it contains
`go_refactor`; a sub-agent registry whose role profile excludes the three
host-only tools (`role`, `background_process`, `go_refactor`) is accepted.
The orchestrator runs on the host; a dispatched sub-agent can run isolated.

### Argument contract

Every built-in tool decodes arguments strictly (`internal/toolargs`, aliased in
`internal/tools`): the accepted keys come from the tool's own schema
(`properties`), unknown keys return an `UnknownArgumentError` naming them and
listing the allowed set, and the schema advertised to the model is closed with
`additionalProperties: false`. A typo such as `dryrun` for `dry_run` fails the
call instead of silently taking the default — which, on `replace`, `bulk_files`
or `go_mod`, was the destructive action. Valid calls are unchanged, and the
numeric-string coercion some tools accept is preserved.

### Declared capabilities and danger policy

`internal/toolcontract/capability.go` declares every built-in (and cmd-level)
tool's effects (`read`, `mutate`, `exec`, `network`), its danger policy
(`none`, `classifier`, `always`, or a reasoned safe exception), and whether it
belongs to the read-only inspection surface. `capability_test.go` fails when a
built-in or cmd-level tool is registered without a policy, when a mutating,
executing or network tool has no danger declaration, or when a policy claims a
classifier the tool does not implement.

The four derived sets read the table rather than keeping lists of their own:
`permissions.IsMutatingFileTool`/`MutatingFileTools`, `agent.isInspectionTool`,
`agent.alwaysDangerous`, and `tools.LeafToolUsesHostNetwork`.
`capability_test.go` enforces the table's completeness, and danger
classification fails closed: a tool the table does not declare is treated as
dangerous.


### Tool execution flow (`executeAndCollect` — middleware path)

```
executeAndCollect(ctx, calls, messages):
  for each tool call:
    spawn toolDispatch.run:
      1. Acquire subAgentSem (delegate only) and toolConcurrency semaphores
      2. Publish ToolStartEvent; start the tool span
      3. Registry.Execute(ctx, name, args)
      4. Parse escalation/watchdog data; truncate with spill
      5. Publish ToolEndEvent; emit hooks
    collect results in call order
    build []ToolResult for middleware
    append tool result messages to *messages and persist
```

Approval is not checked here: the `approval` middleware strips denied calls in
`PostModel` and supplies synthesized results through `Step.SynthesizedResults`,
which `executeToolPhase` merges before dispatch.

### Dangerous tools

Tools implement the `DangerClassifier` interface (`internal/tools/tools.go`) to
declare whether they require user approval:

```go
type DangerClassifier interface {
    IsDangerous(argsJSON string) bool
}
```

Tools that always require approval (the filesystem mutators `WriteTool`,
`EditTool`, `ReplaceTool`, `DeleteTool`, `PatchTool`, and the shells
`BashTool`, `PowerShellTool`) return `true` unconditionally. `GitTool`,
`JSONQueryTool`, and `HTTPTool` classify per-action by inspecting their JSON
arguments — e.g. `git add`/`commit` are dangerous while `git status`/`diff` are
not. `GoRefactorTool` and `PlanTool` also implement the classifier. Tools that
are never dangerous (`ReadTool`, `GrepTool`, `GlobTool`, etc.) simply don't
implement the interface.

`Loop.classifyGate` (`agent_safety.go`) checks whether a tool implements
`DangerClassifier` and calls `IsDangerous` when present. The approval
middleware (`pipeline/approval.go`) uses this single path for all tools, and
also applies `MCPApproval` to MCP-served tools.

All file-path-accepting tools support `~` expansion via `expandHomeDir()`
in `helpers.go`. Shared filesystem helpers (`rgAvailable`, `commonIgnoreDirs`)
also live there; output truncation (`truncateOutput`) lives in `result.go`
with the other result caps.

---

## Context management

### Three-tier architecture

yaah uses a **three-tier** context management system to prevent conversation
history from exceeding the model's context window:

| Tier | Mechanism | Cost | When |
|------|-----------|------|------|
| 0 — Soft-prune | Elide stale tool-output content (no LLM call) | ~µs | Before each LLM call (`PrepareStep`) and after each tool batch (`PostTool`) |
| 1 — Compaction | LLM-powered summarization of old messages | ~tokens | Proactive (50% window) or reactive (overflow) |
| 2 — Trim | Deterministic oldest-message removal (no LLM) | ~µs | Fallback when LLM summarization fails |

Compaction is triggered proactively when effective tokens reach 50% of
`ContextWindow` or raw (cache-inclusive) tokens reach `raw_compaction_threshold`
(default 0.5; the zero value falls back to 0.25), with a 64K minimum target
floor; reactively when the provider signals context overflow; or when the
message count exceeds `CompactMaxMessages` (regardless of token estimates — guards against
unbounded message accumulation when pruning keeps effective tokens below
the token threshold).

**Files:** `internal/agent/pipeline/pruner.go`, `internal/agent/pipeline/softprune.go`,
`internal/agent/agent_prune.go`, `internal/agent/agent_context.go` (`*Loop` methods:
`compactContext`, `trimContext`, `ForceCompact`), `internal/agent/context_manager.go`
(`ContextManager` — compaction/trim policy and state), `internal/agent/context/`
(pure helpers: `MessageTokens`, `PreflightTokens`, `SplitTail`, `PruneMessages`,
`ChunkSplit`, truncation) — a leaf package with no `internal/agent` imports.

### Tier-0: Soft-prune (`Pruner`, `SoftPruneMiddleware`)

Before compaction ever fires, the `SoftPruneMiddleware` reclaims context by
eliding most of the *content* of stale tool-result messages. The tool message
itself stays in the conversation (preserving the `tool_call_id` linkage required
by the Chat Completions wire format), but its body is replaced with a bounded
excerpt: a notice naming the tool, its primary argument, and the original byte
count, followed by the first 20 and last 10 lines (byte-capped so a single huge
line cannot defeat the bound):

> `[output pruned — 12345 bytes; read internal/tui/infopane/infopane.go]`
> `<first lines ...>`
> `[... 70 lines omitted ...]`
> `<last lines ...>`

Results smaller than 300 tokens are kept whole, and the newest tool-call batch
is protected while it is still the tail of the conversation. Both avoid pruning
something the model is about to use, which would force an identical refetch.

Before the walk, `Pruner.Mark` applies the pressure gate: while the estimated
request payload is below `context_window * prune_pressure_fraction` (default
0.35) it selects no candidate at all and writes no spill. The gate sits below
`compaction_threshold` on purpose — compaction runs earlier in the pipeline, so
a gate at or above that threshold would never fire, which is why
`prune_pressure_fraction` is refused at or above it.

The algorithm (`Pruner.Mark`) then walks messages backwards from the most
recent, shielding:
- The newest tool-call batch (while no user message follows it)
- The last `MinTurns` user turns (default 2)
- The last `ProtectTokens` tokens of tool output (default 20,000)
- Results from `ProtectedTools` (default: `skill`, `delegate`)

Walk termination boundaries (cheap per-turn cost):
- A non-index-0 system message (compaction summary — older is already summarized)
- Already-pruned tool messages are skipped (continue), allowing the walk to
  find newer unpruned messages between the protected turn window and the
  first pruned block. The system-message boundary is the walk's only hard
  termination guarantee; without a prior compaction the walk scans to index 0.

After compaction rebuilds the message list, the pruned set is reset so the fresh
tail is re-evaluated from scratch.

`Pruner.Filter` produces a copy of the message slice with stubbed content at
request-build time (before the provider call). When nothing is pruned (early
session), the fast path returns the input slice unchanged — zero allocation.

Observability: `context.prune` JSONL hook events and `prune` OTel spans (child of
the turn span) record every Mark pass, including "considered, decided not to"
outcomes.

### Token estimation

Primary: the API-reported cache-inclusive prompt size
(`LastPromptTokensInclusive`) for display; compaction uses the provider-shaped
`LastPromptTokens` (see usage shapes above).
Fallback (first call, before any API response): `PreflightTokens()` which
uses a `len(content) / 4` heuristic with a configurable multiplier
(`EstimateFactor`, default 1.3) to compensate for provider tokenizers
systematically undercounting code and JSON payloads.

### Mid-tool-loop compaction

Compaction is safe to run even while the model is mid-tool-loop. The
token-budgeted `SplitTail` split (`internal/agent/context`) is
boundary-aligned: it never cuts a tool-call/result pair, so compacting during
a tool loop preserves tool-call linkage and the model can continue without a
bricked conversation.

### Pre-compaction pruning (`PruneMessages`)

Before the LLM summarizer call, old messages outside the preserved tail are
pruned to reduce token load:

- **Tool outputs** (>2K chars): Replaced with compact markers like
  `[tool grep output — 142 lines, 8192 chars]`
- **Assistant summaries** (>2K chars, no tool calls): Truncated with
  head+tail preservation (⅔ head + ⅓ tail)

This reduces the summarizer's input by ~80% while preserving enough
information for a useful summary.

### Preservation budget

Instead of a fixed message count, yaah uses a **token-budget approach**:
keep as many recent turns as fit in 25% of the context window, with:

- A 2K–8K clamp: `min(8000, max(2000, floor(window * 0.25)))` so huge
  windows don't over-preserve and small windows keep a usable floor
- **Boundary alignment**: the split lands on turn boundaries
  (user → assistant → tool results), so a tool-call/response pair is never
  split — walking backward over turns, and forward within an oversized turn
  to find the earliest message that fits
- **User-message anchor**: the most recent user message is always in the
  tail (when its turn fits the budget), preventing the active task from
  being summarized away

### LLM-powered compaction (`compactContext`)

1. Check the anti-thrashing guard: skip if the last 2 compactions each saved less than `max(ContextWindow/20, 2000)` tokens (~5%, with a 2K floor).
2. Check token budget: compute effective tokens — when cached prompt
   tokens are reported (`LastCachedPromptTokens > 0`), subtract them from
   `LastPromptTokens` so heavily-cached conversations don't over-trigger
   compaction. If `effectiveTokens <= ContextWindow * threshold`, return.
3. Compute the preservation split via token budget + boundary alignment.
4. Prune old messages via `PruneMessages()`.
5. Send pruned history to the LLM summarizer with a structured prompt
   (`## Goal`, `## Constraints & Preferences`, `## Progress` with
   `### Done` / `### In Progress` / `### Blocked`, `## Key Decisions`,
   `## Next Steps`, `## Critical Context`, `## Relevant Files`). The request
   leaves `max_tokens` unset, so the provider's configured/default output cap
   applies (`providers.<name>.max_tokens` or the provider default).
6. On re-compaction (second+), passes the previous summary to the LLM and
   asks it to **update** rather than re-summarize from scratch, preserving
   continuity across multiple compactions.
7. Replace old messages with a system message containing the summary.
8. Track compaction effectiveness: if savings fall below
   `max(ContextWindow/20, 2000)` tokens (~5%, with a 2K floor), increment the
   anti-thrashing counter. After 2 consecutive ineffective compactions, skip
   further compaction.
9. If the LLM call fails or returns empty, try chunked compaction when the old tail is large enough; otherwise fall back to `trimContext()`.

### Usage shapes and the context display

Providers report prompt usage in two shapes:

- **OpenAI-compatible:** `prompt_tokens` already includes cache reads.
  `PromptIncludesCache` is set to `true` at decode time.
- **Anthropic-shaped:** `input_tokens` excludes cache reads, which arrive
  separately as `cache_read_input_tokens`. `PromptIncludesCache` stays
  `false`.

`Usage.InclusivePromptTokens()` normalizes both (`prompt + cache` for
Anthropic, `prompt` for OpenAI), including streamed aggregates where
`PromptTokensDetails` is nil. The views read `LastPromptTokensInclusive`, so the context percentage uses the
real context size. Compaction keeps using the provider-shaped
`LastPromptTokens` for its raw gate; this display change does not alter the
compaction thresholds.

### Sub-agent result capping

Sub-agent results are capped by `resolveOutputLimit` (per-call limit, then
role config, then the 50 KiB default) and truncated head-only with an
explicit `...[sub-agent output capped at N]` marker. A separate 25%-of-context
trim bounds the result before it reaches the orchestrator.

### Overflow recovery

When the provider returns a context overflow error, `llm.Client.Call`
triggers an aggressive compaction at 40% of the window (up to 3 attempts)
before retrying. The proactive path is the `compaction` middleware's
`PrepareStep` hook, which uses `PreflightTokens()` (`internal/agent/context`)
with the configurable `EstimateFactor` (default 1.3) before the first API
call.

### Truncation fallback (`trimContext`)

Removes oldest messages one at a time until the token budget is met. Always
preserves the system message at index 0.

---

## Session persistence

File: `internal/agent/persist.go` (`SessionPersister`)

When `Loop.Persister` has a database, every message is persisted to SQLite
as it is appended. This enables session resume across process restarts and
crash recovery.

### Persistence points

| Point | What | Where |
|---|---|---|
| First turn | System prompt + user message | `Loop.initMessages` (`lifecycle_init.go`) |
| Subsequent turns | User message only | `runMiddleware`, before loop entry |
| Assistant response | Content + tool calls (serialized as JSON) | `runMiddleware`, after `LLM.Call` |
| Tool results | Result content, call ID, tool name | `executeAndCollect`, after each tool execution |
| Compaction summaries | New synthetic messages; the persister rebases indices | `ContextManager.OnMessagesReplaced` / `SessionPersister.Rebase` |

### Message conversion

`types.Message` → `memory.Message` mapping:

- `Content`: serialized as-is; empty assistant content with tool calls gets a synthetic `[tool:name] args` representation
- `ToolCalls`: serialized as JSON array; deserialized on load
- `ToolCallID`: preserved for tool result messages (required for OpenAI round-trip)
- `ToolName`: the tool name for tool result messages

### Resume flow

```
yaah --resume <session-id> "continue"
  → newAgentSession loads messages from DB
  → Populates s.messages with the full conversation history
  → If last message is an assistant message with pending tool calls,
    injects an interruption notice as a system message
  → loopBuilder calls persister.SetMsgIdx(s.msgIdx) so new messages
    get the correct DB indices
  → Loop runs normally, appending new messages to both memory and DB
```

### Error handling

`SessionPersister.Persist` logs errors via slog (`slog.Warn("db persist
failed", ...)`, which the default handler routes to stderr) but never returns
them. The agent loop continues even if the database is
unavailable. The persister does not advance the message index on a failed
insert.

### Two stores

Session state lives in `state.db`; the append-only Goatherd evidence and
recovery record lives in `trace.db`. They intentionally overlap in message
content and are not replicas. See [storage.md](./storage.md) for the ownership,
fidelity, and retention contract.

---

---

## Run record (protocol-neutral tasks)

Files: `internal/runs/runs.go`, `internal/runs/state.go`

> **Status: design skeleton, not a live component.** `internal/runs` has no
> consumers today — no A2A adapter reads it yet —
> and its persistence is deliberately unimplemented. The invariants below are
> the contract planned adapter work is reviewed against; the package's own
> doc comments are future tense.

A run is a unit of work a caller starts and can poll until it settles: the
shared shape intended for yaah's task-style surfaces. The planned A2A
adapter would project onto it, so the record is deliberately protocol-neutral
(yaah-okj0.1). The four constraints below are the contract adapter work is
reviewed against:

1. **No protocol types in the record.** Nothing in `internal/runs` knows
   about JSON-RPC ids, A2A task objects, or artifact parts. Adapters encode a
   `Run` into their own wire shape at the edge; the record never stores a
   protocol spelling, so adapters cannot disagree about what a run is.
2. **`State` is THE enum.** Task-style adapters read it and translate at the
   edge; none keeps a second copy of lifecycle state. The six values are
   `queued`, `working`, `input_required`, `completed`, `failed`, and
   `cancelled`; `input_required` is a live state, not a terminal one.
3. **Pending keys are stable for the run's lifetime.** Adapters dedupe input
   requests across polls; a re-minted key would read as a second question, so
   `Pending.Key` is minted once and answered by the same key.
4. **The record persists in the memory DB (`internal/memory`), next to
   sessions — not in a process map.** A run that was live when the process
   died is reported failed/interrupted, never working. (Constraint only;
   persistence lands with the adapter that needs it.)

The zero value is a queued, live run: `StateQueued` is the iota zero, so a
record that was minted but never started reads as live, and `Terminal()` is
true only for the three settle states. Helpers are minimal on purpose —
`Terminal()`, `PendingByKey(key)`, and `DuplicatePendingKeys()` (a uniqueness
guard; it refuses to guess which duplicate is real). There is no state
machine and no transition validation: those belong to the surfaces that drive
runs, not the record they share.

---

---

## Semantic memory search

Files: `internal/embedding/embedding.go`, `internal/embedding/gguf.go`,
`internal/memory/memory_vector.go`, `internal/memory/memory_search.go`,
`internal/memory/vec.go`, `internal/memory/message_repo.go`,
`internal/tools/memory.go`

yaah optionally stores vector embeddings alongside memory entries and session
messages, enabling semantic search via cosine similarity. The system works in
five stages:

### 1. Embedding model (`Embedder` interface)

```go
type Embedder interface {
    Embed(ctx context.Context, text string) (Embedding, error)
}
```

`HTTPEmbedder` implements this by calling an OpenAI-compatible
`/v1/embeddings` endpoint — this works with LM Studio, Ollama, llama.cpp,
and any cloud provider. The model is configured via the `embedding` config
stanza, which references a provider's `base_url` (e.g. `lmstudio` →
`http://127.0.0.1:1234/v1`).

### 2. Storage (`embedding` BLOB column)

Both the `memory` and `messages` tables carry an optional `embedding BLOB`
column. Embeddings are serialized as little-endian
float32 arrays. At startup, `ReconcileEmbeddings` (memory) and
`ReconcileMessageEmbeddings` (messages) backfill entries that were created
before the embedding provider was configured, re-embed rows left at a stale
width by a model swap, and re-mirror rows whose BLOB landed but whose vec0 row
did not (a crash between the two writes).

The `memory.embedding` and `messages.embedding` BLOBs are mirrored into
`memory_vec` and `messages_vec` `vec0` virtual tables (the bundled
`sqlite-vec` extension, CGo-free) that serve the nearest-neighbour search. The
BLOB stays the source of truth; the `vec0` tables are derived indexes that are
built lazily and recreated when the embedding width changes (a model swap).

### 3. Embed-on-save

- **memory**: `MemoryAddTool.Execute` calls `AddMemoryDedup`, then
  `EmbedMemoryAsync`, and waits for the embedding to be stored so new
  entries are immediately searchable. `embMu` guards the `embedder` field,
  not SQL or network calls.

- **messages**: `AddMessage` fires `embedMessageAsync` in a background
  goroutine (user and assistant messages only; tool results are skipped).
  The agent loop never blocks on embedding — the DB stays open for the
  life of the yaah process, so goroutines complete naturally.

### 4. Search (`SearchMemoryVector` / `SearchMessagesVector`)

`SearchMemoryVector` embeds the query (`EmbedQuery`, applying the query-side
prefix for nomic-style models) and runs a `vec0` nearest-neighbour query over
`memory_vec`, joining back to `memory` for the entry fields. `vec0`'s cosine
distance equals `1 - CosineSimilarity`, so the score is inverted to match.
`scope` and `superseded_by` are `vec0` metadata columns, so the KNN `k` counts
only rows matching those predicates. When `memory_vec` has not been created
yet (the embedder only became reachable after startup), the path falls back to
the pre-index brute-force scan: scan all non-null `embedding` rows and compute
`CosineSimilarity` in Go.

`SearchMessagesVector` runs the same vec0 nearest-neighbour search over
`messages_vec`, joining back to `messages` for the content. Messages carry no
scope/superseded tier, so the index holds only the vector and the search
filters nothing at the index.

### 5. Tool dispatch

Both `memory_search` and `memory_search_sessions` try vector search first
(`memory_search` skips it when a tag filter is set; session search skips it
for an empty query).
If the embedder is nil, the embedding call fails, or no vector results are
found, they fall back to FTS5 keyword search. The CLI memory commands
(`yaah memory add` / `yaah memory search`) load config and set the embedder
independently (they open their own short-lived DB connections).

### Scope tiers

Every atom carries a `scope`: `global` outlives a session, `session` is
distilled from one conversation. `memory_search` filters to `global` by
default, because session atoms are a single conversation's working context and
must not surface in an unwidened recall. Naming `scope:"session"` reaches atoms
distilled from earlier conversations — they persist until pruned (30 days
unused, or an explicitly deleted session) — and `scope:"all"` spans both.
`all` is a filter, never a stored tier: `memory.NormalizeScope` rejects it on
write, so no row can be created invisible to a `scope = ?` predicate. A call's
`scope` argument outranks the tool's instance default, which exists so an
unwidened search stays global rather than so a search can never be widened.

### Cosine similarity

```go
func CosineSimilarity(a, b []float32) float32 {
    if len(a) != len(b) { return 0 }
    var dot, normA, normB float32
    for i := range a {
        dot += a[i] * b[i]
        normA += a[i] * a[i]
        normB += b[i] * b[i]
    }
    if normA == 0 || normB == 0 {
        return 0
    }
    return dot / (float32(math.Sqrt(float64(normA))) * float32(math.Sqrt(float64(normB))))
}
```

`vec0` stores vectors as little-endian float32 BLOBs — the same encoding as the
`embedding` column — and applies its cosine metric over the indexed set. The
brute-force scan remains as the fallback for the pre-index window and for
stores too small to need the index.

## Hook events

File: `internal/agent/events/hookevent.go`

yaah emits structured JSONL events to `<HookDir>/<session-id>.jsonl` for external agent integrations (e.g. entire-agent-yaah). Events are fire-and-forget — failures are silent and never break the loop.

### Event types

| Event | Emitted when |
|---|---|
| `session.start` | First `Run()` call for a new session |
| `session.end` | `Run()` returns (with `exit_reason` field) |
| `turn.start` | Start of each iteration (with `turn` number) |
| `tool.start` | Before each tool execution (with `tool_name`, `tool_args`) |
| `tool.end` | After each tool execution (with `tool_result`, `duration_ms`, `tool_error`) |
| `context.prune` | After each tool batch — soft-prune outcome (with `prune_reason`, `prune_candidates`, `prune_marked`, `prune_reclaimed`, `prune_protected`, `prune_committed`, `prune_total_marked`) |
| `conflict.check` | Every turn when a `ConflictTracker` is present |
| `conflict.detect` | When parallel workers diverged on a path or left unknown shell mutations (with `conflict_files` count) |
| `wait.start` | When a `wait_for` call starts (with `wake_kind` and the call timeout in `duration_ms`) |
| `wait.end` | When a `wait_for` call ends (with `wake_kind`, `wake_state` = fired/timed_out/interrupted/errored, and `duration_ms`) |
| `watch.arm` | When a watch is armed or re-armed after resume (with `wake_id`, `wake_kind`) |
| `watch.fire` | When a watch fires, expires, or is dropped (with `wake_id`, `wake_kind`, `wake_state`, `wake_missed`) |
| `watch.cancel` | When a watch is cancelled (with `wake_id`) |

### HookEvent struct

```go
type HookEvent struct {
    Event      HookEventType `json:"event"`
    SessionID  string        `json:"session_id"`
    Timestamp  int64         `json:"timestamp_ms"`
    Model      string        `json:"model,omitempty"`
    Prompt     string        `json:"prompt,omitempty"`
    Turn       int           `json:"turn,omitempty"`
    ToolName   string        `json:"tool_name,omitempty"`
    ToolArgs   string        `json:"tool_args,omitempty"`
    ToolResult string        `json:"tool_result,omitempty"`
    DurationMs int64         `json:"duration_ms,omitempty"`
    ToolError    string        `json:"tool_error,omitempty"`
    ExitReason   string        `json:"exit_reason,omitempty"`
    ConflictFiles int          `json:"conflict_files,omitempty"`
    PruneReason   string        `json:"prune_reason,omitempty"`
    PruneCandidates int         `json:"prune_candidates,omitempty"`
    PruneMarked     int         `json:"prune_marked,omitempty"`
    PruneReclaimed  int         `json:"prune_reclaimed,omitempty"`
    PruneProtected  int         `json:"prune_protected,omitempty"`
    PruneCommitted  bool        `json:"prune_committed,omitempty"`
    PruneTotalMarked int        `json:"prune_total_marked,omitempty"`
    // wait.* / watch.* — the predicate kind, never its target.
    WakeKind   string `json:"wake_kind,omitempty"`
    WakeState  string `json:"wake_state,omitempty"`
    WakeID     string `json:"wake_id,omitempty"`
    WakeMissed bool   `json:"wake_missed,omitempty"`
}
```

---

## Streaming

File: `internal/agent/llm/stream.go` (`runStream`, `assembleStreamed`), `internal/agent/events/events.go`

When the provider implements `StreamProvider` **and** `OnToken` is non-nil (a broker/View is active), `llm.Client.Call` selects the streaming path and `runStream()` assembles the response; `lifecycle_init.go` wires the client's token/thinking callbacks to broker events. The path:

1. Reads from a `<-chan StreamChunk`.
2. Accumulates `delta.Content` into a string builder, publishing each chunk as a `TokenDeltaEvent` to the internal broker.
3. Accumulates `delta.ReasoningContent` separately, publishing as `ThinkingEvent`.
4. Assembles tool calls from streamed deltas (by index), ordering them before returning.
5. Rejects truncated streams (`finish_reason == "length"` with pending tool calls).

**Event flow:** Instead of direct callbacks, streaming deltas and tool lifecycle events are published to the `pubsub.Broker[Event]`. Consumers (TUI, REPL) receive them via their `View.HandleEvent` implementation. The broker is created internally when `Loop.View` is set — callers never touch it.

Events published during streaming and tool execution:

| Event type | When | Fields |
|---|---|---|
| `TokenDeltaEvent` | Each streamed content delta | `Text string` |
| `ThinkingEvent` | Each reasoning/thinking delta | `Text string` |
| `FlushEvent` | Model finishes a streaming segment | `Content string` |
| `ToolStartEvent` | Before tool execution — also for a call the engine never runs (cancelled while queued, or removed by middleware), immediately followed by its end | `Key string` (session-unique call identity); `ID int64` (run-scoped ordinal, not an identity); `Name, Args string`; `TurnID string` (the run's turn id) |
| `ToolEndEvent` | After tool execution — or right after the start for a call the engine never ran | `Key string`; `ID int64` (run-scoped ordinal, not an identity); `Name, Args, Result, Error string`; `Duration time.Duration`; `Outcome types.ToolOutcome` (structured status: ok, error or cancelled; zero value = unknown); `Truncated bool` (the cutter's verdict); `ResultBytes int` (untruncated size); `TurnID string` (the run's turn id, same value as the rows' `turn_id`) |
| `SubAgentStartEvent` | Sub-agent begins | `SubAgentID, Role, Model, Prompt string` |
| `SubAgentEndEvent` | Sub-agent completes | `SubAgentID, Role, Model, Prompt, Error, Result string`; `Duration time.Duration` |
| `DoneEvent` | Agent loop finishes | `Response, Error, FinishReason, ResponseModel string`; `ContextTokens, ContextWindow, LastPromptTokens, LastPromptTokensInclusive int`; `Usage` |

## Provider interface

File: `internal/agent/llm/types.go`

```go
type Provider interface {
    Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error)
}

type StreamProvider interface {
    Provider
    SendStream(ctx context.Context, req types.ChatRequest) (<-chan types.StreamChunk, <-chan error)
}
```

The `internal/providers/` package implements OpenAI Chat Completions and Anthropic Messages API clients. Providers are resolved by the CLI layer from `~/.yaah/config.yaml` and passed to `Loop.Provider`. `config.Provider.API` (`"openai"`, `"anthropic"`, or `"copilot"`) determines which client is created — both implement the same `Provider` + `StreamProvider` interfaces.

---

## Engine-View architecture

Files: `internal/agent/events/events.go`, `internal/agent/view.go`, `internal/pubsub/broker.go`

The agent loop communicates with consumers (TUI, REPL, sub-agent runner) through a single typed event interface. View delivery is broker-based; a few control hooks (`ApproveFn`, `ContinueAfterMaxIter`, `OnUsage`, `OnSubUsage`) remain on the loop.

### Event interface

All events implement the sealed `Event` interface via an unexported `eventMarker()` method. This prevents external packages from adding new event types — the engine owns the event contract:

```go
type Event interface {
    eventMarker()
}
```

Concrete event types (all pointer receivers for clean nil checks in type switches):

| Event | Description |
|---|---|
| `TokenDeltaEvent` | Streaming token delta from the model |
| `ThinkingEvent` | Reasoning/thinking text (DeepSeek R1, Claude) |
| `FlushEvent` | Streaming segment complete; content should be committed to the message list |
| `ToolStartEvent` | Tool execution begins (name + args) |
| `ToolEndEvent` | Tool execution completes (name, args, result, duration, error, structured outcome, truncation metadata) |
| `SubAgentStartEvent` | Sub-agent dispatch begins (role, model, prompt) |
| `SubAgentEndEvent` | Sub-agent dispatch completes (role, duration, error) |
| `EscalationEvent` | Sub-agent raises a structured escalation (severity, summary, detail, suggestion) |
| `TitleSetEvent` | The session's first user message derives a title; `session/list` and `session_info_update` read it back |
| `AgentChangedEvent` | Session persona start/switch announcement (persona name, read-only flag, in-band notice naming the persona and the regime it enforces) |
| `ModeChangedEvent` | The session's mode axis changed; views refresh their read-only posture |
| `WakeEvent` | A harness wake reached the loop — an armed watch digest or a background delegate completion (`Text` is the model-facing prompt, `Summary` the condition-only hot-pink TUI fire row) |
| `DoneEvent` | Agent loop finishes (response, error, context stats) |
| `CompactionStartedEvent` | Context compaction begins (before/target tokens, reason) |
| `CompactionDoneEvent` | Context compaction finishes (before/after tokens, savings %, method, elapsed) |
| `SteerIngestedEvent` | The loop took the queued steer(s); a view settles its pending steer rows (must-deliver) |
| `FollowUpIngestedEvent` | The follow-up drain ran at a turn boundary; a view settles its pending follow-up rows (must-deliver) |

### View interface

Consumers implement `agent.View`:

```go
type View interface {
    HandleEvent(Event)
}
```

`HandleEvent` is called sequentially from a dedicated forwarder goroutine — implementations must be safe for use from a single goroutine. The agent loop does not call `HandleEvent` concurrently.

### BrokerView adapter

`BrokerView` adapts a `pubsub.Broker[Event]` subscription into a `View` by running a forwarder goroutine that reads from the subscription channel and calls `HandleEvent` on the target view.

```go
broker := pubsub.NewBroker[Event]()
bv := agent.NewBrokerView(broker, myView)
defer bv.Close()
// ... publish to broker ...
```

The agent loop creates the broker and `BrokerView` internally in `applyDefaults` when `Loop.View` is set. Lifecycle: create in `applyDefaults` → publish events during `Run` → close broker on `Run` return.

### Consumers

| Consumer | View impl | File |
|----------|-----------|------|
| TUI | `App.HandleEvent` (type switch; `App` is the `agent.View`) | `internal/tui/proxy.go` |
| REPL | `terminalView` | `cmd/yaah/view_terminal.go` |
| Web | `sseView` | `cmd/yaah/web_view.go` |
| Sub-agents | `agent.NoopView` | `internal/agent/runner/runner.go` |
| ACP serve | `acp.View` + `acp.ViewWithWrite` | `internal/acp/view.go` |

Control-plane messages (todos, questions, approvals, model lists) use `control.Msg` (`internal/control`) — a separate channel from the broker events.

---

## TUI architecture

Files: `cmd/yaah/tui.go`, `internal/tui/`

The TUI is a [tview](https://github.com/rivo/tview)/[tcell](https://github.com/gdamore/tcell) application running the agent loop in a background goroutine. Communication from the agent goroutine to the TUI goes through the typed event broker — the agent loop publishes `Event` values to the internal `pubsub.Broker[Event]`, and a forwarder delivers them to `App.HandleEvent`, the `agent.View` implementation in `internal/tui/proxy.go`, which funnels mutations through an ordered event queue onto the tview main goroutine. A tool result the engine cut is spilled to a file the end event names (`ToolEndEvent.SpillPath`); the top zoom rung reads it back in full at an INGESTION boundary — block settlement, or a backfill/reveal that brings the block into the window — never inside the per-frame render path, and bounded on bytes/lines/line-width so one spool cannot outgrow the window budget. Streaming token deltas collect in a pending buffer and are flushed on `FlushEvent` and at done/tool/compaction boundaries; refresh work is coalesced rather than timer-debounced.

**Layout:** Pages → Flex hierarchy with a conversation view (collapsible tool/reasoning blocks rendered by components under `internal/tui/components/`), an info pane (session/context/MCP/config sections), a dedicated Subagents pane for active dispatches, a todo sidebar, and a multi-line input. All colors come from the shared theme in `internal/tui/colors/theme.go`.

**Command palette:** typing `:` in the composer shows a typeahead strip of **all** commands. Up/Down cycle the matches and Esc dismisses; `Tab` or `Enter` accepts the highlighted row — a partial prefix such as `:st` completes to `:stop` on the first keystroke, while a fully typed command (`:stop`) dispatches directly. Argument-taking completions (`:sea` → `:search `) leave the cursor after the name for the argument, so Enter never turns a prefix into an "unknown command". `:help` renders the same full set as the reference menu. `ctrl+p` opens that set as a command palette (`:help`, `:clear`, `:compact`, `:stop`, `:steer`, `:followup`, `:model`, `:agent`, `:mode`, `:roles`, `:login`, `:logout`, `:mcp`, `:search`, `:zoom`, `:banner`, `:top`, `:bottom`, `:quit`). All three surfaces — the `:` typeahead, `:help`, and the Ctrl+P palette — are derived from `command.DefaultEntries()`, so they cannot drift. `:model` queries providers' model lists and filters live; selection swaps provider/model mid-session. `:zoom` drives the transcript verbosity ladder (`colors.Level*`, 0 output → 3 full; the fifth rung and the full-result spill reader it painted are DORMANT — the engine code is kept compiling instead of deleted, and no user action reaches it, yaah-fhot; deeper tool output is a future design): the level is part of every render cache key and of `colors.RenderCtx`, so `transcript.Model.SetLevel` re-renders the painted window at the new level in O(window); whole items (tool blocks, reasoning, chrome markers) are gated in `transcript.Model.itemTagged` and per-section detail (tool args, results) in `toolblock.RenderCtx`, while `ctrl+t`/`ctrl+r`/`ctrl+o` stay per-block overrides layered over the level default (full detail forces tool blocks expanded; output suppresses tool and reasoning blocks outright; summary keeps one-line tool blocks and the reasoning block's HEADER, whose body only the detail rung unfolds). `ctrl+g`/`ctrl+n` step the level, and its ONLY indicator is the info pane's `yaah` section `Zoom: <level> <name>` row (painted at every level, the default included; the activity line deliberately carries none — it is transient chrome and blanks when idle). The level persists to `ui.zoom`: every change is an atomic node-splice write of the config file, and the next launch reads it back clamped into the ladder (`App.SeedZoomLevel`). Reasoning is captured LIVE: `ThinkingEvent.Text` is a stream DELTA (one chunk's `ReasoningContent` from the LLM client, published verbatim), so `internal/tui` concatenates a thinking phase's deltas into one block through `transcript.Model.UpsertReasoning` — created on the phase's first delta, mutated in place after that (no item per delta), and cheap to stream into: the header paints from the summary rung up, the body from the detail rung up (or at any level through `ctrl+r`), and only the output rung suppresses the item whole — below the detail rung the section paints no text, so a growth re-wraps nothing, while at the detail rung it re-wraps the mutated item and nothing else, since the wrapped-row cache is keyed on the item's generation, width and level (the activity row still repaints on every coalesced update) — and `App.sealThinking`, called for every non-thinking event, bounds the phase (in practice the first answer token, a tool call, a stream flush or the turn end; an interleaved background event also bounds a phase, splitting it by design). The block is the same item `history.go` seeds on resume, so live and resumed rendering converge.

Component inventory and rendering rules: [TUI component system](./tui-components.md).

---

## OpenTelemetry observability

Files: `internal/observability/`, `internal/agent/loop.go`, `internal/workflow/host/telemetry.go`, `internal/config/load.go`

yaah emits traces via OTLP HTTP to any OpenTelemetry-compatible backend. Tracing is off by default; enable with `observability.otel.enabled: true` in `config.yaml`.

### Initialisation

`observability.Setup(ctx, cfg)` in `internal/observability/otel.go` creates a `TracerProvider` (and optionally a `MeterProvider`) configured for the OTLP endpoint. It returns a `shutdown` function that `cmd/yaah/wiring.go` defers. The loop gates spans on `Loop.Config.OtelEnabled`.

`Config.ExtraProcessors` allows injecting additional `sdktrace.SpanProcessor` instances alongside the OTLP batcher. When `Endpoint` is empty, the OTLP exporter is skipped entirely and only the extra processors receive spans.

### In-memory span buffer

`BufferingSpanProcessor` in `internal/observability/buffer.go` collects completed spans in a ring buffer (capped at 10,000 spans). It supports flat queries (`Traces()`), hierarchical tree rendering (`TraceTree(traceID)`), and reset between runs. No production surface attaches it today — only tests exercise it.

### Span hierarchy

| Span type | Location | Contents |
|---|---|---|
| Tool name | `toolDispatch.run` in `agent_dispatch.go` | Operation name is the tool name. `tool.args` attribute (200-char truncated JSON). `result` event with truncated output. Errors are recorded via `RecordError`. |
| `subagent: <role> — <description>` | `toolDispatch.run` in `agent_dispatch.go` | Role + task description in the operation name. `dispatched` event with role and task text. `completed` / `failed` event on finish. |
| `llm.stream` / `llm.chat` | `observability/provider.go` and `observability/trace.go` | Streaming uses `llm.stream`; non-streaming uses `llm.chat`. `tokens` event with prompt/completion/total tokens, message count, and system length. `llm.duration_ms` on `llm.chat`. |
| `prune` | `SoftPruneMiddleware` (`PrepareStep` / `PostTool`) → `observability/trace.go` | `prune.reason`, `prune.candidates`, `prune.marked`, `prune.reclaimed_tokens`, `prune.protected_skipped`, `prune.committed`, `prune.total_marked`. Emitted after each pass, including non-committed passes. |
| `yaah.wait` | `wake.Observer` → `observability/trace.go` | `wake.kind`, `wake.fired`, `wake.timed_out`, `wake.interrupted`, `wake.errored`, `wake.elapsed_ms`. The predicate target is not recorded. |
| `yaah.watch.arm` / `yaah.watch.fire` | `wake.Observer` → `observability/trace.go` | `wake.kind`, `wake.id`, and on fire `wake.state` and `wake.missed`. Short spans; the predicate target is not recorded. |
| `workflow.run` | `host.Execute` / `host.Resume` → `internal/workflow/host/telemetry.go` | `workflow.run_id`, `workflow.spec_path`, `workflow.status`, `workflow.reason`, `workflow.dispatches`, `workflow.elapsed_ms`. Parented to the calling turn when launched from the `workflow_run` tool. |
| `workflow.node` | `host` progress observer → `internal/workflow/host/telemetry.go` | One per terminal node. `workflow.run_id`, `workflow.node_id`, `workflow.node_path`, `workflow.node_kind`, `workflow.scope_id`, `workflow.lane`, and on dispatch `workflow.attempt`, `workflow.dispatch_id`. |

`conflict.check` is a hook event, not a span; the turn span carries
`conflict.files` and a `conflict.detected` event when conflicts are found.

### Propagation to sub-agents

`Loop.Config.OtelEnabled` is propagated through `taskRunnerOpts.OtelEnabled` → `makeTaskRunner` → `subLoop.Config.OtelEnabled`. The parent span context flows via `context.Context` through `Registry.Execute(runCtx, ...)`, so sub-agent tool spans appear as children of the sub-agent span in the trace waterfall.

Workflow dispatches carry `workflow.run_id`, `workflow.node_id`, `workflow.node_path`, and `workflow.dispatch_id` as context attributes. `observability.StartSubAgent` copies those onto the sub-agent span, so a dispatched role can be joined back to its workflow run even when it outlives the tool span that requested the run. The `workflow.runs.active` UpDownCounter is incremented at run start and decremented at every terminal disposition; it is a live signal, not an audit count (a killed process cannot decrement it).

### Configuration

```yaml
observability:
  otel:
    enabled: false
    endpoint: "localhost:4318"
    service_name: "yaah"
    traces: true
    metrics: false
```

The OTel SDK also honours standard environment variables for sampling, TLS, and resource attributes (`OTEL_RESOURCE_ATTRIBUTES`, `OTEL_TRACES_SAMPLER`, etc.).

---

## Message types

File: `internal/types/types.go`

```go
type Message struct {
    Role             string        `json:"role"`
    Content          string        `json:"content"`
    Refusal          string        `json:"refusal,omitempty"`
    ReasoningContent string        `json:"reasoning_content,omitempty"`
    ToolCalls        []ToolCall    `json:"tool_calls,omitempty"`
    ToolCallID       string        `json:"tool_call_id,omitempty"`
    Name             string        `json:"name,omitempty"`
    CacheControl     *CacheControl `json:"cache_control,omitempty"`
}
```

Helper constructors: `SystemMsg(content)`, `UserMsg(content)`, `ToolResultMsg(callID, name, content)`.

Tool definitions sent to the LLM use `ToolDef`/`ToolFn` structs built by `buildToolDefs()` from the registry.
