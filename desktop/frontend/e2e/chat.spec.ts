import { expect, test, type Page } from "@playwright/test";
import type {
  ConfigEditorDefaults,
  ConfigEditorMCPServer,
  ConfigEditorPermission,
  ConfigEditorProvider,
  ProviderCredentialInfo,
} from "../src/types/settings";

interface MockOptions {
  sessions?: Array<{ sessionId: string; title?: string }>;
  configOptions?: unknown[];
  workspaces?: Array<{ id: string; name: string; path: string }>;
  workflows?: Array<{ name: string; path: string }>;
  mcpServers?: Array<{
    name: string;
    transport: string;
    command?: string;
    args?: string[];
    url?: string;
    framing?: string;
  }>;
  providerCredentials?: ProviderCredentialInfo[];
  configEditor?: {
    path?: string;
    digest?: string;
    defaults?: Partial<ConfigEditorDefaults>;
    subagent?: { provider: string; model: string };
    theme?: string;
    providers?: ConfigEditorProvider[];
    mcp_servers?: ConfigEditorMCPServer[];
    permissions?: ConfigEditorPermission[];
    agents?: string[];
    themes?: string[];
  };
  gitStatus?: unknown;
  gitDiff?: string;
  gitLog?: unknown[];
  files?: string[];
  filesTruncated?: boolean;
  fileContents?: Record<string, string>;
  storedSessions?: unknown[];
  storedMessages?: unknown[];
  traceRecords?: unknown[];
  supervisionRecords?: unknown[];
  workflowGraph?: unknown;
  pickDir?: string;
}

// Seed the Wails mock before the app mounts; src/test/wails-mock.ts installs
// the default DesktopBridge handlers from this seed.
async function loadWithMock(page: Page, options: MockOptions = {}) {
  await page.addInitScript((opts) => {
    (window as unknown as { __yaahSeed: unknown }).__yaahSeed = opts;
  }, options);
  await page.goto("/");
}

async function openTool(page: Page, label: string) {
  const tab = page.getByRole("tab", { name: `${label} view`, exact: true });
  if (await tab.isVisible().catch(() => false)) {
    await tab.click();
  } else {
    await page.getByLabel("Open info pane").click();
    if (label !== "Info") await tab.click();
  }
}

test("streams assistant text and tool cards, then answers permission and elicitation", async ({ page }) => {
  await loadWithMock(page);
  await page.getByRole("button", { name: "Add workspace" }).click();
  await expect(page.getByRole("button", { name: "New session" })).toBeVisible();
  const openCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.OpenWorkspace"),
  );
  expect(openCall?.args).toEqual(["ws-1", "/mock/workspace"]);
  await page.getByRole("button", { name: "New session" }).click();
  await expect(page.locator("textarea")).toBeEnabled();

  await page.locator("textarea").fill("hello");
  await page.locator("textarea").press("Enter");

  await page.evaluate(() => {
    const api = window.__yaahTest!;
    const base = { type: "session_update", workspaceId: "ws-1", sessionId: "sess-new" };
    api.emit("yaah:stream:ws-1", {
      ...base,
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "Hello " } },
    });
    api.emit("yaah:stream:ws-1", {
      ...base,
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "world **bold**" } },
    });
    api.emit("yaah:stream:ws-1", {
      ...base,
      update: { sessionUpdate: "tool_call", toolCallId: "tc1", title: "bash", status: "pending" },
    });
    api.emit("yaah:stream:ws-1", {
      ...base,
      update: {
        sessionUpdate: "tool_call_update",
        toolCallId: "tc1",
        status: "completed",
        content: [
          {
            type: "diff",
            path: "/repo/a.ts",
            oldText: "const a = 1",
            newText: "const a = 2",
          },
        ],
        locations: [{ path: "/repo/a.ts", line: 1 }],
      },
    });
  });

  await expect(page.getByText("Hello world")).toBeVisible();
  await expect(page.locator("strong")).toHaveText("bold");
  // The card's settled state is its status glyph; the meta line carries the
  // deterministic summary, not the status word.
  await expect(page.getByRole("img", { name: "completed" })).toBeVisible();
  // Tool cards are collapsed by default; expand the bash card to see its diff.
  await page.locator("button", { hasText: "bash" }).click();
  await expect(page.getByTestId("diff-view")).toBeVisible();
  await expect(page.getByText("const a = 2")).toBeVisible();

  await page.evaluate(() => {
    window.__yaahTest!.emit("yaah:stream:ws-1", {
      type: "permission_request",
      workspaceId: "ws-1",
      sessionId: "sess-new",
      requestId: 42,
      params: {
        sessionId: "sess-new",
        toolCall: { toolCallId: "tc1", title: "bash" },
        options: [
          { optionId: "allow_once", name: "Allow", kind: "allow_once" },
          { optionId: "reject_once", name: "Deny", kind: "reject_once" },
        ],
      },
    });
  });

  await expect(page.getByText("Permission requested")).toBeVisible();
  await page.getByRole("button", { name: "Allow" }).click();

  const permissionCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.RespondPermission"),
  );
  expect(permissionCall?.args).toEqual(["ws-1", "42", "allow_once"]);
  await expect(page.getByText("Permission requested")).toBeHidden();

  await page.evaluate(() => {
    window.__yaahTest!.emit("yaah:stream:ws-1", {
      type: "elicitation_request",
      workspaceId: "ws-1",
      sessionId: "sess-new",
      requestId: "req-1",
      params: {
        sessionId: "sess-new",
        message: "Pick one",
        requestedSchema: { properties: { answer: { enum: ["alpha", "beta"] } } },
      },
    });
  });
  await expect(page.getByText("Pick one")).toBeVisible();
  await page.getByLabel("beta").check();
  await page.getByRole("button", { name: "Answer" }).click();

  const elicitationCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.RespondElicitation"),
  );
  expect(elicitationCall?.args).toEqual(["ws-1", '"req-1"', "accept", '{"answer":"beta"}']);

  await page.evaluate(() => {
    for (const resolve of (window as any).__promptResolvers as Array<(v: unknown) => void>) {
      resolve({ stopReason: "end_turn" });
    }
  });
  await expect(page.getByRole("button", { name: "Send" })).toBeVisible();
});

test("opens a conversation link in the system browser", async ({ page }) => {
  await loadWithMock(page);
  await page.getByRole("button", { name: "Add workspace" }).click();
  await expect(page.getByRole("button", { name: "New session" })).toBeVisible();
  await page.getByRole("button", { name: "New session" }).click();
  await expect(page.locator("textarea")).toBeEnabled();

  await page.locator("textarea").fill("link please");
  await page.locator("textarea").press("Enter");

  await page.evaluate(() => {
    const api = window.__yaahTest!;
    const base = { type: "session_update", workspaceId: "ws-1", sessionId: "sess-new" };
    api.emit("yaah:stream:ws-1", {
      ...base,
      update: {
        sessionUpdate: "agent_message_chunk",
        content: { type: "text", text: "see [the docs](https://example.com/docs)" },
      },
    });
  });

  await expect(page.getByRole("link", { name: "the docs" })).toBeVisible();
  await page.getByRole("link", { name: "the docs" }).click();

  const openCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.OpenExternalURL"),
  );
  expect(openCall?.args).toEqual(["https://example.com/docs"]);

  await page.evaluate(() => {
    for (const resolve of (window as any).__promptResolvers as Array<(v: unknown) => void>) {
      resolve({ stopReason: "end_turn" });
    }
  });
});

test("aligns the send action with the composer's right edge", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-old", title: "Old chat" }],
  });
  await page.getByRole("button", { name: "Old chat", exact: true }).click();

  const composer = await page.getByTestId("composer").boundingBox();
  const send = await page.getByRole("button", { name: "Send", exact: true }).boundingBox();
  const rightInset = composer!.x + composer!.width - (send!.x + send!.width);
  expect(rightInset).toBeGreaterThan(0);
  expect(rightInset).toBeLessThan(14);
});

test("activity indicator stays aligned with the composer as side panes toggle", async ({ page }) => {
  await page.setViewportSize({ width: 1800, height: 1000 });
  await page.addInitScript(() => {
    localStorage.setItem("yaah-panel-layout-v3", JSON.stringify({ "ws-old": { activePanel: "info", width: 400 } }));
  });
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });
  await page.getByTitle("Chat A").click();
  await page.getByLabel("Prompt").fill("hello");
  await page.getByLabel("Prompt").press("Enter");
  await expect(page.getByTestId("agent-activity-label")).toBeVisible();

  const expectAligned = async (state: string) => {
    const composer = await page.getByTestId("composer").boundingBox();
    const activity = await page.getByTestId("agent-activity-content").boundingBox();
    expect(composer, state).not.toBeNull();
    expect(activity, state).not.toBeNull();
    expect(activity!.x, `${state}: activity column x`).toBeCloseTo(composer!.x, 0);
    expect(activity!.width, `${state}: activity column width`).toBeCloseTo(composer!.width, 0);
  };

  await expectAligned("both panes open");
  await page.getByLabel("Close info pane").click();
  await expectAligned("right pane closed");
  await page.getByLabel("Hide sessions sidebar").click();
  await expectAligned("both panes closed");
  await page.getByLabel("Show sessions sidebar").click();
  await page.getByLabel("Open info pane").click();
  await page.getByLabel("Hide sessions sidebar").click();
  await expectAligned("left pane closed");
});

