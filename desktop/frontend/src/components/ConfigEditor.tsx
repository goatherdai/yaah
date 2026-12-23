import { Button, TextArea, TextField } from "@radix-ui/themes";
import {
  newMCPServerDraft,
  nextServerKey,
  type ConfigEditorDefaultsDraft,
  type ConfigEditorForm,
  type SettingsPage,
} from "../lib/config-editor";
import { Field, SELECT_CLASS } from "./SettingsControls";

export interface ConfigEditorProps {
  page: Extract<SettingsPage, "general" | "agent" | "mcp-servers">;
  form: ConfigEditorForm;
  disabled: boolean;
  changeForm: (updater: (current: ConfigEditorForm) => ConfigEditorForm) => void;
}

const GENERAL_TEXT_FIELDS: Array<{ field: keyof ConfigEditorDefaultsDraft; label: string; placeholder: string }> = [
  { field: "provider", label: "Default provider", placeholder: "e.g. openai" },
  { field: "model", label: "Default model", placeholder: "e.g. gpt-4o" },
  { field: "agent", label: "Default agent", placeholder: "build" },
];

const AGENT_TEXT_FIELDS: Array<{ field: keyof ConfigEditorDefaultsDraft; label: string; placeholder: string }> = [
  { field: "compactionModel", label: "Compaction model", placeholder: "e.g. gpt-4o-mini" },
  { field: "approval", label: "Approval", placeholder: "ask" },
  { field: "mcpApproval", label: "MCP approval", placeholder: "ask" },
  { field: "mode", label: "Default mode", placeholder: "full" },
];

const NUMERIC_FIELDS: Array<{
  field: "maxIterations" | "maxTurns" | "contextWindow";
  label: string;
  placeholder: string;
}> = [
  { field: "maxIterations", label: "Max iterations", placeholder: "50" },
  { field: "maxTurns", label: "Max turns", placeholder: "0 (off)" },
  { field: "contextWindow", label: "Context window", placeholder: "e.g. 128000" },
];

