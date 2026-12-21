// The composer's prompt rules, kept pure so they are testable without a
// browser. The desktop queues a typed draft as a follow-up whenever a turn
// is running (the ACP convention most clients follow): the send control
// doubles as Stop only while the draft is empty, so stopping stays reachable
// without discarding what the user typed.

/** The textarea placeholder: the keyboard hints live where the user types. */
export const PROMPT_PLACEHOLDER = "Enter to send · Shift+Enter for a new line · : for commands";

/** Placeholder while no session is open — there is nothing to send to. */
export const NO_SESSION_PLACEHOLDER = "Start a session first";

export function promptPlaceholder(hasSession: boolean): string {
  return hasSession ? PROMPT_PLACEHOLDER : NO_SESSION_PLACEHOLDER;
}

export type SendAction = "stop" | "queue" | "send" | "disabled";

/**
 * What the primary action button does right now.
 *
 * - `stop`     a turn runs and there is no draft: stopping is the only intent
 * - `queue`    a turn runs and a draft exists: Send queues it as a follow-up
 * - `send`     idle with a draft and a session: an ordinary prompt
 * - `disabled` nothing to send
 */
export function sendAction({
  hasSession,
  busy,
  draft,
}: {
  hasSession: boolean;
  busy: boolean;
  draft: string;
}): SendAction {
  if (!hasSession) return "disabled";
  const typed = draft.trim() !== "";
  if (busy) return typed ? "queue" : "stop";
  return typed ? "send" : "disabled";
}
