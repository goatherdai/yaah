export interface WorkflowGraphNode {
  id: string;
  kind: string;
  role?: string;
  depth: number;
}

export interface WorkflowGraphEdge {
  from: string;
  to: string;
}

export interface WorkflowGraph {
  name: string;
  nodes: WorkflowGraphNode[];
  edges: WorkflowGraphEdge[];
}

export interface PositionedWorkflowNode extends WorkflowGraphNode {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface PositionedWorkflowEdge {
  from: string;
  to: string;
  x1: number;
  y1: number;
  x2: number;
  y2: number;
}

export interface WorkflowGraphLayout {
  nodes: PositionedWorkflowNode[];
  edges: PositionedWorkflowEdge[];
  width: number;
  height: number;
}

export function layoutWorkflowGraph(graph: WorkflowGraph): WorkflowGraphLayout {
  const NODE_W = 150;
  const NODE_H = 44;
  const COL_GAP = 70;
  const ROW_GAP = 24;
  const PAD = 20;

  const levels = new Map<string, number>();
  for (const node of graph.nodes) levels.set(node.id, 0);
  for (let iter = 0; iter < graph.nodes.length; iter++) {
    let changed = false;
    for (const edge of graph.edges) {
      if (!levels.has(edge.from) || !levels.has(edge.to)) continue;
      const next = (levels.get(edge.from) ?? 0) + 1;
      if ((levels.get(edge.to) ?? 0) < next) {
        levels.set(edge.to, next);
        changed = true;
      }
    }
    if (!changed) break;
  }

  const byLevel = new Map<number, WorkflowGraphNode[]>();
  for (const node of graph.nodes) {
    const level = levels.get(node.id) ?? 0;
    const list = byLevel.get(level) ?? [];
    list.push(node);
    byLevel.set(level, list);
  }

  const nodes: PositionedWorkflowNode[] = [];
  for (const [level, list] of byLevel) {
    list.forEach((node, i) => {
      nodes.push({
        ...node,
        x: PAD + level * (NODE_W + COL_GAP),
        y: PAD + i * (NODE_H + ROW_GAP),
        width: NODE_W,
        height: NODE_H,
      });
    });
  }
  const byId = new Map(nodes.map((node) => [node.id, node]));
  const edges: PositionedWorkflowEdge[] = [];
  for (const edge of graph.edges) {
    const from = byId.get(edge.from);
    const to = byId.get(edge.to);
    if (!from || !to) continue;
    edges.push({
      from: edge.from,
      to: edge.to,
      x1: from.x + from.width,
      y1: from.y + from.height / 2,
      x2: to.x,
      y2: to.y + to.height / 2,
    });
  }

  const maxLevel = Math.max(0, ...levels.values());
  const maxRows = Math.max(1, ...[...byLevel.values()].map((list) => list.length));
  return {
    nodes,
    edges,
    width: PAD * 2 + (maxLevel + 1) * NODE_W + maxLevel * COL_GAP,
    height: PAD * 2 + maxRows * NODE_H + (maxRows - 1) * ROW_GAP,
  };
}
