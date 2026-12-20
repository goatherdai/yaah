import { Tooltip } from "@radix-ui/themes";
import { RING_CIRCUMFERENCE, RING_RADIUS, RING_SIZE, RING_STROKE, contextRing } from "../lib/context-ring";

// Severity → palette. The bands reuse the app's existing status colours:
// emerald for a healthy window (SessionRow's activity dot, DiffView's
// additions), amber for the warning band (needs-attention dot, truncation
// notes), rose for critical (error surfaces).
const SEVERITY_CLASSES: Record<string, { arc: string; text: string }> = {
  normal: { arc: "text-status-success", text: "text-fg-muted" },
  warning: { arc: "text-status-warning", text: "text-status-warning" },
  critical: { arc: "text-status-danger", text: "text-status-danger" },
};

/**
 * The prompt's context-usage ring: an SVG arc showing how full the model's
 * context window is, with the percentage beside it, pinned to the prompt's
 * top-right corner. All the percentage, threshold and wording logic lives in
 * lib/context-ring; this component only paints it.
 *
 * Without a reported window size the ring is indeterminate — a neutral track
 * and no percentage — so a driver that never reports `size` still gets a
 * usable badge instead of a misleading 0%.
 */
export function ContextRing({ usage }: { usage: { used?: number; size?: number } | null }) {
  const ring = contextRing(usage);
  const palette = SEVERITY_CLASSES[ring.severity];
  const center = RING_SIZE / 2;

  return (
    <Tooltip content={ring.detail}>
      <span
        role="img"
        tabIndex={0}
        aria-label={ring.label ?? "Context usage not reported"}
        data-testid="context-ring"
        data-severity={ring.severity}
        className="inline-flex items-center gap-1.5 rounded-full px-1 py-0.5 outline-none focus-visible:ring-2 focus-visible:ring-sky-500/40"
      >
        <svg
          aria-hidden="true"
          width={RING_SIZE}
          height={RING_SIZE}
          viewBox={`0 0 ${RING_SIZE} ${RING_SIZE}`}
          className={ring.known ? palette.arc : "text-fg-faint"}
        >
          <circle
            cx={center}
            cy={center}
            r={RING_RADIUS}
            fill="none"
            stroke="currentColor"
            strokeWidth={RING_STROKE}
            className="opacity-20"
          />
          {ring.known && (
            <circle
              cx={center}
              cy={center}
              r={RING_RADIUS}
              fill="none"
              stroke="currentColor"
              strokeWidth={RING_STROKE}
              strokeLinecap="round"
              strokeDasharray={RING_CIRCUMFERENCE}
              strokeDashoffset={ring.dashOffset}
              // Start the arc at twelve o'clock: the default circle origin is
              // three o'clock, a quarter turn clockwise from where a gauge reads.
              transform={`rotate(-90 ${center} ${center})`}
            />
          )}
        </svg>
        {ring.percent !== undefined && (
          <span className={`text-[10px] tabular-nums ${palette.text}`}>{ring.percent}%</span>
        )}
      </span>
    </Tooltip>
  );
}