test("a transcript card's edges line up with the composer, and widen only once both panes close", async ({ page }) => {
  await page.setViewportSize({ width: 1800, height: 1000 });
  await page.addInitScript(() => {
    localStorage.setItem("yaah-panel-layout-v3", JSON.stringify({ "ws-old": { activePanel: "info", width: 400 } }));
  });
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });
  await page.getByTitle("Chat A").click();
  await page.evaluate(() => {
    window.__yaahTest!.emit("yaah:stream:ws-old", {
      type: "session_update",
      workspaceId: "ws-old",
      sessionId: "sess-a",
      update: { sessionUpdate: "tool_call", toolCallId: "tc-align", title: "bash", status: "completed" },
    });
  });

  const card = page.getByTestId("transcript-list").locator(":scope > *").first();
  await expect(card).toBeVisible();
  const cardBox = await card.boundingBox();
  const composer = await page.getByTestId("composer").boundingBox();
  expect(cardBox).not.toBeNull();
  expect(composer).not.toBeNull();
  // Compacted: the same max-w-4xl column behind the same px-4 gutter.
  expect(cardBox!.x, "card left edge against the prompt box").toBeCloseTo(composer!.x, 0);
  expect(cardBox!.width, "card width against the prompt box").toBeCloseTo(composer!.width, 0);

  // Both panes closed: the transcript takes the extra room on a wide screen
  // while the prompt box keeps its measure.
  await page.getByLabel("Close info pane").click();
  await page.getByLabel("Hide sessions sidebar").click();
  await expect.poll(async () => (await card.boundingBox())?.width ?? 0).toBeGreaterThan(composer!.width);
  expect((await page.getByTestId("composer").boundingBox())!.width).toBeCloseTo(composer!.width, 0);
});

test("loads a saved session, replays history, and switches config options", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-old", title: "Old chat" }],
    configOptions: [
      {
        id: "mode",
        name: "Mode",
        type: "select",
        currentValue: "build",
        options: [
          { value: "build", name: "Full" },
          { value: "plan", name: "Read-only" },
        ],
      },
      {
        id: "reasoning",
        name: "Reasoning",
        type: "select",
        currentValue: "",
        options: [
          { value: "", name: "Default" },
          { value: "low", name: "Low" },
          { value: "medium", name: "Medium" },
          { value: "high", name: "High" },
        ],
      },
      {
        id: "model",
        name: "Model",
        type: "select",
        currentValue: "mistral/mistral-large-latest",
        options: [
          { value: "mistral/mistral-large-latest", name: "Mistral Large" },
          { value: "mistral/mistral-small-latest", name: "Mistral Small" },
          { value: "openrouter/anthropic/claude-3.5-sonnet", name: "Claude 3.5 Sonnet" },
        ],
      },
    ],
  });
  await page.getByRole("button", { name: "Old chat", exact: true }).click();

  await page.evaluate(() => {
    const api = window.__yaahTest!;
    const base = { type: "session_update", workspaceId: "ws-old", sessionId: "sess-old" };
    api.emit("yaah:stream:ws-old", {
      ...base,
      update: { sessionUpdate: "user_message_chunk", content: { type: "text", text: "earlier question" } },
    });
    api.emit("yaah:stream:ws-old", {
      ...base,
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "earlier answer" } },
    });
  });

  await expect(page.getByText("earlier question")).toBeVisible();
  await expect(page.getByText("earlier answer")).toBeVisible();

  // Session selectors live in the info pane's agent card now; open it first.
  await openTool(page, "Info");
  await page.getByRole("combobox", { name: "Mode", exact: true }).click();
  await page.getByRole("option", { name: "Read-only" }).click();
  const configCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SetConfigOption"),
  );
  expect(configCall?.args).toEqual(["ws-old", "sess-old", "mode", "plan"]);

  // The model picker is a popover with collapsible provider groups: the
  // models indent under their provider heading, a heading collapses its
  // group, and picking a model still sends the full wire value.
  await page.getByRole("button", { name: "Model", exact: true }).click();
  const picker = page.getByRole("dialog");
  await expect(picker.getByRole("button", { name: /^mistral \d+$/ })).toBeVisible();
  await expect(picker.getByRole("button", { name: /^openrouter \d+$/ })).toBeVisible();
  await expect(picker.getByRole("button", { name: "Mistral Large" })).toBeVisible();
  await picker.getByRole("button", { name: /^openrouter \d+$/ }).click();
  await expect(picker.getByRole("button", { name: "Claude 3.5 Sonnet" })).toHaveCount(0);
  await picker.getByRole("button", { name: /^openrouter \d+$/ }).click();
  await picker.getByRole("button", { name: "Claude 3.5 Sonnet" }).click();
  const modelCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SetConfigOption" && c.args[2] === "model"),
  );
  expect(modelCall?.args).toEqual(["ws-old", "sess-old", "model", "openrouter/anthropic/claude-3.5-sonnet"]);

  // The reasoning axis rides the same generic pill surface: the empty
  // default renders as "Default" and a pick sends the wire value.
  await expect(page.getByRole("combobox", { name: "Reasoning" })).toBeVisible();
  await page.getByRole("combobox", { name: "Reasoning" }).click();
  await page.getByRole("option", { name: "High" }).click();
  const reasoningCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find(
      (c) => c.method === "main.DesktopBridge.SetConfigOption" && c.args[2] === "reasoning",
    ),
  );
  expect(reasoningCall?.args).toEqual(["ws-old", "sess-old", "reasoning", "high"]);

  await page.getByLabel("search sessions").fill("zzz");
  await expect(page.getByRole("button", { name: "Old chat", exact: true })).toHaveCount(0);
  await page.getByLabel("search sessions").fill("old");
  await expect(page.getByRole("button", { name: "Old chat", exact: true })).toBeVisible();

  // Deleting is destructive, so it asks first; cancelling keeps the session.
  await page.getByRole("button", { name: "Delete session Old chat" }).click();
  const confirm = page.getByRole("alertdialog", { name: "Delete this session?" });
  await expect(confirm).toBeVisible();
  await confirm.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("button", { name: "Old chat", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Delete session Old chat" }).click();
  await confirm.getByRole("button", { name: "Delete", exact: true }).click();
  await expect(page.getByRole("button", { name: "Old chat", exact: true })).toHaveCount(0);
  const deleteCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SessionDelete"),
  );
  expect(deleteCall?.args).toEqual(["ws-old", "sess-old"]);
});

test("the open workspace keeps its row controls on show, like a selected session", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [
      { id: "ws-a", name: "alpha", path: "/a" },
      { id: "ws-b", name: "beta", path: "/b" },
    ],
  });
  await expect(page.getByRole("button", { name: "New session" })).toBeVisible();
  await page.getByRole("button", { name: "beta", exact: true }).click();
  await expect
    .poll(() =>
      page.evaluate(() => {
        // The reveal is the wrapper's opacity; the button inside keeps its
        // own computed opacity of 1 either way.
        const opacityOf = (label: string) => {
          const button = document.querySelector(`[aria-label="${label}"]`);
          return button?.parentElement ? getComputedStyle(button.parentElement).opacity : null;
        };
        return { active: opacityOf("Remove workspace beta"), idle: opacityOf("Remove workspace alpha") };
      }),
    )
    .toEqual({ active: "1", idle: "0" });
});

test("switches between workspaces and removes one", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [
      { id: "ws-a", name: "alpha", path: "/a" },
      { id: "ws-b", name: "beta", path: "/b" },
    ],
  });
  await expect(page.getByRole("button", { name: "New session" })).toBeVisible();
  const opens = await page.evaluate(() =>
    window.__yaahTest!.calls.filter((c) => c.method === "main.DesktopBridge.OpenWorkspace").map((c) => c.args),
  );
  expect(opens).toEqual([["ws-a", "/a"]]);

  await page.getByRole("button", { name: "beta", exact: true }).click();
  await expect
    .poll(async () =>
      page.evaluate(() =>
        window.__yaahTest!.calls.filter((c) => c.method === "main.DesktopBridge.OpenWorkspace").map((c) => c.args),
      ),
    )
    .toEqual([
      ["ws-a", "/a"],
      ["ws-b", "/b"],
    ]);

  await page.getByRole("button", { name: "Remove workspace beta" }).click();
  await expect(page.getByRole("button", { name: "beta", exact: true })).toHaveCount(0);
  const removeCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.RemoveWorkspace"),
  );
  expect(removeCall?.args).toEqual(["ws-b"]);
});

test("keeps background session streaming and marks it unread until opened", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [
      { sessionId: "sess-a", title: "Chat A" },
      { sessionId: "sess-b", title: "Chat B" },
    ],
  });
  await page.getByTitle("Chat A").click();
  await page.getByTitle("Chat B").click();
  await page.evaluate(() => {
    window.__yaahTest!.emit("yaah:stream:ws-old", {
      type: "session_update",
      workspaceId: "ws-old",
      sessionId: "sess-a",
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "background hello" } },
    });
  });
  await expect(page.getByLabel("new activity")).toBeVisible();
  await page.getByTitle("Chat A").click();
  await expect(page.getByText("background hello")).toBeVisible();
  await expect(page.getByLabel("new activity")).toHaveCount(0);
});

test("pins, renames and archives a session", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [
      { sessionId: "sess-a", title: "Chat A" },
      { sessionId: "sess-b", title: "Chat B" },
    ],
  });
  await expect(page.getByTitle("Chat A")).toBeVisible();
  // The row's controls are revealed on hover, as they are for a reader.
  await page.getByTitle("Chat B").hover();
  await page.getByLabel("Pin session Chat B").click();
  await expect(page.getByText("Pinned")).toBeVisible();

  await page.getByTitle("Chat B").hover();
  await page.getByLabel("Rename session Chat B").click();
  const renameInput = page.getByLabel("Rename Chat B");
  await renameInput.fill("Beta");
  await renameInput.press("Enter");
  await expect(page.getByTitle("Chat B")).toContainText("Beta");

  await page.getByLabel("Archive session Beta").click();
  await expect(page.getByText("Archived")).toBeVisible();
  await expect(page.getByLabel("Unarchive session Beta")).toBeVisible();
});

