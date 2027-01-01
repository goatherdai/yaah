# Configuration

yaah reads `~/.yaah/config.yaml` (or `$YAAH_HOME/config.yaml`). Missing
sections fall back to built-in defaults; a scaffold is written on first run.
`${VAR_NAME}` references are substituted in provider connection fields and
workspace containerd fields when the value is resolved, not for arbitrary
config strings.

## Full example

```yaml
# ── Providers ──────────────────────────────────────────────────
providers:
  deepseek:
    name: DeepSeek
    base_url: https://api.deepseek.com
    api_key: ${DEEPSEEK_API_KEY}
  anthropic:
    api: anthropic                     # native Anthropic Messages API
    name: Anthropic
    base_url: https://api.anthropic.com
    api_key: ${ANTHROPIC_API_KEY}
    max_tokens: 8192                   # optional output cap
    # reasoning_replay: auto           # auto (default) | omit | text — auto replays
                                       # unsigned thinking as a thinking block on
                                       # Anthropic-compatible endpoints and omits it on
                                       # api.anthropic.com (which validates signatures);
                                       # text can make reasoning models echo their
                                       # chain-of-thought into the visible answer
  zai:
    api: anthropic                     # Anthropic-compatible endpoint
    name: ZAI
    base_url: https://api.z.ai/api/anthropic
    api_key: ${ZAI_API_KEY}
    max_tokens: 16384                  # room for reasoning models
    max_inflight: 4                    # optional: cap in-flight requests per credential —
                                       # sub-agent fan-out shares one key, and ZAI answers
                                       # 429 [1302] past its concurrency limit
  ollama:
    name: Ollama
    base_url: http://localhost:11434/v1
    api_key: ollama
    timeout: 0                         # 0 = no timeout
  openrouter:
    name: OpenRouter
    base_url: https://openrouter.ai/api/v1
    api_key: ${OPENROUTER_API_KEY}
    models:                            # limit the model list
      - meta-llama/llama-4-maverick

# ── Agents ─────────────────────────────────────────────────────
agents:
  path: ""                             # PATH-list-separated toolchain dirs prepended to PATH
  default:
    provider: deepseek
    model: deepseek-v4-pro
    compaction_model: deepseek-v4-flash # context compaction model
    max_iterations: 50                 # hard loop cap
    max_turns: 0                       # 0 = no soft tool-turn cap
    context_window: 1048576            # 0 = use the model's known window
    approval: ask                      # ask | allow | deny
    mcp_approval: ask                  # ask | allow | deny for MCP tools
    mode: full                         # full | read-only — the session mode axis default
    workspace_ask: false               # prompt before denying out-of-workspace paths
    idle_wake_turns: true              # a watch may start a turn while idle
    max_inline_tools_per_turn: 0       # 0 = unlimited
    estimate_factor: 1.3               # token estimate multiplier (0 = 1.3)

    # Tool belt: the tools this session may call. Every tool the model
    # does not use still ships its schema on every request, so a lane
    # that needs only a few tools names them and the rest never reach
    # the wire. Naming tools is narrow-only: the list is intersected
    # with the registry, and a name the registry refuses (platform
    # rules, unknown tool) is skipped with a warning, not added.
    # Omit the key (or leave it empty) for the curated orchestrator
    # default — the general-purpose belt (see agents.default in the
    # reference below for what it withholds). Use ["*"] or ["all"] for
    # the full registry surface.
    # The belt covers the main session; a sub-agent's tools come from
    # its role file. A tool the belt excludes is never registered, and
    # the session is told which ones are missing. MCP-served tools are
    # admitted at registration: a configured mcp_servers entry is
    # itself the opt-in, so this list cannot silently drop a server's
    # tools (name them to narrow them back out on purpose). The
    # curated default folds the file cluster and the analysis/net
    # families behind the toolbelt loader (one stub line each,
    # mountable mid-session); an explicit list that names folded tools
    # keeps them always on, one that names toolbelt mounts them on
    # demand, and one that omits toolbelt keeps the session as
    # configured.
    tools: [read, write, edit, bash, grep, glob, ls, file_info]

    compaction_threshold: 0.5          # fraction of context_window
    raw_compaction_threshold: 0.5      # ignore cached tokens
    compact_max_messages: 0            # force compaction above N messages
    consolidate_turns_interval: 0      # 0 = off; nudge the consolidator every N turns
    consolidate_iters_interval: 0      # 0 = off; nudge every N tool results
    consolidate_deep_every: 1          # run the deep fork every Nth nudge

    directives:                        # orchestrator prompt policy
      - "always run tests after implementation"

    goatherd_trace_path: ""             # DEPRECATED flat form; "" = ~/.yaah/trace.db; tracing is always on
    goatherd_trace:                     # where traces live (overrides goatherd_trace_path's DSN role)
      backend: ""                       # "" or "sqlite" = local file; "postgres" = server ledger
      dsn: ""                           # sqlite: file path; postgres: connection URL (required for postgres)

    retained_repo_path: ""             # "" = cwd
    retained_worktree_root: ""         # "" = ./.yaah/goatherd-worktrees
    retained_worktree_bootstrap: ""    # e.g. "npm ci"
    turn_checkpoint_max: 0             # 0 = unlimited live checkpoints
    max_turn_restores: 3               # 0 = default 3

    loop_detect_count: 5
    loop_detect_window: 10
    intent_steer_after: 3              # same-plan turns before the model is steered
    intent_halt_after: 8               # same-plan turns before the run halts
    evidence_guard_nudge: 6            # 0 = default 6; negative = disabled
    evidence_guard_halt: 0             # 0 = never halt; e.g. 16
    max_retries: 2
    retry_backoff_secs: 1
    max_tool_concurrency: 8            # 0 = unlimited
    prompt_caching: false
    reasoning_protect_turns: 2

    supervisor:                        # advisory rules are always on; explicit true also arms supervised dispatch
      enabled: true
      halt_root: false
      policy: none                     # none (default) | agent | headless
      interval: 5s                     # policy tick cadence
      trigger: always                  # always | on-change
      actions: [steer, redirect, revert]
      cooldown_ticks: 1
      max_interventions: 0             # 0 = unlimited
      prompt: v1                       # the locked meta-prompt (meta_prompt_v1)
      policy_model: ""                 # REQUIRED when policy is headless
      rules:
        destructive_guard:
          enabled: true
          allow_commands: []
        high_error_rate:
          threshold: 0.5
          window: 10
        stuck_detection:
          repeat_threshold: 3

  subagent:
    provider: ""                       # "" = inherit the orchestrator
    model: ""                          # "" = inherit the orchestrator
    max_concurrency: 3                 # 0 = unlimited
    default_timeout: 0                 # seconds; 0 = none
    default_max_turns: 0               # 0 = derive iterations - 1
    default_min_turns: 0               # global floor; 0 = none
    output_limit: 51200                # bytes; 0 = built-in 50 KiB cap
    json_mode: false
    mode: retained                     # retained | shared; per-role routing
                                       # comes from each role's `output` field
    world: auto                        # auto | worktree | container
                                       # (see goatherd-parity.md)
    # grants:                            # narrow the dispatch world's writes
    #   - path: src                      # world-relative, disjoint roots
    #     access: readwrite
    #   - path: docs
    #     access: readonly
    containment: auto                  # auto | off | paddock
    network: allow_all                 # allow_all | deny_all | broker
    network_hosts: []                  # broker allowlist; empty = admit nothing
    # External ACP agents: named executables launched over stdio and driven
    # with the Agent Client Protocol. A role with backend: acp runs its whole
    # turn in one of these instead of yaah's in-process loop.
    # acp_agents:
    #   vibe:
    #     command: vibe-acp
    #     args: []
    #     env: []                       # extra KEY=VALUE entries
    #     cwd: /abs/path                # optional; must be absolute
    #     auto_approve: false           # default: deny permission requests
    #                                   # (an ask session prompts the user
    #                                   # instead). true answers with
    #                                   # allow_once — the agent runs
    #                                   # unsandboxed by yaah's tool layer,
    #                                   # so this is an explicit per-agent
    #                                   # trust decision
    roles:
      analyst:
        timeout: 600
        max_iterations: 50             # per-role cap (role file asks for 75)
      developer:
        timeout: 900
        max_iterations: 50             # per-role cap (role file asks for 75)
        min_turns: 6
        turn_checkpoints: false
      reviewer:
        timeout: 480
        max_iterations: 25
        max_turns: 12
        min_turns: 8
      tester:
        timeout: 300
        max_iterations: 30
      # external:
      #   backend: acp                 # "" | loop (default) | acp
      #   acp_agent: vibe              # name from agents.subagent.acp_agents
      #   world: auto                  # worktree/container are rejected for acp

  fallback:
    provider: ollama
    model: llama3.2

  quality_gates:
    developer: [tester]

# ── Review ─────────────────────────────────────────────────────
review:
  passes_per_round: 5                # 3 = one pass per specialty;
                                     # 5 = those plus two repeat samples

# ── MCP servers ────────────────────────────────────────────────
mcp_servers:
  filesystem:
    command: npx
    args: ["-y", "@modelcontextprotocol/server-filesystem", "/tmp"]
    env:
      LOG_LEVEL: info
  remote:
    url: http://127.0.0.1:3000/mcp
    transport: http

# ── Workspace ──────────────────────────────────────────────────
workspace:
  backend: local                       # local | containerd | remote
  root: /workspace                     # containment root inside the sandbox
  containerd:
    address: /run/containerd/containerd.sock
    namespace: default
    image: docker.io/library/yaah-workspace:latest
    snapshotter: overlayfs
    fifo_dir: ""                       # default <yaah home>/containerd-fifo
  # yate:                              # only with backend: remote (any client OS)
  #   address: "127.0.0.1:19249"       # local SSH port-forward to yate serve (loopback)
  #   ca_cert: /path/to/ca.pem
  #   cert: /path/to/client.pem
  #   key: /path/to/client.key
  #   image_digest: sha256:...         # pinned image manifest digest (required)
  #   timeout: 10m

# ── Observability ──────────────────────────────────────────────
observability:
  otel:
    enabled: false
    endpoint: localhost:4318           # OTLP/HTTP (SigNoz: 4318)
    service_name: yaah
    traces: true
    metrics: false
    verbose: false

# ── Hooks ──────────────────────────────────────────────────────
hooks:
  dir: ""                              # unset/empty disables JSONL hooks

# ── Editor ─────────────────────────────────────────────────────
editor: code --wait

# ── Theme ──────────────────────────────────────────────────────
theme: light                           # dark | light | <name> under ~/.yaah/themes

# ── Terminal UI ────────────────────────────────────────────────
ui:
  zoom: 1                              # transcript detail: 0 output, 1 summary,
                                       # 2 detail, 3 full
                                       # (written by the TUI when you zoom)

# ── Embeddings ─────────────────────────────────────────────────
embedding:
  provider: ollama
  model: nomic-embed-text
```

## Provider reference

At least one provider is required. A provider needs a `base_url`. A real
`api_key` (or `auth: oauth` with a stored token from `yaah login`) is optional
for keyless local endpoints.

| Field | Default | Description |
|---|---|---|
| `api` | `openai` | API protocol: `openai` (default), `anthropic` (native or compatible Messages API), or `copilot` (GitHub Copilot, OpenAI-compatible) |
| `auth` | `api_key` | `api_key` or `oauth` |
| `base_url` | (required) | API endpoint |
| `api_key` | — | Supports `${ENV_VAR}` substitution |
| `name` | map key | Display name shown in the CLI and TUI |
| `models` | — | Limit available models. Each entry is a plain name or `{name: …, thinking: true/false}` |
| `timeout` | 0 (no timeout) | HTTP request timeout in seconds; negative values fall back to 120s |
| `max_tokens` | 4096 native, 16384 compatible; unset on `openai` | Output-token cap when a request has none. Native `api.anthropic.com` stays at 4096 for older Claude models; compatible endpoints default to 16384 because reasoning tokens count against the budget. When the model exhausts a known cap before emitting content, the client retries once with a doubled cap, clamped to a conservative known model output limit (and to 65536); providers that do not report a cap are not retried, and the native Anthropic safe floor is never raised |
| `max_inflight` | 0 (uncapped) | Cap on concurrent in-flight chat requests per credential (`base_url` + `api_key`), aggregated across every client instance in the process — sub-agent fan-out, compaction, and fallback clients included. When the cap is reached, further requests wait for a slot (or fail if their context ends first). Set it at or under the provider's concurrency limit to avoid `429` concurrency errors — ZAI answers `429 [1302]` past its limit, and a review-panel fan-out on one shared key is the usual trigger. Example: `max_inflight: 4` |
| `headers` | — | Extra HTTP headers, sent by OpenAI-compatible providers only |
| `supports_cache_control` | `false` | Opts an OpenAI-compatible provider into Anthropic-style `cache_control` breakpoints. `cache_control` is an Anthropic wire concept, not an OpenAI one, so it must be opted into: Mistral and strict OpenAI-compatible endpoints answer `422 extra_forbidden` when the field leaks. Independent of `agents.default.prompt_caching`, which only decides whether breakpoints are stamped. Ignored for `api: anthropic` (always legal there); GitHub Copilot is opted in implicitly |
| `oauth_client_id` / `oauth_scope` / `oauth_domain` | — | OAuth device-flow settings used with `auth: oauth` |

