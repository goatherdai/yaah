import { useEffect, useRef, type Dispatch } from "react";
import { Events } from "@wailsio/runtime";
import type { ACPUIEvent } from "../types/acp";
import { createEventBatcher, frameScheduler } from "../lib/event-batch";
import type { WorkbenchSessionsAction } from "../lib/workbench-sessions";

export const EVENT_PREFIX = "yaah:stream:";

/**
 * Subscribe to the Go bridge's stream events for a set of workspaces and
 * dispatch them as one batched action per animation frame.
 *
 * `dispatch` must be stable (useReducer's dispatch): the effect keys on the
 * workspace id list only, so adding a workspace re-subscribes without the
 * handler identity churning on every render.
 */
export function useWorkspaceStreams(
  workspaceIds: string[],
  dispatch: Dispatch<WorkbenchSessionsAction>,
) {
  // Keying on the joined ids keeps the effect off array identity.
  const key = workspaceIds.join("|");
  const dispatchRef = useRef(dispatch);
  dispatchRef.current = dispatch;

  useEffect(() => {
    const ids = key ? key.split("|") : [];
    const batcher = createEventBatcher<{ sessionId: string; event: ACPUIEvent }>(
      (events) => dispatchRef.current({ type: "stream", events }),
      frameScheduler,
    );
    const offs = ids.map((id) =>
      Events.On(`${EVENT_PREFIX}${id}`, (ev: unknown) => {
        const event = (ev as { data?: unknown } | undefined)?.data as ACPUIEvent | undefined;
        if (!event?.type) return;
        if (event.workspaceId && event.workspaceId !== id) return;
        if (!event.sessionId) return;
        batcher.push({ sessionId: event.sessionId, event });
      }),
    );
    return () => {
      for (const off of offs) off();
      batcher.cancel();
    };
  }, [key]);
}
