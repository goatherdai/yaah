import type {
  ConfigEditorDefaults,
  ConfigEditorInput,
  ConfigEditorMCPServer,
  ConfigEditorPermission,
  ConfigEditorPermissionEffect,
  ConfigEditorProvider,
  ConfigEditorProviderModel,
  ConfigEditorSnapshot,
  ConfigEditorSubAgent,
} from "../types/settings";

// Pure form state, validation, and serialization for the guided config
// editor. The component owns async loading/saving; everything that decides
// what the form means lives here so it can be tested without a DOM.

export type SettingsPage =
  "general" | "agents" | "providers" | "mcp-servers" | "permissions" | "workspaces" | "shortcuts";

export interface MCPDraft {
  /** Stable React key; never serialized. */
  key: string;
  /** Existing names are locked so renames cannot discard secret env/headers. */
  isNew: boolean;
  name: string;
  transport: string;
  command: string;
  args: string;
  url: string;
  framing: string;
}

export type ThinkingDraft = "auto" | "true" | "false";

export interface ProviderModelDraft {
  /** Stable React key; never serialized. */
  key: string;
  name: string;
  thinking: ThinkingDraft;
}

export interface ProviderDraft {
  /** Stable React key; never serialized. */
  key: string;
  /** Existing provider names are locked so renames cannot discard secrets. */
  isNew: boolean;
  name: string;
  displayName: string;
  api: string;
  auth: string;
  baseUrl: string;
  timeout: string;
  reasoningReplay: string;
  supportsCacheControl: boolean;
  maxTokens: string;
  models: ProviderModelDraft[];
}

export interface PermissionDraft {
  /** Stable React key; never serialized. */
  key: string;
  tool: string;
  resource: string;
  effect: ConfigEditorPermissionEffect;
}

export interface ConfigEditorDefaultsDraft {
  provider: string;
  model: string;
  agent: string;
  compactionModel: string;
  approval: string;
  mcpApproval: string;
  mode: string;
  maxIterations: string;
  maxTurns: string;
  contextWindow: string;
}

export interface ConfigEditorForm {
  defaults: ConfigEditorDefaultsDraft;
  subagent: ConfigEditorSubAgent;
  theme: string;
  providers: ProviderDraft[];
  mcpServers: MCPDraft[];
  permissions: PermissionDraft[];
  /** Read-only option lists from the snapshot; never serialized. */
  agents: string[];
  themes: string[];
}

export interface ConfigEditorDefaultsBaseline {
  provider: string;
  model: string;
  agent: string;
  compactionModel: string;
  approval: string;
  mcpApproval: string;
  mode: string;
  maxIterations: number;
  maxTurns: number;
  contextWindow: number;
}

export interface ConfigEditorBaseline {
  defaults: ConfigEditorDefaultsBaseline;
  subagent: ConfigEditorSubAgent;
  theme: string;
  providers: ConfigEditorProvider[];
  mcpServers: ConfigEditorMCPServer[];
  permissions: ConfigEditorPermission[];
}

const INTEGER_FIELDS: Array<{ field: keyof ConfigEditorDefaultsDraft; label: string }> = [
  { field: "maxIterations", label: "Max iterations" },
  { field: "maxTurns", label: "Max turns" },
  { field: "contextWindow", label: "Context window" },
];

function text(value: unknown): string {
  return value === undefined || value === null ? "" : String(value);
}

function numberText(value: unknown): string {
  if (typeof value === "number" && Number.isFinite(value)) return String(value);
  return text(value);
}

function numberValue(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

function parseInteger(raw: string): number | null {
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) return null;
  const value = Number(trimmed);
  return Number.isSafeInteger(value) ? value : null;
}

/** Blank is valid and means "unset"; null means a non-numeric value was typed. */
function parseOptionalInteger(raw: string): number | undefined | null {
  const trimmed = raw.trim();
  if (trimmed === "") return undefined;
  return parseInteger(trimmed);
}

function nextKey(existing: string[], prefix: string): string {
  const keys = new Set(existing);
  let index = existing.length + 1;
  let key = `${prefix}-${index}`;
  while (keys.has(key)) {
    index += 1;
    key = `${prefix}-${index}`;
  }
  return key;
}

// ---------------------------------------------------------------------------
// MCP server drafts

