import { describe, expect, it } from "vitest";
import { createEventBatcher, type Scheduler } from "./event-batch";

function manualScheduler() {
  const queue: Array<() => void> = [];
  const schedule: Scheduler = (run) => {
    queue.push(run);
    return () => {
      const index = queue.indexOf(run);
      if (index >= 0) queue.splice(index, 1);
    };
  };
  return {
    schedule,
    get pending() {
      return queue.length;
    },
    tick() {
      const run = queue.shift();
      run?.();
    },
  };
}

describe("createEventBatcher", () => {
  it("flushes a burst as one call when the frame runs", () => {
    const scheduler = manualScheduler();
    const flushed: number[][] = [];
    const batcher = createEventBatcher<number>((items) => flushed.push(items), scheduler.schedule);

    batcher.push(1);
    batcher.push(2);
    batcher.push(3);
    expect(flushed).toEqual([]);
    expect(scheduler.pending).toBe(1);

    scheduler.tick();
    expect(flushed).toEqual([[1, 2, 3]]);
    expect(scheduler.pending).toBe(0);
  });

  it("schedules a new frame after a flush", () => {
    const scheduler = manualScheduler();
    const flushed: number[][] = [];
    const batcher = createEventBatcher<number>((items) => flushed.push(items), scheduler.schedule);

    batcher.push(1);
    scheduler.tick();
    batcher.push(2);
    expect(scheduler.pending).toBe(1);
    scheduler.tick();

    expect(flushed).toEqual([[1], [2]]);
  });

  it("flush() emits immediately and cancels the scheduled frame", () => {
    const scheduler = manualScheduler();
    const flushed: number[][] = [];
    const batcher = createEventBatcher<number>((items) => flushed.push(items), scheduler.schedule);

    batcher.push(1);
    batcher.flush();
    expect(flushed).toEqual([[1]]);
    expect(scheduler.pending).toBe(0);
  });

  it("cancel() drops pending items without flushing", () => {
    const scheduler = manualScheduler();
    const flushed: number[][] = [];
    const batcher = createEventBatcher<number>((items) => flushed.push(items), scheduler.schedule);

    batcher.push(1);
    batcher.cancel();
    expect(flushed).toEqual([]);
    expect(scheduler.pending).toBe(0);
  });

  it("does not flush an empty batch", () => {
    const scheduler = manualScheduler();
    const flushed: number[][] = [];
    const batcher = createEventBatcher<number>((items) => flushed.push(items), scheduler.schedule);

    batcher.flush();
    expect(flushed).toEqual([]);
  });
});
