import { describe, expect, it } from "vitest";
import type { AssistantItem, ConversationItem, ToolItem } from "./conversation/reducer";
import { assistantActivity, cardDescriptor, cardSummary, compactionSummary, toolLabel } from "./transcript-summary";

function tool(overrides: Partial<ToolItem> = {}): ToolItem {
  return {
    kind: "tool",
    id: "t1",
    toolCallId: "tc1",
    title: "",
    status: "completed",
    content: [],
    locations: [],
    ...overrides,
  };
}

function assistant(overrides: Partial<AssistantItem> = {}): AssistantItem {
  return { kind: "assistant", id: "a1", text: "", thinking: "", ...overrides };
}

function textContent(text: string): unknown[] {
  return [{ type: "content", content: { type: "text", text } }];
}

interface DescriptorCase {
  name: string;
  rawInput?: unknown;
  title?: string;
  content?: unknown[];
  running?: string;
  completed?: string;
  activity: string;
}

const toolCases: DescriptorCase[] = [
  {
    name: "read",
    rawInput: { filePath: "/repo/a.ts" },
    running: "reading /repo/a.ts",
    completed: "read /repo/a.ts",
    activity: "Reading a file",
  },
  {
    name: "write",
    rawInput: { filePath: "/repo/b.ts", content: "a\nb\nc" },
    running: "writing /repo/b.ts",
    completed: "wrote /repo/b.ts · 3 lines",
    activity: "Writing a file",
  },
  ...["edit", "append", "patch", "replace"].map((name) => ({
    name,
    rawInput: { filePath: "/repo/a.ts" },
    running: `editing /repo/a.ts`,
    completed: `edited /repo/a.ts`,
    activity: "Editing a file",
  })),
  ...["bash", "shell", "powershell", "terminal"].map((name) => ({
    name,
    rawInput: { command: "go test ./...\ngo vet ./..." },
    running: "running go test ./...",
    completed: "ran go test ./...",
    activity: "Running a command",
  })),
  {
    name: "grep",
    rawInput: { pattern: "TODO", path: "/repo" },
    running: "searching TODO in /repo",
    completed: "searched TODO in /repo",
    activity: "Searching",
  },
  {
    name: "glob",
    rawInput: { pattern: "**/*.ts" },
    running: "searching **/*.ts",
    completed: "searched **/*.ts",
    activity: "Searching",
  },
  ...["ls", "find", "file_info"].map((name) => ({
    name,
    rawInput: { path: "/repo" },
    running: "listing /repo",
    completed: "listed /repo",
    activity: "Listing files",
  })),
  ...["delete", "rmdir"].map((name) => ({
    name,
    rawInput: { path: "/repo/old" },
    running: "deleting /repo/old",
    completed: "deleted /repo/old",
    activity: "Deleting",
  })),
  {
    name: "copy",
    rawInput: { path: "/a", to: "/b" },
    running: "copying /a → /b",
    completed: "copied /a → /b",
    activity: "Moving files",
  },
  {
    name: "move",
    rawInput: { path: "/a", to: "/b" },
    running: "moving /a → /b",
    completed: "moved /a → /b",
    activity: "Moving files",
  },
  ...["webfetch", "http"].map((name) => ({
    name,
    rawInput: { url: "https://example.com" },
    running: "fetching https://example.com",
    completed: "fetched https://example.com",
    activity: "Fetching",
  })),
  {
    name: "delegate",
    rawInput: { role: "developer", description: "fix the bug" },
    running: "delegating developer — fix the bug",
    completed: "delegated developer — fix the bug",
    activity: "Delegating",
  },
  {
    name: "skill",
    rawInput: { name: "bleat" },
    running: "loading skill bleat",
    completed: "loaded skill bleat",
    activity: "Loading a skill",
  },
  {
    name: "mcp",
    rawInput: { server: "github", tool: "list_issues" },
    running: "calling github: list_issues",
    completed: "called github: list_issues",
    activity: "Calling a tool",
  },
  {
    name: "go_test",
    rawInput: { packages: "./internal/..." },
    running: "running tests ./internal/...",
    completed: "ran tests ./internal/...",
    activity: "Running tests",
  },
  {
    name: "memory_search",
    rawInput: { query: "billing outage", limit: 5, nested: { a: 1 } },
    running: "running memory_search · query billing outage · limit 5",
    completed: "query billing outage · limit 5",
    activity: "Running memory_search",
  },
];