export function ConfigEditor({ page, form, disabled, changeForm }: ConfigEditorProps) {
  const updateDefaults = (field: keyof ConfigEditorDefaultsDraft, value: string) => {
    changeForm((current) => ({ ...current, defaults: { ...current.defaults, [field]: value } }));
  };

  const updateSubAgent = (field: "provider" | "model", value: string) => {
    changeForm((current) => ({ ...current, subagent: { ...current.subagent, [field]: value } }));
  };

  const updateServer = (
    key: string,
    patch: Partial<Omit<NonNullable<ConfigEditorForm["mcpServers"][number]>, "key">>,
  ) => {
    changeForm((current) => ({
      ...current,
      mcpServers: current.mcpServers.map((server) => (server.key === key ? { ...server, ...patch } : server)),
    }));
  };

  const addServer = () => {
    changeForm((current) => ({
      ...current,
      mcpServers: [...current.mcpServers, newMCPServerDraft(nextServerKey(current.mcpServers))],
    }));
  };

  const removeServer = (key: string) => {
    changeForm((current) => ({
      ...current,
      mcpServers: current.mcpServers.filter((server) => server.key !== key),
    }));
  };

  if (page === "general") {
    return (
      <section aria-labelledby="settings-general-heading">
        <h3 id="settings-general-heading" className="section-label mb-2.5">
          General
        </h3>
        <p className="mb-3 leading-relaxed text-fg-faint">
          Defaults used when a session starts. API keys stay under Provider credentials on the Providers page.
        </p>
        <div className="rounded-lg border border-slate-800/80 bg-surround-panel/60 p-3">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            {GENERAL_TEXT_FIELDS.map(({ field, label, placeholder }) => (
              <Field key={field} label={label}>
                <TextField.Root
                  size="1"
                  aria-label={label}
                  placeholder={placeholder}
                  value={form.defaults[field]}
                  disabled={disabled}
                  spellCheck={false}
                  onChange={(event) => updateDefaults(field, event.target.value)}
                />
              </Field>
            ))}
            <Field label="Theme">
              <TextField.Root
                size="1"
                aria-label="Theme"
                placeholder="dark"
                value={form.theme}
                disabled={disabled}
                spellCheck={false}
                onChange={(event) => changeForm((current) => ({ ...current, theme: event.target.value }))}
              />
            </Field>
          </div>
        </div>
      </section>
    );
  }

  if (page === "agent") {
    const configuredProviders = form.providers.filter((provider) => provider.name.trim());
    const selectedProvider = configuredProviders.find(
      (provider) => provider.name.trim() === form.subagent.provider.trim(),
    );
    const modelPool = selectedProvider
      ? selectedProvider.models.map((model) => model.name.trim()).filter(Boolean)
      : configuredProviders.flatMap((provider) => provider.models.map((model) => model.name.trim())).filter(Boolean);
    const subagentModelOptions = [...new Set(modelPool)];
    const currentModel = form.subagent.model.trim();
    if (currentModel && !subagentModelOptions.includes(currentModel)) {
      subagentModelOptions.push(currentModel);
    }

    return (
      <section aria-labelledby="settings-agent-heading">
        <h3 id="settings-agent-heading" className="section-label mb-2.5">
          Agent
        </h3>
        <p className="mb-3 leading-relaxed text-fg-faint">
          Loop limits, approvals, compaction, and optional provider/model routing for dispatched sub-agents.
        </p>
        <div className="rounded-lg border border-slate-800/80 bg-surround-panel/60 p-3">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            {AGENT_TEXT_FIELDS.map(({ field, label, placeholder }) => (
              <Field key={field} label={label}>
                <TextField.Root
                  size="1"
                  aria-label={label}
                  placeholder={placeholder}
                  value={form.defaults[field]}
                  disabled={disabled}
                  spellCheck={false}
                  onChange={(event) => updateDefaults(field, event.target.value)}
                />
              </Field>
            ))}
            {NUMERIC_FIELDS.map(({ field, label, placeholder }) => (
              <Field key={field} label={label}>
                <TextField.Root
                  size="1"
                  aria-label={label}
                  inputMode="numeric"
                  placeholder={placeholder}
                  value={form.defaults[field]}
                  disabled={disabled}
                  onChange={(event) => updateDefaults(field, event.target.value)}
                />
              </Field>
            ))}
          </div>
        </div>
        <div className="mt-3 rounded-lg border border-slate-800/80 bg-surround-panel/60 p-3">
          <h4 className="mb-1 text-xs font-medium text-fg">Sub-agents</h4>
          <p className="mb-3 leading-relaxed text-fg-faint">
            Leave either field blank to inherit the main session&apos;s provider or model. Per-role overrides are
            preserved.
          </p>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <Field label="Sub-agent provider" hint="Blank = inherit main provider.">
              <select
                className={SELECT_CLASS}
                aria-label="Sub-agent provider"
                value={form.subagent.provider.trim()}
                disabled={disabled}
                onChange={(event) => updateSubAgent("provider", event.target.value)}
              >
                <option value="">Inherit (blank)</option>
                {configuredProviders.map((provider) => {
                  const name = provider.name.trim();
                  const label = provider.displayName.trim() || name;
                  return (
                    <option key={name} value={name}>
                      {label}
                    </option>
                  );
                })}
                {form.subagent.provider.trim() &&
                  !configuredProviders.some((provider) => provider.name.trim() === form.subagent.provider.trim()) && (
                    <option value={form.subagent.provider.trim()}>{form.subagent.provider.trim()}</option>
                  )}
              </select>
            </Field>
            <Field label="Sub-agent model" hint="Blank = inherit main model.">
              <select
                className={SELECT_CLASS}
                aria-label="Sub-agent model"
                value={form.subagent.model.trim()}
                disabled={disabled}
                onChange={(event) => updateSubAgent("model", event.target.value)}
              >
                <option value="">Inherit (blank)</option>
                {subagentModelOptions.map((model) => (
                  <option key={model} value={model}>
                    {model}
                  </option>
                ))}
              </select>
            </Field>
          </div>
        </div>
      </section>
    );
  }

  return (
    <section aria-labelledby="settings-mcp-heading">
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <h3 id="settings-mcp-heading" className="section-label">
          MCP servers
        </h3>
        <Button
          size="1"
          type="button"
          variant="soft"
          color="gray"
          aria-label="Add MCP server"
          disabled={disabled}
          onClick={addServer}
        >
          Add server
        </Button>
      </div>
      <p className="mb-3 leading-relaxed text-fg-faint">
        Existing server names stay locked; environment and header values are preserved from config.yaml.
      </p>
      {form.mcpServers.length === 0 ? (
        <p className="rounded-lg border border-dashed border-slate-800/80 p-3 text-fg-faint">
          No MCP servers configured.
        </p>
      ) : (
        <ul className="space-y-2">
          {form.mcpServers.map((server, index) => {
            const rowLabel = `MCP server ${index + 1}`;
            return (
              <li key={server.key} className="rounded-lg border border-slate-800/80 bg-surround-panel/60 p-3">
                <div className="mb-2 flex items-center justify-between gap-2">
                  <span className="text-[10px] font-medium text-fg-muted">{rowLabel}</span>
                  <Button
                    size="1"
                    type="button"
                    variant="soft"
                    color="gray"
                    aria-label={`Remove ${rowLabel}`}
                    disabled={disabled}
                    onClick={() => removeServer(server.key)}
                  >
                    Remove
                  </Button>
                </div>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <Field label="Name">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} name`}
                      placeholder="filesystem"
                      value={server.name}
                      disabled={disabled || !server.isNew}
                      readOnly={!server.isNew}
                      title={
                        server.isNew
                          ? undefined
                          : "To rename a server, remove it and save before creating its replacement so existing environment and header secrets are not silently discarded."
                      }
                      spellCheck={false}
                      onChange={(event) => updateServer(server.key, { name: event.target.value })}
                    />
                  </Field>
                  <Field label="Transport">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} transport`}
                      placeholder="stdio or http"
                      value={server.transport}
                      disabled={disabled}
                      spellCheck={false}
                      onChange={(event) => updateServer(server.key, { transport: event.target.value })}
                    />
                  </Field>
                  <Field label="Command">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} command`}
                      placeholder="npx"
                      value={server.command}
                      disabled={disabled}
                      spellCheck={false}
                      onChange={(event) => updateServer(server.key, { command: event.target.value })}
                    />
                  </Field>
                  <Field label="Framing" hint="Blank = auto, newline, or framed (used by stdio).">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} framing`}
                      placeholder="blank = auto"
                      value={server.framing}
                      disabled={disabled}
                      spellCheck={false}
                      onChange={(event) => updateServer(server.key, { framing: event.target.value })}
                    />
                  </Field>
                  <Field label="URL" className="sm:col-span-2">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} url`}
                      placeholder="http://localhost:3333/mcp"
                      value={server.url}
                      disabled={disabled}
                      spellCheck={false}
                      onChange={(event) => updateServer(server.key, { url: event.target.value })}
                    />
                  </Field>
                  <Field
                    label="Args"
                    hint="One argument per line, or shell-style with quotes."
                    className="sm:col-span-2"
                  >
                    <TextArea
                      size="1"
                      rows={2}
                      aria-label={`${rowLabel} args`}
                      placeholder={"-y\nserver"}
                      value={server.args}
                      disabled={disabled}
                      spellCheck={false}
                      className="min-h-16 resize-y font-mono"
                      onChange={(event) => updateServer(server.key, { args: event.target.value })}
                    />
                  </Field>
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
