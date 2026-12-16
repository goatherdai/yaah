import { describe, expect, it } from "vitest";
import { conversationReducer, initialConversationState } from "./reducer";

const textBlock = (text: string) => ({ type: "text" as const, text });

describe("conversationReducer", () => {
  it("streams assistant text chunks into one message and completes the turn", () => {
    let state = conversationReducer(initialConversationState, {
      type: "user_prompt",
      text: "hi",
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("Hel") },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("lo") },
    });
    state = conversationReducer(state, { type: "turn_complete", stopReason: "end_turn" });

    expect(state.items).toHaveLength(2);
    expect(state.items[0]).toMatchObject({ kind: "user", text: "hi" });
    expect(state.items[1]).toMatchObject({ kind: "assistant", text: "Hello" });
    expect(state.stopReason).toBe("end_turn");
    expect(state.streamingAssistantId).toBeNull();
  });

  it("tracks tool calls and updates by toolCallId", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: {
        sessionUpdate: "tool_call",
        toolCallId: "tc-1",
        title: "bash",
        kind: "execute",
        status: "pending",
      },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: {
        sessionUpdate: "tool_call_update",
        toolCallId: "tc-1",
        status: "completed",
        content: [{ type: "content", content: textBlock("ok") }],
      },
    });
    const tools = state.items.filter((item) => item.kind === "tool");
    expect(tools).toHaveLength(1);
    expect(tools[0]).toMatchObject({ toolCallId: "tc-1", status: "completed", title: "bash" });
    expect(tools[0]?.kind === "tool" && tools[0].content).toHaveLength(1);
  });

  it("stores usage, plans and config options", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "usage_update", used: 10, size: 100 },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "plan", entries: [{ content: "step one", status: "pending" }] },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: {
        sessionUpdate: "config_option_update",
        configOptions: [
          {
            id: "mode",
            name: "Mode",
            type: "select",
            currentValue: "build",
            options: [{ value: "build", name: "Full" }],
          },
        ],
      },
    });
    expect(state.usage).toEqual({ used: 10, size: 100 });
    expect(state.items.some((item) => item.kind === "plan")).toBe(true);
    expect(state.configOptions[0]?.currentValue).toBe("build");
  });

  it("replays user and assistant history on session load", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_reset",
      sessionId: "sess-1",
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "user_message_chunk", content: textBlock("earlier question") },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("earlier answer") },
    });
    expect(state.sessionId).toBe("sess-1");
    expect(state.items.map((item) => item.kind)).toEqual(["user", "assistant"]);
  });

  it("ignores unknown update variants without throwing", () => {
    const state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "future_variant", payload: 1 },
    });
    expect(state).toEqual(initialConversationState);
  });

  it("clears session state on reset", () => {
    let state = conversationReducer(initialConversationState, {
      type: "user_prompt",
      text: "old",
    });
    state = conversationReducer(state, { type: "session_reset", sessionId: null });
    expect(state.items).toHaveLength(0);
    expect(state.sessionId).toBeNull();
  });
});
