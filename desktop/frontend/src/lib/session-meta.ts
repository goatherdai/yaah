export interface SessionMeta {
  pinned?: boolean;
  archived?: boolean;
  label?: string;
}

export type SessionMetaMap = Record<string, SessionMeta>;

export interface SessionLike {
  sessionId: string;
  title?: string;
}

const STORAGE_KEY = "yaah-session-meta-v1";

export function loadSessionMeta(): SessionMetaMap {
  if (typeof localStorage === "undefined") return {};
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    return typeof parsed === "object" && parsed !== null ? (parsed as SessionMetaMap) : {};
  } catch {
    return {};
  }
}

export function saveSessionMeta(map: SessionMetaMap): void {
  if (typeof localStorage === "undefined") return;
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(map));
  } catch {
    // Storage can be unavailable/quota-full; metadata is best-effort.
  }
}

export function updateSessionMeta(
  map: SessionMetaMap,
  sessionId: string,
  patch: Partial<SessionMeta>,
): SessionMetaMap {
  const merged = { ...(map[sessionId] ?? {}), ...patch };
  const cleaned: SessionMeta = {};
  if (merged.pinned) cleaned.pinned = true;
  if (merged.archived) cleaned.archived = true;
  if (merged.label && merged.label.trim()) cleaned.label = merged.label.trim();
  const next = { ...map };
  if (!cleaned.pinned && !cleaned.archived && !cleaned.label) {
    delete next[sessionId];
  } else {
    next[sessionId] = cleaned;
  }
  return next;
}

export function clearSessionMeta(map: SessionMetaMap, sessionId: string): SessionMetaMap {
  if (!(sessionId in map)) return map;
  const next = { ...map };
  delete next[sessionId];
  return next;
}

export function sessionDisplayName(session: SessionLike, meta: SessionMetaMap): string {
  const label = meta[session.sessionId]?.label;
  if (label) return label;
  return session.title || session.sessionId;
}

export function groupSessions<T extends SessionLike>(
  sessions: T[],
  meta: SessionMetaMap,
  query: string,
): { pinned: T[]; active: T[]; archived: T[] } {
  const q = query.trim().toLowerCase();
  const pinned: T[] = [];
  const active: T[] = [];
  const archived: T[] = [];
  for (const session of sessions) {
    const m = meta[session.sessionId] ?? {};
    const name = sessionDisplayName(session, meta);
    if (q && !name.toLowerCase().includes(q) && !session.sessionId.toLowerCase().includes(q)) continue;
    if (m.archived) archived.push(session);
    else if (m.pinned) pinned.push(session);
    else active.push(session);
  }
  return { pinned, active, archived };
}
