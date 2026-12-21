import { LoaderCircle } from "lucide-react";
import { agentActivity } from "../lib/agent-activity";
import { useConversation } from "../state/workbench";
import { Icon } from "./Icon";

/** The TUI's reserved activity row, without its reasoning-text preview. */
export function AgentActivityLine() {
  const { conversation } = useConversation();
  const activity = agentActivity(conversation);

  return (
    <div
      className="flex h-7 shrink-0 items-center gap-2 overflow-hidden border-t border-slate-800/60 bg-surface/50 px-5 text-xs text-fg-muted"
      data-testid="agent-activity"
    >
      {activity && (
        <>
          <span className="relative flex h-4 w-4 shrink-0 items-center justify-center text-status-info">
            <LoaderCircle
              aria-hidden="true"
              className="absolute h-4 w-4 animate-spin motion-reduce:animate-none"
              strokeWidth={1.5}
            />
            <Icon name={activity.icon} size={9} className="relative" />
          </span>
          <span role="status" className="truncate" data-testid="agent-activity-label">
            {activity.label}
          </span>
        </>
      )}
    </div>
  );
}
