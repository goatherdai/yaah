import type { ConversationItem } from "./conversation/reducer";

// The transcript zoom ladder, mirroring the TUI's (internal/tui/colors):
// each level is a superset of the one below, and the level gates RENDERING
// only — the reducer keeps every item regardless of level, so zooming is
// instantly reversible in both directions and costs no protocol traffic.
//
//   0 Output  prompts and model markdown text only
//   1 Summary + one-line tool rows, a one-line thinking stub, plans,
//              compaction cards, and notice lines (the default)
//   2 Detail  + full thinking bodies
//   3 Full    + tool cards and compaction summaries opened
//
// A tool card stays click-expandable at every rung (the TUI's ctrl+r
// unfolds a single block at any level): the ladder sets the default, never
// a ceiling.
export const ZOOM_MIN = 0;
export const ZOOM_MAX = 3;

// The rung a fresh install paints: the conversation plus one-line tool and
// thinking rows — matching the TUI's DefaultLevel (LevelSummary).
export const DEFAULT_ZOOM_LEVEL = 1;

export type ZoomLevel = 0 | 1 | 2 | 3;

// The rungs in ladder order, for pickers.
export const ZOOM_LEVELS: ZoomLevel[] = [0, 1, 2, 3];

const LEVEL_NAMES: Record<ZoomLevel, string> = {
  0: "Output",
  1: "Summary",
  2: "Detail",
  3: "Full",
};

export function clampZoomLevel(level: number): ZoomLevel {
  if (!Number.isFinite(level)) return DEFAULT_ZOOM_LEVEL;
  if (level < ZOOM_MIN) return ZOOM_MIN;
  if (level > ZOOM_MAX) return ZOOM_MAX;
  return level as ZoomLevel;
}

export function stepZoomLevel(level: ZoomLevel, direction: 1 | -1): ZoomLevel {
  return clampZoomLevel(level + direction);
}

export function normalizeZoomLevel(value: unknown): ZoomLevel {
  if (typeof value !== "number") return DEFAULT_ZOOM_LEVEL;
  return clampZoomLevel(value);
}

export function zoomLevelName(level: ZoomLevel): string {
  return LEVEL_NAMES[level] ?? LEVEL_NAMES[DEFAULT_ZOOM_LEVEL];
}

const STORAGE_KEY = "yaah-transcript-zoom-v1";

export function loadZoomLevel(): ZoomLevel {
  if (typeof localStorage === "undefined") return DEFAULT_ZOOM_LEVEL;
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw === null) return DEFAULT_ZOOM_LEVEL;
    return normalizeZoomLevel(JSON.parse(raw));
  } catch {
    return DEFAULT_ZOOM_LEVEL;
  }
}

export function saveZoomLevel(level: ZoomLevel): void {
  if (typeof localStorage === "undefined") return;
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(level));
  } catch {
    // A full or sandboxed storage area never loses the live level; only
    // the next launch falls back to the default.
  }
}

// itemVisibleAtLevel reports whether an item paints at the given rung. The
// ladder hides whole rows only at Output (level 0): every rung above paints
// one line per item, and finer graining (thinking bodies, tool content)
// happens inside the row renderers.
export function itemVisibleAtLevel(item: ConversationItem, level: ZoomLevel): boolean {
  switch (item.kind) {
    case "user":
    case "assistant":
      return true;
    case "tool":
    case "compaction":
    case "notice":
      return level > ZOOM_MIN;
  }
}

// thinkingVisibleAtLevel gates the reasoning text inside an assistant row:
// hidden at Output, a one-line stub at Summary (the reader sees that
// thinking happened without reading it), full bodies from Detail up.
export function thinkingModeAtLevel(level: ZoomLevel): "hidden" | "stub" | "full" {
  switch (level) {
    case 0:
      return "hidden";
    case 1:
      return "stub";
    default:
      return "full";
  }
}

// toolStartExpandedAtLevel is a tool card's opened default: collapsed to
// its one-line row below Full, arguments and content expanded at Full.
export function toolStartExpandedAtLevel(level: ZoomLevel): boolean {
  return level >= 3;
}

// compactionStartExpandedAtLevel is a compaction card's opened default:
// collapsed to its one-line row below Full, summary expanded at Full.
export function compactionStartExpandedAtLevel(level: ZoomLevel): boolean {
  return level >= 3;
}
