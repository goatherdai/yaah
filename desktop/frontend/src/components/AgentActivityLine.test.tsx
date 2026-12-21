// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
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
});
