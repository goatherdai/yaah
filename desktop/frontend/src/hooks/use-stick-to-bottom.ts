import { useCallback, useEffect, useRef, useState } from "react";

/** Distance from the bottom (px) that still counts as "following the stream". */
const STICK_THRESHOLD = 48;
/** How long after the last input a scroll still counts as the reader's. */
const INPUT_GRACE_MS = 250;

/**
 * A scroll container that follows new content only while the reader is already
 * at the bottom.
 *
 * Two things make this robust:
 *  - intent comes from input events (wheel, pointer, keyboard), never from
 *    scroll position: the container also scrolls itself when it follows, and a
 *    chunk can land between that assignment and the resulting scroll event;
 *  - `ref` is a callback ref, so listeners rebind when the scroll container is
 *    replaced (the empty state and the message list are different elements).
 */
export function useStickToBottom<T extends HTMLElement>(signal: unknown) {
  const elementRef = useRef<T | null>(null);
  const [element, setElement] = useState<T | null>(null);
  const sticking = useRef(true);
  /** Set while the reader is driving the scroll; only then do we re-evaluate. */
  const userDriving = useRef(false);

  const ref = useCallback((node: T | null) => {
    elementRef.current = node;
    setElement(node);
  }, []);

  useEffect(() => {
    if (!element) return;
    let inputTimer: number | null = null;

    const noteInput = () => {
      userDriving.current = true;
      if (inputTimer !== null) window.clearTimeout(inputTimer);
      inputTimer = window.setTimeout(() => {
        userDriving.current = false;
      }, INPUT_GRACE_MS);
    };

    const onScroll = () => {
      if (!userDriving.current) return;
      const distance = element.scrollHeight - element.scrollTop - element.clientHeight;
      sticking.current = distance <= STICK_THRESHOLD;
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "].includes(event.key)) noteInput();
    };

    element.addEventListener("scroll", onScroll, { passive: true });
    element.addEventListener("wheel", noteInput, { passive: true });
    element.addEventListener("pointerdown", noteInput);
    element.addEventListener("touchstart", noteInput, { passive: true });
    element.addEventListener("keydown", onKeyDown);
    return () => {
      element.removeEventListener("scroll", onScroll);
      element.removeEventListener("wheel", noteInput);
      element.removeEventListener("pointerdown", noteInput);
      element.removeEventListener("touchstart", noteInput);
      element.removeEventListener("keydown", onKeyDown);
      if (inputTimer !== null) window.clearTimeout(inputTimer);
    };
  }, [element]);

  useEffect(() => {
    const node = elementRef.current;
    if (!node || !sticking.current) return;
    node.scrollTop = node.scrollHeight;
  }, [signal]);

  /** Force the next content change to follow, for "open session" jumps. */
  const follow = () => {
    sticking.current = true;
    const node = elementRef.current;
    if (node) node.scrollTop = node.scrollHeight;
  };

  return { ref, element, follow };
}
