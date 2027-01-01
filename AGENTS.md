# AGENTS.md — yaah

> Notes for AI coding assistants (and humans) working on the yaah codebase.

## What yaah is

yaah is a vendor-free AI agent harness: one Go static binary, minimal config
at `~/.yaah/`, skills at `./.agents/` (project, tracked) and `~/.agents/`
(cross-tool standard, per-machine), and an MCP client for stdio and HTTP
servers. The agent-facing server surface is ACP (`yaah acp serve`). See
[README.md](./README.md) for the user-facing pitch,
[docs/architecture.md](./docs/architecture.md) for the runtime design, and
[docs/acp.md](./docs/acp.md) for the ACP v1 server surface and client setup.

## Local-only directories

These are local to a developer's working copy. Never commit generated state
from them:

- **`.scratch/`** — scratch space for cloning third-party repos while building
  a skill. Real dependencies are pinned in `go.sum`.
- **`.yaah/`** — local runtime state, including the `goatherd-worktrees/`
  checkouts that proposal settlement creates. Each is a full copy of the repo
  at an older commit, so a repo-wide `find` or `grep` matches every file twice
  and reports stale code as current. Search with `git grep`, which respects
  the ignore rules.
- **`.issues/`** — a checkout of the nested bleat issues repo
  (goatherdai/yaah-issues), gitignored here; the code repo commits only the
  `.issues.json` pointer. `bleat init` materializes it after a fresh clone
  or `git clean -fdx`. Memories under `.issues/memories/` are local-only
  (gitignored inside the issues repo).
- **`.ghost/`, `.claude/`, `.qwen/`, `.hermes/`, `.kilo/`, `.serena/`,
  `.entire/`, etc.** — metadata for AI coding tools.
- **`pours/`** — local SigNoz telemetry stack deployment config.

## Repo layout

