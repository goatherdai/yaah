import { afterEach, describe, expect, it, vi } from "vitest";
import { DEFAULT_SIDEBAR_OPEN, loadSidebarOpen, saveSidebarOpen } from "./sidebar-layout";

// The node test env has no localStorage (Node requires --localstorage-file),
// so the round-trip runs against an in-memory stub, and the plain-env cases
// assert the same degradation the browser-less path guarantees.
function stubStorage(initial?: Record<string, string>) {
  const store = new Map<string, string>(Object.entries(initial ?? {}));
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => (store.has(key) ? store.get(key)! : null),
    setItem: (key: string, value: string) => void store.set(key, value),
    removeItem: (key: string) => void store.delete(key),
    clear: () => store.clear(),
  });
  return store;
}

describe("sidebar collapse persistence", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("defaults to open", () => {
    stubStorage();
    expect(DEFAULT_SIDEBAR_OPEN).toBe(true);
    expect(loadSidebarOpen()).toBe(true);
  });

  it("round-trips the collapsed state", () => {
    stubStorage();
    saveSidebarOpen(false);
    expect(loadSidebarOpen()).toBe(false);
    saveSidebarOpen(true);
    expect(loadSidebarOpen()).toBe(true);
  });

  it("falls back to open on corrupt values", () => {
    stubStorage({ "yaah-sidebar-open-v1": "{not json" });
    expect(loadSidebarOpen()).toBe(true);
    stubStorage({ "yaah-sidebar-open-v1": '"definitely"' });
    expect(loadSidebarOpen()).toBe(true);
  });

  it("degrades to the default when storage is unavailable (node test env)", () => {
    expect(loadSidebarOpen()).toBe(DEFAULT_SIDEBAR_OPEN);
    expect(() => saveSidebarOpen(false)).not.toThrow();
    expect(loadSidebarOpen()).toBe(DEFAULT_SIDEBAR_OPEN);
  });
});
