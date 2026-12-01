---
name: compaction-display
description: Keep TUI scrollback on compaction and render the summary card on the auto path; fix skipped-pass erasure; resume + web parity (yaah-i19k).
status: completed
---

# Compaction display rework (yaah-i19k)

Owner decision 2026-12-01: **Option A — keep scrollback + in-band summary card.** Reverses yaah-30t6 AC3 (collapse-to-stub). The transcript is the human record, not a mirror of model context.

## Findings (verified)
- Auto compaction events (`CompactionStarted/DoneEvent`) carry token stats only; the summary dies in `cm.State.LastCompactionSummary`. `control.CompactionSummary` is emitted only by manual `:compact` (`cmd/yaah/compact_cmd.go:135`).
- TUI `proxy.go` collapses the whole pre-compaction transcript to a dim stub on Done (`compactBoundary = tr.Len()` at start → `CollapseCompacted`).
- BUG: collapse fires even on `Method=skipped` / `OldMsgCount=0` passes — erasure with no context change.
- Manual `:compact` (`ForceCompact`, View=nil): no events, no collapse, full card — opposite UX.
- Resume: summary render-only; replay skips system rows → compaction invisible after restart.
- Web SSE drops the summary body (`web_view.go:524`, Header only); ACP card carries stats text.

## Phase 1 — event plumbing (internal/agent)
- Add `Summary string` to `CompactionDoneEvent` (`internal/agent/events/events.go`).
- Populate from `cm.State.LastCompactionSummary` at every Done emission site in `context_manager.go` (~587, 687, 731, 851; skipped path stays empty).
- Additive field: all existing consumers unaffected.

## Phase 2 — TUI display (internal/tui)
- Delete the collapse machinery: `compactBoundary` (app.go, proxy.go, followup.go reset), `collapseCompacted`, `transcript.CollapseCompacted` + its tests; update/remove yaah-30t6 collapse tests.
- DoneEvent: `OldMsgCount > 0` → compaction card: dim header (same format as `control.CompactionSummary.Header()`) + `MarkdownItem(Summary)` when non-empty; keep the stats line folded into the header. `OldMsgCount == 0` → stats line only, nothing erased.
- StartedEvent: keep dim "compacting…" line + activity state; no boundary capture.
- Unify auto card and manual `control.CompactionSummary` rendering through one helper so formats cannot diverge.
- Tests: summary card rendered with scrollback intact; skipped pass erases nothing; multi-pass → one card per pass; manual/auto format parity.

## Phase 3 — resume parity (cmd/yaah/tui_history.go)
- Investigate what compaction leaves in persisted state (system row / PreviousSummary; old messages rewritten).
- Render the same card on history replay at the correct position (head of the preserved tail if per-pass positions are unrecoverable). No new persistence if the system row suffices.

## Phase 4 — surface parity
- web_view.go: include the summary body in the SSE `ctrl.compaction` event; check auto-event rendering at 355–363.
- ACP stats-only compaction card: file follow-up bead (spec semantics of summary chunks need a separate decision).

## Phase 5 — decision record + gates
- Comment on yaah-30t6 recording the AC3 reversal; grep docs for collapse-to-stub references and update.
- Full gates: gofmt, go vet, staticcheck, `go test -shuffle=on ./...`.
- Branch `feat/i19k-compaction-display`, commit, PR via normal flow; merge owner-gated.