function serverToDraft(server: ConfigEditorMCPServer, key: string): MCPDraft {
  return {
    key,
    isNew: false,
    name: text(server.name),
    transport: text(server.transport),
    command: text(server.command),
    args: formatArgs(server.args ?? []),
    url: text(server.url),
    framing: text(server.framing),
  };
}

function normalizeServer(server: ConfigEditorMCPServer): ConfigEditorMCPServer {
  return mcpServerFromDraft(serverToDraft(server, "normalized"));
}

// ---------------------------------------------------------------------------
// Provider drafts

function providerModelToDraft(model: ConfigEditorProviderModel | string, key: string): ProviderModelDraft {
  if (typeof model === "string") return { key, name: model, thinking: "auto" };
  return {
    key,
    name: text(model?.name),
    thinking: model?.thinking === true ? "true" : model?.thinking === false ? "false" : "auto",
  };
}

function providerToDraft(provider: ConfigEditorProvider, key: string): ProviderDraft {
  const rawModels = (provider.models ?? []) as Array<ConfigEditorProviderModel | string>;
  return {
    key,
    isNew: false,
    name: text(provider.name),
    displayName: text(provider.display_name),
    api: text(provider.api),
    auth: text(provider.auth),
    baseUrl: text(provider.base_url),
    timeout: numberText(provider.timeout),
    reasoningReplay: text(provider.reasoning_replay),
    supportsCacheControl: provider.supports_cache_control === true,
    maxTokens: numberText(provider.max_tokens),
    models: rawModels.map((model, index) => providerModelToDraft(model, `model-${index}`)),
  };
}

function normalizeProvider(provider: ConfigEditorProvider): ConfigEditorProvider {
  return providerFromDraft(providerToDraft(provider, "normalized"));
}

function modelFromDraft(draft: ProviderModelDraft): ConfigEditorProviderModel {
  const model: ConfigEditorProviderModel = { name: draft.name.trim() };
  if (draft.thinking === "true") model.thinking = true;
  else if (draft.thinking === "false") model.thinking = false;
  return model;
}

export function providerFromDraft(draft: ProviderDraft): ConfigEditorProvider {
  const provider: ConfigEditorProvider = {
    name: draft.name.trim(),
    models: draft.models.map(modelFromDraft),
  };
  const displayName = draft.displayName.trim();
  if (displayName) provider.display_name = displayName;
  const api = draft.api.trim().toLowerCase();
  if (api) provider.api = api;
  const auth = draft.auth.trim().toLowerCase();
  if (auth) provider.auth = auth;
  const baseUrl = draft.baseUrl.trim();
  if (baseUrl) provider.base_url = baseUrl;
  const timeout = parseOptionalInteger(draft.timeout);
  if (typeof timeout === "number") provider.timeout = timeout;
  const reasoningReplay = draft.reasoningReplay.trim().toLowerCase();
  if (reasoningReplay) provider.reasoning_replay = reasoningReplay;
  if (draft.supportsCacheControl) provider.supports_cache_control = true;
  const maxTokens = parseOptionalInteger(draft.maxTokens);
  if (typeof maxTokens === "number") provider.max_tokens = maxTokens;
  return provider;
}

export function newProviderDraft(key: string): ProviderDraft {
  return {
    key,
    isNew: true,
    name: "",
    displayName: "",
    api: "",
    auth: "",
    baseUrl: "",
    timeout: "",
    reasoningReplay: "",
    supportsCacheControl: false,
    maxTokens: "",
    models: [],
  };
}

export function nextProviderKey(providers: ProviderDraft[]): string {
  return nextKey(
    providers.map((provider) => provider.key),
    "provider",
  );
}

export function newProviderModelDraft(key: string): ProviderModelDraft {
  return { key, name: "", thinking: "auto" };
}

export function nextProviderModelKey(models: ProviderModelDraft[]): string {
  return nextKey(
    models.map((model) => model.key),
    "model",
  );
}

// ---------------------------------------------------------------------------
// Permission drafts

function isPermissionEffect(value: string): value is ConfigEditorPermissionEffect {
  return value === "allow" || value === "allow_prefix" || value === "deny" || value === "ask";
}

function normalizeEffect(value: unknown): ConfigEditorPermissionEffect {
  const effect = text(value).trim().toLowerCase();
  return isPermissionEffect(effect) ? effect : "ask";
}