test("a session title keeps the full row width whether the row is idle, selected, or hovered", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [
      { sessionId: "sess-a", title: "Chat A" },
      { sessionId: "sess-b", title: "Chat B" },
    ],
  });
  await page.getByTitle("Chat A").click();

  // The row's controls overlay its right end in every state; none of them may
  // shorten the title button, which is what a reserved column would do.
  const idle = await page.getByTitle("Chat B").boundingBox();
  const active = await page.getByTitle("Chat A").boundingBox();
  expect(active!.width).toBeCloseTo(idle!.width, 0);
  await page.getByTitle("Chat B").hover();
  const hovered = await page.getByTitle("Chat B").boundingBox();
  expect(hovered!.width).toBeCloseTo(idle!.width, 0);
});

test("a row's revealed controls are legible on the selection tint", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });
  await page.getByTitle("Chat A").click();

  // The controls sit on a fade of the selection colour, so that tint is their
  // background. Faint grey there was ~1.2:1 — painted, but impossible to see,
  // which is what made the cluster read as empty padding.
  const contrast = await page.evaluate(() => {
    const parse = (css: string): number[] => {
      const value = css.trim();
      if (value.startsWith("#")) {
        const hex = value.slice(1);
        return [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16));
      }
      return (value.match(/[\d.]+/g) ?? []).slice(0, 3).map(Number);
    };
    const luminance = ([r, g, b]: number[]) => {
      const channel = (c: number) => {
        const v = c / 255;
        return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
      };
      return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
    };
    const button = document.querySelector('[aria-label="Pin session Chat A"]') as HTMLElement;
    const tokens = getComputedStyle(document.documentElement);
    const icon = parse(getComputedStyle(button).color);
    const tint = parse(tokens.getPropertyValue("--color-selection"));
    const [hi, lo] = [luminance(icon), luminance(tint)].sort((a, b) => b - a);
    return (hi + 0.05) / (lo + 0.05);
  });
  expect(contrast).toBeGreaterThanOrEqual(3);
});

test("renders replayed tool output and falls back to raw input", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });
  await page.getByTitle("Chat A").click();
  await page.evaluate(() => {
    const api = window.__yaahTest!;
    const base = { type: "session_update", workspaceId: "ws-old", sessionId: "sess-a" };
    api.emit("yaah:stream:ws-old", {
      ...base,
      update: {
        sessionUpdate: "tool_call",
        toolCallId: "tc-1",
        title: "bash",
        status: "completed",
        rawInput: { cmd: "ls" },
      },
    });
    api.emit("yaah:stream:ws-old", {
      ...base,
      update: {
        sessionUpdate: "tool_call_update",
        toolCallId: "tc-1",
        status: "completed",
        content: [{ type: "content", content: { type: "text", text: "replayed tool output" } }],
      },
    });
    api.emit("yaah:stream:ws-old", {
      ...base,
      update: {
        sessionUpdate: "tool_call",
        toolCallId: "tc-2",
        title: "read",
        status: "completed",
        rawInput: { path: "/tmp/x" },
      },
    });
  });
  await expect(page.getByText("replayed tool output")).toBeHidden();
  await page.getByText("bash", { exact: true }).click();
  await expect(page.getByText("replayed tool output")).toBeVisible();
  await page.getByText("read", { exact: true }).click();
  await expect(page.locator("pre", { hasText: "/tmp/x" })).toBeVisible();
});

test("omits command and workflow buttons from the sidebar", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });

  await expect(page.getByRole("button", { name: "New session" })).toBeVisible();
  await expect(page.getByLabel("Open command palette")).toHaveCount(0);
  await expect(page.getByLabel("Open workflows")).toHaveCount(0);
  await page.keyboard.press("Control+k");
  await expect(page.getByRole("dialog", { name: "Command palette" })).toHaveCount(0);
  const workflowCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((call) => call.method === "main.DesktopBridge.ListWorkflows"),
  );
  expect(workflowCall).toBeUndefined();
});

test("header keeps the zoom select only; the prompt carries the context ring", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-h", name: "headroom", path: "/mock/headroom" }],
    sessions: [{ sessionId: "sess-h", title: "Header chat" }],
  });
  await page.getByTitle("Header chat").click();

  // The sidebar has its own <header>; the chat banner is ChatPane's own.
  const header = page.locator("main > header");
  await expect(header.getByLabel("Transcript zoom")).toBeVisible();
  // The title block is gone: the session name lives only in the sidebar row.
  await expect(header.getByText("Header chat")).toHaveCount(0);
  await expect(header.getByText("headroom")).toHaveCount(0);
  // The ring belongs to the prompt, not the banner.
  await expect(header.getByTestId("context-ring")).toHaveCount(0);

  // No usage reported yet: an indeterminate ring with no percentage, pinned
  // to the prompt's top-right corner.
  const composer = page.getByTestId("composer");
  const ring = composer.getByTestId("context-ring");
  await expect(ring).toBeVisible();
  await expect(ring).toHaveAttribute("aria-label", "Context usage not reported");
  await expect(ring).not.toContainText("%");
  const composerBox = await composer.boundingBox();
  const ringBox = await ring.boundingBox();
  expect(composerBox).not.toBeNull();
  expect(ringBox).not.toBeNull();
  expect(composerBox!.x + composerBox!.width - (ringBox!.x + ringBox!.width)).toBeLessThan(20);
  expect(ringBox!.y - composerBox!.y).toBeLessThan(20);

  // A usage_update paints the percentage and bands it by severity.
  const emitUsage = (used: number, size: number) =>
    page.evaluate(
      ([usedCount, windowSize]) => {
        window.__yaahTest!.emit("yaah:stream:ws-h", {
          type: "session_update",
          workspaceId: "ws-h",
          sessionId: "sess-h",
          update: { sessionUpdate: "usage_update", used: usedCount, size: windowSize },
        });
      },
      [used, size] as const,
    );

  await emitUsage(84_000, 200_000);
  await expect(ring).toHaveAttribute("aria-label", "Context used: 42%");
  await expect(ring).toHaveAttribute("data-severity", "normal");
  // The detail rides the tooltip body, which only exists while hovered.
  await ring.hover();
  await expect(page.getByRole("tooltip")).toContainText("Context 42% · 84k / 200k");

  await emitUsage(150_000, 200_000);
  await expect(ring).toHaveAttribute("data-severity", "warning");
  await expect(ring).toHaveAttribute("aria-label", "Context used: 75%");

  await emitUsage(190_000, 200_000);
  await expect(ring).toHaveAttribute("data-severity", "critical");
  await expect(ring).toHaveAttribute("aria-label", "Context used: 95%");

  // A window with no known size falls back to the indeterminate ring.
  await emitUsage(190_000, 0);
  await expect(ring).toHaveAttribute("aria-label", "Context usage not reported");
  await expect(ring).not.toContainText("%");
});

test("sidebar, chat, and right-panel headers share one aligned row", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-h", name: "headroom", path: "/mock/headroom" }],
  });
  await openTool(page, "Info");

  const headers = await Promise.all(
    ["sidebar-header", "chat-header", "panel-header"].map(async (testId) => {
      const box = await page.getByTestId(testId).boundingBox();
      expect(box, testId).not.toBeNull();
      return box!;
    }),
  );
  for (const box of headers) {
    expect(box.y).toBe(0);
    expect(box.height).toBe(64);
  }
  expect(headers[1].y).toBe(headers[0].y);
  expect(headers[2].y).toBe(headers[0].y);

  const borders = await Promise.all(
    ["sidebar-header", "chat-header", "panel-header"].map((testId) =>
      page.getByTestId(testId).evaluate((element) => getComputedStyle(element).borderBottomColor),
    ),
  );
  expect(new Set(borders).size).toBe(1);
});

test("colon typeahead completes commands and skills", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });
  await page.getByTitle("Chat A").click();
  await page.evaluate(() => {
    window.__yaahTest!.emit("yaah:stream:ws-old", {
      type: "session_update",
      workspaceId: "ws-old",
      sessionId: "sess-a",
      update: {
        sessionUpdate: "available_commands_update",
        availableCommands: [{ name: "skill-one", description: "Does one", input: { hint: "query" } }],
      },
    });
  });

  const prompt = page.getByLabel("Prompt");
  await prompt.fill("hello");
  await prompt.press("Enter");
  await expect(page.getByRole("button", { name: "Stop", exact: true })).toBeVisible();

  await prompt.fill(":");
  const suggestions = page.getByRole("listbox", { name: "Command suggestions" });
  await expect(suggestions).toBeVisible();
  await expect(page.getByRole("option", { name: /^:compact/ })).toBeVisible();
  await expect(page.getByRole("option", { name: /^:skill-one/ })).toBeVisible();
  await expect(page.getByRole("option", { name: /^:stop/ })).toHaveCount(0);
  await prompt.press("ArrowDown");
  await expect(page.getByRole("option", { name: /^:steer/ })).toHaveAttribute("aria-selected", "true");

  await prompt.fill(":st");
  await prompt.press("Enter");
  await expect(prompt).toHaveValue(":steer ");
  await expect(suggestions).toHaveCount(0);
  await prompt.pressSequentially("focus on tests");
  await prompt.press("Enter");
  await expect(prompt).toHaveValue("");
  // While a turn runs, :steer goes through session/steer and comes back with
  // a queue id: the text is listed under the activity line, not prompted.
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.__yaahTest!.calls.some(
          (call) => call.method === "main.DesktopBridge.SessionSteer" && call.args[2] === "focus on tests",
        ),
      ),
    )
    .toBe(true);
  await expect(page.getByTestId("queued-message")).toContainText("focus on tests");
  // A steer response does not complete the original turn.
  await expect(page.getByRole("button", { name: "Stop", exact: true })).toBeVisible();

  // The agent takes the steer before the turn ends: the ingest echo settles
  // the row into the transcript, so nothing is left to auto-send afterwards.
  await page.evaluate(() => {
    window.__yaahTest!.emit("yaah:stream:ws-old", {
      type: "session_update",
      workspaceId: "ws-old",
      sessionId: "sess-a",
      update: {
        sessionUpdate: "user_message_chunk",
        content: { type: "text", text: "focus on tests" },
        _meta: { yaah: { queued: { id: "q1", kind: "steer" } } },
      },
    });
  });
  await expect(page.getByTestId("queued-message")).toHaveCount(0);

  await page.evaluate(() => {
    for (const resolve of (window as any).__promptResolvers as Array<(v: unknown) => void>) {
      resolve({ stopReason: "end_turn" });
    }
  });
  await expect(page.getByRole("button", { name: "Send", exact: true })).toBeVisible();

  await prompt.fill(":comp");
  await prompt.press("Enter");
  await expect(prompt).toHaveValue("");
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.__yaahTest!.calls.some(
          (call) => call.method === "main.DesktopBridge.SessionPrompt" && call.args[2] === ":compact",
        ),
      ),
    )
    .toBe(true);

  await prompt.fill(":skill");
  await prompt.press("Enter");
  await expect(prompt).toHaveValue(":skill-one ");
  await prompt.pressSequentially("write tests");
  await prompt.press("Enter");
  await expect(prompt).toHaveValue("");
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.__yaahTest!.calls.some(
          (call) => call.method === "main.DesktopBridge.SessionPrompt" && call.args[2] === ":skill-one write tests",
        ),
      ),
    )
    .toBe(true);

  // Enter on a highlighted suggestion runs it even from a bare ":" —
  // previously the raw ":" was sent to the model as an ordinary prompt.
  await prompt.fill(":");
  await prompt.press("Enter");
  await expect(prompt).toHaveValue("");
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.__yaahTest!.calls.some(
          (call) => call.method === "main.DesktopBridge.SessionPrompt" && call.args[2] === ":compact",
        ),
      ),
    )
    .toBe(true);

  // Keyboard selection of a skill inserts its argument-pending skeleton.
  await prompt.fill(":");
  await prompt.press("ArrowDown"); // steer
  await prompt.press("ArrowDown"); // skill-one
  await prompt.press("Enter");
  await expect(prompt).toHaveValue(":skill-one ");
});

