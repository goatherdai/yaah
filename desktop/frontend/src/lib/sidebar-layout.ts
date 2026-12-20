// Sidebar collapse is a display preference shared across workspaces and
// sessions, persisted alongside the other layout preferences.

const STORAGE_KEY = "yaah-sidebar-open-v1";

export const DEFAULT_SIDEBAR_OPEN = true;

export function loadSidebarOpen(): boolean {
  if (typeof localStorage === "undefined") return DEFAULT_SIDEBAR_OPEN;
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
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
    localStorage.setItem(STORAGE_KEY, JSON.stringify(open));
  } catch {
    // Layout persistence is best-effort.
  }
}
