import type { IconName } from "../components/Icon";
import type { ConversationState, ToolItem } from "./conversation/reducer";
import { compactionActive, toolActive } from "./transcript-activity";
import { toolIconFor, toolNameOf } from "./tool-icons";

export interface AgentActivity {
  label: string;
  icon: IconName;
}

function subAgentRole(item: ToolItem): string {
  const match = /^Sub-agent\s+(.+?)(?::|\s*$)/.exec(item.title);
  return match?.[1]?.trim() || "agent";
}

/** The ACP name field survives completion updates that omit the title. */
function activityToolName(item: ToolItem): string {
  return item.name || toolNameOf(item.title);
}

function currentTurnStart(state: ConversationState): number {
  for (let index = state.items.length - 1; index >= 0; index -= 1) {
    if (state.items[index].kind === "user") return index + 1;
  }
  return 0;
}

function runningTools(state: ConversationState, start: number): ToolItem[] {
  const tools: ToolItem[] = [];
  for (let index = start; index < state.items.length; index += 1) {
    const item = state.items[index];
    if (item.kind === "tool" && toolActive(item.status)) tools.push(item);
  }
  return tools;
}

function toolActivity(tools: ToolItem[]): AgentActivity {
  const subAgents = tools.filter((item) => activityToolName(item) === "sub-agent");
  if (subAgents.length > 0) {
    const role = subAgentRole(subAgents[subAgents.length - 1]);
    const suffix = subAgents.length > 1 ? ` ×${subAgents.length}` : "";
    return { label: `Sub-agent ${role}${suffix}`, icon: "users" };
  }

  const names = tools.slice(0, 2).map((item) => activityToolName(item) || "tool");
  const rest = tools.length - names.length;
  const detail = `${names.join(", ")}${rest > 0 ? ` (+${rest} more)` : ""}`;
  return { label: `Running ${detail}…`, icon: toolIconFor(tools[0]) };
}

/**
 * Projects the conversation's current phase onto the TUI's activity-line
 * vocabulary. This is deliberately a projection of existing ACP state, not a
 * second event channel: overlays take priority over the base response state,
 * and only the active tool names are shown — never streamed thought or prose.
 */
export function agentActivity(state: ConversationState): AgentActivity | null {
  if (state.permission) return { label: "Awaiting approval…", icon: "shield" };
  if (state.elicitation) return { label: "Awaiting input…", icon: "help-circle" };

  const turnStart = currentTurnStart(state);
  for (let index = state.items.length - 1; index >= turnStart; index -= 1) {
    const item = state.items[index];
    if (item.kind !== "compaction") continue;
    if (compactionActive(item.status)) return { label: "Compacting…", icon: "shrink" };
    break;
  }

  // Colon commands can run compaction without marking the turn running. Other
  // stale in-flight rows must not keep the line alive after the turn settles.
  if (state.turn !== "running") return null;

  const tools = runningTools(state, turnStart);
  if (tools.length > 0) return toolActivity(tools);

  // A finished tool overlay reveals the base activity beneath it, as the TUI
  // does. The latest assistant segment remembers whether that was reasoning
  // or responding; streamed contents themselves never appear on this line.
  for (let index = state.items.length - 1; index >= turnStart; index -= 1) {
    const item = state.items[index];
    if (item.kind !== "assistant") continue;
    if (item.text) return { label: "Responding", icon: "sparkles" };
    if (item.thinking) return { label: "Reasoning", icon: "brain" };
    break;
  }
  return { label: "Thinking…", icon: "hourglass" };
}
