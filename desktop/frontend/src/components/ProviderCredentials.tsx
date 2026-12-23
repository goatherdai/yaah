import { Button } from "@radix-ui/themes";
import type { ProviderCredentialInfo } from "../types/settings";

const SOURCE_LABELS: Record<ProviderCredentialInfo["source"], string> = {
  keyring: "System vault",
  environment: "Inherited environment",
  config: "config.yaml",
  oauth: "OAuth",
  missing: "Not configured",
};

export function restartMessage(action: string, count: number) {
  return `${action}. ${count === 0 ? "No running workspaces needed a restart." : `Restarted ${count} running workspace${count === 1 ? "" : "s"}.`}`;
}

export interface ProviderCredentialBlockProps {
  provider: ProviderCredentialInfo | undefined;
  providerName: string;
  draft: string;
  pendingAction: "save" | "delete" | null;
  busy: boolean;
  onDraftChange: (value: string) => void;
  onSave: () => void;
  onDelete: () => void;
}

/** Credential source and actions for one provider, rendered inside its card. */
export function ProviderCredentialBlock({
  provider,
  providerName,
  draft,
  pendingAction,
  busy,
  onDraftChange,
  onSave,
  onDelete,
}: ProviderCredentialBlockProps) {
  const pending = pendingAction !== null;
  const name = provider?.name ?? providerName;

  return (
    <div className="mt-3 border-t border-slate-800/80 pt-3">
      <div className="mb-2 flex flex-wrap items-center gap-2">
        <span className="text-[10px] font-medium text-fg-muted">Credential</span>
        {provider ? (
          <>
            <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
              {SOURCE_LABELS[provider.source]}
            </span>
            {provider.environmentVariable && (
              <code className="text-[10px] text-fg-faint">{`\${${provider.environmentVariable}}`}</code>
            )}
          </>
        ) : null}
      </div>
      {!provider ? (
        <p className="text-[11px] text-fg-faint">No credential information for this provider yet.</p>
      ) : provider.editable ? (
        <div className="flex flex-wrap items-center gap-2">
          <input
            type="password"
            value={draft}
            onChange={(event) => onDraftChange(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter") {
                event.preventDefault();
                onSave();
              }
            }}
            disabled={busy || pending}
            autoComplete="off"
            spellCheck={false}
            placeholder={provider.configured ? "Replace API key" : "Enter API key"}
            aria-label={`${name} API key`}
            className="min-w-0 flex-1 rounded-md border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-slate-200 outline-none placeholder:text-fg-faint focus:border-sky-500 disabled:opacity-50"
          />
          <Button
            size="1"
            type="button"
            disabled={busy || pending || !draft}
            aria-label={`Save ${name} credential`}
            onClick={onSave}
          >
            {pendingAction === "save" ? "Saving…" : "Save"}
          </Button>
          {provider.source === "keyring" && (
            <Button
              size="1"
              type="button"
              variant="soft"
              color="gray"
              disabled={busy || pending}
              aria-label={`Delete ${name} credential`}
              onClick={onDelete}
            >
              {pendingAction === "delete" ? "Deleting…" : "Delete"}
            </Button>
          )}
        </div>
      ) : (
        <p className="text-[11px] text-fg-faint">
          {provider.source === "oauth"
            ? "Authenticate with yaah login."
            : provider.source === "config"
              ? "This provider uses a literal key in config.yaml."
              : "This provider has no environment-backed API key."}
        </p>
      )}
    </div>
  );
}
