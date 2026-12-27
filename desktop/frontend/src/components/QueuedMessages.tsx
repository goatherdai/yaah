import { Button, IconButton, Tooltip } from "@radix-ui/themes";
import type { QueuedKind } from "../types/session";
import { useActions, useConversation } from "../state/workbench";
import { Icon } from "./Icon";
import { Surface } from "./ui/Surface";

const KIND_LABEL: Record<QueuedKind, string> = {
  steer: "Steer",
  followup: "Follow-up",
};

const KIND_ICON: Record<QueuedKind, "send" | "history"> = {
  steer: "send",
  followup: "history",
};

/**
 * The messages held for the running turn, listed between the activity line
 * and the composer (Zed's agent-panel queue). Each row offers the three
 * ways out of the queue: retag as a steer, interrupt and send now, or
 * cancel. The list lives in conversation state, so a streamed chunk does not
 * re-render it and a queue change does not re-render the transcript.
 */
export function QueuedMessages() {
  const { conversation, busy } = useConversation();
  const { setQueuedKind, sendNow, unqueue } = useActions();
  const queued = conversation.queued;
  if (queued.length === 0) return null;

  return (
    <Surface tone="conversation" className="shrink-0 border-t border-slate-800/80 px-4 py-1.5">
      <div className="mx-auto flex w-full max-w-4xl flex-col gap-1" data-testid="queued-messages">
        {queued.map((entry) => {
          const otherKind: QueuedKind = entry.kind === "steer" ? "followup" : "steer";
          return (
            <div key={entry.id} data-testid="queued-message" className="flex items-center gap-2 text-xs text-fg-muted">
              <Icon name={KIND_ICON[entry.kind]} size={12} className="shrink-0 text-fg-faint" />
              <span className="shrink-0 font-medium">{KIND_LABEL[entry.kind]}</span>
              <span className="min-w-0 flex-1 truncate" title={entry.text}>
                {entry.text}
              </span>
              <span className="inline-flex shrink-0 items-center rounded-full bg-sky-500/15 px-1.5 py-0.5 text-[10px] font-medium text-status-info">
                Queued
              </span>
              <span className="flex shrink-0 items-center gap-1">
                {/* A disabled button fires no pointer events, so the tooltip
                    would never open to explain why. The span is the focusable
                    stand-in only while the control is disabled. */}
                <Tooltip
                  content={
                    busy
                      ? "Deliver to the running turn at its next step instead of waiting"
                      : "Steering needs a running turn"
                  }
                >
                  <span className="inline-flex" tabIndex={busy ? undefined : 0}>
                    <Button
                      size="1"
                      variant={entry.kind === "steer" ? "soft" : "ghost"}
                      color={entry.kind === "steer" ? "sky" : "gray"}
                      disabled={!busy}
                      aria-label="Steer"
                      aria-pressed={entry.kind === "steer"}
                      onClick={() => void setQueuedKind(entry.id, otherKind)}
                    >
                      Steer
                    </Button>
                  </span>
                </Tooltip>
                <Tooltip content={busy ? "Interrupt the turn and send this now" : "Send this now"}>
                  <Button size="1" variant="ghost" color="gray" onClick={() => void sendNow(entry.id)}>
                    Send now
                  </Button>
                </Tooltip>
                <Tooltip content="Remove from the queue">
                  <IconButton
                    size="1"
                    variant="ghost"
                    color="gray"
                    aria-label="Cancel queued message"
                    onClick={() => void unqueue(entry.id)}
                  >
                    <Icon name="close" size={12} />
                  </IconButton>
                </Tooltip>
              </span>
            </div>
          );
        })}
      </div>
    </Surface>
  );
}
