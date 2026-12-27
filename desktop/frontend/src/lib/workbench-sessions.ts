// The session slice of the workbench: which session is open, the per-session
// conversation state, and the unread marks. Keeping these three in one reducer
// means the stream handler can compare an event's session against the active
// one atomically, so no component needs a ref mirror of the active session.
import type { ACPConfigOption, ACPUIEvent } from "../types/acp";
import type { QueuedKind } from "../types/session";
import type { QueuedMessage } from "./conversation/reducer";
import { applyUIEvent } from "./conversation/event-router";
import { conversationReducer, initialConversationState, type ConversationState } from "./conversation/reducer";

export interface WorkbenchSessions {
  activeSessionId: string | null;
  conversations: Record<string, ConversationState>;
  /** Sessions that streamed while another session was open. */
  unread: Record<string, true>;
}

export type WorkbenchSessionsAction =
  | { type: "activate"; sessionId: string | null }
  | { type: "conversation_reset"; sessionId: string; configOptions?: ACPConfigOption[] }
  | { type: "stream"; events: Array<{ sessionId: string; event: ACPUIEvent }> }
  | { type: "prompt"; sessionId: string; text: string }
  | { type: "turn_complete"; sessionId: string; stopReason: string }
  | { type: "turn_error"; sessionId: string; message: string }
  | { type: "config_options"; sessionId: string; options: ACPConfigOption[] }
  | { type: "permission_clear"; sessionId: string }
  | { type: "elicitation_clear"; sessionId: string }
  | { type: "session_removed"; sessionId: string }
  | { type: "queued_add"; sessionId: string; entry: QueuedMessage }
  | { type: "queued_remove"; sessionId: string; id: string }
  | { type: "queued_kind"; sessionId: string; id: string; kind: QueuedKind };

export const initialWorkbenchSessions: WorkbenchSessions = {
  activeSessionId: null,
  conversations: {},
  unread: {},
};

export function emptyConversation(sessionId: string, configOptions: ACPConfigOption[] = []): ConversationState {
  return { ...initialConversationState, sessionId, configOptions };
}

export function conversationFor(state: WorkbenchSessions, sessionId: string | null): ConversationState {
  if (!sessionId) return initialConversationState;
  return state.conversations[sessionId] ?? emptyConversation(sessionId);
}

function clearUnread(unread: Record<string, true>, sessionId: string | null) {
  if (!sessionId || !unread[sessionId]) return unread;
  const next = { ...unread };
  delete next[sessionId];
  return next;
}

/** Apply a reducer action to one session's conversation, if the session is known. */
function withConversation(
  state: WorkbenchSessions,
  sessionId: string,
  action: Parameters<typeof conversationReducer>[1],
): WorkbenchSessions {
  const current = state.conversations[sessionId] ?? emptyConversation(sessionId);
  const next = conversationReducer(current, action);
  if (next === current && state.conversations[sessionId]) return state;
  return { ...state, conversations: { ...state.conversations, [sessionId]: next } };
}

export function workbenchSessionsReducer(state: WorkbenchSessions, action: WorkbenchSessionsAction): WorkbenchSessions {
  switch (action.type) {
    case "activate":
      return {
        ...state,
        activeSessionId: action.sessionId,
        unread: clearUnread(state.unread, action.sessionId),
      };

    case "conversation_reset":
      return {
        ...state,
        conversations: {
          ...state.conversations,
          [action.sessionId]: emptyConversation(action.sessionId, action.configOptions),
        },
      };

    case "stream": {
      if (action.events.length === 0) return state;
      let conversations = state.conversations;
      let unread = state.unread;
      for (const { sessionId, event } of action.events) {
        const base = conversations[sessionId] ?? emptyConversation(sessionId);
        const next = applyUIEvent(base, event);
        if (next !== base || !conversations[sessionId]) {
          conversations = { ...conversations, [sessionId]: next };
        }
        if (event.type === "session_update" && sessionId !== state.activeSessionId) {
          if (!unread[sessionId]) unread = { ...unread, [sessionId]: true };
        }
      }
      if (conversations === state.conversations && unread === state.unread) return state;
      return { ...state, conversations, unread };
    }

    case "prompt":
      return withConversation(state, action.sessionId, { type: "user_prompt", text: action.text });

    case "turn_complete":
      return withConversation(state, action.sessionId, {
        type: "turn_complete",
        stopReason: action.stopReason,
      });

    case "turn_error":
      return withConversation(state, action.sessionId, { type: "error", message: action.message });

    case "config_options":
      return withConversation(state, action.sessionId, {
        type: "config_options",
        options: action.options,
      });

    case "permission_clear":
      return withConversation(state, action.sessionId, { type: "permission_clear" });

    case "elicitation_clear":
      return withConversation(state, action.sessionId, { type: "elicitation_clear" });

    case "queued_add":
      return withConversation(state, action.sessionId, { type: "queued_add", entry: action.entry });

    case "queued_remove":
      return withConversation(state, action.sessionId, { type: "queued_remove", id: action.id });

    case "queued_kind":
      return withConversation(state, action.sessionId, {
        type: "queued_kind",
        id: action.id,
        kind: action.kind,
      });

    case "session_removed": {
      const conversations = { ...state.conversations };
      delete conversations[action.sessionId];
      return {
        activeSessionId: state.activeSessionId === action.sessionId ? null : state.activeSessionId,
        conversations,
        unread: clearUnread(state.unread, action.sessionId),
      };
    }
  }
}
