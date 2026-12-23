import { Button, TextField } from "@radix-ui/themes";
import { newProviderDraft, newProviderModelDraft, nextProviderKey, nextProviderModelKey } from "../lib/config-editor";
import type { ConfigEditorForm, ProviderDraft, ProviderModelDraft } from "../lib/config-editor";
import type { ProviderCredentialInfo } from "../types/settings";
import { ProviderCredentials } from "./ProviderCredentials";
import { CHECKBOX_CLASS, Field, SELECT_CLASS } from "./SettingsControls";
import { Card } from "./ui/Card";
import { SectionHeader } from "./ui/SectionHeader";

export interface SettingsProvidersPageProps {
  active: boolean;
  disabled: boolean;
  form: ConfigEditorForm;
  changeForm: (updater: (current: ConfigEditorForm) => ConfigEditorForm) => void;
  providerCredentials: ProviderCredentialInfo[];
  providerCredentialError: string;
  credentialsBusy: boolean;
  onSaveProviderCredential: (provider: string, secret: string) => Promise<number>;
  onDeleteProviderCredential: (provider: string) => Promise<number>;
}

export function SettingsProvidersPage({
  active,
  disabled,
  form,
  changeForm,
  providerCredentials,
  providerCredentialError,
  credentialsBusy,
  onSaveProviderCredential,
  onDeleteProviderCredential,
}: SettingsProvidersPageProps) {
  const updateProvider = (key: string, patch: Partial<Omit<ProviderDraft, "key" | "models" | "isNew">>) => {
    changeForm((current) => ({
      ...current,
      providers: current.providers.map((provider) => (provider.key === key ? { ...provider, ...patch } : provider)),
    }));
  };

  const addProvider = () => {
    changeForm((current) => ({
      ...current,
      providers: [...current.providers, newProviderDraft(nextProviderKey(current.providers))],
    }));
  };

  const removeProvider = (key: string) => {
    changeForm((current) => ({
      ...current,
      providers: current.providers.filter((provider) => provider.key !== key),
    }));
  };

  const updateModel = (providerKey: string, modelKey: string, patch: Partial<Omit<ProviderModelDraft, "key">>) => {
    changeForm((current) => ({
      ...current,
      providers: current.providers.map((provider) =>
        provider.key === providerKey
          ? {
              ...provider,
              models: provider.models.map((model) => (model.key === modelKey ? { ...model, ...patch } : model)),
            }
          : provider,
      ),
    }));
  };

  const addModel = (providerKey: string) => {
    changeForm((current) => ({
      ...current,
      providers: current.providers.map((provider) =>
        provider.key === providerKey
          ? { ...provider, models: [...provider.models, newProviderModelDraft(nextProviderModelKey(provider.models))] }
          : provider,
      ),
    }));
  };

  const removeModel = (providerKey: string, modelKey: string) => {
    changeForm((current) => ({
      ...current,
      providers: current.providers.map((provider) =>
        provider.key === providerKey
          ? { ...provider, models: provider.models.filter((model) => model.key !== modelKey) }
          : provider,
      ),
    }));
  };

  return (
    <section aria-labelledby="settings-providers-heading">
      <div className="mb-2 flex flex-wrap items-start justify-between gap-2">
        <div>
          <h3 id="settings-providers-heading" className="section-label mb-2.5">
            Providers
          </h3>
          <p className="max-w-2xl leading-relaxed text-fg-faint">
            Safe provider settings and model overrides. API keys, custom headers, and OAuth client values are never
            displayed here — saving preserves them in config.yaml.
          </p>
        </div>
        <Button
          size="1"
          type="button"
          variant="soft"
          color="gray"
          aria-label="Add provider"
          disabled={disabled}
          onClick={addProvider}
        >
          Add provider
        </Button>
      </div>

      {form.providers.length === 0 ? (
        <Card as="p" dashed className="p-3 text-fg-faint">
          No providers configured.
        </Card>
      ) : (
        <ul className="space-y-2">
          {form.providers.map((provider, index) => {
            const rowLabel = `Provider ${index + 1}`;
            return (
              <Card as="li" key={provider.key} className="p-3">
                <div className="mb-2 flex items-center justify-between gap-2">
                  <span className="text-[10px] font-medium text-fg-muted">{rowLabel}</span>
                  <Button
                    size="1"
                    type="button"
                    variant="soft"
                    color="gray"
                    aria-label={`Remove ${rowLabel}`}
                    disabled={disabled}
                    onClick={() => removeProvider(provider.key)}
                  >
                    Remove
                  </Button>
                </div>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <Field label="Name">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} name`}
                      placeholder="e.g. openai"
                      value={provider.name}
                      disabled={disabled || !provider.isNew}
                      readOnly={!provider.isNew}
                      title={
                        provider.isNew
                          ? undefined
                          : "Existing provider names are locked so secrets in config.yaml (API keys, headers, OAuth values) are not silently discarded. To rename, remove it, save, then add the new provider."
                      }
                      spellCheck={false}
                      onChange={(event) => updateProvider(provider.key, { name: event.target.value })}
                    />
                  </Field>
                  <Field label="Display name">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} display name`}
                      placeholder="OpenAI"
                      value={provider.displayName}
                      disabled={disabled}
                      spellCheck={false}
                      onChange={(event) => updateProvider(provider.key, { displayName: event.target.value })}
                    />
                  </Field>
                  <Field label="API" hint='Blank = default ("openai"; also "anthropic", "copilot").'>
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} api`}
                      placeholder="openai"
                      value={provider.api}
                      disabled={disabled}
                      spellCheck={false}
                      onChange={(event) => updateProvider(provider.key, { api: event.target.value })}
                    />
                  </Field>
                  <Field label="Auth" hint='Blank = default ("api_key"); "oauth" uses yaah login.'>
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} auth`}
                      placeholder="api_key"
                      value={provider.auth}
                      disabled={disabled}
                      spellCheck={false}
                      onChange={(event) => updateProvider(provider.key, { auth: event.target.value })}
                    />
                  </Field>
                  <Field label="Base URL" className="sm:col-span-2">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} base URL`}
                      placeholder="https://api.openai.com/v1"
                      value={provider.baseUrl}
                      disabled={disabled}
                      spellCheck={false}
                      onChange={(event) => updateProvider(provider.key, { baseUrl: event.target.value })}
                    />
                  </Field>
                  <Field label="Timeout (seconds)" hint="Blank = provider default.">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} timeout`}
                      inputMode="numeric"
                      placeholder="e.g. 120"
                      value={provider.timeout}
                      disabled={disabled}
                      onChange={(event) => updateProvider(provider.key, { timeout: event.target.value })}
                    />
                  </Field>
                  <Field label="Max tokens" hint="Blank = request default.">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} max tokens`}
                      inputMode="numeric"
                      placeholder="e.g. 16384"
                      value={provider.maxTokens}
                      disabled={disabled}
                      onChange={(event) => updateProvider(provider.key, { maxTokens: event.target.value })}
                    />
                  </Field>
                  <Field label="Reasoning replay" hint="Blank = auto; auto, text, or omit.">
                    <TextField.Root
                      size="1"
                      aria-label={`${rowLabel} reasoning replay`}
                      placeholder="auto"
                      value={provider.reasoningReplay}
                      disabled={disabled}
                      spellCheck={false}
                      onChange={(event) => updateProvider(provider.key, { reasoningReplay: event.target.value })}
                    />
                  </Field>
                  <div className="flex min-w-0 flex-col gap-1">
                    <span className="text-[10px] font-medium text-fg-muted">Cache control</span>
                    <label className="flex h-6 items-center gap-2 text-xs text-surround-fg">
                      <input
                        type="checkbox"
                        className={CHECKBOX_CLASS}
                        aria-label={`${rowLabel} supports cache control`}
                        checked={provider.supportsCacheControl}
                        disabled={disabled}
                        onChange={(event) =>
                          updateProvider(provider.key, { supportsCacheControl: event.target.checked })
                        }
                      />
                      <span>Supports cache control</span>
                    </label>
                    <span className="text-[10px] text-fg-faint">
                      Only enable for Anthropic-style endpoints that accept cache_control.
                    </span>
                  </div>
                </div>

                <div className="mt-3 border-t border-slate-800/80 pt-3">
                  <div className="mb-2 flex items-center justify-between gap-2">
                    <SectionHeader as="span" tone="muted">
                      Models
                    </SectionHeader>
                    <Button
                      size="1"
                      type="button"
                      variant="soft"
                      color="gray"
                      aria-label={`Add model to ${rowLabel.toLowerCase()}`}
                      disabled={disabled}
                      onClick={() => addModel(provider.key)}
                    >
                      Add model
                    </Button>
                  </div>
                  {provider.models.length === 0 ? (
                    <p className="text-fg-faint">No models configured.</p>
                  ) : (
                    <ul className="space-y-2">
                      {provider.models.map((model, modelIndex) => {
                        const modelLabel = `${rowLabel} model ${modelIndex + 1}`;
                        return (
                          <li key={model.key} className="flex flex-wrap items-end gap-2">
                            <Field label="Model name" className="min-w-40 flex-1">
                              <TextField.Root
                                size="1"
                                aria-label={`${modelLabel} name`}
                                placeholder="gpt-4o"
                                value={model.name}
                                disabled={disabled}
                                spellCheck={false}
                                onChange={(event) => updateModel(provider.key, model.key, { name: event.target.value })}
                              />
                            </Field>
                            <Field label="Thinking" hint="Auto lets the registry decide.">
                              <select
                                className={SELECT_CLASS}
                                aria-label={`${modelLabel} thinking`}
                                value={model.thinking}
                                disabled={disabled}
                                onChange={(event) =>
                                  updateModel(provider.key, model.key, {
                                    thinking: event.target.value as ProviderModelDraft["thinking"],
                                  })
                                }
                              >
                                <option value="auto">Auto</option>
                                <option value="true">True</option>
                                <option value="false">False</option>
                              </select>
                            </Field>
                            <Button
                              size="1"
                              type="button"
                              variant="soft"
                              color="gray"
                              aria-label={`Remove ${modelLabel}`}
                              disabled={disabled}
                              onClick={() => removeModel(provider.key, model.key)}
                            >
                              Remove
                            </Button>
                          </li>
                        );
                      })}
                    </ul>
                  )}
                </div>
              </Card>
            );
          })}
        </ul>
      )}

      <div className="mt-5 border-t border-slate-800/80 pt-4">
        <ProviderCredentials
          active={active}
          providers={providerCredentials}
          error={providerCredentialError}
          busy={credentialsBusy}
          onSave={onSaveProviderCredential}
          onDelete={onDeleteProviderCredential}
        />
      </div>
    </section>
  );
}
