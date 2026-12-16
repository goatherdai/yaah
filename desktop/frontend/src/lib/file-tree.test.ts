import { describe, expect, it } from "vitest";
import { buildFileTree, filterFileTree, flattenFileTree } from "./file-tree";

describe("file tree", () => {
  const tree = buildFileTree([
    "src/app.ts",
    "src/lib/util.ts",
    "README.md",
    "a.txt",
  ]);

  it("builds directories before files in sorted order", () => {
    expect(tree.map((n) => `${n.isDir ? "d:" : "f:"}${n.path}`)).toEqual([
      "d:src",
      "f:a.txt",
      "f:README.md",
    ]);
    expect(tree[0].children.map((n) => n.path)).toEqual(["src/lib", "src/app.ts"]);
  });

  it("flattens while respecting collapsed directories", () => {
    const all = flattenFileTree(tree, new Set());
    expect(all.map((r) => `${r.depth}:${r.node.path}`)).toEqual([
      "0:src",
      "1:src/lib",
      "2:src/lib/util.ts",
      "1:src/app.ts",
      "0:a.txt",
      "0:README.md",
    ]);
    const collapsed = flattenFileTree(tree, new Set(["src"]));
    expect(collapsed.map((r) => r.node.path)).toEqual(["src", "a.txt", "README.md"]);
  });

  it("filters by path while keeping ancestor directories", () => {
    const filtered = filterFileTree(tree, "util");
    expect(filtered.map((n) => n.path)).toEqual(["src"]);
    expect(filtered[0].children.map((n) => n.path)).toEqual(["src/lib"]);
    expect(filtered[0].children[0].children.map((n) => n.path)).toEqual(["src/lib/util.ts"]);
  });
});
