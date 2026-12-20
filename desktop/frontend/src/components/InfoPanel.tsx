import { Badge } from "@radix-ui/themes";
import type { ReactNode } from "react";
import type { ACPConfigOption, UsageCounts } from "../types/acp";
import type { MCPServerInfo } from "../types/settings";
import type { WorkspaceInfo } from "../types/workspace";
import { Icon, type IconName } from "./Icon";

interface InfoPanelProps {
  workspace: WorkspaceInfo | null;
  sessionName: string;
  busy: boolean;
  configOptions: ACPConfigOption[];
  usage: { used?: number; size?: number; agent?: UsageCounts; sub?: UsageCounts } | null;
  mcpServers: MCPServerInfo[];
  mcpError: string;
}

function InfoSection({ title, icon, children }: { title: string; icon: IconName; children: ReactNode }) {
  return (
    <section className="rounded-xl border border-slate-800/80 bg-panel/50 p-3.5">
      <h3 className="mb-3 flex items-center gap-2 text-[10px] font-semibold uppercase tracking-[0.14em] text-fg-muted">
        <Icon name={icon} size={14} className="text-status-info" />
        {title}
      </h3>
      <div className="space-y-2.5">{children}</div>
    </section>
  );
}

function InfoRow({ label, children, mono = false }: { label: string; children: ReactNode; mono?: boolean }) {
  return (
    <div className="grid grid-cols-[72px_minmax(0,1fr)] items-baseline gap-3 text-[11px] leading-5">
      <span className="text-fg-faint">{label}</span>
      <span className={`min-w-0 break-words text-surround-fg ${mono ? "font-mono text-[10px]" : ""}`}>{children}</span>
    </div>
  );
}

// The Total the TUI reports: the provider total when present, prompt +
// completion otherwise, so a provider that omits total_tokens does not show
// "Total: 0" beside non-zero prompt/completion rows.
function usageTotal(counts: UsageCounts): number | undefined {
  if (counts.totalTokens) return counts.totalTokens;
  if (counts.promptTokens || counts.completionTokens) {
    return (counts.promptTokens ?? 0) + (counts.completionTokens ?? 0);
  }
  return undefined;
}

function UsageRows({ counts }: { counts: UsageCounts }) {
  return (
    <>
      <InfoRow label="Prompt">{counts.promptTokens?.toLocaleString() ?? "0"}</InfoRow>
      <InfoRow label="Completion">{counts.completionTokens?.toLocaleString() ?? "0"}</InfoRow>
      <InfoRow label="Total">{usageTotal(counts)?.toLocaleString() ?? "0"}</InfoRow>
      {counts.cachedPromptTokens !== undefined && counts.cachedPromptTokens > 0 && (
        <InfoRow label="Cached">{counts.cachedPromptTokens.toLocaleString()}</InfoRow>
      )}
    </>
  );
}

export function InfoPanel({
  workspace,
  sessionName,
  busy,
  configOptions,
  usage,
  mcpServers,
  mcpError,
}: InfoPanelProps) {
  const optionValue = (id: string) => {
    const option = configOptions.find((candidate) => candidate.id === id);
    const choice = option?.options?.find((candidate) => candidate.value === option.currentValue);
    return choice?.name ?? option?.currentValue ?? "Not set";
  };

  if (!workspace) {
    return <p className="p-4 text-xs leading-5 text-fg-faint">Open a workspace to inspect its session information.</p>;
  }

  return (
    <div className="min-h-0 flex-1 space-y-3 overflow-y-auto p-3" data-testid="info-panel">
      <InfoSection title="Workspace" icon="folder">
        <InfoRow label="Name">{workspace.name}</InfoRow>
        <InfoRow label="Directory" mono>
          {workspace.path}
        </InfoRow>
      </InfoSection>

      <InfoSection title="Agent" icon="sparkles">
        <InfoRow label="Session">{sessionName}</InfoRow>
        <InfoRow label="Status">
          <Badge color={busy ? "sky" : "gray"} variant="soft" size="1">
            {busy ? "Active" : "Idle"}
          </Badge>
        </InfoRow>
        <InfoRow label="Mode">{optionValue("mode")}</InfoRow>
        <InfoRow label="Model">{optionValue("model")}</InfoRow>
      </InfoSection>

      <InfoSection title="Context" icon="trace">
        <InfoRow label="Used">{usage?.used?.toLocaleString() ?? "No usage reported"}</InfoRow>
        {usage?.size !== undefined && <InfoRow label="Window">{usage.size.toLocaleString()}</InfoRow>}
      </InfoSection>

      {usage?.agent && (usage.agent.promptTokens || usage.agent.completionTokens) ? (
        <InfoSection title="Usage" icon="calculator">
          <UsageRows counts={usage.agent} />
        </InfoSection>
      ) : null}

      {usage?.sub && (usage.sub.promptTokens || usage.sub.completionTokens) ? (
        <InfoSection title="Subagents Usage" icon="users">
          <UsageRows counts={usage.sub} />
        </InfoSection>
      ) : null}

      <InfoSection title="MCP" icon="command">
        {mcpError ? (
          <p className="text-[11px] leading-5 text-status-danger">{mcpError}</p>
        ) : mcpServers.length === 0 ? (
          <p className="text-[11px] leading-5 text-fg-faint">No MCP servers configured.</p>
        ) : (
          <ul className="space-y-2">
            {mcpServers.map((server) => (
              <li key={server.name} className="flex items-center gap-2 text-[11px]">
                <span className="h-1.5 w-1.5 rounded-full bg-emerald-400" />
                <span className="font-medium text-surround-fg">{server.name}</span>
                <span className="text-[10px] text-fg-faint">{server.transport || "unknown"}</span>
              </li>
            ))}
          </ul>
        )}
      </InfoSection>
    </div>
  );
}
