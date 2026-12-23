import { describe, expect, it } from "vitest";
import { compactionSummary, toolLabel, toolSummary, type ToolSummaryItem } from "./transcript-summary";

function tool(overrides: Partial<ToolSummaryItem> = {}): ToolSummaryItem {
  return { title: "", content: [], ...overrides };
}

function textContent(text: string) {
  return [{ type: "content", content: { type: "text", text } }];
}

describe("toolLabel", () => {
  it("prefers the ACP tool name when present", () => {
    expect(toolLabel(tool({ name: "read", title: "read: {\"filePath\":\"/a/b.go\"}" }))).toBe("read");
  });

  it("falls back to the name read from the title", () => {
    expect(toolLabel(tool({ title: "bash: go test" }))).toBe("bash");
  });

  it("falls back to \"tool\" when neither yields a name", () => {
    expect(toolLabel(tool({ title: "" }))).toBe("tool");
    expect(toolLabel(tool({ title: "   " }))).toBe("tool");
  });
});

describe("toolSummary: read", () => {
  it("shows the path and the result's line count", () => {
    const item = tool({
      name: "read",
      rawInput: { filePath: "/repo/a.ts" },
      content: textContent("one\ntwo\nthree"),
    });
    expect(toolSummary(item)).toBe("/repo/a.ts · 3 lines");
  });

  it("does not count a trailing newline as an extra line", () => {
    const item = tool({
      name: "read",
      rawInput: { filePath: "/repo/a.ts" },
      content: textContent("one\ntwo\n"),
    });
    expect(toolSummary(item)).toBe("/repo/a.ts · 2 lines");
  });

  it("shows the requested line range from limit while no result is present", () => {
    const item = tool({ name: "read", rawInput: { filePath: "/repo/a.ts", offset: 12, limit: 20 } });
    expect(toolSummary(item)).toBe("/repo/a.ts · lines 12–31");
  });

  it("starts the range at line 1 when only limit is given", () => {
    const item = tool({ name: "read", rawInput: { filePath: "/repo/a.ts", limit: 5 } });
    expect(toolSummary(item)).toBe("/repo/a.ts · lines 1–5");
  });

  it("shows just the path when no offset/limit args are present", () => {
    expect(toolSummary(tool({ name: "read", rawInput: { filePath: "/repo/a.ts" } }))).toBe("/repo/a.ts");
  });

  it("accepts snake_case args and a JSON-string rawInput", () => {
    const item = tool({
      name: "read",
      rawInput: JSON.stringify({ file_path: "/repo/a.ts", offset: 3, limit: 2 }),
    });
    expect(toolSummary(item)).toBe("/repo/a.ts · lines 3–4");
  });
});

describe("toolSummary: write", () => {
  it("counts the lines of the content arg", () => {
    const item = tool({ name: "write", rawInput: { filePath: "/repo/b.ts", content: "a\nb\nc" } });
    expect(toolSummary(item)).toBe("/repo/b.ts · 3 lines");
  });

  it("ignores a trailing newline in the content arg", () => {
    const item = tool({ name: "write", rawInput: { filePath: "/repo/b.ts", content: "a\nb\n" } });
    expect(toolSummary(item)).toBe("/repo/b.ts · 2 lines");
  });
});

describe("toolSummary: edit and friends", () => {
  it.each(["edit", "append", "patch", "replace"])("%s shows just the path", (name) => {
    expect(toolSummary(tool({ name, rawInput: { filePath: "/repo/a.ts" } }))).toBe("/repo/a.ts");
  });
});

describe("toolSummary: shells", () => {
  it.each(["bash", "shell", "powershell", "terminal"])("%s shows the command's first line", (name) => {
    const item = tool({ name, rawInput: { command: "go test ./...\ngo vet ./..." } });
    expect(toolSummary(item)).toBe("go test ./...");
  });

  it("collapses whitespace and truncates long commands to 80 chars", () => {
    const long = `go   test ${"x".repeat(120)}`;
    const summary = toolSummary(tool({ name: "bash", rawInput: { command: long } })) ?? "";
    expect(summary.startsWith("go test ")).toBe(true);
    expect(summary).not.toMatch(/\s{2}/);
    expect(summary.endsWith("…")).toBe(true);
    expect(summary.length).toBeLessThanOrEqual(80);
  });
});

