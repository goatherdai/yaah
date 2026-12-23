// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { Theme } from "@radix-ui/themes";
import { initialConversationState } from "../lib/conversation/reducer";
import { AgentActivityLine } from "./AgentActivityLine";

const useConversation = vi.fn();
vi.mock("../state/workbench", () => ({
  useConversation: () => useConversation(),
}));

afterEach(() => {
  cleanup();
  useConversation.mockReset();
});

describe("AgentActivityLine", () => {
  it("reserves one line but has no status while idle", () => {
    useConversation.mockReturnValue({ conversation: initialConversationState, busy: false });
    const { container } = render(<AgentActivityLine />);
    expect(screen.getByTestId("agent-activity").className).toContain("h-7");
    expect(screen.queryByRole("status")).toBeNull();
    expect(container.textContent).toBe("");
  });

  it("renders only the indicator and current activity name", () => {
    useConversation.mockReturnValue({
      conversation: { ...initialConversationState, turn: "running" },
      busy: true,
    });
    render(<AgentActivityLine />);
    expect(screen.getByRole("status").textContent).toBe("Thinking…");
    expect(screen.getByTestId("agent-activity").textContent).toBe("Thinking…");
    expect(screen.getByTestId("agent-activity-content").className).toContain("max-w-4xl");
    expect(screen.getByTestId("agent-activity-content").className).toContain("mx-auto");
  });

  it("renders the shared descriptor activity with its trailing ellipsis", () => {
    useConversation.mockReturnValue({
      conversation: {
        ...initialConversationState,
        turn: "running",
        items: [
          { kind: "user", id: "u1", text: "inspect it" },
          {
            kind: "tool",
            id: "t1",
            toolCallId: "tc1",
            name: "read",
            title: "read /repo/a.ts",
            status: "in_progress",
            content: [],
            locations: [],
            rawInput: { filePath: "/repo/a.ts" },
          },
        ],
      },
      busy: true,
    });
    render(<AgentActivityLine />);
    expect(screen.getByRole("status").textContent).toBe("Reading a file…");
    expect(screen.getByTestId("agent-activity").textContent).not.toContain("/repo/a.ts");
  });

  it("offers jump-to-latest on the row when the transcript is not following", () => {
    useConversation.mockReturnValue({ conversation: initialConversationState, busy: false });
    const onFollow = vi.fn();
    render(
      <Theme>
        <AgentActivityLine following={false} onFollow={onFollow} />
      </Theme>,
    );
    const button = screen.getByRole("button", { name: "Jump to latest" });
    fireEvent.click(button);
    expect(onFollow).toHaveBeenCalledTimes(1);
  });
});