describe("toolLabel", () => {
  it("prefers the ACP tool name when present", () => {
    expect(toolLabel(tool({ name: "read", title: 'read: {"filePath":"/a/b.go"}' }))).toBe("read");
  });

  it("falls back to the name read from the title", () => {
    expect(toolLabel(tool({ title: "bash: go test" }))).toBe("bash");
  });

  it('falls back to "tool" when neither yields a name', () => {
    expect(toolLabel(tool({ title: "" }))).toBe("tool");
    expect(toolLabel(tool({ title: "   " }))).toBe("tool");
  });
});

describe("cardDescriptor tool table", () => {
  it.each(toolCases)("$name derives running, completed, and activity wording", (testCase) => {
    const descriptor = cardDescriptor(
      tool({
        name: testCase.name,
        title: testCase.title ?? testCase.name,
        rawInput: testCase.rawInput,
        content: testCase.content ?? [],
      }),
    );
    expect(descriptor?.title).toBe(testCase.name);
    expect(descriptor?.runningSummary).toBe(testCase.running);
    expect(descriptor?.completedSummary).toBe(testCase.completed);
    expect(descriptor?.activity).toBe(testCase.activity);
  });
});

describe("cardDescriptor: read results and ranges", () => {
  it("counts the first result text block's lines", () => {
    const descriptor = cardDescriptor(
      tool({
        name: "read",
        rawInput: { filePath: "/repo/a.ts" },
        content: textContent("one\ntwo\nthree"),
      }),
    );
    expect(descriptor?.runningSummary).toBe("reading /repo/a.ts");
    expect(descriptor?.completedSummary).toBe("read /repo/a.ts · 3 lines");
  });

  it("does not count a trailing newline as an extra result line", () => {
    const descriptor = cardDescriptor(
      tool({ name: "read", rawInput: { filePath: "/repo/a.ts" }, content: textContent("one\ntwo\n") }),
    );
    expect(descriptor?.completedSummary).toBe("read /repo/a.ts · 2 lines");
  });

  it("shows the requested range while no result text is present", () => {
    const descriptor = cardDescriptor(
      tool({ name: "read", rawInput: { filePath: "/repo/a.ts", offset: 12, limit: 20 } }),
    );
    expect(descriptor?.runningSummary).toBe("reading /repo/a.ts · lines 12–31");
    expect(descriptor?.completedSummary).toBe("read /repo/a.ts · lines 12–31");
  });

  it("starts the range at line 1 when only limit is given", () => {
    const descriptor = cardDescriptor(tool({ name: "read", rawInput: { filePath: "/repo/a.ts", limit: 5 } }));
    expect(descriptor?.runningSummary).toBe("reading /repo/a.ts · lines 1–5");
    expect(descriptor?.completedSummary).toBe("read /repo/a.ts · lines 1–5");
  });

  it("prefers result lines over the requested range", () => {
    const descriptor = cardDescriptor(
      tool({
        name: "read",
        rawInput: { filePath: "/repo/a.ts", offset: 12, limit: 20 },
        content: textContent("one\ntwo"),
      }),
    );
    expect(descriptor?.runningSummary).toBe("reading /repo/a.ts");
    expect(descriptor?.completedSummary).toBe("read /repo/a.ts · 2 lines");
  });

  it("accepts snake_case args and a JSON-string rawInput", () => {
    const descriptor = cardDescriptor(
      tool({
        name: "read",
        rawInput: JSON.stringify({ file_path: "/repo/a.ts", offset: 3, limit: 2 }),
      }),
    );
    expect(descriptor?.runningSummary).toBe("reading /repo/a.ts · lines 3–4");
    expect(descriptor?.completedSummary).toBe("read /repo/a.ts · lines 3–4");
  });
});

