import { describe, expect, it } from "vitest";
import { applyUIEvent } from "./event-router";
import { initialConversationState } from "./reducer";

describe("applyUIEvent", () => {
  it("routes session_update into the reducer", () => {
    const state = applyUIEvent(initialConversationState, {
      type: "session_update",
      sessionId: "s1",
      update: {
        sessionUpdate: "agent_message_chunk",
        content: { type: "text", text: "hi" },
      },
    });
    expect(state.items[0]).toMatchObject({ kind: "assistant", text: "hi" });
  });

  it("renders wake notifications as visible notices", () => {
    const summary = "tests-pass (shell: exit 0): tests green";
    const prompt =
      "[WATCH] armed watch fired:\n- ci-check (shell: exit 0): tests green\n\nThis is a harness wake, not a message from the user. Continue the task.";
    const state = applyUIEvent(initialConversationState, {
      type: "wake",
      sessionId: "s1",
      params: { sessionId: "s1", prompt, summary },
    });
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({
      kind: "notice",
      text: `Watch fired while idle: ${summary}`,
    });
  });

  it("falls back to the digest's first line when the server sent no summary", () => {
    const prompt =
      "[WATCH] armed watch fired:\n- ci-check (shell: exit 0): tests green\n\nThis is a harness wake, not a message from the user.";
    const state = applyUIEvent(initialConversationState, {
      type: "wake",
      sessionId: "s1",
      params: { sessionId: "s1", prompt },
    });
    expect(state.items).toHaveLength(1);
    // Only the single header line — never the model-facing trailer.
    expect(state.items[0]).toMatchObject({
      kind: "notice",
      text: "Watch fired while idle: armed watch fired:",
    });
  });

  it("drops wake notifications without a digest", () => {
    const state = applyUIEvent(initialConversationState, {
      type: "wake",
      sessionId: "s1",
      params: {},
    });
    expect(state).toEqual(initialConversationState);
  });

  it("captures permission requests for the active session only", () => {
    const active = { ...initialConversationState, sessionId: "s1" };
    const other = applyUIEvent(active, {
      type: "permission_request",
      sessionId: "other",
      requestId: 1,
      params: { options: [{ optionId: "allow_once", name: "Allow", kind: "allow_once" }] },
    });
    expect(other.permission).toBeNull();

    const state = applyUIEvent(active, {
      type: "permission_request",
      sessionId: "s1",
      requestId: 42,
      params: {
        sessionId: "s1",
        toolCall: { toolCallId: "tc1", title: "bash" },
        options: [{ optionId: "allow_once", name: "Allow", kind: "allow_once" }],
      },
    });
    expect(state.permission).toMatchObject({
      requestId: 42,
      options: [{ optionId: "allow_once", name: "Allow" }],
    });
  });

  it("captures elicitation requests with their schema", () => {
    const active = { ...initialConversationState, sessionId: "s1" };
    const state = applyUIEvent(active, {
      type: "elicitation_request",
      sessionId: "s1",
      requestId: "req-2",
      params: {
        sessionId: "s1",
        message: "Pick one",
        requestedSchema: { properties: { answer: { enum: ["a", "b"] } } },
      },
    });
    expect(state.elicitation?.message).toBe("Pick one");
    expect(state.elicitation?.schema).toBeTruthy();
  });

  it("routes a queued ingest echo (with _meta.yaah.queued) into the reducer", () => {
    const state = applyUIEvent(
      {
        ...initialConversationState,
        queued: [{ id: "q3", kind: "steer" as const, text: "held message" }],
      },
      {
        type: "session_update",
        sessionId: "s1",
        update: {
          sessionUpdate: "user_message_chunk",
          content: { type: "text", text: "held message" },
          _meta: { yaah: { queued: { id: "q3", kind: "steer" } } },
        },
      },
    );
    expect(state.queued).toEqual([]);
    expect(state.items[0]).toMatchObject({ kind: "user", text: "held message", channel: "steer" });
  });
});
