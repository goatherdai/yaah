# TUI Component System

How the yaah TUI (`internal/tui/`, tview-based) composes its visual elements
through focused component packages, all styled from the shared theme.

## Layout

The app is a `Pages → Flex` hierarchy owned by the `App` struct in
`internal/tui/app.go`:

```
┌──────────────────────────────────────────────┐
│ Header (banner only)                         │
├──────────────────────────────────────────────┤
│ Prompt echo (sticky, full width)             │
├───────────────────────────┬──────────────────┤
│ Conversation (true black) │ Info pane        │
│ (messages / tool blocks / │ (session, context│
│  reasoning)               │  MCP, config)    │
│                           ├──────────────────┤
│                           │ Subagents (while │
│                           │  active)         │
│                           ├──────────────────┤
│                           │ Todo sidebar     │
├───────────────────────────┴──────────────────┤
│ (blank seam row)                             │
├──────────────────────────────────────────────┤
│ Activity line (spinner + state label)        │
├──────────────────────────────────────────────┤
│ Prompt input (bordered TextArea, pink border)│
└──────────────────────────────────────────────┘
```

The Subagents pane shows only running sub-agent work and collapses when no
sub-agent is running; the durable trace of a dispatch lives in the
conversation as the delegate call's own tool block, rendered and settled in
place exactly like any other tool.

The bottom three rows are **dedicated**:

- **Blank seam** (1 row): keeps the conversation's leading edge — and the
  scrollbar track, which ends with the pane — from sitting flush against
  the activity line.
- **Activity line** (1 row): `tvxwidgets.Spinner` + state label. Always present;
  collapsed to blank when idle. Animation driven by a 100ms ticker goroutine.
- **Prompt input** (3 content rows, growing to 5 total rows): bordered
  `TextArea` with pink border that switches to a double border on focus. It
  grows as the prompt wraps, then scrolls. Placeholder includes the `❯` glyph.

The **prompt echo** is a `TextView` spanning the full body width above both
columns, showing the current user prompt so it never scrolls away; it grows
from 1 to at most 3 rows. When the pin appears it pushes both columns down
equally, so the conversation and Info pane tops stay level.

The pin row is **chrome: it carries the surround background** (`SurroundBg`)
across the full body width, matching the frame it sits in rather than the
conversation pane (owner decision, yaah-wuny). It is not ANSI `ColorBlack`
either — terminal palettes remap ANSI color 0 (Ubuntu renders it
purple-tinted). The pin spans both columns, above the conversation and the
Info pane; only the conversation pane's own fill is true black.

## Conversation pane and scrollbar

The conversation pane is `transcript.Pane`, a custom primitive that paints the
`transcript.Model`'s wrapped-row table viewport-bounded per frame. It is
frameless, with a true-black (`#000000`) background filling its inner rect —
RGB black rather than ANSI color 0, which terminal themes may remap. The top
and bottom padding rows are painted as half-block edges (`▄`) so the black
starts and ends at mid-cell, level with the Info pane's border glyphs. The
bottom band takes the black from the cell *background* and the grey from the
block: a terminal that draws the glyph a pixel short of the cell's top edge
(Apple Terminal) would otherwise show a grey hairline under the scrollbar. The
pane's rightmost inner column is a **scrollbar**, reserved unconditionally so
the wrap width never changes when content becomes scrollable:

- The thumb is honest to the **painted window** — its extent covers the rows
  the model has painted, not the items still collapsed behind the "earlier
  messages" seam. Dragging to the top backfills older items (the thumb then
  shrinks against the longer row table); dragging to the bottom seam returns
  to live-tail follow.
- Mouse: press on the thumb grabs and drags it; a press above or below pages
  one viewport (riding the same seams as the keyboard PgUp/PgDn). The wheel
  and keyboard paths are unchanged.
- Track and thumb are painted as chrome after the content rows, never content:
  search, text extraction, and wrapping never see scrollbar glyphs.

