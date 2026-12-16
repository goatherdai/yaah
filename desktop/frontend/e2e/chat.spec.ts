import { expect, test, type Page } from "@playwright/test";

interface MockOptions {
  sessions?: Array<{ sessionId: string; title?: string }>;
  configOptions?: unknown[];
  workspaces?: Array<{ id: string; name: string; path: string }>;
  workflows?: Array<{ name: string; path: string }>;
  mcpServers?: Array<{ name: string; transport: string; command?: string; args?: string[]; url?: string }>;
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
  await page.getByRole("button", { name: "Add workspace…" }).click();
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
    api.emit("yaah:stream:ws-1", {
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

  await expect(page.getByText("Hello world")).toBeVisible();
  await expect(page.locator("strong")).toHaveText("bold");
  await expect(page.getByText("completed")).toBeVisible();
  await expect(page.getByTestId("diff-view")).toBeVisible();
  await expect(page.getByText("const a = 2")).toBeVisible();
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

  await page.getByRole("combobox", { name: "Mode" }).click();
  await page.getByRole("option", { name: "Read-only" }).click();
  const configCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SetConfigOption"),
  );
  expect(configCall?.args).toEqual(["ws-old", "sess-old", "mode", "plan"]);

  await page.getByLabel("search sessions").fill("zzz");
  await expect(page.getByRole("button", { name: "Old chat", exact: true })).toHaveCount(0);
  await page.getByLabel("search sessions").fill("old");
  await expect(page.getByRole("button", { name: "Old chat", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Delete session Old chat" }).click();
  await expect(page.getByRole("button", { name: "Old chat", exact: true })).toHaveCount(0);
  const deleteCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SessionDelete"),
  );
  expect(deleteCall?.args).toEqual(["ws-old", "sess-old"]);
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
        window.__yaahTest!.calls
          .filter((c) => c.method === "main.DesktopBridge.OpenWorkspace")
          .map((c) => c.args),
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
  await page.getByLabel("Pin session Chat B").click();
  await expect(page.getByText("Pinned")).toBeVisible();

  await page.getByLabel("Rename session Chat B").click();
  const renameInput = page.getByLabel("Rename Chat B");
  await renameInput.fill("Beta");
  await renameInput.press("Enter");
  await expect(page.getByTitle("Chat B")).toContainText("Beta");

  await page.getByLabel("Archive session Beta").click();
  await expect(page.getByText("Archived")).toBeVisible();
  await expect(page.getByLabel("Unarchive session Beta")).toBeVisible();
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
  await expect(page.getByText("/tmp/x")).toBeVisible();
});

test("command palette lists app commands and skills and runs compact/steer", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
    workflows: [{ name: "review", path: "/mock/workflows/review.yaml" }],
  });
  await page.getByTitle("Chat A").click();
  await page.evaluate(() => {
    window.__yaahTest!.emit("yaah:stream:ws-old", {
      type: "session_update",
      workspaceId: "ws-old",
      sessionId: "sess-a",
      update: {
        sessionUpdate: "available_commands_update",
        availableCommands: [
          { name: "skill-one", description: "Does one", input: { hint: "query" } },
        ],
      },
    });
  });

  await page.getByLabel("Open command palette").click();
  const palette = page.getByRole("dialog", { name: "Command palette" });
  await expect(page.getByLabel("palette search")).toBeVisible();
  await expect(palette.getByRole("button", { name: "New session" })).toBeVisible();
  await expect(palette.getByRole("button", { name: /Compact context/ })).toBeVisible();
  await expect(palette.getByRole("button", { name: /Open Git panel/ })).toBeVisible();
  await expect(page.getByText("/skill-one")).toBeVisible();
  await expect(palette.getByText("Workflows")).toHaveCount(0);

  await page.getByLabel("palette search").fill("skill");
  await page.getByRole("button", { name: /skill-one/ }).click();
  await expect(page.locator("textarea")).toHaveValue("/skill-one ");

  await page.getByLabel("Open command palette").click();
  await page.getByLabel("palette search").fill("compact");
  await palette.getByRole("button", { name: /Compact context/ }).click();
  const compactCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SessionCompact"),
  );
  expect(compactCall?.args).toEqual(["ws-old", "sess-a"]);

  await page.locator("textarea").fill("hello");
  await page.locator("textarea").press("Enter");
  await page.getByLabel("Open command palette").click();
  await page.getByLabel("palette search").fill("steer");
  await palette.getByRole("button", { name: /Steer current turn/ }).click();
  const steerDialog = page.getByRole("dialog", { name: "Steer current turn" });
  await steerDialog.getByLabel("prompt text").fill("focus on tests");
  await steerDialog.getByRole("button", { name: "Submit" }).click();
  const steerCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SessionSteer"),
  );
  expect(steerCall?.args).toEqual(["ws-old", "sess-a", "focus on tests"]);

  await page.evaluate(() => {
    for (const resolve of (window as any).__promptResolvers as Array<(v: unknown) => void>) {
      resolve({ stopReason: "end_turn" });
    }
  });
  await expect(page.getByRole("button", { name: "Send" })).toBeVisible();
});