function permissionToDraft(rule: ConfigEditorPermission, key: string): PermissionDraft {
  return {
    key,
    tool: text(rule.tool),
    resource: text(rule.resource),
    effect: normalizeEffect(rule.effect),
  };
}

function normalizePermission(rule: ConfigEditorPermission): ConfigEditorPermission {
  return permissionFromDraft(permissionToDraft(rule, "normalized"));
}

export function permissionFromDraft(draft: PermissionDraft): ConfigEditorPermission {
  const permission: ConfigEditorPermission = {
    tool: draft.tool.trim(),
    effect: draft.effect,
  };
  const resource = draft.resource.trim();
  if (resource) permission.resource = resource;
  return permission;
}

export function newPermissionDraft(key: string): PermissionDraft {
  return { key, tool: "", resource: "", effect: "ask" };
}

export function nextPermissionKey(rules: PermissionDraft[]): string {
  return nextKey(
    rules.map((rule) => rule.key),
    "permission",
  );
}

export function movePermission(rules: PermissionDraft[], index: number, direction: -1 | 1): PermissionDraft[] {
  const target = index + direction;
  if (index < 0 || index >= rules.length || target < 0 || target >= rules.length) return rules;
  // YAML groups permission rules by tool. Only swaps within one tool preserve
  // the displayed order on reload; cross-tool moves would silently regroup.
  if (rules[index].tool.trim() !== rules[target].tool.trim()) return rules;
  const next = [...rules];
  [next[index], next[target]] = [next[target], next[index]];
  return next;
}

// ---------------------------------------------------------------------------
// Snapshot <-> form

export function formFromSnapshot(snapshot: ConfigEditorSnapshot): ConfigEditorForm {
  const defaults = snapshot.defaults ?? ({} as ConfigEditorDefaults);
  return {
    defaults: {
      provider: text(defaults.provider),
      model: text(defaults.model),
      agent: text(defaults.agent),
      compactionModel: text(defaults.compaction_model),
      approval: text(defaults.approval),
      mcpApproval: text(defaults.mcp_approval),
      mode: text(defaults.mode),
      maxIterations: numberText(defaults.max_iterations),
      maxTurns: numberText(defaults.max_turns),
      contextWindow: numberText(defaults.context_window),
    },
    subagent: {
      provider: text(snapshot.subagent?.provider),
      model: text(snapshot.subagent?.model),
    },
    theme: text(snapshot.theme),
    providers: (snapshot.providers ?? []).map((provider, index) => providerToDraft(provider, `provider-${index}`)),
    mcpServers: (snapshot.mcp_servers ?? []).map((server, index) => serverToDraft(server, `server-${index}`)),
    permissions: (snapshot.permissions ?? []).map((rule, index) => permissionToDraft(rule, `permission-${index}`)),
    agents: [...(snapshot.agents ?? [])],
    themes: [...(snapshot.themes ?? [])],
  };
}

export function baselineFromSnapshot(snapshot: ConfigEditorSnapshot): ConfigEditorBaseline {
  const defaults = snapshot.defaults ?? ({} as ConfigEditorDefaults);
  return {
    defaults: {
      provider: text(defaults.provider),
      model: text(defaults.model),
      agent: text(defaults.agent),
      compactionModel: text(defaults.compaction_model),
      approval: text(defaults.approval),
      mcpApproval: text(defaults.mcp_approval),
      mode: text(defaults.mode),
      maxIterations: numberValue(defaults.max_iterations),
      maxTurns: numberValue(defaults.max_turns),
      contextWindow: numberValue(defaults.context_window),
    },
    subagent: {
      provider: text(snapshot.subagent?.provider),
      model: text(snapshot.subagent?.model),
    },
    theme: text(snapshot.theme),
    providers: (snapshot.providers ?? []).map(normalizeProvider),
    mcpServers: (snapshot.mcp_servers ?? []).map(normalizeServer),
    permissions: (snapshot.permissions ?? []).map(normalizePermission),
  };
}

export function newMCPServerDraft(key: string): MCPDraft {
  return {
    key,
    isNew: true,
    name: "",
    transport: "stdio",
    command: "",
    args: "",
    url: "",
    framing: "",
  };
}

export function nextServerKey(servers: MCPDraft[]): string {
  return nextKey(
    servers.map((server) => server.key),
    "mcp",
  );
}

