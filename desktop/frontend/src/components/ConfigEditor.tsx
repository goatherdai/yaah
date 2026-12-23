import { Button, TextArea, TextField } from "@radix-ui/themes";
import {
  agentOptions,
  fixedOptions,
  modelOptions,
  modelSelectState,
  newMCPServerDraft,
  nextServerKey,
  providerOptions,
  themeOptions,
  withCurrentValue,
  type ConfigEditorDefaultsDraft,
  type ConfigEditorForm,
  type SettingsPage,
} from "../lib/config-editor";
import type { ProviderModelMap } from "../hooks/use-provider-models";
import { Field, SelectField } from "./SettingsControls";
import { Card } from "./ui/Card";

export interface ConfigEditorProps {
  page: Extract<SettingsPage, "general" | "agents" | "mcp-servers">;
  form: ConfigEditorForm;
  disabled: boolean;
  providerModels: ProviderModelMap;
  changeForm: (updater: (current: ConfigEditorForm) => ConfigEditorForm) => void;
}

const NUMERIC_FIELDS: Array<{
  field: "maxIterations" | "maxTurns" | "contextWindow";
  label: string;
  placeholder: string;
}> = [
  { field: "maxIterations", label: "Max iterations", placeholder: "50" },
  { field: "maxTurns", label: "Max turns", placeholder: "0 (off)" },
  { field: "contextWindow", label: "Context window", placeholder: "e.g. 128000" },
];

const APPROVAL_VALUES = ["ask", "allow", "deny"];
const MODE_VALUES = ["full", "read-only"];
const TRANSPORT_VALUES = ["stdio", "http"];
const FRAMING_VALUES = ["newline", "framed"];

