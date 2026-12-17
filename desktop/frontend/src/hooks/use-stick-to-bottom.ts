import { useEffect, useRef } from "react";

/** Distance from the bottom (px) that still counts as "following the stream". */
const STICK_THRESHOLD = 48;

/**
 * A scroll container that follows new content only while the reader is already
 * at the bottom. Scrolling up to read history stops the follow, so streaming
 * never yanks the transcript away from the reader.
 */
export function useStickToBottom<T extends HTMLElement>(signal: unknown) {
  const ref = useRef<T | null>(null);
  const sticking = useRef(true);

  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    const onScroll = () => {
      const distance = element.scrollHeight - element.scrollTop - element.clientHeight;
      sticking.current = distance <= STICK_THRESHOLD;
    };
    element.addEventListener("scroll", onScroll, { passive: true });
    onScroll();
    return () => element.removeEventListener("scroll", onScroll);
  }, []);

  useEffect(() => {
    const element = ref.current;
    if (!element || !sticking.current) return;
    element.scrollTop = element.scrollHeight;
  }, [signal]);

  /** Force the next content change to follow, for "open session" jumps. */
  const follow = () => {
    sticking.current = true;
    const element = ref.current;
    if (element) element.scrollTop = element.scrollHeight;
  };

  return { ref, follow };
}
