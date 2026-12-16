import { describe, expect, it } from "vitest";
import { layoutWorkflowGraph } from "./workflow-graph";

describe("layoutWorkflowGraph", () => {
  it("assigns columns by dependency level and positions edges", () => {
    const layout = layoutWorkflowGraph({
      name: "chain",
      nodes: [
        { id: "triage", kind: "delegate", depth: 0 },
        { id: "implement", kind: "delegate", depth: 0 },
        { id: "repair", kind: "loop", depth: 0 },
      ],
      edges: [
        { from: "triage", to: "implement" },
        { from: "implement", to: "repair" },
        { from: "missing", to: "repair" },
      ],
    });
    const xs = Object.fromEntries(layout.nodes.map((n) => [n.id, n.x]));
    expect(xs.triage).toBeLessThan(xs.implement);
    expect(xs.implement).toBeLessThan(xs.repair);
    expect(layout.edges).toHaveLength(2);
    const first = layout.edges[0];
    expect(first.x2).toBeGreaterThan(first.x1);
    expect(layout.width).toBeGreaterThan(layout.nodes[2].x);
  });

  it("stacks independent nodes in the same level vertically", () => {
    const layout = layoutWorkflowGraph({
      name: "parallel",
      nodes: [
        { id: "a", kind: "delegate", depth: 0 },
        { id: "b", kind: "delegate", depth: 0 },
      ],
      edges: [],
    });
    expect(layout.nodes[0].x).toBe(layout.nodes[1].x);
    expect(layout.nodes[1].y).toBeGreaterThan(layout.nodes[0].y);
  });
});