```
yaah/
├── main.go                      # jail.MaybeRunTrampoline(os.Args), then cmd/yaah.Execute()
├── cmd/yaah/                    # cobra commands + composition root
│   ├── root*.go                 # build-time vars, persistent flags, dispatch
│   ├── session*.go              # agentSession plumbing and options
│   ├── wiring*.go               # providers, tools, prompts, OTel, MCP
│   ├── build_loop.go            # per-run LoopBuilder + runPrompt
│   ├── provider_resolve.go      # session approval/directives, persona routing, stored model pick (resolvers moved to internal/engine)
│   ├── repl_loop.go             # interactive REPL
│   ├── acp_cmd.go               # ACP server shim (server in internal/acp)
│   ├── web*.go                  # browser UI + SSE view
│   ├── tui.go                   # terminal UI entry point
│   └── ...                      # config, doctor, skill, mcp, memory, trace, update
├── internal/
│   ├── acp/                     # ACP JSON-RPC server
│   ├── acpclient/               # ACP client: drive external agents as TaskRunner backends
│   ├── agent/                   # agent loop, events, pipeline, tools, context
│   │   ├── context/             #   pure context helpers (tokens, split, prune)
│   │   ├── events/              #   typed events + hooks
│   │   ├── llm/                 #   LLM client: streaming, retry, fallback
│   │   ├── pipeline/            #   middleware pipeline
│   │   └── runner/              #   sub-agent dispatch wiring
│   ├── atomicfile/              # atomic file replace (Windows replace-retry)
│   ├── banner/                  # startup/status banner rendering
│   ├── budget/                  # pure sub-agent budget resolution
│   ├── conflictapi/             # neutral conflict evidence shared by tools and the engine
│   ├── compactiontext/          # strings-only compaction wording + body renderer
│   ├── commandgate/             # shared Bash AST command assessment + allow-prefix matching
│   ├── config/                  # config load, env substitution, validation
│   ├── control/                 # typed control-plane messages (todos, questions, approvals)
│   ├── coop/                    # in-process worker-to-worker relay for the coop arm (yaah-cny5)
│   ├── cwdpath/                 # cwd canonicalization shared by store + filters
│   ├── dispatch/                # dispatch lanes, proposal settlement, git-delta apply
│   ├── doctor/                  # `yaah doctor` checks
│   ├── effectpolicy/            # structural effect-surface authority (Match/Plan) for the sub-agent guard
│   ├── embedding/               # embedding-model clients (HTTP + GGUF) moved out of memory (yaah-1100)
│   ├── engine/                  # provider/model resolution, session defaults, and the session's pending-event buffer (moved from cmd/yaah)
│   ├── envelopecheck/           # envelope/doc parity gate shared by tools + dispatch
│   ├── errorclassify/           # provider error classification
│   ├── instructions/            # AGENTS.md/CLAUDE.md discovery
│   ├── jail/                    # per-platform containment backend selection
│   ├── janitor/                 # dispatch-residue classifier + reclaimer: trace lifecycle + registry + filesystem
│   ├── jobs/                    # background jobs + sub-agent I/O contract
│   ├── joinwait/                # one cancel-then-bounded-join helper shared by acp and jobs
│   ├── jsonobject/              # single owner of "read the JSON payload out of model text"
│   ├── jsonrpc/                  # shared JSON-RPC 2.0 wire types + framing (mcp, acp)
│   ├── mcp/                     # MCP client (stdio + HTTP)
│   ├── memory/                  # SQLite sessions, memory, FTS5, embeddings
│   ├── observability/           # OpenTelemetry tracing + span buffer
│   ├── parity/                  # Goatherd parity ledger drift guard
│   ├── permissionplan/          # monitor-assignment compiler unifying jail + settlement authority
│   ├── permissionrules/         # permission-rule vocabulary leaf (Effect/Rule/Rules + YAML decoding)
│   ├── permissions/             # ordered allow/allow_prefix/deny/ask tool rules
│   ├── plans/                   # PLAN.md discovery/parsing
│   ├── process/                 # background process manager
│   ├── prompts/                 # identity, roles, tool docs, prompt assembly
│   ├── promptqueue/             # id-bearing FIFO for user-typed steer/follow-up input
│   ├── providerhealth/          # per-credential circuit breaker + persisted cooldowns
│   ├── providers/               # OpenAI-compatible + Anthropic clients
│   ├── pubsub/                  # typed event broker
│   ├── recovery/                # crash recovery for orphaned scopes
│   ├── repl/                    # REPL history, slash commands, colors
│   ├── reportpage/              # byte-window paging for retained dispatch reports
│   ├── residue/                 # per-repo janitor residue ledger (deleted-session worktree provenance)
│   ├── retention/               # owner-scoped session eviction + GC sweep ordering
│   ├── rolefile/                # role frontmatter parsing/validation
│   ├── runs/                    # protocol-neutral run record (dormant; intended for A2A)
│   ├── sandboxfake/             # in-memory sandbox test double
│   ├── sessions/                # engine-level session registry (all views)
│   ├── skills/                  # SKILL.md discovery/parsing
│   ├── spinner/                 # terminal spinner primitives
│   ├── subagent/                # role definitions and registry
│   ├── supervision/             # supervision engine: registry, reaper, batch/headless decider, in-flight/records/snapshot, advisory rules + destructive guard
│   ├── supervisionapi/          # neutral supervision errors and Firing shared by agent and tools
│   ├── supervisionrender/       # renders a supervision snapshot into the meta-agent prompt text
│   ├── termcolor/               # single ANSI-colour decision for CLI output (NO_COLOR, TTY, force flags)
│   ├── textclip/                # single owner of UTF-8-safe bounded string cuts
│   ├── todo/                    # todo-list model shared by the views
│   ├── toolargs/                # strict tool-argument decoding, unknown-key errors
│   ├── tracestore/              # trace store open seam: backend + DSN from config → kernel StoreConfig
│   ├── toolcontract/            # neutral contracts (Tool, DangerClassifier, question input) shared by agent, tools and control
│   ├── toolfmt/                 # shared tool result formatting
│   ├── tools/                   # built-in tools (dispatch lane is internal/dispatch)
│   │   └── substrate/           #   session sandbox, workspace bootstrap, apply-out
│   ├── tui/                     # tview UI components
│   ├── types/                   # message and chat request types
│   ├── update/                  # release checking and self-update
│   ├── wake/                    # wait_for/watch predicate engine + armed watches
│   ├── workflow/                # typed workflow documents (dir only, no package)
│   │   ├── ir/                  #   resolved immutable workflow graph
│   │   └── spec/                #   typed v1 spec, canonical JSON + spec hash
│   ├── worldinfo/               # resolved dispatch-world reporting
│   └── yaahhome/                # home resolution (yaah + user home), stdlib-only leaf
├── docs/                        # user and developer docs; see docs/architecture.md
│                                # and docs/configuration.md for the entry points
├── bench/                       # benchmark harnesses
├── tools/cataloggen/            # manual regenerator for providers/catalog/data.json
├── scripts/                     # acp-tck.sh, package-release.sh
├── .agents/                     # project skills and roles; role files carry mode:
├── .github/workflows/ci.yml     # CI: gofmt, vet, staticcheck, test, native build (ubuntu/macos/windows)
├── README.md
├── CONTRIBUTING.md
├── SECURITY.md
├── AGENTS.md
└── LICENSE                      # MIT OR Apache-2.0
```

## Build and test