test("Send while a turn runs queues a follow-up instead of prompting", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });
  await page.getByTitle("Chat A").click();
  const prompt = page.getByLabel("Prompt");

  // One bottom row: the hint lives in the placeholder, and a running turn
  // turns the primary button into Stop.
  await expect(prompt).toHaveAttribute("placeholder", "Enter to send · Shift+Enter for a new line · : for commands");
  await prompt.fill("hello");
  await prompt.press("Enter");
  await expect(page.getByRole("button", { name: "Stop", exact: true })).toBeVisible();

  // Typing while busy flips the primary button back to Send and keeps a
  // compact Stop beside it, so stopping never requires clearing the draft.
  await prompt.fill("also check the docs");
  await expect(page.getByRole("button", { name: "Send", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop turn" })).toBeVisible();
  await page.getByRole("button", { name: "Send", exact: true }).click();

  // The draft queues through session/followup, not a fresh prompt, and the
  // composer clears itself; the message is listed as a Queued row under the
  // activity line.
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.__yaahTest!.calls.some(
          (call) => call.method === "main.DesktopBridge.SessionFollowUp" && call.args[2] === "also check the docs",
        ),
      ),
    )
    .toBe(true);
  expect(
    await page.evaluate(() =>
      window.__yaahTest!.calls.some(
        (call) => call.method === "main.DesktopBridge.SessionPrompt" && call.args[2] === "also check the docs",
      ),
    ),
  ).toBe(false);
  await expect(prompt).toHaveValue("");
  await expect(page.getByText("Queued")).toBeVisible();

  // Stop stays reachable with a draft typed a second time.
  await prompt.fill("more");
  await page.getByRole("button", { name: "Stop turn" }).click();
  expect(
    await page.evaluate(() =>
      window.__yaahTest!.calls.some((call) => call.method === "main.DesktopBridge.SessionCancel"),
    ),
  ).toBe(true);
});

test("queued messages list under the activity line with Steer, Send now and Cancel", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });
  await page.getByTitle("Chat A").click();
  const prompt = page.getByLabel("Prompt");
  await prompt.fill("hello");
  await prompt.press("Enter");
  await expect(page.getByRole("button", { name: "Stop", exact: true })).toBeVisible();

  const queue = async (text: string) => {
    await prompt.fill(text);
    await prompt.press("Enter");
    await expect(prompt).toHaveValue("");
  };
  await queue("also check the docs");
  await queue(":steer focus on tests");
  await queue("then the changelog");

  // Oldest first, each with its kind and one line of text and a Queued
  // indicator, between the activity line and the composer.
  const rows = page.getByTestId("queued-message");
  await expect(rows).toHaveCount(3);
  await expect(rows.nth(0)).toContainText("Follow-up");
  await expect(rows.nth(0)).toContainText("also check the docs");
  await expect(rows.nth(1)).toContainText("focus on tests");
  await expect(rows.nth(2)).toContainText("then the changelog");
  await expect(rows.nth(0).getByText("Queued")).toBeVisible();
  const [activity, list, composer] = await Promise.all(
    ["agent-activity", "queued-messages", "composer"].map((testId) => page.getByTestId(testId).boundingBox()),
  );
  expect(activity!.y).toBeLessThan(list!.y);
  expect(list!.y).toBeLessThan(composer!.y);

  const argsOf = (method: string) =>
    page.evaluate(
      (m) => window.__yaahTest!.calls.filter((c) => c.method === m).map((c) => c.args),
      `main.DesktopBridge.${method}`,
    );

  // Steer retags the oldest follow-up through the move form of session/steer.
  await rows.nth(0).getByRole("button", { name: "Steer" }).click();
  await expect
    .poll(async () => (await argsOf("SessionMoveQueued")).some((a) => a[2] === "q1" && a[3] === "steer"))
    .toBe(true);
  await expect(rows.nth(0).getByRole("button", { name: "Steer" })).toHaveAttribute("aria-pressed", "true");

  // Cancel removes a row through session/unqueue.
  await rows.nth(1).getByRole("button", { name: "Cancel queued message" }).click();
  await expect(rows).toHaveCount(2);
  await expect.poll(async () => (await argsOf("SessionUnqueue")).some((a) => a[2] === "q2")).toBe(true);

  // The ingest echo settles a delivered message into the transcript as a
  // labelled user row and takes it off the queue.
  await page.evaluate(() => {
    window.__yaahTest!.emit("yaah:stream:ws-old", {
      type: "session_update",
      workspaceId: "ws-old",
      sessionId: "sess-a",
      update: {
        sessionUpdate: "user_message_chunk",
        content: { type: "text", text: "also check the docs" },
        _meta: { yaah: { queued: { id: "q1", kind: "steer" } } },
      },
    });
  });
  await expect(rows).toHaveCount(1);
  await expect(page.getByText("also check the docs").locator("..").getByText("Steer", { exact: true })).toBeVisible();

  // Send now interrupts: the entry leaves the queue, the turn is cancelled,
  // and the text goes as an ordinary prompt only once the turn has settled.
  await rows.nth(0).getByRole("button", { name: "Send now" }).click();
  await expect(rows).toHaveCount(0);
  await expect.poll(async () => (await argsOf("SessionUnqueue")).some((a) => a[2] === "q3")).toBe(true);
  await expect.poll(async () => (await argsOf("SessionCancel")).length).toBe(1);
  const prompted = () =>
    page.evaluate(() =>
      window.__yaahTest!.calls.some(
        (call) => call.method === "main.DesktopBridge.SessionPrompt" && call.args[2] === "then the changelog",
      ),
    );
  expect(await prompted()).toBe(false);
  await page.evaluate(() => {
    for (const resolve of (window as any).__promptResolvers as Array<(v: unknown) => void>) {
      resolve({ stopReason: "cancelled" });
    }
  });
  await expect.poll(prompted).toBe(true);
  await expect(page.getByRole("button", { name: "Stop", exact: true })).toBeVisible();
});

test("unknown colon commands stay editable and Escape dismisses typeahead", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });
  await page.getByTitle("Chat A").click();
  const prompt = page.getByLabel("Prompt");

  await prompt.fill(":");
  await expect(page.getByRole("listbox", { name: "Command suggestions" })).toBeVisible();
  await prompt.press("Escape");
  await expect(page.getByRole("listbox", { name: "Command suggestions" })).toHaveCount(0);
  await expect(prompt).toHaveValue(":");

  await prompt.fill(":nosuch");
  await prompt.press("Enter");
  await expect(page.getByRole("alert")).toContainText("unknown command :nosuch");
  await expect(prompt).toHaveValue(":nosuch");
});

test("settings panel shows workspaces, MCP servers and shortcuts — session selectors stay out of the modal", async ({
  page,
}) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
    configOptions: [
      {
        id: "mode",
        name: "Mode",
        type: "select",
        currentValue: "build",
        options: [
          { value: "build", name: "Full" },
          { value: "plan", name: "Read-only" },
        ],
      },
    ],
    mcpServers: [
      { name: "filesystem", transport: "stdio", command: "npx", args: ["-y", "server"] },
      { name: "docs", transport: "http", url: "http://localhost:3333/mcp" },
    ],
  });
  await page.getByTitle("Chat A").click();
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByTestId("config-path")).toHaveText("/mock/.yaah/config.yaml");
  await expect(dialog.getByLabel("Theme")).toHaveValue("dark");
  await dialog.getByRole("button", { name: "Agents", exact: true }).click();
  await expect(dialog.getByLabel("Default provider")).toHaveValue("openai");
  await expect(dialog.getByLabel("Approval", { exact: true })).toHaveValue("ask");
  await expect(dialog.getByRole("combobox", { name: "Mode", exact: true })).toHaveCount(0);
  await dialog.getByRole("button", { name: "MCP Servers", exact: true }).click();
  await expect(dialog.getByLabel("MCP server 1 name")).toHaveValue("filesystem");
  await expect(dialog.getByLabel("MCP server 1 command")).toHaveValue("npx");
  await expect(dialog.getByLabel("MCP server 1 args")).toHaveValue("-y\nserver");
  await expect(dialog.getByLabel("MCP server 2 name")).toHaveValue("docs");
  await expect(dialog.getByLabel("MCP server 2 url")).toHaveValue("http://localhost:3333/mcp");
  await dialog.getByRole("button", { name: "Workspaces", exact: true }).click();
  await expect(dialog.getByText("/mock/old")).toBeVisible();
  await dialog.getByRole("button", { name: "Shortcuts", exact: true }).click();
  await expect(dialog.getByText("Show command typeahead")).toBeVisible();
  // Session config selectors live in the info pane; Settings has its own
  // labelled configuration selects.
  await expect(dialog.getByRole("combobox", { name: "Mode", exact: true })).toHaveCount(0);
  await page.getByLabel("Close settings").click();
  await expect(dialog).toHaveCount(0);

  // They are not in the composer either: the info pane's agent card owns them.
  await expect(page.getByRole("combobox", { name: "Mode", exact: true })).toHaveCount(0);
  await page.getByLabel("Open info pane").click();
  await expect(page.getByRole("combobox", { name: "Mode", exact: true })).toBeVisible();

  const mcpCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.ListMCPServers"),
  );
  expect(mcpCall).toBeTruthy();
});

