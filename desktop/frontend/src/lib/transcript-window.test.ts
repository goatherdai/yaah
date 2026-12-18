import { describe, expect, it } from "vitest";
import { TRANSCRIPT_WINDOW, nextWindow, windowItems } from "./transcript-window";

const items = Array.from({ length: 120 }, (_, i) => i);

describe("windowItems", () => {
  it("keeps every item when the conversation fits the window", () => {
    expect(windowItems([1, 2, 3], TRANSCRIPT_WINDOW)).toEqual({ shown: [1, 2, 3], hidden: 0 });
  });

  it("shows only the newest items and counts the rest", () => {
    const { shown, hidden } = windowItems(items, 50);
    expect(hidden).toBe(70);
    expect(shown).toHaveLength(50);
    expect(shown[0]).toBe(70);
    expect(shown[shown.length - 1]).toBe(119);
  });

  it("grows the window until everything is visible", () => {
    expect(windowItems(items, 100).hidden).toBe(20);
    expect(windowItems(items, 120).hidden).toBe(0);
    expect(windowItems(items, 500).shown).toHaveLength(120);
  });

  it("degrades to an empty window when the size is not positive", () => {
    expect(windowItems(items, 0)).toEqual({ shown: [], hidden: 120 });
  });
});

describe("nextWindow", () => {
  it("advances by one window step", () => {
    expect(nextWindow(TRANSCRIPT_WINDOW)).toBe(TRANSCRIPT_WINDOW * 2);
    expect(nextWindow(10, 5)).toBe(15);
  });
});
