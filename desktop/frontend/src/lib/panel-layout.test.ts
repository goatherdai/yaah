import { describe, expect, it } from "vitest";
import {
  clampPanelWidth,
  DEFAULT_PANEL_WIDTH,
  getPanelLayout,
  MAX_PANEL_WIDTH,
  MIN_PANEL_WIDTH,
  normalizePanelLayout,
  normalizePanelLayoutMap,
  setPanelLayout,
} from "./panel-layout";

describe("panel layout", () => {
  it("clamps widths into the allowed range", () => {
    expect(clampPanelWidth(100)).toBe(MIN_PANEL_WIDTH);
    expect(clampPanelWidth(9999)).toBe(MAX_PANEL_WIDTH);
    expect(clampPanelWidth(400.4)).toBe(400);
    expect(clampPanelWidth(Number.NaN)).toBe(DEFAULT_PANEL_WIDTH);
  });

  it("normalizes persisted values and rejects unknown panels", () => {
    expect(normalizePanelLayout(null)).toEqual({ activePanel: null, width: DEFAULT_PANEL_WIDTH, side: "right" });
    expect(normalizePanelLayout({ activePanel: "files", width: 500, side: "left" })).toEqual({
      activePanel: "files",
      width: 500,
      side: "left",
    });
    expect(normalizePanelLayout({ activePanel: "bogus", width: "wide", side: "up" })).toEqual({
      activePanel: null,
      width: DEFAULT_PANEL_WIDTH,
      side: "right",
    });
    expect(normalizePanelLayout({ activePanel: "supervision" }).activePanel).toBe("supervision");
  });

  it("keeps layouts scoped per workspace and merges patches", () => {
    const empty = normalizePanelLayoutMap(null);
    expect(getPanelLayout(empty, "ws-a").activePanel).toBeNull();

    const first = setPanelLayout(empty, "ws-a", { activePanel: "files", width: 420 });
    const withLeft = setPanelLayout(first, "ws-a", { side: "left" });
    expect(getPanelLayout(withLeft, "ws-a")).toEqual({
      activePanel: "files",
      width: 420,
      side: "left",
    });
    expect(getPanelLayout(withLeft, "ws-b")).toEqual({
      activePanel: null,
      width: DEFAULT_PANEL_WIDTH,
      side: "right",
    });
  });

  it("drops malformed map entries when normalizing", () => {
    expect(normalizePanelLayoutMap({ ok: { activePanel: "git" }, bad: 42, nil: null })).toEqual({
      ok: { activePanel: "git", width: DEFAULT_PANEL_WIDTH, side: "right" },
    });
  });
});