test("model selects wait for a provider and list declared plus discovered models", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    configEditor: {
      defaults: { provider: "", model: "stored-model", compaction_model: "stored-compact" },
      subagent: { provider: "", model: "stored-subagent" },
      providers: [
        { name: "openai", models: [{ name: "declared-model" }] },
        { name: "mistral", models: [] },
      ],
    },
  });
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("button", { name: "Agents", exact: true }).click();

  const defaultModel = dialog.getByLabel("Default model");
  const compactionModel = dialog.getByLabel("Compaction model");
  const subagentModel = dialog.getByLabel("Sub-agent model");
  await expect(dialog.getByLabel("Default provider")).toHaveValue("");
  await expect(defaultModel).toBeDisabled();
  await expect(compactionModel).toBeDisabled();
  await expect(subagentModel).toBeDisabled();
  await expect(defaultModel).toHaveValue("stored-model");
  await expect(defaultModel.locator("option").first()).toHaveText("Select a provider first");
  await expect(compactionModel).toHaveValue("stored-compact");
  await expect(subagentModel).toHaveValue("stored-subagent");

  await dialog.getByLabel("Default provider").selectOption("openai");
  await expect(defaultModel).toBeEnabled();
  await expect(compactionModel).toBeEnabled();
  // Declared form models come first; the bridge-discovered list fills the rest.
  await expect(defaultModel.locator("option")).toHaveText([
    "Auto (provider default)",
    "declared-model",
    "gpt-4o",
    "gpt-4o-mini",
    "stored-model",
  ]);
  await defaultModel.selectOption("gpt-4o-mini");
  await expect(defaultModel).toHaveValue("gpt-4o-mini");
  await expect(subagentModel).toBeDisabled();

  await dialog.getByLabel("Sub-agent provider").selectOption("mistral");
  await expect(subagentModel).toBeEnabled();
  await expect(subagentModel.locator("option")).toHaveText([
    "Inherit (blank)",
    "mistral-large-latest",
    "stored-subagent",
  ]);
});

test("model discovery failure leaves the declared models selectable", async ({ page }) => {
  await loadWithMock(page, {
    configEditor: {
      defaults: { provider: "openai", model: "stored-model" },
      providers: [{ name: "openai", models: [{ name: "declared-model" }] }],
    },
  });
  await page.evaluate(() => {
    window.__yaahTest!.on("main.DesktopBridge.ListProviderModels", async () => {
      throw new Error("provider offline");
    });
  });
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("button", { name: "Agents", exact: true }).click();
  const model = dialog.getByLabel("Default model");
  await expect(model).toBeEnabled();
  await expect(model.locator("option")).toHaveText(["Auto (provider default)", "declared-model", "stored-model"]);
});

test("stores provider keys in the system vault and reloads the active session", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
    providerCredentials: [
      {
        name: "openai",
        environmentVariable: "OPENAI_API_KEY",
        source: "missing",
        configured: false,
        editable: true,
      },
      { name: "mistral", source: "oauth", configured: false, editable: false },
    ],
  });
  await page.getByTitle("Chat A").click();
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("button", { name: "Providers", exact: true }).click();
  await expect(dialog.getByText("${OPENAI_API_KEY}", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Authenticate with yaah login.")).toBeVisible();
  await expect(dialog.getByText("No credential information for this provider yet.")).toHaveCount(0);
  const credentialSharesProviderCard = await dialog.evaluate((root) => {
    const save = root.querySelector('[aria-label="Save openai credential"]');
    const name = root.querySelector('[aria-label="Provider 1 name"]');
    return Boolean(save && name && save.closest("li") === name.closest("li"));
  });
  expect(credentialSharesProviderCard).toBe(true);

  await dialog.getByLabel("openai API key").fill("discarded-secret");
  await page.getByLabel("Close settings").click();
  await page.getByLabel("Open settings").click();
  await dialog.getByRole("button", { name: "Providers", exact: true }).click();
  await expect(dialog.getByLabel("openai API key")).toHaveValue("");
  await dialog.getByLabel("openai API key").fill("test-only-secret");
  await dialog.getByRole("button", { name: "Save openai credential" }).click();
  await expect(dialog.getByRole("status")).toContainText("API key saved to the system vault");
  await expect(dialog.getByRole("status")).toContainText("Restarted 1 running workspace");
  await expect(dialog.getByText("System vault", { exact: true })).toBeVisible();
  await expect(dialog.getByLabel("openai API key")).toHaveValue("");
  const saveCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SetProviderCredential"),
  );
  expect(saveCall?.args).toEqual(["openai", "test-only-secret"]);
  expect(
    await page.evaluate(
      () => window.__yaahTest!.calls.filter((c) => c.method === "main.DesktopBridge.SessionLoad").length,
    ),
  ).toBe(2);

  await dialog.getByRole("button", { name: "Delete openai credential" }).click();
  await expect(dialog.getByRole("status")).toContainText("API key deleted from the system vault");
  await expect(dialog.getByText("Not configured", { exact: true })).toBeVisible();
  const deleteCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.DeleteProviderCredential"),
  );
  expect(deleteCall?.args).toEqual(["openai"]);
});

test("loads, edits, and saves the configuration editor", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
    configEditor: {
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
      mcp_servers: [{ name: "filesystem", transport: "stdio", command: "npx", args: ["-y", "server"] }],
    },
  });
  await page.getByTitle("Chat A").click();
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  const save = dialog.getByRole("button", { name: "Save configuration" });

  await dialog.getByRole("button", { name: "Agents", exact: true }).click();
  await expect(dialog.getByLabel("Default model")).toHaveValue("gpt-4o");
  await expect(dialog.getByLabel("Default agent")).toHaveValue("build");
  await expect(dialog.getByLabel("Compaction model")).toHaveValue("openai/gpt-4o-mini");
  await expect(save).toBeDisabled();
  await expect(dialog.getByText("Unsaved changes")).toHaveCount(0);

  await dialog.getByLabel("Default model").selectOption("gpt-4o-mini");
  await dialog.getByLabel("Approval", { exact: true }).selectOption("allow");
  await expect(dialog.getByText("Unsaved changes")).toBeVisible();
  await expect(save).toBeEnabled();
  await expect(dialog.getByLabel("Max iterations")).toHaveValue("50");
  await dialog.getByRole("button", { name: "MCP Servers", exact: true }).click();
  await expect(dialog.getByLabel("MCP server 1 name")).toHaveValue("filesystem");
  await expect(dialog.getByLabel("MCP server 1 args")).toHaveValue("-y\nserver");
  await dialog.getByLabel("MCP server 1 args").fill('-y "my server"');
  await dialog.getByRole("button", { name: "Add MCP server" }).click();
  await dialog.getByLabel("MCP server 2 name").fill("docs");
  await dialog.getByLabel("MCP server 2 transport").selectOption("http");
  await dialog.getByLabel("MCP server 2 url").fill("http://localhost:3333/mcp");
  await dialog.getByRole("button", { name: "Add MCP server" }).click();
  await expect(dialog.getByLabel("MCP server 3 name")).toBeVisible();
  await dialog.getByRole("button", { name: "Remove MCP server 3" }).click();
  await expect(dialog.getByLabel("MCP server 3 name")).toHaveCount(0);

  await save.click();
  await expect(dialog.getByTestId("config-save-status")).toContainText("/mock/.yaah/config.yaml.bak-1");
  await expect(dialog.getByTestId("config-save-status")).toContainText("Restarted 1 running workspace");
  await expect(save).toBeDisabled();

  const saveCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SaveConfigEditor"),
  );
  expect(saveCall?.args).toEqual([
    {
      expected_digest: "digest-1",
      defaults: {
        provider: "openai",
        model: "gpt-4o-mini",
        agent: "build",
        compaction_model: "openai/gpt-4o-mini",
        approval: "allow",
        mcp_approval: "ask",
        mode: "full",
        max_iterations: 50,
        max_turns: 0,
        context_window: 128000,
      },
      subagent: { provider: "", model: "" },
      theme: "dark",
      providers: [{ name: "openai", models: [{ name: "gpt-4o" }, { name: "gpt-4o-mini" }] }],
      mcp_servers: [
        { name: "filesystem", transport: "stdio", command: "npx", args: ["-y", "my server"] },
        { name: "docs", transport: "http", url: "http://localhost:3333/mcp" },
      ],
      permissions: [],
    },
  ]);
  expect(
    await page.evaluate(
      () => window.__yaahTest!.calls.filter((c) => c.method === "main.DesktopBridge.SessionLoad").length,
    ),
  ).toBe(2);
  expect(
    await page.evaluate(
      () => window.__yaahTest!.calls.filter((c) => c.method === "main.DesktopBridge.ListMCPServers").length,
    ),
  ).toBeGreaterThanOrEqual(2);

  // Reopening reads the saved snapshot, so the reloaded form is clean.
  await page.getByLabel("Close settings").click();
  await page.getByLabel("Open settings").click();
  await dialog.getByRole("button", { name: "Agents", exact: true }).click();
  await expect(dialog.getByLabel("Default model")).toHaveValue("gpt-4o-mini");
  await expect(dialog.getByLabel("Approval", { exact: true })).toHaveValue("allow");
  await dialog.getByRole("button", { name: "MCP Servers", exact: true }).click();
  await expect(dialog.getByLabel("MCP server 2 url")).toHaveValue("http://localhost:3333/mcp");
  await expect(save).toBeDisabled();
});

