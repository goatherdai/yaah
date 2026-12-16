import type { ACPStreamEvent } from "../types/acp";

/**
 * Normalize the payload of a `yaah:stream:<workspaceId>` Wails event.
 * The Go bridge emits `{ method, params }` with params as a JSON string;
 * tolerate an object as well so mocked events stay easy to write in tests.
 */
export function parseStreamEvent(data: unknown): ACPStreamEvent | null {
  if (typeof data !== "object" || data === null) return null;
  const raw = data as Record<string, unknown>;
  if (typeof raw.method !== "string" || raw.method.length === 0) return null;
  const params =
    typeof raw.params === "string"
      ? raw.params
      : JSON.stringify(raw.params ?? null);
  return { method: raw.method, params };
}