Both backgrounds are theme fields (`internal/tui/colors/theme.go`):
`ConversationBg` is the pane's fill — true black in both builtin variants, and a
theme file may set a light one — and `SurroundBg` is everything around it: the side panes, the seams between
regions, the activity line, modals, and the outer half of the half-block
edges. The surround is an explicit grey rather than the terminal's own
background, so the pane's black stays a distinct surface on a terminal whose
default background is not black (Ubuntu's purple, a light terminal). An empty
`SurroundBg` is the sentinel for the terminal default, and `NO_COLOR` resolves
to the same thing: the convention is to leave the terminal's appearance alone,
so the theme — not each widget — decides it (`Theme.SurroundColor`).

An empty `ConversationBg` also resolves to the terminal default, but that
sentinel is legal only as configuration, never as a rendering: a transparent
conversation pane is the 0.223.0 regression class, so `buildUI` substitutes
true black for it at the point of use.

Untagged text takes a theme-derived default foreground rather than tview's
chrome global. `ConversationFg` (`conversation_fg`) is the foreground for plain
conversation text: the pane captures it at construction, like every other colour
it paints, so a light `ConversationBg` pairs with a dark `conversation_fg`
instead of white-on-white. `SurroundFg` (`surround_fg`) is the foreground for
chrome on the surround — input text, todo content, picker main text, modal
labels, and the `tview.Styles.PrimaryTextColor` fallback that `buildUI`
publishes *before* the chrome is built, because tview captures that global at
construction. The light builtin pairs its black pane with `#ffffff` and its
`#dcdcdc` chrome with `#333333`; `NO_COLOR` resolves both to the terminal's own
foreground, the same opt-out the surround background takes.

## Activity state machine

The activity line carries **no** transcript zoom indicator. The level is a key/value row in the info pane's `yaah` section (`  Zoom: 1 summary`), painted at every level including the default — the info pane is its only surface, because this row is transient (it blanks when the agent is idle) and a setting a reader looks up whenever the transcript looks wrong must not vanish (`:zoom` / `ctrl+g` / `ctrl+n` change it).

The activity line (`components/activity`) tracks the agent's current phase
through 9 states with a depth-1 restore stack for overlay states:

| State | Trigger | Label |
|---|---|---|
| `Idle` | DoneEvent, error, abort, stop | *(blank)* |
| `Thinking` | OnSubmit (turn start) | Thinking… |
| `Reasoning` | ThinkingEvent | Reasoning + preview |
| `Responding` | First TokenDelta | Responding |
| `Tool` | ToolStartEvent | Running \<name\>… |
| `SubAgent` | SubAgentStartEvent | Sub-agent \<role\> ×N |
| `Compacting` | CompactionStartedEvent; control.CompactionActivity (manual :compact) | Compacting… |
| `Approving` | Approval/Continue modal | Awaiting approval… |
| `Asking` | Question modal | Awaiting input… |

Overlay states (Tool, SubAgent, Compacting, Approving, Asking) snapshot the
previous state and restore it when the overlay ends. The spinner animates
continuously during any non-Idle state — including Compacting, which simply
reads "Compacting…" (yaah-auc6: the old progress gauge measured nothing).

## Error dialog

Errors from `control.Error` and `DoneEvent.Error` are displayed using
`tvxwidgets.MessageDialog` (the `ErrorDailog` variant — note upstream
misspelling). The dialog auto-centers, caps at 30 lines / 1200 chars, and
restores focus to the input on dismiss. Only `control.Error` also appends a
durable conversation-log line; `DoneEvent.Error` is dialog-only.

## Component packages

| Package | Responsibility |
|---|---|
| `components/activity` | Activity line: state machine, spinner/gauge, label rendering |
| `components/errdialog` | Error dialog using tvxwidgets.MessageDialog |
| `components/messages` | Conversation view composition; delegates to the block components |
| `components/toolblock` | Collapsible tool-call card: header summary, duration, result body |
| `components/reasoning` | Collapsible thinking/reasoning block, drawn as a themed tool-like item: a one-line header (state glyph, brain icon, label) in the theme's single `reasoning` colour, then the borderless body under it |
| `components/subagent` | Sub-agent lifecycle state: role, model, world, elapsed time, spinner frame |
| `components/approval` | Shared yes/no decision modal: dangerous-tool approval (`Show`) and the max-iterations continue prompt (`ShowContinue`) |
| `components/question` | Modal for `question` tool prompts with selectable options |
| `components/command` | Colon-command parser + Ctrl+P command palette |
| `components/modal` | Shared modal wrapper for consistent sizing/centering |
| `components/modelpicker` | Live-filtered provider/model picker |
| `components/agentpicker` | Persona picker modal: one entry per primary-capable persona with its description; the driver switches the session's persona |
| `components/help` | Keybinding reference overlay |
| `components/banner` | Figlet+lolcat banner rendering |
| `components/infopane` | Info pane container; embeds the session, context, and MCP sections and renders usage/sub-agents inline. Background jobs render in a separate right-pane item. |
| `components/sessioninfo` | The "yaah" section (version, embedding status, working directory) plus the Agent provider/model/status rows |
| `components/contextinfo` | Context window usage section; "used" is the cache-inclusive provider prompt (`LastPromptTokensInclusive`), not the uncached input |
| `components/mcpinfo` | Connected MCP servers section |
| `components/backgroundjobs` | Running sub-agents in the Subagents pane: two rows each (title + model/seconds), with animated spinners |
| `components/todo` | Todo list sidebar |
| `components/input` | Prompt input (bordered TextArea with pink border) |
| `colors` | Theme tokens (single source of truth: `colors/theme.go`) |
| `lolcat` | Rainbow color tags for the activity line, plus the shared tag-stripping helper the transcript's row math reads |

## Event flow

A resumed session seeds the transcript model before `App.Run` from the
session's persisted history: `SetHistory` stages `HistoryItem`s and
`bootstrapHistory` (internal/tui/history.go) appends them to the
`transcript.Model` before the first paint. It applies ACP's
`session/load` row-exclusion rules, plus reasoning blocks and folded tool
results, so the pane opens on the prior conversation and live events append
after it.

Agent events arrive on one goroutine via the broker forwarder
(`proxy.go` implements `agent.View`). Streaming token deltas bypass the queue
(direct write to a mutex-guarded pending buffer) and are flushed on
`FlushEvent` and at done/tool/compaction boundaries; every other mutation is
funneled through an ordered event queue onto the tview main goroutine
(`QueueUpdate` / `QueueUpdateDraw`). Refresh work is coalesced and instrumented
(`tui.refresh.*` spans, `yaah.tui.*` metrics).

The activity line is updated via `setActivity` / `restoreActivity` helpers
called from `proxy.go` (agent events) and `control.go` (control messages).
The 100ms animation ticker uses the droppable non-critical queue path — dropped
ticks only stutter the animation, never block. The same tick advances the
Subagents pane's per-agent spinner frames and repaints the pane while agents
are active. Background sub-agents that finish between turns are delivered
through a session-scoped hook, so their pane rows clear even after the loop's
broker hooks have been removed.

## Conventions

- Components are plain structs wrapping tview primitives; no global state.
- All colors come from `colors/theme.go` tokens — never hardcode hex values.
- One file per concern inside each package.
- Tests live next to the code (`*_test.go`), using tview's test screen.
- Visibility is toggled via `Flex.ResizeItem(p, 0, 0)` — tview v0.42.0 has
  no `Box.Show/Hide`.
- tvxwidgets spinner/gauge are not focusable — never pass `focus=true` in
  `Flex.AddItem` or `Grid.AddItem` for them.