describe("toolSummary: search", () => {
  it("grep shows the pattern and the path when present", () => {
    expect(toolSummary(tool({ name: "grep", rawInput: { pattern: "TODO", path: "/repo" } }))).toBe("TODO in /repo");
  });

  it("grep shows just the pattern without a path", () => {
    expect(toolSummary(tool({ name: "grep", rawInput: { pattern: "TODO" } }))).toBe("TODO");
  });

  it("glob shows the pattern", () => {
    expect(toolSummary(tool({ name: "glob", rawInput: { pattern: "**/*.ts" } }))).toBe("**/*.ts");
  });
});

describe("toolSummary: paths", () => {
  it.each(["ls", "find", "file_info"])("%s shows the path, defaulting to .", (name) => {
    expect(toolSummary(tool({ name, rawInput: { path: "/repo" } }))).toBe("/repo");
    expect(toolSummary(tool({ name, rawInput: {} }))).toBe(".");
  });

  it.each(["delete", "rmdir"])("%s shows the path", (name) => {
    expect(toolSummary(tool({ name, rawInput: { path: "/repo/old" } }))).toBe("/repo/old");
  });
});

describe("toolSummary: copy and move", () => {
  it.each(["copy", "move"])("%s shows from → to when both are present", (name) => {
    expect(toolSummary(tool({ name, rawInput: { path: "/a", to: "/b" } }))).toBe("/a → /b");
  });

  it("shows the one path when only one is present", () => {
    expect(toolSummary(tool({ name: "copy", rawInput: { path: "/a" } }))).toBe("/a");
    expect(toolSummary(tool({ name: "move", rawInput: { to: "/b" } }))).toBe("/b");
  });
});

describe("toolSummary: network and delegation", () => {
  it.each(["webfetch", "http"])("%s shows the url", (name) => {
    expect(toolSummary(tool({ name, rawInput: { url: "https://example.com" } }))).toBe("https://example.com");
  });

  it("delegate shows role — description, or either alone", () => {
    expect(
      toolSummary(tool({ name: "delegate", rawInput: { role: "developer", description: "fix the bug" } })),
    ).toBe("developer — fix the bug");
    expect(toolSummary(tool({ name: "delegate", rawInput: { role: "developer" } }))).toBe("developer");
    expect(toolSummary(tool({ name: "delegate", rawInput: { description: "fix the bug" } }))).toBe("fix the bug");
  });

  it("skill shows the name when present", () => {
    expect(toolSummary(tool({ name: "skill", rawInput: { name: "bleat" } }))).toBe("bleat");
  });

  it("mcp shows server: tool when both are present", () => {
    expect(toolSummary(tool({ name: "mcp", rawInput: { server: "github", tool: "list_issues" } }))).toBe(
      "github: list_issues",
    );
  });
});

describe("toolSummary: fallback for unknown tools", () => {
  it("renders up to two scalar rawInput entries as key value", () => {
    const item = tool({
      name: "memory_search",
      rawInput: { query: "billing outage", limit: 5, nested: { a: 1 } },
    });
    expect(toolSummary(item)).toBe("query billing outage · limit 5");
  });

  it("skips values that look like JSON", () => {
    const item = tool({ name: "mystery", rawInput: { payload: '{"a":1}', note: "ok" } });
    expect(toolSummary(item)).toBe("note ok");
  });

  it("falls back to the title with a leading label: prefix stripped", () => {
    expect(toolSummary(tool({ title: "bash: go test" }))).toBe("go test");
  });

  it("returns undefined when the title is only the label", () => {
    expect(toolSummary(tool({ title: "bash" }))).toBeUndefined();
  });

  it("returns undefined when the title is raw JSON", () => {
    expect(toolSummary(tool({ title: 'read: {"filePath":"/a/b.go","offset":12}' }))).toBeUndefined();
    expect(toolSummary(tool({ title: '{"filePath":"/a/b.go"}' }))).toBeUndefined();
  });

  it("returns undefined when nothing is derivable", () => {
    expect(toolSummary(tool({ title: "" }))).toBeUndefined();
  });

  it("truncates long summaries to about 100 chars", () => {
    const item = tool({ name: "delegate", rawInput: { role: "r", description: "d".repeat(200) } });
    const summary = toolSummary(item) ?? "";
    expect(summary.length).toBeLessThanOrEqual(100);
    expect(summary.endsWith("…")).toBe(true);
  });
});

describe("compactionSummary", () => {
  it("counts one part", () => {
    expect(compactionSummary({ summary: ["only"] })).toBe("1 part");
  });

  it("pluralizes several parts", () => {
    expect(compactionSummary({ summary: ["a", "b", "c"] })).toBe("3 parts");
  });

  it("is undefined with no parts", () => {
    expect(compactionSummary({ summary: [] })).toBeUndefined();
  });
});
