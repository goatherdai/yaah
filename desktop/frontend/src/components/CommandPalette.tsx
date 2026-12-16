import type { ACPAvailableCommand, ACPWorkflowInfo } from "../types/acp";

export interface CommandPaletteProps {
  commands: ACPAvailableCommand[];
  workflows: ACPWorkflowInfo[];
  query: string;
  onQueryChange: (query: string) => void;
  onSelectCommand: (command: ACPAvailableCommand) => void;
  onSelectWorkflow: (workflow: ACPWorkflowInfo) => void;
  onClose: () => void;
}

export function CommandPalette({
  commands,
  workflows,
  query,
  onQueryChange,
  onSelectCommand,
  onSelectWorkflow,
  onClose,
}: CommandPaletteProps) {
  const q = query.trim().toLowerCase();
  const visibleCommands = commands.filter(
    (command) =>
      !q ||
      command.name.toLowerCase().includes(q) ||
      (command.description ?? "").toLowerCase().includes(q),
  );
  const visibleWorkflows = workflows.filter(
    (workflow) =>
      !q || workflow.name.toLowerCase().includes(q) || workflow.path.toLowerCase().includes(q),
  );

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 p-4 pt-24"
      onClick={onClose}
    >
      <div
        className="w-full max-w-xl rounded-lg border border-slate-700 bg-slate-900 p-3 shadow-xl"
        onClick={(e) => e.stopPropagation()}
      >
        <input
          autoFocus
          aria-label="palette search"
          placeholder="Search skills and workflows…"
          className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100 placeholder:text-slate-600 focus:border-sky-500 focus:outline-none"
          value={query}
          onChange={(e) => onQueryChange(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") onClose();
          }}
        />
        <div className="mt-2 max-h-80 space-y-3 overflow-y-auto">
          {visibleCommands.length > 0 && (
            <div>
              <div className="px-1 pb-1 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
                Skills
              </div>
              <div className="space-y-1">
                {visibleCommands.map((command) => (
                  <button
                    key={command.name}
                    className="flex w-full items-baseline gap-2 rounded px-2 py-1.5 text-left text-xs text-slate-200 hover:bg-slate-800"
                    onClick={() => onSelectCommand(command)}
                  >
                    <span className="font-mono text-sky-300">/{command.name}</span>
                    <span className="min-w-0 flex-1 truncate text-slate-500">
                      {command.description}
                    </span>
                  </button>
                ))}
              </div>
            </div>
          )}
          {visibleWorkflows.length > 0 && (
            <div>
              <div className="px-1 pb-1 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
                Workflows
              </div>
              <div className="space-y-1">
                {visibleWorkflows.map((workflow) => (
                  <button
                    key={workflow.name}
                    className="flex w-full items-baseline gap-2 rounded px-2 py-1.5 text-left text-xs text-slate-200 hover:bg-slate-800"
                    onClick={() => onSelectWorkflow(workflow)}
                  >
                    <span className="font-mono text-emerald-300">{workflow.name}</span>
                    <span className="min-w-0 flex-1 truncate text-slate-500">
                      {workflow.path}
                    </span>
                  </button>
                ))}
              </div>
            </div>
          )}
          {visibleCommands.length === 0 && visibleWorkflows.length === 0 && (
            <p className="px-1 py-2 text-xs text-slate-500">
              No matching skills or workflows.
            </p>
          )}
        </div>
      </div>
    </div>
  );
}