test("sets and clears sub-agent provider and model routing", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
    configEditor: {
      providers: [
        { name: "openai", models: [{ name: "gpt-4o" }] },
        { name: "mistral", models: [{ name: "mistral-large-latest" }] },
      ],
      subagent: { provider: "openai", model: "gpt-4o" },
    },
  });
  await page.getByTitle("Chat A").click();
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("button", { name: "Agents", exact: true }).click();
  await expect(dialog.getByLabel("Sub-agent provider")).toHaveValue("openai");
  await expect(dialog.getByLabel("Sub-agent model")).toHaveValue("gpt-4o");
  await expect(dialog.getByText("Unsaved changes")).toHaveCount(0);

  await dialog.getByLabel("Sub-agent provider").selectOption("mistral");
  await dialog.getByLabel("Sub-agent model").selectOption("mistral-large-latest");
  await expect(dialog.getByText("Unsaved changes")).toBeVisible();
  await dialog.getByRole("button", { name: "Save configuration" }).click();
  await expect(dialog.getByTestId("config-save-status")).toContainText("Configuration saved.");
  let saveCall = await page.evaluate(() =>
    window.__yaahTest!.calls.findLast((c) => c.method === "main.DesktopBridge.SaveConfigEditor"),
  );
  expect(saveCall?.args[0]).toMatchObject({
    subagent: { provider: "mistral", model: "mistral-large-latest" },
  });

  // Clear the model first: with no provider chosen the model select is
  // disabled, so clearing the provider first would strand the stored model.
  await dialog.getByLabel("Sub-agent model").selectOption("");
  await dialog.getByLabel("Sub-agent provider").selectOption("");
  await dialog.getByRole("button", { name: "Save configuration" }).click();
  await expect(dialog.getByTestId("config-save-status")).toContainText("Configuration saved.");
  saveCall = await page.evaluate(() =>
    window.__yaahTest!.calls.findLast((c) => c.method === "main.DesktopBridge.SaveConfigEditor"),
  );
  expect(saveCall?.args[0]).toMatchObject({ subagent: { provider: "", model: "" } });
  await expect(dialog.getByLabel("Sub-agent provider")).toHaveValue("");
  await expect(dialog.getByLabel("Sub-agent model")).toHaveValue("");
  await expect(dialog.getByRole("button", { name: "Save configuration" })).toBeDisabled();
});

test("surfaces configuration validation and save errors and keeps edits", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [],
  });
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  const save = dialog.getByRole("button", { name: "Save configuration" });
  await dialog.getByRole("button", { name: "Agents", exact: true }).click();
  await expect(dialog.getByLabel("Default provider")).toHaveValue("openai");

  await page.evaluate(() => {
    window.__yaahTest!.on("main.DesktopBridge.SaveConfigEditor", async () => {
      throw new Error("permission denied writing config.yaml");
    });
  });

  await dialog.getByLabel("Default provider").selectOption("mistral");
  await save.click();
  await expect(dialog.getByRole("alert")).toContainText("permission denied writing config.yaml");
  await expect(dialog.getByLabel("Default provider")).toHaveValue("mistral");
  await expect(save).toBeEnabled();

  await dialog.getByLabel("Max iterations").fill("many");
  await save.click();
  await expect(dialog.getByRole("alert")).toContainText("Max iterations must be a non-negative whole number.");
  await expect(dialog.getByLabel("Max iterations")).toHaveValue("many");
});

test("closing settings confirms before discarding unsaved changes", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
  });
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("button", { name: "Agents", exact: true }).click();
  await dialog.getByLabel("Default model").selectOption("gpt-4o-mini");
  await expect(dialog.getByText("Unsaved changes")).toBeVisible();

  // The confirmation is in-app: a Wails webview has no window.confirm.
  const discardPrompt = page.getByRole("alertdialog");
  await page.getByLabel("Close settings").click();
  await expect(discardPrompt).toBeVisible();
  await discardPrompt.getByRole("button", { name: "Keep editing" }).click();
  await expect(discardPrompt).toHaveCount(0);
  await expect(dialog).toBeVisible();
  await expect(dialog.getByLabel("Default model")).toHaveValue("gpt-4o-mini");

  await page.getByLabel("Close settings").click();
  await discardPrompt.getByRole("button", { name: "Discard changes" }).click();
  await expect(discardPrompt).toHaveCount(0);
  await expect(dialog).toHaveCount(0);
  await page.getByLabel("Open settings").click();
  await dialog.getByRole("button", { name: "Agents", exact: true }).click();
  await expect(dialog.getByLabel("Default model")).toHaveValue("gpt-4o");
});

test("reloading from disk confirms before discarding unsaved changes", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
  });
  const configEditorCalls = () =>
    page.evaluate(
      () => window.__yaahTest!.calls.filter((c) => c.method === "main.DesktopBridge.GetConfigEditor").length,
    );
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("button", { name: "Agents", exact: true }).click();
  await expect(dialog.getByLabel("Default model")).toHaveValue("gpt-4o");
  const initialCalls = await configEditorCalls();

  // With no edits, Reload from disk reads the saved configuration immediately.
  await dialog.getByRole("button", { name: "Reload from disk" }).click();
  await expect.poll(configEditorCalls).toBe(initialCalls + 1);
  await expect(page.getByRole("alertdialog")).toHaveCount(0);
  await expect(dialog.getByLabel("Default model")).toHaveValue("gpt-4o");

  await dialog.getByLabel("Default model").selectOption("gpt-4o-mini");
  await expect(dialog.getByText("Unsaved changes")).toBeVisible();
  const beforePromptCalls = await configEditorCalls();

  // The confirmation is in-app: a Wails webview has no window.confirm.
  const discardPrompt = page.getByRole("alertdialog");
  await dialog.getByRole("button", { name: "Reload from disk" }).click();
  await expect(discardPrompt).toBeVisible();
  await expect(discardPrompt).toContainText(
    "Reloading from disk discards your unsaved edits and restores the saved configuration.",
  );
  // While the prompt is open, Settings is hidden from the accessibility tree
  // (a modal alert owns the page), so the edit is checked once it is dismissed.
  expect(await configEditorCalls()).toBe(beforePromptCalls);

  await discardPrompt.getByRole("button", { name: "Keep editing" }).click();
  await expect(discardPrompt).toHaveCount(0);
  await expect(dialog.getByLabel("Default model")).toHaveValue("gpt-4o-mini");
  expect(await configEditorCalls()).toBe(beforePromptCalls);

  await dialog.getByRole("button", { name: "Reload from disk" }).click();
  await discardPrompt.getByRole("button", { name: "Discard changes" }).click();
  await expect(discardPrompt).toHaveCount(0);
  await expect.poll(configEditorCalls).toBe(beforePromptCalls + 1);
  await expect(dialog.getByLabel("Default model")).toHaveValue("gpt-4o");
  // Discarding a reload keeps Settings open; only Close dismisses it.
  await expect(dialog).toBeVisible();
  await expect(dialog.getByText("Unsaved changes")).toHaveCount(0);
});

test("edits provider model thinking and reorders permission rules with shared save", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
    configEditor: {
      path: "/mock/.yaah/config.yaml",
      digest: "digest-1",
      providers: [
        {
          name: "openai",
          api: "openai",
          base_url: "https://api.openai.com/v1",
          models: [{ name: "gpt-4o" }, { name: "gpt-4o-mini", thinking: false }],
        },
      ],
      permissions: [
        { tool: "bash", resource: "git push*", effect: "ask" },
        { tool: "bash", resource: "git status", effect: "allow_prefix" },
        { tool: "edit", resource: "*.md", effect: "allow" },
        { tool: "webfetch", effect: "deny" },
      ],
    },
  });
  await page.getByTitle("Chat A").click();
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });

  // Advanced is an explicit disabled placeholder, not a fake page.
  await expect(dialog.getByRole("button", { name: "Advanced (coming later)" })).toBeDisabled();
  await expect(dialog.getByText("Coming later")).toBeVisible();

  await dialog.getByRole("button", { name: "Providers", exact: true }).click();
  await expect(dialog.getByLabel("Provider 1 name")).toBeDisabled();
  await expect(dialog.getByLabel("Provider 1 name")).toHaveValue("openai");
  await expect(dialog.getByLabel("Provider 1 model 2 thinking")).toHaveValue("false");
  await dialog.getByLabel("Provider 1 model 2 thinking").selectOption("true");
  await dialog.getByRole("button", { name: "Add provider" }).click();
  await dialog.getByLabel("Provider 2 name").fill("custom");
  await dialog.getByRole("button", { name: "Add model to provider 2" }).click();
  await dialog.getByLabel("Provider 2 model 1 name").fill("custom-model");
  await dialog.getByLabel("Provider 2 model 1 thinking").selectOption("true");

  await dialog.getByRole("button", { name: "Permissions", exact: true }).click();
  await expect(dialog.getByText(/last matching rule for a tool wins/)).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Move permission rule 3 up" })).toBeDisabled();
  await dialog.getByRole("button", { name: "Move permission rule 2 up" }).click();
  await expect(dialog.getByLabel("Permission rule 1 resource prefix")).toHaveValue("git status");
  await expect(dialog.getByLabel("Permission rule 1 effect")).toHaveValue("allow_prefix");
  await expect(dialog.getByLabel("Permission rule 2 resource glob")).toHaveValue("git push*");
  await dialog.getByRole("button", { name: "Add permission rule" }).click();
  await dialog.getByLabel("Permission rule 5 tool").fill("rm");
  await dialog.getByLabel("Permission rule 5 effect").selectOption("deny");

  await expect(dialog.getByText("Unsaved changes")).toBeVisible();
  await dialog.getByRole("button", { name: "Save configuration" }).click();
  await expect(dialog.getByTestId("config-save-status")).toContainText("Configuration saved.");

  const saveCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SaveConfigEditor"),
  );
  const input = saveCall?.args[0] as { providers: unknown[]; permissions: unknown[] };
  expect(input.providers).toEqual([
    {
      name: "openai",
      api: "openai",
      base_url: "https://api.openai.com/v1",
      models: [{ name: "gpt-4o" }, { name: "gpt-4o-mini", thinking: true }],
    },
    { name: "custom", models: [{ name: "custom-model", thinking: true }] },
  ]);
  expect(input.permissions).toEqual([
    { tool: "bash", resource: "git status", effect: "allow_prefix" },
    { tool: "bash", resource: "git push*", effect: "ask" },
    { tool: "edit", resource: "*.md", effect: "allow" },
    { tool: "webfetch", effect: "deny" },
    { tool: "rm", effect: "deny" },
  ]);
});

