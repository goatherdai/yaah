import type { HTMLAttributes } from "react";
import { cn } from "./cn";
import { Surface, type SurfaceElement, type SurfaceShade, type SurfaceTone } from "./Surface";

export type CardTone = Extract<SurfaceTone, "panel" | "conversation-surface" | "conversation-inset">;
export type CardRadius = "lg" | "xl" | "full";
export type CardBorder = "slate-800/80" | "slate-800/90" | "slate-800" | "slate-700/80" | "slate-700/90";

const RADII: Record<CardRadius, string> = {
  lg: "rounded-lg",
  xl: "rounded-xl",
  full: "rounded-full",
};

const BORDERS: Record<CardBorder, string> = {
  "slate-800/80": "border-slate-800/80",
  "slate-800/90": "border-slate-800/90",
  "slate-800": "border-slate-800",
  "slate-700/80": "border-slate-700/80",
  "slate-700/90": "border-slate-700/90",
};

export interface CardProps extends HTMLAttributes<HTMLElement> {
  as?: SurfaceElement;
  tone?: CardTone;
  shade?: SurfaceShade;
  radius?: CardRadius;
  border?: CardBorder;
  dashed?: boolean;
  /** Empty-state cards have no fill; dashed currently implies this as well. */
  bare?: boolean;
}

/** A raised card. Padding and layout stay with the caller via className. */
export function Card({
  as: Tag = "div",
  tone = "panel",
  shade = 60,
  radius = "lg",
  border = "slate-800/80",
  dashed = false,
  bare = dashed,
  className,
  ...props
}: CardProps) {
  const classes = cn(RADII[radius], "border", dashed && "border-dashed", BORDERS[border], className);
  if (bare) return <Tag className={classes} {...props} />;
  return <Surface as={Tag} tone={tone} shade={shade} className={classes} {...props} />;
}
