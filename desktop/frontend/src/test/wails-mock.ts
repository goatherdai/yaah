// Browser test double for @wailsio/runtime, aliased in Vite's test mode.
// E2E tests drive the real React app through this mock instead of Wails.
type EventHandler = (event: { data: unknown }) => void;
type MethodHandler = (...args: unknown[]) => unknown;

const listeners = new Map<string, Set<EventHandler>>();
const methods = new Map<string, MethodHandler>();
const calls: Array<{ method: string; args: unknown[] }> = [];

export const Call = {
  async ByName(name: string, ...args: unknown[]) {
    calls.push({ method: name, args });
    const handler = methods.get(name);
    if (!handler) throw new Error(`no mock handler for ${name}`);
    return await handler(...args);
  },
};

export const Events = {
  On(name: string, callback: EventHandler) {
    const set = listeners.get(name) ?? new Set<EventHandler>();
    set.add(callback);
    listeners.set(name, set);
    return () => {
      set.delete(callback);
    };
  },
};

declare global {
  interface Window {
    __yaahTest?: {
      on(method: string, handler: MethodHandler): void;
      clearHandlers(): void;
      emit(name: string, data: unknown): void;
      calls: Array<{ method: string; args: unknown[] }>;
    };
  }
}

if (typeof window !== "undefined") {
  window.__yaahTest = {
    on(method, handler) {
      methods.set(method, handler);
    },
    clearHandlers() {
      methods.clear();
      calls.length = 0;
    },
    emit(name, data) {
      for (const callback of listeners.get(name) ?? []) {
        callback({ data });
      }
    },
    calls,
  };
}
