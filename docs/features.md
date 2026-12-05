# Features

yaah's runtime capabilities: interfaces, persistence, MCP, the tool belt,
observability, approval, workspace isolation, and provider support. For the
sub-agent team, see [sub-agents.md](./sub-agents.md); for agent personas, see
[agents.md](./agents.md); for configuration, see
[configuration.md](./configuration.md).

## Terminal UI

`yaah tui` launches a full-screen tview interface with:

- Streaming responses, collapsible reasoning blocks (`ctrl+r` — the one-line
  header is painted at the default zoom level, the phase's text body at level 2
  and up), and collapsible tool cards (`ctrl+t`). Reasoning blocks are live: each
  thinking phase streams into one block in place while the model reasons, so
  `ctrl+r` and level 2+ work before any resume. The activity row keeps its
  60-rune preview at levels 0/1, while the transcript additionally shows the
  one-line reasoning header from the summary rung up.
- A transcript zoom ladder: `ctrl+g` zooms in, `ctrl+n` zooms out, and
  `:zoom in|out|0..3` sets a level directly. Level 0 paints prompts and the
  model's own text only, 1 (the default) adds one-line tool blocks, the
  reasoning block's one-line header, and turn markers, 2 adds the reasoning bodies (a
  phase's full text), and 3 expands tool arguments and
  (already truncated) results. Deeper tool output —
  reading a spilled result in full — is a future design, deliberately not a rung
  today. The active
  level
  is shown in the info pane's `yaah` section as a `Zoom: <level> <name>` row
  (`Zoom: 1 summary` at the default), the ladder's only indicator.
  The level survives a restart: every change is written back to `ui.zoom` in
  config.yaml, and the next session opens at it (a stored `4` from an older
  build opens at `3 full`). The manual toggles stay per-block overrides, except
  that full detail forces tool blocks expanded and the output level hides them
  outright.
- Sub-agent dispatch cards with role, duration, and status
- A command palette (`ctrl+p`) with `:help`, `:clear`, `:compact`, `:stop`,
  `:steer`, `:followup`, `:workflow`, `:model`, `:agent`, `:mode`, `:roles`,
  `:login [provider]`, `:logout [provider]`, `:mcp`, `:search`, `:zoom`,
  `:banner`, `:top`, `:bottom`, and `:quit`. `:workflow run
  <spec>` executes a workflow document (`:workflow run` with no spec opens the
  discovered-spec picker) and `:workflow list` lists what is discoverable. The
  `:` typeahead and `:help` show the same complete set (all derived from
  `command.DefaultEntries()`).
- A paned layout: conversation, info pane (session, context, MCP, config),
  todo sidebar, and background sub-agent jobs
- Mouse and keyboard navigation, input history, and multi-line input

See [tui-components.md](./tui-components.md) for the component system.

## REPL

Running `yaah` with no arguments starts a readline REPL:

| Command | Action |
|---|---|
| `/exit`, `/quit` | Exit |
| `/clear` | Clear the screen |
| `/compact` | Summarize old context |
| `/help`, `/?` | Show commands |
| `/roles`, `/reload-roles` | Reload role files |
| `/login`, `/logout` | Manage provider OAuth login |
| `/agents` | List agent personas |
| `/agent [name]` | Switch this session's persona (bare `/agent` reports the current persona) |
| `/mode [read-only\|full]` | Switch this session's mode axis (`plan`/`build` are accepted as the same words); bare `/mode` reports the current mode. Takes effect on the next run, and the choice is not persisted |
| `/model [provider/model]` | Switch this session's routing: a bare model name keeps the provider, `provider/model` re-points both axes; bare `/model` reports the current routing. Effective on the next run, and the pick persists across resume |

History persists at `~/.yaah/history` (or `$YAAH_HOME/history` when `YAAH_HOME` is set).

## Plan mode

A session has three axes — the **agent** (which persona runs), the
**mode** (whether it may mutate the workspace), and **approval** (the
posture dangerous calls meet). Read-only mode — the mode axis, not a persona — narrows the toolset to the **inspection set**,
the tools that look at a workspace instead of changing
it. The mode defaults from `agents.default.mode` (`full`) and is switchable
mid-session: ACP `session/set_mode` and the `mode` config option set it;
the persona is untouched. See [agents.md](./agents.md) for the axis model.

`read`, `grep`, `glob`, `ls`, `file_info`, `go_outline`, `calculate`, `diff`,
`question`, `git` (inspection actions only), `staticcheck`, `plan`.

