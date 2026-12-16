import type { ACPAvailableCommand, ACPWorkflowInfo } from "../types/acp";

export interface PaletteCommand {
  id: string;
  title: string;
  hint?: string;
  onSelect: () => void;
}

export interface CommandPaletteProps {
  commands: PaletteCommand[];
  skills: ACPAvailableCommand[];
  workflows: ACPWorkflowInfo[];
  query: string;
  onQueryChange: (query: string) => void;
  onSelectSkill: (skill: ACPAvailableCommand) => void;
  onSelectWorkflow: (workflow: ACPWorkflowInfo) => void;
  onClose: () => void;
}

export function CommandPalette({
  commands,
  skills,
  workflows,
  query,
  onQueryChange,
  onSelectSkill,
  onSelectWorkflow,
  onClose,
}: CommandPaletteProps) {
  const q = query.trim().toLowerCase();
  const visibleCommands = commands.filter(
    (command) =>
      !q ||
      command.title.toLowerCase().includes(q) ||
      (command.hint ?? "").toLowerCase().includes(q),
  );
  const visibleSkills = skills.filter(
    (skill) =>
      !q ||
      skill.name.toLowerCase().includes(q) ||
      (skill.description ?? "").toLowerCase().includes(q),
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
        role="dialog"
        aria-label="Command palette"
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
                Commands
              </div>
              <div className="space-y-1">
                {visibleCommands.map((command) => (
                  <button
                    key={command.id}
                    className="flex w-full items-baseline gap-2 rounded px-2 py-1.5 text-left text-xs text-slate-200 hover:bg-slate-800"
                    onClick={command.onSelect}
                  >
                    <span className="flex-1 truncate">{command.title}</span>
                    {command.hint && (
                      <span className="truncate text-[10px] text-slate-500">{command.hint}</span>
                    )}
                  </button>
                ))}
              </div>
            </div>
          )}
          {visibleSkills.length > 0 && (
            <div>
              <div className="px-1 pb-1 text-[10px] font-semibold uppercase tracking-wide text-slate-500">
                Skills
              </div>
              <div className="space-y-1">
                {visibleSkills.map((skill) => (
                  <button
                    key={skill.name}
                    className="flex w-full items-baseline gap-2 rounded px-2 py-1.5 text-left text-xs text-slate-200 hover:bg-slate-800"
                    onClick={() => onSelectSkill(skill)}
                  >
                    <span className="font-mono text-sky-300">/{skill.name}</span>
                    <span className="min-w-0 flex-1 truncate text-slate-500">
                      {skill.description}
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
          {visibleCommands.length === 0 && visibleSkills.length === 0 && visibleWorkflows.length === 0 && (
            <p className="px-1 py-2 text-xs text-slate-500">
              No matching commands, skills or workflows.
            </p>
          )}
        </div>
      </div>
    </div>
  );
}
