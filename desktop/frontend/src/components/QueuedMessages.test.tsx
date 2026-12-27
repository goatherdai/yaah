// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Theme } from "@radix-ui/themes";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { initialConversationState } from "../lib/conversation/reducer";

const harness = vi.hoisted(() => ({
  busy: true,
  queued: [] as Array<{ id: string; kind: "steer" | "followup"; text: string }>,
  actions: {
    setQueuedKind: vi.fn(async (_id: string, _kind: "steer" | "followup") => {}),
    sendNow: vi.fn(async (_id: string) => {}),
    unqueue: vi.fn(async (_id: string) => {}),
  },
}));

vi.mock("../state/workbench", () => ({
  useConversation: () => ({
    conversation: { ...initialConversationState, queued: harness.queued },
    busy: harness.busy,
  }),
  useActions: () => harness.actions,
}));

import { QueuedMessages } from "./QueuedMessages";

beforeEach(() => {
  harness.busy = true;
  harness.queued = [];
  for (const action of Object.values(harness.actions)) action.mockClear();
});
afterEach(cleanup);

const renderQueue = () =>
  render(
    <Theme>
      <QueuedMessages />
    </Theme>,
  );

describe("QueuedMessages", () => {
  it("renders nothing when the queue is empty", () => {
    renderQueue();
    expect(screen.queryByTestId("queued-messages")).toBeNull();
  });

  it("lists rows oldest first with truncated text and a Queued indicator", () => {
    harness.queued = [
      { id: "q1", kind: "followup", text: "first message" },
      { id: "q2", kind: "steer", text: "second message" },
    ];
    renderQueue();
    const rows = screen.getAllByTestId("queued-message");
    expect(rows).toHaveLength(2);
    expect(within(rows[0]).getByText("first message")).toBeTruthy();
    expect(within(rows[1]).getByText("second message")).toBeTruthy();
    expect(within(rows[0]).getByText("Follow-up")).toBeTruthy();
    expect(within(rows[1]).getAllByText("Steer").length).toBeGreaterThan(0);
    expect(within(rows[0]).getByText("Queued")).toBeTruthy();
    const text = within(rows[0]).getByText("first message");
    expect(text.className).toContain("truncate");
    expect(text.getAttribute("title")).toBe("first message");
  });

  it("toggles Steer to the other kind and wires Send now and Cancel", () => {
    harness.queued = [{ id: "q1", kind: "followup", text: "held" }];
    renderQueue();
    const row = screen.getByTestId("queued-message");

    const steer = within(row).getByRole("button", { name: "Steer" });
    expect(steer.getAttribute("aria-pressed")).toBe("false");
    fireEvent.click(steer);
    expect(harness.actions.setQueuedKind).toHaveBeenCalledWith("q1", "steer");

    fireEvent.click(within(row).getByRole("button", { name: "Send now" }));
    expect(harness.actions.sendNow).toHaveBeenCalledWith("q1");

    fireEvent.click(within(row).getByRole("button", { name: "Cancel queued message" }));
    expect(harness.actions.unqueue).toHaveBeenCalledWith("q1");
  });

  it("marks a steer row on and disables Steer while idle", () => {
    harness.busy = false;
    harness.queued = [{ id: "q1", kind: "steer", text: "held" }];
    renderQueue();
    const steer = screen.getByRole("button", { name: "Steer" });
    expect(steer.getAttribute("aria-pressed")).toBe("true");
    expect((steer as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByRole("button", { name: "Send now" })).toBeTruthy();
  });
});
