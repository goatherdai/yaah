import type { ACPWorkflowInfo } from "../types/acp";

export interface WorkflowPickerProps {
  workflows: ACPWorkflowInfo[];
  query: string;
  onQueryChange: (query: string) => void;
  onSelect: (workflow: ACPWorkflowInfo) => void;
  onClose: () => void;
}

export function WorkflowPicker({ workflows, query, onQueryChange, onSelect, onClose }: WorkflowPickerProps) {
  const q = query.trim().toLowerCase();
  const visible = workflows.filter(
    (workflow) =>
      !q || workflow.name.toLowerCase().includes(q) || workflow.path.toLowerCase().includes(q),
  );
  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 p-4 pt-24"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-label="Workflows"
        className="w-full max-w-xl rounded-lg border border-slate-700 bg-slate-900 p-3 shadow-xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="mb-2 flex items-center justify-between">
          <h2 className="text-sm font-semibold text-slate-100">Workflows</h2>
          <button
            className="rounded border border-slate-700 px-2 py-0.5 text-xs text-slate-300 hover:bg-slate-800"
            aria-label="Close workflows"
            onClick={onClose}
          >
            Close
          </button>
        </div>
        <input
          autoFocus
          aria-label="workflow search"
          placeholder="Search workflows…"
          className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100 placeholder:text-slate-600 focus:border-sky-500 focus:outline-none"
          value={query}
          onChange={(e) => onQueryChange(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") onClose();
          }}
        />
        <div className="mt-2 max-h-80 space-y-1 overflow-y-auto">
          {visible.length === 0 ? (
            <p className="px-1 py-2 text-xs text-slate-500">No workflows found.</p>
          ) : (
            visible.map((workflow) => (
              <button
                key={workflow.name}
                className="flex w-full items-baseline gap-2 rounded px-2 py-1.5 text-left text-xs text-slate-200 hover:bg-slate-800"
                onClick={() => onSelect(workflow)}
              >
                <span className="font-mono text-emerald-300">{workflow.name}</span>
                <span className="min-w-0 flex-1 truncate text-slate-500">{workflow.path}</span>
              </button>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
