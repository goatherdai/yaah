import { afterEach, describe, expect, it } from "vitest";
import {
  conversationReducer,
  initialConversationState,
  setSurfaceUnknownUpdates,
  type CompactionItem,
} from "./reducer";

const textBlock = (text: string) => ({ type: "text" as const, text });

const compactionOf = (state: ReturnType<typeof conversationReducer>): CompactionItem[] =>
  state.items.filter((item): item is CompactionItem => item.kind === "compaction");

// The dev-build visibility default is on in tests; restore per test.
afterEach(() => {
  setSurfaceUnknownUpdates(true);
});

describe("conversationReducer", () => {
  it("renders bracketed harness notices as standalone lines, not streamed prose", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: {
        sessionUpdate: "agent_message_chunk",
        content: textBlock("[Session persona: architect — full access — the full toolset is available.]"),
      },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: {
        sessionUpdate: "agent_message_chunk",
        content: textBlock("[Session persona: build — full access — the full toolset is available.]"),
      },
    });

    // Each notice is its own item: consecutive persona switches must not
    // glue onto one line, and the brackets are display chrome, not content.
    expect(state.items).toHaveLength(2);
    expect(state.items[0]).toMatchObject({
      kind: "notice",
      text: "Session persona: architect — full access — the full toolset is available.",
    });
    expect(state.items[1]).toMatchObject({
      kind: "notice",
      text: "Session persona: build — full access — the full toolset is available.",
    });

    // Model prose still streams into an assistant message afterwards.
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("ready") },
    });
    expect(state.items).toHaveLength(3);
    expect(state.items[2]).toMatchObject({ kind: "assistant", text: "ready" });
  });

  it("keeps partial brackets as prose — only a whole-chunk bracketed line is a notice", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("[see notes] about that") },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("and [more") },
    });
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({ kind: "assistant", text: "[see notes] about thatand [more" });
  });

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

  it("reattaches a late chunk after turn_complete to the trailing assistant message", () => {
    let state = conversationReducer(initialConversationState, { type: "user_prompt", text: "hi" });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("consisten") },
    });
    state = conversationReducer(state, { type: "turn_complete", stopReason: "end_turn" });
    // The RPC that ends the turn can resolve before the last token is
    // flushed; the straggler must not open a one-char assistant message.
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("t.") },
    });
    expect(state.items).toHaveLength(2);
    expect(state.items[1]).toMatchObject({ kind: "assistant", text: "consistent." });
  });

  it("tracks tool calls and updates by toolCallId", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: {
        sessionUpdate: "tool_call",
        toolCallId: "tc-1",
        title: "bash",
        name: "bash",
        kind: "execute",
        status: "pending",
        rawInput: { cmd: "ls" },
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
    expect(tools[0]).toMatchObject({
      toolCallId: "tc-1",
      status: "completed",
      title: "bash",
      name: "bash",
      rawInput: { cmd: "ls" },
    });
    expect(tools[0]?.kind === "tool" && tools[0].content).toHaveLength(1);
  });

  it("stores usage, plans and config options", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: {
        sessionUpdate: "usage_update",
        used: 10,
        size: 100,
        _meta: {
          agent: { promptTokens: 8, completionTokens: 2, totalTokens: 10 },
          sub: { promptTokens: 400, completionTokens: 50, cachedPromptTokens: 120, totalTokens: 450 },
        },
      },
    });
    // A context-only usage_update must not erase the split already received.
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "usage_update", used: 20, size: 100 },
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
    expect(state.usage).toEqual({
      used: 20,
      size: 100,
      agent: { promptTokens: 8, completionTokens: 2, totalTokens: 10 },
      sub: { promptTokens: 400, completionTokens: 50, cachedPromptTokens: 120, totalTokens: 450 },
    });
    expect(state.items).toHaveLength(0);
    expect(state.todos).toEqual([{ content: "step one", status: "pending" }]);
    expect(state.configOptions[0]?.currentValue).toBe("build");
  });

  it("replaces todos on plan_update and clears them on plan_removed", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: {
        sessionUpdate: "plan_update",
        plan: { type: "todo", planId: "p1", entries: [{ content: "first", status: "pending", priority: "high" }] },
      },
    });
    expect(state.todos).toEqual([{ content: "first", status: "pending", priority: "high" }]);

    // A later plan_update replaces the list rather than accumulating it.
    state = conversationReducer(state, {
      type: "session_update",
      update: {
        sessionUpdate: "plan_update",
        plan: {
          type: "todo",
          planId: "p1",
          entries: [
            { content: "first", status: "completed", priority: "high" },
            { content: "second", status: "in_progress", priority: "medium" },
          ],
        },
      },
    });
    expect(state.todos).toEqual([
      { content: "first", status: "completed", priority: "high" },
      { content: "second", status: "in_progress", priority: "medium" },
    ]);

    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "plan_removed", planId: "p1" },
    });
    expect(state.todos).toEqual([]);
  });

  it("stores advertised command typeahead entries", () => {
    const state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: {
        sessionUpdate: "available_commands_update",
        availableCommands: [{ name: "skill-one", description: "Does one", input: { hint: "query" } }],
      },
    });
    expect(state.availableCommands).toEqual([{ name: "skill-one", description: "Does one", input: { hint: "query" } }]);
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

  it("ignores unknown update variants in production without throwing", () => {
    setSurfaceUnknownUpdates(false);
    const state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "future_variant", payload: 1 },
    });
    expect(state).toEqual(initialConversationState);
  });

  it("surfaces unknown update variants as notices in dev builds", () => {
    const state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "future_variant", payload: 1 },
    });
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({
      kind: "notice",
      text: "unhandled session update: future_variant",
    });
  });

  it("upserts compaction cards by compactionId and closes the streaming segment", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("before") },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: {
        sessionUpdate: "compaction_update",
        compactionId: "c1",
        status: "in_progress",
        summary: [textBlock("Compacting…")],
        _meta: { beforeTokens: 1000 },
      },
    });
    expect(compactionOf(state)).toHaveLength(1);
    expect(state.streamingAssistantId).toBeNull();

    // A second assistant segment opens after the card, and the completed
    // update patches the same card instead of adding one.
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("after") },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "compaction_update", compactionId: "c1", status: "completed" },
    });
    expect(compactionOf(state)).toHaveLength(1);
    expect(compactionOf(state)[0]).toMatchObject({ status: "completed", summary: ["Compacting…"] });
    expect(state.items.map((item) => item.kind)).toEqual(["assistant", "compaction", "assistant"]);
  });

  it("appends compaction summary chunks in receive order and creates unseen cards", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "compaction_summary_chunk", compactionId: "c2", content: textBlock("kept: the plan") },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "compaction_summary_chunk", compactionId: "c2", content: textBlock(" and the diff") },
    });
    expect(compactionOf(state)).toHaveLength(1);
    expect(compactionOf(state)[0]).toMatchObject({
      status: "in_progress",
      summary: ["kept: the plan", " and the diff"],
    });
  });

  it("applies session_info_update to the live session title", () => {
    const state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "session_info_update", title: "Fix the flaky test", updatedAt: "2026-12-19T19:00:00Z" },
    });
    expect(state.sessionTitle).toBe("Fix the flaky test");
    expect(state.sessionUpdatedAt).toBe("2026-12-19T19:00:00Z");
    expect(state.items).toHaveLength(0);
  });

  it("appends notice items without disturbing the streaming segment content", () => {
    const state = conversationReducer(initialConversationState, {
      type: "notice",
      text: "Watch fired while idle: tests pass",
    });
    expect(state.items).toMatchObject([{ kind: "notice", text: "Watch fired while idle: tests pass" }]);
    expect(state.streamingAssistantId).toBeNull();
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

  it("keeps interleaved assistant text and tool calls in arrival order", () => {
    let state = conversationReducer(initialConversationState, { type: "user_prompt", text: "run it" });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("Let me check.") },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "tool_call", toolCallId: "tc-1", title: "bash", status: "pending" },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "tool_call_update", toolCallId: "tc-1", status: "completed" },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("All done.") },
    });

    expect(state.items.map((item) => item.kind)).toEqual(["user", "assistant", "tool", "assistant"]);
    expect(state.items[1]).toMatchObject({ text: "Let me check." });
    expect(state.items[3]).toMatchObject({ text: "All done." });
  });

  it("starts a new assistant item after each replayed user message", () => {
    let state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "user_message_chunk", content: textBlock("q1") },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("a1") },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "user_message_chunk", content: textBlock("q2") },
    });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("a2") },
    });

    expect(state.items.map((item) => item.kind)).toEqual(["user", "assistant", "user", "assistant"]);
    expect(state.items.map((item) => ("text" in item ? item.text : ""))).toEqual(["q1", "a1", "q2", "a2"]);
  });
  it("tracks the turn so views derive busy state from the conversation", () => {
    expect(initialConversationState.turn).toBe("idle");

    const running = conversationReducer(initialConversationState, {
      type: "user_prompt",
      text: "do it",
    });
    expect(running.turn).toBe("running");

    const done = conversationReducer(running, { type: "turn_complete", stopReason: "end_turn" });
    expect(done.turn).toBe("idle");
    expect(done.stopReason).toBe("end_turn");
  });

  it("returns to idle when the turn fails", () => {
    const running = conversationReducer(initialConversationState, {
      type: "user_prompt",
      text: "do it",
    });
    const failed = conversationReducer(running, { type: "error", message: "boom" });

    expect(failed.turn).toBe("idle");
    expect(failed.error).toBe("boom");
  });

  it("adds queued entries oldest-first and ignores a duplicate id", () => {
    let state = conversationReducer(initialConversationState, {
      type: "queued_add",
      entry: { id: "q1", kind: "followup", text: "first" },
    });
    state = conversationReducer(state, {
      type: "queued_add",
      entry: { id: "q2", kind: "steer", text: "second" },
    });
    expect(state.queued).toEqual([
      { id: "q1", kind: "followup", text: "first" },
      { id: "q2", kind: "steer", text: "second" },
    ]);

    const duplicate = conversationReducer(state, {
      type: "queued_add",
      entry: { id: "q1", kind: "steer", text: "changed" },
    });
    expect(duplicate).toBe(state);
    expect(duplicate.queued).toHaveLength(2);
  });

  it("removes a queued entry and changes its kind", () => {
    let state = conversationReducer(initialConversationState, {
      type: "queued_add",
      entry: { id: "q1", kind: "followup", text: "hello" },
    });
    state = conversationReducer(state, { type: "queued_kind", id: "q1", kind: "steer" });
    expect(state.queued[0]).toMatchObject({ id: "q1", kind: "steer" });

    state = conversationReducer(state, { type: "queued_remove", id: "q1" });
    expect(state.queued).toEqual([]);

    // Removing an unknown id is a no-op.
    const unknown = conversationReducer(state, { type: "queued_remove", id: "nope" });
    expect(unknown).toBe(state);
  });

  it("settles a queued echo: removes the row and appends a labelled user row closing the assistant segment", () => {
    let state = conversationReducer(initialConversationState, { type: "user_prompt", text: "start" });
    state = conversationReducer(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: textBlock("working") },
    });
    state = conversationReducer(state, {
      type: "queued_add",
      entry: { id: "q3", kind: "steer", text: "use the other file" },
    });
    expect(state.streamingAssistantId).not.toBeNull();

    state = conversationReducer(state, {
      type: "session_update",
      update: {
        sessionUpdate: "user_message_chunk",
        content: textBlock("use the other file"),
        _meta: { yaah: { queued: { id: "q3", kind: "steer" } } },
      },
    });

    expect(state.queued).toEqual([]);
    expect(state.streamingAssistantId).toBeNull();
    const last = state.items[state.items.length - 1];
    expect(last).toMatchObject({ kind: "user", text: "use the other file", channel: "steer" });
  });

  it("appends the labelled row for an echo whose id the client does not hold", () => {
    const state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: {
        sessionUpdate: "user_message_chunk",
        content: textBlock("queued elsewhere"),
        _meta: { yaah: { queued: { id: "q9", kind: "followup" } } },
      },
    });
    expect(state.queued).toEqual([]);
    expect(state.items[0]).toMatchObject({ kind: "user", text: "queued elsewhere", channel: "followup" });
  });

  it("treats a user_message_chunk without queued meta as an ordinary replay row", () => {
    const state = conversationReducer(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "user_message_chunk", content: textBlock("plain") },
    });
    expect(state.items[0]).toMatchObject({ kind: "user", text: "plain" });
    expect((state.items[0] as { channel?: string }).channel).toBeUndefined();
  });

  it("clears the queue on session reset", () => {
    let state = conversationReducer(initialConversationState, {
      type: "queued_add",
      entry: { id: "q1", kind: "followup", text: "held" },
    });
    expect(state.queued).toHaveLength(1);
    state = conversationReducer(state, { type: "session_reset", sessionId: "s1" });
    expect(state.queued).toEqual([]);
  });
});