test("workflow picker lists workflows and inserts a run prompt", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [{ sessionId: "sess-a", title: "Chat A" }],
    workflows: [{ name: "review", path: "/mock/workflows/review.yaml" }],
  });
  await page.getByTitle("Chat A").click();
  const workflowCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.ListWorkflows"),
  );
  expect(workflowCall?.args).toEqual(["ws-old", "/mock/old"]);

  await page.getByLabel("Open workflows").click();
  const dialog = page.getByRole("dialog", { name: "Workflows" });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByText("review", { exact: true })).toBeVisible();
  await dialog.getByLabel("workflow search").fill("rev");
  await dialog.getByRole("button", { name: /review/ }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.locator("textarea")).toHaveValue('Run the workflow "review".');
});

test("settings panel shows session config, workspaces, MCP servers and shortcuts", async ({ page }) => {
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
  await expect(dialog.getByText("/mock/old")).toBeVisible();
  await expect(dialog.getByText("filesystem")).toBeVisible();
  await expect(dialog.getByText("npx -y server")).toBeVisible();
  await expect(dialog.getByText("http://localhost:3333/mcp")).toBeVisible();
  await expect(dialog.getByText("Open command palette")).toBeVisible();

  await dialog.getByRole("combobox", { name: "Mode" }).click();
  await page.getByRole("option", { name: "Read-only" }).click();
  const configCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SetConfigOption"),
  );
  expect(configCall?.args).toEqual(["ws-old", "sess-a", "mode", "plan"]);

  const mcpCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.ListMCPServers"),
  );
  expect(mcpCall).toBeTruthy();

  await page.getByLabel("Close settings").click();
  await expect(dialog).toHaveCount(0);
});

test("git and files panels show repo status, diff, commit and file preview", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [],
    gitStatus: {
      branch: "main",
      ahead: 1,
      behind: 0,
      files: [{ path: "a.ts", status: "M", staged: false }],
    },
    gitDiff: "--- a/a.ts\n+++ b/a.ts\n-old\n+new",
    gitLog: [{ hash: "abc1234", author: "Dev", date: "2 minutes ago", subject: "initial" }],
    files: ["a.ts", "src/app.ts"],
    filesTruncated: true,
    fileContents: {
      "a.ts": "export const a = 1;\n",
      "src/app.ts": "console.log('hi');\n",
    },
  });
  await openTool(page, "Git");
  await expect(page.getByText("main", { exact: true })).toBeVisible();
  await expect(page.getByText("initial")).toBeVisible();
  await page.getByTitle("a.ts").click();
  await expect(page.getByText("+new")).toBeVisible();

  await page.getByLabel("Commit message").fill("fix: update a");
  await page.getByRole("button", { name: "Commit", exact: true }).click();
  const commitCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.GitCommit"),
  );
  expect(commitCall?.args).toEqual(["/mock/old", "fix: update a"]);

  await openTool(page, "Files");
  await expect(page.getByText("File list truncated")).toBeVisible();
  await expect(page.getByTitle("src", { exact: true })).toBeVisible();
  await expect(page.getByTitle("src/app.ts")).toBeVisible();
  await page.getByTitle("src", { exact: true }).click();
  await expect(page.getByTitle("src/app.ts")).toHaveCount(0);
  await page.getByTitle("src", { exact: true }).click();
  await expect(page.getByTitle("src/app.ts")).toBeVisible();
  await page.getByLabel("Filter files").fill("app");
  await expect(page.getByTitle("src/app.ts")).toBeVisible();
  await page.getByTitle("src/app.ts").click();
  await expect(page.getByText("console.log('hi');")).toBeVisible();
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
      page.evaluate(() =>
        window.__yaahTest!.calls.some((c) => c.method === "main.DesktopBridge.TerminalCreate"),
      ),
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
        const typed = window.__yaahTest!.calls
          .filter((c) => c.method === "main.DesktopBridge.TerminalWrite")
          .map((c) => String(c.args[1]))
          .join("");
        return typed.includes("echo hi");
      }),
    )
    .toBe(true);

  await page.getByLabel("Close info pane").click();
  await expect
    .poll(async () =>
      page.evaluate(() =>
        window.__yaahTest!.calls.some((c) => c.method === "main.DesktopBridge.TerminalClose"),
      ),
    )
    .toBe(true);
});

test("persists active panel across reload and supports resizing", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    files: ["a.ts"],
  });
  await openTool(page, "Files");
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
  await expect(page.getByLabel("Filter files")).toBeVisible();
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

