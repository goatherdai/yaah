// Coalesce a burst of events into one flush. Streaming a turn emits one Wails
// IPC event per model chunk; dispatching each one separately re-renders the
// whole workbench per chunk. Batching by animation frame keeps the UI at frame
// rate no matter how fast the sidecar streams.
export type Scheduler = (run: () => void) => () => void;

export interface EventBatcher<T> {
  push: (item: T) => void;
  /** Flush what is pending now, cancelling the scheduled flush. */
  flush: () => void;
  /** Drop what is pending without flushing. */
  cancel: () => void;
}

export function createEventBatcher<T>(flush: (items: T[]) => void, schedule: Scheduler): EventBatcher<T> {
  let pending: T[] = [];
  let cancelScheduled: (() => void) | null = null;

  const run = () => {
    cancelScheduled = null;
    if (pending.length === 0) return;
    const items = pending;
    pending = [];
    flush(items);
  };

  return {
    push(item) {
      pending.push(item);
      if (!cancelScheduled) cancelScheduled = schedule(run);
    },
    flush() {
      cancelScheduled?.();
      run();
    },
    cancel() {
      cancelScheduled?.();
      cancelScheduled = null;
      pending = [];
    },
  };
}

/** requestAnimationFrame when available, a macrotask otherwise (tests, SSR). */
export const frameScheduler: Scheduler = (run) => {
  if (typeof requestAnimationFrame === "function") {
    const handle = requestAnimationFrame(run);
    return () => cancelAnimationFrame(handle);
  }
  const handle = setTimeout(run, 0);
  return () => clearTimeout(handle);
};
