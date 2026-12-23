import { describe, expect, it } from "vitest";
import { toolIconFor, toolIconName, toolNameOf } from "./tool-icons";

describe("toolNameOf", () => {
  it("reads the name from a title's prefix before the separator", () => {
    expect(toolNameOf("bash: go test ./...")).toBe("bash");
    expect(toolNameOf("read /repo/a.ts")).toBe("read");
    expect(toolNameOf("memory_search")).toBe("memory_search");
    expect(toolNameOf("  Edit a.ts")).toBe("edit");
  });

  it("returns an empty name when the title has no word to read", () => {
    expect(toolNameOf("")).toBe("");
    expect(toolNameOf("  ")).toBe("");
    expect(toolNameOf("/repo/a.ts")).toBe("");
  });
});

describe("toolIconName", () => {
  it("mirrors the TUI tool table by meaning", () => {
    expect(toolIconName("bash")).toBe("terminal");
    expect(toolIconName("read")).toBe("file-search");
    expect(toolIconName("write")).toBe("file-plus");
    expect(toolIconName("edit")).toBe("file-pen");
    expect(toolIconName("glob")).toBe("list-tree");
    expect(toolIconName("grep")).toBe("search");
    expect(toolIconName("delegate")).toBe("users");
    expect(toolIconName("question")).toBe("help-circle");
    expect(toolIconName("webfetch")).toBe("globe");
    expect(toolIconName("memory_search")).toBe("database");
    expect(toolIconName("skill")).toBe("book-open");
  });

  it("is case-insensitive and falls back to the wrench", () => {
    expect(toolIconName("BASH")).toBe("terminal");
    expect(toolIconName("nonexistent_tool")).toBe("wrench");
    expect(toolIconName("")).toBe("wrench");
  });

  it("gives different tools different icons", () => {
    const icons = ["bash", "read", "write", "edit", "glob", "grep"].map(toolIconName);
    expect(new Set(icons).size).toBe(icons.length);
  });
});

describe("toolIconFor", () => {
  it("prefers the ACP tool name over the title and the kind", () => {
    expect(toolIconFor({ kind: "tool", name: "read", title: "bash: go test", toolKind: "execute" })).toBe(
      "file-search",
    );
    expect(toolIconFor({ kind: "tool", name: "grep", title: "read /repo/a.ts", toolKind: "execute" })).toBe("search");
  });

  it("ignores an empty or unknown name and falls back to the title", () => {
    expect(toolIconFor({ kind: "tool", name: "  ", title: "grep: TODO", toolKind: "execute" })).toBe("search");
    expect(toolIconFor({ kind: "tool", name: "some_mcp_tool", title: "bash: ls", toolKind: "read" })).toBe(
      "terminal",
    );
  });

  it("prefers the title's tool name", () => {
    expect(toolIconFor({ kind: "tool", title: "grep: TODO", toolKind: "execute" })).toBe("search");
  });

  it("falls back to the ACP tool kind for a name it does not know", () => {
    expect(toolIconFor({ kind: "tool", title: "some_mcp_tool", toolKind: "read" })).toBe("file-search");
    expect(toolIconFor({ kind: "tool", title: "some_mcp_tool", toolKind: "execute" })).toBe("terminal");
  });

  it("falls back to the wrench with neither a known name nor a kind", () => {
    expect(toolIconFor({ kind: "tool", title: "some_mcp_tool" })).toBe("wrench");
    expect(toolIconFor({ kind: "tool", title: "some_mcp_tool", toolKind: "mystery" })).toBe("wrench");
  });

  it("returns the wrench for a non-tool item", () => {
    expect(toolIconFor({ kind: "assistant" })).toBe("wrench");
  });
});