// ---------------------------------------------------------------------------
// Arguments: one per line, or a simple shell-like line. Quotes group a value
// with spaces; a backslash escapes the next character outside single quotes.

export function splitArgs(textValue: string): string[] {
  const args: string[] = [];
  let current = "";
  let hasToken = false;
  let quote: "'" | '"' | null = null;

  for (let index = 0; index < textValue.length; index += 1) {
    const char = textValue[index];
    if (quote) {
      if (char === quote) {
        quote = null;
        continue;
      }
      if (quote === '"' && char === "\\" && index + 1 < textValue.length) {
        const next = textValue[index + 1];
        if (next === '"' || next === "\\") {
          current += next;
          index += 1;
          continue;
        }
      }
      current += char;
      continue;
    }
    if (char === "'" || char === '"') {
      quote = char;
      hasToken = true;
      continue;
    }
    if (char === "\\" && index + 1 < textValue.length) {
      const next = textValue[index + 1];
      if (next === "\n") {
        index += 1;
        continue;
      }
      current += next;
      index += 1;
      hasToken = true;
      continue;
    }
    if (/\s/.test(char)) {
      if (hasToken) {
        args.push(current);
        current = "";
        hasToken = false;
      }
      continue;
    }
    current += char;
    hasToken = true;
  }
  if (hasToken) args.push(current);
  return args;
}

const SAFE_ARG = /^[A-Za-z0-9_@%+=:,./-]+$/;

function quoteArg(arg: string): string {
  if (arg.length > 0 && SAFE_ARG.test(arg)) return arg;
  if (!arg.includes("'")) return `'${arg}'`;
  return `"${arg.replace(/\\/g, "\\\\").replace(/"/g, '\\"')}"`;
}

export function formatArgs(args: string[]): string {
  return args.map(quoteArg).join("\n");
}

export function mcpServerFromDraft(draft: MCPDraft): ConfigEditorMCPServer {
  const server: ConfigEditorMCPServer = {
    name: draft.name.trim(),
    transport: draft.transport.trim().toLowerCase(),
  };
  const command = draft.command.trim();
  if (command) server.command = command;
  const args = splitArgs(draft.args);
  if (args.length > 0) server.args = args;
  const url = draft.url.trim();
  if (url) server.url = url;
  const framing = draft.framing.trim();
  if (framing) server.framing = framing;
  return server;
}

// ---------------------------------------------------------------------------
// Validation and serialization

