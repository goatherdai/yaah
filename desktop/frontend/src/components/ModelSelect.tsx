import { useState, type ReactNode } from "react";
import { Button, Popover, Theme } from "@radix-ui/themes";
import { groupModelChoices } from "../lib/model-groups";
import { useThemeInfo } from "../state/theme";
import type { ACPConfigOption } from "../types/acp";
import { Icon } from "./Icon";
import { listRowHoverClass } from "./ui/ListRow";
import { sectionHeaderClass } from "./ui/SectionHeader";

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
  const theme = useThemeInfo();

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
          <Icon name="chevron-down" size={12} className="shrink-0 text-fg-faint" />
        </Button>
      </Popover.Trigger>
      <Popover.Content
        align="start"
        width="240px"
        className="overflow-y-auto overscroll-contain p-1"
        style={{ maxHeight: "var(--radix-popover-content-available-height, 70vh)" }}
      >
        <Theme
          appearance={theme.appearance}
          accentColor={theme.accent}
          grayColor={theme.gray}
          radius="medium"
          scaling="100%"
        >
          {groups.map((group) => {
            const isCollapsed = collapsed.has(group.provider);
            return (
              <div key={group.provider}>
                <button
                  type="button"
                  aria-expanded={!isCollapsed}
                  className={`flex w-full items-center gap-1.5 rounded-lg px-2 py-1.5 text-left transition-colors ${sectionHeaderClass()} ${listRowHoverClass()} hover:text-fg-muted`}
                  onClick={() => toggleGroup(group.provider)}
                >
                  <Icon
                    name={isCollapsed ? "chevron-right" : "chevron-down"}
                    size={13}
                    className="shrink-0 text-fg-faint"
                  />
                  <span className="min-w-0 flex-1 truncate">{group.provider}</span>
                  <span className="tabular-nums normal-case tracking-normal text-fg-faint">{group.choices.length}</span>
                </button>
                {!isCollapsed &&
                  group.choices.map((choice) => {
                    const selected = choice.value === option.currentValue;
                    return (
                      <button
                        key={choice.value}
                        type="button"
                        aria-label={choice.name}
                        className="ml-4 flex h-6 w-[calc(100%-1rem)] items-center rounded-[var(--radius-1)] pr-3 text-left text-[var(--font-size-1)] leading-[var(--line-height-1)] tracking-[var(--letter-spacing-1)] text-[var(--gray-12)] transition-colors hover:bg-[var(--accent-9)] hover:text-[var(--accent-contrast)]"
                        onClick={() => pick(choice.value)}
                      >
                        <span className="flex w-5 shrink-0 items-center justify-center">
                          {selected && <Icon name="check" size={12} />}
                        </span>
                        <span className="min-w-0 flex-1 truncate">{choice.name}</span>
                      </button>
                    );
                  })}
              </div>
            );
          })}
        </Theme>
      </Popover.Content>
    </Popover.Root>
  );
}