describe("cardDescriptor: additional tool rules", () => {
  it("ignores a trailing newline in a write content arg", () => {
    const descriptor = cardDescriptor(tool({ name: "write", rawInput: { filePath: "/repo/b.ts", content: "a\nb\n" } }));
    expect(descriptor?.runningSummary).toBe("writing /repo/b.ts");
    expect(descriptor?.completedSummary).toBe("wrote /repo/b.ts · 2 lines");
  });

  it("collapses command whitespace and clips the command to 80 chars", () => {
    const long = `go   test ${"x".repeat(120)}`;
    const descriptor = cardDescriptor(tool({ name: "bash", rawInput: { command: long } }));
    expect(descriptor?.runningSummary?.startsWith("running go test ")).toBe(true);
    expect(descriptor?.runningSummary).not.toMatch(/\s{2}/);
    expect(descriptor?.completedSummary?.endsWith("…")).toBe(true);
    expect(descriptor?.completedSummary?.length).toBeLessThanOrEqual(84);
  });

  it("omits a grep path when none was supplied", () => {
    const descriptor = cardDescriptor(tool({ name: "grep", rawInput: { pattern: "TODO" } }));
    expect(descriptor?.runningSummary).toBe("searching TODO");
    expect(descriptor?.completedSummary).toBe("searched TODO");
  });

  it("defaults listing paths to the current directory", () => {
    const descriptor = cardDescriptor(tool({ name: "ls", rawInput: {} }));
    expect(descriptor?.runningSummary).toBe("listing .");
    expect(descriptor?.completedSummary).toBe("listed .");
  });

  it("keeps the one-sided copy and move forms", () => {
    expect(cardDescriptor(tool({ name: "copy", rawInput: { path: "/a" } }))?.runningSummary).toBe("copying /a");
    expect(cardDescriptor(tool({ name: "move", rawInput: { to: "/b" } }))?.completedSummary).toBe("moved /b");
  });

  it("keeps either delegate field when the other is absent", () => {
    expect(cardDescriptor(tool({ name: "delegate", rawInput: { role: "developer" } }))?.runningSummary).toBe(
      "delegating developer",
    );
    expect(cardDescriptor(tool({ name: "delegate", rawInput: { description: "fix the bug" } }))?.completedSummary).toBe(
      "delegated fix the bug",
    );
  });

  it("runs tests without a package suffix when packages is absent", () => {
    const descriptor = cardDescriptor(tool({ name: "go_test", rawInput: {} }));
    expect(descriptor?.runningSummary).toBe("running tests");
    expect(descriptor?.completedSummary).toBe("ran tests");
  });
});

describe("cardDescriptor: missing args and fallbacks", () => {
  it.each([
    "read",
    "write",
    "edit",
    "append",
    "patch",
    "replace",
    "bash",
    "shell",
    "powershell",
    "terminal",
    "grep",
    "glob",
    "ls",
    "find",
    "file_info",
    "delete",
    "rmdir",
    "copy",
    "move",
    "webfetch",
    "http",
    "delegate",
    "skill",
    "mcp",
    "go_test",
    "memory_search",
  ])("%s never invents summaries when rawInput is missing", (name) => {
    const descriptor = cardDescriptor(tool({ name, title: name }));
    expect(descriptor?.runningSummary).toBeUndefined();
    expect(descriptor?.completedSummary).toBeUndefined();
  });

  it("returns undefined when a required arg is absent from an args object", () => {
    for (const name of [
      "read",
      "write",
      "bash",
      "grep",
      "glob",
      "delete",
      "copy",
      "webfetch",
      "delegate",
      "skill",
      "mcp",
    ]) {
      const descriptor = cardDescriptor(tool({ name, rawInput: {} }));
      expect(descriptor?.runningSummary).toBeUndefined();
      expect(descriptor?.completedSummary).toBeUndefined();
    }
  });

  it("skips scalar values that look like raw JSON", () => {
    const descriptor = cardDescriptor(tool({ name: "mystery", rawInput: { payload: '{"a":1}', note: "ok" } }));
    expect(descriptor?.runningSummary).toBe("running mystery · note ok");
    expect(descriptor?.completedSummary).toBe("note ok");
    expect(JSON.stringify(descriptor)).not.toContain('{"a":1}');
  });

  it("uses the title fallback for a default completed summary when args are missing", () => {
    const descriptor = cardDescriptor(tool({ name: "mystery", title: "mystery: did something" }));
    expect(descriptor?.runningSummary).toBeUndefined();
    expect(descriptor?.completedSummary).toBe("did something");
  });

  it("returns no completed summary for a bare or raw-JSON title", () => {
    expect(cardDescriptor(tool({ name: "mystery", title: "mystery" }))?.completedSummary).toBeUndefined();
    expect(
      cardDescriptor(tool({ name: "mystery", title: 'mystery: {"filePath":"/a/b.go"}' }))?.completedSummary,
    ).toBeUndefined();
  });

  it("truncates long running and completed summaries to about 100 chars", () => {
    const descriptor = cardDescriptor(
      tool({ name: "delegate", rawInput: { role: "r", description: "d".repeat(200) } }),
    );
    expect(descriptor?.runningSummary?.length).toBeLessThanOrEqual(100);
    expect(descriptor?.completedSummary?.length).toBeLessThanOrEqual(100);
    expect(descriptor?.runningSummary?.endsWith("…")).toBe(true);
    expect(descriptor?.completedSummary?.endsWith("…")).toBe(true);
  });
});

