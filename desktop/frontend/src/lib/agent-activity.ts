import type { IconName } from "../components/Icon";
import type { ConversationState, ToolItem } from "./conversation/reducer";
import { itemActive } from "./transcript-activity";
import { assistantActivity, cardDescriptor, toolLabel } from "./transcript-summary";
import { toolIconFor } from "./tool-icons";

export interface AgentActivity {
  label: string;
  icon: IconName;
}

function currentTurnStart(state: ConversationState): number {
  for (let index = state.items.length - 1; index >= 0; index -= 1) {
    const item = state.items[index];
    // A delivered steer/follow-up arrives mid-turn (after tool cards); it is
    // not a new prompt, so it must not reset the activity window.
    if (item.kind === "user" && !item.channel) return index + 1;
  }
  return 0;
}

/**
 * Projects the conversation's current phase onto the TUI's activity-line
 * vocabulary. Cards and this line read the same descriptors and active
 * predicate; overlays take priority, then active rows newest-first, then the
 * assistant tail. Streamed prose, thinking, and tool output never appear here.
 */
export function agentActivity(state: ConversationState): AgentActivity | null {
  if (state.permission) return { label: "Awaiting approval…", icon: "shield" };
  if (state.elicitation) return { label: "Awaiting input…", icon: "help-circle" };

  const streaming = state.turn === "running";
  const turnStart = currentTurnStart(state);
  const lastIndex = state.items.length - 1;
  let newestTool: ToolItem | undefined;
  let activeTools = 0;

  for (let index = lastIndex; index >= turnStart; index -= 1) {
    const item = state.items[index];
    const active = itemActive(item, streaming, index === lastIndex);
    if (item.kind === "compaction" && active) {
      // A colon command can compact while the turn itself is idle.
      return { label: "Compacting context…", icon: "shrink" };
    }
    if (item.kind === "tool" && active) {
      activeTools += 1;
      if (!newestTool) newestTool = item;
    }
  }

  if (newestTool) {
    const activity = cardDescriptor(newestTool)?.activity ?? `Running ${toolLabel(newestTool)}`;
    const count = activeTools > 1 ? ` ×${activeTools}` : "";
    return { label: `${activity}${count}…`, icon: toolIconFor(newestTool) };
  }

  const tail = state.items[lastIndex];
  if (tail?.kind === "assistant" && lastIndex >= turnStart) {
    const activity = assistantActivity(tail, streaming, true);
    if (activity === "Responding") return { label: "Responding…", icon: "sparkles" };
    if (activity === "Reasoning") return { label: "Reasoning…", icon: "brain" };
  }

  if (!streaming) return null;
  return { label: "Thinking…", icon: "hourglass" };
}