test("sessions panel lists persisted state.db sessions and reads messages", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [],
    storedSessions: [
      {
        id: "sess-a",
        title: "Stored A",
        model: "p/m",
        cwd: "/mock/old",
        startedAt: 100,
        updatedAt: 200,
        tokensIn: 120,
        tokensOut: 45,
        tokensCached: 0,
        tokensReasoning: 0,
        messageCount: 2,
      },
    ],
    storedMessages: [
      { role: "user", content: "stored question", timestamp: 100 },
      { role: "assistant", content: "stored answer", timestamp: 200 },
    ],
  });
  await openTool(page, "History");
  await expect(page.getByText("Stored A")).toBeVisible();
  const listCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.ListStoredSessions"),
  );
  expect(listCall?.args).toEqual(["/mock/old"]);
  await page.getByTitle("Stored A").click();
  await expect(page.getByText("stored question")).toBeVisible();
  await expect(page.getByText("stored answer")).toBeVisible();
});

test("traces panel lists trace records and shows payload", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [],
    traceRecords: [
      {
        recordId: "rec-1",
        schemaRef: "yaah.tool.v1",
        mode: "capture",
        committedAt: "2026-12-16T10:00:00Z",
        body: '{"tool":"bash"}',
      },
    ],
  });
  await openTool(page, "Traces");
  await expect(page.getByText("yaah.tool.v1")).toBeVisible();
  const call = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.ListTraceRecords"),
  );
  expect(call?.args).toEqual([100]);
  await page.getByTitle("rec-1").click();
  await expect(page.getByText('"tool": "bash"')).toBeVisible();
});

test("workflow panel renders a workflow DAG from the loaded graph", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [],
    workflows: [{ name: "fix-bug", path: "/mock/old/workflows/fix-bug.yaml" }],
    workflowGraph: {
      name: "fix-bug",
      nodes: [
        { id: "triage", kind: "delegate", role: "analyst", depth: 0 },
        { id: "implement", kind: "delegate", role: "developer", depth: 0 },
        { id: "repair", kind: "loop", depth: 0 },
      ],
      edges: [
        { from: "triage", to: "implement" },
        { from: "implement", to: "repair" },
      ],
    },
  });
  await openTool(page, "DAG");
  await page.getByTitle("/mock/old/workflows/fix-bug.yaml").click();
  await expect(page.getByTestId("workflow-dag")).toBeVisible();
  await expect(page.getByText("triage")).toBeVisible();
  await expect(page.getByText("delegate · analyst")).toBeVisible();
  const call = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.LoadWorkflowGraph"),
  );
  expect(call?.args).toEqual(["/mock/old/workflows/fix-bug.yaml"]);
});

test("info is the default view, tools stay right-docked, and layout is scoped per workspace", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [
      { id: "ws-old", name: "old", path: "/mock/old" },
      { id: "ws-new", name: "new", path: "/mock/new" },
    ],
    sessions: [],
    files: ["a.ts"],
    mcpServers: [{ name: "filesystem", transport: "stdio", command: "server" }],
  });
  await page.getByLabel("Open info pane").click();
  await expect(page.getByRole("tab", { name: "Info view" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("info-panel")).toContainText("Workspace");
  await expect(page.getByTestId("info-panel")).toContainText("filesystem");

  await openTool(page, "Files");
  await expect(page.getByLabel("Filter files")).toBeVisible();
  await openTool(page, "Info");
  await expect(page.getByTestId("info-panel")).toBeVisible();
  await openTool(page, "Files");

  await page.getByTitle("/mock/new").click();
  await expect(page.getByTestId("tool-panel")).toHaveCount(0);
  await page.getByTitle("/mock/old").click();
  await expect(page.getByLabel("Filter files")).toBeVisible();

  const textareaBox = await page.locator("textarea").boundingBox();
  const panelBefore = await page.getByTestId("tool-panel").boundingBox();
  expect(panelBefore!.x).toBeGreaterThan(textareaBox!.x);
  await expect(page.getByLabel(/Dock panel/)).toHaveCount(0);

  await page.getByLabel("Close info pane").click();
  await expect(page.getByTestId("tool-panel")).toHaveCount(0);
  await page.getByLabel("Open info pane").click();
  await expect(page.getByRole("tab", { name: "Info view" })).toHaveAttribute("aria-selected", "true");
});

test("supervision panel lists supervision trace records", async ({ page }) => {
  await loadWithMock(page, {
    workspaces: [{ id: "ws-old", name: "old", path: "/mock/old" }],
    sessions: [],
    supervisionRecords: [
      {
        recordId: "sup-1",
        schemaRef: "yaah.supervision.intervention.v1",
        mode: "capture",
        committedAt: "2026-12-16T10:00:00Z",
        body: '{"rule":"high_error_rate"}',
      },
    ],
  });
  await openTool(page, "Supervision");
  await expect(page.getByText("yaah.supervision.intervention.v1")).toBeVisible();
  const call = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.ListSupervisionRecords"),
  );
  expect(call?.args).toEqual([100]);
  await page.getByTitle("sup-1").click();
  await expect(page.getByText('"rule": "high_error_rate"')).toBeVisible();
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
  await page.getByLabel("Remove workspace old").click();
  await expect
    .poll(async () =>
      page.evaluate(() =>
        window.__yaahTest!.calls.some((c) => c.method === "main.DesktopBridge.TerminalClose"),
      ),
    )
    .toBe(true);
});
