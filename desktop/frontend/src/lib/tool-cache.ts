// ACP session/load replay sends tool_call records (with rawInput) but
// intentionally omits tool results. Cache live tool outputs per session so a
// reloaded desktop conversation can still show them; fall back to rawInput
// for sessions whose tools ran in another client.
interface CachedToolOutput {
  content: unknown[];
  locations?: unknown[];
  status?: string;
}

type ToolCache = Record<string, Record<string, CachedToolOutput>>;

const STORAGE_KEY = "yaah-tool-outputs-v1";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function loadCache(): ToolCache {
  if (typeof localStorage === "undefined") return {};
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    return isRecord(parsed) ? (parsed as ToolCache) : {};
  } catch {
    return {};
  }
}

function saveCache(cache: ToolCache): void {
  if (typeof localStorage === "undefined") return;
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(cache));
  } catch {
    // Quota/storage failures are best-effort: the UI still has rawInput.
  }
}

export function getCachedToolOutput(sessionId: string, toolCallId: string): CachedToolOutput | undefined {
  return loadCache()[sessionId]?.[toolCallId];
}

export function cacheToolOutput(sessionId: string, update: unknown): void {
  if (!isRecord(update) || update.sessionUpdate !== "tool_call_update") return;
  if (typeof update.toolCallId !== "string" || !Array.isArray(update.content) || update.content.length === 0) return;
  const cache = loadCache();
  const session = cache[sessionId] ?? {};
  session[update.toolCallId] = {
    content: update.content,
    ...(Array.isArray(update.locations) ? { locations: update.locations } : {}),
    ...(typeof update.status === "string" ? { status: update.status } : {}),
  };
  cache[sessionId] = session;
  saveCache(cache);
}

export function mergeCachedToolOutput(sessionId: string, update: unknown): unknown {
  if (!isRecord(update) || update.sessionUpdate !== "tool_call") return update;
  if (typeof update.toolCallId !== "string") return update;
  if (Array.isArray(update.content) && update.content.length > 0) return update;
  const cached = getCachedToolOutput(sessionId, update.toolCallId);
  if (!cached) return update;
  return {
    ...update,
    content: cached.content,
    locations: cached.locations ?? update.locations,
    status: cached.status ?? update.status,
  };
}

export function clearCachedToolOutputs(sessionId: string): void {
  const cache = loadCache();
  if (!(sessionId in cache)) return;
  delete cache[sessionId];
  saveCache(cache);
}
