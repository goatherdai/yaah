// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import type { ConfigEditorSnapshot } from "../types/settings";
import { useConfigEditor } from "./use-config-editor";

const { getConfigEditor } = vi.hoisted(() => ({
  getConfigEditor: vi.fn(),
}));

vi.mock("../lib/desktop-bridge", () => ({
  GetConfigEditor: () => getConfigEditor(),
}));

const snapshot: ConfigEditorSnapshot = {
  path: "/mock/.yaah/config.yaml",
  digest: "digest-1",
  defaults: {
    provider: "openai",
    model: "gpt-4o",
    agent: "build",
    compaction_model: "openai/gpt-4o-mini",
    approval: "ask",
    mcp_approval: "ask",
    mode: "full",
    max_iterations: 50,
    max_turns: 0,
    context_window: 128000,
  },
  subagent: { provider: "", model: "" },
  theme: "dark",
  providers: [{ name: "openai", models: [{ name: "gpt-4o" }, { name: "gpt-4o-mini" }] }],
  mcp_servers: [],
  permissions: [],
  agents: ["build"],
  themes: ["dark"],
};

const onSave = vi.fn(async () => ({
  path: snapshot.path,
  backup_path: `${snapshot.path}.bak-1`,
  digest: snapshot.digest,
  restarted: 0,
}));

beforeEach(() => {
  getConfigEditor.mockReset();
  getConfigEditor.mockResolvedValue(snapshot);
  onSave.mockClear();
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("useConfigEditor reloadFromDisk", () => {
  it("reloads a dirty form without a native confirmation prompt", async () => {
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    // The assertion pins window.confirm itself: stubGlobal alone would not
    // catch an accidental change back to window.confirm in jsdom.
    window.confirm = confirm;
    const { result } = renderHook(() => useConfigEditor(true, onSave));
    await waitFor(() => expect(result.current.form).not.toBeNull());
    expect(getConfigEditor).toHaveBeenCalledTimes(1);

    act(() => {
      result.current.changeForm((current) => ({
        ...current,
        defaults: { ...current.defaults, model: "gpt-4o-mini" },
      }));
    });
    expect(result.current.dirty).toBe(true);

    act(() => {
      result.current.reloadFromDisk();
    });

    // A Wails webview has no window.confirm; the panel owns this confirmation.
    expect(window.confirm).not.toHaveBeenCalled();
    await waitFor(() => expect(getConfigEditor).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(result.current.dirty).toBe(false));
    expect(result.current.form?.defaults.model).toBe("gpt-4o");
  });
});
