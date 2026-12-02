---
name: tui-zoom-levels-74ff
description: Five-level transcript verbosity ladder (output→everything) with :zoom command, key accelerators, persistence, live reasoning and full-result spool seams; absorbs yaah-ukqp.
status: approved
---

# yaah-74ff — Transcript zoom levels

Bead: yaah-74ff (P2, claimed). Absorbs yaah-ukqp (dead `:verbose` flag + loader hint).
Stage 1 (scrollbar) already shipped: PR #465, `f7c67294`. Re-audited at HEAD `55667bb4` (v0.250.1) — analyst report 2026-12-01; the bead's 2026-11-29 design premises are partly stale (T2/T3 landed since).

## Current truth (evidence-backed)

- `internal/tui/transcript/` is a row model (T3 landed): `layout.go` `itemRows`/`itemTagged` → `messages.EmitItem` (`messages.go:35`); `Pane.Draw` paints only the viewport (`painter.go:108,142`).
- **Cache keys already include level**: `Item.rowsWidth+rowsGen+rowsLevel`, `cachedWidth+cachedLevel` (`transcript.go:89-100`); `Model.level` exists (`transcript.go:196`) but is inert — `colors.RenderCtx` (`colors.go:12-16`) has no `Level`, so level never reaches renderers.
- Level change cost = O(window): `rebuild` (`layout.go:108`) → `computeWindowStart` (`window.go:12`), bounded `WindowItems=120`/`WindowRows=2000`. Append path wraps via level-keyed `itemRows` — streaming inherits the level with no hot-path branch.
- `App.verbose` dead (`app.go:194`, written `commands.go:98`, read nowhere). Ctrl+T = `toggleAllTools` → `renderExpanded` (args caps 40 lines/400 runes, `toolblock.go:306,312`); Ctrl+R = `toggleAllReasoning` over reasoning blocks that a resume seeds (`history.go:100`) **and Stage C now captures live** (`reasoning_live.go` → `transcript.Model.UpsertReasoning`); Ctrl+O = toggle-at-view (newly taken, `keymap.go:48`).
- Content: RawArgs fully retained (`toolblock.SetRawArgs`, `toolblock.go:170`). Results truncated at publish (`agent_dispatch.go:245,259`); full bytes in spools (`agent_truncation.go:88`, spill dir `wiring.go:56`) but **no structured SpillPath on ToolEndEvent and no TUI spool reader**. Live reasoning → the whole phase is captured (Stage C: one block per thinking phase, deltas concatenated, sealed by the next non-thinking event) while the activity line keeps its 60-rune preview (`activity.go:46,182`); the live caller is `UpsertReasoning` (`transcript/mutate.go`), so `AddReasoningBlock` (`blocks.go:22`) still has no live caller.
- Scrollbar model-driven (`transcript/scrollbar.go`, geometry re-derived every Draw) — survives reformat; only anchoring semantics on level change are open.
- AC2 harness exists: `render_gate_test.go` `TestInputEchoDuringRenderStorm` (real tview loop on SimulationScreen, echo-under-render-storm) + `TestRefreshMessages_SessionScaleRenderBudget` (175-turn ratio gate). Throttle: `requestRefresh`/`clampRenderDelay` (`scroll.go:25-49`).
- Keymap taken: Ctrl+C/L/P/R/T/O + nav. Free-ish: E/U/Y/B/G/D (M/I/H/J aliased; S/Q flow-control; Z suspend; V paste). Command lockstep: `commandNames`+`DefaultEntries`+`HandleCommand` (+`takesArg`/`RequiresArg`/`Usage`); tests `command_test.go:252`, help/complete tests; docs `features.md:11-20`, `architecture.md:1603` (manual, no doc-parity test).
- Persistence: none for UI prefs. Only in-place config editor: `config/mcp.go` node-splice (`readConfigNode:84`, `writeConfigNode:107` — **plain os.WriteFile, non-atomic**). `tui:` key deprecated, warning at `load.go:825` recommends dead `:verbose`.

## The ladder (each level a superset)

| Level | Name | Content |
|---|---|---|
| 0 | Output | prompts + model text only |
| 1 | Summary (default) | + one-line tool blocks (pre-ladder rendering minus reasoning, which is detail content) |
| 2 | Detail | + reasoning line per message, dispatch markers |
| 3 | Full | + expanded tool args, folded (truncated) tool output |
| 4 | Everything | + full reasoning, full results via spool, uncapped raw JSON, event lines |

Level indicator visible in UI (activity row or info pane — coordinate with yaah-dqeu which is reshaping the info pane).

## Design decisions (recommended; owner to confirm)