test("terminal panel creates a pty, forwards input, and closes it", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [],
  });
  await openTool(page, "Terminal");
  await expect(page.getByTestId("terminal")).toBeVisible();
  await expect
    .poll(async () =>
      page.evaluate(() => window.__yaahTest!.calls.some((c) => c.method === "main.DesktopBridge.TerminalCreate")),
    )
    .toBe(true);
  const createCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.TerminalCreate"),
  );
  expect(createCall?.args[0]).toBe("/mock/old");

  await page.locator(".xterm-helper-textarea").focus();
  await page.keyboard.type("echo hi");
  await expect
    .poll(async () =>
      page.evaluate(() => {
        const typed = window
          .__yaahTest!.calls.filter((c) => c.method === "main.DesktopBridge.TerminalWrite")
          .map((c) => String(c.args[1]))
          .join("");
        return typed.includes("echo hi");
      }),
    )
    .toBe(true);

  await page.getByLabel("Close info pane").click();
  await expect
    .poll(async () =>
      page.evaluate(() => window.__yaahTest!.calls.some((c) => c.method === "main.DesktopBridge.TerminalClose")),
    )
    .toBe(true);
});

test("persists active panel across reload and supports resizing", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
  });
  await openTool(page, "Browser");
  const panel = page.getByTestId("tool-panel");
  await expect(panel).toBeVisible();
  const before = await panel.boundingBox();
  const handle = await page.getByLabel("Resize panel").boundingBox();
  await page.mouse.move(handle!.x + 2, handle!.y + 100);
  await page.mouse.down();
  await page.mouse.move(handle!.x - 78, handle!.y + 100, { steps: 5 });
  await page.mouse.up();
  const after = await panel.boundingBox();
  expect(after!.width).toBeGreaterThan(before!.width + 40);

  await page.reload();
  await expect(page.getByTestId("tool-panel")).toBeVisible();
  await expect(page.getByRole("tab", { name: "Browser view" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByLabel("Browser URL")).toBeVisible();
});

test("browser panel normalizes URLs, navigates history, and opens externally", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [],
  });
  await openTool(page, "Browser");
  await page.getByLabel("Browser URL").fill("example.com");
  await page.getByLabel("Browser URL").press("Enter");
  const frame = page.getByTitle("Browser");
  await expect(frame).toHaveAttribute("src", "https://example.com/");

  await page.getByLabel("Browser URL").fill("https://example.org/docs");
  await page.getByLabel("Go").click();
  await expect(frame).toHaveAttribute("src", "https://example.org/docs");

  await page.getByLabel("Back").click();
  await expect(frame).toHaveAttribute("src", "https://example.com/");

  await page.getByLabel("Open in system browser").click();
  const externalCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.OpenExternalURL"),
  );
  expect(externalCall?.args).toEqual(["https://example.com/"]);

  await page.getByLabel("Browser URL").fill("javascript:alert(1)");
  await page.getByLabel("Go").click();
  await expect(page.getByText("Enter an http(s) URL")).toBeVisible();
});

test("info is the default view, tools stay right-docked, and layout is scoped per workspace", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [
      { id: "ws-old", name: "old", path: "/mock/old" },
      { id: "ws-new", name: "new", path: "/mock/new" },
    ],
    sessions: [],
    mcpServers: [{ name: "filesystem", transport: "stdio", command: "server" }],
  });
  await page.getByLabel("Open info pane").click();
  await expect(page.getByRole("tab", { name: "Info view" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("info-panel")).toContainText("Workspace");
  await expect(page.getByTestId("info-panel")).toContainText("filesystem");

  await openTool(page, "Browser");
  await expect(page.getByLabel("Browser URL")).toBeVisible();
  await openTool(page, "Info");
  await expect(page.getByTestId("info-panel")).toBeVisible();
  await openTool(page, "Browser");

  await page.getByTitle("/mock/new").click();
  await expect(page.getByTestId("tool-panel")).toHaveCount(0);
  await page.getByTitle("/mock/old").click();
  await expect(page.getByLabel("Browser URL")).toBeVisible();

  const textareaBox = await page.locator("textarea").boundingBox();
  const panelBefore = await page.getByTestId("tool-panel").boundingBox();
  expect(panelBefore!.x).toBeGreaterThan(textareaBox!.x);
  await expect(page.getByLabel(/Dock panel/)).toHaveCount(0);

  await page.getByLabel("Close info pane").click();
  await expect(page.getByTestId("tool-panel")).toHaveCount(0);
  await page.getByLabel("Open info pane").click();
  await expect(page.getByRole("tab", { name: "Info view" })).toHaveAttribute("aria-selected", "true");
});

test("closing a workspace closes its terminals", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [
      { id: "ws-old", name: "old", path: "/mock/old" },
      { id: "ws-new", name: "new", path: "/mock/new" },
    ],
    sessions: [],
  });
  await openTool(page, "Terminal");
  await expect
    .poll(async () =>
      page.evaluate(() => window.__yaahTest!.calls.some((c) => c.method === "main.DesktopBridge.TerminalCreate")),
    )
    .toBe(true);
  await page.getByRole("button", { name: "old", exact: true }).hover();
  await page.getByLabel("Remove workspace old").click();
  await expect
    .poll(async () =>
      page.evaluate(() => window.__yaahTest!.calls.some((c) => c.method === "main.DesktopBridge.TerminalClose")),
    )
    .toBe(true);
});

test("follows new output only while the reader is at the bottom", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });
  await page.getByTitle("Chat A").click();

  const streamChunk = (text: string) =>
    page.evaluate((body) => {
      window.__yaahTest!.emit("yaah:stream:ws-old", {
        type: "session_update",
        workspaceId: "ws-old",
        sessionId: "sess-a",
        update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: body } },
      });
    }, text);

  // Fill the transcript past the viewport; the view follows the stream.
  for (let i = 0; i < 40; i += 1) {
    await streamChunk(`line ${i} of a long streaming answer\n\n`);
  }

  const transcript = page.getByTestId("transcript");
  const distanceFromBottom = () => transcript.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight);
  const scrollTop = () => transcript.evaluate((el) => el.scrollTop);

  await expect.poll(distanceFromBottom).toBeLessThan(5);
  await expect(page.getByLabel("Jump to latest")).toHaveCount(0);

  // A real reader scroll (wheel) stops the follow.
  await transcript.hover();
  await page.mouse.wheel(0, -600);
  await expect.poll(distanceFromBottom).toBeGreaterThan(100);
  const parked = await scrollTop();

  await streamChunk("a new chunk while the reader is scrolled up\n\n");
  await expect.poll(scrollTop).toBe(parked);
  expect(await distanceFromBottom()).toBeGreaterThan(100);

  // Detached, the reader is offered the way back; taking it re-sticks and
  // the next chunk follows again.
  const jump = page.getByLabel("Jump to latest");
  await expect(jump).toBeVisible();
  await jump.click();
  await expect.poll(distanceFromBottom).toBeLessThan(5);
  await expect(jump).toHaveCount(0);
  await streamChunk("a chunk after the reader rejoined\n\n");
  await expect.poll(distanceFromBottom).toBeLessThan(5);
});

test("dialogs trap focus and return it to the trigger on close", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [],
  });
  await page.getByLabel("Open settings").click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await expect(dialog).toBeVisible();

  for (let i = 0; i < 15; i += 1) await page.keyboard.press("Tab");
  const focusInsideDialog = await page.evaluate(() => document.activeElement?.closest('[role="dialog"]') !== null);
  expect(focusInsideDialog).toBe(true);

  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  const focusedAfterClose = await page.evaluate(() => document.activeElement?.getAttribute("aria-label"));
  expect(focusedAfterClose).toBe("Open settings");
});

