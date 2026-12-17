import { useEffect, useState } from "react";
import { Dialog, TextField } from "@radix-ui/themes";
import type { ACPAvailableCommand } from "../types/acp";

export interface PaletteCommand {
  id: string;
  title: string;
  hint?: string;
  onSelect: () => void;
}

export interface CommandPaletteProps {
  open: boolean;
  commands: PaletteCommand[];
  skills: ACPAvailableCommand[];
  onSelectSkill: (skill: ACPAvailableCommand) => void;
  onClose: () => void;
}

/** Search state is local: typing in the palette filters it, nothing else. */
export function CommandPalette({ open, commands, skills, onSelectSkill, onClose }: CommandPaletteProps) {
  const [query, setQuery] = useState("");
  // The dialog stays mounted so Radix can restore focus on close; clear the
  // search each time it opens instead of relying on a remount.
  useEffect(() => {
    if (open) setQuery("");
  }, [open]);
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

  return (
    <Dialog.Root open={open} onOpenChange={(next) => !next && onClose()}>
      <Dialog.Content maxWidth="560px" aria-label="Command palette" aria-describedby={undefined}>
        <TextField.Root
          autoFocus
          size="2"
          aria-label="palette search"
          placeholder="Search commands and skills…"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <div className="mt-2 max-h-80 space-y-3 overflow-y-auto">
          {visibleCommands.length > 0 && (
            <div>
              <div className="section-label px-1.5 pb-1.5 pt-1">Commands</div>
              <div className="space-y-1">
                {visibleCommands.map((command) => (
                  <button
                    key={command.id}
                    className="flex w-full items-baseline gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-slate-300 transition-colors hover:bg-slate-800/80 hover:text-slate-100 focus:bg-slate-800 focus:outline-none"
                    onClick={command.onSelect}
                  >
                    <span className="flex-1 truncate">{command.title}</span>
                    {command.hint && <span className="truncate text-[10px] text-slate-500">{command.hint}</span>}
                  </button>
                ))}
              </div>
            </div>
          )}
          {visibleSkills.length > 0 && (
            <div>
              <div className="section-label px-1.5 pb-1.5 pt-1">Skills</div>
              <div className="space-y-1">
                {visibleSkills.map((skill) => (
                  <button
                    key={skill.name}
                    className="flex w-full items-baseline gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-slate-300 transition-colors hover:bg-slate-800/80 hover:text-slate-100 focus:bg-slate-800 focus:outline-none"
                    onClick={() => onSelectSkill(skill)}
                  >
                    <span className="font-mono text-sky-300">/{skill.name}</span>
                    <span className="min-w-0 flex-1 truncate text-slate-500">{skill.description}</span>
                  </button>
                ))}
              </div>
            </div>
          )}
          {visibleCommands.length === 0 && visibleSkills.length === 0 && (
            <p className="px-1 py-2 text-xs text-slate-500">No matching commands or skills.</p>
          )}
        </div>
      </Dialog.Content>
    </Dialog.Root>
  );
}
