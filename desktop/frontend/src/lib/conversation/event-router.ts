import type { ACPUIEvent } from "../../types/acp";
import type { ElicitationRequestParams, PermissionRequestParams } from "../../types/session";
import { conversationReducer, type ConversationState } from "./reducer";

// Pure router from the Go bridge's structured UI events into reducer state.
// Keeps the React layer free of protocol branching so it can be unit-tested.
export function applyUIEvent(state: ConversationState, event: ACPUIEvent): ConversationState {
  switch (event.type) {
    case "session_update": {
      if (!event.update) return state;
      return conversationReducer(state, { type: "session_update", update: event.update });
    }
    case "permission_request": {
      if (event.sessionId && state.sessionId && event.sessionId !== state.sessionId) return state;
      const params = (event.params ?? {}) as PermissionRequestParams;
      return conversationReducer(state, {
        type: "permission_request",
        request: {
          requestId: event.requestId ?? "",
          sessionId: params.sessionId ?? event.sessionId,
          toolCall: params.toolCall,
          options: params.options ?? [],
        },
      });
    }
    case "elicitation_request": {
      if (event.sessionId && state.sessionId && event.sessionId !== state.sessionId) return state;
      const params = (event.params ?? {}) as ElicitationRequestParams;
      return conversationReducer(state, {
        type: "elicitation_request",
        request: {
          requestId: event.requestId ?? "",
          sessionId: params.sessionId ?? event.sessionId,
          message: params.message ?? "",
          schema: params.requestedSchema,
        },
      });
    }
    case "wake": {
      // An idle watch fired. The digest is queued as the next prompt's
      // follow-up, but without a transcript line the firing stays
      // invisible until the user happens to prompt again. Summary is the
      // compact fired-predicate line the server sends for exactly this;
      // older builds without it fall back to the digest's first line —
      // never the whole digest, which is model-facing prose with a
      // harness trailer.
      const params = (event.params ?? {}) as { summary?: string; prompt?: string };
      const text = params.summary || params.prompt?.replace(/^\[WATCH\]\s*/, "").split("\n")[0];
      if (!text) return state;
      return conversationReducer(state, { type: "notice", text: `Watch fired while idle: ${text}` });
    }
    default:
      return state;
  }
}
