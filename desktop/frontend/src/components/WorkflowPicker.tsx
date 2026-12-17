import { useEffect, useState } from "react";
import { Button, Dialog, TextField } from "@radix-ui/themes";
import type { ACPWorkflowInfo } from "../types/acp";
import { useListNavigation } from "../hooks/use-list-navigation";

export interface WorkflowPickerProps {
  open: boolean;
  workflows: ACPWorkflowInfo[];
  onSelect: (workflow: ACPWorkflowInfo) => void;
  onClose: () => void;
}

const OPTION_CLASS =
  "flex w-full items-baseline gap-2 rounded-lg px-2.5 py-2 text-left text-xs text-slate-300 transition-colors";
const ACTIVE_CLASS = "bg-slate-800 text-slate-100";
const IDLE_CLASS = "hover:bg-slate-800/80 hover:text-slate-100";

export function WorkflowPicker({ open, workflows, onSelect, onClose }: WorkflowPickerProps) {
  const [query, setQuery] = useState("");
  useEffect(() => {
    if (open) setQuery("");
  }, [open]);

  const q = query.trim().toLowerCase();
  const visible = workflows.filter(
    (workflow) => !q || workflow.name.toLowerCase().includes(q) || workflow.path.toLowerCase().includes(q),
  );
  const nav = useListNavigation(visible.length, (index) => onSelect(visible[index]), "workflows");

  return (
    <Dialog.Root open={open} onOpenChange={(next) => !next && onClose()}>
      <Dialog.Content maxWidth="560px" aria-describedby={undefined}>
        <div className="mb-2 flex items-center justify-between">
          <Dialog.Title>Workflows</Dialog.Title>
          <Dialog.Close>
            <Button size="1" variant="soft" color="gray" aria-label="Close workflows">
              Close
            </Button>
          </Dialog.Close>
        </div>
        <TextField.Root
          autoFocus
          size="2"
          role="combobox"
          aria-label="workflow search"
          aria-expanded
          aria-controls="workflow-list"
          aria-autocomplete="list"
          aria-activedescendant={visible.length > 0 ? nav.activeOptionId : undefined}
          placeholder="Search workflows…"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={nav.onKeyDown}
        />
        <div
          id="workflow-list"
          role="listbox"
          aria-label="Workflows"
          className="mt-2 max-h-80 space-y-1 overflow-y-auto"
        >
          {visible.length === 0 ? (
            <p className="px-1 py-2 text-xs text-slate-500">No workflows found.</p>
          ) : (
            visible.map((workflow, index) => (
              <button
                key={workflow.name}
                id={nav.optionId(index)}
                role="option"
                aria-selected={index === nav.activeIndex}
                className={`${OPTION_CLASS} ${index === nav.activeIndex ? ACTIVE_CLASS : IDLE_CLASS}`}
                onMouseEnter={() => nav.setActive(index)}
                onClick={() => onSelect(workflow)}
              >
                <span className="font-mono text-emerald-300">{workflow.name}</span>
                <span className="min-w-0 flex-1 truncate text-slate-500">{workflow.path}</span>
              </button>
            ))
          )}
        </div>
      </Dialog.Content>
    </Dialog.Root>
  );
}
