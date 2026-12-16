import { expect, test, type Page } from "@playwright/test";

interface MockOptions {
  sessions?: Array<{ sessionId: string; title?: string }>;
  configOptions?: unknown[];
}

async function installMock(page: Page, options: MockOptions = {}) {
  await page.evaluate((opts) => {
    const api = window.__yaahTest!;
    api.clearHandlers();
    (window as any).__promptResolvers = [];
    api.on("main.DesktopBridge.OpenWorkspace", async () => undefined);
    api.on("main.DesktopBridge.PickWorkspaceDirectory", async () => "/mock/workspace");
    api.on("main.DesktopBridge.SessionList", async () => ({ sessions: opts.sessions ?? [] }));
    api.on("main.DesktopBridge.SessionNew", async () => ({
      sessionId: "sess-new",
      configOptions: opts.configOptions ?? [],
    }));
    api.on("main.DesktopBridge.SessionLoad", async () => ({
      configOptions: opts.configOptions ?? [],
    }));
    api.on("main.DesktopBridge.SessionPrompt", () => {
      return new Promise((resolve) => {
        (window as any).__promptResolvers.push(resolve);
      });
    });
    api.on("main.DesktopBridge.SessionCancel", async () => undefined);
    api.on("main.DesktopBridge.SetConfigOption", async (_w: unknown, _s: unknown, _c: unknown, value: unknown) => [
      {
        id: "mode",
        name: "Mode",
        type: "select",
        currentValue: value,
        options: [
          { value: "build", name: "Full" },
          { value: "plan", name: "Read-only" },
        ],
      },
    ]);
    api.on("main.DesktopBridge.RespondPermission", async () => undefined);
    api.on("main.DesktopBridge.RespondElicitation", async () => undefined);
  }, options);
}

test("streams assistant text and tool cards, then answers permission and elicitation", async ({ page }) => {
  await page.goto("/");
  await installMock(page);
  await page.getByRole("button", { name: "Browse…" }).click();
  await expect(page.getByLabel("workspace directory")).toHaveValue("/mock/workspace");
  await page.getByLabel("workspace directory").fill("/tmp/ws");
  await page.getByRole("button", { name: "Open workspace" }).click();
  await expect(page.getByRole("button", { name: "New session" })).toBeVisible();
  await page.getByRole("button", { name: "New session" }).click();
  await expect(page.locator("textarea")).toBeEnabled();

  await page.locator("textarea").fill("hello");
  await page.locator("textarea").press("Enter");

  await page.evaluate(() => {
    const api = window.__yaahTest!;
    const base = { type: "session_update", workspaceId: "primary", sessionId: "sess-new" };
    api.emit("yaah:stream:primary", {
      ...base,
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "Hello " } },
    });
    api.emit("yaah:stream:primary", {
      ...base,
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "world" } },
    });
    api.emit("yaah:stream:primary", {
      ...base,
      update: { sessionUpdate: "tool_call", toolCallId: "tc1", title: "bash", status: "pending" },
    });
    api.emit("yaah:stream:primary", {
      ...base,
      update: { sessionUpdate: "tool_call_update", toolCallId: "tc1", status: "completed" },
    });
    api.emit("yaah:stream:primary", {
      type: "permission_request",
      workspaceId: "primary",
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
  await expect(page.getByText("completed")).toBeVisible();
  await expect(page.getByText("Permission requested")).toBeVisible();
  await page.getByRole("button", { name: "Allow" }).click();

  const permissionCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.RespondPermission"),
  );
  expect(permissionCall?.args).toEqual(["primary", "42", "allow_once"]);
  await expect(page.getByText("Permission requested")).toBeHidden();

  await page.evaluate(() => {
    window.__yaahTest!.emit("yaah:stream:primary", {
      type: "elicitation_request",
      workspaceId: "primary",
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
  expect(elicitationCall?.args).toEqual(["primary", '"req-1"', "accept", '{"answer":"beta"}']);

  await page.evaluate(() => {
    for (const resolve of (window as any).__promptResolvers as Array<(v: unknown) => void>) {
      resolve({ stopReason: "end_turn" });
    }
  });
  await expect(page.getByRole("button", { name: "Send" })).toBeVisible();
});

test("loads a saved session, replays history, and switches config options", async ({ page }) => {
  await page.goto("/");
  await installMock(page, {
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
  await page.getByLabel("workspace directory").fill("/tmp/ws");
  await page.getByRole("button", { name: "Open workspace" }).click();
  await page.getByRole("button", { name: "Old chat" }).click();

  await page.evaluate(() => {
    const api = window.__yaahTest!;
    const base = { type: "session_update", workspaceId: "primary", sessionId: "sess-old" };
    api.emit("yaah:stream:primary", {
      ...base,
      update: { sessionUpdate: "user_message_chunk", content: { type: "text", text: "earlier question" } },
    });
    api.emit("yaah:stream:primary", {
      ...base,
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "earlier answer" } },
    });
  });

  await expect(page.getByText("earlier question")).toBeVisible();
  await expect(page.getByText("earlier answer")).toBeVisible();

  await page.getByLabel("Mode").selectOption("plan");
  const configCall = await page.evaluate(() =>
    window.__yaahTest!.calls.find((c) => c.method === "main.DesktopBridge.SetConfigOption"),
  );
  expect(configCall?.args).toEqual(["primary", "sess-old", "mode", "plan"]);
});
