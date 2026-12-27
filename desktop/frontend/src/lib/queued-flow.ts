import type { QueuedKind, QueuedResult, MoveQueuedResult, UnqueueResult } from "../types/session";
import type { QueuedMessage } from "./conversation/reducer";
import { errorText } from "./errors";

// The queued-message flow, kept free of React so the races are unit-testable.
// The workbench injects the ports: the bridge RPCs, the reducer dispatch, the
// prompt start, and the idle wait. Every function here reads the conversation
// through `getState()` at call time, never from a render closure — an awaited
// RPC resolves before React has re-rendered, so a captured `turn` would be
// stale.

export interface QueueTarget {
  workspaceId: string;
  sessionId: string;
}

export interface QueueSnapshot {
  turn: "idle" | "running";
  queued: QueuedMessage[];
}

export interface QueuedFlowPorts {
  /** The conversation snapshot for one session, read fresh on every call. */
  getState: (sessionId: string) => QueueSnapshot;
  steer: (target: QueueTarget, text: string) => Promise<QueuedResult>;
  followUp: (target: QueueTarget, text: string) => Promise<QueuedResult>;
  moveQueued: (target: QueueTarget, id: string, kind: QueuedKind) => Promise<MoveQueuedResult>;
  unqueue: (target: QueueTarget, id: string) => Promise<UnqueueResult>;
  cancel: (target: QueueTarget) => Promise<void>;
  /** Starts text as an ordinary prompt and resolves as soon as the turn is
   *  running, false when it could not start (another turn is running). The
   *  port never waits for the turn to settle: the workbench reports every
   *  settlement back through autoSend, whichever flow started the turn. */
  startSend: (target: QueueTarget, text: string) => Promise<boolean>;
  /** Resolves once the session's turn is idle (immediately if already idle). */
  waitIdle: (sessionId: string) => Promise<void>;
  queuedAdd: (sessionId: string, entry: QueuedMessage) => void;
  queuedRemove: (sessionId: string, id: string) => void;
  queuedKind: (sessionId: string, id: string, kind: QueuedKind) => void;
  setDraft: (text: string) => void;
  setError: (message: string) => void;
  /** True while a send-now is in flight for the session (suppresses auto-send). */
  isSendNowInFlight: (sessionId: string) => boolean;
  /** Marks the send-now scope; the returned function clears it. */
  beginSendNow: (sessionId: string) => () => void;
}

/** Only a normal completion drains the queue; a stop or a refusal leaves it. */
export function isAutoSendStopReason(stopReason: string): boolean {
  return stopReason === "end_turn";
}

