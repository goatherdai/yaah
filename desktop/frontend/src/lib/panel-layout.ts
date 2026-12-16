export type PanelId = "git" | "files" | "terminal" | "browser" | "sessions" | "traces" | "workflows";

export interface PanelLayout {
  activePanel: PanelId | null;
  width: number;
}

export const DEFAULT_PANEL_WIDTH = 320;
export const MIN_PANEL_WIDTH = 240;
export const MAX_PANEL_WIDTH = 640;

const STORAGE_KEY = "yaah-panel-layout-v1";
const PANEL_IDS: PanelId[] = ["git", "files", "terminal", "browser", "sessions", "traces", "workflows"];

export function clampPanelWidth(width: number): number {
  if (!Number.isFinite(width)) return DEFAULT_PANEL_WIDTH;
  return Math.min(MAX_PANEL_WIDTH, Math.max(MIN_PANEL_WIDTH, Math.round(width)));
}

export function normalizePanelLayout(value: unknown): PanelLayout {
  if (typeof value !== "object" || value === null) {
    return { activePanel: null, width: DEFAULT_PANEL_WIDTH };
  }
  const record = value as Record<string, unknown>;
  const active =
    typeof record.activePanel === "string" && PANEL_IDS.includes(record.activePanel as PanelId)
      ? (record.activePanel as PanelId)
      : null;
  const width = typeof record.width === "number" ? clampPanelWidth(record.width) : DEFAULT_PANEL_WIDTH;
  return { activePanel: active, width };
}

export function loadPanelLayout(): PanelLayout {
  if (typeof localStorage === "undefined") return normalizePanelLayout(null);
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return normalizePanelLayout(null);
    return normalizePanelLayout(JSON.parse(raw));
  } catch {
    return normalizePanelLayout(null);
  }
}

export function savePanelLayout(layout: PanelLayout): void {
  if (typeof localStorage === "undefined") return;
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(normalizePanelLayout(layout)));
  } catch {
    // Layout persistence is best-effort.
  }
}
