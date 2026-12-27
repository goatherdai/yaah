# ACP (Agent Client Protocol)

How `yaah acp serve` exposes yaah as an Agent Client Protocol v1 agent over
stdio: the session lifecycle, where resumed sessions live, and what is
deliberately out of scope (Tier 3).

> The former name `yaah acp-serve` still works and prints a deprecation
> notice; `yaah acp serve` is the canonical spelling.

- Spec: <https://agentclientprotocol.com> (this server speaks v1)
- Implementation: `internal/acp` (protocol + server), `cmd/yaah/acp_cmd.go`
  (composition), `internal/acp/view.go` (event → update translation)
- Client lane (yaah driving *other* ACP agents): `internal/acpclient`,
  configured via `agents.subagent.acp_agents` and a role's `backend: acp`.
  It is a separate, stdio-only client used by `delegate` and workflow nodes;
  this server implementation is unchanged. Permission requests from the
  external agent are denied by default; an interactive session in `ask`
  mode surfaces them to the user through the approval prompt instead
  (`auto_approve: true` per agent is the non-interactive opt-in). The
  client advertises the `plan` capability (plan updates are harvested
  into the result) and attaches a **Run facts** appendix to every
  delegate result: stop reason, child session id, the observed tool
  calls with statuses, permission requests and denials, the token/cost
  bill, and the last plan — with the full transcript (tool rows with
  content, streamed thinking) captured for audit, so a dispatch can be
  reviewed from yaah instead of the external agent's own logs
  (yaah-qmvi). `subagent_update` and `session_message` are deliberately
  unadopted: yaah flattens sub-agents into `tool_call` rows. See
  [workflows.md](./workflows.md#node-kinds).

## Overview

`yaah acp serve` runs yaah as an ACP **agent** (server side) speaking
newline-delimited JSON-RPC 2.0 on stdin/stdout. All diagnostics go to stderr
so stdout stays protocol-clean.

```
ACP client (Zed, ...)                    yaah acp serve
─────────────────────                    ───────────────
 ── initialize ─────────────────────────▶ version + agentCapabilities
 ── session/new {cwd} ──────────────────▶ agentSession built; ACP session id
 ── session/load {sessionId} ──────────▶ conversation restored from state.db
 ── session/resume {sessionId} ────────▶ conversation re-attached, no replay
 ── session/list {cwd?, cursor?} ──────▶ persisted sessions, paged
 ── session/prompt ─────────────────────▶ session/update stream, then stopReason
 ── session/close / session/delete ────▶ cancel + free / remove from store
 ◀──────── session/request_permission ── tool approvals
```

One process serves any number of independent conversations. Each
`session/new` or `session/load` builds its own `agentSession` with the
request's cwd; sessions never share a working directory and the server never
calls `os.Chdir`. The cwd is passed into construction, so tools, MCP servers,
sub-agents, and prompts all resolve against it.

## Protocol surface

| Method | Status | Notes |
|---|---|---|
| `initialize` | supported | advertises `agentCapabilities.loadSession: true`, `sessionCapabilities` for `resume`, `list`, `close`, `delete`, `options`, `additionalDirectories`, `systemPrompt`, `title` (when a title callback is wired), `workflowCapabilities.list` when a workflow-listing callback is wired (see [Workflows](#workflows-yaah-extension)), `mcpCapabilities.http` (HTTP client-declared MCP servers; SSE is not advertised), `_meta.yaah.extensions` listing the yaah extension methods (`session/compact`, `session/steer`, `session/followup`, `session/unqueue`, `session/mcp`), and a static catalog of agent-typed `authMethods` (see [Authentication and credentials](#authentication-and-credentials)) |
| `authenticate` | supported | validates the named auth method and answers `{}`; no credential check, no network call |
| `auth/status` | supported | read-only credential posture (`{state: "authenticated"|"unauthenticated", accounts: [{label, active}]}`): authenticated when the default provider resolves a usable credential; accounts list every usable provider, the default marked active. Never changes state, never errors `-32000`; advertised only when wired (`agentCapabilities.auth.status`) |
| `logout` | supported | removes all stored OAuth provider tokens; advertised only when wired (`agentCapabilities.auth.logout`) |
| `session/new` | supported | requires the client's absolute cwd; every call creates a distinct session; accepts `additionalDirectories` (extra absolute workspace roots) and `systemPrompt` (append mode); advertises `configOptions` (the agent, mode, approval and reasoning selectors, plus model when a catalog is wired) and `modes` (the spec's `SessionModeState`) |
| `session/load` | supported | resume + replay; re-advertises `configOptions` and `modes` like `session/new`; accepts `additionalDirectories` and `systemPrompt` like `session/new`; see below |
| `session/resume` | supported | re-attach to a persisted session without replaying history; accepts `additionalDirectories` and `systemPrompt` like `session/new` |
| `session/list` | supported | persisted sessions as `SessionInfo` pages (cwd filter, opaque cursor) |
| `session/close` | supported | cancels in-flight work, frees the session; the id stays loadable in a later process |
| `session/delete` | supported | removes the conversation from the store; unknown/deleted ids succeed silently |
| `session/set_title` | supported | stores a client-chosen title on the persisted conversation (`{sessionId, title}` → `{title}` — the normalized title actually stored); the session need not be live, an unknown id answers `-32002`; advertised only when wired (`sessionCapabilities.title`) |
| `session/prompt` | supported | streams updates, then answers with a `stopReason`; a W3C `traceparent` in `_meta` links the prompt's root OTel span to the client's trace (a link, not a parent) |
| `session/cancel` | supported | notification; cancels the in-flight turn |
| `session/set_mode` | supported | sets the mode axis: `plan` makes the session read-only, `build` full access; the persona is untouched (see [agents.md](./agents.md)); unknown ids are invalid params and the change is pushed as `current_mode_update` + `config_option_update` |
| `session/set_agent` | supported | switches the ADDRESSED session's persona: validates against the persona registry (a miss is invalid params) and answers the session's effective persona plus its read-only posture; effective at the next loop build |
| `session/set_config_option` | supported | the four session axes — `configId: "agent"` (persona), `"mode"` (read-only/full), `"approval"` (`allow`/`ask`/`deny`), `"reasoning"` (`""`/`low`/`medium`/`high`, the provider default when empty) — and the model picker (`configId: "model"`); validates the value, applies it to subsequent turns, emits `config_option_update` (plus `current_mode_update` when the mode axis moved), and echoes the recomputed `configOptions` set. A model pick persists with the session row, so a resume re-routes to it (parity W4); a persona switch supersedes the pick with the persona file's routing, after which a new pick can be made |
| `session/options` | supported | pre-session preview (`sessionCapabilities.options`): the `configOptions` and `modes` a session would start with for a cwd, without creating one; with `sessionId`, what restoring that persisted session would yield. `additionalDirectories` are not supported yet and are rejected |
| `session/update` | supported | variants below |
| `session/request_permission` | supported | tool approvals delegated to the client. Ordinary in-house calls offer all four option kinds (`allow_once`/`allow_always`/`reject_once`/`reject_always`); always-decisions are remembered for the session and an `allow_always` also persists project-scoped. Credential-shaped, id-less, external-agent, and human-only command-consent asks have the exceptions below — human-only asks are once-only, show full consent details (raw arguments, plus the stored command for restart), and never auto-allow from memory (see [Approvals and questions](#approvals-and-questions)) |
| `workflow/list` | supported (yaah extension) | discovered workflow documents for a client's picker; advertised only when wired, and read-only by design — running one goes through the `workflow_run` tool (see [Workflows](#workflows-yaah-extension)) |
| `session/compact` | supported (yaah extension) | starts context compaction (the ACP counterpart of `:compact`) asynchronously — the response reports the start, progress and summary arrive as `session/update`, and dispatch keeps serving while the pass runs; busy error while a turn or another compaction is running |
| `session/steer` | supported (yaah extension) | injects guidance into the running turn. Params are `{sessionId, text}` to enqueue (`{"queuedId":"q1"}` out), or `{sessionId, queuedId}` to move an existing entry into the steer queue (`{"queuedId":"q1","moved":true|false}` out). Exactly one of `text`/`queuedId` is required; an in-flight turn is required (busy error otherwise) |
| `session/followup` | supported (yaah extension) | queues a follow-up message for after the running turn, with the same `text`/`queuedId` params and results as `session/steer`; a `queuedId` move targets the follow-up queue. Requires an in-flight turn |
| `session/unqueue` | supported (yaah extension) | removes a still-queued entry (`{sessionId, queuedId}` → `{"removed":true,"kind":"steer"\|"followup","text":"…"}`), or answers `{"removed":false}` when it was already ingested or is unknown. Valid while idle; an unknown session answers `-32002` |
| `session/mcp` | supported (yaah extension) | the session's MCP server status — `{sessionId}` in, `{servers: [{name, transport, command?, url?, connected, toolCount, error?}]}` out; the same facts the TUI info pane shows, so a client can render an MCP status surface without a prompt round-trip. `servers` is never null; an unknown session id answers `-32002` |

`session/update` variants: `agent_message_chunk`, `agent_thought_chunk`,
`tool_call`, `tool_call_update`, `plan`, `usage_update`,
`available_commands_update`, `config_option_update`,
`current_mode_update` (emitted alongside `config_option_update` whenever
the mode axis moves), and `user_message_chunk` (history replay on
`session/load`, plus live queued-message ingestion echoes described below;
`session/resume` re-attaches without any history replay). `usage_update` streams the
context occupancy during the turn and once more at turn end with the
engine's cumulative token tally, finish reason, and response model in
its `_meta` (cumulative `cost` is omitted — no pricing source). A
separate `usage_update` carries the session-cumulative agent/sub-agent
split in `_meta` (`agent` = the orchestrator's own spend, `sub` = the
sub-agent share, each with `promptTokens`/`completionTokens`/
`cachedPromptTokens`/`totalTokens`, zero counts omitted); its
`used`/`size` restate the last known occupancy, because those fields
mean context occupancy, not spend.

### Queued messages

A `session/steer` or `session/followup` request with `text` is accepted into an
addressable FIFO and returns its id as `{"queuedId":"q1"}`. Ids share one
session-lifetime counter across both queues. While a turn is running, either
method also accepts `{sessionId, queuedId}` to move that still-queued entry into
the method's queue, preserving its id; the result is
`{"queuedId":"q1","moved":true}`, or `moved:false` when ingestion raced the move
and the entry is no longer queued (not an error). A full target queue is
neither: it answers busy (`steer queue full` / `follow-up queue full`) and
leaves the entry where it was, because a client reads `moved:false` as
delivered and drops the row. Both forms require an in-flight turn. Exactly one
of `text` and `queuedId` must be supplied.

When the loop takes an entry, it echoes that entry as one live
`user_message_chunk` in delivery order:

```json
{
  "sessionUpdate": "user_message_chunk",
  "content": {"type": "text", "text": "text as typed"},
  "_meta": {"yaah": {"queued": {"id": "q1", "kind": "steer"}}}
}
```

`kind` is `steer` or `followup`; steer text does not include the model-facing
`[STEER] ` prefix. Clients reconcile their queued row against `id`. Entries
queued by the harness itself — wake digests and background-job results — use the
internal delivery channel and are never echoed this way.

`session/unqueue` removes a still-queued entry and works while idle. Passing an
entry's id as `queuedId` to the other queue method moves it between steer and
follow-up. `session/cancel` leaves queued entries in place for the next turn.

Replay and compatibility notes:

- A delivered follow-up was persisted as an ordinary user row, so `session/load`
  replays it as a plain `user_message_chunk` without the `_meta` tag. A user
  steer is a known exception: it reaches the model and the store as a
  `[STEER] ` row, the same shape as the harness's own steering nudges, which
  replay has always skipped — a reloaded transcript shows the response to a
  steer but not the steer itself (yaah-c345; steers render live only until
  the store can tell operator steers from nudges).
- Earlier servers answered `session/steer` and `session/followup` with `{}` and
  never echoed queued input. `queuedId` and the live echo are additive, and an
  older server answers `session/unqueue` with method-not-found (it is absent
  from `_meta.yaah.extensions`), so a client can tell the two apart. A client
  that renders `user_message_chunk` as transcript rows must reconcile by
  `_meta.yaah.queued.id` rather than echo its own queued row as well.

`stopReason` values: `end_turn` (the model finished), `max_turn_requests`
(a request budget ended the turn — the soft `max_turns` cap stripped tools
before the model finished, or `max_iterations` was exhausted), `max_tokens`
(the provider cut the response at its output-token budget — finish reason
`length`; the client can offer a retry with a higher budget), `cancelled`,
and `refusal` (the turn failed with an error). Clients should treat
`max_turn_requests` as continuable: sending another `session/prompt`
resumes with a fresh budget.

Error codes beyond JSON-RPC's reserved set: ACP assigns `-32000`
(authentication required) and `-32002` (resource not found — yaah answers
it for every method that addresses a session id this server never issued,
including `session/load`/`session/resume` naming an id the store never
persisted). `-32003` is yaah's own server-defined code for the
single-flight rule: a prompt and a compaction may not overlap on one
session, so a second `session/prompt`, a `session/compact` while a turn
runs, a prompt while a compaction runs, or a `session/load`/
`session/resume` for a live id while its prompt runs is rejected busy
with `-32003`; retry after the in-flight operation ends.

`session_info_update` is sent when a session's title transitions from
empty (the first user message that derives one). It carries `title` and
`updatedAt` (RFC3339 UTC — the same values `session/list` reads back
from the store); not capability-gated in v1 — clients that ignore it
lose nothing.

## Wake notifications (yaah extension)

When an armed `watch` fires while the ACP session is idle, the agent sends a
**`yaah/wake`** notification:

```json
{"jsonrpc":"2.0","method":"yaah/wake","params":{
  "sessionId":"sess-...",
  "prompt":"[WATCH] armed watch fired: ...",
  "summary":"tests-pass (shell: exit 0): tests green"
}}
```

It is a notification, not a request: clients that do not know the method
ignore it. The same digest is also queued as a follow-up, so the next
`session/prompt` always delivers it to the model even if the client ignores
the extension. `prompt` is the full model-facing digest (multi-line, with
the harness trailer) — a client surface should render `summary`, the
compact fired-predicate line, instead. A client that wants
the model to act immediately can send a short `session/prompt` (for example
"continue") and the queued digest will be injected between turns. Echoing the
digest back as a prompt would duplicate it.

`yaah/wake` is the ACP counterpart of the TUI/REPL/web idle turn.

**Between-run events.** The session's event view and control stream live for
the whole session, not just during a prompt turn: the startup persona
announcement, background-job completions, watch fires, and idle operations
(manual compaction, role reload) reach the client when they happen, instead
of being buffered for a run that may never come. The writes share the
connection's serialized writer, so ordering with prompt responses is safe.
A manual compaction started while the session is idle reports through this
stream: with the `session.compaction` capability it opens and closes one
ID-addressed compaction card (the summary rides a
`compaction_summary_chunk`; a pass that compacted nothing closes the card
with the honest outcome note); without the capability it degrades to plain
message chunks.

## Workflows (yaah extension)

`initialize` advertises `agentCapabilities.workflowCapabilities.list` **only
when the server was wired with a workflow-listing callback** — the same
wired-means-advertised rule as `sessionCapabilities.resume`/`list`, so a client
never calls a method the server cannot execute. Without the callback the
capability object is omitted entirely and `workflow/list` answers
method-not-found.

`workflow/list` takes optional `{cwd}` and returns the runnable
`yaah.workflow/v1` documents for that workspace:

```json
{"jsonrpc":"2.0","id":7,"method":"workflow/list","params":{"cwd":"/home/me/project"}}
```

```json
{"jsonrpc":"2.0","id":7,"result":{"workflows":[
  {"name":"review-pr","path":"/home/me/project/workflows/review-pr.yaml"}
]}}
```

- `cwd` is canonicalized exactly like a session cwd (absolute, symlinks
  resolved); a relative or otherwise malformed path is `invalid params`, not
  an internal error. Omitting it searches only the global tier
  (`~/.yaah/workflows`), because the project tiers are rooted at the client's
  workspace — a picker should send the session cwd.
- `workflows` is never null: an empty page is `[]`.
- Discovery is `internal/workflow/discover`, the same search order the CLI and
  the model-facing tools use: caller-supplied `--workflow-dir` entries, then
  the workspace `workflows/` directories up to the nearest git root, then
  `~/.yaah/workflows`, deduplicated by base name (an earlier directory wins)
  and sorted by name. `name` is the run handle; `path` is absolute.

**Read-only by design.** ACP advertises no run method: executing a workflow
goes through the `workflow_run` tool on the default belt, so the session's
mode axis and the tool-call update stream apply as they do for any other tool
call. A separate approval gate on `workflow_run` is not shipped yet (see
[workflows.md](./workflows.md#in-session-surfaces)). `workflow/list` only
names what is available; it never opens or executes a document.

**The `/workflow` command pair.** `available_commands_update` carries the
built-in commands and discovered skills; workflow specs are named and
started through `/workflow` (list and run), the ACP counterpart of the
TUI's `:workflow` pair. Both drive the same shared launcher
(`cmd/yaah/workflow_launch.go`), so resolution against the session's
working directory, the read guard, and the process-wide single-flight
gate behave identically on every surface. `/workflow run` is refused in
a read-only (plan) session — the `workflow_run` tool is withheld from
the belt there, and the command must not be a bypass around that floor —
and while another run holds the slot. A started run reports through the
control stream: each transition as a `yaah/workflow_progress`
notification and the final report as one agent message chunk.

**Live progress: the `yaah/workflow_progress` notification.** While a
workflow runs inside the session, each node/run transition is emitted as
one id-less notification:

```json
{"jsonrpc":"2.0","method":"yaah/workflow_progress","params":{
  "sessionId":"s1","nodePath":"build","state":"running","attempt":2
}}
```

`state` is the small vocabulary a view renders directly (`started`
run-level, `queued`, `running`, `succeeded`, `failed`, `skipped`,
`cancelled`, `finished` run-level); `nodePath` is empty for run-level
facts; `attempt` rides `running` (1-based); `reason` carries a terminal
fact's cause and `runStatus` a finished run's disposition
(`succeeded`/`failed`/`aborted`/`cancelled`/`budget_exceeded`), both
omitted when empty. It is a standalone method, not a `session/update`
variant, because the v1 update union is closed — an unknown
`sessionUpdate` tag can fail a strict client's whole-notification parse;
clients that do not know the method ignore it harmlessly, exactly like
`yaah/wake`. A workflow run's report arrives once at completion as an
ordinary `agent_message_chunk` (the verdict line plus the markdown
report), so a client that ignores the notifications still sees the
outcome.

## Command palette

After `session/new`, `session/load`, and `session/resume`, the agent sends an
`available_commands_update` containing the session's command palette: the
reserved built-in commands first, then the skills discovered for the session
cwd (project `.agents/skills`, `~/.yaah/skills`, and `~/.agents/skills`).
Each command carries its name, a description, and where it takes one an
argument hint. A skill named like a built-in is skipped — the reserved
names cannot be shadowed. `stop` is deliberately not advertised: interactive
clients already expose `session/cancel` through the Stop button beside the
composer, although the server retains `/stop` and `:stop` as compatibility
aliases.

ACP sends a selected command back as ordinary prompt text (`/name args`).
The TUI-style `:name args` spelling is accepted as an alias for every built-in
and skill. Built-in commands are executed by the server, never reaching the
model:

| Command | Operation | Notes |
|---|---|---|
| `/compact` | `session/compact` | asynchronous start; the response is the prompt result (`stopReason: end_turn`) |
| `/stop` | `session/cancel` | hidden from `available_commands_update`; idempotent compatibility alias |
| `/steer <text>` | `session/steer` | refused busy while idle (TUI parity) |
| `/followup <text>` | `session/followup` while a turn runs; an ordinary prompt while idle | the argument becomes the prompt text |
| `/model [value]`, `/agent [value]`, `/mode [value]` | `session/set_config_option` | bare form re-emits `config_option_update` (the picker refresh) without switching |
| `/roles` | reload the role registry | reports in-band through the session's control stream |
| `/workflow list` | discover the session's runnable workflow documents | one readable chunk (`name  path` rows) before the response |
| `/workflow run <name>` | start a workflow run asynchronously | the response confirms the resolved path; progress arrives as `yaah/workflow_progress` and the report as an agent message chunk; refused in read-only (plan) sessions and while another run holds the process-wide slot |

A command's response keeps the `session/prompt` result schema
(`stopReason: end_turn`), and errors carry the underlying operation's own
code (`-32003` busy, `-32002` unknown session, `-32601` when the session
lacks the capability). The JSON-RPC methods remain the canonical client
API.

A selected **skill** command is translated into an explicit `skill` tool
load instruction before the model turn starts. Unknown slash or colon text
passes through unchanged.

The catalog is **built-ins and skills**; `/workflow` is advertised only
when the session carries the workflow launch seam (every `yaah acp serve`
session does). Discovered workflow specs are not themselves commands —
they are named and started through `/workflow`, which composes
`workflow/list`'s discovery with the TUI's `:workflow` execution path
(see [Workflows](#workflows-yaah-extension)).

## Authentication

`initialize` advertises the static agent-typed auth methods. When the client
advertises `clientCapabilities.auth.terminal`, it also advertises a terminal
method with args `["login"]`, so the client can launch `yaah login`
interactively and reconnect. Terminal methods are never accepted by
`authenticate`. When the server is wired with a logout callback, it advertises
`agentCapabilities.auth.logout` and `logout` removes all stored OAuth provider
tokens. When it is wired with a status callback (`yaah acp serve` always is),
it advertises `agentCapabilities.auth.status`: `auth/status` answers the
read-only credential posture — `authenticated` when the default provider
resolves a usable credential (real API key, keyless local endpoint, or stored
OAuth token), with one account per usable provider (label = provider name, the
default marked active). It never changes state and never answers `-32000`.

## Session lifecycle

### session/new

`session/new` requires an absolute, existing `cwd`, builds a new agent
session for it, and returns a unique session id. The **ACP session id is the
underlying persisted conversation id** (the memory-DB session id recorded in
`agentSession.AgentSessionID()`), so anything that can name a yaah session
can also re-attach to it in a fresh process.

Every call creates a separate conversation; two calls return two distinct
ids, and prompts on different sessions may run concurrently. A missing or
relative cwd is rejected with invalid params (`-32602`); a second prompt on
a session whose turn is still in flight is rejected busy (`-32003`),
as is a `session/load` for a live id while its prompt runs — both retry
after the turn ends. The session has four axes — agent, mode, approval,
reasoning (see [agents.md](./agents.md)): a fresh session resolves
`agents.default.agent` (default persona `build`), `agents.default.mode`
(default `full`), and `agents.default.approval` (default `ask`); the
reasoning axis starts at the provider default. All four are advertised
as `configOptions` (`id: "agent"`, `"mode"`, `"approval"`,
`"reasoning"`, plus the model picker when a catalog is wired); the mode
selector keeps the spec's `build`/`plan` wire values (display names
"Full"/"Read-only"). The spec's `modes` block (`SessionModeState`) is
emitted alongside them on `session/new`, `session/load`, `session/resume`,
and `session/options` — mode-aware clients (Zed's Plan/Build pill) key off
it, while the generic mode config option stays the picker for clients
that ignore it. `session/set_mode` sets the mode axis — read-only vs
full — and pushes `current_mode_update` + `config_option_update`. Read-only mode withholds the mutating tool set,
leaving the inspection set (see [features.md](./features.md#plan-mode) for
the full list); an in-flight turn keeps the mode it started with. A `git`
call that turns out to be mutating (`commit`, `push`, `branch -D`) is
denied rather than offered for approval — read-only mode promises the
capability is absent, not that the user may grant it. The persona is
persisted (`sessions.persona`), so `load`/`resume` restores it; the mode
axis re-derives from `agents.default.mode`.

### session/load and where the state lives

`yaah acp serve` is disposable: the client can kill and restart it at any
time, then call `session/load` to re-attach. Persisted state lives in the
existing SQLite session store — `~/.yaah/state.db` via `internal/memory` —
which every yaah process already writes through (`SessionPersister` records
each user/assistant/tool message). **No ACP-specific state file exists**:
the ACP session id *is* the persisted memory-DB session id, so a load needs
nothing beyond the id the client already holds.

Load flow (`internal/acp/server.go` `handleSessionLoad`):

1. The client sends `{sessionId, cwd, mcpServers, additionalDirectories?,
   systemPrompt?}`. The cwd is required,
   absolute, and must match the session's original cwd when the id is
   already live in this process.
2. The underlying session is built bound to that id — the same
   `restoreSession` path `yaah --resume <id>` uses (`cmd/yaah/resume.go`),
   which replays stored messages into the conversation and rebuilds the
   system prompt. An id the store never issued fails the build and the
   request is rejected with invalid params. Sessions yaah created through
   other frontends (REPL, TUI) are resumable too; they are yaah's own
   sessions in the same store.
3. Before responding, the agent **streams the conversation back** as
   `session/update` notifications — the same transcript the TUI resumes
   with (`DisplayHistory()`, not just the post-compaction tail): the
   archived pre-compaction rows the store kept replay first, then the
   live conversation. Each persisted user message replays as
   `user_message_chunk`, each persisted assistant text as
   `agent_message_chunk`, and each persisted tool call as a `tool_call`
   (with its provider `toolCallId`, kind, and raw input) paired with a
   `tool_call_update` carrying its persisted result content and status
   (plus diff content for `write`/`edit` calls). Compaction records
   replay in place: with the `session.compaction` capability each is a
   completed `compaction_update` card (a fresh session-scoped id, the
   summary as its content); without it the summary streams as an
   ordinary agent message chunk. A persisted wake digest replays as one
   bracketed agent line (`[<fired predicates>]`), matching the live
   wake rendering — it was injected by yaah, not typed by the user.
   Conversation internals are skipped: other system rows,
   the assistant tool-call-only rows whose text is the
   synthetic `[tool:…]` summary, and user-role rows that carry
   agent-internal guidance rather than user input (`[STEER] `
   steering/loop-detection nudges, `SUPERVISOR: ` checkpoint-recovery
   guidance, `CONFLICT: ` sub-agent conflict reports, `[BACKGROUND <role>]`
   background-job result deliveries).
4. The request then answers with the session result: `configOptions` (the
   agent/mode/approval selectors, model when a catalog is
   wired) and `_meta` when the session has a
   derived world posture.

Reloading the **already-established id** replays the live conversation
again and returns the same result shape (load always replays). Loading a
**different id** is allowed: sessions are independent and may coexist in
one process.

Clients that hold old ids must tolerate both outcomes: ids the store
never issued (e.g. after `~/.yaah/state.db` was deleted) are rejected
with an invalid params error naming the id, while a state store that
failed to open surfaces as its own invalid params error (the message
describes the store problem; it does not name the id).

### session/resume

`session/resume` (`sessionCapabilities.resume`) re-attaches to a persisted
conversation **without replaying history**: no `session/update`
notifications precede the response, which carries the same `configOptions`
set as session/new. It shares `session/load`'s attachment
machinery — same required absolute cwd, same live-id checks (idempotent
mode result when already attached, busy error while a prompt runs), same
store-backed rebuild for ids that are
not live in this process, so foreign ids are rejected with invalid
params. A client that wants to render history uses `session/load`; one
that only continues a conversation uses `session/resume`.

### session/list

`session/list` (`sessionCapabilities.list`) pages through the persisted
sessions so a client can offer a picker without loading anything:

- Params: `{cwd?, cursor?}`. The optional `cwd` filters sessions by
  exactly that working directory (must be absolute; a directory the
  agent has never seen is not an error — it simply matches nothing).
- Result: `{sessions: [SessionInfo…], nextCursor?}`. Each entry carries
  `sessionId`, `cwd`, a human-readable `title` (yaah derives it from the
  session's first user message; absent for sessions that have none), and
  an ISO-8601 `updatedAt` (the last persisted activity; the creation
  time for sessions with no messages).
- Pagination is agent-controlled (50 rows per page) with an opaque
  cursor: a missing `nextCursor` marks the end. An unparsable cursor is
  rejected with invalid params rather than silently restarting the list.
- Each entry also carries `_meta: {"messageCount": N}` — the number of
  persisted messages — so a client can show session size without loading
  anything. `_meta` is omitted for a session with no messages rather than
  reporting a zero.

`yaah sessions list` and `yaah sessions delete <id>` run the same
queries against the same store (`internal/memory.ListSessionsPage`,
`DeleteSession`), so CLI and ACP clients see one session universe. Both
sides reach it through the engine-level session registry
(`internal/sessions`), which owns cwd canonicalization (`internal/cwdpath`),
cursor chasing, and the invalid-cwd / invalid-cursor / not-found mapping; ACP
session/list and session/delete are thin adapters over `Registry.Page` and
`Registry.Delete`, and the web picker and `yaah --resume` picker call the same
methods. `internal/acp` therefore does not depend on `internal/sessions` or
`internal/memory`: the registry is injected as callbacks.

### session/close and session/delete

`session/close` (`sessionCapabilities.close`) frees a session: the
in-flight turn is cancelled exactly as if `session/cancel` had been sent
(the prompt resolves with `stopReason: "cancelled"`), the prompt
goroutine is joined, and the underlying agent session is closed. The id
is no longer usable in this process, but nothing is erased — a later
`session/load` in a fresh process re-attaches. Only live sessions are
closable; unknown or already-freed ids get invalid params.

`session/delete` (`sessionCapabilities.delete`) removes the conversation
from the store (messages included), so `session/list` stops reporting
it. A still-live session is torn down first (same contract as close).
Deleting an already-deleted or never-created id succeeds silently — the
store no longer holding the id is exactly the requested end state; real
store failures surface as internal errors.

`session/set_title` (`sessionCapabilities.title`) stores a client-chosen
title on the persisted conversation: `{sessionId, title}` → `{title}`.
The session need not be live — the title lands on the store row, so it
survives close and shows in `session/list`. The stored title is
normalized the way derived titles are (whitespace collapsed, capped with
an ellipsis) and the response echoes what was actually stored; an empty
title clears the label. An id the store never issued answers `-32002`.
Advertised only when a title callback is wired (`yaah acp serve` wires one
through the session store).

### systemPrompt and additionalDirectories

`session/new`, `session/load`, and `session/resume` accept two optional
params beyond `cwd` and `mcpServers`:

- **`systemPrompt`** (`sessionCapabilities.systemPrompt`) — client-level
  instructions folded into the session's system prompt. yaah implements
  the spec's **append** mode only: `{mode: "append", content: [...text
  blocks...]}` rides behind the session's own directive as a labeled
  "Client-provided instructions" section, effective at the next loop
  build (a live `session/resume` re-applies it immediately). Any other
  mode, a non-text content block, or empty content is rejected with
  invalid params — the capability is honest about what is implemented.
- **`additionalDirectories`**
  (`sessionCapabilities.additionalDirectories`) — extra absolute workspace
  roots the session may touch. Each entry must be absolute (relative or
  empty entries are invalid params) and is canonicalized like a cwd; the
  accepted roots are reachable by the session's file tools, though yaah's
  workspace containment is policy-wide rather than cwd-list-driven. A
  server started with a `--workspace` root does not advertise the
  capability and rejects the parameter with invalid params: the
  containment would deny the declared roots, so accepting them would
  promise access the policy refuses.

## Authentication and credentials

`initialize` advertises a **static** catalog of agent-typed `authMethods`
(`internal/acp/auth.go`). The list is compiled in and is never derived from
config, the environment, or the provider list, so a client on a cold
machine — empty environment, fresh HOME, no API keys — still sees it.

Each method carries only `id`, `name`, and a `description`; none carries a
`type`. The schema's `terminal` variant applies only when the client
enabled `clientCapabilities.auth.terminal`. The static catalog below is
agent-typed (a missing `type` means exactly that); when the client advertises
terminal auth, yaah adds a `terminal-login` method (`type: "terminal"`,
args `["login"]`) so the client can launch `yaah login` interactively. The
`authenticate` method only accepts the agent-typed ids.

| `methodId` | What it names |
|---|---|
| `openai-api-key` | An OpenAI-compatible key referenced from `~/.yaah/config.yaml` as `api_key: ${OPENAI_API_KEY}`; the default scaffold wires `${DEEPSEEK_API_KEY}` the same way |
| `anthropic-api-key` | A native Anthropic key referenced as `api_key: ${ANTHROPIC_API_KEY}` |
| `providers-config` | Whatever is already in `~/.yaah/config.yaml` under `providers.<name>.api_key`, or an OAuth token stored by one of yaah's three login entry points: the `yaah login [provider]` CLI command, the REPL `/login` slash command, or the web UI's login action (`POST /api/action` with `{"action":"login"}`) |

### Credential resolution and precedence (yaah-side, not ACP-side)

For a given provider entry in `~/.yaah/config.yaml` (or
`$YAAH_HOME/config.yaml`):

1. `auth: oauth` wins: the stored OAuth token is used as the bearer
   credential and `api_key` is ignored. The token comes from any of yaah's
   three login entry points — the `yaah login [provider]` CLI command
   (`cmd/yaah/login.go`), the REPL `/login` slash command
   (`internal/repl/slash.go`), or the web UI's login action
   (`POST /api/action` with `{"action":"login"}`, `cmd/yaah/web.go`).
   All three run the same OAuth 2.0 device flow and write the same
   per-provider token file (`oauth-<provider>.json` under the config
   directory); `yaah logout [provider]` / `/logout` removes it. There is
   no fallback from a missing OAuth token to `api_key`: an `auth: oauth`
   provider with no stored token resolves to a stub whose calls fail with
   a "run `yaah login`" error (`makeOAuthProvider`,
   `cmd/yaah/provider_resolve.go`).
2. Otherwise `api_key` is used after `${VAR}` substitution. Only the
   placeholders the config file itself references are expanded —
   `${OPENAI_API_KEY}`, `${ANTHROPIC_API_KEY}`, `${DEEPSEEK_API_KEY}`, and
   so on — because `config.Resolve` substitutes `${VAR}` in `api_key`,
   `base_url`, and the OAuth fields. There is no implicit fallback to a
   bare `OPENAI_API_KEY` environment variable.
3. Native Anthropic providers add one negative rule: yaah disables the
   Anthropic SDK's environment credential chain
   (`option.WithoutEnvironmentDefaults()`), so a stray `ANTHROPIC_AUTH_TOKEN`
   is never sent alongside yaah's own key to whatever endpoint is
   configured.

### What `authenticate` does and does not validate

It validates the method **id** against the advertised catalog and nothing
else. It does not check that a credential is present, does not store one,
and makes no network call: a client may declare its method before
provisioning a key. A declared id answers with an empty result object
(`{}`, the schema's `AuthenticateResponse` has only an optional `_meta`);
an unknown id is rejected with invalid params (`-32602`).

### What ACP does not surface

ACP has no channel for yaah's security posture, and no client can change
it. The approval bridge (`session/request_permission` plus yaah's own
`approval` / `mcp_approval` policy), the tool-kind classification that
decides which calls need approval, and the sandbox/egress layers are
configured yaah-side (`~/.yaah/config.yaml`, CLI flags). A client can
approve or reject an individual call through
`session/request_permission`; it cannot loosen or tighten the policy that
produced the request.

## Approvals and questions

- **Tool approvals** bridge to the client via `session/request_permission`
  (`internal/acp/approval.go`). When the model supplies a provider call id,
  the pending call is announced as a `tool_call` first and the permission
  request carries the same `toolCallId`; after approval the execution
  updates that row instead of creating a second one. Models that omit the
  call id prompt under a synthetic id and produce no `tool_call` row. A
  timeout or a rejection denies the call and, when a row was announced,
  closes it as `failed`. An `allow_always` answer persists the decision
  project-scoped (the canonical workspace root), so a later session in
  the same workspace does not re-ask. The persistent behavior has explicit
  exceptions. A call with no
  tool-call id is never persisted — there is nothing to key the row to —
  so `allow_always` on one behaves as `allow_once`. And a
  credential-shaped target (dotenv family file, `.envrc`, OpenSSH private
  key — see
  [configuration.md](./configuration.md#permission-rulesets)) is never
  persisted and never remembered, so `allow_always` on one behaves as
  `allow_once`, the server logs the downgrade, and the next sensitive
  call asks again. External-agent asks are likewise per-request: their session
  memory is neither read nor written. A human-only command-consent ask skips a
  remembered allow, offers only allow-once/reject-once, and never remembers or
  persists an always answer; a remembered denial still wins. Its permission
  title carries the full raw arguments rather than the ordinary abbreviation.
  Every `background_process restart` ask is human-only, even when the stored
  command is clean; a clean command does not itself add an ask under
  `approval: allow`. A restart title uses a display-only payload that adds the
  immutable `stored_command` to the original action/id. When the stored command
  is uncertain, the exact-call grant required at dispatch still covers the
  original raw restart arguments, not that display payload. See
  [command-gate.md](./command-gate.md).
- **Question-tool prompts** route through `elicitation/create` (form
  mode) when the client advertised the `elicitation.form` capability
  (`internal/acp/elicitation.go`): each question becomes a form whose
  `answer` property is a string (string-array for `multiple`) enum of the
  option labels, and the chosen label(s) reach the agent. A decline,
  cancel, or timeout records an empty answer — the auto-answer default
  never overrides a user who was actually offered the question. Without
  the capability the legacy path stands: status prose, auto-answered
  with the first option when `AutoAnswerQuestions` (default on). Fallbacks
  are marked in the tool result so the model can tell a default from a user
  decision (yaah-i8a8). The marks are the shared `internal/control`
  constants: an auto-answer carries `UnansweredNote` ("— no user answer;
  defaulted to first option"), an option-less entry `NoOptionsNote`
  ("— no user answer; no options offered"), and an entry left unanswered
  because auto-answer is disabled `NoAnswerNote` ("— no user answer").
- **The max-iteration continue ask** routes through `elicitation/create`
  too, when the client advertised `elicitation.form`
  (`internal/acp/elicitation.go`): reaching the iteration limit asks
  "The agent reached the iteration limit (N). Continue?" with
  `Continue`/`Stop` options, and only an explicit `Continue` continues —
  a decline, cancel, timeout, or unparseable answer stops the turn
  (continuing spends another round of budget nobody confirmed). Without
  the capability the documented fallback stands: a notice chunk
  ("Max iterations (N) reached — continuing.") and auto-continue when
  `AutoContinue` is on (default), which is also the behavior of a
  headless client that never advertises elicitation.

### Diff content and locations

File-modifying tool calls (`write`, `edit`) carry ACP `diff` content
blocks plus jump-to-file `locations` on both the pending `tool_call` and
the completing `tool_call_update` (`internal/acp/toolcontent.go`): a
`write` yields an `oldText`-less diff for its new file, and an `edit`
yields one diff per replacement (`edits[]` entries included). Rendering
clients (Zed) show a real file diff instead of raw JSON arguments.
`patch` and `replace` keep their plain result text — replace is
multi-file and patch is hunk-based, so neither maps to an honest whole-file
diff.

## Client setup (Zed)

`~/.config/zed/settings.json` — Zed wraps custom agents in a top-level
`agent_servers` entry (per
[zed.dev/docs/ai/external-agents](https://zed.dev/docs/ai/external-agents#custom-agents)):

```json
{
  "agent_servers": {
    "yaah": {
      "type": "custom",
      "command": "/path/to/yaah",
      "args": ["acp", "serve"],
      "env": {}
    }
  }
}
```

Or the generic stdio client loop (any language; one JSON object per line):

```jsonc
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientInfo":{"name":"my-client","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"/repo","mcpServers":[]}}
{"jsonrpc":"2.0","id":3,"method":"session/prompt","params":{"sessionId":"<id>","prompt":[{"type":"text","text":"hi"}]}}
{"jsonrpc":"2.0","id":4,"method":"session/resume","params":{"sessionId":"<id>","cwd":"/repo","mcpServers":[]}}
// or, to render the history:
{"jsonrpc":"2.0","id":5,"method":"session/load","params":{"sessionId":"<id>","cwd":"/repo","mcpServers":[]}}
// pick a previous conversation:
{"jsonrpc":"2.0","id":6,"method":"session/list","params":{}}
// and later, to close the editor's session window:
{"jsonrpc":"2.0","id":7,"method":"session/close","params":{"sessionId":"<id>"}}
```

## Tier 3: partial and deliberately unsupported surfaces

- **HTTP MCP transport** — advertised (`mcpCapabilities.http`).
  Client-declared MCP servers may be **stdio** (command, args, env) or
  **http** (url, headers); both are started and merged with the
  config-declared set for that session, and their tools join the session's
  tool registry. SSE-as-client is not advertised.
- **Context/content blocks** — text, embedded resources, and resource links
  are accepted on prompts. **Image and audio blocks are accepted and
  advertised** (`promptCapabilities.image` / `promptCapabilities.audio`):
  they lower onto the providers' multimodal content parts — the
  OpenAI-compatible `image_url` (data URI or remote URL) and `input_audio`
  (wav/mp3) shapes, and Anthropic base64/URL image blocks. The Anthropic
  Messages API has no audio input, so an audio prompt on that path fails
  with a clear error rather than dropping the media. A media block missing
  its base64 payload (or an audio block without a MIME type) is refused
  with invalid params; the transcript text records a `[image: …]` /
  `[audio: …]` placeholder while the model receives the real payload.
  Unrecognized block types are preserved as inline
  `[unsupported content block: …]` text for forward compatibility. Outbound
  tool-call content is text plus `diff` blocks for `write`/`edit` tool calls.
- **`notice` (unstable)** — when the client advertises
  `clientCapabilities.session.notices`, fire-and-forget prose (the
  max-iterations continue marker, the compaction busy marker when the
  compaction capability is absent) rides the `notice` session update
  instead of an agent message chunk. Without the capability the
  documented chunk fallback stands. Transcript-history markers (persona
  and mode lines) stay in-band: notices are live events, not history.
- **`plan_update` / `plan_removed` (unstable)** — when the client
  advertises `clientCapabilities.plan`, the todo list streams as the
  ID-addressed pair (a stable `todo` planId; a cleared list sends
  `plan_removed`). Without the capability the v1 `plan` full-replace
  update stands, which is silent when the list clears.
- **`fs/` and `terminal/` client capabilities** — when the client advertises
  `clientCapabilities.fs.readTextFile` / `writeTextFile`, text reads and
  writes go through the client, so open unsaved editor buffers are visible.
  When it advertises `clientCapabilities.terminal`, the user-facing `bash`
  and `powershell` tools run in a client terminal; the tool call gets a
  `terminal` content block with the terminal id, and every terminal is
  released when the command ends or the turn is cancelled. Internal commands
  (`rg`, `git`, `go test`, and similar plumbing) stay local, as do sessions on
  an isolated/container workspace where the client cannot see the files.
  Without those capabilities, yaah's local tools act in the session cwd
  unchanged. Client writes are text-only: yaah creates parent directories and
  restores an existing mode when possible, but the editor owns atomicity and
  the buffer itself. Binary writes fall back to the local workspace.
- **`additionalDirectories`** — advertised
  (`sessionCapabilities.additionalDirectories`) and accepted on
  `session/new`, `session/load`, and `session/resume`: each entry must be
  an absolute path (relative or empty entries are invalid params) and is
  canonicalized like a cwd. yaah's file tools are not cwd-confined —
  workspace containment is policy-wide — so the extra roots are accepted
  and reachable, but unlike the cwd they do not steer session placement.
  A server started with a `--workspace` root leaves the capability
  unadvertised and rejects the parameter: containment would deny the
  declared roots. `session/options` does not take them (its preview still
  assumes the
  cwd alone).
- **Compaction replay** — with the client advertising
  `clientCapabilities.session.compaction`, live compaction is sent as
  ID-addressed `compaction_update` /
  `compaction_summary_chunk` updates on `session/update`; the summary chunk
  carries the pass's real compaction summary (with any caveat note the pass
  attached riding after it), a pass that changed nothing carries the shared
  honest done-line ("context unchanged", or the pass's note), and a pass
  that summarized messages but produced neither summary nor note carries
  "no summary produced" — never a stats line —
  while the completed update's `_meta` carries the structured tally. Without
  that capability, compaction degrades to plain text message chunks: one
  honest `[Compacting…]` line on start, then a bracketed completion line
  followed by the compacted summary as ordinary output. Loaded sessions
  replay their persisted compaction records the same way — a completed
  card per record with the compaction capability, an ordinary agent
  message chunk without it (see [session/load](#sessionload-resume-and-the-acp-session-id)).

## ACP v2 tracking

This server targets ACP **v1**. The draft v2 spec removes or reshapes several
surfaces used here: `fs/*`, `terminal/*`, `session/set_mode`,
`session/load`, and `tool_call` (along with the v1 diff content blocks,
locations, elicitation, and usage-cost fields). Keep the v1 implementation
authoritative for current Zed/VS Code clients; a v2 adapter would need new
surfaces rather than carrying these methods forward unchanged.
