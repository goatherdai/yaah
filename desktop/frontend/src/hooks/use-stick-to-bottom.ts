import { useCallback, useEffect, useRef, useState } from "react";
// The decision itself lives in lib/stick-to-bottom (pure, unit-tested); this
// hook owns only the DOM wiring and the three things a browser needs that a
// pure function cannot see: which events are the reader's, when a
// programmatic scroll is our own, and when to release a latched detach.
import { INPUT_GRACE_MS, decideStick, type ScrollSource } from "../lib/stick-to-bottom";

/** Keys that scroll the container without any pointer or wheel input. */
const SCROLL_KEYS = new Set(["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "]);

/**
 * A scroll container that follows new content only while the reader is already
 * at the bottom.
 *
 * Two things make this robust:
 *  - intent comes from input events (wheel, pointer, keyboard), never from
 *    scroll position alone: the container also scrolls itself when it follows,
 *    and that assignment's scroll event can land after the reader's own;
 *  - `ref` is a callback ref, so listeners rebind when the scroll container is
 *    replaced (the empty state and the message list are different elements).
 *
 * A followed scroll is marked before `scrollTop` is assigned, so the event it
 * produces is recognised as `programmatic` and can never take the follow away.
 * The flag is cleared by that event, and also by the next decision, so a
 * `scrollTop` assignment that moved nothing (already at the bottom) cannot
 * leave a stale flag behind.
 */
export function useStickToBottom<T extends HTMLElement>(signal: unknown) {
  const elementRef = useRef<T | null>(null);
  const [element, setElement] = useState<T | null>(null);
  const sticking = useRef(true);
  /** Set while the reader is driving the scroll; only then do we re-evaluate. */
  const userDriving = useRef(false);
  /** True while the next scroll event is the hook's own scrollTop assignment. */
  const programmatic = useRef(false);
  /** True while a pointer is held down on the scrollbar or inside the pane. */
  const pointerDown = useRef(false);
  /** Drives the "Jump to latest" affordance; mirrors sticking outside the DOM. */
  const [following, setFollowing] = useState(true);
  /** Latest scheduleEvaluate, so the ref callback's follow() can request one. */
  const requestEvaluate = useRef<() => void>(() => {});

  const ref = useCallback((node: T | null) => {
    elementRef.current = node;
    setElement(node);
  }, []);

  useEffect(() => {
    if (!element) return;
    let inputTimer: number | null = null;
    let pending: number | null = null;

    const evaluate = (source: ScrollSource) => {
      // A pending programmatic scroll explains this event, whoever it is for:
      // claim it once and let the follow stand.
      if (programmatic.current) {
        programmatic.current = false;
        if (source !== "user") return;
      }
      const distance = element.scrollHeight - element.scrollTop - element.clientHeight;
      const action = decideStick({
        distance,
        source,
        recentInput: userDriving.current,
        pointerDown: pointerDown.current,
        sticking: sticking.current,
      });
      if (action === "hold") return;
      const next = action === "stick";
      if (next === sticking.current) return;
      sticking.current = next;
      setFollowing(next);
    };

    // The keyboard case needs the measurement after the browser has moved the
    // container, so it is deferred one task instead of reading a scrollTop
    // that has not changed yet. Called from the effect itself (layout order is
    // irrelevant: a read never needs the DOM to be settled) and from `follow`.
    const scheduleEvaluate = () => {
      if (pending !== null) return;
      pending = window.setTimeout(() => {
        pending = null;
        evaluate("user");
      }, 0);
    };
    requestEvaluate.current = scheduleEvaluate;

    const noteInput = () => {
      userDriving.current = true;
      if (inputTimer !== null) window.clearTimeout(inputTimer);
      inputTimer = window.setTimeout(() => {
        userDriving.current = false;
        scheduleEvaluate();
      }, INPUT_GRACE_MS);
    };

    const onScroll = () => evaluate("user");
    const onKeyDown = (event: KeyboardEvent) => {
      if (!SCROLL_KEYS.has(event.key)) return;
      noteInput();
      scheduleEvaluate();
    };
    const onPointerDown = () => {
      pointerDown.current = true;
      // A pointer landing on the pane is the reader taking hold of it; the
      // threshold decision is made from the first scroll it produces.
      noteInput();
    };
    const onPointerUp = () => {
      if (!pointerDown.current) return;
      pointerDown.current = false;
      // Releasing does not re-stick on its own: the reader's last gesture
      // decided, and a drag that ended past the threshold stays detached.
      // This only clears the latch for the next gesture.
      evaluate("user");
    };

    element.addEventListener("scroll", onScroll, { passive: true });
    element.addEventListener("wheel", noteInput, { passive: true });
    element.addEventListener("pointerdown", onPointerDown);
    element.addEventListener("pointerup", onPointerUp);
    element.addEventListener("pointercancel", onPointerUp);
    element.addEventListener("touchstart", noteInput, { passive: true });
    element.addEventListener("keydown", onKeyDown);
    return () => {
      element.removeEventListener("scroll", onScroll);
      element.removeEventListener("wheel", noteInput);
      element.removeEventListener("pointerdown", onPointerDown);
      element.removeEventListener("pointerup", onPointerUp);
      element.removeEventListener("pointercancel", onPointerUp);
      element.removeEventListener("touchstart", noteInput);
      element.removeEventListener("keydown", onKeyDown);
      if (inputTimer !== null) window.clearTimeout(inputTimer);
      if (pending !== null) window.clearTimeout(pending);
      requestEvaluate.current = () => {};
    };
  }, [element]);

  useEffect(() => {
    const node = elementRef.current;
    if (!node || !sticking.current) return;
    programmatic.current = true;
    node.scrollTop = node.scrollHeight;
  }, [signal]);

  /** Re-stick and jump to the bottom, for "jump to latest" and session opens. */
  const follow = useCallback(() => {
    sticking.current = true;
    setFollowing(true);
    const node = elementRef.current;
    if (!node) return;
    programmatic.current = true;
    node.scrollTop = node.scrollHeight;
    // A reader who scrolls back within the threshold re-sticks; the deferred
    // evaluation is what notices the jump itself landed at the bottom.
    requestEvaluate.current();
  }, []);

  return { ref, element, follow, following };
}
