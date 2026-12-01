# Web UI

How `yaah web` delivers a browser-based chat interface with SSE streaming,
collapsible tool results, and interactive approval/question modals.

## Overview

`yaah web` starts an HTTP server that serves a single-page application at
`http://127.0.0.1:8080` (by default). The agent session persists across
prompts for the lifetime of the server, and all events stream to the
browser via Server-Sent Events (SSE).

Every request is token-gated. When `--token` is empty, a random token is
generated and the startup banner prints the full URL (`/?t=<token>`). The
token can also be sent as `X-Yaah-Token` or the `yaah_token` cookie; the
query form is used because `EventSource` cannot set headers.

```
Browser (SPA)                          Go server (web.go)
─────────────                         ──────────────────
Alpine.js + Pico CSS                  net/http + embed.FS
     │                                       │
     ├── GET /?t=<token> ───────────────────┤ serve index.html (auth)
     ├── GET /api/stream?t=<token> ─────────┤ SSE event stream
     │   (EventSource)                       │   (sseView.HandleEvent)
     ├── POST /api/action ───────────────────┤ prompt / abort / answer / compact / model / login / logout / steer
     │   (fetch JSON)                        │   (webServer.handleAction)
     └── GET /api/sessions ─────────────────┤ session registry (read-only)
```

`GET /api/sessions` serves the engine-level session registry
(`internal/sessions`) — the same rows ACP `session/list` and the CLI read — as
`{"sessions": [...], "nextCursor": ""}` (keyset pagination). The endpoint is a
thin adapter over `Registry.Page`, so cwd canonicalization (`internal/cwdpath`),
the keyset cursor, and the invalid-cursor mapping are identical to every other
surface. Optional query parameters: `cwd` (exact-match filter,
canonicalized like `session/list`), `limit` (1..200, default 50), and
`cursor` for the next page. It is read-only; restoring a session is a
process-level operation (`yaah --resume`), not a web one.

## Architecture

Files involved:

| File | Purpose |
|---|---|
| `cmd/yaah/web.go` | HTTP server, SSE stream handler, action endpoint, prompt runner, approval flow |
| `cmd/yaah/web_view.go` | SSE view adapter (`sseView`), wire event types (`sseWireEvent`), `forwardCtrl` goroutine, answer map, tool summary engine |
| `cmd/yaah/web/index.html` | Single-page app: Alpine.js reactive data, Pico CSS styling, Marked.js markdown rendering, DOMPurify sanitization |
| `cmd/yaah/web/marked.min.js` | Marked.js (markdown-to-HTML) |
| `cmd/yaah/web/purify.min.js` | DOMPurify (HTML sanitization) |
| `cmd/yaah/web/alpine.min.js` | Alpine.js (reactive data binding) |
| `cmd/yaah/web/pico.min.css` | Pico CSS (semantic light/dark styling) |

All web UI assets are embedded in the yaah binary via `//go:embed web`.

### Server (`web.go`)

`webServer` is the HTTP layer:

- **`handleStream`**: Accepts one SSE client at a time. Creates an `sseView`,
  wires it to the session's event broker, and starts `forwardCtrl` for
  control-plane messages (questions, approvals, todos). Blocks until the
  client disconnects or an SSE write stalls (the write deadline trips on a
  client that stopped reading), releasing the stream so an EventSource
  reconnect gets a fresh lane.

- **`handleAction`**: Accepts JSON POST commands from the browser:
  - `prompt` — start a new agent turn (HTTP 409 if one is already running)
  - `abort` — cancel the running agent
  - `answer` — respond to a question/approval modal
  - `compact` — trigger context compaction
  - `model` — switch provider/model
  - `login` / `logout` — start or clear an OAuth login
  - `steer` — inject guidance while the agent is running

There is deliberately no `/api/commands` endpoint: the browser's slash-command
list lives in `web/index.html` and every command is either executed client-side
or posted to `/api/action`.

- **`runPrompt`**: Runs the agent in a background goroutine. Sets up
  a cancellable context and calls `Session.RunPrompt`.

### SSE View (`web_view.go`)

`sseView` adapts the browser's EventSource connection to the agent's `View`
interface. It receives typed events from the agent loop and serializes them
as JSON lines (`data: {...}\n\n`).

#### Wire event types

All events use a single `sseWireEvent` struct with a `type` discriminator:

