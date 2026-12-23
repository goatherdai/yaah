import { describe, expect, it } from "vitest";
import {
  agentOptions,
  baselineFromSnapshot,
  buildConfigEditorInput,
  configSaveNotice,
  fixedOptions,
  formFromSnapshot,
  formatArgs,
  isConfigFormDirty,
  modelOptions,
  modelPool,
  modelSelectState,
  movePermission,
  newMCPServerDraft,
  newPermissionDraft,
  newProviderDraft,
  newProviderModelDraft,
  nextPermissionKey,
  nextProviderKey,
  nextProviderModelKey,
  nextServerKey,
  permissionFromDraft,
  providerFromDraft,
  providerOptions,
  splitArgs,
  themeOptions,
  validateConfigForm,
  withCurrentValue,
  type ConfigEditorForm,
  type PermissionDraft,
  type ProviderDraft,
} from "./config-editor";
import type { ConfigEditorSnapshot } from "../types/settings";

const snapshot: ConfigEditorSnapshot = {
  path: "/home/tester/.yaah/config.yaml",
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
  subagent: { provider: "openai", model: "gpt-4o-mini" },
  theme: "dark",
  providers: [
    {
      name: "openai",
      display_name: "OpenAI",
      api: "openai",
      auth: "api_key",
      base_url: "https://api.openai.com/v1",
      timeout: 30,
      reasoning_replay: "auto",
      supports_cache_control: true,
      max_tokens: 4096,
      models: [{ name: "gpt-4o" }, { name: "gpt-4o-mini", thinking: false }, { name: "o1", thinking: true }],
    },
  ],
  mcp_servers: [
    { name: "filesystem", transport: "stdio", command: "npx", args: ["-y", "server"] },
    { name: "docs", transport: "http", url: "http://localhost:3333/mcp", framing: "newline" },
  ],
  permissions: [
    { tool: "bash", resource: "git push*", effect: "ask" },
    { tool: "webfetch", effect: "deny" },
  ],
  agents: ["build", "plan", "architect"],
  themes: ["default", "dark", "light", "solarized"],
};

function cloneForm(form: ConfigEditorForm): ConfigEditorForm {
  return {
    defaults: { ...form.defaults },
    subagent: { ...form.subagent },
    theme: form.theme,
    providers: form.providers.map((provider) => ({
      ...provider,
      models: provider.models.map((model) => ({ ...model })),
    })),
    mcpServers: form.mcpServers.map((server) => ({ ...server })),
    permissions: form.permissions.map((rule) => ({ ...rule })),
    agents: [...form.agents],
    themes: [...form.themes],
  };
}

