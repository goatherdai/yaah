export type PanelId = "info" | "tasks" | "terminal" | "browser";

export interface PanelLayout {
  activePanel: PanelId | null;
  width: number;
}

export type PanelLayoutMap = Record<string, PanelLayout>;

export const DEFAULT_PANEL_WIDTH = 400;
export const MIN_PANEL_WIDTH = 320;
export const MAX_PANEL_WIDTH = 720;

const STORAGE_KEY = "yaah-panel-layout-v3";
// Retired ids (git, files, sessions, traces, workflows, supervision) are left
// out on purpose: a persisted layout that names one normalizes to a closed panel.
const PANEL_IDS: PanelId[] = ["info", "tasks", "terminal", "browser"];

export function defaultPanelLayout(): PanelLayout {
  return { activePanel: null, width: DEFAULT_PANEL_WIDTH };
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
  return { activePanel: active, width };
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