```bash
go build .                      # produces ./yaah
go test ./...                   # all tests
go vet ./...                    # vet
gofmt -l .                      # must be empty
go run honnef.co/go/tools/cmd/staticcheck@latest ./...   # staticcheck

# Cross-compile
GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags '-s -w' -o dist/yaah-darwin-arm64  .
GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags '-s -w' -o dist/yaah-darwin-amd64  .
GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags '-s -w' -o dist/yaah-linux-amd64    .
GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags '-s -w' -o dist/yaah-linux-arm64    .
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags '-s -w' -o dist/yaah-windows-amd64  .
```

Install locally:

```bash
go build -trimpath -ldflags '-s -w' -o yaah .
ditto --norsrc yaah ~/.local/bin/yaah  # macOS: avoids Gatekeeper quarantine
```

## Dev loop (ACP over stdio)

Drive a rebuilt binary through `yaah acp serve`, the ACP v1 server over
stdio (newline-delimited JSON-RPC): edit, `go build`, restart the process,
then send `initialize` → `session/new` → `session/prompt` and read the
`session/update` stream. Each drive spawns a fresh process, so every
iteration picks up the new binary. One observable change per iteration;
trust trace data over model self-report. Full workflow:
`.agents/skills/yaah-dev-loop/SKILL.md`; protocol reference:
[docs/acp.md](./docs/acp.md).

## Conventions

- **Go 1.26.3+** (`go.mod` requires 1.26.3).
- **No `go generate` directives.** The one generated file,
  `internal/providers/catalog/data.json`, is produced by hand —
  `go run ./tools/cataloggen`, then commit the reviewed diff. The transform
  is deterministic, and `go run ./tools/cataloggen -verify` reports upstream
  drift without writing anything. Build constraints are limited to
  `internal/process/proc_unix.go` and `proc_other.go` (`//go:build unix` /
  `!unix`) and the desktop module's `desktop/services/proc_windows.go` /
  `proc_other.go` (`//go:build windows` / `!windows`, console-window
  suppression for spawned sidecars), where the platform split is
  unavoidable.
- **cobra + pflag** for CLI.
- **`internal/` for everything private.** `pkg/` is reserved for future
  exports.
- **Avoid globals** except build-time vars, persistent-flag parse targets,
  the embedded web FS, the atomic role registry, and OTel instruments
  initialised once at startup.
- **Errors are values, not panics.**
- **No third-party HTTP client.** Use `net/http` from the stdlib.
- **`gopkg.in/yaml.v3`** for config parsing.
- **`modernc.org/sqlite`** for SQLite (pure Go, no CGo, FTS5 included).
- **`yzma` + `purego`** for in-process GGUF embeddings
  (`internal/embedding/gguf.go`): prebuilt llama.cpp bindings over FFI, so
  semantic memory needs no Ollama or LM Studio and `CGO_ENABLED=0` holds.
- **Every other direct require in `go.mod` is load-bearing** — tview, tcell,
  tvxwidgets, tviewmd, uniseg (TUI); seven `go.opentelemetry.io/otel` modules
  (tracing and metrics); `goatherd-kernel` / `goatherd-runtime` plus four
  sandbox backends (`landlock`, `seatbelt`, `winacl`, `croft`);
  `containerd/v2` + `errdefs` (container lane); `figlet-go` (banner);
  `golang.org/x/tools` (`go_refactor`); `coder/acp-go-sdk` (ACP wire types);
  `testify` (one test file). A new direct dependency needs a reason the stdlib
  cannot cover.
- **No model SDK for the OpenAI-compatible path.** Direct HTTP to
  `chat/completions` preserves provider extension fields
  (`reasoning_content`, Copilot mode, thinking overrides). The native
  Anthropic path uses `github.com/anthropics/anthropic-sdk-go` for wire types,
  SSE decoding, and typed errors; retries, fallback, and classification stay
  in yaah.

## Style

- Run `gofmt -w .` before committing.
- `go vet` and `staticcheck` must be clean.
- Prefer `for ... range` and early returns.
- One file, one concern.
- Tests live next to the code (`foo.go` ↔ `foo_test.go`).
- Use subtests (`t.Run("name", ...)`) for table-driven cases.

## Engine-view architecture

The agent loop communicates with consumers (TUI, REPL, web, ACP) through a
single typed event interface. View delivery is broker-based; a few control
hooks (`ApproveFn`, `ContinueAfterMaxIter`, `OnUsage`, `OnSubUsage`) remain on
the loop.

### Adding a consumer

Implement `agent.View`:

```go
type View interface {
    HandleEvent(Event)
}
```

The loop creates an internal `pubsub.Broker[Event]` and a `BrokerView`
adapter. Events are typed structs implementing the sealed `Event` interface;
see `internal/agent/events/events.go`.

