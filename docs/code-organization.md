# Code Organization

yaah favors a clear package boundary over a perfectly uniform file size.
This page describes the current layout and the conventions used when adding
or splitting code.

## Package layout

```
yaah/
├── main.go                     # jail.MaybeRunTrampoline, then cmd/yaah.Execute()
├── cmd/yaah/                   # cobra commands + composition root
│   ├── wiring*.go              # session construction: providers, tools, prompts
│   ├── build_loop.go           # per-run agent loop builder
│   ├── session.go              # agentSession plumbing
│   ├── acp_cmd.go              # ACP server shim
│   ├── web*.go                 # browser UI + SSE view
│   ├── tui.go                  # terminal UI entry point
│   └── ...                     # config, doctor, skill, mcp, memory, trace
│
├── internal/
│   ├── acp/                    # ACP JSON-RPC server
│   ├── acpclient/              # ACP client for external agents (TaskRunner backend)
│   ├── agent/                  # agent loop and its subpackages
│   │   ├── context/            # pure context helpers (tokens, prune, truncation)
│   │   ├── events/             # typed events + hooks
│   │   ├── llm/                # provider client: streaming, retry, fallback
│   │   ├── pipeline/           # middleware pipeline
│   │   └── runner/             # sub-agent dispatch wiring
│   ├── atomicfile/             # atomic file replace, with a Windows replace-retry
│   ├── banner/                 # startup/status banner rendering
│   ├── budget/                 # iteration/turn budget resolution
│   ├── conflictapi/            # neutral conflict evidence shared by tools and the engine
│   ├── compactiontext/         # strings-only compaction wording + body renderer
│   ├── commandgate/            # shared Bash AST command assessment + allow-prefix matching
│   ├── config/                 # config load/validate
│   ├── control/                # control-plane message types
│   ├── coop/                   # in-process worker-to-worker relay for the coop arm (yaah-cny5)
│   ├── cwdpath/                # cwd canonicalization
│   ├── dispatch/               # retained-dispatch lane: proposals, git delta, dispatch worlds
│   ├── doctor/                 # diagnostics
│   ├── effectpolicy/           # structural effect-surface authority (Match/Plan) for the sub-agent guard
│   ├── embedding/              # embedding-model clients (HTTP + GGUF) moved out of memory (yaah-1100)
│   ├── engine/                 # provider/model resolution, session defaults, and the session's pending-event buffer (moved from cmd/yaah)
│   ├── envelopecheck/          # result-envelope/doc parity gate shared by tools + dispatch
│   ├── errorclassify/          # provider error classification
│   ├── instructions/           # AGENTS.md/CLAUDE.md discovery
│   ├── jail/                   # per-platform containment selection
│   ├── janitor/                # dispatch-residue classifier + reclaimer: trace lifecycle + registry + filesystem
│   ├── jobs/                   # background sub-agent jobs + I/O contract
│   ├── joinwait/               # one cancel-then-bounded-join helper shared by acp and jobs
│   ├── jsonobject/             # single owner of "read the JSON payload out of model text"
│   ├── jsonrpc/                 # shared JSON-RPC 2.0 wire types + framing (mcp, acp)
│   ├── mcp/                    # MCP client (stdio + HTTP)
│   ├── memory/                 # SQLite sessions, memory, FTS5, embeddings
│   ├── observability/          # OpenTelemetry tracing + span buffer
│   ├── parity/                 # Goatherd parity ledger drift guard
│   ├── plans/                  # PLAN.md discovery/parsing
│   ├── process/                # background process manager
│   ├── prompts/                # embedded identity, roles, tool docs
│   ├── promptqueue/            # id-bearing FIFO for user-typed steer/follow-up input
│   ├── permissionplan/         # monitor-assignment compiler unifying jail + settlement authority
│   ├── permissionrules/        # permission-rule vocabulary leaf (Effect/Rule/Rules + YAML decoding)
│   ├── permissions/            # ordered rulesets: globs + strict bash allow_prefix
│   ├── providerhealth/         # per-credential circuit breaker + persisted cooldowns
│   ├── providers/              # OpenAI-compatible + Anthropic clients
│   ├── pubsub/                 # typed event broker
│   ├── recovery/               # crash recovery for orphaned scopes
│   ├── repl/                   # REPL history and slash commands
│   ├── reportpage/             # byte-window paging for retained dispatch reports
│   ├── residue/                # per-repo janitor residue ledger (deleted-session worktree provenance)
│   ├── retention/              # kernel-first session eviction + GC sweep
│   ├── rolefile/               # role frontmatter parsing/validation
│   ├── runs/                   # protocol-neutral run/task record (task-style surfaces)
│   ├── sandboxfake/            # in-memory sandbox test double
│   ├── sessions/               # engine-level session registry
│   ├── skills/                 # SKILL.md discovery/parsing
│   ├── spinner/                # terminal spinner primitives
│   ├── subagent/               # role definitions and registry
│   ├── supervision/            # supervision engine: registry, reaper, batch/headless decider, in-flight/records/snapshot, advisory rules + destructive guard
│   ├── supervisionapi/         # neutral supervision errors and Firing shared by agent and tools
│   ├── supervisionrender/      # renders a supervision snapshot into the meta-agent prompt text
│   ├── termcolor/              # single ANSI-colour decision for CLI output (NO_COLOR, TTY, force flags)
│   ├── textclip/               # single owner of UTF-8-safe bounded string cuts
│   ├── todo/                   # todo-list model shared by views
│   ├── toolargs/               # strict argument decoding shared by tools and dispatch
│   ├── tracestore/             # trace store open seam: backend + DSN from config → kernel StoreConfig
│   ├── toolcontract/           # neutral contracts (Tool, DangerClassifier, question input) shared by agent, tools and control
│   ├── toolfmt/                # shared tool result formatting
│   ├── tools/                  # built-in tools
│   ├── tui/                    # tview components
│   ├── types/                  # message and chat request types
│   ├── update/                 # release checking and self-update
│   ├── wake/                   # wait_for/watch predicate engine + armed watches
│   ├── workflow/               # declarative workflow DSL: spec, validate, run
│   ├── worldinfo/              # resolved dispatch-world reporting
│   └── yaahhome/               # home-directory resolution
│
├── docs/                       # user and developer documentation
├── bench/                      # benchmark harnesses
├── AGENTS.md                   # repository conventions for AI assistants
├── CONTRIBUTING.md
└── SECURITY.md
```

