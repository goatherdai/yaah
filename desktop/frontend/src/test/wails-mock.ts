import type {
  ConfigEditorDefaults,
  ConfigEditorInput,
  ConfigEditorMCPServer,
  ConfigEditorPermission,
  ConfigEditorSnapshot,
  ConfigEditorProvider,
  ProviderCredentialInfo,
} from "../types/settings";

// Browser test double for @wailsio/runtime, aliased in Vite's test mode.
// E2E tests seed window.__yaahSeed before page load; the mock installs the
// default DesktopBridge handlers so the app sees a working bridge on mount.
type EventHandler = (event: { data: unknown }) => void;
type MethodHandler = (...args: unknown[]) => unknown;

interface ConfigEditorSeed {
  path?: string;
  digest?: string;
  defaults?: Partial<ConfigEditorDefaults>;
  subagent?: ConfigEditorSnapshot["subagent"];
  theme?: string;
  providers?: ConfigEditorProvider[];
  mcp_servers?: ConfigEditorMCPServer[];
  permissions?: ConfigEditorPermission[];
  agents?: string[];
  themes?: string[];
}

interface SeedOptions {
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
  configEditor?: ConfigEditorSeed;
  gitStatus?: unknown;
  gitDiff?: string;
  gitLog?: unknown[];
  gitBranches?: unknown[];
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

const listeners = new Map<string, Set<EventHandler>>();
const methods = new Map<string, MethodHandler>();
const calls: Array<{ method: string; args: unknown[] }> = [];

export type CancellablePromise<T> = Promise<T>;

export const Call = {
  async ByName(name: string, ...args: unknown[]) {
    calls.push({ method: name, args });
    const handler = methods.get(name);
    if (!handler) throw new Error(`no mock handler for ${name}`);
    return await handler(...args);
  },
};

// Creation helpers used by generated Wails bindings, mirroring
// @wailsio/runtime's create.js so generated model wrappers see the same
// plain JSON objects the mock handlers return.
export const Create = {
  Any: (source: unknown) => source,
  ByteSlice: (source: unknown) => (source == null ? "" : source),
  Array: (element: (source: any) => unknown) => (source: any) => {
    // Go marshals nil slices as null; mock handlers may omit the key entirely.
    if (source == null) return [];
    for (let i = 0; i < source.length; i++) {
      source[i] = element(source[i]);
    }
    return source;
  },
  Map: (key: (source: any) => unknown, value: (source: any) => unknown) => (source: any) => {
    if (source === null) return {};
    for (const k in source) {
      source[k] = value(source[k]);
    }
    return source;
  },
  Nullable: (element: (source: any) => unknown) => (source: any) => (source === null ? null : element(source)),
  Struct:
    (createField: Record<string, (source: any) => unknown>) =>
    <U extends Record<string, any>>(source: any): U => {
      for (const name in createField) {
        if (name in source) {
          source[name] = createField[name](source[name]);
        }
      }
      return source as U;
    },
  DateFromTime: (source: unknown) => new Date(String(source)),
  Events: {} as Record<string, (source: any) => unknown>,
};

export const Events = {
  On(name: string, callback: EventHandler) {
    const set = listeners.get(name) ?? new Set<EventHandler>();
    set.add(callback);
    listeners.set(name, set);
    return () => {
      set.delete(callback);
    };
  },
};

declare global {
  interface Window {
    __yaahTest?: {
      on(method: string, handler: MethodHandler): void;
      clearHandlers(): void;
      emit(name: string, data: unknown): void;
      calls: Array<{ method: string; args: unknown[] }>;
    };
    __yaahSeed?: SeedOptions;
  }
}

function installDefaultHandlers(seed: SeedOptions) {
  let workspaces = [...(seed.workspaces ?? [])];
  let sessions = [...(seed.sessions ?? [])];
  let providerCredentials = [...(seed.providerCredentials ?? [])];
  let mcpServers: ConfigEditorMCPServer[] = (seed.mcpServers ?? []).map((server) => ({ ...server }));
  let configEditorDigestCounter = 0;
  let configEditorSnapshot: ConfigEditorSnapshot = {
    path: seed.configEditor?.path ?? "/mock/.yaah/config.yaml",
    digest: seed.configEditor?.digest ?? "config-digest-1",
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
      ...(seed.configEditor?.defaults ?? {}),
    },
    subagent: seed.configEditor?.subagent ?? { provider: "", model: "" },
    theme: seed.configEditor?.theme ?? "dark",
    providers: seed.configEditor?.providers ?? [
      {
        name: "openai",
        display_name: "OpenAI",
        api: "openai",
        base_url: "https://api.openai.com/v1",
        models: [{ name: "gpt-4o" }, { name: "gpt-4o-mini" }],
      },
      { name: "mistral", models: [{ name: "mistral-large-latest" }] },
    ],
    mcp_servers: seed.configEditor?.mcp_servers ?? mcpServers,
    permissions: seed.configEditor?.permissions ?? [],
    agents: seed.configEditor?.agents ?? ["build", "plan", "architect", "code-reviewer", "project-manager"],
    themes: seed.configEditor?.themes ?? ["default", "dark", "light", "solarized"],
  };
  (window as unknown as { __promptResolvers: unknown[] }).__promptResolvers = [];
  methods.set("main.DesktopBridge.ListWorkspaces", async () => workspaces);
  methods.set("main.DesktopBridge.GetTheme", async () => ({
    name: "default",
    appearance: "dark",
    accent: "sky",
    gray: "slate",
    headingHex: "#00ffff",
    surroundBgHex: "#262626",
    conversationBgHex: "#080d18",
    markdown: {
      headings: ["#00ffff", "#00ffff", "#00ffff", "#00ffff", "#00ffff", "#00ffff"],
      link: "#00ffff",
      codeFg: "#cc99ff",
      quoteFg: "#9988bb",
      hr: "#888888",
    },
    toolColors: {},
    mcpTool: "#64748b",
    conversationFgHex: "#e2e8f0",
    surroundFgHex: "#e2e8f0",
    secondaryHex: "#94a3b8",
    dimHex: "#64748b",
    surroundPaneHex: "",
    paneHeaderHex: "",
    surroundPanelHex: "",
    conversationSurfaceHex: "",
    conversationInsetHex: "",
    selectionHex: "",
    statusSuccessHex: "",
    statusDangerHex: "",
    statusInfoHex: "",
    statusWarningHex: "",
    user: "#0284c7",
  }));
  methods.set("main.DesktopBridge.AddWorkspace", async (dir) => {
    const ws = { id: "ws-1", name: "workspace", path: String(dir) };
    workspaces = [...workspaces.filter((w) => w.id !== ws.id), ws];
    return ws;
  });
  methods.set("main.DesktopBridge.RemoveWorkspace", async (id) => {
    workspaces = workspaces.filter((w) => w.id !== id);
  });
  methods.set("main.DesktopBridge.OpenWorkspace", async () => undefined);
  methods.set("main.DesktopBridge.PickWorkspaceDirectory", async () => seed.pickDir ?? "/mock/workspace");
  methods.set("main.DesktopBridge.ListWorkflows", async () => ({ workflows: seed.workflows ?? [] }));
  methods.set("main.DesktopBridge.ListMCPServers", async () => mcpServers);
  methods.set("main.DesktopBridge.ListProviderCredentials", async () => providerCredentials);
  methods.set("main.DesktopBridge.ListProviderModels", async (provider) => {
    switch (String(provider)) {
      case "openai":
        return ["gpt-4o", "gpt-4o-mini"];
      case "mistral":
        return ["mistral-large-latest"];
      default:
        return [];
    }
  });
  methods.set("main.DesktopBridge.SetProviderCredential", async (provider) => {
    providerCredentials = providerCredentials.map((candidate) =>
      candidate.name === provider ? { ...candidate, source: "keyring" as const, configured: true } : candidate,
    );
    return workspaces.length > 0 ? 1 : 0;
  });
  methods.set("main.DesktopBridge.DeleteProviderCredential", async (provider) => {
    providerCredentials = providerCredentials.map((candidate) =>
      candidate.name === provider ? { ...candidate, source: "missing" as const, configured: false } : candidate,
    );
    return workspaces.length > 0 ? 1 : 0;
  });
  methods.set("main.DesktopBridge.GetConfigEditor", async () => configEditorSnapshot);
  methods.set("main.DesktopBridge.SaveConfigEditor", async (input) => {
    const typed = input as ConfigEditorInput;
    configEditorDigestCounter += 1;
    const previous = configEditorSnapshot;
    mcpServers = typed.mcp_servers.map((server) => ({ ...server }));
    const digest = `${previous.digest}-saved-${configEditorDigestCounter}`;
    configEditorSnapshot = {
      path: previous.path,
      digest,
      defaults: typed.defaults,
      subagent: typed.subagent ?? previous.subagent,
      theme: typed.theme,
      providers: (typed.providers ?? previous.providers).map((provider) => ({
        ...provider,
        models: (provider.models ?? []).map((model) => ({ ...model })),
      })),
      mcp_servers: mcpServers,
      permissions: (typed.permissions ?? []).map((rule) => ({ ...rule })),
      agents: previous.agents,
      themes: previous.themes,
    };
    return {
      path: previous.path,
      backup_path: `${previous.path}.bak-1`,
      digest,
      restarted: workspaces.length > 0 ? 1 : 0,
      snapshot: configEditorSnapshot,
    };
  });
  methods.set("main.DesktopBridge.OpenExternalURL", async () => undefined);
  methods.set("main.DesktopBridge.ListStoredSessions", async () => seed.storedSessions ?? []);
  methods.set("main.DesktopBridge.StoredSessionMessages", async () => seed.storedMessages ?? []);
  methods.set("main.DesktopBridge.ListTraceRecords", async () => seed.traceRecords ?? []);
  methods.set("main.DesktopBridge.ListSupervisionRecords", async () => seed.supervisionRecords ?? []);
  methods.set(
    "main.DesktopBridge.LoadWorkflowGraph",
    async () => seed.workflowGraph ?? { name: "workflow", nodes: [], edges: [] },
  );
  methods.set("main.DesktopBridge.TerminalCreate", async () => "term-1");
  methods.set("main.DesktopBridge.TerminalWrite", async () => undefined);
  methods.set("main.DesktopBridge.TerminalResize", async () => undefined);
  methods.set("main.DesktopBridge.TerminalClose", async () => undefined);
  methods.set(
    "main.DesktopBridge.GitStatus",
    async () => seed.gitStatus ?? { branch: "main", ahead: 0, behind: 0, files: [] },
  );
  methods.set("main.DesktopBridge.GitDiff", async () => seed.gitDiff ?? "");
  methods.set("main.DesktopBridge.GitStage", async () => undefined);
  methods.set("main.DesktopBridge.GitUnstage", async () => undefined);
  methods.set("main.DesktopBridge.GitCommit", async () => undefined);
  methods.set("main.DesktopBridge.GitLog", async () => seed.gitLog ?? []);
  methods.set("main.DesktopBridge.GitBranches", async () => seed.gitBranches ?? []);
  methods.set("main.DesktopBridge.ListFiles", async () => ({
    files: seed.files ?? [],
    truncated: seed.filesTruncated ?? false,
  }));
  methods.set("main.DesktopBridge.ReadWorkspaceFile", async (_root, relPath) => ({
    path: String(relPath),
    content: seed.fileContents?.[String(relPath)] ?? "",
    truncated: false,
    binary: false,
  }));
  methods.set("main.DesktopBridge.SessionList", async () => ({ sessions }));
  methods.set("main.DesktopBridge.SessionDelete", async (_w, sessionID) => {
    sessions = sessions.filter((s) => s.sessionId !== sessionID);
  });
  methods.set("main.DesktopBridge.SessionNew", async () => ({
    sessionId: "sess-new",
    configOptions: seed.configOptions ?? [],
  }));
  methods.set("main.DesktopBridge.SessionLoad", async () => ({
    configOptions: seed.configOptions ?? [],
  }));
  methods.set("main.DesktopBridge.SessionPrompt", (_workspace, _session, text) => {
    if (/^:(compact|stop|steer|followup|model|agent|mode|roles)(\s|$)/.test(String(text))) {
      return Promise.resolve({ stopReason: "end_turn" });
    }
    return new Promise((resolve) => {
      (window as unknown as { __promptResolvers: Array<(v: unknown) => void> }).__promptResolvers.push(resolve);
    });
  });
  methods.set("main.DesktopBridge.SessionCancel", async () => undefined);
  methods.set("main.DesktopBridge.SessionCompact", async () => undefined);
  let queuedCounter = 0;
  methods.set("main.DesktopBridge.SessionSteer", async () => ({ queuedId: `q${++queuedCounter}` }));
  methods.set("main.DesktopBridge.SessionFollowUp", async () => ({ queuedId: `q${++queuedCounter}` }));
  methods.set("main.DesktopBridge.SessionMoveQueued", async () => ({ moved: true }));
  methods.set("main.DesktopBridge.SessionUnqueue", async () => ({ removed: true }));
  methods.set("main.DesktopBridge.SetConfigOption", async (_w, _s, configId, value) =>
    (seed.configOptions ?? []).map((option) => {
      const typed = option as { id?: string; currentValue?: string };
      return typed.id === configId ? { ...typed, currentValue: value } : option;
    }),
  );
  methods.set("main.DesktopBridge.RespondPermission", async () => undefined);
  methods.set("main.DesktopBridge.RespondElicitation", async () => undefined);
}

if (typeof window !== "undefined") {
  window.__yaahTest = {
    on(method, handler) {
      methods.set(method, handler);
    },
    clearHandlers() {
      methods.clear();
      calls.length = 0;
    },
    emit(name, data) {
      for (const callback of listeners.get(name) ?? []) {
        callback({ data });
      }
    },
    calls,
  };
  if (window.__yaahSeed) installDefaultHandlers(window.__yaahSeed);
}
