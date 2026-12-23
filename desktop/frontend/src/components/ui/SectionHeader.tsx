import type { HTMLAttributes } from "react";
import { cn } from "./cn";

export interface SectionHeaderStyle {
  tone?: "muted" | "faint";
  /** Existing compact labels use 9px; the standard section header is 10px. */
  size?: 9 | 10;
  weight?: "normal" | "medium" | "semibold";
}

export function sectionHeaderClass({
  tone = "faint",
  size = 10,
  weight = "semibold",
}: SectionHeaderStyle = {}): string {
  return cn(
    size === 9 ? "text-[9px]" : "text-[10px]",
    weight === "medium" ? "font-medium" : weight === "semibold" ? "font-semibold" : "",
    "uppercase tracking-[0.14em]",
    tone === "muted" ? "text-fg-muted" : "text-fg-faint",
  );
}

export interface SectionHeaderProps extends HTMLAttributes<HTMLElement>, SectionHeaderStyle {
  as?: "div" | "h3" | "p" | "span";
}

export function SectionHeader({ as: Tag = "div", tone, size, weight, className, ...props }: SectionHeaderProps) {
  return <Tag className={cn(sectionHeaderClass({ tone, size, weight }), className)} {...props} />;
}