## File-size guidelines

| Size | Guidance |
|---|---|
| < 300 lines | Ideal |
| 300–500 lines | Acceptable when the file has one clear concern |
| 500–800 lines | Consider splitting by responsibility |
| > 800 lines | Split unless the file is generated or a deliberately flat table |

Tests may be larger. Generated code is exempt. Similar functions (for
example middleware implementations) may live in one file when splitting
would add indirection without improving navigation.

## Splitting principles

1. Split by responsibility, not by line count alone.
2. Keep a type and its methods together unless the type is genuinely
   multi-concern.
3. Avoid introducing dependency cycles; prefer small interfaces at the
   consumer.
4. Keep tests next to the code they test.
5. Split in reviewable steps and run `go build ./...` and `go test ./...`
   after each step.

## Naming conventions

- `types.go` — shared type definitions
- `<name>.go` — main implementation for a type or feature
- `<name>_<subfeature>.go` — a distinct sub-feature
- `<name>_test.go` — tests for that file
- `helpers.go` / `util.go` — use sparingly; prefer a named package

## Package conventions

- **`internal/`** is for implementation packages; `cmd/` is the composition
  root and should not grow domain logic.
- **Dependency injection over globals.** Session-scoped state (providers,
  registries, stores, trace handles) is passed explicitly.
- **Leaf packages stay leaf.** `internal/agent/context` and
  `internal/agent/events` do not import the agent loop.
- **Interfaces are defined at the consumer** when that keeps the dependency
  graph acyclic.
- **Errors are values.** Wrap with `%w`; use sentinel errors for conditions
  callers must classify.

## Established patterns

### Middleware (`internal/agent/pipeline`)

Each middleware is a small file implementing `PrepareStep`, `PostModel`, and
`PostTool`. Builders live in `config.go`; the orchestrator and sub-agent
pipelines share named builders where behavior is identical.

### Tools (`internal/tools`)

Each tool implements `Name`, `Description`, `Schema`, and `Execute`. Leaf
tools are registered in `leafTools`; runtime-wired tools are registered by
the composition root. Filesystem tools implement `FilesystemTool`; host-only
tools are explicitly classified so isolated registries can omit them.

### Command gate (`internal/commandgate`)

The leaf package owns Bash AST assessment, literal call-source extraction for
the conservative legacy fallback, and strict allow-prefix matching.
`internal/permissions` wires that matcher to the bash-only `allow_prefix`
configuration effect while leaving ordinary allow globs unchanged. Tools and
agent authorization share the verdict through `internal/toolcontract`, so
execution and approval cannot drift into separate classifiers. See
[command-gate.md](./command-gate.md) for the tri-state, configuration, and
exact-grant contract.

### Providers (`internal/providers`)

The OpenAI-compatible and Anthropic clients share the `types.ChatRequest` /
`ChatResponse` contract. Provider-specific wire translation, streaming, and
error conversion stay in the provider package.

### Provider health (`internal/providerhealth`)

The circuit breaker is a leaf package shared by the LLM retry ladder and
provider credential fingerprints. The classified retry ladder is the only
health writer. Open transitions, cooldown re-arms, and recovery clear the
breaker through atomic write-through snapshots under `~/.yaah/`; only digests,
timestamps, and trip counts are persisted, never raw credentials.

## Tooling

```bash
go build ./...
go test -shuffle=on ./...
go vet ./...
gofmt -l .          # must be empty
go run honnef.co/go/tools/cmd/staticcheck@latest ./...
```

See [CONTRIBUTING.md](../CONTRIBUTING.md) for the review checklist and
[architecture.md](./architecture.md) for the runtime design.