1. **Surface**: `:zoom in|out|0..4` palette/typed command (rename dead `:verbose` → `:zoom`, absorbing ukqp) **plus single-key accelerators** to satisfy AC2's "one key action": **Ctrl+G zoom in / Ctrl+N zoom out** (FINAL, owner-confirmed at review r2: the initial Ctrl+E/Ctrl+Y choice collided with tview TextArea editing — Ctrl+E is end-of-line, Ctrl+Y is redo; G/N are unbound by the TextArea and terminal-deliverable. G = grow detail, N = narrow to conversation).
2. **Ctrl+T/Ctrl+R/Ctrl+O**: keep as per-block manual overrides layered over the level default (least churn, preserves muscle memory and existing tests), rather than converting them to level jumps. The bead's original wording says they "become levels" — override-layering is the cheaper reading; flag for owner.
3. **Scroll anchoring on level change**: tail-follow stays following; when scrolled up, anchor the top visible ITEM (stable identity via `row_lookup.go`) across the re-wrap.
4. **Persistence**: new `ui.zoom` config key via a node-splice writer modeled on mcp.go (new `internal/config/ui.go`), read at TUI startup beside `resolveTUITheme`. Use `internal/atomicfile` for the write (mcp.go's plain WriteFile is a latent corruption risk — see harness note). Fix `load.go:825` warning text to point at `:zoom`.

## Stages (each independently shippable)

### Stage A — core ladder, levels 0–3 — LANDED (PR #617, squash bfe05904, yaah-k4y9)
- Add `Level` to `colors.RenderCtx`; thread `Model.level` through `itemTagged` → `EmitItem` → block `RenderCtx` (must pair with the setter or the cache re-key is a no-op).
- Per-level suppression in `messages.EmitItem` (whole items: tools/reasoning/markers) and block renderers (sections: args/result).
- `Model.SetLevel(n)`: set level + `dirtyFull` + throttled `requestRefresh` — O(window) rebuild, never loop all items.
- `:zoom` command (full lockstep) + Ctrl accelerators + level indicator; retire `:verbose`, fix loader warning (closes ukqp).
- Docs: features.md, architecture.md palette prose; help auto-derives.
- Tests: superset property (sim-screen paint at N vs N+1), streaming consistency (start at L0, no tool rows; zoom mid-stream rebuilds coherently), level-change variant of `TestInputEchoDuringRenderStorm` (AC2), render-gate ratio still green, command/keymap lockstep tests, dead-knob guard test (ukqp AC2: palette toggle must flip state a render path reads).

### Stage B — persistence (AC4)
- `internal/config/ui.go` node-splice writer (atomicfile), `ui.zoom` read at startup, scaffold key in `create.go`, loader warning fix if not done in A.

### Stage C — live reasoning — LANDED (PR #621, squash 6acdc898, yaah-ztz5)
- Built as `transcript.Model.UpsertReasoning` (NOT a live caller of `AddReasoningBlock` — that API stays resume-era): ThinkingEvent deltas (verified DELTA at the publisher) concatenate into one block per thinking phase; seal on ANY non-thinking event via a critical write (retried once) that repairs the lossy coalescer's dropped tail; 60-rune preview untouched.
- Hardened across two Robin rounds: coalesced slot captures its phase at enqueue (stale slots re-arm fresh — no reverse-order blocks); `:clear` publishes a `thinkingCutoff` rejected at application time (no resurrection by pending seal writes); suppressed expanded growth bumps the row-cache gen WITHOUT dirty (no stale rows on zoom-back-in, no per-chunk rebuild); buffered answer segments flush at the phase boundary (answer paints between its phases).
- Resume/live converge on the identical item shape. `reasoning.RenderCtx` still ignores Level — L4 full reasoning stays Stage D. Multi-phase turns resume as fewer blocks (storage shape): yaah-0n5a, decide with D.
- Follow-ups: yaah-7xrj (preview freeze on saturated queue, pre-existing), yaah-oull (paintScreen harness FailNow), yaah-cacm (joinwait CI flake).

### Stage D — full results + level 4 (the new engine seam)
- Structured `SpillPath` on `ToolEndEvent` (additive; events exhaustive-test update); TUI spool reader (path validator already permits spool-root reads) feeding L4 result rendering; uncapped raw JSON + event lines at L4.
- Mind render cost: L4 rows can be huge — windowed painting bounds paint, but wrapping a multi-MB spool into rows is not free; cap row-model ingestion with an explicit "show more" seam if needed (decision during implementation).

## Acceptance mapping (bead ACs)

1. Five superset levels + visible indicator → A landed (0–3), C landed (L2 reasoning live), D (L4 content).
2. One key action, ≤ one throttled frame → A (keys + SetLevel + render-storm variant).
3. L0 paints only prompts/model text; streaming consistent → A (filter + append-path tests).
4. Survives restart → B.
5. Scrollbar correct through streaming/scroll/level change → already model-driven; A adds anchoring + test.

## Risks

- Inert-until-plumbed cache key: setter without RenderCtx threading silently no-ops — pin with a test that fails on identical output across levels.
- L4 spool ingestion cost (see D).
- Terminal key support for chosen accelerators — verify on the sim harness + real terminals; command surface is the robust fallback.
- Info-pane indicator collides with in-flight yaah-dqeu — prefer activity row, or coordinate.

## Harness improvement notes (per self-improvement directive)

- `config.writeConfigNode` uses plain `os.WriteFile` — non-atomic config write is a crash-corruption risk; the new UI writer should use `internal/atomicfile`, and mcp.go should be migrated (candidate follow-up bead).
- No doc-parity test pins features.md/architecture.md palette prose to `DefaultEntries` — drift is manual-review-only (candidate follow-up bead, low priority).
