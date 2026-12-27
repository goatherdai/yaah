import { useEffect, useMemo, useState } from "react";
import { AlertDialog, Button, Dialog } from "@radix-ui/themes";
import { useConfigEditor } from "../hooks/use-config-editor";
import { useProviderModels } from "../hooks/use-provider-models";
import type { SettingsPage } from "../lib/config-editor";
import type { ConfigEditorInput, ConfigEditorSaveResult, ProviderCredentialInfo } from "../types/settings";
import type { WorkspaceInfo } from "../types/workspace";
import { ConfigEditor } from "./ConfigEditor";
import { SettingsPermissionsPage } from "./SettingsPermissionsPage";
import { SettingsProvidersPage } from "./SettingsProvidersPage";
import { Card } from "./ui/Card";
import { hoverSurfaceClass, Surface } from "./ui/Surface";

const SHORTCUTS = [
  { keys: ":", action: "Show command typeahead" },
  { keys: "⌘, / Ctrl+,", action: "Open settings" },
  { keys: "Enter", action: "Send prompt" },
  { keys: "Shift+Enter", action: "New line" },
  { keys: "Esc", action: "Close dialogs" },
];

const NAV_ITEMS: Array<{ page: SettingsPage; label: string }> = [
  { page: "general", label: "General" },
  { page: "agents", label: "Agents" },
  { page: "providers", label: "Providers" },
  { page: "mcp-servers", label: "MCP Servers" },
  { page: "permissions", label: "Permissions" },
  { page: "workspaces", label: "Workspaces" },
  { page: "shortcuts", label: "Shortcuts" },
];

export interface SettingsPanelProps {
  open: boolean;
  workspaces: WorkspaceInfo[];
  activeWorkspace: WorkspaceInfo | null;
  providerCredentials: ProviderCredentialInfo[];
  providerCredentialError: string;
  credentialsBusy: boolean;
  onSaveProviderCredential: (provider: string, secret: string) => Promise<number>;
  onDeleteProviderCredential: (provider: string) => Promise<number>;
  onSaveConfigEditor: (input: ConfigEditorInput) => Promise<ConfigEditorSaveResult>;
  onClose: () => void;
}