Anthropic-shaped providers report `input_tokens` excluding cache reads. yaah
keeps that provider-shaped value for persisted token totals but displays a
cache-inclusive context size in the TUI and web UI.

OAuth providers are authenticated once with `yaah login <provider>`; the
stored token is used instead of `api_key`. See `yaah login --help` for the
provider-specific defaults.

### Provider circuit breaker

Classified LLM calls share a per-credential circuit breaker across main loops,
sub-agents, and fallback clients. Three consecutive transient failures (rate
limits, 5xx, or classified network timeouts) open it; authentication, billing,
quota exhaustion, and HTTP 401/402/403/404 open it immediately. Content-policy
refusals fail over for the current call when a fallback exists but do not
change health. Cooldowns are 1 minute, 5 minutes, then 30 minutes (repeating),
with one half-open probe after each window. If every alternative is open, one
attempt still runs rather than stalling the engine. Concurrent never-empty
attempts form a cohort: failures re-arm immediately, and recovery clears only
after every outstanding attempt reports with at least one success and no
failure. Neutral outcomes alone do not clear the breaker, and a half-open probe
never overlaps a forced cohort.

Open windows are persisted atomically in `~/.yaah/provider-health.json` (or
`$YAAH_HOME/provider-health.json`) as digests, timestamps, and trip counts only;
raw API keys are never written. Only unexpired windows are restored. Stop yaah
and remove that file to reset all breaker state.

The breaker currently surrounds the classified LLM retry ladder. Direct
compaction summarization sends are a tracked follow-on (`yaah-3ok8`) and do not
yet read or write this health state.

### Thinking mode

Some models run in a *thinking* mode where the provider requires the model's
reasoning (`reasoning_content`) to be replayed on every subsequent assistant
message. Omitting it fails the request outright with a message like
`the thinking mode must be passed back`.

**Config is the source of truth.** Set it per model:

```yaml
providers:
  deepseek:                             # mapping keyed by provider name
    base_url: https://api.deepseek.com/v1
    models:
      - name: deepseek-flash
        thinking: true      # authoritative — wins over auto-detection
```

Resolution order, first match wins:

1. per-model `thinking: true|false` from config — **authoritative**
2. a built-in registry of known thinking models (`deepseek-r1*`, `deepseek-v4*`,
   `o1-*`, `o3-*`, `qwq-*`, …) — a default, not truth
3. auto-detection from any `reasoning_content` already present in history
4. otherwise off

There is no API that advertises this capability — OpenAI, Anthropic, and
DeepSeek `/models` endpoints return identifiers only — so config is the only
reliable way to declare a model you know to think. The registry exists to spare
the common cases a round trip, not to be authoritative.

If a provider reports thinking mode is required and config did not declare it,
`yaah` aborts with a message naming the model and the `thinking: true` knob
rather than retrying a request that cannot succeed.


## Agent reference

**`agents.default`** — the main agent loop:

