import { describe, expect, it } from "vitest";
import { errorText } from "./errors";

describe("errorText", () => {
  it("strips the ACP RPC envelope, keeping the server's message", () => {
    expect(errorText(new Error("session/prompt: rpc error -32602: usage: /workflow list | /workflow run <name>"))).toBe(
      "usage: /workflow list | /workflow run <name>",
    );
    expect(errorText(new Error("session/new: rpc error -32000: unknown provider"))).toBe("unknown provider");
  });

  it("keeps plain bridge and non-Error values readable", () => {
    expect(errorText(new Error("sidecar exited"))).toBe("sidecar exited");
    expect(errorText("plain string")).toBe("plain string");
  });
});