describe("config editor form state", () => {
  it("maps a snapshot into draft fields and one-arg-per-line text", () => {
    const form = formFromSnapshot(snapshot);
    expect(form.defaults).toEqual({
      provider: "openai",
      model: "gpt-4o",
      agent: "build",
      compactionModel: "openai/gpt-4o-mini",
      approval: "ask",
      mcpApproval: "ask",
      mode: "full",
      maxIterations: "50",
      maxTurns: "0",
      contextWindow: "128000",
    });
    expect(form.subagent).toEqual({ provider: "openai", model: "gpt-4o-mini" });
    expect(form.theme).toBe("dark");
    expect(form.providers).toEqual([
      {
        key: "provider-0",
        isNew: false,
        name: "openai",
        displayName: "OpenAI",
        api: "openai",
        auth: "api_key",
        baseUrl: "https://api.openai.com/v1",
        timeout: "30",
        reasoningReplay: "auto",
        supportsCacheControl: true,
        maxTokens: "4096",
        models: [
          { key: "model-0", name: "gpt-4o", thinking: "auto" },
          { key: "model-1", name: "gpt-4o-mini", thinking: "false" },
          { key: "model-2", name: "o1", thinking: "true" },
        ],
      },
    ]);
    expect(form.permissions).toEqual([
      { key: "permission-0", tool: "bash", resource: "git push*", effect: "ask" },
      { key: "permission-1", tool: "webfetch", resource: "", effect: "deny" },
    ]);
    expect(form.mcpServers.map((server) => server.key)).toEqual(["server-0", "server-1"]);
    expect(form.mcpServers[0].args).toBe("-y\nserver");
    expect(form.mcpServers[1]).toMatchObject({
      name: "docs",
      transport: "http",
      command: "",
      args: "",
      url: "http://localhost:3333/mcp",
      framing: "newline",
    });
    expect(form.agents).toEqual(["build", "plan", "architect"]);
    expect(form.themes).toEqual(["default", "dark", "light", "solarized"]);
  });

  it("round-trips bash allow_prefix without normalizing it", () => {
    const prefixSnapshot: ConfigEditorSnapshot = {
      ...snapshot,
      permissions: [{ tool: "bash", resource: "git diff", effect: "allow_prefix" }],
    };
    const form = formFromSnapshot(prefixSnapshot);
    expect(form.permissions).toEqual([
      { key: "permission-0", tool: "bash", resource: "git diff", effect: "allow_prefix" },
    ]);
    expect(isConfigFormDirty(form, baselineFromSnapshot(prefixSnapshot))).toBe(false);
    expect(buildConfigEditorInput(form, "digest-1").permissions).toEqual([
      { tool: "bash", resource: "git diff", effect: "allow_prefix" },
    ]);
  });

  it("tolerates a snapshot without providers, permissions or mcp_servers", () => {
    const legacy = {
      path: snapshot.path,
      digest: snapshot.digest,
      defaults: snapshot.defaults,
      theme: snapshot.theme,
    } as unknown as ConfigEditorSnapshot;
    const form = formFromSnapshot(legacy);
    expect(form.defaults.model).toBe("gpt-4o");
    expect(form.subagent).toEqual({ provider: "", model: "" });
    expect(isConfigFormDirty(form, baselineFromSnapshot(legacy))).toBe(false);
    expect(form.providers).toEqual([]);
    expect(form.mcpServers).toEqual([]);
    expect(form.permissions).toEqual([]);
    expect(form.agents).toEqual([]);
    expect(form.themes).toEqual([]);
  });

  it("normalizes legacy string models without marking an unchanged form dirty", () => {
    const legacy = {
      ...snapshot,
      providers: [{ name: "openai", models: ["gpt-4o"] }],
      permissions: undefined,
    } as unknown as ConfigEditorSnapshot;
    const form = formFromSnapshot(legacy);
    expect(form.providers[0].models).toEqual([{ key: "model-0", name: "gpt-4o", thinking: "auto" }]);
    expect(form.permissions).toEqual([]);
    expect(isConfigFormDirty(form, baselineFromSnapshot(legacy))).toBe(false);
  });

  it("splits args on newlines or shell-like quoting", () => {
    expect(splitArgs("-y\nserver")).toEqual(["-y", "server"]);
    expect(splitArgs("-y server")).toEqual(["-y", "server"]);
    expect(splitArgs(`--name "my server" 'a b'`)).toEqual(["--name", "my server", "a b"]);
    expect(splitArgs(`"say \\"hi\\"" escaped\\ space`)).toEqual([`say "hi"`, "escaped space"]);
    expect(splitArgs("  \n\n  ")).toEqual([]);
    expect(splitArgs("'' empty")).toEqual(["", "empty"]);
  });

  it("round-trips args that contain whitespace or quotes", () => {
    const args = ["-y", "my server", "it's", 'say "hi"', ""];
    expect(splitArgs(formatArgs(args))).toEqual(args);
  });

  it("tracks dirty state after default, server, provider and permission edits", () => {
    const baseline = baselineFromSnapshot(snapshot);
    const form = formFromSnapshot(snapshot);
    expect(isConfigFormDirty(form, baseline)).toBe(false);

    const subAgentTrimmed = cloneForm(form);
    subAgentTrimmed.subagent.provider = " openai ";
    expect(isConfigFormDirty(subAgentTrimmed, baseline)).toBe(false);
    const subAgentChanged = cloneForm(form);
    subAgentChanged.subagent.model = "o1";
    expect(isConfigFormDirty(subAgentChanged, baseline)).toBe(true);

    const trimmed = { ...form, defaults: { ...form.defaults, model: " gpt-4o " } };
    expect(isConfigFormDirty(trimmed, baseline)).toBe(false);

    const numeric = { ...form, defaults: { ...form.defaults, maxIterations: "050" } };
    expect(isConfigFormDirty(numeric, baseline)).toBe(false);

    const changed = { ...form, defaults: { ...form.defaults, model: "gpt-4o-mini" } };
    expect(isConfigFormDirty(changed, baseline)).toBe(true);

    const shellArgs = {
      ...form,
      mcpServers: form.mcpServers.map((server, index) => (index === 0 ? { ...server, args: "-y server" } : server)),
    };
    expect(isConfigFormDirty(shellArgs, baseline)).toBe(false);

    const editedServer = {
      ...form,
      mcpServers: form.mcpServers.map((server, index) =>
        index === 1 ? { ...server, url: "http://localhost:4444/mcp" } : server,
      ),
    };
    expect(isConfigFormDirty(editedServer, baseline)).toBe(true);

    const added = { ...form, mcpServers: [...form.mcpServers, newMCPServerDraft("mcp-3")] };
    expect(isConfigFormDirty(added, baseline)).toBe(true);

    // Provider whitespace, numeric spelling and replay-case do not dirty.
    const providerTrimmed = cloneForm(form);
    providerTrimmed.providers[0].displayName = " OpenAI ";
    providerTrimmed.providers[0].timeout = "030";
    providerTrimmed.providers[0].maxTokens = "4096";
    providerTrimmed.providers[0].reasoningReplay = " AUTO ";
    providerTrimmed.providers[0].models[0].name = " gpt-4o ";
    expect(isConfigFormDirty(providerTrimmed, baseline)).toBe(false);

    const providerDisplay = cloneForm(form);
    providerDisplay.providers[0].displayName = "OpenAI Inc";
    expect(isConfigFormDirty(providerDisplay, baseline)).toBe(true);

    const providerThinking = cloneForm(form);
    providerThinking.providers[0].models[1].thinking = "true";
    expect(isConfigFormDirty(providerThinking, baseline)).toBe(true);

    const providerCache = cloneForm(form);
    providerCache.providers[0].supportsCacheControl = false;
    expect(isConfigFormDirty(providerCache, baseline)).toBe(true);

    const providerAdded = {
      ...form,
      providers: [...form.providers, newProviderDraft(nextProviderKey(form.providers))],
    };
    expect(isConfigFormDirty(providerAdded, baseline)).toBe(true);

    const providerModelAdded = cloneForm(form);
    providerModelAdded.providers[0].models = [
      ...providerModelAdded.providers[0].models,
      newProviderModelDraft(nextProviderModelKey(providerModelAdded.providers[0].models)),
    ];
    expect(isConfigFormDirty(providerModelAdded, baseline)).toBe(true);

    // Permission whitespace normalizes; order, resource and additions dirty.
    const permissionTrimmed = cloneForm(form);
    permissionTrimmed.permissions[0].tool = " bash ";
    permissionTrimmed.permissions[0].resource = " git push* ";
    expect(isConfigFormDirty(permissionTrimmed, baseline)).toBe(false);

    const permissionReordered = cloneForm(form);
    permissionReordered.permissions = [
      form.permissions[0],
      { ...form.permissions[0], key: "bash-second", resource: "git status*" },
      ...form.permissions.slice(1),
    ];
    const reordered = movePermission(permissionReordered.permissions, 1, -1);
    expect(reordered.slice(0, 2).map((rule) => rule.resource)).toEqual(["git status*", "git push*"]);
    expect(isConfigFormDirty({ ...permissionReordered, permissions: reordered }, baseline)).toBe(true);

    const permissionAdded = {
      ...form,
      permissions: [...form.permissions, newPermissionDraft(nextPermissionKey(form.permissions))],
    };
    expect(isConfigFormDirty(permissionAdded, baseline)).toBe(true);
  });

  it("assigns fresh keys to new rows", () => {
    const existingServers = formFromSnapshot(snapshot).mcpServers;
    expect(nextServerKey(existingServers)).toBe("mcp-3");
    expect(nextServerKey([...existingServers, newMCPServerDraft("mcp-3")])).toBe("mcp-4");

    const existingProviders = formFromSnapshot(snapshot).providers;
    expect(nextProviderKey(existingProviders)).toBe("provider-2");
    expect(nextProviderKey([...existingProviders, newProviderDraft("provider-2")])).toBe("provider-3");
    expect(nextProviderModelKey(existingProviders[0].models)).toBe("model-4");

    const existingPermissions = formFromSnapshot(snapshot).permissions;
    expect(nextPermissionKey(existingPermissions)).toBe("permission-3");
  });

  it("reorders only within a tool group without mutating the input", () => {
    const rules: PermissionDraft[] = [
      { key: "a", tool: "bash", resource: "git push*", effect: "deny" },
      { key: "b", tool: "bash", resource: "git status*", effect: "allow" },
      { key: "c", tool: "webfetch", resource: "", effect: "ask" },
    ];
    expect(movePermission(rules, 1, -1).map((rule) => rule.key)).toEqual(["b", "a", "c"]);
    expect(movePermission(rules, 0, 1).map((rule) => rule.key)).toEqual(["b", "a", "c"]);
    expect(movePermission(rules, 1, 1)).toBe(rules);
    expect(movePermission(rules, 2, -1)).toBe(rules);
    expect(movePermission(rules, 0, -1)).toBe(rules);
    expect(movePermission(rules, 2, 1)).toBe(rules);
    expect(movePermission(rules, 99, 1)).toBe(rules);
    expect(rules.map((rule) => rule.key)).toEqual(["a", "b", "c"]);
  });
});