export function ConfigEditor({ page, form, disabled, providerModels, changeForm }: ConfigEditorProps) {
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
          Appearance for the desktop. Session defaults live on the Agents page; API keys stay with their provider on the
          Providers page.
        </p>
        <Card className="p-3">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <SelectField
              label="Theme"
              ariaLabel="Theme"
              hint="Blank = auto (default). Other names resolve to ~/.yaah/themes/<name>.yml."
              value={form.theme}
              disabled={disabled}
              blankLabel="Auto (default)"
              options={themeOptions(form.themes, form.theme)}
              onChange={(value) => changeForm((current) => ({ ...current, theme: value }))}
            />
          </div>
        </Card>
      </section>
    );
  }

  if (page === "agents") {
    const configuredProviders = form.providers.filter((provider) => provider.name.trim());
    const defaultProvider = form.defaults.provider.trim();
    const subagentProvider = form.subagent.provider.trim();
    const defaultModelState = modelSelectState(defaultProvider, disabled, "Auto (provider default)");
    const compactionModelState = modelSelectState(defaultProvider, disabled, "Inherit main model");
    const subagentModelState = modelSelectState(subagentProvider, disabled, "Inherit (blank)");
    const defaultModelPool = modelOptions(
      configuredProviders,
      defaultProvider,
      form.defaults.model,
      providerModels[defaultProvider] ?? [],
    );
    const compactionModelPool = modelOptions(
      configuredProviders,
      defaultProvider,
      form.defaults.compactionModel,
      providerModels[defaultProvider] ?? [],
    );
    const subagentModelPool = modelOptions(
      configuredProviders,
      subagentProvider,
      form.subagent.model,
      providerModels[subagentProvider] ?? [],
    );

    return (
      <section aria-labelledby="settings-agents-heading">
        <h3 id="settings-agents-heading" className="section-label mb-2.5">
          Agents
        </h3>
        <p className="mb-3 leading-relaxed text-fg-faint">
          Defaults used when a session starts: routing, persona, loop limits, approvals, and compaction.
        </p>
        <Card className="p-3">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <SelectField
              label="Default provider"
              ariaLabel="Default provider"
              hint="Blank = first usable provider."
              value={form.defaults.provider}
              disabled={disabled}
              blankLabel="Auto (first usable)"
              options={withCurrentValue(providerOptions(configuredProviders), form.defaults.provider)}
              onChange={(value) => updateDefaults("provider", value)}
            />
            <SelectField
              label="Default model"
              ariaLabel="Default model"
              hint="Blank = the provider's default model."
              value={form.defaults.model}
              disabled={defaultModelState.disabled}
              blankLabel={defaultModelState.blankLabel}
              options={defaultModelPool}
              onChange={(value) => updateDefaults("model", value)}
            />
            <SelectField
              label="Default agent"
              ariaLabel="Default agent"
              hint="Blank = the build persona."
              value={form.defaults.agent}
              disabled={disabled}
              blankLabel="Default (build)"
              options={agentOptions(form.agents, form.defaults.agent)}
              onChange={(value) => updateDefaults("agent", value)}
            />
            <SelectField
              label="Compaction model"
              ariaLabel="Compaction model"
              value={form.defaults.compactionModel}
              disabled={compactionModelState.disabled}
              blankLabel={compactionModelState.blankLabel}
              options={compactionModelPool}
              onChange={(value) => updateDefaults("compactionModel", value)}
            />
            <SelectField
              label="Approval"
              ariaLabel="Approval"
              value={form.defaults.approval}
              disabled={disabled}
              blankLabel="Default (ask)"
              options={fixedOptions(APPROVAL_VALUES, form.defaults.approval)}
              onChange={(value) => updateDefaults("approval", value)}
            />
            <SelectField
              label="MCP approval"
              ariaLabel="MCP approval"
              value={form.defaults.mcpApproval}
              disabled={disabled}
              blankLabel="Default (ask)"
              options={fixedOptions(APPROVAL_VALUES, form.defaults.mcpApproval)}
              onChange={(value) => updateDefaults("mcpApproval", value)}
            />
            <SelectField
              label="Default mode"
              ariaLabel="Default mode"
              value={form.defaults.mode}
              disabled={disabled}
              blankLabel="Default (full)"
              options={fixedOptions(MODE_VALUES, form.defaults.mode)}
              onChange={(value) => updateDefaults("mode", value)}
            />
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
        </Card>
        <Card className="mt-3 p-3">
          <h4 className="mb-1 text-xs font-medium text-fg">Sub-agents</h4>
          <p className="mb-3 leading-relaxed text-fg-faint">
            Leave either field blank to inherit the main session&apos;s provider or model. Per-role overrides are
            preserved.
          </p>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <SelectField
              label="Sub-agent provider"
              ariaLabel="Sub-agent provider"
              hint="Blank = inherit main provider."
              value={form.subagent.provider}
              disabled={disabled}
              blankLabel="Inherit (blank)"
              options={withCurrentValue(providerOptions(configuredProviders), form.subagent.provider)}
              onChange={(value) => updateSubAgent("provider", value)}
            />
            <SelectField
              label="Sub-agent model"
              ariaLabel="Sub-agent model"
              hint="Blank = inherit main model."
              value={form.subagent.model}
              disabled={subagentModelState.disabled}
              blankLabel={subagentModelState.blankLabel}
              options={subagentModelPool}
              onChange={(value) => updateSubAgent("model", value)}
            />
          </div>
        </Card>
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
        <Card as="p" dashed className="p-3 text-fg-faint">
          No MCP servers configured.
        </Card>
      ) : (
        <ul className="space-y-2">
          {form.mcpServers.map((server, index) => {
            const rowLabel = `MCP server ${index + 1}`;
            return (
              <Card as="li" key={server.key} className="p-3">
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
                  <SelectField
                    label="Transport"
                    ariaLabel={`${rowLabel} transport`}
                    value={server.transport}
                    disabled={disabled}
                    blankLabel={server.transport.trim() ? undefined : "Default (stdio)"}
                    options={fixedOptions(TRANSPORT_VALUES, server.transport)}
                    onChange={(value) => updateServer(server.key, { transport: value })}
                  />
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
                  <SelectField
                    label="Framing"
                    ariaLabel={`${rowLabel} framing`}
                    hint="Blank = auto (used by stdio)."
                    value={server.framing}
                    disabled={disabled}
                    blankLabel="Auto"
                    options={fixedOptions(FRAMING_VALUES, server.framing)}
                    onChange={(value) => updateServer(server.key, { framing: value })}
                  />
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
              </Card>
            );
          })}
        </ul>
      )}
    </section>
  );
}