export function SettingsPanel({
  open,
  workspaces,
  activeWorkspace,
  providerCredentials,
  providerCredentialError,
  credentialsBusy,
  onSaveProviderCredential,
  onDeleteProviderCredential,
  onSaveConfigEditor,
  onClose,
}: SettingsPanelProps) {
  const [page, setPage] = useState<SettingsPage>("general");
  // Discarding is confirmed in-app: a Wails webview does not implement
  // window.confirm, so a native prompt made Close and Reload from disk no-ops
  // once a field was edited. The pending action chooses what "Discard
  // changes" performs.
  const [pendingDiscard, setPendingDiscard] = useState<"close" | "reload" | null>(null);
  const editor = useConfigEditor(open, onSaveConfigEditor);
  // Only the provider values the Agents page's model selects are gated on are
  // worth a discovery round: a config with a dozen providers would otherwise
  // pay a /models request for each on every dialog open.
  const providerNames = useMemo(() => {
    if (!editor.form) return [];
    return [editor.form.defaults.provider, editor.form.subagent.provider];
  }, [editor.form]);
  const providerModels = useProviderModels(open, providerNames);

  useEffect(() => {
    if (!open) {
      setPage("general");
      setPendingDiscard(null);
    }
  }, [open]);

  const disabled = editor.saving || editor.loading;

  const renderPage = () => {
    if (page === "workspaces") {
      return (
        <section aria-labelledby="settings-workspaces-heading">
          <h3 id="settings-workspaces-heading" className="section-label mb-2.5">
            Workspaces
          </h3>
          {workspaces.length === 0 ? (
            <p className="text-fg-faint">No workspaces registered.</p>
          ) : (
            <Card as="ul" className="space-y-1 p-2">
              {workspaces.map((ws) => (
                <li key={ws.id} className="flex items-baseline gap-2">
                  <span className="font-medium text-surround-fg">{ws.name}</span>
                  {ws.id === activeWorkspace?.id && (
                    <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-status-info">active</span>
                  )}
                  <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-fg-faint" title={ws.path}>
                    {ws.path}
                  </span>
                </li>
              ))}
            </Card>
          )}
        </section>
      );
    }

    if (page === "shortcuts") {
      return (
        <section aria-labelledby="settings-shortcuts-heading">
          <h3 id="settings-shortcuts-heading" className="section-label mb-2.5">
            Keyboard shortcuts
          </h3>
          <ul className="space-y-1">
            {SHORTCUTS.map((shortcut) => (
              <li key={shortcut.keys} className="flex items-center justify-between gap-4">
                <span className="text-fg-muted">{shortcut.action}</span>
                <kbd className="rounded border border-slate-700 bg-slate-950 px-1.5 py-0.5 font-mono text-[10px] text-slate-300">
                  {shortcut.keys}
                </kbd>
              </li>
            ))}
          </ul>
        </section>
      );
    }

    if (!editor.form) {
      return (
        <p className="text-fg-faint">{editor.loading ? "Loading configuration…" : "Configuration is unavailable."}</p>
      );
    }

    if (page === "general" || page === "agents" || page === "mcp-servers") {
      return (
        <ConfigEditor
          page={page}
          form={editor.form}
          disabled={disabled}
          providerModels={providerModels}
          changeForm={editor.changeForm}
        />
      );
    }

    if (page === "providers") {
      return (
        <SettingsProvidersPage
          active={open}
          disabled={disabled}
          form={editor.form}
          changeForm={editor.changeForm}
          providerCredentials={providerCredentials}
          providerCredentialError={providerCredentialError}
          credentialsBusy={credentialsBusy}
          onSaveProviderCredential={onSaveProviderCredential}
          onDeleteProviderCredential={onDeleteProviderCredential}
        />
      );
    }

    return <SettingsPermissionsPage disabled={disabled} form={editor.form} changeForm={editor.changeForm} />;
  };

  const configPath = editor.snapshot?.path ?? (editor.loading ? "Loading configuration…" : "Unavailable");
  const requestClose = () => {
    if (!editor.dirty) {
      onClose();
      return;
    }
    setPendingDiscard("close");
  };
  const requestReload = () => {
    if (!editor.dirty) {
      editor.reloadFromDisk();
      return;
    }
    setPendingDiscard("reload");
  };
  const discardPending = () => {
    const action = pendingDiscard;
    setPendingDiscard(null);
    if (action === "reload") {
      // Settings stays open while the saved configuration reloads.
      editor.reloadFromDisk();
    } else if (action === "close") {
      onClose();
    }
  };

  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        if (!next) requestClose();
      }}
    >
      <Dialog.Content maxWidth="1080px" aria-describedby={undefined} className="w-[min(1080px,94vw)] p-0">
        <form
          className="flex max-h-[84vh] flex-col"
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            void editor.save();
          }}
        >
          <Surface as="header" tone="panel" shade={65} className="shrink-0 border-b border-slate-800/80 px-5 py-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0">
                <Dialog.Title className="text-sm font-semibold text-surround-fg">Settings</Dialog.Title>
                <p className="mt-1 flex min-w-0 items-center gap-1.5 text-[11px] text-fg-faint">
                  <span className="shrink-0">Config:</span>
                  <code
                    data-testid="config-path"
                    className="truncate font-mono text-[11px] text-fg-muted"
                    title={editor.snapshot?.path}
                  >
                    {configPath}
                  </code>
                </p>
              </div>
              <div className="flex flex-wrap items-center justify-end gap-2">
                {editor.dirty && !editor.saving && (
                  <span className="text-[10px] text-status-warning">Unsaved changes</span>
                )}
                <Button size="1" type="button" variant="soft" color="gray" disabled={disabled} onClick={requestReload}>
                  Reload from disk
                </Button>
                <Button size="1" type="submit" disabled={!editor.canSave} aria-label="Save configuration">
                  {editor.saving ? "Saving…" : "Save configuration"}
                </Button>
                <Button
                  size="1"
                  type="button"
                  variant="soft"
                  color="gray"
                  aria-label="Close settings"
                  onClick={requestClose}
                >
                  Close
                </Button>
              </div>
            </div>
          </Surface>

          {(editor.error || editor.notice) && (
            <Surface
              tone="panel"
              shade={40}
              className="shrink-0 space-y-1 border-b border-slate-800/80 px-5 py-2 text-[11px]"
            >
              {editor.error && (
                <div
                  role="alert"
                  className="flex flex-wrap items-center justify-between gap-2 break-words text-status-danger"
                >
                  <span>{editor.error}</span>
                  {!editor.snapshot && !editor.loading && (
                    <Button size="1" type="button" variant="soft" color="gray" onClick={() => void editor.reload()}>
                      Retry
                    </Button>
                  )}
                </div>
              )}
              {editor.notice && (
                <p role="status" data-testid="config-save-status" className="break-words text-status-success">
                  {editor.notice}
                </p>
              )}
            </Surface>
          )}

          <div className="flex min-h-0 flex-1">
            <nav aria-label="Settings sections" className="w-44 shrink-0 border-r border-slate-800/80 p-3">
              <div className="space-y-1">
                {NAV_ITEMS.map((item) => (
                  <button
                    key={item.page}
                    type="button"
                    aria-current={page === item.page ? "page" : undefined}
                    onClick={() => setPage(item.page)}
                    className={`w-full rounded-md px-2.5 py-1.5 text-left text-xs transition-colors ${
                      page === item.page
                        ? "bg-sky-500/15 text-status-info"
                        : `text-fg-muted ${hoverSurfaceClass("conversation-inset")} hover:text-surround-fg`
                    }`}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
              <div className="mt-3 border-t border-slate-800/80 pt-3">
                <button
                  type="button"
                  disabled
                  aria-label="Advanced (coming later)"
                  title="Advanced settings are coming later."
                  className="flex w-full cursor-default flex-col items-start gap-0.5 rounded-md px-2.5 py-1.5 text-left text-xs text-fg-faint opacity-70"
                >
                  <span>Advanced</span>
                  <span className="text-[10px]">Coming later</span>
                </button>
              </div>
            </nav>
            <div className="min-h-0 flex-1 overflow-y-auto p-5 text-xs">{renderPage()}</div>
          </div>
        </form>
      </Dialog.Content>
      <AlertDialog.Root
        open={pendingDiscard !== null}
        onOpenChange={(next) => {
          if (!next) setPendingDiscard(null);
        }}
      >
        <AlertDialog.Content maxWidth="420px">
          <AlertDialog.Title>Discard unsaved changes?</AlertDialog.Title>
          <AlertDialog.Description size="2">
            {pendingDiscard === "reload"
              ? "Reloading from disk discards your unsaved edits and restores the saved configuration."
              : "Your configuration edits have not been saved. Closing Settings now discards them."}
          </AlertDialog.Description>
          <div className="mt-4 flex justify-end gap-2">
            <AlertDialog.Cancel>
              <Button size="2" variant="soft" color="gray">
                Keep editing
              </Button>
            </AlertDialog.Cancel>
            <AlertDialog.Action>
              <Button size="2" color="red" onClick={discardPending}>
                Discard changes
              </Button>
            </AlertDialog.Action>
          </div>
        </AlertDialog.Content>
      </AlertDialog.Root>
    </Dialog.Root>
  );
}
