import { Button, Dialog, Select } from "@radix-ui/themes";
import type { ACPConfigOption } from "../types/acp";
import type { MCPServerInfo, ProviderCredentialInfo } from "../types/settings";
import type { WorkspaceInfo } from "../types/workspace";
import { ConfigOptionItems } from "./ConfigOptionItems";
import { ModelSelect } from "./ModelSelect";
import { ProviderCredentials } from "./ProviderCredentials";

const SHORTCUTS = [
  { keys: ":", action: "Show command typeahead" },
  { keys: "⌘, / Ctrl+,", action: "Open settings" },
  { keys: "Enter", action: "Send prompt" },
  { keys: "Shift+Enter", action: "New line" },
  { keys: "Esc", action: "Close dialogs" },
];

export interface SettingsPanelProps {
  open: boolean;
  workspaces: WorkspaceInfo[];
  activeWorkspace: WorkspaceInfo | null;
  hasSession: boolean;
  configOptions: ACPConfigOption[];
  mcpServers: MCPServerInfo[];
  mcpError: string;
  providerCredentials: ProviderCredentialInfo[];
  providerCredentialError: string;
  credentialsBusy: boolean;
  onSaveProviderCredential: (provider: string, secret: string) => Promise<number>;
  onDeleteProviderCredential: (provider: string) => Promise<number>;
  onConfigChange: (configId: string, value: string) => void;
  onClose: () => void;
}

export function SettingsPanel({
  open,
  workspaces,
  activeWorkspace,
  hasSession,
  configOptions,
  mcpServers,
  mcpError,
  providerCredentials,
  providerCredentialError,
  credentialsBusy,
  onSaveProviderCredential,
  onDeleteProviderCredential,
  onConfigChange,
  onClose,
}: SettingsPanelProps) {
  return (
    <Dialog.Root open={open} onOpenChange={(next) => !next && onClose()}>
      <Dialog.Content maxWidth="672px" aria-describedby={undefined} className="p-0">
        <div className="flex items-center justify-between border-b border-slate-800/80 bg-slate-900/30 px-5 py-4">
          <Dialog.Title className="text-sm font-semibold text-slate-100">Settings</Dialog.Title>
          <Dialog.Close>
            <Button size="1" variant="soft" color="gray" aria-label="Close settings">
              Close
            </Button>
          </Dialog.Close>
        </div>

        <div className="max-h-[70vh] space-y-6 overflow-y-auto p-5 text-xs">
          <ProviderCredentials
            active={open}
            providers={providerCredentials}
            error={providerCredentialError}
            busy={credentialsBusy}
            onSave={onSaveProviderCredential}
            onDelete={onDeleteProviderCredential}
          />

          <section>
            <h3 className="section-label mb-2.5">Session</h3>
            {!hasSession ? (
              <p className="text-slate-500">No active session.</p>
            ) : configOptions.length === 0 ? (
              <p className="text-slate-500">This session exposes no configuration options.</p>
            ) : (
              <div className="flex flex-wrap gap-3">
                {configOptions.map((option) =>
                  option.id === "model" ? (
                    <ModelSelect
                      key={option.id}
                      option={option}
                      onValueChange={(value) => onConfigChange(option.id, value)}
                      triggerVariant="surface"
                    />
                  ) : (
                    <label key={option.id} className="flex items-center gap-2 text-slate-300">
                      <span>{option.name}</span>
                      <Select.Root
                        size="1"
                        value={option.currentValue ?? ""}
                        onValueChange={(value) => onConfigChange(option.id, value)}
                      >
                        <Select.Trigger variant="surface" aria-label={option.name} placeholder="Not set" />
                        <Select.Content position="popper">
                          <ConfigOptionItems option={option} />
                        </Select.Content>
                      </Select.Root>
                    </label>
                  ),
                )}
              </div>
            )}
          </section>

          <section>
            <h3 className="section-label mb-2.5">Workspaces</h3>
            {workspaces.length === 0 ? (
              <p className="text-slate-500">No workspaces registered.</p>
            ) : (
              <ul className="space-y-1 rounded-lg border border-slate-800/80 bg-slate-950/35 p-2">
                {workspaces.map((ws) => (
                  <li key={ws.id} className="flex items-baseline gap-2">
                    <span className="font-medium text-slate-200">{ws.name}</span>
                    {ws.id === activeWorkspace?.id && (
                      <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-300">active</span>
                    )}
                    <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-slate-500" title={ws.path}>
                      {ws.path}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </section>

          <section>
            <h3 className="section-label mb-2.5">MCP servers</h3>
            {mcpError ? (
              <p className="text-rose-300">{mcpError}</p>
            ) : mcpServers.length === 0 ? (
              <p className="text-slate-500">No MCP servers configured in ~/.yaah/config.yaml.</p>
            ) : (
              <ul className="space-y-2">
                {mcpServers.map((server) => (
                  <li key={server.name} className="rounded-lg border border-slate-800/80 bg-slate-950/50 p-3">
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-slate-200">{server.name}</span>
                      <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
                        {server.transport || "unknown"}
                      </span>
                    </div>
                    <div className="mt-1 truncate font-mono text-[11px] text-slate-500">
                      {server.command ? [server.command, ...(server.args ?? [])].join(" ") : (server.url ?? "")}
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </section>

          <section>
            <h3 className="section-label mb-2.5">Keyboard shortcuts</h3>
            <ul className="space-y-1">
              {SHORTCUTS.map((shortcut) => (
                <li key={shortcut.keys} className="flex items-center justify-between gap-4">
                  <span className="text-slate-400">{shortcut.action}</span>
                  <kbd className="rounded border border-slate-700 bg-slate-950 px-1.5 py-0.5 font-mono text-[10px] text-slate-300">
                    {shortcut.keys}
                  </kbd>
                </li>
              ))}
            </ul>
          </section>
        </div>
      </Dialog.Content>
    </Dialog.Root>
  );
}