`git` is admitted as a name and gated per call: its inspection actions
(`status`, `diff`, `diff_cached`, `log`, `show`, `branch` listing, `fetch`)
pass, while `add`, `commit`, `push`, `pull` and every mutating `branch` option
— `-d`, `-D`, `--delete`, `-m`, `-M`, `--move`, `-c`, `-C`, `--copy`, `-f`,
`--force`, `--force-with-lease`, `-u`, `--set-upstream-to`,
`--unset-upstream`, `-t`, `--track`, `--no-track`, `--edit-description`,
`--create-reflog`, `--no-create-reflog`, `--recurse-submodules` — are
**denied** in read-only mode rather than offered for approval, as is any option the
tool does not recognize. A positional argument (`paths`) is read as a ref
pattern, not a branch name to create, only when the call also carries a
listing selector: `--list`, `-a`/`--all`, `-r`/`--remotes`,
`--contains`/`--no-contains`, `--merged`/`--no-merged`, `--points-at`,
`--show-current`. Formatting flags (`-q`/`--quiet`, `-v`/`-vv`/`--verbose`,
`--color`/`--no-color`, `--column`/`--no-column`, `--abbrev`/`--no-abbrev`,
`--omit-empty`, `--ignore-case`, `--sort`, `--format`) are the exception: they
do not make a call a listing, because git accepts them when creating a branch
too, so `git branch -q <name>`, `git branch -v <name>` and
`git branch --sort=refname <name>` are denied while `git branch -q --list`,
`git branch -v --list` and `git branch --sort=refname --list` pass. The mode's
promise is that the capability is absent, not that the user may grant it, and
the denial is enforced at dispatch, independently of the approval middleware.
`staticcheck` reports diagnostics and writes nothing, though its `-vettool`
and `-toolexec` flags are denied — both make `go vet` execute a caller-named
binary — and a `packages` value that opens with `-` is refused outright,
because that field is forwarded where the analyzer expects options.

