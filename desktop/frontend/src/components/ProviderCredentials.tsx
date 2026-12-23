import { useEffect, useState } from "react";
import { Button } from "@radix-ui/themes";
import type { ProviderCredentialInfo } from "../types/settings";

interface ProviderCredentialsProps {
  active: boolean;
  providers: ProviderCredentialInfo[];
  error: string;
  busy: boolean;
  onSave: (provider: string, secret: string) => Promise<number>;
  onDelete: (provider: string) => Promise<number>;
}

const SOURCE_LABELS: Record<ProviderCredentialInfo["source"], string> = {
  keyring: "System vault",
  environment: "Inherited environment",
  config: "config.yaml",
  oauth: "OAuth",
  missing: "Not configured",
};

function restartMessage(action: string, count: number) {
  return `${action}. ${count === 0 ? "No running workspaces needed a restart." : `Restarted ${count} running workspace${count === 1 ? "" : "s"}.`}`;
}

export function ProviderCredentials({ active, providers, error, busy, onSave, onDelete }: ProviderCredentialsProps) {
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [pending, setPending] = useState<{ provider: string; action: "save" | "delete" } | null>(null);
  const [notice, setNotice] = useState("");
  const [actionError, setActionError] = useState("");

  useEffect(() => {
    if (active) return;
    setDrafts({});
    setNotice("");
    setActionError("");
  }, [active]);

  const run = async (
    provider: string,
    pendingAction: "save" | "delete",
    action: () => Promise<number>,
    message: string,
  ) => {
    setPending({ provider, action: pendingAction });
    setNotice("");
    setActionError("");
    try {
      const restarted = await action();
      setDrafts((current) => ({ ...current, [provider]: "" }));
      setNotice(restartMessage(message, restarted));
    } catch (cause) {
      setActionError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      setPending(null);
    }
  };

  const save = (provider: string) => {
    const secret = drafts[provider] ?? "";
    if (!secret || busy || pending) return;
    void run(provider, "save", () => onSave(provider, secret), "API key saved to the system vault");
  };

  return (
    <section>
      <h3 className="section-label mb-2.5">Provider credentials</h3>
      <p className="mb-3 leading-relaxed text-fg-faint">
        Environment-backed API keys are stored in your system credential vault and supplied only to yaah engine
        processes.
      </p>
      {error ? (
        <p className="text-status-danger">{error}</p>
      ) : providers.length === 0 ? (
        <p className="text-fg-faint">No providers configured in ~/.yaah/config.yaml.</p>
      ) : (
        <ul className="space-y-2">
          {providers.map((provider) => (
            <li key={provider.name} className="rounded-lg border border-slate-800/80 bg-surround-panel/60 p-3">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium text-surround-fg">{provider.name}</span>
                <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
                  {SOURCE_LABELS[provider.source]}
                </span>
                {provider.environmentVariable && (
                  <code className="text-[10px] text-fg-faint">{`\${${provider.environmentVariable}}`}</code>
                )}
              </div>
              {provider.editable ? (
                <div className="mt-2.5 flex flex-wrap items-center gap-2">
                  <input
                    type="password"
                    value={drafts[provider.name] ?? ""}
                    onChange={(event) => setDrafts((current) => ({ ...current, [provider.name]: event.target.value }))}
                    onKeyDown={(event) => {
                      if (event.key === "Enter") {
                        event.preventDefault();
                        save(provider.name);
                      }
                    }}
                    disabled={busy || pending !== null}
                    autoComplete="off"
                    spellCheck={false}
                    placeholder={provider.configured ? "Replace API key" : "Enter API key"}
                    aria-label={`${provider.name} API key`}
                    className="min-w-0 flex-1 rounded-md border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-slate-200 outline-none placeholder:text-fg-faint focus:border-sky-500 disabled:opacity-50"
                  />
                  <Button
                    size="1"
                    type="button"
                    disabled={busy || pending !== null || !(drafts[provider.name] ?? "")}
                    aria-label={`Save ${provider.name} credential`}
                    onClick={() => save(provider.name)}
                  >
                    {pending?.provider === provider.name && pending.action === "save" ? "Saving…" : "Save"}
                  </Button>
                  {provider.source === "keyring" && (
                    <Button
                      size="1"
                      type="button"
                      variant="soft"
                      color="gray"
                      disabled={busy || pending !== null}
                      aria-label={`Delete ${provider.name} credential`}
                      onClick={() =>
                        void run(
                          provider.name,
                          "delete",
                          () => onDelete(provider.name),
                          "API key deleted from the system vault",
                        )
                      }
                    >
                      {pending?.provider === provider.name && pending.action === "delete" ? "Deleting…" : "Delete"}
                    </Button>
                  )}
                </div>
              ) : (
                <p className="mt-1.5 text-[11px] text-fg-faint">
                  {provider.source === "oauth"
                    ? "Authenticate with yaah login."
                    : provider.source === "config"
                      ? "This provider uses a literal key in config.yaml."
                      : "This provider has no environment-backed API key."}
                </p>
              )}
            </li>
          ))}
        </ul>
      )}
      {busy && (
        <p className="mt-2 text-status-warning">Wait for the current turn to finish before changing credentials.</p>
      )}
      {actionError && <p className="mt-2 text-status-danger">{actionError}</p>}
      {notice && (
        <p className="mt-2 text-status-success" role="status">
          {notice}
        </p>
      )}
    </section>
  );
}
