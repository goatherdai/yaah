import { describe, expect, it, vi } from "vitest";
import { createQueuedFlow, type QueueSnapshot, type QueuedFlowPorts, type QueueTarget } from "./queued-flow";
import type { QueuedMessage } from "./conversation/reducer";

const target: QueueTarget = { workspaceId: "w1", sessionId: "s1" };

function harness(overrides: Partial<QueuedFlowPorts> = {}) {
  const state: QueueSnapshot = { turn: "idle", queued: [] };
  const inFlight = new Set<string>();
  const calls: string[] = [];
  const ports: QueuedFlowPorts = {
    getState: () => state,
    steer: vi.fn(async () => ({ queuedId: "q2" })),
    followUp: vi.fn(async () => ({ queuedId: "q1" })),
    moveQueued: vi.fn(async () => ({ moved: true })),
    unqueue: vi.fn(async () => ({ removed: true })),
    cancel: vi.fn(async () => {
      calls.push("cancel");
    }),
    startSend: vi.fn(async (_target, text) => {
      calls.push(`send:${text}`);
      state.turn = "running";
      return true;
    }),
    waitIdle: vi.fn(async () => {
      calls.push("waitIdle");
      state.turn = "idle";
    }),
    queuedAdd: (_sessionId, entry: QueuedMessage) => {
      state.queued = [...state.queued, entry];
    },
    queuedRemove: (_sessionId, id) => {
      state.queued = state.queued.filter((entry) => entry.id !== id);
    },
    queuedKind: (_sessionId, id, kind) => {
      state.queued = state.queued.map((entry) => (entry.id === id ? { ...entry, kind } : entry));
    },
    setDraft: vi.fn(),
    setError: vi.fn(),
    isSendNowInFlight: (sessionId) => inFlight.has(sessionId),
    beginSendNow: (sessionId) => {
      inFlight.add(sessionId);
      return () => inFlight.delete(sessionId);
    },
    ...overrides,
  };
  return { state, inFlight, calls, ports, flow: createQueuedFlow(ports) };
}

