import { describe, expect, it } from "vitest";
import type { ACPUIEvent } from "../types/acp";
import {
  conversationFor,
  initialWorkbenchSessions,
  workbenchSessionsReducer,
  type WorkbenchSessions,
} from "./workbench-sessions";

function chunk(sessionId: string, text: string): ACPUIEvent {
  return {
    type: "session_update",
    sessionId,
    update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text } },
  };
}

function activate(state: WorkbenchSessions, sessionId: string): WorkbenchSessions {
  return workbenchSessionsReducer(state, { type: "activate", sessionId });
}

function stream(state: WorkbenchSessions, ...events: ACPUIEvent[]): WorkbenchSessions {
  return workbenchSessionsReducer(state, {
    type: "stream",
    events: events.map((event) => ({ sessionId: event.sessionId ?? "", event })),
  });
}

function assistantText(state: WorkbenchSessions, sessionId: string): string {
  return conversationFor(state, sessionId)
    .items.filter((item) => item.kind === "assistant")
    .map((item) => (item.kind === "assistant" ? item.text : ""))
    .join("");
}

describe("workbenchSessionsReducer", () => {
  it("records streamed text for a session that is not open", () => {
    const state = stream(initialWorkbenchSessions, chunk("sess-a", "hello"));
    expect(assistantText(state, "sess-a")).toBe("hello");
    expect(state.conversations["sess-a"]).toBeDefined();
  });

  it("marks a background session unread and the open one not", () => {
    const opened = activate(initialWorkbenchSessions, "sess-b");
    const state = stream(opened, chunk("sess-a", "background"), chunk("sess-b", "foreground"));

    expect(state.unread["sess-a"]).toBe(true);
    expect(state.unread["sess-b"]).toBeUndefined();
  });

  it("marks unread only once per session", () => {
    const first = stream(initialWorkbenchSessions, chunk("sess-a", "one"));
    const second = stream(first, chunk("sess-a", "two"));
    expect(second.unread).toEqual({ "sess-a": true });
  });

  it("does not mark unread for permission requests", () => {
    const state = workbenchSessionsReducer(initialWorkbenchSessions, {
      type: "stream",
      events: [
        {
          sessionId: "sess-a",
          event: {
            type: "permission_request",
            sessionId: "sess-a",
            requestId: "req-1",
            params: { options: [{ optionId: "allow", name: "Allow", kind: "allow_once" }] },
          },
        },
      ],
    });
    expect(state.unread).toEqual({});
    expect(conversationFor(state, "sess-a").permission?.requestId).toBe("req-1");
  });

  it("clears the unread mark when the session is opened", () => {
    const state = stream(initialWorkbenchSessions, chunk("sess-a", "hi"));
    expect(activate(state, "sess-a").unread["sess-a"]).toBeUndefined();
  });

  it("tracks the turn lifecycle so busy derives from conversation state", () => {
    const reset = workbenchSessionsReducer(initialWorkbenchSessions, {
      type: "conversation_reset",
      sessionId: "sess-a",
    });
    const running = workbenchSessionsReducer(reset, {
      type: "prompt",
      sessionId: "sess-a",
      text: "do it",
    });
    expect(conversationFor(running, "sess-a").turn).toBe("running");

    const done = workbenchSessionsReducer(running, {
      type: "turn_complete",
      sessionId: "sess-a",
      stopReason: "end_turn",
    });
    expect(conversationFor(done, "sess-a").turn).toBe("idle");
    expect(conversationFor(done, "sess-a").stopReason).toBe("end_turn");
  });

  it("returns the turn to idle when a prompt fails", () => {
    const running = workbenchSessionsReducer(
      workbenchSessionsReducer(initialWorkbenchSessions, {
        type: "conversation_reset",
        sessionId: "sess-a",
      }),
      { type: "prompt", sessionId: "sess-a", text: "do it" },
    );
    const failed = workbenchSessionsReducer(running, {
      type: "turn_error",
      sessionId: "sess-a",
      message: "sidecar gone",
    });
    expect(conversationFor(failed, "sess-a").turn).toBe("idle");
    expect(conversationFor(failed, "sess-a").error).toBe("sidecar gone");
  });

  it("drops a removed session and its active selection", () => {
    const opened = activate(stream(initialWorkbenchSessions, chunk("sess-a", "hi")), "sess-a");
    const removed = workbenchSessionsReducer(opened, {
      type: "session_removed",
      sessionId: "sess-a",
    });

    expect(removed.activeSessionId).toBeNull();
    expect(removed.conversations["sess-a"]).toBeUndefined();
    expect(removed.unread["sess-a"]).toBeUndefined();
  });

  it("keeps the active session when a different one is removed", () => {
    const both = stream(initialWorkbenchSessions, chunk("sess-a", "a"), chunk("sess-b", "b"));
    const opened = activate(both, "sess-a");
    const removed = workbenchSessionsReducer(opened, {
      type: "session_removed",
      sessionId: "sess-b",
    });
    expect(removed.activeSessionId).toBe("sess-a");
    expect(conversationFor(removed, "sess-b").items).toEqual([]);
  });

  it("clears pending permission and elicitation for one session", () => {
    const state = stream(initialWorkbenchSessions, {
      type: "elicitation_request",
      sessionId: "sess-a",
      requestId: 7,
      params: { message: "pick", requestedSchema: {} },
    });
    expect(conversationFor(state, "sess-a").elicitation?.message).toBe("pick");

    const cleared = workbenchSessionsReducer(state, {
      type: "elicitation_clear",
      sessionId: "sess-a",
    });
    expect(conversationFor(cleared, "sess-a").elicitation).toBeNull();
  });
});
