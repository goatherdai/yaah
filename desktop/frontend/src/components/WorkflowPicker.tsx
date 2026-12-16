import { Button, TextField } from "@radix-ui/themes";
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
      className="dialog-backdrop pt-24"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-label="Workflows"
        className="dialog-surface max-w-xl p-3"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="mb-2 flex items-center justify-between">
          <h2 className="text-sm font-semibold text-slate-100">Workflows</h2>
          <Button size="1" variant="soft" color="gray" aria-label="Close workflows" onClick={onClose}>Close</Button>
        </div>
        <TextField.Root
          autoFocus
          size="2"
          aria-label="workflow search"
          placeholder="Search workflows…"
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
                className="flex w-full items-baseline gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-slate-300 transition-colors hover:bg-slate-800/80 hover:text-slate-100 focus:bg-slate-800 focus:outline-none"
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