describe("queued flow", () => {
  it("send-now for a row it no longer holds does nothing", async () => {
    const h = harness();
    h.state.turn = "running";
    await h.flow.sendNow(target, "q-gone");
    // Unqueue alone would still cancel the running turn for a message this
    // client can no longer show.
    expect(h.ports.unqueue).not.toHaveBeenCalled();
    expect(h.ports.cancel).not.toHaveBeenCalled();
    expect(h.calls).toEqual([]);
  });

  it("send-now for an entry the agent already took settles the row and sends nothing", async () => {
    const h = harness({ unqueue: vi.fn(async () => ({ removed: false })) });
    h.state.turn = "running";
    h.state.queued = [{ id: "q1", kind: "followup", text: "taken" }];
    await h.flow.sendNow(target, "q1");
    // Sending the text again would deliver it twice, and the interrupt would
    // stop a turn for nothing.
    expect(h.calls).toEqual([]);
    expect(h.ports.setDraft).not.toHaveBeenCalled();
    expect(h.state.queued).toEqual([]);
  });

  it("keeps the row when the server refuses a move (a full target is busy, not delivery)", async () => {
    const h = harness({
      moveQueued: vi.fn(async () => {
        throw new Error("follow-up queue full");
      }),
    });
    h.state.queued = [{ id: "q1", kind: "followup", text: "keep me" }];
    await h.flow.setQueuedKind(target, "q1", "steer");
    expect(h.state.queued).toEqual([{ id: "q1", kind: "followup", text: "keep me" }]);
    expect(h.ports.setError).toHaveBeenCalledWith("follow-up queue full");
  });

  it("queues follow-ups and steers only while running", async () => {
    const h = harness();
    expect(await h.flow.followUp(target, "while idle")).toBe(false);
    expect(await h.flow.steer(target, "while idle")).toBe(false);
    expect(h.ports.setError).toHaveBeenCalledWith("no turn is running — nothing to steer");

    h.state.turn = "running";
    expect(await h.flow.followUp(target, "next")).toBe(true);
    expect(await h.flow.steer(target, "redirect")).toBe(true);
    expect(h.state.queued).toEqual([
      { id: "q1", kind: "followup", text: "next" },
      { id: "q2", kind: "steer", text: "redirect" },
    ]);
  });

  it("offers the queue one prompt per settled turn, only after end_turn", async () => {
    const h = harness();
    h.state.queued = [
      { id: "q1", kind: "followup", text: "first" },
      { id: "q2", kind: "steer", text: "second" },
    ];
    await h.flow.autoSend(target, "cancelled");
    expect(h.ports.startSend).not.toHaveBeenCalled();
    expect(h.state.queued).toHaveLength(2);

    // The first offer starts one prompt; the rest wait for that turn.
    await h.flow.autoSend(target, "end_turn");
    expect(h.ports.startSend).toHaveBeenCalledTimes(1);
    expect(h.ports.startSend).toHaveBeenCalledWith(target, "first");
    expect(h.state.queued).toEqual([{ id: "q2", kind: "steer", text: "second" }]);

    // A turn that is already running is left alone: its own settlement
    // re-offers, so a long queue drains without a loop or a cap.
    await h.flow.autoSend(target, "end_turn");
    expect(h.ports.startSend).toHaveBeenCalledTimes(1);

    h.state.turn = "idle";
    await h.flow.autoSend(target, "end_turn");
    expect(h.ports.startSend).toHaveBeenCalledTimes(2);
    expect(h.ports.startSend).toHaveBeenLastCalledWith(target, "second");
    expect(h.state.queued).toEqual([]);
  });

  it("skips entries the agent already took and offers the next one", async () => {
    const h = harness({ unqueue: vi.fn(async (_target, id) => ({ removed: id !== "q1" })) });
    h.state.queued = [
      { id: "q1", kind: "followup", text: "taken" },
      { id: "q2", kind: "followup", text: "waiting" },
    ];
    await h.flow.autoSend(target, "end_turn");
    expect(h.state.queued).toEqual([]);
    expect(h.ports.startSend).toHaveBeenCalledTimes(1);
    expect(h.ports.startSend).toHaveBeenCalledWith(target, "waiting");
  });

  it("suppresses auto-send while a send-now is in flight", async () => {
    const h = harness();
    h.state.queued = [{ id: "q1", kind: "followup", text: "held" }];
    h.inFlight.add("s1");
    await h.flow.autoSend(target, "end_turn");
    expect(h.ports.startSend).not.toHaveBeenCalled();
    expect(h.ports.unqueue).not.toHaveBeenCalled();
    expect(h.state.queued).toHaveLength(1);
  });

  it("clears the local row when unqueue reports removed:false", async () => {
    const h = harness({ unqueue: vi.fn(async () => ({ removed: false })) });
    h.state.queued = [{ id: "q1", kind: "followup", text: "held" }];
    const result = await h.flow.unqueue(target, "q1");
    expect(result).toEqual({ removed: false });
    expect(h.state.queued).toEqual([]);
    expect(h.ports.setError).not.toHaveBeenCalled();
  });

  it("send-now unqueues, cancels, waits for idle, then starts the prompt", async () => {
    const h = harness();
    h.state.turn = "running";
    h.state.queued = [{ id: "q1", kind: "followup", text: "do this now" }];
    await h.flow.sendNow(target, "q1");
    expect(h.ports.unqueue).toHaveBeenCalledWith(target, "q1");
    expect(h.calls).toEqual(["cancel", "waitIdle", "send:do this now"]);
    expect(h.state.queued).toEqual([]);
    // The mark is released once the prompt started, so that turn's own
    // settlement is free to offer the queue its next message.
    expect(h.inFlight.size).toBe(0);
  });

  it("send-now while idle just unqueues and starts the prompt", async () => {
    const h = harness();
    h.state.queued = [{ id: "q1", kind: "steer", text: "now" }];
    await h.flow.sendNow(target, "q1");
    expect(h.ports.cancel).not.toHaveBeenCalled();
    expect(h.ports.waitIdle).not.toHaveBeenCalled();
    expect(h.calls).toEqual(["send:now"]);
  });

  it("restores the draft when starting the prompt fails after removal", async () => {
    const h = harness({
      startSend: vi.fn(async () => {
        throw new Error("prompt failed");
      }),
    });
    h.state.queued = [{ id: "q1", kind: "followup", text: "keep me" }];
    await h.flow.sendNow(target, "q1");
    expect(h.state.queued).toEqual([]);
    expect(h.ports.setDraft).toHaveBeenCalledWith("keep me");
    expect(h.ports.setError).toHaveBeenCalledWith("prompt failed");
    expect(h.inFlight.size).toBe(0);
  });

  it("restores the draft when the start is refused without throwing", async () => {
    const h = harness({ startSend: vi.fn(async () => false) });
    h.state.queued = [{ id: "q1", kind: "followup", text: "keep me too" }];
    await h.flow.sendNow(target, "q1");
    expect(h.state.queued).toEqual([]);
    expect(h.ports.setDraft).toHaveBeenCalledWith("keep me too");
    expect(h.ports.setError).not.toHaveBeenCalled();
  });

  it("restores the draft when the cancelled turn never settles", async () => {
    const h = harness({
      waitIdle: vi.fn(async () => {
        throw new Error("the running turn did not stop in time");
      }),
    });
    h.state.turn = "running";
    h.state.queued = [{ id: "q1", kind: "followup", text: "keep me as well" }];
    await h.flow.sendNow(target, "q1");
    expect(h.ports.startSend).not.toHaveBeenCalled();
    expect(h.ports.setDraft).toHaveBeenCalledWith("keep me as well");
    expect(h.ports.setError).toHaveBeenCalledWith("the running turn did not stop in time");
    expect(h.inFlight.size).toBe(0);
  });

  it("serialises send-now against an auto-send that is already mid-flight", async () => {
    // The offer holds the lock and is awaiting its unqueue when the user
    // clicks Send now. Without the lock both flows would start a prompt.
    let releaseUnqueue = () => {};
    let enteredUnqueue = () => {};
    const gate = new Promise<void>((resolve) => {
      releaseUnqueue = resolve;
    });
    const entered = new Promise<void>((resolve) => {
      enteredUnqueue = resolve;
    });
    const h = harness({
      unqueue: vi.fn(async () => {
        enteredUnqueue();
        await gate;
        return { removed: true };
      }),
    });
    h.state.queued = [
      { id: "q1", kind: "followup", text: "oldest" },
      { id: "q2", kind: "followup", text: "now" },
    ];
    const offered = h.flow.autoSend(target, "end_turn");
    await entered;
    const now = h.flow.sendNow(target, "q2");
    releaseUnqueue();
    await Promise.all([offered, now]);
    // The offer started "oldest"; send-now then interrupted that turn and
    // started "now". One prompt at a time, each exactly once.
    expect(h.calls).toEqual(["send:oldest", "cancel", "waitIdle", "send:now"]);
    expect(h.state.queued).toEqual([]);
    expect(h.inFlight.size).toBe(0);
  });

  it("lets a send-now that begins first win, and sends the rest after its turn", async () => {
    const h = harness();
    h.state.queued = [
      { id: "q1", kind: "followup", text: "oldest" },
      { id: "q2", kind: "followup", text: "now" },
    ];
    // The user's explicit choice is made before the offer takes the lock:
    // the offer stands down instead of racing it.
    const offered = h.flow.autoSend(target, "end_turn");
    const now = h.flow.sendNow(target, "q2");
    await Promise.all([offered, now]);
    expect(h.calls).toEqual(["send:now"]);
    expect(h.state.queued).toEqual([{ id: "q1", kind: "followup", text: "oldest" }]);

    // The send-now turn settles normally: every settled turn is offered, so
    // the rest still drains.
    h.state.turn = "idle";
    await h.flow.autoSend(target, "end_turn");
    expect(h.calls).toEqual(["send:now", "send:oldest"]);
    expect(h.state.queued).toEqual([]);
  });

  it("moves the kind, or clears the row when the entry already slipped out", async () => {
    const h = harness();
    h.state.queued = [{ id: "q1", kind: "followup", text: "held" }];
    await h.flow.setQueuedKind(target, "q1", "steer");
    expect(h.state.queued[0]?.kind).toBe("steer");

    h.ports.moveQueued = vi.fn(async () => ({ moved: false }));
    await h.flow.setQueuedKind(target, "q1", "followup");
    expect(h.state.queued).toEqual([]);
  });
});
