import type { ACPConfigOption } from "../types/acp";
import type { MCPServerInfo } from "../types/settings";
import type { WorkspaceInfo } from "../types/workspace";

const SHORTCUTS = [
  { keys: "⌘K / Ctrl+K", action: "Open command palette" },
  { keys: "⌘, / Ctrl+,", action: "Open settings" },
  { keys: "Enter", action: "Send prompt" },
  { keys: "Shift+Enter", action: "New line" },
  { keys: "Esc", action: "Close dialogs" },
];

export interface SettingsPanelProps {
  workspaces: WorkspaceInfo[];
  activeWorkspace: WorkspaceInfo | null;
  hasSession: boolean;
  configOptions: ACPConfigOption[];
  mcpServers: MCPServerInfo[];
  mcpError: string;
  onConfigChange: (configId: string, value: string) => void;
  onClose: () => void;
}

export function SettingsPanel({
  workspaces,
  activeWorkspace,
  hasSession,
  configOptions,
  mcpServers,
  mcpError,
  onConfigChange,
  onClose,
}: SettingsPanelProps) {
  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 p-4 pt-16"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-label="Settings"
        className="flex max-h-[80vh] w-full max-w-2xl flex-col rounded-lg border border-slate-700 bg-slate-900 shadow-xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
          <h2 className="text-sm font-semibold text-slate-100">Settings</h2>
          <button
            className="rounded border border-slate-700 px-2 py-0.5 text-xs text-slate-300 hover:bg-slate-800"
            aria-label="Close settings"
            onClick={onClose}
          >
            Close
          </button>
        </div>

        <div className="space-y-5 overflow-y-auto p-4 text-xs">
          <section>
            <h3 className="mb-2 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
              Session
            </h3>
            {!hasSession ? (
              <p className="text-slate-500">No active session.</p>
            ) : configOptions.length === 0 ? (
              <p className="text-slate-500">This session exposes no configuration options.</p>
            ) : (
              <div className="flex flex-wrap gap-3">
                {configOptions.map((option) => (
                  <label key={option.id} className="flex items-center gap-2 text-slate-300">
                    <span>{option.name}</span>
                    <select
                      className="rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-slate-200"
                      value={option.currentValue ?? ""}
                      onChange={(e) => onConfigChange(option.id, e.target.value)}
                    >
                      {(option.options ?? []).map((choice) => (
                        <option key={choice.value} value={choice.value}>
                          {choice.name}
                        </option>
                      ))}
                    </select>
                  </label>
                ))}
              </div>
            )}
          </section>

          <section>
            <h3 className="mb-2 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
              Workspaces
            </h3>
            {workspaces.length === 0 ? (
              <p className="text-slate-500">No workspaces registered.</p>
            ) : (
              <ul className="space-y-1">
                {workspaces.map((ws) => (
                  <li key={ws.id} className="flex items-baseline gap-2">
                    <span className="font-medium text-slate-200">{ws.name}</span>
                    {ws.id === activeWorkspace?.id && (
                      <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-300">
                        active
                      </span>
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
            <h3 className="mb-2 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
              MCP servers
            </h3>
            {mcpError ? (
              <p className="text-rose-300">{mcpError}</p>
            ) : mcpServers.length === 0 ? (
              <p className="text-slate-500">
                No MCP servers configured in ~/.yaah/config.yaml.
              </p>
            ) : (
              <ul className="space-y-2">
                {mcpServers.map((server) => (
                  <li key={server.name} className="rounded border border-slate-800 bg-slate-950 p-2">
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-slate-200">{server.name}</span>
                      <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
                        {server.transport || "unknown"}
                      </span>
                    </div>
                    <div className="mt-1 truncate font-mono text-[11px] text-slate-500">
                      {server.command
                        ? [server.command, ...(server.args ?? [])].join(" ")
                        : server.url ?? ""}
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </section>

          <section>
            <h3 className="mb-2 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
              Keyboard shortcuts
            </h3>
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
      </div>
    </div>
  );
}
