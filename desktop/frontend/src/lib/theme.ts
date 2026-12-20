import type { ThemeInfo } from "../types/theme";

// The desktop's surface tokens mirror the TUI's two-surface model:
// --color-canvas is the surround (window chrome), --color-conversation is the
// chat pane, and --color-surface / --color-panel are surround-derived tints
// that keep the subtle layering of the original dark palette. They are
// applied to :root at startup so Tailwind's bg-* utilities and the body
// background all resolve to the selected theme's colours.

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
  const md = theme.markdown;
  return {
    "--color-canvas": surround,
    "--color-conversation": conversation,
    "--color-surface": mixHex(surround, target, 0.05),
    "--color-panel": mixHex(surround, target, 0.1),
    "--color-conversation-surface": mixHex(conversation, target, 0.06),
    "--color-conversation-inset": mixHex(conversation, "#000000", 0.35),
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
