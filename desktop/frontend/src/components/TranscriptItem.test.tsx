// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import type { ConversationItem } from "../lib/conversation/reducer";
import { fallbackTheme } from "../lib/theme";
import { toolIconFor } from "../lib/tool-icons";
import { ThemeProvider } from "../state/theme";
import { TranscriptItem } from "./TranscriptItem";

afterEach(cleanup);

describe("TranscriptItem", () => {
  it("renders a user turn as text", () => {
    render(<TranscriptItem item={{ kind: "user", id: "u1", text: "hello there" }} level={1} />);
    expect(screen.getByText("hello there")).toBeTruthy();
  });

  it("labels a delivered steer or follow-up, and leaves an ordinary prompt unlabelled", () => {
    render(<TranscriptItem item={{ kind: "user", id: "u2", text: "focus on tests", channel: "steer" }} level={1} />);
    expect(screen.getByText("focus on tests")).toBeTruthy();
    expect(screen.getByText("Steer")).toBeTruthy();
    expect(screen.queryByText("Follow-up")).toBeNull();
    cleanup();
    render(
      <TranscriptItem item={{ kind: "user", id: "u3", text: "and then the docs", channel: "followup" }} level={1} />,
    );
    expect(screen.getByText("Follow-up")).toBeTruthy();
    cleanup();
    render(<TranscriptItem item={{ kind: "user", id: "u4", text: "a plain prompt" }} level={1} />);
    expect(screen.queryByText("Steer")).toBeNull();
    expect(screen.queryByText("Follow-up")).toBeNull();
  });

  it("renders a compaction card with status, a part-count meta, and a collapsible summary", () => {
    render(
      <TranscriptItem
        item={{
          kind: "compaction",
          id: "c1",
          compactionId: "comp-1",
          status: "completed",
          summary: ["kept the plan", "kept the failing test", "kept the next step"],
        }}
        level={1}
      />,
    );
    expect(screen.getByText("Context compaction")).toBeTruthy();
    expect(screen.getByRole("img", { name: "completed" })).toBeTruthy();
    // The header carries the deterministic part count even while collapsed.
    expect(screen.getByText("3 parts")).toBeTruthy();
    // Collapsed below Full: the summary waits behind the header toggle.
    expect(screen.queryByText(/kept the plan/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Expand compaction" }));
    expect(screen.getByText(/kept the plan/)).toBeTruthy();
  });

  it("shows a status glyph per compaction outcome", () => {
    const compaction = (status: string): ConversationItem => ({
      kind: "compaction",
      id: "c1",
      compactionId: "comp-1",
      status,
      summary: [],
    });

    const completed = render(<TranscriptItem item={compaction("completed")} level={1} />);
    expect(screen.getByRole("img", { name: "completed" }).className).toContain("text-status-success");
    completed.unmount();

    const failed = render(<TranscriptItem item={compaction("failed")} level={1} />);
    expect(screen.getByRole("img", { name: "failed" }).className).toContain("text-status-danger");
    failed.unmount();

    render(<TranscriptItem item={compaction("in_progress")} level={1} />);
    expect(screen.getByTestId("activity-spinner")).toBeTruthy();
    expect(screen.queryByRole("img")).toBeNull();
  });

  it("renders a notice as a plain line", () => {
    render(<TranscriptItem item={{ kind: "notice", id: "n1", text: "Watch fired while idle: ci green" }} level={1} />);
    expect(screen.getByText("Watch fired while idle: ci green")).toBeTruthy();
  });

  it("renders assistant markdown and thinking", () => {
    render(
      <TranscriptItem
        item={{ kind: "assistant", id: "a1", text: "use **bold** text", thinking: "considering" }}
        level={2}
      />,
    );
    expect(screen.getByText("considering")).toBeTruthy();
    expect(screen.getByText("bold")).toBeTruthy();
  });

  it("renders thinking as a sibling of the yaah output card, not nested inside it", () => {
    render(
      <TranscriptItem item={{ kind: "assistant", id: "a1", text: "answer", thinking: "considering" }} level={2} />,
    );
    const card = screen.getByTestId("assistant-card");
    expect(within(card).queryByTestId("thinking-block")).toBeNull();
    expect(screen.getByTestId("thinking-block")).toBeTruthy();
  });

  it("does not render an empty yaah card while only thinking has streamed", () => {
    render(
      <TranscriptItem
        item={{ kind: "assistant", id: "a1", text: "", thinking: "still reasoning" }}
        level={2}
        streaming
        isLast
      />,
    );
    expect(screen.getByTestId("thinking-block")).toBeTruthy();
    expect(screen.queryByTestId("assistant-card")).toBeNull();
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
    render(<TranscriptItem item={item} level={1} />);

    expect(screen.queryByText("output line")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /bash/ }));
    expect(screen.getByText("output line")).toBeTruthy();
  });

  it("shows the same collapse chevron on tool and thinking headers", () => {
    const tool: ConversationItem = {
      kind: "tool",
      id: "t1",
      toolCallId: "tc1",
      title: "bash",
      status: "completed",
      content: [],
      locations: [],
    };
    const hasChevron = (el: HTMLElement, open: boolean) =>
      [...el.querySelectorAll("svg")].some((s) =>
        (s.getAttribute("class") ?? "").includes(open ? "chevron-down" : "chevron-right"),
      );

    const { unmount } = render(<TranscriptItem item={tool} level={1} />);
    const toolHeader = screen.getByRole("button", { name: /bash/ });
    expect(hasChevron(toolHeader, false)).toBe(true);
    fireEvent.click(toolHeader);
    expect(hasChevron(toolHeader, true)).toBe(true);
    unmount();

    render(<TranscriptItem item={{ kind: "assistant", id: "a2", text: "answer", thinking: "line" }} level={1} />);
    expect(hasChevron(screen.getByRole("button", { name: "Expand reasoning" }), false)).toBe(true);
  });

  it("keeps a diff tool card collapsed at Summary and opens it on click", () => {
    const item: ConversationItem = {
      kind: "tool",
      id: "t2",
      toolCallId: "tc2",
      title: "edit",
      status: "completed",
      content: [{ type: "diff", path: "/repo/a.ts", oldText: "a", newText: "b" }],
      locations: [],
    };
    render(<TranscriptItem item={item} level={1} />);
    expect(screen.queryByText("/repo/a.ts")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /edit/ }));
    expect(screen.getByText("/repo/a.ts")).toBeTruthy();
  });

  it("hides a tool card's location line until the card is expanded", () => {
    const item: ConversationItem = {
      kind: "tool",
      id: "t3",
      toolCallId: "tc3",
      title: "edit",
      status: "completed",
      content: [{ type: "diff", path: "/repo/a.ts", oldText: "a", newText: "b" }],
      locations: [{ path: "/repo/b.ts" }],
    };
    render(<TranscriptItem item={item} level={1} />);
    expect(screen.queryByText("/repo/b.ts")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /edit/ }));
    expect(screen.getByText("/repo/b.ts")).toBeTruthy();
  });

  it("hides thinking entirely at Output", () => {
    const item: ConversationItem = { kind: "assistant", id: "a2", text: "answer", thinking: "line one." };
    render(<TranscriptItem item={item} level={0} />);
    expect(screen.queryByText(/line one/)).toBeNull();
    expect(screen.queryByTestId("thinking-block")).toBeNull();
  });

  it("defaults the thinking block collapsed to a stub at Summary", () => {
    const thinking = "line one." + String.fromCharCode(10) + "line two.";
    render(<TranscriptItem item={{ kind: "assistant", id: "a2", text: "answer", thinking }} level={1} />);
    // The header says thinking happened, and how long it was, without painting it.
    expect(screen.getByText("Reasoning")).toBeTruthy();
    expect(screen.getByText(/2 lines/)).toBeTruthy();
    expect(screen.queryByText(/line one/)).toBeNull();
    expect(screen.getByRole("button", { name: "Expand reasoning" }).getAttribute("aria-expanded")).toBe("false");
  });

  it("defaults the thinking block expanded at Detail and Full", () => {
    const thinking = "line one." + String.fromCharCode(10) + "line two.";
    for (const level of [2, 3] as const) {
      const { unmount } = render(
        <TranscriptItem item={{ kind: "assistant", id: "a2", text: "answer", thinking }} level={level} />,
      );
      expect(screen.getByText(/line one/)).toBeTruthy();
      expect(screen.getByRole("button", { name: "Collapse reasoning" }).getAttribute("aria-expanded")).toBe("true");
      unmount();
    }
  });

  it("expands a Summary stub on click, independent of the zoom level", () => {
    const thinking = "line one." + String.fromCharCode(10) + "line two.";
    render(<TranscriptItem item={{ kind: "assistant", id: "a2", text: "answer", thinking }} level={1} />);

    fireEvent.click(screen.getByRole("button", { name: "Expand reasoning" }));
    // The full body paints even at Summary: the rung sets the default, not a ceiling.
    expect(screen.getByText(/line one/)).toBeTruthy();
    expect(screen.getByTestId("thinking-body")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Collapse reasoning" }));
    expect(screen.queryByText(/line one/)).toBeNull();
  });

  it("keeps an expanded block open while new chunks re-render the row", () => {
    const item = (thinking: string): ConversationItem => ({ kind: "assistant", id: "a2", text: "", thinking });
    const { rerender } = render(<TranscriptItem item={item("first thought")} level={1} />);
    fireEvent.click(screen.getByRole("button", { name: "Expand reasoning" }));

    // A streamed chunk is a new item object with the same id: the toggle must survive it.
    rerender(<TranscriptItem item={item("first thought and more")} level={1} />);
    expect(screen.getByText(/first thought and more/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Collapse reasoning" })).toBeTruthy();
  });

  it("shows a spinner while thinking streams and a check once sealed", () => {
    const thinking = "weighing options";
    const item: ConversationItem = { kind: "assistant", id: "a2", text: "", thinking };
    const { unmount } = render(<TranscriptItem item={item} level={2} streaming isLast />);
    const live = screen.getByTestId("thinking-block");
    expect(within(live).getByTestId("activity-spinner")).toBeTruthy();
    expect(within(live).queryByRole("img")).toBeNull();
    unmount();

    // Sealed: the turn ended (or prose landed), so the spinner gives way to a green check.
    render(<TranscriptItem item={item} level={2} streaming={false} isLast />);
    const sealed = screen.getByTestId("thinking-block");
    expect(within(sealed).queryByTestId("activity-spinner")).toBeNull();
    expect(within(sealed).getByRole("img", { name: "completed" })).toBeTruthy();
  });

  it("renders the reasoning body as markdown", () => {
    const item: ConversationItem = { kind: "assistant", id: "a2", text: "answer", thinking: "**careful** plan" };
    render(<TranscriptItem item={item} level={2} />);
    expect(screen.getByText("careful").tagName).toBe("STRONG");
  });

  it("shows the assistant activity spinner only while streaming on the last row", () => {
    const item: ConversationItem = { kind: "assistant", id: "a2", text: "partial", thinking: "" };
    const { unmount } = render(<TranscriptItem item={item} level={1} streaming isLast />);
    expect(screen.getByLabelText("Responding")).toBeTruthy();
    unmount();

    // A finished turn, or a row that is no longer the tail, is quiet.
    const { unmount: unmountIdle } = render(<TranscriptItem item={item} level={1} streaming={false} isLast />);
    expect(screen.queryByLabelText("Responding")).toBeNull();
    unmountIdle();

    render(<TranscriptItem item={item} level={1} streaming isLast={false} />);
    expect(screen.queryByLabelText("Responding")).toBeNull();
  });

  it("labels a tool card by its tool name and shows a one-line summary as meta", () => {
    // No ACP name: the label comes from the title's prefix, and the rest of
    // the title becomes the meta instead of painting raw JSON in the header.
    const bash: ConversationItem = {
      kind: "tool",
      id: "t10",
      toolCallId: "tc10",
      title: "bash: go test",
      status: "completed",
      content: [],
      locations: [],
      rawInput: { command: "go test" },
    };
    const { unmount } = render(<TranscriptItem item={bash} level={1} />);
    expect(screen.getByText("bash")).toBeTruthy();
    expect(screen.getByText("ran go test")).toBeTruthy();
    unmount();

    // With a name and args, the meta is derived from the call itself.
    const read: ConversationItem = {
      kind: "tool",
      id: "t11",
      toolCallId: "tc11",
      name: "read",
      title: 'read: {"filePath":"/repo/a.ts","offset":12}',
      status: "completed",
      content: [{ type: "content", content: { type: "text", text: "one\ntwo\nthree\nfour" } }],
      locations: [],
      rawInput: { filePath: "/repo/a.ts" },
    };
    render(<TranscriptItem item={read} level={1} />);
    expect(screen.getByText("read")).toBeTruthy();
    expect(screen.getByText("read /repo/a.ts · 4 lines")).toBeTruthy();
    expect(screen.queryByText(/filePath/)).toBeNull();
  });

  it("shows a spinner only while the turn streams a running tool row", () => {
    const running: ConversationItem = {
      kind: "tool",
      id: "t9",
      toolCallId: "tc9",
      title: "bash: go test",
      status: "in_progress",
      content: [],
      locations: [],
      rawInput: { command: "go test" },
    };
    const { unmount } = render(<TranscriptItem item={running} level={1} streaming isLast />);
    expect(screen.getByTestId("activity-spinner")).toBeTruthy();
    expect(screen.getByText("running go test")).toBeTruthy();
    expect(screen.queryByRole("img")).toBeNull();
    unmount();

    render(<TranscriptItem item={{ ...running, status: "completed" }} level={1} streaming isLast />);
    expect(screen.queryByTestId("activity-spinner")).toBeNull();
    expect(screen.getByRole("img", { name: "completed" })).toBeTruthy();
    expect(screen.getByText("ran go test")).toBeTruthy();
  });

  it("seals a tool spinner when the turn ends but keeps its running summary", () => {
    const sealed: ConversationItem = {
      kind: "tool",
      id: "t9",
      toolCallId: "tc9",
      title: "bash: go test",
      status: "in_progress",
      content: [],
      locations: [],
      rawInput: { command: "go test" },
    };
    render(<TranscriptItem item={sealed} level={1} streaming={false} isLast />);
    expect(screen.queryByTestId("activity-spinner")).toBeNull();
    expect(screen.queryByRole("img")).toBeNull();
    expect(screen.getByText("running go test")).toBeTruthy();
  });

  it("shows running and completed read/write summaries from the descriptor", () => {
    const read: ConversationItem = {
      kind: "tool",
      id: "t11",
      toolCallId: "tc11",
      name: "read",
      title: "read /repo/a.ts",
      status: "in_progress",
      content: [],
      locations: [],
      rawInput: { filePath: "/repo/a.ts" },
    };
    const { rerender, unmount } = render(<TranscriptItem item={read} level={1} streaming isLast />);
    expect(screen.getByText("reading /repo/a.ts")).toBeTruthy();
    rerender(
      <TranscriptItem
        item={{
          ...read,
          status: "completed",
          content: [{ type: "content", content: { type: "text", text: "one\ntwo\nthree\nfour" } }],
        }}
        level={1}
        streaming
        isLast
      />,
    );
    expect(screen.getByText("read /repo/a.ts · 4 lines")).toBeTruthy();
    unmount();

    const write: ConversationItem = {
      kind: "tool",
      id: "t12",
      toolCallId: "tc12",
      name: "write",
      title: "write /repo/b.ts",
      status: "in_progress",
      content: [],
      locations: [],
      rawInput: { filePath: "/repo/b.ts", content: "a\nb\nc\n" },
    };
    const { rerender: rerenderWrite } = render(<TranscriptItem item={write} level={1} streaming isLast />);
    expect(screen.getByText("writing /repo/b.ts")).toBeTruthy();
    rerenderWrite(<TranscriptItem item={{ ...write, status: "completed" }} level={1} streaming isLast />);
    expect(screen.getByText("wrote /repo/b.ts · 3 lines")).toBeTruthy();
  });

  it("gives different tools different icons", () => {
    const row = (title: string): ConversationItem => ({
      kind: "tool",
      id: "t1",
      toolCallId: "tc1",
      title,
      status: "completed",
      content: [],
      locations: [],
    });
    const iconClass = (title: string) => {
      const { container, unmount } = render(<TranscriptItem item={row(title)} level={1} />);
      const svg = container.querySelector("svg");
      const cls = svg?.getAttribute("class") ?? "";
      unmount();
      return cls;
    };

    // The row's glyph is the lucide component the mapping chooses: lucide
    // stamps the component's own name into the class list, so two tools must
    // not paint the same glyph.
    expect(toolIconFor(row("bash: ls"))).toBe("terminal");
    expect(toolIconFor(row("read /repo/a.ts"))).toBe("file-search");
    const bashClass = iconClass("bash: ls");
    const readClass = iconClass("read /repo/a.ts");
    expect(readClass).not.toBe(bashClass);
    expect(bashClass).toContain("lucide-square-terminal");
    expect(readClass).toContain("lucide-file-search");
  });

  it("colors a tool icon from the theme's tool_colors", () => {
    const theme = { ...fallbackTheme, toolColors: { bash: "#31748f" } };
    const item: ConversationItem = {
      kind: "tool",
      id: "t1",
      toolCallId: "tc1",
      title: "bash: go test",
      status: "completed",
      content: [],
      locations: [],
    };
    const { container } = render(
      <ThemeProvider theme={theme}>
        <TranscriptItem item={item} level={1} />
      </ThemeProvider>,
    );
    const color = container.querySelector("svg")?.style.color ?? "";
    expect(color).toMatch(/31748f|49, 116, 143/i);
  });

  it("opens tool cards by default at the Full rung and collapses them below", () => {
    const item: ConversationItem = {
      kind: "tool",
      id: "t3",
      toolCallId: "tc3",
      title: "bash",
      status: "completed",
      content: [{ type: "content", content: { type: "text", text: "full output" } }],
      locations: [],
    };
    const { unmount } = render(<TranscriptItem item={item} level={3} />);
    expect(screen.getByText("full output")).toBeTruthy();
    unmount();

    render(<TranscriptItem item={item} level={1} />);
    expect(screen.queryByText("full output")).toBeNull();
  });
});
