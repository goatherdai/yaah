import { describe, expect, it } from "vitest";
import { agentActivity } from "./agent-activity";
import { conversationReducer, initialConversationState, type ConversationState } from "./conversation/reducer";

const running = (): ConversationState =>
  conversationReducer(initialConversationState, { type: "user_prompt", text: "do it" });

const update = (state: ConversationState, value: Parameters<typeof conversationReducer>[1]) =>
  conversationReducer(state, value);

const tool = (id: string, title: string, status = "in_progress") =>
  ({
    type: "session_update",
    update: { sessionUpdate: "tool_call", toolCallId: id, title, status },
  }) as const;

const completeTool = (state: ConversationState, id: string) =>
  update(state, {
    type: "session_update",
    update: { sessionUpdate: "tool_call_update", toolCallId: id, status: "completed" },
  });

describe("agentActivity", () => {
  it("is blank while idle", () => {
    expect(agentActivity(initialConversationState)).toBeNull();
  });

  it("starts at Thinking and follows thought then response chunks without exposing their text", () => {
    let state = running();
    expect(agentActivity(state)).toEqual({ label: "Thinking…", icon: "hourglass" });

    state = update(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "secret plan" } },
    });
    expect(agentActivity(state)).toEqual({ label: "Reasoning…", icon: "brain" });

    state = update(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "streamed answer" } },
    });
    expect(agentActivity(state)).toEqual({ label: "Responding…", icon: "sparkles" });
    expect(JSON.stringify(agentActivity(state))).not.toContain("streamed answer");
    expect(JSON.stringify(agentActivity(state))).not.toContain("secret plan");
  });

  it("uses the newest active tool descriptor and counts every active tool in the turn", () => {
    let state = running();
    state = update(state, tool("one", "bash: go test ./..."));
    state = update(state, tool("two", "bash: go vet ./..."));
    expect(agentActivity(state)).toEqual({ label: "Running a command ×2…", icon: "terminal" });

    state = update(state, tool("three", "read /tmp/a.go"));
    expect(agentActivity(state)).toEqual({ label: "Reading a file ×3…", icon: "file-search" });

    state = completeTool(state, "three");
    expect(agentActivity(state)).toEqual({ label: "Running a command ×2…", icon: "terminal" });
    state = completeTool(state, "one");
    state = completeTool(state, "two");
    expect(agentActivity(state)?.label).toBe("Thinking…");
  });

  it("labels sub-agents by role and count", () => {
    let state = running();
    state = update(state, tool("sa-1", "Sub-agent developer: implement it"));
    expect(agentActivity(state)).toEqual({ label: "Sub-agent developer…", icon: "users" });
    state = update(state, tool("sa-2", "Sub-agent tester: verify it"));
    expect(agentActivity(state)).toEqual({ label: "Sub-agent tester ×2…", icon: "users" });
  });

  it("prioritizes approval and input over tool activity", () => {
    let state = update(running(), tool("one", "bash"));
    state = conversationReducer(state, {
      type: "permission_request",
      request: { requestId: "p1", options: [] },
    });
    expect(agentActivity(state)).toEqual({ label: "Awaiting approval…", icon: "shield" });

    state = conversationReducer(state, { type: "permission_clear" });
    state = conversationReducer(state, {
      type: "elicitation_request",
      request: { requestId: "e1", message: "Which file?", schema: {} },
    });
    expect(agentActivity(state)).toEqual({ label: "Awaiting input…", icon: "help-circle" });
  });

  it("shows compaction even for a colon command outside the running-turn state", () => {
    const state = update(initialConversationState, {
      type: "session_update",
      update: { sessionUpdate: "compaction_update", compactionId: "c1", status: "in_progress" },
    });
    expect(agentActivity(state)).toEqual({ label: "Compacting context…", icon: "shrink" });
  });

  it("gives any active compaction priority over active tools", () => {
    let state = update(running(), {
      type: "session_update",
      update: { sessionUpdate: "compaction_update", compactionId: "c1", status: "in_progress" },
    });
    state = update(state, tool("one", "bash: go test ./..."));
    expect(agentActivity(state)).toEqual({ label: "Compacting context…", icon: "shrink" });
  });

  it("falls back to Thinking when a settled tool leaves no streaming assistant tail", () => {
    let state = update(running(), {
      type: "session_update",
      update: { sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "plan" } },
    });
    state = update(state, tool("one", "bash"));
    state = completeTool(state, "one");
    expect(agentActivity(state)).toEqual({ label: "Thinking…", icon: "hourglass" });
  });

  it("shows Responding when prose streams after a tool update closes the overlay", () => {
    let state = update(running(), tool("one", "read /tmp/a.go"));
    state = update(state, {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "answer" } },
    });
    state = completeTool(state, "one");
    expect(agentActivity(state)).toEqual({ label: "Responding…", icon: "sparkles" });
  });

  it("clears on turn completion and ignores stale rows from earlier turns", () => {
    let state = update(running(), tool("one", "bash"));
    state = conversationReducer(state, { type: "turn_complete", stopReason: "end_turn" });
    expect(agentActivity(state)).toBeNull();

    state = conversationReducer(state, { type: "user_prompt", text: "next task" });
    expect(agentActivity(state)?.label).toBe("Thinking…");
  });

  it("scopes the assistant tail to the current turn", () => {
    let state = update(running(), {
      type: "session_update",
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "old answer" } },
    });
    state = conversationReducer(state, { type: "turn_complete", stopReason: "end_turn" });
    state = conversationReducer(state, { type: "user_prompt", text: "next task" });
    expect(agentActivity(state)).toEqual({ label: "Thinking…", icon: "hourglass" });
  });

  it("never copies tool commands, args, or output into the label", () => {
    const state = update(running(), tool("one", "bash: echo TOP_SECRET"));
    const activity = agentActivity(state);
    expect(activity).toEqual({ label: "Running a command…", icon: "terminal" });
    expect(JSON.stringify(activity)).not.toContain("TOP_SECRET");
    expect(JSON.stringify(activity)).not.toContain("echo");
  });

  it("does not reset the activity window for a mid-turn user row with a channel", () => {
    let state = update(running(), tool("one", "bash: go test ./..."));
    // A delivered steer arrives mid-turn, after the tool card. It must not
    // become the new turn start: the running tool is still this turn's work.
    state = update(state, {
      type: "session_update",
      update: {
        sessionUpdate: "user_message_chunk",
        content: { type: "text", text: "actually use vet" },
        _meta: { yaah: { queued: { id: "q1", kind: "steer" } } },
      },
    });
    expect(agentActivity(state)).toEqual({ label: "Running a command…", icon: "terminal" });

    // An ordinary user row (no channel) does start a new turn window.
    const ordinary = update(state, {
      type: "session_update",
      update: { sessionUpdate: "user_message_chunk", content: { type: "text", text: "new prompt" } },
    });
    expect(agentActivity(ordinary)?.label).toBe("Thinking…");
  });
});