### Adding an event type

1. Add the struct in `internal/agent/events/events.go` with an
   `eventMarker()` method.
2. Add it to `allEvents()` in `internal/agent/events/exhaustive_test.go`.
   The exhaustive tests fail until every consumer handles the event (an
   explicit "intentionally ignored" case counts).
3. Publish it from the agent loop's internal broker.

### Consumers

| Consumer | View impl | File |
|---|---|---|
| TUI | `App.HandleEvent` (`App` is the `agent.View`) | `internal/tui/proxy.go` |
| REPL | `terminalView` | `cmd/yaah/view_terminal.go` |
| Web | `sseView` | `cmd/yaah/web_view.go` |
| Sub-agents | `agent.NoopView` | `internal/agent/runner/runner.go` |
| ACP serve | `acp.View` + `acp.ViewWithWrite` | `internal/acp/view.go` |

Control-plane messages (todos, questions, approvals, model lists) use
`control.Msg`, a separate channel from broker events.

## Skills

Project skills live in `.agents/skills/`; user skills live in
`~/.agents/skills/`. Load a skill when the task matches its description using
the `skill` tool (`action: "load"`). See the directory for the current list;
`yaah-dev-loop` and `bleat` are the core development skills.

## Issue tracking (bleat)

This project uses **bleat**, a git-native issue tracker: issues are one JSON
file each (`.issues/<id>.json`), no server, no database. The store is its
own repository — goatherdai/yaah-issues — materialized as a checkout at
`.issues/`, named by the committed pointer `.issues.json`; it is gitignored
in the code repo and invisible to code PRs. The `bleat` CLI is on PATH; load
the `bleat` skill for the full contract.

```bash
bleat init                      # materialize .issues/ from the pointer (fresh clone)
bleat ready --json                 # available work
bleat show <id> --json             # details (includes comments)
bleat update <id> --claim --json   # claim work
bleat close <id> --reason "..." --json   # complete work
bleat sync --push --json           # publish the issues repo (also --pull/--all, --remote, --dry-run)
```

Rules:

- Use `bleat` for all task tracking. Do not create markdown TODO lists or
  use TodoWrite/TaskCreate.
- Use `bleat remember` for durable knowledge; do not create MEMORY.md files.
- Commit-on-write: every issue mutation (create/update/claim/close/reopen/
  comment/note/dep/import) commits inside the ISSUES repo (`.issues/`,
  topic `bleat: <verb> …`; requires a git user.name/user.email) — the code
  repo is never written. The issue file is written before the commit, so a
  refused or missing-identity commit exits 1 with the mutation already
  applied — also in worlds where git writes are denied.
  `remember`/`forget` and `bleat github push` do not commit. Use
  `bleat sync --push|--pull|--all` to propagate the issues repo across
  clones and machines (non-fast-forward → fetch/rebase/retry).
- Conservative git policy by default: do not commit or push unless the
  user asks — including code commits/pushes and `bleat sync --push`/`--all`
  (issues publish independently of code, each under the same authority
  rule). bleat's automatic commit-per-mutation inside the issues repo is
  exempt from that ask-first rule.
- The former bd/beads tracker was migrated losslessly and removed
  (2026-12-06); do not run `bd` in this repo. History lives in git.

## PR review

PR review uses yaah's own review panel — the `review_panel` tool (in-session,
on a sealed proposal) or `workflows/code-review-panel.yaml` — budgeted to two
review rounds: an initial panel review, then at most one re-review after a
repair round. The Robin PR-review bot is disabled: do not wait for, request,
or re-run external bot reviews.

CI failures are critical path: diagnose and fix them immediately in the PR
where they occur — including fixing a flaky test itself when it fails there.
Never defer a failure, dismiss it as unrelated, or merge around it; merge
only when CI is green.

## Review fixes

When addressing panel or reviewer findings on a PR:

- Fix verified defects minimally: the smallest diff that resolves the
  finding, in existing style. Eager rewrites of working code in response
  to review nits manufacture the next review round.
- When the minimal fix would be a bandaid over a genuine larger issue,
  put in the minimal fix and file a follow-on issue for the larger work
  instead of expanding the PR.
- Reply to every inline finding — fix or factual rejection with
  evidence. Resolve threads for applied fixes; leave factual
  rejections open for the reviewer to confirm. Never merge without
  explicit authorization.

## What not to do

- Don't add a `web/` or `gateway/` package, or integrations for
  Telegram/Discord/Slack.
- Don't add a hosted service or a paid-only integration.
- Don't add Anthropic-specific features outside the provider/ACP/MCP-client surface.
- Don't change the license (`MIT OR Apache-2.0`).
- Don't bump the version in a PR; maintainers cut releases.
