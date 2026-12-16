import { describe, expect, it } from "vitest";
import { normalizeBrowserUrl } from "./browser-url";

describe("normalizeBrowserUrl", () => {
  it("prefixes bare hosts with https and preserves full URLs", () => {
    expect(normalizeBrowserUrl("example.com")).toBe("https://example.com/");
    expect(normalizeBrowserUrl("https://docs.mistral.ai/x")).toBe("https://docs.mistral.ai/x");
  });

  it("handles localhost with a port", () => {
    expect(normalizeBrowserUrl("localhost:3000/path")).toBe("http://localhost:3000/path");
  });

  it("turns prose into a web search", () => {
    expect(normalizeBrowserUrl("hello world")).toBe("https://duckduckgo.com/?q=hello%20world");
  });

  it("rejects empty input and non-http schemes", () => {
    expect(normalizeBrowserUrl("  ")).toBeNull();
    expect(normalizeBrowserUrl("javascript:alert(1)")).toBeNull();
    expect(normalizeBrowserUrl("file:///etc/passwd")).toBeNull();
  });
});
