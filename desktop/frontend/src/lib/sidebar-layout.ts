// Sidebar collapse and width are display preferences shared across
// workspaces and sessions, persisted alongside the other layout preferences.

const OPEN_STORAGE_KEY = "yaah-sidebar-open-v1";
const WIDTH_STORAGE_KEY = "yaah-sidebar-width-v1";

export const DEFAULT_SIDEBAR_OPEN = true;
export const DEFAULT_SIDEBAR_WIDTH = 288;
export const MIN_SIDEBAR_WIDTH = 224;
export const MAX_SIDEBAR_WIDTH = 480;

export function clampSidebarWidth(width: number): number {
  if (!Number.isFinite(width)) return DEFAULT_SIDEBAR_WIDTH;
  return Math.min(MAX_SIDEBAR_WIDTH, Math.max(MIN_SIDEBAR_WIDTH, Math.round(width)));
}

export function loadSidebarOpen(): boolean {
  if (typeof localStorage === "undefined") return DEFAULT_SIDEBAR_OPEN;
  try {
    const raw = localStorage.getItem(OPEN_STORAGE_KEY);
    if (raw === null) return DEFAULT_SIDEBAR_OPEN;
    // Only a persisted boolean counts; anything else (legacy or corrupt
    // values) falls back to the default rather than collapsing the sidebar.
    const parsed = JSON.parse(raw);
    return typeof parsed === "boolean" ? parsed : DEFAULT_SIDEBAR_OPEN;
  } catch {
    return DEFAULT_SIDEBAR_OPEN;
  }
}

export function saveSidebarOpen(open: boolean): void {
  if (typeof localStorage === "undefined") return;
  try {
    localStorage.setItem(OPEN_STORAGE_KEY, JSON.stringify(open));
  } catch {
    // Layout persistence is best-effort.
  }
}

export function loadSidebarWidth(): number {
  if (typeof localStorage === "undefined") return DEFAULT_SIDEBAR_WIDTH;
  try {
    const raw = localStorage.getItem(WIDTH_STORAGE_KEY);
    if (raw === null) return DEFAULT_SIDEBAR_WIDTH;
    const parsed = JSON.parse(raw);
    return typeof parsed === "number" ? clampSidebarWidth(parsed) : DEFAULT_SIDEBAR_WIDTH;
  } catch {
    return DEFAULT_SIDEBAR_WIDTH;
  }
}

export function saveSidebarWidth(width: number): void {
  if (typeof localStorage === "undefined") return;
  try {
    localStorage.setItem(WIDTH_STORAGE_KEY, JSON.stringify(clampSidebarWidth(width)));
  } catch {
    // Layout persistence is best-effort.
  }
}