test("windows a long transcript and keeps the reader's place when expanding", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
  });
  await page.getByTitle("Chat A").click();

  await page.evaluate(() => {
    const api = window.__yaahTest!;
    for (let i = 0; i < 120; i += 1) {
      api.emit("yaah:stream:ws-old", {
        type: "session_update",
        workspaceId: "ws-old",
        sessionId: "sess-a",
        update: { sessionUpdate: "user_message_chunk", content: { type: "text", text: `message ${i}` } },
      });
    }
  });

  const transcript = page.getByTestId("transcript");
  const list = page.getByTestId("transcript-list");
  await expect(page.getByText("message 119")).toBeVisible();
  await expect(page.getByText("message 0", { exact: true })).toHaveCount(0);
  // 50 newest items only; the other 70 stay unmounted.
  expect(await list.locator("> *").count()).toBe(50);

  // "Show earlier" is offered only at the top of the scroll, so parked at the
  // streaming tail there is nothing to expand into view.
  await expect(page.getByRole("button", { name: /Show earlier messages \(70 hidden\)/ })).toHaveCount(0);

  // Park at the top and expand: the reader's line stays in view and the window
  // grows to the next 50 items.
  await transcript.evaluate((el) => {
    el.scrollTop = 0;
    el.dispatchEvent(new Event("scroll"));
  });
  await expect(page.getByRole("button", { name: /Show earlier messages \(70 hidden\)/ })).toBeVisible();
  await page.getByRole("button", { name: /Show earlier messages \(70 hidden\)/ }).click();
  await expect(list.locator("> *")).toHaveCount(100);
  await expect(page.getByText("message 70", { exact: true })).toBeVisible();

  // Expand again from the top; the full transcript is now mounted.
  await transcript.evaluate((el) => {
    el.scrollTop = 0;
    el.dispatchEvent(new Event("scroll"));
  });
  await expect(page.getByRole("button", { name: /Show earlier messages \(20 hidden\)/ })).toBeVisible();
  await page.getByRole("button", { name: /Show earlier messages \(20 hidden\)/ }).click();
  await expect(page.getByRole("button", { name: /Show earlier messages/ })).toHaveCount(0);
  await expect(page.getByText("message 0", { exact: true })).toHaveCount(1);
});

test("transcript zoom ladder gates rows and shortcuts step the level", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-z", name: "zoom", path: "/mock/zoom" }],
    sessions: [{ sessionId: "sess-z", title: "Chat Z" }],
  });
  await page.getByTitle("Chat Z").click();

  await page.evaluate(() => {
    const api = window.__yaahTest!;
    const base = { type: "session_update", workspaceId: "ws-z", sessionId: "sess-z" };
    api.emit("yaah:stream:ws-z", {
      ...base,
      update: { sessionUpdate: "user_message_chunk", content: { type: "text", text: "run the checks" } },
    });
    api.emit("yaah:stream:ws-z", {
      ...base,
      update: { sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "weighing options" } },
    });
    api.emit("yaah:stream:ws-z", {
      ...base,
      update: {
        sessionUpdate: "tool_call",
        toolCallId: "tz1",
        title: "bash: go test",
        kind: "execute",
        status: "in_progress",
      },
    });
    api.emit("yaah:stream:ws-z", {
      ...base,
      update: {
        sessionUpdate: "tool_call_update",
        toolCallId: "tz1",
        status: "completed",
        content: [{ type: "content", content: { type: "text", text: "all tests green" } }],
        locations: [],
      },
    });
    api.emit("yaah:stream:ws-z", {
      ...base,
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "checks pass" } },
    });
  });

  // Default rung (1: Summary): prompts and model text, one-line tool row,
  // thinking as a stub — never the reasoning body.
  await expect(page.getByText("run the checks")).toBeVisible();
  await expect(page.getByText("checks pass")).toBeVisible();
  // The row labels by tool name, not by the ACP title's free text.
  await expect(page.getByRole("button", { name: /bash/ })).toBeVisible();
  await expect(page.getByText("all tests green")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Expand reasoning" })).toBeVisible();
  await expect(page.getByText("weighing options")).toHaveCount(0);

  // Output rung (0): only prompts and model text remain.
  await page.keyboard.press("Control+Shift+Minus");
  await expect(page.getByRole("button", { name: /bash/ })).toHaveCount(0);
  await expect(page.getByTestId("thinking-block")).toHaveCount(0);
  await expect(page.getByText("run the checks")).toBeVisible();

  // Full rung (3): tool cards open with their content and the reasoning
  // body paints. The header select tracks the level.
  await page.keyboard.press("Control+Shift+Equal");
  await page.keyboard.press("Control+Shift+Equal");
  await page.keyboard.press("Control+Shift+Equal");
  await expect(page.getByText("all tests green")).toBeVisible();
  await expect(page.getByText("weighing options")).toBeVisible();
  await expect(page.getByLabel("Transcript zoom")).toContainText("3: Full");

  // Detail (2) still paints reasoning but collapses the tool card again.
  await page.keyboard.press("Control+Shift+Minus");
  await expect(page.getByText("weighing options")).toBeVisible();
  await expect(page.getByText("all tests green")).toHaveCount(0);

  // Reset lands on the default rung.
  await page.keyboard.press("Control+Shift+0");
  await expect(page.getByLabel("Transcript zoom")).toContainText("1: Summary");
  await expect(page.getByRole("button", { name: "Expand reasoning" })).toBeVisible();
  await expect(page.getByText("weighing options")).toHaveCount(0);
});

test("a thinking block toggles its body independent of the zoom level", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-t", name: "think", path: "/mock/think" }],
    sessions: [{ sessionId: "sess-t", title: "Chat T" }],
  });
  await page.getByTitle("Chat T").click();

  await page.evaluate(() => {
    const api = window.__yaahTest!;
    const base = { type: "session_update", workspaceId: "ws-t", sessionId: "sess-t" };
    api.emit("yaah:stream:ws-t", {
      ...base,
      update: { sessionUpdate: "user_message_chunk", content: { type: "text", text: "why is it failing" } },
    });
    api.emit("yaah:stream:ws-t", {
      ...base,
      update: { sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "the fixture env leaks" } },
    });
    api.emit("yaah:stream:ws-t", {
      ...base,
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "env leakage" } },
    });
  });

  // Summary (1) shows the stub; a click on its header paints the body even
  // though the rung alone would not, and clicking again collapses it.
  await expect(page.getByRole("button", { name: "Expand reasoning" })).toBeVisible();
  await expect(page.getByText("the fixture env leaks")).toHaveCount(0);
  await page.getByRole("button", { name: "Expand reasoning" }).click();
  await expect(page.getByText("the fixture env leaks")).toBeVisible();
  await expect(page.getByRole("button", { name: "Collapse reasoning" })).toBeVisible();
  await page.getByRole("button", { name: "Collapse reasoning" }).click();
  await expect(page.getByText("the fixture env leaks")).toHaveCount(0);
});

test("the zoom hint closes when the zoom select opens, so a level can be picked", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-z", name: "zoom", path: "/mock/zoom" }],
    sessions: [{ sessionId: "sess-z", title: "Zoom chat" }],
  });
  await page.getByTitle("Zoom chat").click();

  const trigger = page.getByLabel("Transcript zoom");
  await trigger.hover();
  const hint = page.getByRole("tooltip");
  await expect(hint).toBeVisible();
  await expect(hint).toContainText("Transcript detail");

  // Opening the menu takes the hint down: it used to float over the menu and
  // swallow the click on the first option.
  await trigger.click();
  await expect(page.getByRole("option", { name: "0: Output" })).toBeVisible();
  await expect(hint).toHaveCount(0);
  await page.getByRole("option", { name: "0: Output" }).click();
  await expect(trigger).toContainText("0: Output");

  // Reopening still works and the hint does not come back over the menu.
  await trigger.hover();
  await trigger.click();
  await expect(hint).toHaveCount(0);
  await page.getByRole("option", { name: "1: Summary" }).click();
  await expect(trigger).toContainText("1: Summary");
});

test("info pane tab labels keep space from their icons", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-i", name: "icons", path: "/mock/icons" }],
    sessions: [{ sessionId: "sess-i", title: "Icons chat" }],
  });
  await page.getByTitle("Icons chat").click();

  await openTool(page, "Info");
  const tab = page.getByRole("tab", { name: "Info view" });
  await expect(tab).toBeVisible();
  const gap = await tab.evaluate(
    (el) => parseFloat(getComputedStyle(el.querySelector(".rt-TabsTriggerInner")!).gap) || 0,
  );
  expect(gap).toBeGreaterThanOrEqual(3);
});

test("the prompt surface stays flat while no session is open", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-n", name: "no-session", path: "/mock/ns" }],
    sessions: [],
  });
  await page.getByRole("button", { name: "no-session", exact: true }).click();

  const prompt = page.getByLabel("Prompt");
  await expect(prompt).toBeDisabled();
  const surface = await prompt.evaluate((el) => {
    const cs = getComputedStyle(el.closest(".rt-TextAreaRoot")!);
    return { image: cs.backgroundImage, color: cs.backgroundColor };
  });
  expect(surface.image).toBe("none");
  expect(surface.color).toBe("rgba(0, 0, 0, 0)");
});

test("info pane shows agent and sub-agent token usage from usage_update meta", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-u", name: "usage", path: "/mock/usage" }],
    sessions: [{ sessionId: "sess-u", title: "Usage chat" }],
  });
  await page.getByTitle("Usage chat").click();
  await openTool(page, "Info");

  await page.evaluate(() => {
    window.__yaahTest!.emit("yaah:stream:ws-u", {
      type: "session_update",
      workspaceId: "ws-u",
      sessionId: "sess-u",
      update: {
        sessionUpdate: "usage_update",
        used: 2000,
        size: 8000,
        _meta: {
          agent: { promptTokens: 1500, promptTokensInclusive: 1500, completionTokens: 400, totalTokens: 1900 },
          sub: {
            promptTokens: 9000,
            promptTokensInclusive: 9500,
            completionTokens: 1200,
            cachedPromptTokens: 500,
            totalTokens: 10200,
          },
        },
      },
    });
  });

  const panel = page.getByTestId("info-panel");
  await expect(panel.getByText("Usage", { exact: true })).toBeVisible();
  await expect(panel.getByText("Subagents Usage", { exact: true })).toBeVisible();
  await expect(panel.getByText("1,500", { exact: true })).toBeVisible();
  await expect(panel.getByText("400", { exact: true })).toBeVisible();
  await expect(panel.getByText("1,900", { exact: true })).toBeVisible();
  await expect(panel.getByText("9,000", { exact: true })).toBeVisible();
  await expect(panel.getByText("1,200", { exact: true })).toBeVisible();
  await expect(panel.getByText("10,200", { exact: true })).toBeVisible();
  await expect(panel.getByText("5%", { exact: true })).toBeVisible();
});
