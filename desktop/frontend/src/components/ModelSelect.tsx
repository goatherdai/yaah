import { useState, type ReactNode } from "react";
import { Button, Popover } from "@radix-ui/themes";
import { groupModelChoices } from "../lib/model-groups";
import type { ACPConfigOption } from "../types/acp";
import { Icon } from "./Icon";

interface ModelSelectProps {
  option: ACPConfigOption;
  onValueChange: (value: string) => void;
  /** Trigger content; defaults to the current value's display name. */
  children?: ReactNode;
  triggerClassName?: string;
  triggerVariant?: "classic" | "surface" | "soft" | "ghost";
  triggerColor?: "gray" | "sky";
}

// The model picker is a popover with collapsible provider groups, not a
// plain Select: providers can hold dozens of models, and a flat (or even
// grouped) list scrolls too far. Provider headings toggle their group;
// the current model carries a check.
export function ModelSelect({
  option,
  onValueChange,
  children,
  triggerClassName,
  triggerVariant = "ghost",
  triggerColor = "gray",
}: ModelSelectProps) {
  const [open, setOpen] = useState(false);
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set());
  const choices = option.options ?? [];
  const groups = groupModelChoices(choices);
  const current = choices.find((choice) => choice.value === option.currentValue);

  const toggleGroup = (provider: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(provider)) next.delete(provider);
      else next.add(provider);
      return next;
    });

  const pick = (value: string) => {
    setOpen(false);
    onValueChange(value);
  };

  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger>
        <Button
          type="button"
          variant={triggerVariant}
          color={triggerColor}
          size="1"
          className={triggerClassName}
          aria-label={option.name}
        >
          {children ?? current?.name ?? option.currentValue ?? "Not set"}
        </Button>
      </Popover.Trigger>
      <Popover.Content align="start" width="240px" className="max-h-[70vh] overflow-y-auto overscroll-contain p-1.5">
        {groups.map((group) => {
          const isCollapsed = collapsed.has(group.provider);
          return (
            <div key={group.provider}>
              <button
                type="button"
                aria-expanded={!isCollapsed}
                className="flex w-full items-center gap-1.5 rounded-lg px-2 py-1.5 text-left text-[10px] font-semibold uppercase tracking-[0.14em] text-slate-500 transition-colors hover:bg-slate-800/70 hover:text-slate-400"
                onClick={() => toggleGroup(group.provider)}
              >
                <Icon
                  name={isCollapsed ? "chevron-right" : "chevron-down"}
                  size={13}
                  className="shrink-0 text-slate-500"
                />
                <span className="min-w-0 flex-1 truncate">{group.provider}</span>
                <span className="tabular-nums normal-case tracking-normal text-slate-600">{group.choices.length}</span>
              </button>
              {!isCollapsed &&
                group.choices.map((choice) => {
                  const selected = choice.value === option.currentValue;
                  return (
                    <button
                      type="button"
                      aria-label={choice.name}
                      className={`ml-4 flex w-[calc(100%-1rem)] items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors ${
                        selected
                          ? "bg-sky-500/15 text-slate-100"
                          : "text-slate-400 hover:bg-slate-800/80 hover:text-slate-200"
                      }`}
                      onClick={() => pick(choice.value)}
                    >
                      <span className="min-w-0 flex-1 truncate">{choice.name}</span>
                      {selected && <Icon name="check" size={12} className="shrink-0 text-sky-400" />}
                    </button>
                  );
                })}
            </div>
          );
        })}
      </Popover.Content>
    </Popover.Root>
  );
}
