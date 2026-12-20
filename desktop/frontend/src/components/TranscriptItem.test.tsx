// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ConversationItem } from "../lib/conversation/reducer";
import { TranscriptItem } from "./TranscriptItem";

afterEach(cleanup);

describe("TranscriptItem", () => {
  it("renders a user turn as text", () => {
    render(<TranscriptItem item={{ kind: "user", id: "u1", text: "hello there" }} />);
    expect(screen.getByText("hello there")).toBeTruthy();
  });

  it("renders a compaction card with status and summary", () => {
    render(
      <TranscriptItem
        item={{
          kind: "compaction",
          id: "c1",
          compactionId: "comp-1",
          status: "completed",
          summary: ["kept the plan and the failing test"],
        }}
      />,
    );
    expect(screen.getByText("Context compaction")).toBeTruthy();
    expect(screen.getByText("completed")).toBeTruthy();
    expect(screen.getByText(/kept the plan/)).toBeTruthy();
  });

  it("renders a notice as a plain line", () => {
    render(<TranscriptItem item={{ kind: "notice", id: "n1", text: "Watch fired while idle: ci green" }} />);
    expect(screen.getByText("Watch fired while idle: ci green")).toBeTruthy();
  });

  it("renders assistant markdown and thinking", () => {
    render(
      <TranscriptItem item={{ kind: "assistant", id: "a1", text: "use **bold** text", thinking: "considering" }} />,
    );
    expect(screen.getByText("considering")).toBeTruthy();
    expect(screen.getByText("bold")).toBeTruthy();
  });

  it("keeps a tool card collapsed until its header is clicked", () => {
    const item = {
      kind: "tool" as const,
      id: "t1",
      toolCallId: "tc1",
      title: "bash",
      status: "completed",
      content: [{ type: "content", content: { type: "text", text: "output line" } }],
      locations: [],
      rawInput: { cmd: "ls" },
    };
    render(<TranscriptItem item={item} />);

    expect(screen.queryByText("output line")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /bash/ }));
    expect(screen.getByText("output line")).toBeTruthy();
  });

  it("opens a tool card that carries a diff", () => {
    const item: ConversationItem = {
      kind: "tool",
      id: "t2",
      toolCallId: "tc2",
      title: "edit",
      status: "completed",
      content: [{ type: "diff", path: "/repo/a.ts", oldText: "a", newText: "b" }],
      locations: [],
    };
    render(<TranscriptItem item={item} />);
    expect(screen.getByText("/repo/a.ts")).toBeTruthy();
  });

  it("renders plan entries with completion marks", () => {
    render(
      <TranscriptItem
        item={{
          kind: "plan",
          id: "p1",
          entries: [
            { content: "first", status: "completed" },
            { content: "second", status: "pending" },
          ],
        }}
      />,
    );
    const done = screen.getByText(/first/);
    const pending = screen.getByText(/second/);
    expect(done.textContent).toBe("✓ first");
    expect(pending.textContent).toBe("○ second");
  });
});
