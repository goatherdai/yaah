import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from "react";
import { cn } from "./cn";

/**
 * The trailing controls a list row reveals on hover. Every list that uses it
 * shares one treatment:
 *
 *  - they overlay the row's right end instead of taking a column of their
 *    own: an in-flow cluster shortened every title, and an in-flow-on-
 *    selection cluster left the active row's text ending at a measured
 *    boundary;
 *  - their backdrop is a fade of the row's selection colour rather than an
 *    opaque box, so the title slips under the icons instead of stopping dead
 *    at a hard edge;
 *  - only the controls take pointer events, so a click on the fade still
 *    reaches the row beneath;
 *  - `shown` keeps them on show, for the row that is already selected.
 *
 * The row itself must be the `group` their reveal hangs off, and must be
 * `relative`.
 */
export function RowActions({
  shown = false,
  className,
  children,
}: {
  shown?: boolean;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div
      className={cn(
        "pointer-events-none absolute right-1 top-1/2 flex -translate-y-1/2 items-center rounded-md",
        // The fade is exactly the pl-5 gutter however many controls sit in it:
        // the solid stop is measured back from the box's right edge, so the
        // title starts slipping under the icons rather than under a boundary
        // that moves with the cluster's width.
        "bg-linear-to-l from-selection from-[calc(100%-1.25rem)] to-transparent pl-5 pr-0.5",
        "transition-opacity",
        shown
          ? "[&_button]:pointer-events-auto"
          : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 group-hover:[&_button]:pointer-events-auto group-focus-within:[&_button]:pointer-events-auto",
        className,
      )}
    >
      {children}
    </div>
  );
}

/** How a revealed control answers a hover: a colour, never a surface. */
export type RowActionTone = "plain" | "warning" | "info" | "danger";

const TONES: Record<RowActionTone, string> = {
  plain: "hover:text-surround-fg",
  warning: "hover:text-status-warning",
  info: "hover:text-status-info",
  danger: "hover:bg-rose-500/15 hover:text-status-danger",
};

/**
 * One control inside RowActions. It is painted in the row's own foreground,
 * not the faint one: faint grey on the selection tint is ~1.2:1 — present and
 * clickable but impossible to see, which is what made the cluster read as
 * empty padding after a title.
 */
export const RowActionButton = forwardRef<
  HTMLButtonElement,
  ButtonHTMLAttributes<HTMLButtonElement> & { tone?: RowActionTone }
>(function RowActionButton({ tone = "plain", className, ...props }, ref) {
  return (
    <button
      ref={ref}
      type="button"
      className={cn("rounded p-1 text-surround-fg transition-colors", TONES[tone], className)}
      {...props}
    />
  );
});
