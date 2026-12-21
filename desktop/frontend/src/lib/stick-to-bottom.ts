// The stick-to-bottom decision, factored out of the DOM so it can be tested
// without a browser and reasoned about as one rule.
//
// The race this replaces: the hook used to scroll the container itself with
// `node.scrollTop = node.scrollHeight` on every batch, and the scroll event
// that assignment produces arrives AFTER the reader's own scroll in some
// orders. Threshold checks alone cannot tell the two apart — a container the
// hook has just scrolled sits at distance 0, and a reader who scrolled up
// between the assignment and the event looks exactly like a stream chunk
// landing. So the decision takes the input SOURCE, not just the distance: a
// scroll the reader drove re-sticks on its own distance, a scroll the app
// drove can never take the follow away, and a programmatic scroll is never
// mistaken for intent.
import type { ConversationItem } from "./conversation/reducer";

/** Distance from the bottom (px) that still counts as "following the stream". */
export const STICK_THRESHOLD = 48;
/** How long after the last input a scroll still counts as the reader's. */
export const INPUT_GRACE_MS = 250;

/** Where a scroll came from. Only `user` scrolls may change the follow. */
export type ScrollSource = "user" | "programmatic";

/**
 * Inputs the follow decision needs. Every field is a fact the hook can read
 * synchronously, so a decision never waits for a scroll event to settle.
 */
export interface StickInputs {
  /** scrollHeight - scrollTop - clientHeight, as measured after the change. */
  distance: number;
  /** True when the reader drove the scroll that produced this measurement. */
  source: ScrollSource;
  /**
   * True when the reader gave a scroll/keyboard input within the grace
   * window — a pointer-down, a wheel notch, a PageUp — even if no scroll
   * event has landed yet, or none will (a wheel over a container already at
   * the top produces no scroll at all).
   */
  recentInput: boolean;
  /** True while a pointer is held down on a scrollbar or inside the pane. */
  pointerDown: boolean;
  /** The follow state as the previous decision left it. */
  sticking: boolean;
  /** Distance below which the reader counts as back at the bottom. */
  threshold?: number;
}

export type StickAction =
  /** Keep following the stream (and scroll to the bottom on the next batch). */
  | "stick"
  /** Leave the reader where they are. */
  | "detach"
  /** No change: the measurement is not the reader's to make. */
  | "hold";

/**
 * decideStick is the one rule for "should the transcript follow new output".
 *
 *  - a reader-driven scroll (or one that follows reader input, which is what
 *    a keyboard scroll looks like when the key repeats) re-sticks only when
 *    it lands inside the threshold, and otherwise takes control immediately;
 *  - a programmatic scroll — the hook's own `scrollTop` assignment — is
 *    never evidence either way: it returns `hold`, so the follow survives a
 *    batch no matter how the resulting scroll event interleaves;
 *  - a live pointer-down keeps a detach latched until it is released, so a
 *    drag that passes the threshold on its way past does not re-stick.
 */
export function decideStick(inputs: StickInputs): StickAction {
  const threshold = inputs.threshold ?? STICK_THRESHOLD;
  if (inputs.source !== "user" && !inputs.recentInput && !inputs.pointerDown) return "hold";
  if (inputs.recentInput || inputs.pointerDown) {
    // Reader input in flight: an upward gesture takes control even when the
    // container has not moved yet, and re-sticks only when it lands at the
    // bottom (a reader scrolling down through their own history).
    return inputs.distance <= threshold && !inputs.pointerDown ? "stick" : "detach";
  }
  return inputs.distance <= threshold ? "stick" : "detach";
}

/**
 * shouldFollow is the follow flag a content change uses: new output scrolls
 * the reader only while the follow is intact.
 */
export function shouldFollow(sticking: boolean): boolean {
  return sticking;
}

/**
 * transcriptSignature is the hook's signal: it changes when the transcript
 * gained or changed output, and NOT when an unrelated part of the conversation
 * state did (a usage update, a config option, a permission prompt). Keying the
 * auto-scroll on the rendered list rather than a counter is what keeps a
 * non-scrolling state change from yanking the reader to the bottom.
 */
export function transcriptSignature(items: ConversationItem[]): string {
  const last = items[items.length - 1];
  return `${items.length}:${last?.id ?? ""}:${lastTextLength(last)}`;
}

function lastTextLength(item: ConversationItem | undefined): number {
  if (!item) return 0;
  switch (item.kind) {
    case "user":
    case "notice":
      return item.text.length;
    case "assistant":
      return item.text.length + item.thinking.length;
    case "tool":
      return item.content.length + (item.status === "completed" ? 1_000_000 : 0);
    case "plan":
      return item.entries.length;
    case "compaction":
      return item.summary.length;
  }
}
