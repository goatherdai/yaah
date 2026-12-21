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

// The composer talks to the workbench through four hooks; the mock keeps
// the draft in real React state (so typing re-renders) while the busy / queued
// / config flags come from a per-test harness the assertions can drive.
const harness = vi.hoisted(() => ({
  state: {
    sessionId: "sess-1" as string | null,
    busy: false,
    configOptions: [] as unknown[],
    queued: {} as Record<string, number>,
    usage: undefined as { used?: number; size?: number } | undefined,
  },
  actions: {
    followUp: vi.fn(async (_text: string) => true),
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
    useWorkbench: () => ({ queued: harness.state.queued }),
  };
});

import { Composer } from "./Composer";

beforeEach(() => {
  harness.state.sessionId = "sess-1";
  harness.state.busy = false;
  harness.state.configOptions = [];
  harness.state.queued = {};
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

  it("keeps the session pills and the send group on one row, send pinned right", () => {
    harness.state.configOptions = [
      {
        id: "model",
        name: "Model",
        type: "select",
        currentValue: "mistral/mistral-large-latest",
        options: [{ value: "mistral/mistral-large-latest", name: "Mistral Large" }],
      },
      {
        id: "mode",
        name: "Mode",
        type: "select",
        currentValue: "build",
        options: [{ value: "build", name: "Full" }],
      },
    ];
    renderComposer();

    const sendGroup = screen.getByRole("button", { name: "Send" }).parentElement;
    // The send group floats right and shares one flex row with the selectors.
    expect(sendGroup?.className).toContain("ml-auto");
    const row = sendGroup?.parentElement;
    expect(row?.contains(screen.getByRole("button", { name: "Model" }))).toBe(true);
    expect(row?.contains(screen.getByRole("combobox", { name: "Mode" }))).toBe(true);
  });

  it("shows the model name without its provider suffix in the selector", () => {
    harness.state.configOptions = [
      {
        id: "model",
        name: "Model",
        type: "select",
        currentValue: "deepseek/deepseek-flash",
        options: [{ value: "deepseek/deepseek-flash", name: "deepseek-flash (DeepSeeK)" }],
      },
    ];
    renderComposer();

    const pill = screen.getByRole("button", { name: "Model" });
    expect(pill.textContent).toContain("deepseek-flash");
    expect(pill.textContent).not.toContain("DeepSeeK");
    expect(pill.textContent).not.toContain("(");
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

  it("shows a Queued chip once the server accepted a follow-up", () => {
    harness.state.queued = { "sess-1": 1 };
    renderComposer();
    expect(screen.getByRole("status").textContent).toContain("Queued");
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
    expect(used.textContent).toContain("42%");
  });
});
