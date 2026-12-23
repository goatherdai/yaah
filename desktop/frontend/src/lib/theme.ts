import type { ThemeInfo } from "../types/theme";

// The desktop's surface tokens mirror the TUI's two-surface model:
// --color-canvas is the surround (window chrome), --color-conversation is the
// chat pane, and --color-surround-pane / --color-surround-panel are
// surround-derived tints that keep the subtle layering of the original dark
// palette. They are applied to :root at startup so Tailwind's bg-* utilities
// and the body background all resolve to the selected theme's colours.

const FALLBACK_SURROUND = "#080d18";

// The look used before the bridge resolves, or when it cannot: the desktop's
// original dark palette. Tool colours stay muted grey here (empty map + slate
// fallback), matching the pre-theme render.
export const fallbackTheme: ThemeInfo = {
  name: "default",
  appearance: "dark",
  accent: "sky",
  gray: "slate",
  headingHex: "#00ffff",
  surroundBgHex: "#262626",
  conversationBgHex: "#080d18",
  conversationFgHex: "#e2e8f0",
  surroundFgHex: "#e2e8f0",
  secondaryHex: "#94a3b8",
  dimHex: "#64748b",
  surroundPaneHex: "",
  paneHeaderHex: "",
  surroundPanelHex: "",
  conversationSurfaceHex: "",
  conversationInsetHex: "",
  selectionHex: "",
  statusSuccessHex: "",
  statusDangerHex: "",
  statusInfoHex: "",
  statusWarningHex: "",
  user: "#0284c7",
  markdown: {
    headings: ["#00ffff", "#00ffff", "#00ffff", "#00ffff", "#00ffff", "#00ffff"],
    link: "#00ffff",
    codeFg: "#cc99ff",
    quoteFg: "#9988bb",
    hr: "#888888",
  },
  toolColors: {},
  mcpTool: "#64748b",
};

/** The per-tool colour the TUI paints a tool block's label with. */
export function toolColor(name: string, theme: ThemeInfo): string {
  return theme.toolColors[name.toLowerCase()] ?? theme.mcpTool;
}

/**
 * The user prompt bubble follows the theme's user colour. The TUI paints user
 * text in `user`, but the desktop's bubble is a filled surface: a light user
 * colour (rose-pine #ebbcba) reads best as a tinted bubble with that colour as
 * text, while a dark/saturated one (the default #ff00ff, the pre-theme sky
 * #0284c7) keeps the filled bubble with white text.
 */
export function userBubbleColors(user: string): { backgroundColor: string; color: string } {
  const rgb = hexToRgb(user);
  if (!rgb || relativeLuminance(rgb) > 0.5) {
    return { backgroundColor: rgba(rgb ?? [2, 132, 199], 0.16), color: user || "#38bdf8" };
  }
  return { backgroundColor: user, color: "#ffffff" };
}

function rgba(rgb: [number, number, number], alpha: number): string {
  return `rgba(${rgb[0]}, ${rgb[1]}, ${rgb[2]}, ${alpha})`;
}

function relativeLuminance([r, g, b]: [number, number, number]): number {
  const f = (v: number) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
}

/** True when a hex colour reads as a light surface, so text laid over it must
 * be dark. Mirrors the Go bridge's appearanceOf luminance threshold. */
function isLightHex(hex: string): boolean {
  const rgb = hexToRgb(hex);
  return rgb !== null && relativeLuminance(rgb) > 0.55;
}

function hexToRgb(hex: string): [number, number, number] | null {
  const match = /^#([0-9a-fA-F]{6})$/.exec(hex);
  if (!match) return null;
  const value = parseInt(match[1], 16);
  return [(value >> 16) & 0xff, (value >> 8) & 0xff, value & 0xff];
}

function mixHex(base: string, target: string, amount: number): string {
  const from = hexToRgb(base);
  const to = hexToRgb(target);
  if (!from || !to) return base;
  const mixed = from.map((channel, i) => Math.round(channel + (to[i] - channel) * amount));
  return `#${mixed.map((channel) => channel.toString(16).padStart(2, "0")).join("")}`;
}

export function themeCssVars(theme: ThemeInfo): Record<string, string> {
  const surround = hexToRgb(theme.surroundBgHex) ? theme.surroundBgHex : FALLBACK_SURROUND;
  const conversation = hexToRgb(theme.conversationBgHex) ? theme.conversationBgHex : surround;
  // Surface and panel sit above the canvas: lighter in dark themes, darker in
  // light ones, so the layering direction survives an appearance flip.
  const target = theme.appearance === "light" ? "#000000" : "#ffffff";
  const conversationIsLight = isLightHex(conversation);
  const lightFg = "#1e293b";
  const lightMuted = "#475569";
  const md = theme.markdown;
  // Selection is tinted with the theme's heading colour — the same source the
  // Radix accent scale is picked from — so list selections read as the theme's
  // primary colour instead of a neutral grey.
  const accent = hexToRgb(theme.headingHex) ? theme.headingHex : "#8e4ec6";
  return {
    "--color-canvas": surround,
    "--color-conversation": conversation,
    "--color-surround-pane": theme.surroundPaneHex || mixHex(surround, target, 0.05),
    "--color-pane-header":
      theme.paneHeaderHex || mixHex(surround, "#000000", theme.appearance === "light" ? 0.06 : 0.5),
    "--color-surround-panel": theme.surroundPanelHex || mixHex(surround, target, 0.1),
    "--color-conversation-surface": theme.conversationSurfaceHex || mixHex(conversation, target, 0.06),
    "--color-conversation-inset":
      theme.conversationInsetHex || mixHex(conversation, "#000000", conversationIsLight ? 0.06 : 0.35),
    "--color-selection": theme.selectionHex || mixHex(surround, accent, theme.appearance === "light" ? 0.14 : 0.35),
    "--color-conversation-fg": theme.conversationFgHex || (conversationIsLight ? lightFg : "#e2e8f0"),
    "--color-surround-fg": theme.surroundFgHex || (theme.appearance === "light" ? lightFg : "#e2e8f0"),
    "--color-fg-muted": theme.secondaryHex || (conversationIsLight ? lightMuted : "#94a3b8"),
    "--color-fg-faint": theme.dimHex || "#64748b",
    "--color-status-success": theme.statusSuccessHex || (conversationIsLight ? "#15803d" : "#6ee7b7"),
    "--color-status-danger": theme.statusDangerHex || (conversationIsLight ? "#be123c" : "#fda4af"),
    "--color-status-info": theme.statusInfoHex || (conversationIsLight ? "#0369a1" : "#38bdf8"),
    "--color-status-warning": theme.statusWarningHex || (conversationIsLight ? "#b45309" : "#fcd34d"),
    "--md-heading-1": md.headings[0],
    "--md-heading-2": md.headings[1],
    "--md-heading-3": md.headings[2],
    "--md-heading-4": md.headings[3],
    "--md-heading-5": md.headings[4],
    "--md-heading-6": md.headings[5],
    "--md-link": md.link,
    "--md-code-fg": md.codeFg,
    "--md-quote-fg": md.quoteFg,
    "--md-hr": md.hr,
  };
}

export function applyThemeCss(theme: ThemeInfo): void {
  const root = document.documentElement;
  for (const [name, value] of Object.entries(themeCssVars(theme))) {
    root.style.setProperty(name, value);
  }
  root.style.setProperty("color-scheme", theme.appearance);
}
