export type PanelId = "git" | "files" | "terminal" | "browser" | "sessions" | "traces" | "workflows" | "supervision";

export type PanelSide = "left" | "right";

export interface PanelLayout {
  activePanel: PanelId | null;
  width: number;
  side: PanelSide;
}

export type PanelLayoutMap = Record<string, PanelLayout>;

export const DEFAULT_PANEL_WIDTH = 320;
export const MIN_PANEL_WIDTH = 240;
export const MAX_PANEL_WIDTH = 640;

const STORAGE_KEY = "yaah-panel-layout-v2";
const PANEL_IDS: PanelId[] = [
  "git",
  "files",
  "terminal",
  "browser",
  "sessions",
  "traces",
  "workflows",
  "supervision",
];

export function defaultPanelLayout(): PanelLayout {
  return { activePanel: null, width: DEFAULT_PANEL_WIDTH, side: "right" };
}

export function clampPanelWidth(width: number): number {
  if (!Number.isFinite(width)) return DEFAULT_PANEL_WIDTH;
  return Math.min(MAX_PANEL_WIDTH, Math.max(MIN_PANEL_WIDTH, Math.round(width)));
}

export function normalizePanelLayout(value: unknown): PanelLayout {
  if (typeof value !== "object" || value === null) {
    return defaultPanelLayout();
  }
  const record = value as Record<string, unknown>;
  const active =
    typeof record.activePanel === "string" && PANEL_IDS.includes(record.activePanel as PanelId)
      ? (record.activePanel as PanelId)
      : null;
  const width = typeof record.width === "number" ? clampPanelWidth(record.width) : DEFAULT_PANEL_WIDTH;
  const side = record.side === "left" ? "left" : "right";
  return { activePanel: active, width, side };
}

export function normalizePanelLayoutMap(value: unknown): PanelLayoutMap {
  if (typeof value !== "object" || value === null) return {};
  const out: PanelLayoutMap = {};
  for (const [key, entry] of Object.entries(value as Record<string, unknown>)) {
    if (typeof entry === "object" && entry !== null) {
      out[key] = normalizePanelLayout(entry);
    }
  }
  return out;
}

export function loadPanelLayouts(): PanelLayoutMap {
  if (typeof localStorage === "undefined") return {};
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    return normalizePanelLayoutMap(JSON.parse(raw));
  } catch {
    return {};
  }
}

export function savePanelLayouts(layouts: PanelLayoutMap): void {
  if (typeof localStorage === "undefined") return;
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(normalizePanelLayoutMap(layouts)));
  } catch {
    // Layout persistence is best-effort.
  }
}

export function getPanelLayout(layouts: PanelLayoutMap, workspaceKey: string): PanelLayout {
  return layouts[workspaceKey] ?? defaultPanelLayout();
}

export function setPanelLayout(
  layouts: PanelLayoutMap,
  workspaceKey: string,
  patch: Partial<PanelLayout>,
): PanelLayoutMap {
  const current = getPanelLayout(layouts, workspaceKey);
  return { ...layouts, [workspaceKey]: normalizePanelLayout({ ...current, ...patch }) };
}
