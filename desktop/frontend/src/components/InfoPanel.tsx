import { Badge, Select } from "@radix-ui/themes";
import type { ReactNode } from "react";
import type { ACPConfigOption, UsageCounts } from "../types/acp";
import type { MCPServerInfo } from "../types/settings";
import type { WorkspaceInfo } from "../types/workspace";
import { ConfigOptionItems } from "./ConfigOptionItems";
import { Icon, type IconName } from "./Icon";
import { ModelSelect } from "./ModelSelect";

interface InfoPanelProps {
  workspace: WorkspaceInfo | null;
  sessionName: string;
  busy: boolean;
  configOptions: ACPConfigOption[];
  onConfigChange: (configId: string, value: string) => void;
  usage: { used?: number; size?: number; agent?: UsageCounts; sub?: UsageCounts } | null;
  mcpServers: MCPServerInfo[];
  mcpError: string;
  /** Resolved default sub-agent routing (agents.subagent, inheriting agents.default). */
  subagent: { provider?: string; model?: string } | null;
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

// The model catalog advertises each choice as "<model> (<provider>)"; the
// value cell shows only the model so the row stays compact — the provider
// stays visible in the picker's group headings and item labels.
const modelDisplayName = (choice?: { name?: string }) => (choice?.name ?? "").replace(/\s*\([^()]*\)\s*$/, "").trim();

// A config option rendered in the same label/value grid as InfoRow, but with
// the value live and selectable: the model axis uses the provider-grouped
// ModelSelect, every other axis is a flat Radix Select.
function ConfigOptionRow({
  option,
  onConfigChange,
}: {
  option: ACPConfigOption;
  onConfigChange: (configId: string, value: string) => void;
}) {
  const current = (option.options ?? []).find((choice) => choice.value === option.currentValue);

  return (
    <div className="grid grid-cols-[72px_minmax(0,1fr)] items-center gap-3 text-[11px] leading-5">
      <span className="text-fg-faint">{option.name}</span>
      <div className="min-w-0">
        {option.id === "model" ? (
          <ModelSelect
            option={option}
            onValueChange={(value) => onConfigChange(option.id, value)}
            triggerClassName="mx-0 h-6 gap-1 px-1.5 text-[11px] text-surround-fg"
          >
            {modelDisplayName(current) || option.currentValue || "—"}
          </ModelSelect>
        ) : (
          <Select.Root
            size="1"
            value={option.currentValue ?? ""}
            onValueChange={(value) => onConfigChange(option.id, value)}
          >
            <Select.Trigger
              variant="ghost"
              color="gray"
              className="mx-0 h-6 gap-1 px-1.5 text-[11px] text-surround-fg"
              aria-label={option.name}
              placeholder="Not set"
            >
              <span>{current?.name ?? option.currentValue ?? "—"}</span>
            </Select.Trigger>
            <Select.Content position="popper">
              <ConfigOptionItems option={option} />
            </Select.Content>
          </Select.Root>
        )}
      </div>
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
  onConfigChange,
  usage,
  subagent,
  mcpServers,
  mcpError,
}: InfoPanelProps) {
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
        {configOptions.map((option) => (
          <ConfigOptionRow key={option.id} option={option} onConfigChange={onConfigChange} />
        ))}
      </InfoSection>

      {usage?.agent && (usage.agent.promptTokens || usage.agent.completionTokens) ? (
        <InfoSection title="Usage" icon="calculator">
          <UsageRows counts={usage.agent} />
        </InfoSection>
      ) : null}

      <InfoSection title="Context" icon="trace">
        <InfoRow label="Used">{usage?.used?.toLocaleString() ?? "No usage reported"}</InfoRow>
        {usage?.size !== undefined && <InfoRow label="Window">{usage.size.toLocaleString()}</InfoRow>}
      </InfoSection>

      <InfoSection title="Subagents" icon="users">
        <InfoRow label="Provider">{subagent?.provider || "—"}</InfoRow>
        <InfoRow label="Model">{subagent?.model || "—"}</InfoRow>
      </InfoSection>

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
