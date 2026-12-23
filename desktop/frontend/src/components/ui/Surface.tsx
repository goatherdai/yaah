import type { HTMLAttributes } from "react";
import { cn } from "./cn";

export type SurfaceTone =
  | "pane"
  | "pane-header"
  | "panel"
  | "conversation"
  | "conversation-surface"
  | "conversation-inset"
  | "selection";

export type SurfaceShade = 40 | 45 | 50 | 55 | 60 | 65 | 75 | 80 | 95;

// Keep every utility as a complete literal: Tailwind scans source text and
// cannot generate a class assembled from a tone and shade at runtime.
const SURFACE_CLASSES: Record<SurfaceTone, Record<SurfaceShade | "solid", string>> = {
  pane: {
    solid: "bg-surround-pane",
    40: "bg-surround-pane/40",
    45: "bg-surround-pane/45",
    50: "bg-surround-pane/50",
    55: "bg-surround-pane/55",
    60: "bg-surround-pane/60",
    65: "bg-surround-pane/65",
    75: "bg-surround-pane/75",
    80: "bg-surround-pane/80",
    95: "bg-surround-pane/95",
  },
  "pane-header": {
    solid: "bg-pane-header",
    40: "bg-pane-header/40",
    45: "bg-pane-header/45",
    50: "bg-pane-header/50",
    55: "bg-pane-header/55",
    60: "bg-pane-header/60",
    65: "bg-pane-header/65",
    75: "bg-pane-header/75",
    80: "bg-pane-header/80",
    95: "bg-pane-header/95",
  },
  panel: {
    solid: "bg-surround-panel",
    40: "bg-surround-panel/40",
    45: "bg-surround-panel/45",
    50: "bg-surround-panel/50",
    55: "bg-surround-panel/55",
    60: "bg-surround-panel/60",
    65: "bg-surround-panel/65",
    75: "bg-surround-panel/75",
    80: "bg-surround-panel/80",
    95: "bg-surround-panel/95",
  },
  conversation: {
    solid: "bg-conversation",
    40: "bg-conversation/40",
    45: "bg-conversation/45",
    50: "bg-conversation/50",
    55: "bg-conversation/55",
    60: "bg-conversation/60",
    65: "bg-conversation/65",
    75: "bg-conversation/75",
    80: "bg-conversation/80",
    95: "bg-conversation/95",
  },
  "conversation-surface": {
    solid: "bg-conversation-surface",
    40: "bg-conversation-surface/40",
    45: "bg-conversation-surface/45",
    50: "bg-conversation-surface/50",
    55: "bg-conversation-surface/55",
    60: "bg-conversation-surface/60",
    65: "bg-conversation-surface/65",
    75: "bg-conversation-surface/75",
    80: "bg-conversation-surface/80",
    95: "bg-conversation-surface/95",
  },
  "conversation-inset": {
    solid: "bg-conversation-inset",
    40: "bg-conversation-inset/40",
    45: "bg-conversation-inset/45",
    50: "bg-conversation-inset/50",
    55: "bg-conversation-inset/55",
    60: "bg-conversation-inset/60",
    65: "bg-conversation-inset/65",
    75: "bg-conversation-inset/75",
    80: "bg-conversation-inset/80",
    95: "bg-conversation-inset/95",
  },
  selection: {
    solid: "bg-selection",
    40: "bg-selection/40",
    45: "bg-selection/45",
    50: "bg-selection/50",
    55: "bg-selection/55",
    60: "bg-selection/60",
    65: "bg-selection/65",
    75: "bg-selection/75",
    80: "bg-selection/80",
    95: "bg-selection/95",
  },
};