export function createQueuedFlow(ports: QueuedFlowPorts) {
  // One flow at a time may take a row off the queue and start a prompt. The
  // lock is held only across that sequence, never while a turn runs, so a
  // send-now can still interrupt a turn another flow started. An in-flight
  // flag alone cannot do this: two flows can each pass the flag, each
  // unqueue, and each start a prompt — the second is refused by the server
  // and corrupts the turn state.
  const held = new Map<string, Promise<void>>();
  async function exclusive<T>(sessionId: string, section: () => Promise<T>): Promise<T> {
    const previous = held.get(sessionId) ?? Promise.resolve();
    let release = () => {};
    const mine = new Promise<void>((resolve) => {
      release = resolve;
    });
    held.set(
      sessionId,
      previous.then(() => mine),
    );
    await previous;
    try {
      return await section();
    } finally {
      release();
    }
  }

  async function queue(text: string, kind: QueuedKind, target: QueueTarget): Promise<boolean> {
    const trimmed = text.trim();
    if (!trimmed) return false;
    const state = ports.getState(target.sessionId);
    if (state.turn !== "running") {
      if (kind === "steer") {
        ports.setError("no turn is running — nothing to steer");
      }
      return false;
    }
    ports.setError("");
    try {
      const result = kind === "steer" ? await ports.steer(target, trimmed) : await ports.followUp(target, trimmed);
      if (result.queuedId) {
        ports.queuedAdd(target.sessionId, { id: result.queuedId, kind, text: trimmed });
      }
      return true;
    } catch (e) {
      // The server refused (a turn that just finished, a full queue). The
      // composer still holds the draft, so the text is not lost.
      ports.setError(errorText(e));
      return false;
    }
  }

  async function unqueue(target: QueueTarget, id: string): Promise<UnqueueResult | null> {
    try {
      const result = await ports.unqueue(target, id);
      // Always clear the local row: removed:false means the entry slipped out
      // from under us, and keeping it would list a message the server no
      // longer holds.
      ports.queuedRemove(target.sessionId, id);
      return result;
    } catch (e) {
      ports.setError(errorText(e));
      return null;
    }
  }

  async function setQueuedKind(target: QueueTarget, id: string, kind: QueuedKind): Promise<void> {
    try {
      const result = await ports.moveQueued(target, id, kind);
      // moved:false means the agent already took the entry; its echo follows
      // (or nothing does) — either way the local row is settled. A full
      // target is not moved:false: the server refuses it with a busy error,
      // so the row stays.
      if (result.moved) ports.queuedKind(target.sessionId, id, kind);
      else ports.queuedRemove(target.sessionId, id);
    } catch (e) {
      ports.setError(errorText(e));
    }
  }

  // Starts one prompt for a caller that holds the lock. The send port reports
  // a refused start without throwing (it has already surfaced the error); the
  // entry is off the queue by then, so its text goes back to the composer.
  async function startPrompt(target: QueueTarget, text: string): Promise<void> {
    if (!(await ports.startSend(target, text))) ports.setDraft(text);
  }

  async function sendNow(target: QueueTarget, id: string): Promise<void> {
    // The in-flight mark keeps a naturally ending turn from auto-sending while
    // this flow is between its steps; the lock serialises it against any flow
    // that already got past that check.
    const endSendNow = ports.beginSendNow(target.sessionId);
    let text: string | null = null;
    try {
      await exclusive(target.sessionId, async () => {
        const entry = ports.getState(target.sessionId).queued.find((candidate) => candidate.id === id);
        // No local row, nothing to send. Unqueue alone would still cancel the
        // running turn — for a message this client can no longer show.
        if (!entry) return;
        const removed = await unqueue(target, id);
        // removed:false: the agent already took the entry and its echo
        // follows. Sending the text again would deliver it twice.
        if (!removed?.removed) return;
        text = entry.text;
        if (ports.getState(target.sessionId).turn === "running") await ports.cancel(target);
      });
      if (text === null) return;
      // Waited outside the lock: the cancelled turn can take a while to
      // settle, and nothing may start a prompt meanwhile anyway (the mark
      // holds auto-send off, the lock holds other send-nows).
      if (ports.getState(target.sessionId).turn === "running") await ports.waitIdle(target.sessionId);
      const prompt = text;
      await exclusive(target.sessionId, () => startPrompt(target, prompt));
    } catch (e) {
      // The entry is already off the queue; put its text back in the composer
      // so a failed interrupt never loses what the user wrote.
      if (text !== null) ports.setDraft(text);
      ports.setError(errorText(e));
    } finally {
      // Cleared once this flow's prompt has started (or given up): the turn it
      // started must be free to auto-send the rest when it settles.
      endSendNow();
    }
  }

  /**
   * Offers the queue one prompt after a turn settled normally: the oldest
   * entry becomes the next prompt. The workbench calls it for every settled
   * turn, whichever flow started it, so a long queue drains one message per
   * turn with no loop to cap — a turn that is already running again simply
   * leaves the rest for that turn's own settlement.
   *
   * A stop or a refusal leaves the queue untouched: the user stopped on
   * purpose, and the rows stay listed until they act. A send-now in flight
   * suppresses the offer because its own prompt is about to start.
   *
   * `stopReason` is passed explicitly: the dispatch that recorded it has not
   * necessarily re-rendered yet.
   */
  async function autoSend(target: QueueTarget, stopReason: string): Promise<void> {
    if (!isAutoSendStopReason(stopReason)) return;
    if (ports.isSendNowInFlight(target.sessionId)) return;
    await exclusive(target.sessionId, async () => {
      // Re-checked under the lock: a send-now may have begun while this call
      // waited for one.
      if (ports.isSendNowInFlight(target.sessionId)) return;
      const state = ports.getState(target.sessionId);
      if (state.turn === "running") return;
      for (const entry of [...state.queued]) {
        const removed = await unqueue(target, entry.id);
        if (!removed) return; // RPC error: stop here, the banner explains.
        if (!removed.removed) continue; // already taken; its echo settles the row
        await startPrompt(target, entry.text);
        return;
      }
    });
  }

  return {
    followUp: (target: QueueTarget, text: string) => queue(text, "followup", target),
    steer: (target: QueueTarget, text: string) => queue(text, "steer", target),
    setQueuedKind,
    unqueue,
    sendNow,
    autoSend,
  };
}

export type QueuedFlow = ReturnType<typeof createQueuedFlow>;