| Event type | Direction | Purpose |
|---|---|---|
| `token` | Agent → Browser | Streaming token delta |
| `thinking` | Agent → Browser | Reasoning/thinking text |
| `flush` | Agent → Browser | Streaming segment complete; commit to message list |
| `tool.start` | Agent → Browser | Tool execution begins (name, args, tool_key, tool_id, summary) |
| `tool.end` | Agent → Browser | Tool execution completes (name, result, ms, error, summary, tool_key, tool_id) |
| `subagent.start` | Agent → Browser | Sub-agent dispatch begins |
| `subagent.end` | Agent → Browser | Sub-agent dispatch completes |
| `done` | Agent → Browser | Agent loop finishes (response, error, context stats) |
| `ctrl.status` | Agent → Browser | Ephemeral status message (compaction progress, watch fires, etc.) |
| `ctrl.compaction` | Agent → Browser | A compaction block rendered as a system row |
| `ctrl.continue` | Agent → Browser | Continue-after-max-iterations prompt |
| `ctrl.error` | Agent → Browser | Error messages |
| `ctrl.question` | Agent → Browser → Agent | Interactive question modal |
| `ctrl.approval` | Agent → Browser → Agent | Tool approval modal |
| `ctrl.question_expired` | Agent → Browser | Question asker stopped waiting (timeout/cancel/teardown); dismiss the dialog (yaah-i8a8) |
| `ctrl.approval_expired` | Agent → Browser | Approval asker stopped waiting; dismiss the dialog (yaah-i8a8) |
| `ctrl.continue_expired` | Agent → Browser | Continue asker stopped waiting (timeout/cancel/teardown); dismiss the dialog (yaah-3p8y) |
| `ctrl.todos` | Agent → Browser | Todo list update |
| `ctrl.context` | Agent → Browser | Context window fill percentage |
| `ctrl.models` | Agent → Browser | Available model list |
| `ctrl.header` | Agent → Browser | Header metadata: provider, model, and MCP server list |

#### Tool summaries

- **`toolStartSummary(name, args)`** — a local pre-execution preview based
  only on the tool name and arguments, e.g. `bash — go test ./...`.
- **Post-execution summaries** — the shared `internal/toolfmt.Summary`
  engine, which the TUI and web UI both use. Formats are defined once in
  `internal/toolfmt`; add new tool summaries there rather than in the web
  layer.

### Control-plane messages (`forwardCtrl`)

The `forwardCtrl` goroutine bridges the session's control channel to the SSE
stream. It handles:

- **Questions** (`CtrlQuestion`): Generates a unique answer ID, registers a
  channel in the `answerMap`, and sends the question to the browser. The
  browser's answer is routed back through `POST /api/action` → `answerMap.deliver`.
  When the asker stops waiting — its `Done` channel closes (decision timeout,
  cancelled run) or the stream is torn down — the ID is released and a
  `ctrl.question_expired` frame tells the browser to dismiss the dialog
  (yaah-i8a8).
- **Approvals** (`CtrlApproval`): Same pattern as questions, but the answer
  is `"true"` or `"false"` and the expiry frame is `ctrl.approval_expired`.
- **Continue** (`CtrlContinue`): The continue-after-max-iterations prompt, on
  the same pattern again — the answer is `"yes"` or `"no"`, the expiry frame
  is `ctrl.continue_expired`, and expiry means the run stops, which is
  `control.AskContinue`'s default for every failure (yaah-3p8y). The ask
  rides the same teardown-aware `sseSurface` as questions/approvals, so a
  disconnect releases the asker immediately — even one that lands before the
  prompt is drained from the channel — and the waiter additionally buffers a
  guarded `false` answer for any asker still waiting.
- **Todos** (`CtrlTodos`): Serialized as `wireTodo` items and sent to the
  browser for inline rendering.
- **Context** (`CtrlContextInfo`): Token/Window ratio displayed as a
  percentage in the footer. "Used" is the cache-inclusive provider prompt (`LastPromptTokensInclusive`),
  so cache-heavy Anthropic-shaped sessions are not under-reported.
- **Model list** (`CtrlModelList`): Available models from configured
  providers; the frontend adds them to the command palette.

### Answer map

`answerMap` is the correlation layer between SSE-delivered questions and
HTTP-delivered answers. When the agent asks a question, `forwardCtrl`
generates an ID, registers a channel, and sends the question to the browser
with that ID. When the user answers, `handleAction` calls `am.deliver(id, value)`,
which routes the answer back to the waiting goroutine.

```
Agent asks question
  → CtrlQuestion published
    → forwardCtrl: id = "q1", register ch, send SSE event
      → Browser: show modal
        → User clicks Confirm
          → POST /api/action {type:"answer", id:"q1", value:"option1"}
            → handleAction: am.deliver("q1", "option1")
              → ch ← "option1"
                → CtrlQuestion.AnswerCh ← "option1"
                  → Agent receives answer
```

On SSE disconnect, every prompt waiter releases its answer id through the same
`am.cancel(id)` path, so no entry outlives the stream that carried it
(yaah-fcg) — a reader that reconnects never inherits an answer slot whose
prompt it never saw.

## Frontend (`index.html`)

The frontend is a single HTML file with no build step. All libraries are
vendored and embedded in the binary:

