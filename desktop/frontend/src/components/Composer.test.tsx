// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Theme } from "@radix-ui/themes";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";

// Radix Select's popover content measures itself with ResizeObserver, which
// jsdom does not implement.
if (typeof globalThis.ResizeObserver === "undefined") {
  globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
}
import { NO_SESSION_PLACEHOLDER, PROMPT_PLACEHOLDER } from "../lib/composer";

// The composer talks to the workbench through three hooks; the mock keeps
// the draft in real React state (so typing re-renders) while the busy and
// config flags come from a per-test harness the assertions can drive.
const harness = vi.hoisted(() => ({
  state: {
    sessionId: "sess-1" as string | null,
    busy: false,
    configOptions: [] as unknown[],
    usage: undefined as { used?: number; size?: number } | undefined,
  },
  actions: {
    followUp: vi.fn(async (_text: string) => true),
    steer: vi.fn(async (_text: string) => true),
    send: vi.fn(async (_text: string) => {}),
    cancel: vi.fn(async () => {}),
    runCommand: vi.fn(async (_text: string) => true),
    changeConfig: vi.fn(async (_configId: string, _value: string) => {}),
  },
}));

vi.mock("../state/workbench", async () => {
  const { useState } = await import("react");
  return {
    useConversation: () => ({
      conversation: {
        sessionId: harness.state.sessionId,
        configOptions: harness.state.configOptions,
        availableCommands: [],
        usage: harness.state.usage,
      },
      busy: harness.state.busy,
    }),
    useActions: () => harness.actions,
    useDraft: () => {
      const [draft, setDraft] = useState("");
      return { draft, setDraft };
    },
  };
});

import { Composer } from "./Composer";

beforeEach(() => {
  harness.state.sessionId = "sess-1";
  harness.state.busy = false;
  harness.state.configOptions = [];
  harness.state.usage = undefined;
  for (const action of Object.values(harness.actions)) action.mockClear();
});

afterEach(cleanup);

const promptBox = () => screen.getByLabelText("Prompt") as HTMLTextAreaElement;
// Radix Select reads the theme context, so every render sits inside a Theme.
const renderComposer = () =>
  render(
    <Theme>
      <Composer />
    </Theme>,
  );

