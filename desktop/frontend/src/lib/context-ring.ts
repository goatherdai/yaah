// The context-usage ring is a pure view model: the ACP `usage_update` event
// reports how much of the model's context window the conversation occupies,
// and the header paints that as a percentage of a small ring. Everything the
// component needs — the clamped percentage, the severity band, the arc
// geometry, and the tooltip/label wording — is derived here so the component
// stays a renderer.

export type ContextSeverity = "normal" | "warning" | "critical";

// Thresholds in percent of the window. Warning is the "start planning a
// compaction" band, critical the "compaction is due" one.
export const CONTEXT_WARNING_PERCENT = 70;
export const CONTEXT_CRITICAL_PERCENT = 90;

// Ring geometry, in SVG user units. The circle is drawn in a 24×24 box so the
// header slot does not shift when usage appears; the stroke is inset by half
// its width so the arc stays inside the viewBox.
export const RING_SIZE = 24;
export const RING_STROKE = 3;
export const RING_RADIUS = (RING_SIZE - RING_STROKE) / 2;
export const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS;

export interface ContextRing {
  // known is false when the event reported no window size: there is no
  // percentage to show and the ring paints a neutral track instead.
  known: boolean;
  used?: number;
  size?: number;
  // percent is the clamped 0–100 share of the window; undefined when unknown.
  percent?: number;
  severity: ContextSeverity;
  // dashOffset is the stroke-dashoffset that hides all but the arc worth
  // `percent` of RING_CIRCUMFERENCE.
  dashOffset: number;
  // label is the accessible name, or undefined for the indeterminate ring.
  label?: string;
  // detail is the tooltip body, e.g. "Context 42% · 84k / 200k".
  detail: string;
}

// formatContextCount abbreviates a token count the way the tooltip reads:
// 999 → "999", 84_000 → "84k", 1_250_000 → "1.25M". A rounded 1000 carries
// into the next unit ("999_500" → "1M") rather than printing "1000k".
export function formatContextCount(value: number): string {
  if (!Number.isFinite(value) || value < 0) return "0";
  const rounded = Math.round(value);
  if (rounded < 1_000) return String(rounded);
  if (rounded < 1_000_000) {
    const tenths = Math.round(rounded / 100) / 10;
    // 999_500 rounds to 999.5k, which is within a hair of the next unit; carry
    // to 1M rather than print four significant digits.
    return tenths < 999.5 ? `${tenths}k` : "1M";
  }
  const hundredths = Math.round(rounded / 10_000) / 100;
  return hundredths < 1_000 ? `${hundredths}M` : "1B";
}

export function contextSeverity(percent: number): ContextSeverity {
  if (percent >= CONTEXT_CRITICAL_PERCENT) return "critical";
  if (percent >= CONTEXT_WARNING_PERCENT) return "warning";
  return "normal";
}

// contextRing turns the reducer's `usage` slice into the ring's view model.
// A missing or non-positive window size leaves the ring indeterminate: the
// used count alone says nothing about how full the window is.
export function contextRing(usage: { used?: number; size?: number } | null | undefined): ContextRing {
  const used = typeof usage?.used === "number" && Number.isFinite(usage.used) ? Math.max(usage.used, 0) : undefined;
  const size = typeof usage?.size === "number" && Number.isFinite(usage.size) ? usage.size : undefined;
  const known = size !== undefined && size > 0;

  if (!known) {
    const detail = used === undefined ? "Context usage not reported yet" : `Context ${formatContextCount(used)} used`;
    return { known: false, used, size, severity: "normal", dashOffset: RING_CIRCUMFERENCE, detail };
  }

  const raw = used === undefined ? 0 : (used / size) * 100;
  const percent = Math.min(100, Math.max(0, raw));
  // The badge rounds for display: 99.6% must read as 100%, not 99%.
  const shown = Math.round(percent);
  const severity = contextSeverity(shown);
  const amounts =
    used === undefined ? formatContextCount(size) : `${formatContextCount(used)} / ${formatContextCount(size)}`;
  return {
    known: true,
    used,
    size,
    percent: shown,
    severity,
    dashOffset: RING_CIRCUMFERENCE * (1 - percent / 100),
    label: `Context used: ${shown}%`,
    detail: `Context ${shown}% · ${amounts}`,
  };
}