| Library | Purpose |
|---|---|
| [Pico CSS](https://picocss.com) | Semantic light/dark styling |
| [Alpine.js](https://alpinejs.dev) | Reactive data binding with `x-data`, `x-show`, `x-for`, `x-html` |
| [Marked](https://marked.js.org) | Markdown-to-HTML rendering with GFM support |
| [DOMPurify](https://github.com/cure53/DOMPurify) | Sanitizes rendered markdown before insertion |

### Reactive state

The Alpine.js component (`x-data="yaah"`) manages all UI state:

| State | Type | Purpose |
|---|---|---|
| `msgs` | `Message[]` | All messages in the chat log (user, assistant, error, tool) |
| `stream` | `string` | Live streaming markdown being assembled |
| `think` | `string` | Accumulated reasoning/thinking text |
| `live` | `bool` | Agent is currently running a prompt |
| `on` | `bool` | SSE connection is alive |
| `status` | `string` | Footer status text |
| `ctx` | `number\|null` | Context window fill percentage |
| `modal` | `object` | Current modal state (question or approval) |
| `_tools` | `object` | Map of running tool messages keyed by `tool_key` (falling back to `tool_id`) |

### Message types in the chat log

Each message object has `id`, `role`, and role-specific fields:

| Role | Fields | Rendered as |
|---|---|---|
| `user` | `html` | Right-aligned primary-color bubble |
| `asst` | `html` | Left-aligned card-background bubble |
| `error` | `html` | Left-aligned red bubble |
| `tool` | `name`, `args`, `summary`, `result`, `duration`, `error`, `running`, `expanded` | Inline collapsible tool card |

### Tool message lifecycle

Tools are rendered inline in the chat log, not in a separate strip:

1. **`tool.start`** → Creates a new tool message with `running: true`,
   icon `⏳`, and the pre-execution summary. Registers it in `_tools[tool_key]`
   for later update. The relay emits `tool_key` on both frames
   (`sseWireEvent.ToolKey`); `tool_id` is the run-scoped dispatch ordinal and
   restarts at 1 on every prompt, so it is read only from a producer that
   sends no key. The icon pulses via CSS animation.

2. **Streaming** → `token` and `thinking` events continue to arrive; tool
   messages remain in the log below the streaming content.

3. **`tool.end`** → Looks up the message in `_tools[tool_key]`, sets
   `running: false`, populates `result`, `duration` (formatted with `fmtMs`),
   `error`, and the post-execution `summary`. Icon changes to `✓` (success)
   or `✗` (error). On error, the tool auto-expands to show the result.

4. **Click** → Toggles `expanded` on/off, revealing or hiding the bordered
   result code block (max height 280px, scrollable).

### Duration formatting

```js
function fmtMs(ms) {
  if (ms < 1000) return ms + 'ms'
  if (ms < 60000) return (ms / 1000).toFixed(1) + 's'
  const m = Math.floor(ms / 60000)
  const s = ((ms % 60000) / 1000).toFixed(0)
  return m + 'm ' + s + 's'
}
```

### Modals

The browser supports two modal types via the native `<dialog>` element:

- **Question**: Radio buttons (single-select) or checkboxes (multi-select),
  with optional description text per option.
- **Approval**: Tool name + arguments display with Allow/Deny buttons.

### Input

The textarea auto-resizes from 1 line up to a 160px height cap. Enter sends; Shift+Enter
inserts a newline. The Send button is disabled while `live` is true; a
Stop button appears instead.

### Footer

Left side: connection dot (green = connected, gray = disconnected, yellow/pulsing = running) + status text.
Right side: context window fill percentage.

Chat search, copying the last response, and `:steer` while a turn is running
are supported.

## Limitations

- **Single SSE client**: Only one browser tab can connect at a time. The
  `sseView` is a singleton on the `webServer`.

## Compared to the TUI

The TUI is the richer interface; the web UI covers the core chat workflow.

| Feature | TUI | Web UI |
|---|---|---|
| Tool results (collapsible) | ✅ | ✅ |
| Tool summaries | ✅ | ✅ |
| Thinking/reasoning display | ✅ | ✅ |
| Questions (radio/checkbox) | ✅ | ✅ |
| Tool approvals | ✅ | ✅ |
| Context fill display | ✅ (fraction bar) | ✅ (percentage) |
| Todo list | ✅ (persistent table) | ✅ (collapsible todos panel) |
| Model switching UI | ✅ (searchable palette) | ✅ (command palette) |
| Chat search | ✅ | ✅ |
| Copy response | ✗ | ✅ |
| Sub-agent visual bracketing | ✅ (`╭─` / `╰─`) | ✗ |
| Header with provider/model | ✅ (info pane) | ✅ (header) |
| Status bar (CWD, message count) | ✗ | ✗ |
| Theme switching | ✅ (auto light/dark) | ✅ (browser light/dark) |
| MCP server status | ✅ | ✅ (badge) |
| Follow-up / steer injection | ✅ | ✅ (`:steer`) |
| Mid-turn compaction | ✅ (`:compact`) | ✅ (palette) |
| Multiple clients | N/A | ✗ (single SSE) |

## Extending

- **New event type**: add a case in `sseView.HandleEvent`, then handle it in
  `onEvt()` in the frontend.
- **New tool summary**: add it to `internal/toolfmt`; both the TUI and web UI
  consume the shared formatter.
- **New action**: add a case in `webServer.handleAction` and a matching
  `post()` call in the frontend.
- **New modal type**: add a `<template x-if="modal.type === '...'">` block in
  the dialog, update `onEvt` to set the modal, and add the corresponding
  action handler.
