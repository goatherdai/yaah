import { IconButton, Tooltip } from "@radix-ui/themes";
import { LoaderCircle } from "lucide-react";
import { agentActivity } from "../lib/agent-activity";
import { useConversation } from "../state/workbench";
import { Icon } from "./Icon";
import { Surface } from "./ui/Surface";

interface AgentActivityLineProps {
  following?: boolean;
  onFollow?: () => void;
}

/** The TUI's reserved activity row, without its reasoning-text preview. */
export function AgentActivityLine({ following = true, onFollow }: AgentActivityLineProps = {}) {
  const { conversation } = useConversation();
  const activity = agentActivity(conversation);

  return (
    <Surface
      tone="conversation"
      className="relative h-7 shrink-0 overflow-hidden border-t border-slate-800/80 px-4 text-xs text-fg-muted"
      data-testid="agent-activity"
    >
      <div className="mx-auto flex h-full w-full max-w-4xl items-center gap-2" data-testid="agent-activity-content">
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
        {!following && (
          <Tooltip content="New output is arriving below; follow it again">
            <IconButton
              size="1"
              variant="soft"
              color="gray"
              aria-label="Jump to latest"
              onClick={onFollow}
              className="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 rounded-full"
            >
              <Icon name="chevron-down" size={14} />
            </IconButton>
          </Tooltip>
        )}
      </div>
    </Surface>
  );
}