function validForm(): ConfigEditorForm {
  return {
    defaults: {
      provider: " openai ",
      model: " gpt-4o ",
      agent: "build",
      compactionModel: "openai/gpt-4o-mini",
      approval: "ask",
      mcpApproval: "ask",
      mode: "full",
      maxIterations: " 50 ",
      maxTurns: "0",
      contextWindow: "128000",
    },
    subagent: { provider: " openai ", model: " gpt-4o-mini " },
    theme: " dark ",
    providers: [
      {
        key: "provider-1",
        isNew: false,
        name: " openai ",
        displayName: " OpenAI ",
        api: " openai ",
        auth: " api_key ",
        baseUrl: " https://api.openai.com/v1 ",
        timeout: " 30 ",
        reasoningReplay: " Text ",
        supportsCacheControl: true,
        maxTokens: " 4096 ",
        models: [
          { key: "model-1", name: " gpt-4o ", thinking: "auto" },
          { key: "model-2", name: "gpt-4o-mini", thinking: "false" },
          { key: "model-3", name: "o1", thinking: "true" },
        ],
      },
      {
        key: "provider-2",
        isNew: true,
        name: "custom",
        displayName: "",
        api: "",
        auth: "",
        baseUrl: "",
        timeout: "",
        reasoningReplay: "",
        supportsCacheControl: false,
        maxTokens: "",
        models: [{ key: "model-4", name: " custom-model ", thinking: "true" }],
      },
    ],
    mcpServers: [
      {
        key: "mcp-1",
        isNew: false,
        name: " filesystem ",
        transport: "stdio",
        command: " npx ",
        args: '-y "my server"',
        url: "",
        framing: "newline",
      },
      {
        key: "mcp-2",
        isNew: true,
        name: "docs",
        transport: "http",
        command: "",
        args: "",
        url: "http://localhost:3333",
        framing: "",
      },
    ],
    permissions: [
      { key: "permission-1", tool: " bash ", resource: " git push* ", effect: "ask" },
      { key: "permission-2", tool: "webfetch", resource: " ", effect: "deny" },
    ],
    agents: ["build", "plan"],
    themes: ["default", "dark", "light"],
  };
}

