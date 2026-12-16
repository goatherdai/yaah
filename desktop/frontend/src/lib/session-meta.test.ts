import { describe, expect, it } from "vitest";
import {
  clearSessionMeta,
  groupSessions,
  sessionDisplayName,
  updateSessionMeta,
  type SessionMetaMap,
} from "./session-meta";

describe("session meta", () => {
  it("updates, cleans up empty entries, and clears", () => {
    let meta: SessionMetaMap = {};
    meta = updateSessionMeta(meta, "s1", { pinned: true });
    meta = updateSessionMeta(meta, "s1", { label: "  My chat  " });
    expect(meta.s1).toEqual({ pinned: true, label: "My chat" });

    meta = updateSessionMeta(meta, "s1", { pinned: false, label: "" });
    expect(meta.s1).toBeUndefined();
    expect("s1" in meta).toBe(false);

    meta = updateSessionMeta(meta, "s2", { archived: true });
    expect(clearSessionMeta(meta, "s2")).toEqual({});
  });

  it("prefers the label override for display names", () => {
    const meta = updateSessionMeta({}, "s1", { label: "Renamed" });
    expect(sessionDisplayName({ sessionId: "s1", title: "Original" }, meta)).toBe("Renamed");
    expect(sessionDisplayName({ sessionId: "s2", title: "Original" }, meta)).toBe("Original");
    expect(sessionDisplayName({ sessionId: "s3" }, meta)).toBe("s3");
  });

  it("groups into pinned, active and archived with search filtering", () => {
    let meta: SessionMetaMap = {};
    meta = updateSessionMeta(meta, "s2", { pinned: true });
    meta = updateSessionMeta(meta, "s3", { archived: true });
    const sessions = [
      { sessionId: "s1", title: "Alpha" },
      { sessionId: "s2", title: "Beta" },
      { sessionId: "s3", title: "Gamma" },
    ];
    const all = groupSessions(sessions, meta, "");
    expect(all.pinned.map((s) => s.sessionId)).toEqual(["s2"]);
    expect(all.active.map((s) => s.sessionId)).toEqual(["s1"]);
    expect(all.archived.map((s) => s.sessionId)).toEqual(["s3"]);

    const filtered = groupSessions(sessions, meta, "gam");
    expect(filtered.pinned).toHaveLength(0);
    expect(filtered.active).toHaveLength(0);
    expect(filtered.archived.map((s) => s.sessionId)).toEqual(["s3"]);
  });
});