describe("Composer", () => {
  it("puts the keyboard hints in the placeholder and keeps a no-session one", () => {
    const { unmount } = renderComposer();
    expect(promptBox().getAttribute("placeholder")).toBe(PROMPT_PLACEHOLDER);
    unmount();

    harness.state.sessionId = null;
    renderComposer();
    expect(promptBox().getAttribute("placeholder")).toBe(NO_SESSION_PLACEHOLDER);
  });

  it("pins the send group right and keeps the session selectors out of the prompt", () => {
    renderComposer();

    const sendGroup = screen.getByRole("button", { name: "Send" }).parentElement;
    // The session selectors moved to the info pane, so the prompt bar holds
    // only the send group and pins it to the right edge.
    expect(sendGroup?.parentElement?.className).toContain("justify-end");
    expect(screen.queryByRole("button", { name: "Model" })).toBeNull();
    expect(screen.queryByRole("combobox", { name: "Mode" })).toBeNull();
  });

  it("flips the primary button from Stop to Send as the draft fills while busy", () => {
    harness.state.busy = true;
    renderComposer();

    // Busy and empty: Stop is the only control.
    expect(screen.getByRole("button", { name: "Stop" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Stop turn" })).toBeNull();

    // Typing flips Send back on and keeps a compact Stop beside it.
    fireEvent.change(promptBox(), { target: { value: "also check the docs" } });
    expect(screen.getByRole("button", { name: "Send" })).toBeTruthy();
    const stopTurn = screen.getByRole("button", { name: "Stop turn" });
    expect(stopTurn).toBeTruthy();

    fireEvent.click(stopTurn);
    expect(harness.actions.cancel).toHaveBeenCalledTimes(1);
    expect(harness.actions.followUp).not.toHaveBeenCalled();
  });

  it("queues a draft typed during a turn as a follow-up and clears it once accepted", async () => {
    harness.state.busy = true;
    renderComposer();

    fireEvent.change(promptBox(), { target: { value: "also check the docs" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() => expect(harness.actions.followUp).toHaveBeenCalledWith("also check the docs"));
    expect(harness.actions.send).not.toHaveBeenCalled();
    expect(harness.actions.runCommand).not.toHaveBeenCalled();
    await waitFor(() => expect(promptBox().value).toBe(""));
  });

  it("keeps the draft and surfaces the failure when the follow-up is refused", async () => {
    harness.state.busy = true;
    harness.actions.followUp.mockResolvedValueOnce(false);
    renderComposer();

    fireEvent.change(promptBox(), { target: { value: "keep me" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() => expect(harness.actions.followUp).toHaveBeenCalledWith("keep me"));
    expect(promptBox().value).toBe("keep me");
  });

  it("takes the same queue routing from Enter while a turn runs", async () => {
    harness.state.busy = true;
    renderComposer();

    fireEvent.change(promptBox(), { target: { value: "from the keyboard" } });
    fireEvent.keyDown(promptBox(), { key: "Enter" });

    await waitFor(() => expect(harness.actions.followUp).toHaveBeenCalledWith("from the keyboard"));
    expect(harness.actions.send).not.toHaveBeenCalled();
  });

  it("sends an ordinary prompt through the prompt path when idle", async () => {
    renderComposer();

    fireEvent.change(promptBox(), { target: { value: "hello" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() => expect(harness.actions.send).toHaveBeenCalledWith("hello"));
    expect(harness.actions.followUp).not.toHaveBeenCalled();
    await waitFor(() => expect(promptBox().value).toBe(""));
  });

  it("routes :steer while busy through steer and clears the accepted draft", async () => {
    harness.state.busy = true;
    renderComposer();

    fireEvent.change(promptBox(), { target: { value: ":steer use vet instead" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() => expect(harness.actions.steer).toHaveBeenCalledWith("use vet instead"));
    expect(harness.actions.followUp).not.toHaveBeenCalled();
    expect(harness.actions.send).not.toHaveBeenCalled();
    expect(harness.actions.runCommand).not.toHaveBeenCalled();
    await waitFor(() => expect(promptBox().value).toBe(""));
  });

  it("routes :followup while busy through followUp", async () => {
    harness.state.busy = true;
    renderComposer();

    fireEvent.change(promptBox(), { target: { value: ":followup check the docs" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() => expect(harness.actions.followUp).toHaveBeenCalledWith("check the docs"));
    expect(harness.actions.steer).not.toHaveBeenCalled();
    expect(harness.actions.send).not.toHaveBeenCalled();
  });

  it("keeps :followup as an ordinary prompt while idle", async () => {
    renderComposer();

    fireEvent.change(promptBox(), { target: { value: ":followup hello" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() => expect(harness.actions.send).toHaveBeenCalledWith("hello"));
    expect(harness.actions.followUp).not.toHaveBeenCalled();
  });

  it("routes idle :steer through steer and keeps the draft when nothing can be steered", async () => {
    // The workbench action owns the exact "no turn is running — nothing to
    // steer" banner (covered in queued-flow.test); here the composer must not
    // turn it into a prompt or discard the text.
    harness.actions.steer.mockResolvedValueOnce(false);
    renderComposer();

    fireEvent.change(promptBox(), { target: { value: ":steer use vet" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() => expect(harness.actions.steer).toHaveBeenCalledWith("use vet"));
    expect(harness.actions.send).not.toHaveBeenCalled();
    expect(harness.actions.runCommand).not.toHaveBeenCalled();
    expect(promptBox().value).toBe(":steer use vet");
  });

  it("pins the context-usage ring inside the prompt, indeterminate without a window size", () => {
    renderComposer();
    const composer = screen.getByTestId("composer");
    const ring = screen.getByTestId("context-ring");
    expect(composer.contains(ring)).toBe(true);
    expect(ring.getAttribute("aria-label")).toBe("Context usage not reported");
    cleanup();

    harness.state.usage = { used: 84_000, size: 200_000 };
    renderComposer();
    expect(screen.getByTestId("composer").contains(screen.getByTestId("context-ring"))).toBe(true);
    const used = screen.getByTestId("context-ring");
    expect(used.getAttribute("aria-label")).toBe("Context used: 42%");
  });
});