export function validateConfigForm(form: ConfigEditorForm): string | null {
  for (const { field, label } of INTEGER_FIELDS) {
    const value = form.defaults[field];
    if (parseInteger(value) === null) {
      return `${label} must be a non-negative whole number.`;
    }
  }

  const providerNames = new Set<string>();
  for (let index = 0; index < form.providers.length; index += 1) {
    const provider = form.providers[index];
    const label = `Provider ${index + 1}`;
    const name = provider.name.trim();
    if (!name) return `${label} needs a name.`;
    if (providerNames.has(name)) return `${label} duplicates the name "${name}".`;
    providerNames.add(name);
    const api = provider.api.trim().toLowerCase();
    if (api && api !== "openai" && api !== "anthropic" && api !== "copilot") {
      return `${label} API must be blank, openai, anthropic, or copilot.`;
    }
    const auth = provider.auth.trim().toLowerCase();
    if (auth && auth !== "api_key" && auth !== "oauth") {
      return `${label} auth must be blank, api_key, or oauth.`;
    }

    if (parseOptionalInteger(provider.timeout) === null) {
      return `${label} timeout must be a non-negative whole number.`;
    }
    if (parseOptionalInteger(provider.maxTokens) === null) {
      return `${label} max_tokens must be a non-negative whole number.`;
    }
    const replay = provider.reasoningReplay.trim().toLowerCase();
    if (replay && replay !== "auto" && replay !== "text" && replay !== "omit") {
      return `${label} reasoning_replay must be auto, text, or omit.`;
    }

    const modelNames = new Set<string>();
    for (let modelIndex = 0; modelIndex < provider.models.length; modelIndex += 1) {
      const modelName = provider.models[modelIndex].name.trim();
      if (!modelName) return `${label} model ${modelIndex + 1} needs a name.`;
      if (modelNames.has(modelName)) return `${label} duplicates the model "${modelName}".`;
      modelNames.add(modelName);
    }
  }

  const subAgentProvider = form.subagent.provider.trim();
  if (subAgentProvider && !providerNames.has(subAgentProvider)) {
    return `Sub-agent provider "${subAgentProvider}" is not configured on the Providers page.`;
  }

  const names = new Set<string>();
  for (let index = 0; index < form.mcpServers.length; index += 1) {
    const server = form.mcpServers[index];
    const label = `MCP server ${index + 1}`;
    const name = server.name.trim();
    if (!name) return `${label} needs a name.`;
    if (names.has(name)) return `${label} duplicates the name "${name}".`;
    names.add(name);
    const transport = server.transport.trim().toLowerCase();
    if (!transport) return `${label} needs a transport.`;
    if (transport !== "stdio" && transport !== "http") {
      return `${label} transport must be "stdio" or "http".`;
    }
    if (transport === "stdio" && !server.command.trim()) {
      return `${label} needs a command for stdio transport.`;
    }
    if (transport === "http" && !server.url.trim()) {
      return `${label} needs a URL for http transport.`;
    }
    const framing = server.framing.trim();
    if (framing && framing !== "newline" && framing !== "framed") {
      return `${label} framing must be "newline" or "framed".`;
    }
  }

  const permissionRules = new Set<string>();
  const permissionTools = new Set<string>();
  let previousTool = "";
  for (let index = 0; index < form.permissions.length; index += 1) {
    const rule = form.permissions[index];
    const label = `Permission rule ${index + 1}`;
    const tool = rule.tool.trim();
    if (!tool) return `${label} needs a tool.`;
    if (!isPermissionEffect(rule.effect)) {
      return `${label} effect must be allow, allow_prefix, deny, or ask.`;
    }
    if (rule.effect === "allow_prefix") {
      if (tool !== "bash") return `${label} allow_prefix is supported only for bash.`;
      if (!rule.resource.trim()) return `${label} needs a command prefix for allow_prefix.`;
    }
    const key = `${tool}\0${rule.resource.trim()}`;
    if (permissionRules.has(key)) return `${label} duplicates an earlier tool/resource rule.`;
    permissionRules.add(key);
    if (tool !== previousTool) {
      if (permissionTools.has(tool)) return `${label} must be grouped with the other ${tool} rules.`;
      permissionTools.add(tool);
      previousTool = tool;
    }
  }
  return null;
}

export function buildConfigEditorInput(form: ConfigEditorForm, expectedDigest: string): ConfigEditorInput {
  const error = validateConfigForm(form);
  if (error) throw new Error(error);
  const defaults: ConfigEditorDefaults = {
    provider: form.defaults.provider.trim(),
    model: form.defaults.model.trim(),
    agent: form.defaults.agent.trim(),
    compaction_model: form.defaults.compactionModel.trim(),
    approval: form.defaults.approval.trim(),
    mcp_approval: form.defaults.mcpApproval.trim(),
    mode: form.defaults.mode.trim(),
    max_iterations: parseInteger(form.defaults.maxIterations) ?? 0,
    max_turns: parseInteger(form.defaults.maxTurns) ?? 0,
    context_window: parseInteger(form.defaults.contextWindow) ?? 0,
  };
  return {
    expected_digest: expectedDigest,
    defaults,
    subagent: {
      provider: form.subagent.provider.trim(),
      model: form.subagent.model.trim(),
    },
    theme: form.theme.trim(),
    providers: form.providers.map(providerFromDraft),
    mcp_servers: form.mcpServers.map(mcpServerFromDraft),
    permissions: form.permissions.map(permissionFromDraft),
  };
}

// ---------------------------------------------------------------------------
// Dirty tracking: compare a normalized view so whitespace and numeric
// spelling ("05" vs "5") do not mark an untouched field dirty.

function numericSignature(raw: string): string {
  const parsed = parseInteger(raw);
  return parsed !== null ? String(parsed) : `invalid:${raw.trim()}`;
}

function optionalNumericSignature(raw: string): string {
  const parsed = parseOptionalInteger(raw);
  if (parsed === undefined) return "";
  return parsed === null ? `invalid:${raw.trim()}` : String(parsed);
}

function optionalNumberSignature(value: unknown): string {
  if (typeof value === "number" && Number.isFinite(value)) return String(value);
  if (value === undefined || value === null || value === "") return "";
  return `invalid:${String(value)}`;
}

