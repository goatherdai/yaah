import { describe, expect, it } from "vitest";
import { diffLines } from "./diff";

describe("diffLines", () => {
  it("marks changed lines as removed and added with context preserved", () => {
    const diff = diffLines("a\nb\nc\n", "a\nB\nc\n");
    expect(diff).toEqual([
      { kind: "context", text: "a" },
      { kind: "remove", text: "b" },
      { kind: "add", text: "B" },
      { kind: "context", text: "c" },
    ]);
  });

  it("treats a new file as all additions and handles empty text", () => {
    expect(diffLines(undefined, "one\ntwo")).toEqual([
      { kind: "add", text: "one" },
      { kind: "add", text: "two" },
    ]);
    expect(diffLines(null, "")).toEqual([]);
  });
});