describe("config editor validation and serialization", () => {
  it("accepts a valid form", () => {
    expect(validateConfigForm(validForm())).toBeNull();
  });

  it("rejects non-integer numeric fields", () => {
    for (const [field, message] of [
      ["maxIterations", "Max iterations must be a non-negative whole number."],
      ["maxTurns", "Max turns must be a non-negative whole number."],
      ["contextWindow", "Context window must be a non-negative whole number."],
    ] as const) {
      const form = validForm();
      form.defaults[field] = "12.5";
      expect(validateConfigForm(form)).toBe(message);
      form.defaults[field] = "";
      expect(validateConfigForm(form)).toBe(message);
      form.defaults[field] = "-1";
      expect(validateConfigForm(form)).toBe(message);
    }
  });

  it("validates the sub-agent provider against configured providers", () => {
    const form = validForm();
    form.subagent.provider = "missing";
    expect(validateConfigForm(form)).toBe('Sub-agent provider "missing" is not configured on the Providers page.');
    form.subagent.provider = " openai ";
    expect(validateConfigForm(form)).toBeNull();
    form.subagent.provider = "";
    expect(validateConfigForm(form)).toBeNull();
  });

  it("validates provider names, models and safe scalar fields", () => {
    const missingName = validForm();
    missingName.providers[1].name = " ";
    expect(validateConfigForm(missingName)).toBe("Provider 2 needs a name.");

    const duplicate = validForm();
    duplicate.providers[1].name = "openai";
    expect(validateConfigForm(duplicate)).toBe('Provider 2 duplicates the name "openai".');

    const missingModel = validForm();
    missingModel.providers[0].models[0].name = " ";
    expect(validateConfigForm(missingModel)).toBe("Provider 1 model 1 needs a name.");

    const duplicateModel = validForm();
    duplicateModel.providers[0].models[1].name = "gpt-4o";
    expect(validateConfigForm(duplicateModel)).toBe('Provider 1 duplicates the model "gpt-4o".');

    const badTimeout = validForm();
    badTimeout.providers[0].timeout = "12.5";
    expect(validateConfigForm(badTimeout)).toBe("Provider 1 timeout must be a non-negative whole number.");

    const badMaxTokens = validForm();
    badMaxTokens.providers[0].maxTokens = "-1";
    expect(validateConfigForm(badMaxTokens)).toBe("Provider 1 max_tokens must be a non-negative whole number.");

    const badReplay = validForm();
    badReplay.providers[0].reasoningReplay = "bogus";
    expect(validateConfigForm(badReplay)).toBe("Provider 1 reasoning_replay must be auto, text, or omit.");
  });

  it("validates MCP server identity, transport requirements and framing", () => {
    const missingName = validForm();
    missingName.mcpServers[0].name = " ";
    expect(validateConfigForm(missingName)).toBe("MCP server 1 needs a name.");

    const duplicate = validForm();
    duplicate.mcpServers[1].name = "filesystem";
    expect(validateConfigForm(duplicate)).toBe('MCP server 2 duplicates the name "filesystem".');

    const missingTransport = validForm();
    missingTransport.mcpServers[0].transport = "";
    expect(validateConfigForm(missingTransport)).toBe("MCP server 1 needs a transport.");

    const unknownTransport = validForm();
    unknownTransport.mcpServers[0].transport = "carrier-pigeon";
    expect(validateConfigForm(unknownTransport)).toBe('MCP server 1 transport must be "stdio" or "http".');

    const stdio = validForm();
    stdio.mcpServers[0].command = " ";
    expect(validateConfigForm(stdio)).toBe("MCP server 1 needs a command for stdio transport.");

    const http = validForm();
    http.mcpServers[1].url = "";
    expect(validateConfigForm(http)).toBe("MCP server 2 needs a URL for http transport.");

    const framing = validForm();
    framing.mcpServers[0].framing = "bogus";
    expect(validateConfigForm(framing)).toBe('MCP server 1 framing must be "newline" or "framed".');
  });

  it("validates permission rules", () => {
    const missingTool = validForm();
    missingTool.permissions[0].tool = " ";
    expect(validateConfigForm(missingTool)).toBe("Permission rule 1 needs a tool.");

    const badEffect = validForm();
    badEffect.permissions[0].effect = "maybe" as PermissionDraft["effect"];
    expect(validateConfigForm(badEffect)).toBe("Permission rule 1 effect must be allow, allow_prefix, deny, or ask.");
  });

  it("validates bash allow_prefix scope and resource", () => {
    const valid = validForm();
    valid.permissions[0] = { key: "permission-0", tool: "bash", resource: "git diff", effect: "allow_prefix" };
    expect(validateConfigForm(valid)).toBeNull();

    const wrongTool = validForm();
    wrongTool.permissions[0] = { key: "permission-0", tool: "edit", resource: "*.md", effect: "allow_prefix" };
    expect(validateConfigForm(wrongTool)).toBe("Permission rule 1 allow_prefix is supported only for bash.");

    const missingPrefix = validForm();
    missingPrefix.permissions[0] = { key: "permission-0", tool: "bash", resource: " ", effect: "allow_prefix" };
    expect(validateConfigForm(missingPrefix)).toBe("Permission rule 1 needs a command prefix for allow_prefix.");
  });

  it("builds the save input with trimmed defaults, parsed numbers, providers and permissions", () => {
    const input = buildConfigEditorInput(validForm(), "digest-1");
    expect(input).toEqual({
      expected_digest: "digest-1",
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
      subagent: { provider: "openai", model: "gpt-4o-mini" },
      theme: "dark",
      providers: [
        {
          name: "openai",
          display_name: "OpenAI",
          api: "openai",
          auth: "api_key",
          base_url: "https://api.openai.com/v1",
          timeout: 30,
          reasoning_replay: "text",
          supports_cache_control: true,
          max_tokens: 4096,
          models: [{ name: "gpt-4o" }, { name: "gpt-4o-mini", thinking: false }, { name: "o1", thinking: true }],
        },
        { name: "custom", models: [{ name: "custom-model", thinking: true }] },
      ],
      mcp_servers: [
        { name: "filesystem", transport: "stdio", command: "npx", args: ["-y", "my server"], framing: "newline" },
        { name: "docs", transport: "http", url: "http://localhost:3333" },
      ],
      permissions: [
        { tool: "bash", resource: "git push*", effect: "ask" },
        { tool: "webfetch", effect: "deny" },
      ],
    });
  });

  it("omits unset optional provider scalars and auto thinking", () => {
    const draft: ProviderDraft = newProviderDraft("provider-1");
    draft.name = "custom";
    expect(providerFromDraft(draft)).toEqual({ name: "custom", models: [] });

    draft.supportsCacheControl = false;
    draft.timeout = "";
    draft.maxTokens = "";
    draft.models = [{ key: "model-1", name: "m", thinking: "auto" }];
    expect(providerFromDraft(draft)).toEqual({ name: "custom", models: [{ name: "m" }] });
  });

  it("omits an unset permission resource on serialization", () => {
    expect(permissionFromDraft(newPermissionDraft("permission-1"))).toEqual({ tool: "", effect: "ask" });
    expect(permissionFromDraft({ key: "permission-1", tool: "webfetch", resource: " ", effect: "deny" })).toEqual({
      tool: "webfetch",
      effect: "deny",
    });
  });

  it("refuses to serialize an invalid form", () => {
    const form = validForm();
    form.defaults.maxIterations = "many";
    expect(() => buildConfigEditorInput(form, "digest-1")).toThrow(
      "Max iterations must be a non-negative whole number.",
    );
  });

  it("formats the save notice with the backup path and restart count", () => {
    expect(configSaveNotice("/tmp/config.yaml.bak", 1)).toBe(
      "Configuration saved. Backup written to /tmp/config.yaml.bak. Restarted 1 running workspace.",
    );
    expect(configSaveNotice("/tmp/config.yaml.bak", 2)).toBe(
      "Configuration saved. Backup written to /tmp/config.yaml.bak. Restarted 2 running workspaces.",
    );
    expect(configSaveNotice("/tmp/config.yaml.bak", 0)).toBe(
      "Configuration saved. Backup written to /tmp/config.yaml.bak. No running workspaces needed a restart.",
    );
    expect(configSaveNotice("", 0)).toBe("Configuration saved. No running workspaces needed a restart.");
  });
});