function providerFormSignature(draft: ProviderDraft) {
  return {
    name: draft.name.trim(),
    displayName: draft.displayName.trim(),
    api: draft.api.trim(),
    auth: draft.auth.trim(),
    baseUrl: draft.baseUrl.trim(),
    timeout: optionalNumericSignature(draft.timeout),
    reasoningReplay: draft.reasoningReplay.trim().toLowerCase(),
    supportsCacheControl: draft.supportsCacheControl,
    maxTokens: optionalNumericSignature(draft.maxTokens),
    models: draft.models.map((model) => ({
      name: model.name.trim(),
      thinking: model.thinking === "auto" ? "" : model.thinking,
    })),
  };
}

function providerBaselineSignature(provider: ConfigEditorProvider) {
  const rawModels = (provider.models ?? []) as Array<ConfigEditorProviderModel | string>;
  return {
    name: text(provider.name).trim(),
    displayName: text(provider.display_name).trim(),
    api: text(provider.api).trim(),
    auth: text(provider.auth).trim(),
    baseUrl: text(provider.base_url).trim(),
    timeout: optionalNumberSignature(provider.timeout),
    reasoningReplay: text(provider.reasoning_replay).trim().toLowerCase(),
    supportsCacheControl: provider.supports_cache_control === true,
    maxTokens: optionalNumberSignature(provider.max_tokens),
    models: rawModels.map((model) => {
      if (typeof model === "string") return { name: model.trim(), thinking: "" };
      return {
        name: text(model.name).trim(),
        thinking: model.thinking === true ? "true" : model.thinking === false ? "false" : "",
      };
    }),
  };
}

function permissionFormSignature(draft: PermissionDraft) {
  return { tool: draft.tool.trim(), resource: draft.resource.trim(), effect: draft.effect };
}

function permissionBaselineSignature(rule: ConfigEditorPermission) {
  return {
    tool: text(rule.tool).trim(),
    resource: text(rule.resource).trim(),
    effect: text(rule.effect).trim().toLowerCase(),
  };
}

function formSignature(form: ConfigEditorForm): string {
  return JSON.stringify({
    defaults: [
      form.defaults.provider.trim(),
      form.defaults.model.trim(),
      form.defaults.agent.trim(),
      form.defaults.compactionModel.trim(),
      form.defaults.approval.trim(),
      form.defaults.mcpApproval.trim(),
      form.defaults.mode.trim(),
      numericSignature(form.defaults.maxIterations),
      numericSignature(form.defaults.maxTurns),
      numericSignature(form.defaults.contextWindow),
    ],
    subagent: {
      provider: form.subagent.provider.trim(),
      model: form.subagent.model.trim(),
    },
    theme: form.theme.trim(),
    providers: form.providers.map(providerFormSignature),
    mcpServers: form.mcpServers.map(mcpServerFromDraft),
    permissions: form.permissions.map(permissionFormSignature),
  });
}

function baselineSignature(baseline: ConfigEditorBaseline): string {
  return JSON.stringify({
    defaults: [
      baseline.defaults.provider.trim(),
      baseline.defaults.model.trim(),
      baseline.defaults.agent.trim(),
      baseline.defaults.compactionModel.trim(),
      baseline.defaults.approval.trim(),
      baseline.defaults.mcpApproval.trim(),
      baseline.defaults.mode.trim(),
      String(baseline.defaults.maxIterations),
      String(baseline.defaults.maxTurns),
      String(baseline.defaults.contextWindow),
    ],
    subagent: {
      provider: baseline.subagent.provider.trim(),
      model: baseline.subagent.model.trim(),
    },
    theme: baseline.theme.trim(),
    providers: baseline.providers.map(providerBaselineSignature),
    mcpServers: baseline.mcpServers,
    permissions: baseline.permissions.map(permissionBaselineSignature),
  });
}

export function isConfigFormDirty(form: ConfigEditorForm, baseline: ConfigEditorBaseline): boolean {
  return formSignature(form) !== baselineSignature(baseline);
}

export function configSaveNotice(backupPath: string, restarted: number): string {
  const backup = backupPath ? ` Backup written to ${backupPath}.` : "";
  const restart =
    restarted === 0
      ? " No running workspaces needed a restart."
      : ` Restarted ${restarted} running workspace${restarted === 1 ? "" : "s"}.`;
  return `Configuration saved.${backup}${restart}`;
}

