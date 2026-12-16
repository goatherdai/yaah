import { describe, expect, it } from "vitest";
import { clampPanelWidth, DEFAULT_PANEL_WIDTH, MAX_PANEL_WIDTH, MIN_PANEL_WIDTH, normalizePanelLayout } from "./panel-layout";

describe("panel layout", () => {
  it("clamps widths into the allowed range", () => {
    expect(clampPanelWidth(100)).toBe(MIN_PANEL_WIDTH);
    expect(clampPanelWidth(9999)).toBe(MAX_PANEL_WIDTH);
    expect(clampPanelWidth(400.4)).toBe(400);
    expect(clampPanelWidth(Number.NaN)).toBe(DEFAULT_PANEL_WIDTH);
  });

  it("normalizes persisted values and rejects unknown panels", () => {
    expect(normalizePanelLayout(null)).toEqual({ activePanel: null, width: DEFAULT_PANEL_WIDTH });
    expect(normalizePanelLayout({ activePanel: "files", width: 500 })).toEqual({
      activePanel: "files",
      width: 500,
    });
    expect(normalizePanelLayout({ activePanel: "bogus", width: "wide" })).toEqual({
      activePanel: null,
      width: DEFAULT_PANEL_WIDTH,
    });
  });
});
