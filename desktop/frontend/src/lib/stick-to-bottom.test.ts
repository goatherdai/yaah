import { describe, expect, it } from "vitest";
import type { ConversationItem } from "./conversation/reducer";
import { INPUT_GRACE_MS, STICK_THRESHOLD, decideStick, shouldFollow, transcriptSignature } from "./stick-to-bottom";

// The decision the hook asks on every scroll and every batch. A "reader
// takes control" case is a wheel-up: the reader's input is live and the
// measurement is far from the bottom.
const readerInput = { source: "user" as const, recentInput: true, pointerDown: false, sticking: true };

describe("decideStick", () => {
  it("keeps following when the reader's own scroll lands at the bottom", () => {
    expect(decideStick({ ...readerInput, distance: 0 })).toBe("stick");
    expect(decideStick({ ...readerInput, distance: STICK_THRESHOLD })).toBe("stick");
  });

  it("detaches the moment a reader-initiated scroll leaves the threshold", () => {
    // Wheel up mid-stream: control passes to the reader immediately, not after
    // the next chunk decides for them.
    expect(decideStick({ ...readerInput, distance: STICK_THRESHOLD + 1 })).toBe("detach");
    expect(decideStick({ ...readerInput, distance: 900 })).toBe("detach");
  });

  it("re-sticks when the reader scrolls back within the threshold", () => {
    expect(decideStick({ ...readerInput, sticking: false, distance: 10 })).toBe("stick");
    expect(decideStick({ ...readerInput, sticking: false, distance: 900 })).toBe("detach");
  });

  it("never lets a programmatic scroll take the follow away", () => {
    // The hook's own scrollTop assignment, whose event can land after or
    // before the reader's — this is the race the source field exists for.
    expect(
      decideStick({ distance: 0, source: "programmatic", recentInput: false, pointerDown: false, sticking: true }),
    ).toBe("hold");
    expect(
      decideStick({ distance: 900, source: "programmatic", recentInput: false, pointerDown: false, sticking: true }),
    ).toBe("hold");
  });

  it("treats a fresh chunk arriving after the reader's input as the reader's", () => {
    // Reader intent wins over a chunk that lands in the same frame: no
    // measurement happens for the chunk, so the reader's detach stands.
    const afterWheel = decideStick({ ...readerInput, distance: 700 });
    expect(afterWheel).toBe("detach");
    expect(shouldFollow(afterWheel === "stick")).toBe(false);
  });

  it("keeps a detach latched while a pointer is held down", () => {
    expect(decideStick({ distance: 0, source: "user", recentInput: true, pointerDown: true, sticking: false })).toBe(
      "detach",
    );
    // Released and back at the bottom: the next gesture re-sticks.
    expect(decideStick({ distance: 0, source: "user", recentInput: true, pointerDown: false, sticking: false })).toBe(
      "stick",
    );
  });

  it("honours an explicit threshold", () => {
    expect(decideStick({ ...readerInput, distance: 60, threshold: 0 })).toBe("detach");
    expect(decideStick({ ...readerInput, distance: 0, threshold: 0 })).toBe("stick");
  });
});

describe("shouldFollow", () => {
  it("is the follow flag itself", () => {
    expect(shouldFollow(true)).toBe(true);
    expect(shouldFollow(false)).toBe(false);
  });
});

describe("transcriptSignature", () => {
  const assistant = (text: string, thinking = ""): ConversationItem => ({
    kind: "assistant",
    id: "a1",
    text,
    thinking,
  });

  it("changes when the last row grows", () => {
    expect(transcriptSignature([assistant("a")])).not.toBe(transcriptSignature([assistant("ab")]));
    expect(transcriptSignature([assistant("a")])).not.toBe(transcriptSignature([assistant("a", "think")]));
  });

  it("changes when a row is appended", () => {
    const first = transcriptSignature([assistant("a")]);
    expect(transcriptSignature([assistant("a"), { kind: "notice", id: "n1", text: "x" }])).not.toBe(first);
  });

  it("is stable for the same transcript", () => {
    expect(transcriptSignature([assistant("a")])).toBe(transcriptSignature([assistant("a")]));
    expect(transcriptSignature([])).toBe("0::0");
  });

  it("keeps the grace window short enough to feel immediate", () => {
    expect(INPUT_GRACE_MS).toBeGreaterThan(0);
    expect(INPUT_GRACE_MS).toBeLessThanOrEqual(500);
    expect(STICK_THRESHOLD).toBeGreaterThan(0);
  });
});
