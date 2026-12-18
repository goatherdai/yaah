/**
 * Windowing for the transcript: render only the newest `visible` items and let
 * the reader pull older ones in on demand. Keeps a long session's DOM bounded
 * (a full day of tool calls would otherwise mount thousands of nodes) while the
 * streaming end of the conversation stays live.
 */
export const TRANSCRIPT_WINDOW = 50;

export interface TranscriptWindow<T> {
  shown: T[];
  hidden: number;
}

export function windowItems<T>(items: T[], visible: number): TranscriptWindow<T> {
  if (visible <= 0) return { shown: [], hidden: items.length };
  if (items.length <= visible) return { shown: items, hidden: 0 };
  return { shown: items.slice(items.length - visible), hidden: items.length - visible };
}

export function nextWindow(visible: number, step: number = TRANSCRIPT_WINDOW): number {
  return visible + step;
}