describe("cardDescriptor: special title-driven rows", () => {
  it("parses a sub-agent role from the ACP title", () => {
    const descriptor = cardDescriptor(tool({ name: "sub-agent", title: "Sub-agent developer: implement it" }));
    expect(descriptor).toMatchObject({
      title: "sub-agent",
      activity: "Sub-agent developer",
    });
  });

  it("uses the existing title fallback for sub-agent summaries", () => {
    const descriptor = cardDescriptor(tool({ name: "sub-agent", title: "sub-agent: review the diff" }));
    expect(descriptor?.runningSummary).toBe("review the diff");
    expect(descriptor?.completedSummary).toBe("review the diff");
    expect(
      cardDescriptor(tool({ name: "sub-agent", title: "Sub-agent developer: implement it" }))?.runningSummary,
    ).toBe("Sub-agent developer: implement it");
  });

  it("uses the existing title fallback for escalation summaries", () => {
    const descriptor = cardDescriptor(tool({ name: "escalation", title: "escalation: sandbox denied go" }));
    expect(descriptor).toMatchObject({
      title: "escalation",
      runningSummary: "sandbox denied go",
      completedSummary: "sandbox denied go",
      activity: "Escalation",
    });
  });
});

describe("cardDescriptor: non-tool kinds and compaction", () => {
  it("has no card descriptor for assistant, user, or notice rows", () => {
    expect(cardDescriptor(assistant())).toBeUndefined();
    expect(cardDescriptor({ kind: "user", id: "u1", text: "hi" })).toBeUndefined();
    expect(cardDescriptor({ kind: "notice", id: "n1", text: "note" })).toBeUndefined();
  });

  it("describes compaction with its part count in both summaries", () => {
    const item: ConversationItem = {
      kind: "compaction",
      id: "c1",
      compactionId: "cmp",
      status: "in_progress",
      summary: ["a", "b", "c"],
    };
    expect(cardDescriptor(item)).toEqual({
      title: "Context compaction",
      runningSummary: "3 parts",
      completedSummary: "3 parts",
      activity: "Compacting context",
    });
  });

  it("leaves compaction summaries undefined at zero parts", () => {
    const item: ConversationItem = {
      kind: "compaction",
      id: "c1",
      compactionId: "cmp",
      status: "in_progress",
      summary: [],
    };
    expect(cardDescriptor(item)?.runningSummary).toBeUndefined();
    expect(cardDescriptor(item)?.completedSummary).toBeUndefined();
  });
});

describe("cardSummary", () => {
  it("selects running or completed meta from the same descriptor", () => {
    const item = tool({
      name: "read",
      rawInput: { filePath: "/repo/a.ts" },
      content: textContent("one\ntwo"),
    });
    expect(cardSummary(item, true)).toBe("reading /repo/a.ts");
    expect(cardSummary(item, false)).toBe("read /repo/a.ts · 2 lines");
    expect(cardSummary(assistant(), true)).toBeUndefined();
  });
});

describe("assistantActivity", () => {
  it("reports Responding only for text on the streaming tail", () => {
    expect(assistantActivity(assistant({ text: "answer" }), true, true)).toBe("Responding");
    expect(assistantActivity(assistant({ text: "answer" }), false, true)).toBeUndefined();
    expect(assistantActivity(assistant({ text: "answer" }), true, false)).toBeUndefined();
  });

  it("reports Reasoning only while thought is still arriving", () => {
    expect(assistantActivity(assistant({ thinking: "weighing" }), true, true)).toBe("Reasoning");
    expect(assistantActivity(assistant({ thinking: "weighing" }), false, true)).toBeUndefined();
    expect(assistantActivity(assistant({ text: "answer", thinking: "weighing" }), true, true)).toBe("Responding");
  });

  it("ignores non-assistant rows", () => {
    expect(assistantActivity({ kind: "user", id: "u1", text: "hi" }, true, true)).toBeUndefined();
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
