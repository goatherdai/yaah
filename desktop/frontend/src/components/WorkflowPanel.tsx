import { useState } from "react";
import { LoadWorkflowGraph } from "../../bindings/desktopbridge";
import { layoutWorkflowGraph, type WorkflowGraph } from "../lib/workflow-graph";
import type { ACPWorkflowInfo } from "../types/acp";

const KIND_FILL: Record<string, string> = {
  delegate: "#1e293b",
  loop: "#312e81",
  settle: "#064e3b",
  branch: "#3b0764",
  parallel: "#164e63",
};

export function WorkflowPanel({ workflows }: { workflows: ACPWorkflowInfo[] }) {
  const [selectedPath, setSelectedPath] = useState("");
  const [graph, setGraph] = useState<WorkflowGraph | null>(null);
  const [error, setError] = useState("");

  const open = async (workflow: ACPWorkflowInfo) => {
    setSelectedPath(workflow.path);
    try {
      setGraph(await LoadWorkflowGraph(workflow.path));
      setError("");
    } catch (e) {
      setGraph(null);
      setError(String(e));
    }
  };

  const layout = graph ? layoutWorkflowGraph(graph) : null;

  return (
    <div className="flex h-full flex-col overflow-hidden text-xs">
      <div className="panel-header">
        <span className="panel-title">Workflow graph</span>
      </div>
      {error && <p className="border-b border-rose-500/30 bg-rose-500/10 px-3 py-1.5 text-status-danger">{error}</p>}

      <div className="max-h-40 overflow-y-auto border-b border-slate-800 p-1">
        {workflows.length === 0 ? (
          <p className="px-2 py-1 text-fg-faint">No workflows discovered.</p>
        ) : (
          workflows.map((workflow) => (
            <button
              key={workflow.name}
              title={workflow.path}
              className={`block w-full truncate rounded px-2 py-1.5 text-left ${
                selectedPath === workflow.path ? "bg-selection text-surround-fg" : "text-fg-muted hover:bg-selection"
              }`}
              onClick={() => void open(workflow)}
            >
              <span className="font-mono text-status-success">{workflow.name}</span>
            </button>
          ))
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-auto p-2">
        {graph && layout ? (
          <>
            <div className="mb-1 text-[10px] uppercase tracking-wide text-fg-faint">{graph.name}</div>
            <svg width={layout.width} height={layout.height} className="block" data-testid="workflow-dag">
              <defs>
                <marker id="wf-arrow" markerWidth="8" markerHeight="8" refX="6" refY="3" orient="auto">
                  <path d="M0,0 L0,6 L6,3 z" fill="#64748b" />
                </marker>
              </defs>
              {layout.edges.map((edge, i) => (
                <line
                  key={i}
                  x1={edge.x1}
                  y1={edge.y1}
                  x2={edge.x2}
                  y2={edge.y2}
                  stroke="#64748b"
                  strokeWidth={1.5}
                  markerEnd="url(#wf-arrow)"
                />
              ))}
              {layout.nodes.map((node) => (
                <g key={node.id} transform={`translate(${node.x},${node.y})`}>
                  <rect
                    width={node.width}
                    height={node.height}
                    rx={6}
                    fill={KIND_FILL[node.kind] ?? "#1e293b"}
                    stroke="#334155"
                  />
                  <text x={8} y={17} fontSize={11} fill="#e2e8f0" fontFamily="monospace">
                    {node.id.length > 18 ? `${node.id.slice(0, 17)}…` : node.id}
                  </text>
                  <text x={8} y={32} fontSize={9} fill="#94a3b8">
                    {node.kind}
                    {node.role ? ` · ${node.role}` : ""}
                  </text>
                </g>
              ))}
            </svg>
          </>
        ) : (
          <p className="text-fg-faint">Select a workflow to view its DAG.</p>
        )}
      </div>
    </div>
  );
}
