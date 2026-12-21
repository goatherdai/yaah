import { describe, expect, it } from "vitest";
import { NO_SESSION_PLACEHOLDER, PROMPT_PLACEHOLDER, promptPlaceholder, sendAction } from "./composer";

describe("composer prompt rules", () => {
  it("puts the keyboard hints in the placeholder and keeps a no-session one", () => {
    expect(PROMPT_PLACEHOLDER).toBe("Enter to send · Shift+Enter for a new line · : for commands");
    expect(promptPlaceholder(true)).toBe(PROMPT_PLACEHOLDER);
    expect(promptPlaceholder(false)).toBe(NO_SESSION_PLACEHOLDER);
  });

  it("offers Stop only while a turn runs with an empty draft", () => {
    expect(sendAction({ hasSession: true, busy: true, draft: "" })).toBe("stop");
    // Whitespace is not a draft.
    expect(sendAction({ hasSession: true, busy: true, draft: "  \n " })).toBe("stop");
    expect(sendAction({ hasSession: true, busy: true, draft: "also check the docs" })).toBe("queue");
  });

  it("sends an ordinary prompt when idle, and disables an empty one", () => {
    expect(sendAction({ hasSession: true, busy: false, draft: "hello" })).toBe("send");
    expect(sendAction({ hasSession: true, busy: false, draft: "" })).toBe("disabled");
    expect(sendAction({ hasSession: false, busy: false, draft: "hello" })).toBe("disabled");
    expect(sendAction({ hasSession: false, busy: true, draft: "" })).toBe("disabled");
  });
});
