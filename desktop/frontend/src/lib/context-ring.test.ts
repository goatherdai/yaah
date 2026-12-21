import { describe, expect, it } from "vitest";
import {
  CONTEXT_CRITICAL_PERCENT,
  CONTEXT_WARNING_PERCENT,
  RING_CIRCUMFERENCE,
  contextRing,
  contextSeverity,
  formatContextCount,
} from "./context-ring";

describe("context ring", () => {
  it("formats counts compactly and round-trips small values unrounded", () => {
    expect(formatContextCount(0)).toBe("0");
    expect(formatContextCount(999)).toBe("999");
    expect(formatContextCount(1_000)).toBe("1k");
    expect(formatContextCount(84_321)).toBe("84.3k");
    expect(formatContextCount(200_000)).toBe("200k");
    expect(formatContextCount(1_250_000)).toBe("1.25M");
    // A rounded value carries into the next unit instead of printing "1000k".
    expect(formatContextCount(999_500)).toBe("1M");
    expect(formatContextCount(Number.NaN)).toBe("0");
    expect(formatContextCount(-5)).toBe("0");
  });

  it("bands percentages at the warning and critical thresholds", () => {
    expect(contextSeverity(0)).toBe("normal");
    expect(contextSeverity(CONTEXT_WARNING_PERCENT - 1)).toBe("normal");
    expect(contextSeverity(CONTEXT_WARNING_PERCENT)).toBe("warning");
    expect(contextSeverity(CONTEXT_CRITICAL_PERCENT - 1)).toBe("warning");
    expect(contextSeverity(CONTEXT_CRITICAL_PERCENT)).toBe("critical");
    expect(contextSeverity(100)).toBe("critical");
  });

  it("derives percentage, arc and wording from a reported usage", () => {
    const ring = contextRing({ used: 84_000, size: 200_000 });
    expect(ring).toMatchObject({
      known: true,
      used: 84_000,
      size: 200_000,
      percent: 42,
      severity: "normal",
      label: "Context used: 42%",
      detail: "Context 42% · 84k / 200k",
    });
    // 42% of the circumference stays visible: the dash hides the remainder.
    expect(ring.dashOffset).toBeCloseTo(RING_CIRCUMFERENCE * 0.58, 5);
  });

  it("rounds the display percentage and bands on the rounded value", () => {
    // 69.6% displays as 70%, so the ring warns: the reader sees the band of
    // the number on screen, never a "70%" in the calm colour.
    expect(contextRing({ used: 69_600, size: 100_000 })).toMatchObject({
      percent: 70,
      severity: "warning",
      label: "Context used: 70%",
    });
    expect(contextRing({ used: 89_600, size: 100_000 }).severity).toBe("critical");
  });

  it("clamps usage above the window to a full arc", () => {
    const ring = contextRing({ used: 250_000, size: 200_000 });
    expect(ring.percent).toBe(100);
    expect(ring.severity).toBe("critical");
    expect(ring.dashOffset).toBe(0);
  });

  it("stays indeterminate without a window size", () => {
    for (const usage of [null, undefined, {}, { used: 1_200 }, { used: 1_200, size: 0 }]) {
      const ring = contextRing(usage);
      expect(ring.known).toBe(false);
      expect(ring.percent).toBeUndefined();
      expect(ring.label).toBeUndefined();
      expect(ring.severity).toBe("normal");
      expect(ring.dashOffset).toBe(RING_CIRCUMFERENCE);
    }
    expect(contextRing({}).detail).toBe("Context usage not reported yet");
    expect(contextRing({ used: 1_200 }).detail).toBe("Context 1.2k used");
  });

  it("treats a known window with no used count as empty", () => {
    expect(contextRing({ size: 200_000 })).toMatchObject({
      known: true,
      percent: 0,
      severity: "normal",
      label: "Context used: 0%",
      detail: "Context 0% · 200k",
    });
  });
});