The `plan` **tool** is not the read-only **mode**. The tool drafts and updates `PLAN.md`
files under `.agents/plans/` (see [Plans and todos](#plans-and-todos)); the
mode is the session's mutability state, and its gate admits the tool so the
plan artifact it exists to produce can be written.

Full mode — the default — runs the whole toolset.

## Web UI

`yaah web` serves a browser interface with SSE streaming, tool cards,
reasoning display, approval/question modals, and a command palette with a persona picker (the `ctrl.agents` payload drives
the agent group). It is token-gated: startup
prints a URL containing the access token. See [web-ui.md](./web-ui.md) for
the wire protocol and current feature differences from the TUI.

## Memory

yaah stores durable facts in SQLite with FTS5 full-text search and optional
vector search:

```bash
yaah memory add "user prefers dark mode" --tags '["ui"]'
yaah memory search "dark mode"
yaah memory stats
```

The agent uses `memory_search`, `memory_add`, `memory_update`, and
`memory_delete`. When an embedding provider is configured, entries are
embedded via any `/v1/embeddings` endpoint and searched by cosine similarity;
FTS5 remains the exact-match fallback. See
[configuration.md](./configuration.md#embeddings-reference).

Context management and durable memory have different triggers. **Compaction**
is pressure-driven: when the conversation passes
`agents.default.compaction_threshold` (about 50% of `context_window` by
default) or you run `:compact`, history is summarized into one `system`
message. **Consolidation** is cadence-driven: every
`agents.default.consolidate_turns_interval` /
`agents.default.consolidate_iters_interval`, a restricted consolidator sub-agent
writes durable atoms while the agent works.

Memory is **tiered**: `global` atoms are durable across sessions, while
`session` atoms are working context distilled by the consolidator (see
[compaction and consolidation](./compaction-as-sleep.md)). A cadence-driven nudge
fires the consolidator, which writes `source:compaction` atoms; a conservative
hygiene sweep later reclaims only the ones that were never recalled — an atom
that has been accessed is never pruned. `yaah memory stats` renders the
aggregate store and a merged learning journey.

## Sessions and traces

Every message is written to SQLite in real time, so sessions survive crashes
and restarts:

```bash
yaah --resume <id> "pick up where we left off"

# or let yaah list recent sessions for this directory and pick one:
yaah --resume
```

The bare `--resume` form resolves through an interactive picker (REPL, TUI,
and one-shot runs): it lists the sessions recorded for the current
directory — newest first, with titles, ages, and message counts — and a
bare Enter starts a fresh session instead. The legacy space-separated
form `yaah --resume <id> "prompt"` keeps working on every surface.
Non-interactive surfaces (`web`, `serve`) reject the bare form with
guidance and need an explicit id instead; ACP ignores `--resume`
entirely — its sessions are named by the client's `session/new` and
`session/load` requests.

The TUI replays the restored conversation into its transcript on startup,
using the same row-exclusion rules as ACP's `session/load` replay: system
rows, tool-call carriers, agent-internal steer/supervisor/conflict/background
rows, and ID-less calls are skipped. On top of that shared filter, the TUI
keeps reasoning blocks and folds persisted tool results into tool blocks —
neither is part of ACP's client replay. The pane opens on the prior
conversation and the next prompt appends after it.

Session data lives in `~/.yaah/state.db` (or `$YAAH_HOME/state.db`).
Slow-render diagnostics from the TUI append to `~/.yaah/tui-render.log`
(or `$YAAH_HOME/tui-render.log`); they never reach the terminal, which
runs on the alternate screen. A line is recorded only for refreshes
slower than 50ms, so an empty file means no refresh was slow. The log is
best-effort: it is rotated aside when it exceeds 512KiB, and under a
render storm lines may be dropped (the drop count is on the TUI's
refresh spans).
Goatherd execution traces are always on and record the session context,
every turn boundary, assistant content plus reasoning content/signature,
tool calls, and tool output bodies in a content-addressed store. Free-text
facts are capped at 64KiB and mark truncation; an oversized tool result that
already spilled to disk carries its spill path:

```bash
yaah goatherd-trace list
yaah goatherd-trace show <session>
yaah goatherd-trace show --latest
yaah goatherd-trace profile <session>
yaah goatherd-trace rebuild <session>              # JSON transcript
yaah goatherd-trace conflicts [--session <id>] [--json]  # conflict + dispatch aggregate
```

`rebuild` is the crash-safe mirror: it reconstructs the provider-shaped
messages from trace facts alone, so a run interrupted before `state.db`
persisted its debounced write still has a recoverable transcript. Sub-agent
traces use their synthetic owner IDs; `rebuild sub-<role>-...` works the same
way and the owner mapping stays in `trace_owners`.

The two stores are not replicas: `state.db` is the active/resume/search model
while `trace.db` is append-only evidence and recovery — a session delete's
owner-scoped eviction (which tombstones the deleted owners' paths rather than
rewriting them) is the one exception. Their intentional
overlap, fidelity limits, and deletion semantics are documented in
[storage.md](./storage.md).

## MCP client

yaah consumes Model Context Protocol servers over stdio and HTTP:

```bash
yaah mcp list
yaah mcp add <name> -- <command> [args...]
yaah mcp add <name> --url http://localhost:3000
yaah mcp remove <name>
```

MCP tools are registered alongside built-in tools. `agents.default.mcp_approval`
controls whether they are auto-approved, prompted, or denied. See
[configuration.md](./configuration.md#mcp-servers).

## MCP and ACP servers

yaah can also be driven by another agent:

- `yaah mcp serve` exposes an MCP server with `prompt`, `traces`, `status`,
  `steer`, and `compact` tools over stdio; `--listen` switches to MCP
  Streamable HTTP (the legacy HTTP+SSE endpoints remain served).
- `yaah acp serve` exposes yaah as an Agent Client Protocol (ACP) v1
  agent over stdio (newline-delimited JSON-RPC), compatible with
  editor clients such as Zed and VS Code ACP extensions. See
  [acp.md](./acp.md) for the session lifecycle, resume support, and
  client setup, and [architecture.md](./architecture.md) for the event
  plumbing.

This is useful for benchmark harnesses, editor integrations, and
agent-to-agent coordination.

The reverse direction is also supported: yaah can **drive** an external ACP
agent (for example Mistral Vibe's `vibe-acp`) as the backend of a `delegate`
subagent or a workflow `delegate` node. Configure the agent under
`agents.subagent.acp_agents` and select it on a role with `backend: acp` /
`acp_agent: <name>`. The external agent runs in its own process, keeps its own
credentials and configuration, and delivers its final text as a normal report;
it cannot use yaah's worktree/settlement lanes or permission middleware. By
default every permission request the external agent asks for is denied and
recorded as a denial; in an interactive `ask` session the request is surfaced
to the user through the same approval prompt as a yaah tool ask, and a
user approval grants that one request. Set `auto_approve: true` on the agent
to answer with `allow_once` without asking — an explicit per-agent trust
decision. See
[workflows.md](./workflows.md#node-kinds) and
[configuration.md](./configuration.md#agent-reference).

## Skills

Skills are `SKILL.md` files with YAML frontmatter and a markdown body. yaah
loads project skills from `.agents/skills/` and user skills from
`~/.agents/skills/`. The `skill` tool injects a skill's instructions when the
task matches:

```bash
yaah skill list
yaah skill show <name>
yaah skill create <name> <desc> < body.md
yaah skill edit <name>
```

The format is cross-tool: a skill written for Claude Code, opencode, or
Kilo works unchanged.

## Plans and todos

The `plan` tool manages `PLAN.md` files under `.agents/plans/` with a
`draft → approved → in_progress → completed → cancelled` workflow. The
`todowrite` tool tracks in-flight work and feeds the TUI sidebar. The `plan`
tool is unrelated to the `plan` persona and unrelated to read-only mode — that is the
session mode described in [Plan mode](#plan-mode).

## Tool belt

Built-in tools include:

| Group | Tools |
|---|---|
| Files | `read`, `tail`, `write`, `append`, `edit`, `patch`, `delete`, `mkdir`, `rmdir`, `move`, `copy`, `move_tree`, `copy_tree`, `bulk_files`, `replace`, `json_query`, `file_info`, `checksum` |
| Search | `grep`, `glob`, `find`, `ls` |
| Shell | `bash`, `powershell` (platform-appropriate) |
| Version control | `git`, `diff`, `bisect` |
| Go | `go_outline`, `go_refactor`, `go_test`, `go_mod`, `staticcheck` |
| Web | `http`, `webfetch` |
| Utility | `calculate`, `question` |
| Memory | `memory_search`, `memory_add`, `memory_update`, `memory_delete`, `memory_promote`, `memory_search_sessions` |
| Orchestration | `delegate`, `list_subagents`, `subagent_jobs`, `wait_for`, `watch`, `role`, `proposal`, `supervisor`, `supervise` (with `supervisor.policy: agent`), `workflow_run`, `workflow_list` |
| Session | `plan`, `todowrite`, `skill`, `background_process`, `toolbelt` (the lazy toolbelt's mount loader) |
| Isolated sessions | `apply_out` (only when a container-backed workspace is active) |

Host-only tools (`role`, `background_process`, `go_refactor`) are omitted from
isolated sessions.

## OpenTelemetry

Enable OTLP tracing to see every LLM call, tool execution, and sub-agent
dispatch as spans:

```yaml
observability:
  otel:
    enabled: true
```

Token attribution is tracked per turn, and a bounded in-memory span buffer is
available through the MCP `traces` tool. The default exporter is OTLP/HTTP.
See [configuration.md](./configuration.md#observability-reference).

## Hook events

Set `hooks.dir` to emit structured JSONL events: `session.start`,
`session.end`, `turn.start`, `tool.start`, `tool.end`, `conflict.check`,
`conflict.detect`, `context.prune`, `wait.start`, `wait.end`, `watch.arm`,
`watch.fire`, and `watch.cancel`. Events carry timestamps, model and tool
data, durations, and prune counters; wait/watch events name the predicate
kind, and outcome events also name the state, never the target. Unset or
empty disables hooks.

## Approval gates

Dangerous tools (writes, deletes, shell execution, git pushes) follow the
configured approval policy:

```bash
yaah --approval ask "deploy"    # prompt per dangerous call (default)
yaah --approval allow "deploy"  # auto-approve
yaah --approval deny "deploy"   # block dangerous calls
```

Approval runs in the `approval` middleware before tool dispatch. Denied calls
are replaced with synthesized tool results so the model always sees a
response. Sub-agents install no approval middleware: every terminal gate
verdict is enforced at dispatch instead — a `deny` (user rule, MCP posture, or
global posture) is refused, and an `ask` is refused with a distinct reason
because no user is attached to the run. The parent's path rules still apply.

## Workspace containment

File tools can be confined to a directory:

```bash
yaah --workspace . "refactor this repo"
yaah --workspace . --allow-home "..."
yaah --workspace . --workspace-ask "..."
```

Out-of-bounds paths are rejected unless `--workspace-ask` grants them for the
session. Symlinks are resolved before the check, and approvals apply to
sub-agents too. `agents.default.workspace_deny_patterns` adds secret-file
denials on top.

Session path containment is one axis. Retained sub-agent dispatches can also
carry OS-level confinement, where the host can provide one (Landlock's syscall
filtering on Linux, winacl's write-restricted access checks on Windows, and
Seatbelt's SBPL profiles on macOS): a kernel-enforced jail with a
worktree-only writable root and read-only git for the confined body, plus —
where the platform has a network axis — governed egress (`deny_all` or a
broker-pinned allowlist; winacl has no network axis and refuses restrictive
postures). It is placement-gated
and host-dependent — `containment: off`/`advisory`, `mode: shared`, and any
host without a usable jail run the advisory or host path instead — with a
per-platform containment table in
[configuration.md](./configuration.md#containment-across-platforms); full semantics are
in [configuration.md](./configuration.md#sub-agent-dispatch-lane-and-confinement),
and the row-by-row statement of what isolation does and does not govern —
filesystem versus egress — is the
[isolation vs egress matrix](./configuration.md#the-isolation-vs-egress-matrix).
Isolation is a workspace property, not "no network".

## Isolated workspace

For stronger isolation, a session can run its tools inside a Linux container:

```yaml
workspace:
  backend: containerd
```

The repository's content — tracked files plus untracked files git does not
ignore — is copied into the container and a git baseline is captured.
Local-only state such as a scratch clone, an embedded database, or a built
binary stays on the host, and `.git` is always included so the agent has a
working repository. File tools and shell commands run inside the container;
the host tree stays untouched until `apply_out` is called (dry run first,
then an approval-gated apply). Sub-agents dispatched with `delegate` inherit
the same container. See
[configuration.md](./configuration.md#workspace-reference) for the image
contract and daemon requirements.

## Middleware

Every turn runs through a fixed middleware pipeline. The orchestrator
registers the built-in middleware and runs all of them; there is no
enable/disable list. Each one is either a safety net (compaction, the
evidence/loop/intent guards, approval), required plumbing (steering,
follow-ups, tracing), or inert until its own knob turns it on.
Sub-agent loops use a curated pipeline (`tool_concurrency`, `goatherd_trace`,
and `evidence_guard`, plus `steer` and `supervisor_guard` where applicable).
The full table, the fixed order, and the two opt-in knobs
(`prompt_caching`, the consolidate intervals) live in
[configuration.md](./configuration.md#middleware).

## Supervision lifecycle

Tracing is integral, so startup rebuilds the supervision state from the
durable trace: the scope tree, checkpoints, and sealed outputs come back,
and isolated worktree children are re-adopted. The recovery report has four
buckets:

| Bucket | Meaning |
|---|---|
| `adopted` | A worktree child was re-adopted; its work is live again |
| `orphaned` | A terminal scope's worktree is still on disk and may hold unmerged work |
| `missing` | An active child's worktree is gone |
| `unadopted` | A recorded path is not a registered worktree of its repository |

Nothing is deleted automatically. Use `yaah goatherd` to list worktree
leftovers and `yaah goatherd prune <path>` to delete one orphan after verifying
ownership. `yaah goatherd containers` lists non-running per-dispatch
containers; `yaah goatherd prune-container <id>` deletes one exact id after
re-checking its label and task state.
`yaah doctor` runs the same scan.

For bulk residue, `yaah janitor scan` classifies stranded worktrees, scratch,
proposal artifact directories, and containers read-only, and `yaah janitor run`
reclaims the safe set — scratch always, and settled or stranded worktrees plus
settled proposal artifacts only once
`agents.default.janitor.settled_worktree_age` has elapsed (interrupted
artifacts are force-only). See
[configuration.md](./configuration.md#janitor).

## Providers

yaah works with any OpenAI-compatible API and with the native Anthropic
Messages API. Providers can be mixed freely; the main agent, compact model,
fallback, and sub-agents can each use a different provider/model. The
`providers` map supports API-key and OAuth authentication, per-provider
`max_tokens`, timeouts, extra headers, and model lists. See
[configuration.md](./configuration.md#provider-reference).

## Workflows

Recurring orchestrations can be written down as `yaah.workflow/v1`
documents — YAML or JSON specs that name the dispatches, their prompts and
roles, the graph between them, the budgets, and the settlement verbs. The
spec is the artifact: `yaah workflow validate` checks it against five
validator families (WF001–WF037) before anything runs, `explain` diagrams
it and prices its worst case, `list` names the documents discoverable from
the search dirs (`--workflow-dir`, then `./workflows` up to the git root,
then `~/.yaah/workflows`), and `run` executes one deterministically with
every dispatch, proposal, and settlement recorded. In a session the same
surface is two tools: `workflow_list` discovers the specs and `workflow_run`
executes one from the default belt, so an orchestrator can list-then-run
without shelling out to the CLI (an approval gate on `workflow_run` is not
shipped yet). Runs are durable
(`--state`), resumable (`yaah workflow resume <run_id>`), and replayable
(`run --replay <run_id>`), with crash/resume idempotency proven by a seeded
property suite. The full guide — node kinds, templates, validation codes,
commands, and the security model for untrusted specs — is
[workflows.md](./workflows.md); checked-in examples live in
[examples/workflows/](../examples/workflows/) and the orchestration bench's
six `orch-*` tasks run from their own specs under
[bench/orchestration-tasks/](../bench/orchestration-tasks/).