// ---------------------------------------------------------------------------
// Select option derivation. Every select keeps a stored value selectable even
// when it is not in the known list (an older config, a removed provider), so
// the current value never silently resets to the blank option.

export interface SelectOption {
  value: string;
  label: string;
}

/** Options plus the current value appended when the list does not contain it. */
export function withCurrentValue(options: SelectOption[], current: string): SelectOption[] {
  const value = current.trim();
  if (!value || options.some((option) => option.value === value)) return options;
  return [...options, { value, label: value }];
}

/** Configured providers as select options, labelled displayName || name. */
export function providerOptions(providers: ProviderDraft[]): SelectOption[] {
  const seen = new Set<string>();
  const options: SelectOption[] = [];
  for (const provider of providers) {
    const name = provider.name.trim();
    if (!name || seen.has(name)) continue;
    seen.add(name);
    options.push({ value: name, label: provider.displayName.trim() || name });
  }
  return options;
}

/**
 * Model names for a provider selection: the chosen provider's declared models,
 * the union of every provider's models when no provider is chosen, or none when
 * the chosen name is absent from the form. Deduplicated, in provider order.
 */
export function modelPool(providers: ProviderDraft[], providerName: string): string[] {
  const chosen = providerName.trim();
  const selected = chosen ? providers.find((provider) => provider.name.trim() === chosen) : undefined;
  // Blank keeps modelPool's historical all-provider union for its existing
  // callers. A named provider that is not in the form has no declared models;
  // modelOptions can still offer that provider's discovered list and the
  // stored value rather than incorrectly pooling every provider.
  const source = chosen ? (selected ? [selected] : []) : providers;
  const lists = source.map((provider) => (provider.name.trim() ? provider.models.map((model) => model.name) : []));
  return mergeModelNames(...lists);
}

/**
 * Deduplicates model names in order, dropping blanks. Shared by modelPool
 * (config-declared models) and modelOptions (which unions them with the
 * bridge-discovered list) so both apply exactly the same normalization.
 */
export function mergeModelNames(...lists: Array<Array<string | null | undefined>>): string[] {
  const seen = new Set<string>();
  const names: string[] = [];
  for (const list of lists) {
    for (const raw of list ?? []) {
      const name = (raw ?? "").trim();
      if (!name || seen.has(name)) continue;
      seen.add(name);
      names.push(name);
    }
  }
  return names;
}

/**
 * Model select options for a chosen provider: the union of the models the
 * form declares for that provider (live edits on the Providers page show up
 * immediately) and the models the bridge discovered for it, deduplicated with
 * the declared ones first. The stored value stays selectable. With no
 * provider chosen the pool is empty — the select is disabled then — and with
 * no known models the blank option plus the current value is enough.
 */
export function modelOptions(
  providers: ProviderDraft[],
  providerName: string,
  current: string,
  discovered: string[] = [],
): SelectOption[] {
  const chosen = providerName.trim();
  const names = chosen ? mergeModelNames(modelPool(providers, chosen), discovered) : [];
  return withCurrentValue(
    names.map((name) => ({ value: name, label: name })),
    current,
  );
}

/** Disabled state and blank label for a model select gated on its provider. */
export function modelSelectState(
  providerName: string,
  disabled: boolean,
  blankLabel: string,
): { disabled: boolean; blankLabel: string } {
  const providerChosen = providerName.trim().length > 0;
  return {
    disabled: disabled || !providerChosen,
    blankLabel: providerChosen ? blankLabel : "Select a provider first",
  };
}

/** Persona options from the snapshot's agents list, keeping the stored value. */
export function agentOptions(agents: string[], current: string): SelectOption[] {
  return withCurrentValue(
    agents.map((name) => ({ value: name, label: name })),
    current,
  );
}

/** Theme options from the snapshot's themes list, keeping the stored value. */
export function themeOptions(themes: string[], current: string): SelectOption[] {
  return withCurrentValue(
    themes.map((name) => ({ value: name, label: name })),
    current,
  );
}

/** Fixed-vocabulary select options (approval, mode, api, auth, ...), keeping the stored value. */
export function fixedOptions(values: string[], current: string): SelectOption[] {
  return withCurrentValue(
    values.map((value) => ({ value, label: value })),
    current,
  );
}
