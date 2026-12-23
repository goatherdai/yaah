import type { ConversationItem } from "./conversation/reducer";
import { thinkingModeAtLevel, type ZoomLevel } from "./transcript-zoom";

// Which transcript rows are still working. The reducer deliberately keeps no
// per-item "active" flag — a turn is either running or not, at the
// conversation level — so activity is derived here, from the item's own
// state, and every consumer (the spinner, the thinking block's completion
// badge) reads one answer instead of inventing its own.

/** Whether a tool row has settled: it reported an end state. */
export function toolActive(status: string): boolean {
  return status === "pending" || status === "in_progress";
}

/** Whether a compaction card has settled. */
export function compactionActive(status: string): boolean {
  return status !== "completed" && status !== "failed";
}

/**
 * thinkingActive reports whether a thinking block is still receiving chunks.
 *
 * ACP has no "thinking finished" event: a thought phase ends when the next
 * non-thought event arrives, exactly as the TUI's reasoning block seals
 * (internal/tui/components/reasoning: a phase OPENS on the first thinking
 * delta and SEALS on the next non-thinking event). The seal is visible in the
 * item's own fields — prose and tool calls close the streaming assistant
 * segment in the reducer — so a block with text after its reasoning is done,
 * and the last assistant row is still thinking while the turn runs and it
 * has produced nothing else yet.
 *
 * `streaming` is the turn's own flag, and `isLast` says whether this row is
 * the conversation's newest: a finished turn seals every block, and only the
 * tail of a running turn can be mid-thought.
 */
export function thinkingActive(item: ConversationItem, streaming: boolean, isLast: boolean): boolean {
  if (item.kind !== "assistant") return false;
  if (!item.thinking) return false;
  return streaming && isLast && item.text === "";
}

/**
 * Whether an item is doing work right now, for the activity spinner. Tool
 * rows also need the turn to be running: a settled turn seals a call that
 * never reported an end state instead of leaving its card spinning forever.
 * Compaction is deliberately not turn-gated — a colon command compacts while
 * the turn is idle.
 */
export function itemActive(item: ConversationItem, streaming: boolean, isLast: boolean): boolean {
  switch (item.kind) {
    case "assistant":
      return streaming && isLast;
    case "tool":
      return streaming && toolActive(item.status);
    case "compaction":
      return compactionActive(item.status);
    case "user":
    case "notice":
      return false;
  }
}

/**
 * thinkingExpandedAtLevel is a thinking block's expanded default, the exact
 * mirror of toolStartExpandedAtLevel: the ladder sets the default, never a
 * ceiling. Summary (1) paints the one-line stub; Detail (2) and Full (3) open
 * the body. Output (0) is not "collapsed" — the whole block is hidden there,
 * by itemVisibleAtLevel and thinkingModeAtLevel.
 */
export function thinkingExpandedAtLevel(level: ZoomLevel): boolean {
  return thinkingModeAtLevel(level) === "full";
}

/**
 * thinkingToggleLabel names the reasoning block's header control, so the
 * affordance is announced as what it does rather than as "button".
 */
export function thinkingToggleLabel(open: boolean): string {
  return open ? "Collapse reasoning" : "Expand reasoning";
}