describe("config editor select options", () => {
  it("keeps a stored value selectable without duplicating known or blank values", () => {
    const options = [{ value: "build", label: "build" }];
    expect(withCurrentValue(options, " plan ")).toEqual([
      { value: "build", label: "build" },
      { value: "plan", label: "plan" },
    ]);
    expect(withCurrentValue(options, "build")).toBe(options);
    expect(withCurrentValue(options, " ")).toBe(options);
  });

  it("labels providers by display name and deduplicates model pools", () => {
    const form = formFromSnapshot({
      ...snapshot,
      providers: [
        {
          name: "openai",
          display_name: "OpenAI",
          models: [{ name: "gpt-4o" }, { name: "shared" }],
        },
        { name: "mistral", models: [{ name: "shared" }, { name: "mistral-large" }] },
        { name: " ", models: [{ name: "ignored" }] },
      ],
    });
    expect(providerOptions(form.providers)).toEqual([
      { value: "openai", label: "OpenAI" },
      { value: "mistral", label: "mistral" },
    ]);
    expect(modelPool(form.providers, "openai")).toEqual(["gpt-4o", "shared"]);
    expect(modelPool(form.providers, "")).toEqual(["gpt-4o", "shared", "mistral-large"]);
    expect(modelOptions(form.providers, "openai", "stored-model")).toEqual([
      { value: "gpt-4o", label: "gpt-4o" },
      { value: "shared", label: "shared" },
      { value: "stored-model", label: "stored-model" },
    ]);
  });

  it("unions declared and discovered models for only the chosen provider", () => {
    const form = formFromSnapshot({
      ...snapshot,
      providers: [
        { name: "openai", models: [{ name: "declared-first" }, { name: "shared" }] },
        { name: "mistral", models: [{ name: "mistral-declared" }] },
      ],
    });

    const discovered = ["discovered", "shared", " declared-first "];
    expect(modelOptions(form.providers, "openai", "stored-model", discovered)).toEqual([
      { value: "declared-first", label: "declared-first" },
      { value: "shared", label: "shared" },
      { value: "discovered", label: "discovered" },
      { value: "stored-model", label: "stored-model" },
    ]);
    // Another provider's discovered models never leak into this select: the
    // bridge result is keyed by the chosen provider name.
    expect(modelOptions(form.providers, "openai", "", [])).toEqual([
      { value: "declared-first", label: "declared-first" },
      { value: "shared", label: "shared" },
    ]);
    expect(modelOptions(form.providers, "mistral", "", ["mistral-large-latest"])).toEqual([
      { value: "mistral-declared", label: "mistral-declared" },
      { value: "mistral-large-latest", label: "mistral-large-latest" },
    ]);
    // A stored provider missing from the form gets no other provider's models.
    expect(modelOptions(form.providers, "removed", "", ["remaining-model"])).toEqual([
      { value: "remaining-model", label: "remaining-model" },
    ]);
  });

  it("keeps model selects usable with no known models and gates them on a provider", () => {
    const form = formFromSnapshot({ ...snapshot, providers: [{ name: "openai", models: [] }] });
    expect(modelOptions(form.providers, "openai", "")).toEqual([]);
    expect(modelOptions(form.providers, "openai", "stored-model")).toEqual([
      { value: "stored-model", label: "stored-model" },
    ]);
    expect(modelOptions(form.providers, "", "stored-model", ["must-not-appear"])).toEqual([
      { value: "stored-model", label: "stored-model" },
    ]);

    expect(modelSelectState("", false, "Auto")).toEqual({
      disabled: true,
      blankLabel: "Select a provider first",
    });
    expect(modelSelectState("  ", false, "Auto")).toEqual({
      disabled: true,
      blankLabel: "Select a provider first",
    });
    expect(modelSelectState("openai", false, "Auto")).toEqual({ disabled: false, blankLabel: "Auto" });
    expect(modelSelectState("openai", true, "Auto")).toEqual({ disabled: true, blankLabel: "Auto" });
  });

  it("builds persona, theme and fixed-vocabulary options with stored-value fallback", () => {
    expect(agentOptions(["build", "plan"], "custom")).toEqual([
      { value: "build", label: "build" },
      { value: "plan", label: "plan" },
      { value: "custom", label: "custom" },
    ]);
    expect(themeOptions(["default", "dark"], "dark")).toEqual([
      { value: "default", label: "default" },
      { value: "dark", label: "dark" },
    ]);
    expect(fixedOptions(["ask", "allow", "deny"], "legacy")).toEqual([
      { value: "ask", label: "ask" },
      { value: "allow", label: "allow" },
      { value: "deny", label: "deny" },
      { value: "legacy", label: "legacy" },
    ]);
  });
});