| Field | Default | Description |
|---|---|---|
| `provider` | first usable provider | Resolution: explicit value, then a provider prefix in `model`, then the first provider alphabetically |
| `model` | `deepseek/deepseek-v4-pro` | Model for the main agent |
| `agent` | `build` | Persona the session's orchestrator runs as: a built-in (`build`, `plan`) or a role file with `mode: primary`/`all`. Unknown or delegate-only names warn and fall back to `build` at session start. A persona file's `max_iterations`/`max_turns` fill gaps only — an explicit value here wins. See [agents.md](./agents.md) |
| `compaction_model` | `deepseek/deepseek-v4-flash` | Model for context compaction. Unset or unresolvable values fall back to the main model with a warning — summarizing with the main model is slower and produces worse summaries |
| `max_iterations` | 50 | Safety cap on loop turns |
| `max_turns` | 0 | Soft cap; tools are stripped at this iteration and a final-report notice tells the model why. `0` = no soft cap (the derive rule applies only to `agents.subagent.default_max_turns`). In ACP, a turn ended by this cap reports `stopReason: max_turn_requests` |
| `context_window` | 1048576 | Caps the model's resolved window. `0` = use the model's known window, not "disabled" |
| `approval` | `ask` | `allow`, `ask`, or `deny` |
| `mcp_approval` | `ask` | `allow`, `ask`, or `deny` for MCP-served tools |
| `permissions` | — | Permission ruleset applied to every agent: ordered per-tool `allow`/`allow_prefix`/`deny`/`ask` rules, evaluated last-match-wins. Resources are globs except for bash `allow_prefix` literal command prefixes. See [Permission rulesets](#permission-rulesets) |
| `mode` | `full` | The session mode axis default: `full` allows mutation, `read-only` withholds the mutating tools (the inspection set only). Independent of the persona — any agent can run in either mode — and switchable mid-session over ACP |
| `tools` | curated orchestrator default | The main session's tool belt. Explicit list is narrow-only (intersected with the registry; refused entries are warned and skipped). Empty/omitted = curated general-purpose belt; `["*"]` or `["all"]` = full registry surface. The curated default carries the working core plus the spine directly, and the `toolbelt` loader for the rest: the file cluster and two rarely-used families are folded to mountable stubs (see [the lazy toolbelt](#the-lazy-toolbelt-toolbelt) below). Withheld outright by the curated default, mountable as the `file_ops` family, and also carried by the developer role (so `delegate` reaches them too): `append`, `bulk_files`, `checksum`, `copy`, `copy_tree`, `find`, `mkdir`, `move`, `move_tree`, `rmdir`, `tail`. Folded by the curated default, mountable as the `analysis` family (`calculate`, `json_query`, `file_info`, `diff`, `bisect`) and the `net` family (`http`, `webfetch`): name them in this list to keep them always on. See `cmd/yaah/orchestrator_belt.go`. The workflow pair `workflow_run` / `workflow_list` is a curated default-belt member like the spine — always on, so an in-session list-then-run needs no configuration (each is an acknowledged floor cost of roughly 780 tokens per call). Gated feature lanes (`proposal` settlement, the `memory_*` cluster, the Go quintet `go_test`/`go_mod`/`go_outline`/`go_refactor`/`staticcheck`, `apply_out`, the wake pair `wait_for`/`watch`) are belt-admitted and register when their own gate opens — a session that opens the lane keeps its tools; `wait_for`/`watch` register only in interactive sessions (REPL, TUI, ACP, web) and never reach a one-shot/headless floor. MCP-served tools are admitted at registration: a configured `mcp_servers` entry is itself the opt-in |
| `workspace_ask` | `false` | With `--workspace`: prompt before denying out-of-bounds access |
| `workspace_deny_patterns` | nil (built-in secret defaults) | Globs denied even inside the workspace. `nil` applies `.env`, `*.pem`, `*.key`, SSH keys; `[]` disables the built-ins |
| `idle_wake_turns` | `true` | Allow a watch that fires while an interactive session is idle to start a turn. `false` queues the digest as a follow-up instead; the session-shape gate controls whether `wait_for`/`watch` exist (since yaah-6mi9.2 they register in interactive sessions and never in a one-shot run, belt or no belt) |
| `max_inline_tools_per_turn` | 0 (unlimited) | Cap inline tool calls per turn |
| `estimate_factor` | 1.3 | Token estimate multiplier for preflight compaction |
| `compaction_threshold` | 0.5 | Fraction of `context_window` that triggers summarisation (effective tokens after cache subtraction) |
| `raw_compaction_threshold` | 0.5 | Same, but ignores cached tokens |
| `compact_max_messages` | 0 (off) | Force compaction above N messages |
| `consolidate_turns_interval` | 0 (off) | Every N turns, nudge the consolidator to write durable atoms. Requires the `consolidate` middleware |
| `consolidate_iters_interval` | 0 (off) | Same nudge, counted in tool results |
| `consolidate_deep_every` | 1 | Run the deep consolidator fork on every Nth nudge (0 or 1 = every nudge); intervening nudges take the light path |
| `directives` | — | Policy statements injected into the orchestrator prompt only |
| `goatherd_trace_path` | ~/.yaah/trace.db | DEPRECATED flat form of `goatherd_trace.dsn` (SQLite): path to the Goatherd trace store **file**. Still resolves exactly as before. Tracing is always on — this only relocates the store. Facts include the session context (system prompt, cwd, model/config fingerprint), assistant content plus reasoning signature, and tool output bodies capped at 64KiB with truncation markers/spill refs |
| `goatherd_trace` | — | Where traces live: `backend` (`""`/`sqlite` = local file, `postgres` = server ledger via [goatherd-kernel](https://github.com/goatherdai/goatherd-kernel)'s backend seam) and `dsn` (SQLite: file path, falling back to `goatherd_trace_path` then the default; PostgreSQL: connection URL, **required** for that backend). Record and context ids are backend-independent, but contents do not migrate automatically — moving an existing ledger between backends needs a deliberate export/import |
| `retained_repo_path` | cwd | Repository retained worktrees are cut from |
| `retained_worktree_root` | .yaah/goatherd-worktrees | Parent directory for retained worktrees |
| `retained_worktree_bootstrap` | — | Command run inside each retained worktree, e.g. `npm ci` |
| `work_units.enabled` | `false` | Opt in to an isolated work-unit root worktree for subagent dispatch: `-w` forces one for a session, and this key enables it for every session. Proposals are cut from and settle into that root instead of the process cwd's repository; container sessions refuse it |
| `work_units.root` | `.yaah/work-units` | Parent directory for work-unit root worktrees. Relative paths resolve against the canonical repository (not the process cwd); `~/` and absolute paths are accepted |
| `turn_checkpoint_max` | 0 (unlimited) | Live turn checkpoints per run |
| `max_turn_restores` | 3 | Turn-level restores per run |
| `loop_detect_count` | 5 | Identical tool-call hashes within the window that trigger a halt |
| `loop_detect_window` | 10 | Sliding window size for loop detection |
| `intent_steer_after` | 3 | Consecutive same-plan turns (no progress: no workspace change — an edit, a commit, a shell command that may change files, a plan update, a background process — and no coordination call whose result shows delegated work advancing; starting a background job alone does not count) before an in-conversation steer |
| `intent_halt_after` | 8 | Consecutive same-plan turns before the run halts; must be greater than `intent_steer_after` |
| `evidence_guard_nudge` | 6 | Stale calls before a “no new evidence” steer; negative disables |
| `evidence_guard_halt` | 0 (off) | Stale calls before halting; 0 = never |
| `max_retries` | 0 (off) | Retries on transient provider errors |
| `retry_backoff_secs` | 1 | Base backoff seconds (exponential) |
| `max_tool_concurrency` | 0 (unlimited) | Cap concurrent tool goroutines per turn |
| `prompt_caching` | `false` | Inject Anthropic `cache_control` breakpoints |
| `reasoning_protect_turns` | 2 | Preserve reasoning on N recent turns |
| `wrap_up_turns` | 1 | Inject a wrap-up notice N turns before the soft cap (negative = off) |
| `tool_result_max_lines` | 500 | Truncate tool results to N lines |
| `tool_result_max_bytes` | 20480 | Truncate tool results to N bytes |
| `prune_protect_tokens` | 20000 | Recent tool-output tokens shielded from soft-prune |
| `prune_min_reclaim` | 500 | Minimum net tokens required to commit a soft-prune |
| `prune_min_turns` | 2 | Recent turns always kept by soft-prune |
| `prune_pressure_fraction` | 0.35 | Share of `context_window` the request payload must reach before soft-prune is considered at all (0 = default, negative = gate disabled). Keep it **below** `compaction_threshold`: compaction runs earlier in the pipeline and reclaims first, so a fraction at or above that threshold means pruning never fires |
| `janitor.settled_worktree_age` | `""` (disabled) | How long a settled worktree or settled proposal artifact must be untouched before `yaah janitor run` reclaims it (a duration, e.g. `168h`). Empty disables worktree and settled-artifact reclamation — only scratch is swept. See [Janitor](#janitor) |
| `supervisor` | on by default | Advisory supervision rules; see the supervision table below |

The trace keys were renamed from `shepherd_trace{,_path}` to `goatherd_trace{,_path}` in the goatherd naming pass; the old spellings still resolve (new values win) and emit a one-time deprecation warning.

The 2026-10-29 live recapture and controlled threshold probe are recorded in
[evidence-guard.md](./evidence-guard.md): `nudge=6`, `halt=off`.

Sub-agent inheritance is selective. `max_retries`, `retry_backoff_secs`,
`max_tool_concurrency`, tool-result limits, prune settings, context window,
and turn-checkpoint limits are passed down. `loop_detect_*`, compaction
tuning, `prompt_caching`, `reasoning_protect_turns`,
`max_inline_tools_per_turn`, approval policy, and `directives` are not.
Sub-agents use their own curated pipeline and per-role directives.

**`agents.subagent`** — team configuration:

| Field | Default | Description |
|---|---|---|
| `provider` | inherits | Provider for sub-agents; the global override sits below the per-role config entry and the role file, and above the parent session |
| `model` | inherits | Model for sub-agents; same position in the chain |
| `max_concurrency` | 3 | Max simultaneous `delegate` calls; 0 = unlimited |
| `default_timeout` | 0 (none) | Total wall-clock seconds per sub-agent dispatch, including provider thinking time; 0 = none |
| `stuck_child_timeout` | 60 | Seconds without a heartbeat before a sub-agent is force-cancelled (0 = off) |
| `default_max_turns` | 0 (derive) | Default soft turn cap; 0 derives `iterations - 1` |
| `default_min_turns` | 0 (none) | Global turn floor — no per-call override or role budget may drop below it |
| `retry.max_attempts` | 1 (no retry) | Total attempts for one dispatch, first included; 0 and 1 both mean no retry |
| `retry.backoff_secs` | 0 | Seconds to wait before re-running an attempt; 0 re-runs immediately |
| `retry.max_elapsed_seconds` | 0 (none) | Bound on total backoff time across attempts; the dispatch's own wall-clock timeout still governs each attempt |
| `retry.only` | `[]` | Failure classes eligible for retry; empty = every retry candidate |
| `roles.<name>.retry` | — | Per-role retry override with the same shape |
| `output_limit` | 51200 | Byte cap on sub-agent reports; 0 = built-in 50 KiB cap |
| `json_mode` | false | Force structured JSON output |
| `mode` | `retained` | Dispatch lane — `retained` (isolated worktree + proposal) or `shared` (direct to host) |
| `coop` | false | Worker-to-worker relay for the CooperBench coop arm: the session owns an in-process bus (`internal/coop`), and a dispatch whose role names `relay` joins it and can post/read addressed notes. Delivery is pull-based, so a relay never changes a worker's context on its own. Never on the orchestrator's own tool surface |
| `world` | `auto` | Dispatch world — `auto` (per-dispatch container for report and proposal dispatches in a host session when `workspace.containerd.image` is set on Linux, else the worktree, recording any degradation; in a container session, report and proposal lanes use a sibling container; a proposal settles into the session container), `worktree` (never container), `container` (fails closed if unavailable). A proposal seals a GitDelta manifest and destroys its container at seal; a report never seals. Orthogonal to `mode`. See [goatherd-parity.md](./goatherd-parity.md#dispatch-worlds) |
| `roles.<name>.world` | — | Per-role world override (`auto` / `worktree` / `container`); empty inherits `agents.subagent.world` |
| `grants` | `[]` | Per-dispatch write authority — a list of `{path, access}` roots relative to the dispatch world. `readwrite` roots are writable, `readonly` roots are declared but denied writes; roots must be disjoint. Empty = the whole world (legacy). Both the jail and a shaped container lower them; an all-read-only set masks the container workspace |
| `roles.<name>.grants` | — | Per-role grant set; empty inherits `agents.subagent.grants` |
| `containment` | `auto` | Syscall-jail placement — `auto` (jail if the host can, else advisory), `off`/`none`/`advisory`, `paddock`/`jail` (fails closed) |
| `network` | `allow_all` | Egress posture for a confined dispatch — `allow_all`, `deny_all`, or `broker` (allowlist via the session's broker) |
| `network_hosts` | `[]` | The broker's allowlist (exact host names); only meaningful with `network: broker`. Empty = the broker admits nothing; setting hosts with another mode is a validation error |
| `roles.<name>.timeout` | — | Per-role total wall-clock budget in seconds; overrides both the role file and `default_timeout` |
| `roles.<name>.max_iterations` | — | Per-role iteration cap |
| `roles.<name>.min_iterations` | 0 (none) | Per-role iteration floor; beats per-call overrides and the role file's floor |
| `roles.<name>.max_turns` | — | Per-role turn cap |
| `roles.<name>.min_turns` | 0 (none) | Per-role turn floor; beats per-call overrides and the role file's floor |
| `roles.<name>.provider` | — | Per-role provider override, config-authoritative: beats the role file and the global override, loses to a per-call `provider` on `delegate` |
| `roles.<name>.model` | — | Per-role model override, same precedence as `provider` |
| `roles.<name>.context_window` | — | Per-role context window (halved from parent if unset) |
| `roles.<name>.output_limit` | — | Per-role report byte cap; 0 = inherit the sub-agent default |
| `roles.<name>.json_mode` | — | Per-role structured-output toggle |
| `roles.<name>.directives` | — | Per-role directives injected into that role's prompt |
| `roles.<name>.stuck_child_timeout` | — | Per-role stuck-child timeout |
| `roles.<name>.turn_checkpoints` | false | Capture workspace + conversation before each turn and restore on failure (bounded by `max_turn_restores`) |

**Sub-agent budget resolution** — each dispatch resolves two dimensions
(iterations = hard loop cap; turns = soft cap that strips tools and forces a
final answer). Resolution is a pure function in `internal/agent/budget`:

| Precedence | Iterations | Turns |
|---|---|---|
| 1 | per-call `max_iterations` (clamped down to the role file's max) | per-call `max_turns` |
| 2 | `roles.<name>.max_iterations` (bypasses the role-file ceiling) | `roles.<name>.max_turns` |
| 3 | role file `max_iterations` | role file `max_turns` |
| 4 | builtin fallback 25 | `default_max_turns`, else derived `iterations - 1` |

Floors apply after the pick: `min_iterations` (config, then role file) and
`min_turns` (config, then role file, then `default_min_turns`) raise either
dimension, including against per-call overrides. A floored turn budget that
reaches the iteration cap *grows* iterations (headroom) instead of being cut —
floors never shrink the other dimension. The delegate schema caps per-call
`max_iterations` at 100 and per-call `max_turns` at 50
(`clampMaxLoopCycles` / `clampMaxToolTurns`). Final resolution bounds
iterations by `budget.SchemaMaxIterations` (100) and derives turns from that
ceiling; role-file and config `max_turns` values are not clamped to 50 by
validation. Unfloored turns are clamped to `iterations - 1`, so
`max_iterations: 1` alone can still force a deliberate cheap probe.

Validation rejects negative floors and `min > max` within a role config, and
rejects turn floors at or above the 100-iteration schema ceiling. Iteration
floors above the ceiling are clamped during budget resolution rather than
rejected.
Role files clamp with a warning instead of failing startup. Effective budgets and their sources appear on
sub-agent spans (`subagent.budget.*`), in `list_subagents`, and in
`MaxIterationsError`.

**Dispatch-boundary retry** (`agents.subagent.retry`, with a per-role
`agents.subagent.roles.<role>.retry` override) re-runs a *dispatch*, not an
individual provider request, when its failure is a retry candidate:
`preflight_transient`, `provider_transient`, `timeout`, or `stuck`. It is
bounded by `max_attempts`, `max_elapsed_seconds` on total backoff, and an
optional `only` allowlist. The zero value is one attempt, so an absent stanza
changes nothing. Each attempt records a `yaah.subagent.dispatch_attempt.v1`
fact; the final envelope carries `attempts`, `retried`, and the attempt ids.
See [dispatch-retry-decision.md](./dispatch-retry-decision.md).

**`agents.fallback`** — rotate on auth, billing, or rate-limit/quota failures (401/402/403/429). 503/529 are retried with backoff instead:

| Field | Default | Description |
|---|---|---|
| `provider` | — | Fallback provider name |
| `model` | — | Fallback model name |

**`agents.path`** — toolchain directories prepended to the process PATH:

| Field | Default | Description |
|---|---|---|
| `path` | `""` | PATH-list-separated list of directories prepended to the process `PATH` at startup, so the main agent's tools and every sub-agent's tools (bash, `go_test`, `staticcheck`, `git`, `rg`) resolve `go`/`gofmt`/`node`/`npm`/`staticcheck` without a per-command `PATH=` prefix. The list separator is the platform's: `:` on Unix, `;` on Windows (`os.PathListSeparator`), so entries like `C:\Users\u\go\bin` work there. Each segment may begin with `~/` or `$HOME/` and expands like the other path fields; empty segments are dropped. Prepending is idempotent — a directory already on `PATH` is not duplicated — and empty leaves `PATH` unchanged. Intended for directories a Finder- or launchd-launched process never sees, e.g. `~/go/bin:$HOME/.local/bin:/opt/homebrew/bin` |

`agents.path` does **not** replace the supervisor's shell `allow_commands` list: the destructive guard still matches command words textually against the raw command, so allow-lists should carry bare tool names (`go test*`, `gofmt*`) rather than absolute prefixes. The two knobs are independent — `agents.path` makes the toolchain resolvable, `allow_commands` decides which commands a sub-agent may run.

### The lazy toolbelt (`toolbelt`)

The curated default belt folds rarely-called tools out of the always-on
floor and advertises them as one-line stubs in the prompt
(`docs/lazy-toolbelt-design.md`): each folded schema would cost ~780
prompt tokens on every call that never uses it. The `toolbelt` tool is
the loader for that surface:

| Family | Members | Notes |
|---|---|---|
| `file_ops` | `append`, `bulk_files`, `checksum`, `copy`, `copy_tree`, `find`, `mkdir`, `move`, `move_tree`, `rmdir`, `tail` | The restore path yaah-6mi9.1 withheld; the developer role still carries them, so `delegate` reaches them too |
| `analysis` | `calculate`, `json_query`, `file_info`, `diff`, `bisect` | Folded from always-on by the curated default (yaah-6mi9.5); name them in `agents.default.tools` to keep them always on |
| `net` | `http`, `webfetch` | Same fold as `analysis` |

- `action: list` shows each family, its mount state, and full
  membership; `action: mount` registers a family for the rest of the
  session.
- Mount is sticky: there is no unmount, and remounting is a no-op.
- Mounts flow through the same admission as startup registration: a
  persona allowlist cannot be widened by a mount, read-only sessions
  withhold the mutating members (a family every member of which is
  withheld fails the mount citing `mode_floor`), and every mounted
  call still passes the per-call permission and approval gates. A
  mount adds schemas, never permission. The mount-time check consults
  the session's *live* mode and persona — a mid-session `session/set_mode`
  flip or role switch changes what a later mount admits — and the
  per-loop advertise-time narrowing remains the floor above it either
  way.
- A mount appends a `yaah.tool.mounted.v1` fact on the session's root
  scope, naming the family, the tools, and any per-member refusals.
- Belt admission of `toolbelt` is the opt-in: the curated default names
  it, an explicit `agents.default.tools` list that omits it keeps the
  session exactly as configured (no stubs, no mounts), and one that
  names it sanctions the widening.
- Sub-agents do not carry the loader: their surface is their role
  profile. A dispatch pattern that needs a family is a role-file
  change.

### Middleware

The middleware pipeline is **fixed**: every built-in middleware runs on
every turn. There is no enable/disable list. Each middleware is either a
safety net (compaction, the evidence/loop/intent guards, and the approval
pipeline, which is the only layer that can prompt), required plumbing (the
steer/followup channels and tracing), or inert until its own knob turns it
on. The orchestrator order is
`steer → followup → compaction → soft_prune → approval → inline_limit → tool_concurrency → goatherd_trace → loop_detection → intent_loop → evidence_guard → conflict_detect → consolidate`.

| Middleware | Purpose |
|---|---|
| `steer` | High-priority mid-turn steering input |
| `followup` | Queued between-turn messages, coalesced |
| `compaction` | LLM-powered context summarization |
| `soft_prune` | Elide stale tool-output content (no LLM); `prune_*` keys tune it |
| `approval` | Gate dangerous tools |
| `inline_limit` | Cap tool calls dispatched per turn (0 = unlimited) |
| `tool_concurrency` | Cap concurrent tool goroutines |
| `goatherd_trace` | Record the session transcript and tool facts |
| `loop_detection` | Halt identical tool+result loops |
| `intent_loop` | Steer (3 turns) and halt (8 turns) when the assistant re-announces the same plan without making progress — no workspace change (an edit, a commit, a shell command that may change files, a plan update, a background process started), and no coordination step that advanced delegated work (`subagent_jobs`, `supervise`, `proposal`, `wait_for`, `watch`; their inspection verbs do not count: a `list`, a report page past the end, a timed-out wait; a `delegate` call that only starts a background job does not count until its result is read) — catches the paraphrased, read-only loops `loop_detection` cannot see |
| `evidence_guard` | Steer/halt when repeated calls or unchanged re-reads produce no new evidence |
| `conflict_detect` | Flag evidence-backed divergent writes and unknown shell mutations across sub-agents |
| `consolidate` | Cadence-driven memory nudge; inert until `consolidate_turns_interval` or `consolidate_iters_interval` is set |

The two genuinely optional behaviours are controlled by their own keys, not
by a pipeline list:

- `agents.default.prompt_caching: true` opts into Anthropic cache-control
  breakpoints.
- `agents.default.consolidate_turns_interval` / `consolidate_iters_interval`
  enable the memory nudge.

Sub-agent loops run a curated subset (`tool_concurrency`, `goatherd_trace`,
`evidence_guard`, plus `steer` when a supervision channel is wired and
`supervisor_guard` when supervision is active).

### Permission rulesets

**`agents.default.permissions`** (and the same key in a role file's
frontmatter) — ordered per-tool rules refining what the tool belt and the
mode axis already allow:

```yaml
agents:
  default:
    permissions:
      edit: { "*": deny, "*.md": allow }
      bash: { "git push*": ask, "git status*": allow }
      webfetch: deny
```

Each key is a tool name; its value is either a bare `allow`/`deny`/`ask`
effect (every call of that tool) or a map of resource → effect. Rules keep
their source order and the **last matching rule wins**, so put specific rules
after catch-alls. Resources are globs except for the bash-only `allow_prefix`
effect described below. Globs match the resource the call acts on: the
**command string** for `bash`/`powershell`, the **target path or URL** for
everything else (`filePath`, `path`, `to`, or `url` — whichever the tool
carries), tool-name-only when the call has no target. `*` and `**` cross
directory separators; regex metacharacters are literal.

For a strict Bash allowlist, use `allow_prefix` on resource entries and put the
catch-all deny first:

```yaml
agents:
  default:
    permissions:
      bash:
        "*": deny
        "git status": allow_prefix
        "git diff*": allow_prefix
        "'git' 'log'": allow_prefix
```

`allow_prefix` parses both the resource and call as Bash and returns an ordinary
`allow` only when the complete call is one literal simple command with the
exact prefix words. An unqualified verb prefix matches the call verb's basename
(`git` also matches `/usr/bin/git`); a prefix containing a slash pins the exact
command path (`/usr/bin/git` does not match a PATH-resolved `git`). Chains,
pipelines, redirections, background/negated statements, assignments,
substitutions, compound commands, interpreters, and known wrappers do not match,
so they cannot inherit the allow and the earlier catch-all still denies them.
Quoted words and escaped spaces are parsed as shell words, not split on whitespace.
One unescaped trailing `*` is accepted and removed as a compatibility marker;
it is not a partial-word glob (`git stat*` does not mean `git status`). Other
glob syntax has no special meaning. Existing `allow` resources remain raw
string globs and are unchanged.

The effect requires a non-empty resource and is valid only for `bash`; bare
`bash: allow_prefix` and `allow_prefix` on any other tool fail loading. It does
not pre-approve a dangerous call, override read-only mode, or clear a
command-gate uncertainty ask. `background_process` start/restart is not covered
by this ruleset effect because restart's stored command lives in the process
manager; those calls retain their independent command-gate checks. See
[command-gate.md](./command-gate.md#strict-allow_prefix-configuration).

Desktop **Settings → Permissions** supports the same effect and enforces the
same bash-only, non-empty-prefix scope in both the frontend and the config
service before saving.

> **Renamed tool — update your permission and tool lists.** The single-scope
> control tool was renamed from `supervisor` to `scope_ops`; permission
> `allow`/`deny`/`ask` rules key on the tool name, so any rule naming
> `supervisor` must be updated to `scope_ops`. Tool lists (`agents.default.tools`,
> a persona's `tools:`, and a role file's `tools:` entries) key on the name
> too: a stale `supervisor` there narrows the belt and is dropped with a loud
> warning rather than failing the session. The config keys (`supervisor.*`,
> `agents.default.supervisor_halt_root`) are unchanged.

Resolution order, each stage able to narrow but none to widen the one
before it: the **mode axis** (in `read-only` mode a mutating tool stays
withheld no matter what any rule says) → the **tool belt** → the ruleset →
the **per-call danger classification** → the `approval` posture. The global
rules apply to every agent; when the session's persona also declares
`permissions:`, its rules are appended after the global ones, so the persona
wins wherever both name the same tool and resource.

Things the rules deliberately do **not** do:

- `allow` does **not** pre-approve a dangerous call. It only overrides an
  earlier rule of the same ruleset; a dangerous call still goes through the
  `approval` posture, and in `read-only` mode it stays withheld.
- Ordinary `bash` `allow`/`deny` rules are globs on the **raw command
  string** — advisory, not a security boundary. `"git push*": deny` does not
  catch `git -C . push` or a quoted/variable-obfuscated command. `allow_prefix`
  is deliberately stricter about execution shape, but it still does not replace
  the mode axis, tool belt, containment, or command-gate deny/ask checks.
- `ask` routes through the approval prompt of the running surface (REPL,
  TUI, web, ACP). If the `approval` middleware is disabled, an `ask` rule
  degrades to allow; `deny` rules are enforced regardless. A **sub-agent
  dispatch is the exception**: it installs no approval middleware and nobody
  is attached to it, so an `ask` rule is refused there rather than allowed —
  the refusal names the rule and the missing prompt. A subagent-capable role
  file that declares `ask` warns at load, and `headless: deny` in its
  frontmatter states that the refusal is the intent (the only accepted
  value; primary-only roles are exempt, since a persona's session has a
  prompt).

An unknown effect (`allo` instead of `allow`) or an invalid `allow_prefix`
scope (a non-bash tool, or a missing resource prefix) fails the config load or
the role file's parse — a typo never silently widens or narrows.

**Sub-agents (delegate inheritance).** A `deny` rule on a file-mutating
tool (`write`, `edit`, `append`, `delete`, `patch`, `move`/`move_tree`,
`copy`/`copy_tree`, `mkdir`, `rmdir`, `bulk_files`, `replace`,
`apply_out`) propagates as a ceiling to every `delegate` dispatch,
foreground and background: the sub-agent's own loop refuses the call even
though the dispatch runs without approval prompts. The dispatched role's
own `permissions:` apply too, but the inherited ceiling is appended after
them — a role file can narrow further, never widen what the parent denied.
That composition cascades: a role file's own mutating denies become part
of the ceiling any deeper dispatch from that role carries. Shell rules
(`bash`, `powershell`) deliberately do **not** propagate: a broad shell
deny inherited by a sub-agent that needs that command fails one level
removed from the rule that caused it (the Kilo #11523 lesson); restrict
shells on the parent, or scope the sub-agent's tool belt. `ask` rules do
not propagate either — a sub-agent has no one to ask — and an `ask` rule in
the dispatched role's *own* ruleset is refused at dispatch for the same
reason, naming the rule and the missing prompt; declare `headless: deny` in
the role file to record that the refusal is intended. Note for the
move-family tools that carry both a source and a destination: a resource
rule matches the **source** path, so `move: { "docs/*": deny }` blocks
moves *out of* `docs/`, not into it.

**Hot reload.** `agents.default.permissions` is re-read when `config.yaml`
changes: every run boundary (each prompt turn) checks the file's content
hash, and a changed file's rules apply from the next turn on — the same
contract role files have (new work picks up the change; an in-flight run
finishes with the rules it started with). Exactly this one stanza reloads;
everything else in the config (model routing, budgets, postures, mode)
stays frozen at session start, and mode and approval keep their own
mid-session switches. A config that fails to re-load — a broken file, a
stanza the validator rejects, or a file that disappears after having been
read — keeps the last-known rules and warns on stderr. Deleting the file
mid-session is not how a rule is revoked: it takes the running rules with
it, and they return when the file does. Only a config that has never
existed is the empty ruleset a fresh session would see.

**Persisted "always" approvals.** An `allow-always` answer on the ACP
approval bridge persists project-scoped (the canonical workspace root):
a later session in the same workspace consults the saved row instead of
re-asking. The consult is a rule like any other — a config `deny` or
`allow` naming the same tool and resource still wins, and the consult is
only read in the ask branch, so it can never override a `deny`. A config
`ask`, by contrast, is exactly what a saved row is there to lift.

Human-only command-gate asks and every background-process restart ask never
consult these saved rows. An uncertain shell command asks under `approval:
ask`/`deny` (or a rules `ask`), and ACP offers only once-only choices for it; an
always answer is neither remembered nor persisted. Explicit `approval: allow`
is the operator's consent for `bash` and passes uncertain bash commands without
a prompt (certain deny-list matches still block at the tool boundary), while
`background_process` restarts remain human-only. The prompt shows the full raw
arguments. Every restart ask, including one with a clean stored command, shows
that command in a display-only `stored_command` field while any exact-call
grant remains bound to the original raw restart call. A clean restart does not
itself add an ask under `approval: allow`. Unknown argument-executing forms
such as `ssh buildhost shutdown` also ask rather than silently inheriting a
prose exemption. See
[command-gate.md](./command-gate.md#exact-human-only-approval).

Credential-shaped targets are carved out on both sides: a persisted
"always" never lifts an ask for a dotenv family file (`.env`,
`.env.local`, `prod.env`, …), direnv's `.envrc`, or an OpenSSH private key
(`id_rsa`, `id_ed25519`, …) on a file tool — the write family, and the
content readers (`read`, `tail`, `grep`, `json_query`, `diff`,
`go_outline`). `allow-always` on one behaves as `allow-once`: the live call
proceeds, nothing is written to the store, and the next sensitive call asks
again — including when the same tool was already always-allowed for an
ordinary file earlier in the session. `.env.example` is exempt (a published
template, not a secret).

To grant a sensitive file for real, write an explicit permission rule —
that is a decision made in config, reviewable in config, and revocable in
config; a button click is none of those. Note what the rule achieves: it
settles the **read** family outright, but a mutating call answers to the
approval posture as well, and the verdict is the stricter of the two
(`permissions.Stricter`). With `approval: ask` — the default —
`write: { ".env": allow }` still asks on every write, and the carve-out
means that ask can never be remembered. Silencing it for the write family
takes a non-asking posture, which is a session-wide decision rather than a
per-file one.

### Harness path protection

Role files, skills, plans, and yaah's own configuration decide what an agent
may do — a role file names the toolset, provider, budgets and permission
rules a dispatch runs under. They are therefore **not** writable as ordinary
workspace content. The guard lives in the path resolver
(`internal/tools/substrate/harness.go`), not in the ruleset above, so no
rule, persona, or approval setting can widen it, and it is checked after
symlink resolution and workspace containment.

| Path | Agent write |
|---|---|
| `~/.yaah/**` (`$YAAH_HOME`, config and state) | **denied** |
| `~/.agents/roles/**`, `~/.agents/skills/**` | **denied** |
| `~/.agents/plans/**` | ask |
| `<workspace>/.agents/roles/**`, `.agents/skills/**` | ask |
| `<workspace>/.agents/plans/**`, `.yaah/**` | ask |
| anything else | unaffected |

`ask` reaches the same approval surface as a workspace-access prompt (TUI,
web, ACP, or a stdin prompt in plain REPL). With no surface attached — a
headless run, or a sub-agent whose dispatch has no bridge — the write is
refused instead of silently allowed. A grant is cached per path for the
session, so a create followed by an edit does not prompt twice.

Reads are never gated: inspecting a role file or the config is how an agent
explains its own behavior. The `plan` tool remains the sanctioned writer for
plan files (plan mode is built around it); a direct `write`/`edit` to a plan
file goes through the ask above. `apply_out` refuses a container delta that
would land any protected path, because the accept prompt is one batch
decision and cannot show a per-file subset. `bash`/`powershell` are not
covered — as with `--workspace`, the guard bounds file tools, not shell
commands.

## Workspace reference


**`workspace`** — where the session's tools execute. Without the stanza
everything runs on the host filesystem, as it always has.

| Field | Default | Description |
|---|---|---|
| `backend` | `local` | `local` runs tools on the host; `containerd` runs them inside a per-session local containerd sandbox (Linux only); `remote` (alias `yate`) runs them inside a containerd world reached through a `yate` gate in a Linux VM (any client OS) |
| `root` | `/workspace` | Containment root inside the sandbox. Must be absolute and not `/` when a container sandbox is in effect (`backend: containerd` or `remote`, or `containerd.image` set in a local session) — config validation refuses otherwise |
| `yate.address` | (required unless `unix_socket`) | yate TCP endpoint `host:port`. Must be loopback on the host (for example `127.0.0.1:19249` reached over `colima ssh -L`); supports `${ENV_VAR}` |
| `yate.unix_socket` | `""` | Local Unix domain socket to a `yate` service instead of `address` (peer identity via `SO_PEERCRED`); mutually exclusive with `address` |
| `yate.ca_cert` / `yate.cert` / `yate.key` | (required for TCP without `insecure_loopback`) | mTLS CA certificate and client certificate/key PEM paths for yate peer authentication; `yate.server_name` optionally pins the expected server certificate name |
| `yate.insecure_loopback` | `false` | Explicit local-dev opt-in to plaintext gRPC on a loopback `yate.address` (tokens are not peer-cert bound in this mode) |
| `yate.image_digest` | (required for `remote`) | Pinned `sha256:<64 hex>` image manifest digest sent in the session grant and verified via service attestation; a client never sends an image reference |
| `yate.image` | `""` | Display label for the remote image in `worldinfo` / diagnostics |
| `yate.timeout` | `10m` | Session grant TTL (Go duration, max 24h) |
| `containerd.address` | containerd's own default | containerd socket or endpoint; supports `${ENV_VAR}` substitution |
| `containerd.namespace` | `default` | containerd namespace for the session's containers |
| `containerd.image` | (required for `containerd`) | Base image. Must satisfy the tool contract (sh, GNU stat/find, git, rg, base64, Go toolchain) — verified at startup. In a `local` session, setting it also enables per-dispatch container worlds for both report and proposal lanes under `world: auto` (see below) |
| `containerd.snapshotter` | `overlayfs` | containerd snapshotter plugin |
| `containerd.fifo_dir` | `<yaah home>/containerd-fifo` | Directory the containerd *client* creates the task/exec stdio FIFOs in. containerd's own default (`/run/containerd/fifo`) is root-only, so the yaah default keeps unprivileged sessions working; must be absolute. Avoids a predictable name under the shared temp dir, which another local user could pre-create |

The `containerd` stanza is also the per-dispatch container's config: in a
`local` session (where `backend` stays `local`), setting `containerd.image`
lets a **report-lane** sub-agent dispatch run in its own container instead of a
worktree, and gives a **proposal-lane** dispatch the same world. A report
container is created at dispatch time and destroyed afterwards; it never seals.
A host-session proposal container seals a `GitDelta` change manifest before it is
destroyed, and `select`/`apply` settle that manifest onto the host. In a
container session, report and proposal lanes get a sibling container seeded from
the session's captured state. A host-session proposal settles onto the host git
tree; a container-session proposal settles into the **session container** and
leaves the host untouched until `apply_out`. The manifest and basis live under
`.yaah/proposals/<id>/`: host-target proposals rehydrate after a restart,
session-target proposals are session-lifetime (the parent container is gone, so
they are left for audit rather than rebound to a new world). A preflight failure (open, probe, create, bootstrap) degrades
`world: auto` to the worktree in a host session; in a container session a
report falls back to the session container only when that container still
enforces the dispatch's authority (no grants, no `broker`; `deny_all` is
preserved by its loopback-only netns), and a proposal fails closed.
`world: container` fails closed. `agents.subagent.network` is lowered onto the
container's own posture: `allow_all` shares the host namespace, `deny_all` uses
the container's unshared namespace, and `broker` uses a netns-local proxy that
admits `network_hosts`. Under a restrictive posture, `http`/`webfetch` are
omitted from the dispatch because they run in the yaah process outside the
container. Grants are lowered by masking the container workspace read-only and
remounting only the read-write roots; an all-read-only grant set masks the whole
workspace. This path is Linux-only, like the `containerd` backend itself.

### Remote session substrate (`workspace.backend: remote`)

With `backend: remote` the host never opens or receives a containerd socket.
It connects to a `yate serve` service running on loopback inside a Linux VM
(e.g. Colima with `--runtime containerd`), normally via an SSH port-forward
(`colima ssh -- -L 19249:127.0.0.1:19249 -N`) or a Unix socket, and presents a
short-lived session grant at `Open`. mTLS peer certificates (or Unix-socket
`SO_PEERCRED` UIDs) are bound to the session's 256-bit capability token.

The session uses the same `SessionSandbox` image-contract probe, D1 copy-in
bootstrap, `SandboxWorkspace` tool surface and `apply_out` accept seam as a
local container session: permissions, approvals and `apply_out` harness guards
stay on the host, while yate enforces the grant inside the VM (`openat2`
path resolution and container mount/network/seccomp shaping). Enforcement
evidence is `ContainContained` (a container boundary), never syscall-deny
paddock parity. `yaah doctor` checks config, connectivity, protocol version
and image digest attestation via non-mutating `Version`/`Probe` calls.

`remote` is the *session* substrate path. Per-dispatch retained proposal
worlds on a remote lane (`world: remote`, `three_way`, `continue`, `fork`)
are separate follow-on work and are not enabled by `workspace.backend:
remote`.

The `containerd` backend requires a Linux containerd daemon: config
validation refuses it at load on any other platform. The daemon's socket is
root-owned by default, so a normal user needs one-time group access or every
session fails its startup probe with `connect: permission denied`. The
adapter builds the init spec from the image config through the daemon, and
`fifo_dir` defaults to a user-writable directory. `yaah doctor` reports the
workspace check when the stanza is present. `--workspace` has no effect in
this mode; the container is the containment boundary. See
[features.md](./features.md) for the user-facing behavior.

## Retained worktrees and turn checkpoints

A retained dispatch runs the sub-agent in its **own world** and returns a
sealed proposal; the orchestrator settles it with
`proposal select|apply|release|discard`. A local session defaults to a git
worktree and settlement writes the host tree; with `containerd.image` set,
`auto` may use a container proposal that still settles onto the host. In a
container session the world is a sibling container and settlement writes the
**session container**, leaving the host untouched until `apply_out`. Retained mode is available whenever the
goatherd root scope exists and the lane can provide a world; otherwise use
`agents.subagent.mode: shared` or expect the direct lane.

```yaml
agents:
  default:
    retained_repo_path: ""              # "" = the working directory
    retained_worktree_root: ""
    retained_worktree_bootstrap: ""
    turn_checkpoint_max: 0
    max_turn_restores: 3
```

| Key | Default | Meaning |
|---|---|---|
| `retained_repo_path` | `""` | Repository sub-agent worktrees are cut from, and where per-turn checkpoints operate. Empty uses yaah's working directory. |
| `retained_worktree_root` | `""` | Parent directory for sub-agent worktrees. Empty uses a `.yaah/goatherd-worktrees` directory inside the repository. |
| `retained_worktree_bootstrap` | `""` | Shell command run inside each fresh worktree — see below. |
| `turn_checkpoint_max` | `0` | Live turn checkpoints per sub-agent run; reaching the cap prunes/resets all live checkpoints. `0` = unlimited. |
| `max_turn_restores` | `3` | Turn-level restores per run, so a deterministically failing turn cannot rewind forever. |

### Speculating on a task

N dispatches of the same task issued in one turn run concurrently — one sub-agent
slot each, so `agents.subagent.max_concurrency` bounds the fan-out — and each
seals its own proposal. The orchestrator reads them, settles one, and discards
the rest; the losers' worktrees go with them.

There is deliberately no `attempts` knob on `delegate`. Parallel calls
already fan out, and a tool-level multiplier would duplicate that mechanism while
bypassing the concurrency accounting. What bounds speculation is your budget, not
the tool: three attempts cost three dispatches.

### What turn checkpoints cover

A turn checkpoint captures **workspace state plus the conversation**, so a turn
that ends in a tool-phase error or an exhausted iteration budget can rewind to
the state before it, rather than losing the whole attempt. Checkpoints are
single-use: a restore consumes one, and a fresh checkpoint is taken before the
next turn. `turn_checkpoints` (set per role) enables them, bounded by
`max_turn_restores`.

### Worktree isolation

Every retained dispatch runs in a detached `git worktree` — an isolated child
scope seeded with the parent's state — and the sub-agent's tools operate inside
it. Nothing it writes reaches the parent tree until the proposal is settled
(`select` fast-forwards, `apply` three-way merges, `discard` removes the
worktree).

Two consequences worth knowing:

1. **A worktree contains tracked files only.** `node_modules`, build caches,
   `.env`, and anything else gitignored are absent, so a dispatch that needs them
   cannot build or test. Use `retained_worktree_bootstrap` to recreate them, for
   example `npm ci` or `go mod download`.
2. **Isolation is filesystem-level, not a sandbox.** Worktrees share the host
   process, network, and the repository's object store. Containment is the
   separate `agents.subagent.containment`/`network` axis below.

### Work-unit root worktrees

By default subagent worktrees are cut from the repository yaah was launched
in. A **work unit** decouples that: it provisions one isolated root worktree
`W` and makes every retained dispatch in the session cut its proposal
worktree from `W` instead of from the process cwd's repository.

```text
R = /path/to/repo                       (canonical; orchestrator cwd)
└─ .yaah/
   ├─ work-units.json                   (inventory, atomic replace)
   └─ work-units/<slug>/                W = root worktree, linked to R
      └─ .yaah/goatherd-worktrees/
         └─ proposal-<timestamp>-<seq>/  each subagent's world
```

Enable it with `agents.default.work_units.enabled: true` or per invocation
with `yaah -w[=name]` (a bare `-w` auto-names the unit). Both patterns are
added to the target repo's `.git/info/exclude` before `W` is created: the
work-unit parent, and `.yaah/goatherd-worktrees/` so nested proposal
worktrees stay invisible to `git status` in every worktree.

| Key | Default | Meaning |
|---|---|---|
| `work_units.enabled` | `false` | Bind all retained dispatches to a work-unit root worktree |
| `work_units.root` | `.yaah/work-units` | Parent for root worktrees; relative paths resolve against the canonical repo, `~/` and absolute paths are accepted. Containment is enforced at session wiring, not config load |
| `work_units.units` | `[]` | Work units to provision at session start. Each entry is either a name (`alpha`) or `{name: alpha, repo: backend}` to target a named repo. `delegate(work_unit: "wu:<name>")` picks one per dispatch; omitting it uses the first unit |
| `work_units.repos` | `{}` | Map of short repo names to git repository paths. Relative paths resolve against `retained_repo_path` (or the process cwd when unset); `~/` is expanded |
| `work_units.discover` | `false` | Discover git repositories below a non-git launch directory (three levels deep) and register them by directory name |

`retained_worktree_bootstrap` runs inside `W` with `YAAH_WORKUNIT_BASE`
(the canonical repo) and `YAAH_WORKUNIT_PATH` (`W`) in its environment;
a failing bootstrap fails creation and removes the worktree.

Several work units can coexist in one session: list their names in
`work_units.units` (or combine it with `-w`). Each unit has its own root
worktree, root scope, and proposal registry. To target repositories below a
non-git parent, name them and attach a unit to each:

```yaml
agents:
  default:
    work_units:
      enabled: true
      repos:
        backend: ../backend
        frontend: ../frontend
      units:
        - name: api
          repo: backend
        - name: ui
          repo: frontend
```

With `discover: true`, git repositories up to three directories below the
launch directory are also registered under their directory names. When no
repo is named and the launch directory is not itself a git worktree, yaah
fails with a message naming the missing repo rather than silently using the
process cwd. `yaah doctor` validates named repos and reports discoveries.

`delegate` accepts an optional `work_unit: "wu:<name>"` argument to choose
which root a dispatch is cut from and settles into; an unknown id is refused
rather than falling back to the default. The `proposal` tool resolves a
proposal id to its owning unit, so settlement does not need to name the work
unit again. The REPL world banner lists the repositories targeted by the
session's work units.

Limits and lifecycle:

- Proposals settle into `W`, not into `R`. Applying `W`'s aggregate delta
  back to `R` is a deliberate separate step (`proposal release` exports a
  patch for that).
- `-w` cannot be combined with `--resume`/`--session`; a work unit starts a
  new session. `work_units.enabled` with `--resume` is refused so sealed
  proposals in the previous session's `W` cannot be stranded.
- Container sessions and `world: container` refuse a work unit explicitly:
  a linked worktree cannot seed a container copy-in.
- The inventory is reconciled against `git worktree list` at startup;
  stale entries are pruned. It is intentionally durable — a work unit may
  hold unsettled proposals — so a later startup failure does not remove it.
  Remove it explicitly once its proposals are settled; removal refuses a
  dirty root and refuses to destroy nested proposal worktrees.
- Phase 1 assumes one process owns a repo's inventory. It uses per-repo
  in-process locking and atomic writes; cross-process coordination is
  future work.

## Supervision

Supervision is always active: tracing is integral, and the kernel watches every
session's trace. Advisory rule firings are delivered as
steering into the running sub-agent loops.

```yaml
agents:
  default:
    supervisor:
      enabled: true          # arms the SUPERVISED DISPATCH path only on explicit true (D5); the rules engine's default-on is separate
      halt_root: false       # allow halting the session's root scope
      require_reversible: false  # refuse a supervised dispatch that cannot roll back
      rules:
        destructive_tool:
          enabled: true
        destructive_guard:
          enabled: true        # allow_commands: [] denies every shell call
        high_error_rate:
          enabled: true
          threshold: 0.5
          window: 10
        stuck_detection:
          enabled: true
          repeat_threshold: 3
```

**`enabled: true` also turns on supervised dispatch.** An EXPLICIT
`enabled: true` is what arms the supervised dispatch path for the `delegate`
tool: a dispatch that lane routing would run directly on the shared workspace
AND whose role can change it is upgraded to the isolated report lane, so its
work can be reverted by construction, and a dispatch whose pre-run workspace
snapshot cannot be captured fails at start instead of running unrevertable. A
role that cannot mutate the workspace keeps the shared lane — there is nothing
for a revert to undo, and a world forked at HEAD would only hide the session's
live tree from a dispatch that just reads it. Such a dispatch can never name a
`base_ref` world either: `base_ref` is refused on the shared lane, because
seeding one would mean rewriting the session's own tree rather than giving the
dispatch a world of its own.

**The upgrade is a guard, not the everyday mechanism.** Today's role routing
already isolates a workspace-mutating dispatch: it goes to the proposal lane or
the report lane, both of which own a world, and it reaches the shared lane only
when the role cannot write. So in practice the upgrade fires for a lane source
that is not the role registry — a hand-built or plugin `LaneForRole` routing a
workspace-mutating role to shared while a retained runtime exists (the nested
seam is not one: a nested dispatch has no retained runtime and is refused under
`require_reversible` instead) — and the promise supervision delivers in a
default session is the second one: a snapshot that cannot be captured fails the
dispatch instead of running it unrevertable, for a dispatch whose scope owns an
isolated world; a dispatch on the session's shared sandbox was never revertable
with or without the snapshot, so a capture failure there does not abort it. The default (key
absent) does NOT arm any of this — the rules engine is on by default, and
reading that as "supervise every dispatch" would change where every shared-lane
dispatch runs for sessions that never asked. `supervisor.require_reversible:
true` narrows the armed path further: a dispatched scope with no isolated
workspace of its own then fails at start rather than run with `Reversible`
false.

The armed path covers `delegate` dispatches only (foreground and background).
A workflow-hosted sub-agent dispatch goes through its own door
(`internal/workflow/host`) and is not start-gated: it already runs on the
report or proposal lane, both isolated when a retained runtime is configured,
but a failed pre-run capture is still a warning there and
`require_reversible` does not refuse it. Workflow supervision proper is the
phase-2 `fanout`/workflow seam (design §4.11); until it lands, do not read
`supervisor.enabled` as covering a workflow run's dispatches.

| Key | Default | Meaning |
|---|---|---|
| `supervisor.enabled` | on (tracing-gated) | Master switch for the advisory rules engine, on by default whenever tracing is on. An EXPLICIT `true` ALSO arms the supervised dispatch path above, which moves a workspace-mutating dispatch off the shared lane; the rules engine cannot arm it, because an absent key reads as on-by-default. Dispatch routing is owned explicitly by `supervisor.policy` (see the row below, which documents all three modes: `none`, `agent`, and the host-driven `headless` measurement loop) |
| `supervisor.halt_root` | `false` | Allow a rule or the `scope_ops` tool to halt the session's root scope |
| `supervisor.require_reversible` | `false` | Refuse a SUPERVISED dispatch whose scope owns no isolated workspace (a pure-causal fork, a container session's shared root, a session with no retained runtime) instead of running it with `Reversible` false. Only ever narrows a supervised dispatch: with supervision off, or on an unsupervised dispatch, nothing reads it; and it reaches `delegate` dispatches only — a workflow-hosted dispatch is not on the supervised path yet (design §4.11). It therefore has NO effect without an explicit `supervisor.enabled: true`, and session startup warns when it is set alone. Set it for measurement; leave it off for interactive use |
| `supervisor.policy` | `none` | Who runs the meta-agent supervision loop over a dispatch (docs/supervisor-policy-design.md §4.9): `none` — no loop, no `supervise` tool, rules engine only; `agent` — registers the `supervise` tool so the dispatching agent's own turn cycle is the loop. `agent` also **widens** an explicit `agents.default.tools` list by that one name (the policy stanza is the opt-in, like a configured MCP server): the list still decides every other tool. `agent` **degrades to no tool** when the session cannot serve it — the run registry, the scope manager, the trace store, or the session's root scope did not start (a session whose root scope could not be created has no descendants to supervise, and the tool's every call would refuse) — the tool is then not registered, `supervise` is recorded as omitted for the session's workspace record, and startup prints a warning naming the reason. `headless` — the host runs the loop instead of the model: one stateless JSON-mode completion per tick over the rendered snapshot (no conversation, no tools, and no `supervise` tool registered), applied through the same arbiter, which is the mode the measurement uses. It **requires** `supervisor.policy_model`; a missing model is a load-time validation error naming that key. |
| `supervisor.interval` | `5s` | Policy loop tick cadence, a Go duration (`5s`, `250ms`). Paces the host loop in headless mode and the wait between ticks in agent mode |
| `supervisor.trigger` | `always` | When the loop spends a model call: `always` (every tick with a live worker — the paper's protocol) or `on-change` (only when the previous tick's ingest saw a change: a scope advanced its cursor, errored, or named a file another scope also named) |
| `supervisor.actions` | `[steer, redirect, revert]` | The policy's action mask. Omit the key for all three. An **explicit empty list** (`actions: []`) masks every action: the loop still ticks and the rules engine still routes through its arbiter, it just applies nothing. `stop` is not a policy verb — it belongs to the rules engine (design D6) |
| `supervisor.cooldown_ticks` | `1` | Ticks after an intervention in which a scope ignores further ones. An explicit `0` disables the cooldown; omitting the key means one tick |
| `supervisor.max_interventions` | `0` (unlimited) | Cap on the policy's applied interventions over a batch's whole life. A rules stop is exempt in both directions — it never blocks on the cap and never spends it |
| `supervisor.prompt` | `v1` | Meta-prompt version. Only the locked v1 asset exists (`internal/prompts/supervision/meta_prompt_v1.md`, which `meta_prompt_v1` also names); an unknown value is a load-time error, because a measurement is only comparable to the paper's if the bytes are the ones it sent |
| `supervisor.policy_model` | (none) | Model for the headless decider: `provider/model` when the prefix names a configured provider, else a bare model on the session's default provider (the `compaction_model` spelling). Required for `policy: headless` |
| `supervisor.rules.destructive_tool.enabled` | `true` | Advisory warning on destructive tool declarations; inject-only. A `write` is classified by what the tool observed: overwriting an existing file warns, first-time creation passes, and a missing observation warns conservatively. Shell and `delete` matches are unchanged. |
| `supervisor.rules.destructive_guard.enabled` | `true` | Blocking pre-dispatch net for sub-agent `bash`/`powershell` and command-running `background_process` calls, with a synthesized denial result. Each denial stays legible afterwards: `scope_ops status` lists the refused command with the reason beside the count, and the refused sub-agent's own trace gains a `yaah.supervisor.shell_guard.deny.v1` fact naming the rule, the tool, the command, and the reason |
| `supervisor.rules.destructive_guard.allow_commands` | `[]` (deny every shell call) | Global default allowlist: shell commands a sub-agent may run, as anchored globs matched in full against the raw command (`*` crosses arguments, so `git status*` admits `git status -s` and refuses `echo git status`). A command carrying a shell control or redirection operator (`;`, `&&`, `||`, `|`, backtick, `$(`, `${`, `>`, `<`, newline) matches no pattern and is always denied, so a list cannot be escaped by chaining or redirecting. Empty stays deny-all. A role's own list — `agents.subagent.roles.<role>.allow_commands`, else the role file's `allow_commands` — replaces this list for that role; an explicit role-level `[]` is deny-all, not inherit |
| `supervisor.rules.high_error_rate.{enabled,threshold,window}` | `true`, `0.5`, `10` | Guidance when a scope's recent tool error rate crosses the threshold |
| `supervisor.rules.stuck_detection.{enabled,repeat_threshold}` | `true`, `3` | Guidance when a scope repeats the same tool call |

**With `agents.subagent.mode: shared` there is no lane to upgrade to.** The
supervised dispatch path upgrades a shared-lane dispatch whose role can change
the workspace to the report lane, which needs a retained runtime to provision
an isolated world. A session with no retained runtime therefore runs its
supervised dispatches on the shared workspace with `Reversible` false, and
`supervisor.require_reversible: true` refuses every dispatch after the scope is
forked.

`require_reversible: true` also refuses two model-reachable escapes: a per-call `revertable: false` on a supervised session (operator authority beats the opt-out — remove the argument or turn the key off), and a NESTED dispatch, i.e. a sub-agent calling `delegate` itself. A nested dispatch has no proposal runtime of its own, so its child runs on the session tree, outside the isolated world a revert of the parent rolls back; refusing it is what keeps the key's promise until nested dispatches inherit a lane (design §9). Without the key both run exactly as before.

The keys compose as: `mode:
shared` decides where dispatch runs, `enabled: true` decides whether the
supervised path is armed, and `require_reversible` decides whether an armed
dispatch that cannot roll back is allowed to run. All three reach
`delegate` dispatches; a workflow-hosted dispatch is not on the armed path
(see above, design §4.11).

## Sub-agent dispatch lane and confinement

Two `agents.subagent` keys (not `agents.default` — see the field table above)
decide *where a sub-agent runs* and *what it may touch*. They apply to
dispatched sub-agents only: the orchestrator runs on the host, unconfined.
That split is the point — the orchestrator is the part that must reach
everything.

**Retention — `mode: retained` (the default in local sessions).** Each dispatch
runs in its own `git worktree` and returns a proposal; the host tree is untouched until the
orchestrator applies it with the `proposal` tool. Read-only roles return an
empty changeset — retained always, so "did anything change?" is never the
question. `mode: shared` is the direct-to-host lane: the explicit opt-out from
retention.

**Confinement — `containment`, default `auto`.** Where the host can jail
(Landlock on Linux — syscall filtering; winacl on Windows — write-restricted
access checks; Seatbelt on macOS — per-process SBPL profiles) a dispatch runs
its shell inside a kernel-enforced confinement jail whose sole writable root is
its worktree. `auto` jails where the host can and **degrades visibly to
advisory** where it cannot, recording which happened on the sub-agent's trace;
`paddock` (alias `jail`) fails closed instead of degrading; `off` (or
`none`/`advisory`) always runs on the host. The orchestrator is never jailed
either way. For a code-level explanation of the mechanisms and their limits, see
[docs/jails.md](./jails.md).

**When the backend cannot keep its promise.** Being *available* is not the same
as being *enforceable*: a host can mint a restricted token and still fail its own
grant-conformance probe (winacl refuses when a declared writable root rejects the
canary write — "writable root … DENIES writes (profile too strict)"). That state
used to cost a dispatch lane **every** execution tool it had, because the
availability check had already passed and nothing re-evaluated afterwards: `go
build`, `go test`, `staticcheck` and `go_mod` all failed with `confinement:
fail-closed`, which reads like an agent error rather than a host one. The probe
failure is now what `auto` degrades on, exactly like an unavailable backend: the
command runs on the advisory host path, the reason is recorded once per workspace
(and reported by `tools.WorkspaceDegraded`), and one WARN names the backend. The
fallback is still withheld whenever it would lose something you asked for — a
declared `grants:` set or `network: deny_all`/`broker` — so `paddock`, narrowed
grants and egress rules keep failing closed and naming the fix.

> **The git rule.** A retained dispatch works in a
> **linked** `git worktree`, whose index and object store live in the *original*
> repository's `.git` — outside the jail's writable root. So a confined
> **`git add`/`commit`/`stash` is refused by the kernel**; read-only git
> (`status`, `diff`, `log`, `show`) is fine. This is **by design**: the
> sub-agent prepares changes and the orchestrator commits when it settles the
> proposal — which is what retention already meant. Granting `<repo>/.git` as a
> second writable root would fix the symptom and break the promise, letting a
> confined sub-agent rewrite the host repository's refs and objects.
>
> Because the raw failure is just `Permission denied`, the refusal now carries an
> explanation naming the writable root and the rule, and a confined sub-agent's
> prompt states the rule up front. `TestConfinedBuild_Acceptance` exercises the
> real linked-worktree layout and pins both.

Housekeeping writes are **redirected into** the worktree rather than the jail
being widened, on every confinement host: `HOME`, `TMPDIR`, `XDG_CACHE_HOME`,
`GOCACHE`, and `npm_config_cache` point at a `.yaah-scratch/` inside it (on
Windows the redirect adds `TEMP`, `TMP`, and the profile trees
`APPDATA`/`LOCALAPPDATA`/`USERPROFILE`, because winacl launches the child with
the caller's environment and those would otherwise point outside the writable
root). The scratch is scrubbed
before the proposal is sealed, so it never reaches the delta. Two *reads* the
redirect would otherwise hide are handled explicitly:

- `GOMODCACHE` is pinned against the *pre-redirect* environment, so a confined
  Go build reads the shared module cache instead of silently re-downloading into
  the scratch.
- `GIT_CONFIG_GLOBAL` is pointed at a small **shim** in the scratch that includes
  the user's real global git config files, resolved before the redirect. The
  moved `HOME` would otherwise hide the identity a commit needs ("Author identity
  unknown"). A shim rather than a direct pointer, because `GIT_CONFIG_GLOBAL`
  replaces *both* default files and takes a single path — naming one would drop
  the other, and a name in `~/.gitconfig` with the email in
  `$XDG_CONFIG_HOME/git/config` is a real configuration. The shim carries paths,
  not values, so no config content — `http.<url>.extraheader` tokens included —
  lands in the worktree, and each included file's own `include` paths still
  resolve against its real location.

The scratch itself is created defensively: **any** symlinked path component from
the worktree down to the scratch is refused — not only links that point outside.
A symlinked scratch is never intended, these writes happen in the unconfined
parent (where `MkdirAll` would follow the link), and telling a safe link from an
unsafe one is not worth the risk. A refusal **fails the dispatch** rather than
quietly confining without the redirect — a jailed body whose `HOME`/`TMPDIR`
still point outside the writable root would just fail confusingly. (`containment:
off` is the way to run unconfined.)

Credential *stores* (`~/.ssh`, `~/.git-credentials`, `~/.npmrc`, `~/.netrc`) are
deliberately not made reachable: the worktree bootstrap — which runs unconfined
before the body — is where authenticated inputs get prepared.

**Egress (`network`, default `allow_all`).** The jail governs the network as well as the
filesystem, because a sub-agent that cannot be trusted with your working tree
generally cannot be trusted with your network either:

- `deny_all` — no TCP egress at all. A dependency download or an HTTP call fails
  inside the sandbox.
- `broker` — a session egress broker is started and the jail pins egress **to its
  port**, so the only reachable destination is the broker, which admits just
  `network_hosts` (exact host names; patterns are rejected at validation rather
  than silently admitting nothing). `HTTP_PROXY`/`HTTPS_PROXY` are pointed at it
  inside the sandbox, so tools that honour the usual proxy variables route
  through it without configuration; hosts outside the list are refused by the
  broker.
- `allow_all` (the default) — ungoverned.

Four things to know about the guarantee:

- **The pin is by port, not by address.** Landlock's network rules are
  port-scoped, so "broker" means "the broker's port and nothing else", not
  "loopback only" — a confined body could still reach *some other host* on that
  port. True loopback-only pinning needs a network namespace (croft). The broker's
  host allowlist is what does the actual policy work.
- **It rides the jail, and it does not ride it silently.** `deny_all` and
  `broker` are kernel rules; the jail is where they live. So a restrictive posture
  that cannot be applied — `containment: off`/`advisory`/`none`, a workdir-less
  dispatch with no world to jail, a host with no usable jail, a backend with no
  network axis (winacl), or a Landlock ABI below 4 on Linux (filesystem-only:
  the jail exists, the network rule does not) —
  **fails the dispatch**, naming the fix, rather than running with open egress
  after you asked for none. `yaah doctor` reports the same conditions as a `FAIL`
  before you hit them.
- **Tools that run in this process are outside the jail.** A sub-agent's `http`
  and `webfetch` calls are made by the yaah process, not by a sandboxed child, so
  a jail cannot govern them — a restrictive posture therefore **omits those tools**
  from the dispatch (and says so in the sub-agent's prompt) rather than leaving a
  one-call hole. A client the sub-agent runs *itself* is governed normally.
- **This key governs host and container dispatches.** It is decided per
  dispatch, before any lane gate, so a workdir-less dispatch counts too (shared
  mode, or a model-supplied empty workdir): a restrictive posture there is
  refused, since nothing would jail the sub-agent. A per-dispatch container
  lowers the posture onto its netns: `allow_all` is host networking,
  `deny_all` is loopback-only, and `broker` is a netns-local proxy pinned to the
  session allowlist. The host-run `http`/`webfetch` tools are omitted under a
  restrictive posture in every lane, because those requests happen in the yaah
  process outside the container. An isolated session's shell uses that
  container's own posture; a restrictive posture omits the same two tools from
  its dispatches.

A confined sub-agent is told its posture up front ("there is no network egress"
or "egress is limited to an allowlist"), so a blocked fetch is not something it
has to discover by retrying.

Two limits to know about:

- **`/dev` is writable, not just `/dev/null`.** Every profile grants writes to
  the whole `/dev` subtree, because Landlock's path rule requires a *directory*
  (a rule on the device file is rejected with `EINVAL`) and Landlock has no deny
  rules, so `/dev/shm` cannot be carved back out. Seatbelt's Python profiles make
  the same allowance. So "sole writable root" means "sole root under the
  worktree's own tree": `/dev` is the one exception, and it comes with a
  world-writable tmpfs.
- **Git index writes in a linked worktree** are refused, as above.

### Containment across platforms

The containment family is one contract with per-platform mechanisms
(`goatherd-runtime/sandbox/*`). yaah picks the member per platform: `landlock`
on Linux, `winacl` on Windows, `seatbelt` on macOS, and nothing (advisory only)
elsewhere.

| | Linux | Windows | macOS |
|---|---|---|---|
| Mechanism | Landlock rulesets: kernel-enforced filesystem rights, port-scoped network rules | Write-restricted token, per-root write capability SIDs, Low integrity level, no-write-up label | Seatbelt SBPL profiles |
| Privilege | none | none (no elevation, container, or VM) | none (`sandbox-exec` ships with macOS) |
| Writable root | worktree plus redirected scratch | worktree only (per-root write grants) | worktree plus platform temp directories |
| Git rule | commit refusal with an explanation | same refusal; denials classified as discarded runs | profile denies writes under the repository's `.git` |
| Egress | `allow_all` / `deny_all` / `broker` (port pin) | `allow_all` only — no kernel network axis; restrictive postures fail closed | `deny_all` enforceable; broker allowlists are cooperative, not kernel-pinned |
| Placement & probe | `paddock` / `auto` / `advisory`, fail-closed probe | same contract, same fail-closed probe | same contract, same fail-closed probe |

Mechanism differences are deliberate and reported with distinct enforcement
tiers: Linux denies syscalls (`native-syscall-deny`), Windows denies access
checks (`native-access-check-deny`), macOS denies policy evaluations
(`native-sandbox-deny`). Seatbelt profiles need broad read access so toolchains
work; that is the documented trade-off, not a silent widening.

### The isolation vs egress matrix

**Isolation is a filesystem and workspace property. It is not "no network."**
Every mode below scopes *where files and processes live*; egress is a separate
axis with separate controls, and no workspace mode turns the network off. This
subsection is the one authoritative statement of the split — other docs point
here rather than restating it.

| Where the work runs | Filesystem boundary | Egress of the processes it starts | Egress of `http` / `webfetch` |
|---|---|---|---|
| Orchestrator / root session (local) | path containment only: `--workspace`, `agents.default.workspace_deny_patterns` | none — unconfined, no jail | the URL guard (below) |
| `mode: shared` dispatch | the host tree, same as the root | none — and a restrictive `network` is **refused**, because there is no workdir to jail | the URL guard |
| Retained dispatch (`proposal` / `report` lane, worktree) | worktree-only writable root under `containment`; advisory where no jail exists | `agents.subagent.network`: `allow_all` (default), `deny_all`, or `broker` + `network_hosts` | the URL guard — and a *restrictive* posture **omits** both tools, because they would bypass the jail |
| Per-dispatch container (`world: container`, or `auto` for a report lane) | the container, grant-shaped where configured | `agents.subagent.network` lowered onto the container: `allow_all` host netns, `deny_all` loopback-only, `broker` + `network_hosts` netns-local proxy | the URL guard — a *restrictive* posture **omits** both tools, because the request is made by the yaah process, outside the container |
| Isolated session (`workspace.backend: containerd`), and every dispatch inside it | the container | the container's own posture; `agents.subagent.network` does not govern the session container's shell | the URL guard — under a restrictive posture both tools are omitted, because the request is still made by the yaah process **outside** the container |

**What the URL guard blocks (`http`, `webfetch`; always on, in every lane).**
Both tools validate the URL before any request and share one guarded HTTP
client, so the policy holds in the host, retained and isolated lanes alike:

| Range | Examples |
|---|---|
| Loopback | `127.0.0.0/8`, `::1/128`, the names `localhost` and `*.localhost` |
| This host | `0.0.0.0/8` |
| RFC-1918 private | `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` |
| Link-local / cloud metadata | `169.254.0.0/16` (e.g. `169.254.169.254`) |
| IPv6 link-local and ULA | `fe80::/10`, `fc00::/7` |

Non-`http`/`https` schemes (`file:`, `ftp:`) are refused outright. The three
legs are: the pre-flight check, a redirect policy that re-validates every hop
(10 redirects, then refused), and a dial-time check of the IP actually
connected to — which is what closes the DNS-rebinding TOCTOU between the name
validated and the address opened. A host that cannot be resolved **fails
closed**. `blockedCIDRs` in `internal/tools/urlguard.go` is the authoritative
list; the table above summarizes it and must not be read as finer-grained than
the code.

**What the guard is not.** It is not a firewall and it governs no child process.
`bash`/`powershell` (`curl`, `npm i`, `go get`), `git` fetch/push, the Go tool
chain (`go_mod`, `go_test`, `staticcheck`), and MCP servers are reached through
processes the jail — not the guard — governs, which is exactly why a restrictive
dispatch omits `http`/`webfetch` on both host and container lanes instead of
trusting the guard there. Nor does
anything here reach traffic that is not a tool call: model requests (including
embeddings used by `memory_search`) and the update check are made by the yaah
process itself, so **`deny_all` does not make a dispatch silent** — the
sub-agent still talks to its provider. Finally, the retained-lane bootstrap
(`retained_worktree_bootstrap`) runs unconfined, before the body, and therefore
has full egress — that is where authenticated inputs are prepared on purpose.

The practical reading: `--workspace .` or a container backend confines *files*;
`agents.subagent.network` governs *jailed child processes*; the URL guard bounds
*the two tools that fetch URLs in this process*; and none of the three is a
complete network policy for the session.

Each dispatch records the resolved placement on the sub-agent's trace
(`yaah.subagent.confinement.v1`: requested vs resolved, backend, enforcement
tier, `enforced`, writable root), so an advisory run is never misread as jailed
— including the case where a backend is present but unusable. `yaah doctor`
reports the effective placement and this host's capability: `auto` with no
usable backend is a WARN, `paddock` is a FAIL.

## MCP servers

`mcp_servers` configures MCP servers that yaah connects to as a client.
Tools from connected servers are registered alongside built-in tools.

| Field | Default | Description |
|---|---|---|
| `command` | — | Executable for a stdio server |
| `args` | — | Arguments for a stdio server |
| `env` | — | Environment variables for a stdio server |
| `url` | — | Endpoint for an HTTP server |
| `transport` | inferred | `stdio` or `http` |
| `framing` | auto | stdio framing: newline-delimited or Content-Length |
| `headers` | — | Extra HTTP headers for an HTTP server |

Use either `command` + `args` (stdio) or `url` (HTTP). `agents.default.mcp_approval`
controls whether MCP-served tools are auto-approved, prompted, or denied.
`${VAR}` references are substituted from the environment in `command`,
`args`, `env` values, `url`, and `headers` values at connection time —
for example `Authorization: Bearer ${GITHUB_TOKEN}`. Map keys (env names,
header names) are literal. An unset variable expands to the empty string,
which surfaces as a connection/auth failure rather than being sent as
literal `${...}`.

## Observability reference

```yaml
observability:
  otel:
    enabled: false
    endpoint: localhost:4318     # OTLP/HTTP endpoint (SigNoz: 4318)
    service_name: yaah
    traces: true                 # emit trace spans (default: true)
    metrics: false               # emit OTLP metrics (default: false)
    verbose: false               # record full conversations + summaries
```

`YAAH_OTEL_ENABLED=true` enables tracing, and
`OTEL_EXPORTER_OTLP_ENDPOINT` overrides the configured endpoint. Both take
precedence over the YAML values.

## Hooks reference

```yaml
hooks:
  dir: ""                        # JSONL event log; empty disables hooks
```

Events: `session.start`, `session.end`, `turn.start`, `tool.start`,
`tool.end`, `conflict.check`, `conflict.detect`, `context.prune`,
`wait.start`, `wait.end`, `watch.arm`, `watch.fire`, and `watch.cancel` —
with timestamps, model, tool results, durations, and prune counters. Wait
and watch events carry the predicate kind, and outcome events also carry
the state, never the target (a URL, command or file path).

## Review reference

```yaml
review:
  passes_per_round: 5                # 3 or 5; default 5
```

| Field | Default | Description |
|---|---|---|
| `passes_per_round` | `5` | Number of independent reviewer passes before the meta-reviewer's fold in the in-session `review_panel` tool. `3` runs one pass per specialty (functional, maintainability, interface impact); `5` adds a repeat of the functional and maintainability passes. |

Only `3` and `5` are accepted (`0` means "unset" and uses the default);
anything else is refused during config validation. This setting is deliberately
config-only: a session that is being reviewed must not choose its own panel
size. The blocking rule (`error` at two sources) and the severity threshold are
likewise not model-settable. The `code-review-panel` workflow spec still runs
five passes; see [code-review-policy.md](code-review-policy.md) for the
topology and the evidence behind the default.

## Janitor

`yaah janitor` reclaims the residue a retained dispatch leaves behind.
`yaah janitor scan` classifies and reports it read-only; `yaah janitor run`
reclaims the safe set. Scratch is always swept. Worktrees and settled proposal
artifacts are reclaimed only when `agents.default.janitor.settled_worktree_age`
is set to a duration (e.g. `168h`) and the path has been untouched for that
long — an empty value disables that reclamation entirely, because a landed
delta deserves a human-review window before its shadow is swept. Three worktree
classes qualify: a terminal scope whose worktree was never torn down, a
stranded settled proposal whose worktree is no longer a registered worktree,
and deleted-session residue — a worktree whose owning session was deleted,
recorded in `<repo>/.yaah/janitor-residue.json` before its trace path was
evicted. Every class is reclaimable only when its repository is known
(provenance is required), the current occupant is still that repository's
worktree, and the path is no longer a live registered worktree.

Container-lane proposal artifact directories under `.yaah/proposals/` are
classified by marker: a settled artifact (the host write landed, only the
directory removal was missed) is reclaimable past the age threshold; an
interrupted apply (`applying.json` with no settled marker) is force-only,
because the host tree may already carry partial writes; an open proposal (no
marker) is never touched. `janitor run --force` bypasses the age threshold and
enables interrupted-artifact reclamation, but it still refuses an applying
marker fresh enough to belong to a running settlement — do not run `--force`
alongside an active dispatch settlement; stop dispatch work first. `yaah
doctor` runs the same scan. For a single, verified leftover use `yaah goatherd
prune <path>` or `yaah goatherd prune-container <id>` instead.

```yaml
agents:
  default:
    janitor:
      settled_worktree_age: 168h
```

## Embeddings reference

Semantic memory search uses vector embeddings from either an OpenAI-compatible
`/v1/embeddings` endpoint (LM Studio, Ollama, llama.cpp, or cloud providers) or
an in-process GGUF model — no Ollama or LM Studio needed on that path
(`yzma` + `purego` over prebuilt llama.cpp bindings).

| Field | Default | Description |
|---|---|---|
| `backend` | `""` (`http`) | `http` calls an OpenAI-compatible endpoint; `gguf` embeds in-process from a local GGUF model |
| `provider` | — | `http` only: provider name from the `providers` map. Its `base_url` hosts the embeddings endpoint. Semantic search is off without it |
| `model` | — | `http` only: embedding model name sent to `/v1/embeddings` (e.g. `text-embedding-nomic-embed-text-v1.5` for LM Studio, `nomic-embed-text:latest` for Ollama, `local` for llama-server) |
| `model_path` | — | `gguf` only: path to the GGUF model file. Setting this alone makes the `gguf` backend live |
| `lib_path` | `""` (loader default) | `gguf` only: prebuilt llama.cpp shared library to load |
| `query_prefix` | `""` | Asymmetric prefix for queries, e.g. `search_query: ` for nomic-style models; applied by both backends |
| `document_prefix` | `""` | Asymmetric prefix for documents, e.g. `search_document: `; applied by both backends |

Each `memory_add` embeds synchronously so entries are searchable immediately.
Messages are embedded asynchronously during the agent loop so persist never
blocks. A startup reconciler backfills embeddings for any entries created
before the embedding provider was configured.

Memory search tries cosine-similarity vector search first and falls back to
FTS5 keyword search. Results are scored and sorted.

## Editor reference

```yaml
editor: code --wait              # overrides $EDITOR and $VISUAL
```

Resolution order: `editor` field → `$EDITOR` → `$VISUAL` → `vi`.

## Theme reference

```yaml
theme: light                     # dark | light | a file name under ~/.yaah/themes
```

The `theme:` key selects the TUI's colour theme. Resolution order:

1. `theme:` in config — `default` (yaah's signature dark look), `dark` or
   `light` pick the builtin themes; any other name loads
   `~/.yaah/themes/<name>.yml` (or `<name>` when it already has an
   extension). Only the base name is used, so the file always lives directly
   under `~/.yaah/themes`.
2. otherwise the environment default via `YAAH_THEME` (`light`, else `dark`),
   honouring `NO_COLOR`.

A `theme:` that names a missing or unreadable file is a hard error at TUI
startup — never a silent fall-back to `dark`, because a theme that does not
load is a misconfiguration you need to see. Theme selection is TUI-only: a bad
theme fails `yaah tui` and never blocks a one-shot run or any other
command.

## Terminal UI reference

```yaml
ui:
  zoom: 1                        # 0 output | 1 summary | 2 detail | 3 full
```

The `ui:` stanza holds the terminal UI's persisted display preferences. `zoom`
is the transcript zoom level the TUI opens at:

| Level | Name | Content |
|---|---|---|
| 0 | output | prompts and the model's own text only |
| 1 | summary | the default: adds one-line tool blocks, the reasoning block's one-line header, and turn markers |
| 2 | detail | adds reasoning bodies (a thinking phase's full text) |
| 3 | full | expands tool arguments and (truncated) tool results |

There is no fifth rung. The ladder used to end at `4 everything`, which
repainted a size-limited tool result from the spill file the engine wrote when it
truncated one; that rung is retired, and painting a tool result at full depth is
a future design rather than a level you can select. A `ui.zoom` of `4` written
by a build that still had it opens at `3 full`.

The level is changed in the TUI with `:zoom in|out|0..3`, `ctrl+g` (zoom in)
and `ctrl+n` (zoom out), and the info pane's `yaah` section shows it as a
`Zoom: <level> <name>` row (`Zoom: 1 summary` at the default). **Every change is written back to this key**, so the next launch opens
at the same detail; the write is a node splice that keeps every other key and
comment in the file, committed atomically. The number is written as you asked
for it: clamping happens on read, not on write, so hand-editing the file to `9`
leaves `9` in the file and opens the session at the top rung. If that write
fails (a read-only home, a full disk) the level still changes for the session
and the status line says `… not saved: <why>` instead of failing silently. Set
it by hand to choose a starting level, or delete the key to fall back to the
default. A value outside 0–3 is clamped on read rather than refused — a
display preference never fails a session (unlike `theme:`).

### Writing a theme

A theme file is YAML merged onto the builtin `dark` template, so you list only
the colours you want to change; an omitted key keeps its default. Every colour
must be `#RRGGBB` — an unparseable value is rejected at load rather than being
silently painted as the terminal default. Quote every value: an unquoted
`heading: #00ffff` parses as `heading:` plus a comment, i.e. an empty value, and
a present-but-empty key is an error naming the key and the quoting fix — never a
quiet fall-back to the default. The dark builtin theme in full (the light
theme uses the same keys with its own values):

```yaml
# Text hierarchy
heading: "#00ffff"               # section headers, bold primary text
detail: "#cc99ff"               # info pane data values
secondary: "#9988bb"            # descriptive text — task descs, elapsed times
dim: "#888888"                  # faded chrome — separators, placeholder text

# Message roles
user: "#ff00ff"                 # user messages
system: "#888888"               # system/info messages
error: "#ff5555"                # error messages

# Status
connected: "#00ffff"            # active/connected indicator

# Backgrounds
conversation_bg: "#000000"      # conversation pane fill (true black)
surround_bg: "#262626"          # everything around the conversation

# Default foregrounds for text with no colour tag of its own
conversation_fg: "#ffffff"      # plain conversation text (assistant markdown)
surround_fg: "#ffffff"          # chrome: input text, todo content, picker items, modal labels

# Harness wake
watch_fire: "#ff00ff"           # fired-watch transcript row

# Tool blocks
mcp_tool: "#cc99ff"             # MCP-served tool labels (tool_colors name misses)
tool_detail: "#888888"          # tool block args/duration/result rows
reasoning: "#cc99ff"            # reasoning block header (glyph, icon, label)

# Borders
input_border: "#ff00ff"
info_pane_border: "#00ffff"
tasks_pane_border: "#ffff00"
subagents_border: "#cc99ff"
workflow_pane_border: "#4488ff"
conversation_border: "#9988bb"

# Markdown rendering in the conversation
md_heading: ["#00ffff", "#00ffff", "#00ffff", "#00ffff", "#00ffff", "#00ffff"]
md_link: "#00ffff"
md_code_fg: "#cc99ff"
md_quote_fg: "#9988bb"
md_hr: "#888888"

# Role / tool colour maps — merged entry-by-entry onto the builtin maps, so
# you can add or override individual entries but not delete one.
role_colors:
  developer: "#00ff88"
tool_colors:
  bash: "#00ff88"
```

Two background values carry a special empty-string meaning: `surround_bg: ""`
leaves the terminal's own background in place (an opt-out of the grey chrome),
and `conversation_bg: ""` asks for a transparent conversation pane — though the
pane guards that sentinel and paints true black rather than showing the
terminal through it. `NO_COLOR` wins over the surround setting: with it set, the surround
resolves to the terminal default regardless of the configured value.

`md_heading` must have exactly six entries when present (one per heading
level).

Two foreground values are the default for text that carries no colour tag of
its own, and they are what make a light surface readable. `conversation_fg` is
the foreground for plain conversation text (assistant markdown);
`surround_fg` is the foreground for chrome on the surround — input text, todo
content, picker items and modal labels, plus the `tview.Styles.PrimaryTextColor`
fallback every untagged widget inherits. Both builtins keep a black
conversation pane and so set `conversation_fg: "#ffffff"`; a theme file may set
a light `conversation_bg` and pair it with a dark `conversation_fg` — untagged
conversation text takes the theme's foreground, not the pane's chrome global.
`surround_fg` follows `surround_bg` (the light builtin pairs its `#dcdcdc`
chrome with `#333333`). Neither key accepts the empty string: an empty
foreground would resolve to the terminal default and silently disappear.

### Desktop surfaces and status (desktop only)

Ten further keys colour the desktop app's chrome and status indicators. They
are ignored by the TUI and are all optional: the builtin `dark` and `light`
leave them empty and the desktop derives a fallback from the theme's own
`surround_bg`, `conversation_bg` and `heading`, so a TUI-only theme keeps
working unchanged. A present key overrides that derivation.

```yaml
# Desktop surfaces
surround_pane: "#313131"        # side-column rails (workspace / panel asides)
pane_header: "#131313"          # header strips (chat, sidebar, panel tabs)
surround_panel: "#3c3c3c"       # raised bars and cards on the surround
conversation_surface: "#0f0f0f" # raised surface inside the conversation pane
conversation_inset: "#000000"   # inset wells inside the conversation pane
selection: "#197272"            # selection-highlight background

# Desktop status
status_success: "#6ee7b7"
status_danger: "#fda4af"
status_info: "#38bdf8"
status_warning: "#fcd34d"
```

The three `surround_*` keys are the desktop's surface model — the outer rails,
the header strips, and the raised bars and cards — and the two
`conversation_*` keys do the same inside the conversation pane. The `status_*`
keys colour success / error / info / warning indicators. The example values
above are the signature dark look's derivations (`default.yml` spells them out,
and `scripts/new-theme.sh` derives all ten from the palette).

Selection backgrounds in the TUI (command palette, question, pickers) and the
startup banner are not yet part of the theme surface.

`scripts/new-theme.sh` generates a theme file from a small palette of
surfaces, text tiers and accents instead of the full key list — see
[From a palette](../themes/README.md#from-a-palette).
