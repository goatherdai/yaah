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
    expect(normalizePanelLayout(null)).toEqual({ activePanel: null, width: DEFAULT_PANEL_WIDTH });
    expect(normalizePanelLayout({ activePanel: "terminal", width: 500, side: "left" })).toEqual({
      activePanel: "terminal",
      width: 500,
    });
    expect(normalizePanelLayout({ activePanel: "bogus", width: "wide", side: "up" })).toEqual({
      activePanel: null,
      width: DEFAULT_PANEL_WIDTH,
    });
    expect(normalizePanelLayout({ activePanel: "info" }).activePanel).toBe("info");
    expect(normalizePanelLayout({ activePanel: "browser" }).activePanel).toBe("browser");
    // A retired panel id from an older persisted layout falls back to a closed panel.
    expect(normalizePanelLayout({ activePanel: "git" }).activePanel).toBeNull();
  });

  it("keeps right-docked layouts scoped per workspace and merges patches", () => {
    const empty = normalizePanelLayoutMap(null);
    expect(getPanelLayout(empty, "ws-a").activePanel).toBeNull();

    const first = setPanelLayout(empty, "ws-a", { activePanel: "terminal", width: 420 });
    const withInfo = setPanelLayout(first, "ws-a", { activePanel: "info" });
    expect(getPanelLayout(withInfo, "ws-a")).toEqual({ activePanel: "info", width: 420 });
    expect(getPanelLayout(withInfo, "ws-b")).toEqual({ activePanel: null, width: DEFAULT_PANEL_WIDTH });
  });

  it("drops malformed map entries when normalizing", () => {
    expect(normalizePanelLayoutMap({ ok: { activePanel: "browser" }, bad: 42, nil: null })).toEqual({
      ok: { activePanel: "browser", width: DEFAULT_PANEL_WIDTH },
    });
  });
});
