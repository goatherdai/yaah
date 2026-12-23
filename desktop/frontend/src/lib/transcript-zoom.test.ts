import { describe, expect, it } from "vitest";
import type { ConversationItem } from "./conversation/reducer";
import {
  DEFAULT_ZOOM_LEVEL,
  ZOOM_LEVELS,
  clampZoomLevel,
  compactionStartExpandedAtLevel,
  itemVisibleAtLevel,
  loadZoomLevel,
  normalizeZoomLevel,
  saveZoomLevel,
  stepZoomLevel,
  toolStartExpandedAtLevel,
  thinkingModeAtLevel,
  zoomLevelName,
  ZOOM_MAX,
  ZOOM_MIN,
  type ZoomLevel,
} from "./transcript-zoom";

describe("transcript zoom ladder", () => {
  it("matches the TUI rungs: 0-3, default Summary", () => {
    expect(ZOOM_LEVELS).toEqual([0, 1, 2, 3]);
    expect(DEFAULT_ZOOM_LEVEL).toBe(1);
    expect(zoomLevelName(0)).toBe("Output");
    expect(zoomLevelName(1)).toBe("Summary");
    expect(zoomLevelName(2)).toBe("Detail");
    expect(zoomLevelName(3)).toBe("Full");
  });

  it("clamps and normalizes instead of erroring", () => {
    expect(clampZoomLevel(-2)).toBe(ZOOM_MIN);
    expect(clampZoomLevel(9)).toBe(ZOOM_MAX);
    expect(normalizeZoomLevel("2")).toBe(DEFAULT_ZOOM_LEVEL);
    expect(normalizeZoomLevel(Number.NaN)).toBe(DEFAULT_ZOOM_LEVEL);
    expect(normalizeZoomLevel(3)).toBe(3);
  });

  it("steps clamp at the ladder's ends", () => {
    expect(stepZoomLevel(0, -1)).toBe(0);
    expect(stepZoomLevel(3, 1)).toBe(3);
    expect(stepZoomLevel(1, 1)).toBe(2);
    expect(stepZoomLevel(2, -1)).toBe(1);
  });

  it("degrades to the default when storage is unavailable (node test env)", () => {
    // The browser is the only environment with localStorage; here the
    // guards must hold: no throw, default level, save is a no-op.
    expect(loadZoomLevel()).toBe(DEFAULT_ZOOM_LEVEL);
    expect(() => saveZoomLevel(3)).not.toThrow();
    expect(loadZoomLevel()).toBe(DEFAULT_ZOOM_LEVEL);
  });

  it("hides everything but prompts and model text at Output", () => {
    const items: ConversationItem[] = [
      { kind: "user", id: "u", text: "hi" },
      { kind: "assistant", id: "a", text: "hello", thinking: "" },
      { kind: "tool", id: "t", toolCallId: "tc", title: "bash", status: "completed", content: [], locations: [] },
      { kind: "compaction", id: "c", compactionId: "cmp", status: "completed", summary: [] },
      { kind: "notice", id: "n", text: "watch fired" },
    ];
    expect(items.filter((item) => itemVisibleAtLevel(item, 0)).map((item) => item.id)).toEqual(["u", "a"]);
    // Every rung above Output paints one line per item.
    expect(items.every((item) => itemVisibleAtLevel(item, 1))).toBe(true);
    expect(items.every((item) => itemVisibleAtLevel(item, 3))).toBe(true);
  });

  it("gates thinking, tool and compaction expansion by rung", () => {
    expect(thinkingModeAtLevel(0)).toBe("hidden");
    expect(thinkingModeAtLevel(1)).toBe("stub");
    expect(thinkingModeAtLevel(2)).toBe("full");
    expect(thinkingModeAtLevel(3)).toBe("full");
    expect(toolStartExpandedAtLevel(1 as ZoomLevel)).toBe(false);
    expect(toolStartExpandedAtLevel(2 as ZoomLevel)).toBe(false);
    expect(toolStartExpandedAtLevel(3 as ZoomLevel)).toBe(true);
    expect(compactionStartExpandedAtLevel(1 as ZoomLevel)).toBe(false);
    expect(compactionStartExpandedAtLevel(2 as ZoomLevel)).toBe(false);
    expect(compactionStartExpandedAtLevel(3 as ZoomLevel)).toBe(true);
  });
});
