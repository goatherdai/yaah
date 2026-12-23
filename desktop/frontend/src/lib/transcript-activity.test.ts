import { describe, expect, it } from "vitest";
import type { ConversationItem } from "./conversation/reducer";
import {
  compactionActive,
  itemActive,
  thinkingActive,
  thinkingExpandedAtLevel,
  thinkingToggleLabel,
  toolActive,
} from "./transcript-activity";

const thinking = (text: string, thought = "weighing"): ConversationItem => ({
  kind: "assistant",
  id: "a1",
  text,
  thinking: thought,
});

describe("toolActive", () => {
  it("treats pending and in_progress as working, and every other status as settled", () => {
    expect(toolActive("pending")).toBe(true);
    expect(toolActive("in_progress")).toBe(true);
    expect(toolActive("completed")).toBe(false);
    expect(toolActive("failed")).toBe(false);
  });
});

describe("compactionActive", () => {
  it("settles on completed and failed only", () => {
    expect(compactionActive("in_progress")).toBe(true);
    expect(compactionActive("completed")).toBe(false);
    expect(compactionActive("failed")).toBe(false);
  });
});

describe("thinkingActive", () => {
  it("is live while the turn runs, the row is last, and no prose has landed", () => {
    expect(thinkingActive(thinking(""), true, true)).toBe(true);
  });

  it("seals as soon as the block's own text arrives", () => {
    expect(thinkingActive(thinking("the answer"), true, true)).toBe(false);
  });

  it("seals when the turn ends or a later row takes over", () => {
    expect(thinkingActive(thinking(""), false, true)).toBe(false);
    expect(thinkingActive(thinking(""), true, false)).toBe(false);
  });

  it("ignores rows with no reasoning at all", () => {
    expect(thinkingActive({ kind: "assistant", id: "a2", text: "hi", thinking: "" }, true, true)).toBe(false);
    expect(thinkingActive({ kind: "user", id: "u1", text: "hi" }, true, true)).toBe(false);
  });
});

describe("itemActive", () => {
  it("marks the streaming tail and any unfinished tool or compaction row", () => {
    expect(itemActive(thinking(""), true, true)).toBe(true);
    expect(
      itemActive(
        { kind: "tool", id: "t1", toolCallId: "tc1", title: "bash", status: "in_progress", content: [], locations: [] },
        true,
        true,
      ),
    ).toBe(true);
    expect(
      itemActive({ kind: "compaction", id: "c1", compactionId: "cmp", status: "in_progress", summary: [] }, true, true),
    ).toBe(true);
  });

  it("leaves settled rows and static items alone", () => {
    expect(itemActive(thinking("done"), false, true)).toBe(false);
    expect(
      itemActive(
        { kind: "tool", id: "t1", toolCallId: "tc1", title: "bash", status: "completed", content: [], locations: [] },
        true,
        true,
      ),
    ).toBe(false);
    expect(itemActive({ kind: "user", id: "u1", text: "hi" }, true, true)).toBe(false);
    expect(itemActive({ kind: "notice", id: "n1", text: "x" }, true, true)).toBe(false);
  });
});

describe("thinkingExpandedAtLevel", () => {
  it("mirrors the tool card: collapsed at Summary, open at Detail and Full", () => {
    expect(thinkingExpandedAtLevel(0)).toBe(false);
    expect(thinkingExpandedAtLevel(1)).toBe(false);
    expect(thinkingExpandedAtLevel(2)).toBe(true);
    expect(thinkingExpandedAtLevel(3)).toBe(true);
  });
});

describe("thinkingToggleLabel", () => {
  it("announces what the header control does", () => {
    expect(thinkingToggleLabel(true)).toBe("Collapse reasoning");
    expect(thinkingToggleLabel(false)).toBe("Expand reasoning");
  });
});
