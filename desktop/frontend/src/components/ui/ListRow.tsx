import { cn } from "./cn";
import { hoverSurfaceClass, surfaceClass } from "./Surface";

export type ListRowVariant = "plain" | "bordered" | "git";

/** Canonical selected/idle colours; layout, radius and padding stay at call sites. */
export function listRowClass(selected: boolean, variant: ListRowVariant = "plain"): string {
  if (variant === "git") {
    return cn(
      "border border-transparent transition-colors",
      hoverSurfaceClass("selection"),
      selected && cn("border-slate-700/60", surfaceClass("selection")),
    );
  }
  if (variant === "bordered") {
    return cn(
      "border transition-colors",
      selected
        ? cn("border-slate-700/80", surfaceClass("selection"), "text-surround-fg shadow-sm")
        : cn("border-transparent text-fg-muted", hoverSurfaceClass("selection"), "hover:text-surround-fg"),
    );
  }
  return selected
    ? cn(surfaceClass("selection"), "text-surround-fg")
    : cn("text-fg-muted", hoverSurfaceClass("selection"));
}

export function listRowHoverClass(shade?: 40 | 80): string {
  return hoverSurfaceClass("selection", shade);
}
