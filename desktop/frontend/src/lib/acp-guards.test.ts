import { describe, expect, it } from "vitest";
import {
  decodeSessionUpdate,
  isACPContentBlock,
  isDiffContent,
  isKnownSessionUpdate,
  isTextContent,
} from "./acp-guards";

describe("ACP content guards", () => {
  it("narrows text content to its text field", () => {
    const block: unknown = { type: "text", text: "hello" };
    expect(isTextContent(block)).toBe(true);
    if (isTextContent(block)) expect(block.text).toBe("hello");
  });

  it("accepts ACP diff blocks with path/newText and rejects text shapes", () => {
    const diff: unknown = { type: "diff", path: "/repo/a.ts", oldText: null, newText: "x" };
    expect(isDiffContent(diff)).toBe(true);
    if (isDiffContent(diff)) {
      expect(diff.path).toBe("/repo/a.ts");
      expect(diff.newText).toBe("x");
    }
    expect(isDiffContent({ type: "diff", text: "legacy" })).toBe(false);
    expect(isACPContentBlock({ type: "image" })).toBe(false);
  });
});

describe("ACP session updates", () => {
  it("narrows a known variant", () => {
    const update = decodeSessionUpdate({
      sessionUpdate: "agent_message_chunk",
      content: { type: "text", text: "hi" },
    });
    if (update.sessionUpdate === "agent_message_chunk" && "content" in update) {
      expect(isTextContent(update.content)).toBe(true);
    } else {
      throw new Error("expected agent_message_chunk");
    }
  });

  it("treats the compaction card variants as known", () => {
    expect(
      isKnownSessionUpdate({ sessionUpdate: "compaction_update", compactionId: "c1", status: "in_progress" }),
    ).toBe(true);
    expect(
      isKnownSessionUpdate({
        sessionUpdate: "compaction_summary_chunk",
        compactionId: "c1",
        content: { type: "text", text: "summary" },
      }),
    ).toBe(true);
  });

  it("keeps unknown variants separate", () => {
    const raw = { sessionUpdate: "future_variant", payload: 1 };
    expect(isKnownSessionUpdate(raw)).toBe(false);
    const decoded = decodeSessionUpdate(raw);
    expect(decoded.sessionUpdate).toBe("future_variant");
    expect(isKnownSessionUpdate(decoded)).toBe(false);
  });
});