const HOVER_SURFACE_CLASSES: Record<SurfaceTone, Record<SurfaceShade | "solid", string>> = {
  pane: {
    solid: "hover:bg-surround-pane",
    40: "hover:bg-surround-pane/40",
    45: "hover:bg-surround-pane/45",
    50: "hover:bg-surround-pane/50",
    55: "hover:bg-surround-pane/55",
    60: "hover:bg-surround-pane/60",
    65: "hover:bg-surround-pane/65",
    75: "hover:bg-surround-pane/75",
    80: "hover:bg-surround-pane/80",
    95: "hover:bg-surround-pane/95",
  },
  "pane-header": {
    solid: "hover:bg-pane-header",
    40: "hover:bg-pane-header/40",
    45: "hover:bg-pane-header/45",
    50: "hover:bg-pane-header/50",
    55: "hover:bg-pane-header/55",
    60: "hover:bg-pane-header/60",
    65: "hover:bg-pane-header/65",
    75: "hover:bg-pane-header/75",
    80: "hover:bg-pane-header/80",
    95: "hover:bg-pane-header/95",
  },
  panel: {
    solid: "hover:bg-surround-panel",
    40: "hover:bg-surround-panel/40",
    45: "hover:bg-surround-panel/45",
    50: "hover:bg-surround-panel/50",
    55: "hover:bg-surround-panel/55",
    60: "hover:bg-surround-panel/60",
    65: "hover:bg-surround-panel/65",
    75: "hover:bg-surround-panel/75",
    80: "hover:bg-surround-panel/80",
    95: "hover:bg-surround-panel/95",
  },
  conversation: {
    solid: "hover:bg-conversation",
    40: "hover:bg-conversation/40",
    45: "hover:bg-conversation/45",
    50: "hover:bg-conversation/50",
    55: "hover:bg-conversation/55",
    60: "hover:bg-conversation/60",
    65: "hover:bg-conversation/65",
    75: "hover:bg-conversation/75",
    80: "hover:bg-conversation/80",
    95: "hover:bg-conversation/95",
  },
  "conversation-surface": {
    solid: "hover:bg-conversation-surface",
    40: "hover:bg-conversation-surface/40",
    45: "hover:bg-conversation-surface/45",
    50: "hover:bg-conversation-surface/50",
    55: "hover:bg-conversation-surface/55",
    60: "hover:bg-conversation-surface/60",
    65: "hover:bg-conversation-surface/65",
    75: "hover:bg-conversation-surface/75",
    80: "hover:bg-conversation-surface/80",
    95: "hover:bg-conversation-surface/95",
  },
  "conversation-inset": {
    solid: "hover:bg-conversation-inset",
    40: "hover:bg-conversation-inset/40",
    45: "hover:bg-conversation-inset/45",
    50: "hover:bg-conversation-inset/50",
    55: "hover:bg-conversation-inset/55",
    60: "hover:bg-conversation-inset/60",
    65: "hover:bg-conversation-inset/65",
    75: "hover:bg-conversation-inset/75",
    80: "hover:bg-conversation-inset/80",
    95: "hover:bg-conversation-inset/95",
  },
  selection: {
    solid: "hover:bg-selection",
    40: "hover:bg-selection/40",
    45: "hover:bg-selection/45",
    50: "hover:bg-selection/50",
    55: "hover:bg-selection/55",
    60: "hover:bg-selection/60",
    65: "hover:bg-selection/65",
    75: "hover:bg-selection/75",
    80: "hover:bg-selection/80",
    95: "hover:bg-selection/95",
  },
};

export function surfaceClass(tone: SurfaceTone, shade?: SurfaceShade): string {
  return SURFACE_CLASSES[tone][shade ?? "solid"];
}

export function hoverSurfaceClass(tone: SurfaceTone, shade?: SurfaceShade): string {
  return HOVER_SURFACE_CLASSES[tone][shade ?? "solid"];
}

export type SurfaceElement = "div" | "main" | "aside" | "header" | "section" | "ul" | "li" | "p" | "pre" | "span";

export interface SurfaceProps extends HTMLAttributes<HTMLElement> {
  as?: SurfaceElement;
  tone: SurfaceTone;
  shade?: SurfaceShade;
}

/** The only React component that maps theme surface tokens to bg utilities. */
export function Surface({ as: Tag = "div", tone, shade, className, ...props }: SurfaceProps) {
  return <Tag className={cn(surfaceClass(tone, shade), className)} {...props} />;
}
