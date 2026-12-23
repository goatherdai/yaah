import { describe, expect, it } from "vitest";
import type { ThemeInfo } from "../types/theme";
import { themeCssVars, toolColor, userBubbleColors } from "./theme";

const rosePine: ThemeInfo = {
  name: "rose-pine",
  appearance: "dark",
  accent: "purple",
  gray: "mauve",
  headingHex: "#c4a7e7",
  surroundBgHex: "#1f1d2e",
  conversationBgHex: "#191724",
  conversationFgHex: "#e0def4",
  surroundFgHex: "#e0def4",
  secondaryHex: "#908caa",
  dimHex: "#6e6a86",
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
  user: "#ebbcba",
  markdown: {
    headings: ["#ebbcba", "#f6c177", "#f6c177", "#31748f", "#9ccfd8", "#c4a7e7"],
    link: "#9ccfd8",
    codeFg: "#31748f",
    quoteFg: "#908caa",
    hr: "#6e6a86",
  },
  toolColors: { bash: "#31748f", read: "#9ccfd8" },
  mcpTool: "#c4a7e7",
};

describe("themeCssVars", () => {
  it("maps the TUI two-surface model onto the desktop tokens", () => {
    const vars = themeCssVars(rosePine);
    expect(vars["--color-canvas"]).toBe("#1f1d2e");
    expect(vars["--color-conversation"]).toBe("#191724");
    // Pane and panel are lighter than the surround in a dark theme.
    expect(vars["--color-surround-pane"]).not.toBe("#1f1d2e");
    expect(vars["--color-surround-panel"]).not.toBe("#1f1d2e");
    // Cards sit above the conversation; insets (code) sit below it.
    expect(vars["--color-conversation-surface"]).not.toBe(vars["--color-conversation"]);
    expect(vars["--color-conversation-inset"]).not.toBe(vars["--color-conversation"]);
  });

  it("falls back to the default canvas when the surround colour is empty", () => {
    const vars = themeCssVars({ ...rosePine, surroundBgHex: "", conversationBgHex: "" });
    expect(vars["--color-canvas"]).toBe("#080d18");
    expect(vars["--color-conversation"]).toBe("#080d18");
  });

  it("derives the conversation background from the surround when unset", () => {
    const vars = themeCssVars({ ...rosePine, conversationBgHex: "" });
    expect(vars["--color-conversation"]).toBe("#1f1d2e");
  });

  it("tints selection with the theme accent", () => {
    // rose-pine headingHex #c4a7e7 mixed into surround #1f1d2e at 35%.
    expect(themeCssVars(rosePine)["--color-selection"]).toBe("#594d6f");
  });

  it("publishes the markdown colours for the themed answer register", () => {
    const vars = themeCssVars(rosePine);
    expect(vars["--md-heading-1"]).toBe("#ebbcba");
    expect(vars["--md-heading-6"]).toBe("#c4a7e7");
    expect(vars["--md-link"]).toBe("#9ccfd8");
    expect(vars["--md-code-fg"]).toBe("#31748f");
    expect(vars["--md-quote-fg"]).toBe("#908caa");
    expect(vars["--md-hr"]).toBe("#6e6a86");
  });

  it("publishes the themed text hierarchy", () => {
    const vars = themeCssVars(rosePine);
    expect(vars["--color-conversation-fg"]).toBe("#e0def4");
    expect(vars["--color-surround-fg"]).toBe("#e0def4");
    expect(vars["--color-fg-muted"]).toBe("#908caa");
    expect(vars["--color-fg-faint"]).toBe("#6e6a86");
    // Status accents stay light on a dark conversation.
    expect(vars["--color-status-success"]).toBe("#6ee7b7");
    expect(vars["--color-status-danger"]).toBe("#fda4af");
  });

  it("reads dark-on-light for a light conversation (catppuccin-latte)", () => {
    const latte: ThemeInfo = {
      ...rosePine,
      appearance: "light",
      surroundBgHex: "#e6e9ef",
      conversationBgHex: "#eff1f5",
      conversationFgHex: "#4c4f69",
      surroundFgHex: "#4c4f69",
      secondaryHex: "#6c6f85",
      dimHex: "#9ca0b0",
    };
    const vars = themeCssVars(latte);
    expect(vars["--color-conversation-fg"]).toBe("#4c4f69");
    expect(vars["--color-fg-muted"]).toBe("#6c6f85");
    // Status accents switch to dark steps so they stay legible on light.
    expect(vars["--color-status-success"]).toBe("#15803d");
    expect(vars["--color-status-danger"]).toBe("#be123c");
    expect(vars["--color-status-info"]).toBe("#0369a1");
    expect(vars["--color-status-warning"]).toBe("#b45309");
    // The inset stays a subtle grey rather than a near-black recess.
    expect(vars["--color-conversation-inset"]).not.toBe(vars["--color-conversation"]);
    // Selection stands apart from the surface in both appearances.
    expect(vars["--color-selection"]).not.toBe(vars["--color-surround-pane"]);
  });

  it("prefers the theme's authorable surface and status colours", () => {
    const authored: ThemeInfo = {
      ...rosePine,
      surroundPaneHex: "#101010",
      paneHeaderHex: "#202020",
      surroundPanelHex: "#303030",
      conversationSurfaceHex: "#404040",
      conversationInsetHex: "#505050",
      selectionHex: "#606060",
      statusSuccessHex: "#107010",
      statusDangerHex: "#702020",
      statusInfoHex: "#207070",
      statusWarningHex: "#707020",
    };
    const vars = themeCssVars(authored);
    expect(vars["--color-surround-pane"]).toBe("#101010");
    expect(vars["--color-pane-header"]).toBe("#202020");
    expect(vars["--color-surround-panel"]).toBe("#303030");
    expect(vars["--color-conversation-surface"]).toBe("#404040");
    expect(vars["--color-conversation-inset"]).toBe("#505050");
    expect(vars["--color-selection"]).toBe("#606060");
    expect(vars["--color-status-success"]).toBe("#107010");
    expect(vars["--color-status-danger"]).toBe("#702020");
    expect(vars["--color-status-info"]).toBe("#207070");
    expect(vars["--color-status-warning"]).toBe("#707020");
    // Unrelated tokens still derive from the base surfaces.
    expect(vars["--color-canvas"]).toBe("#1f1d2e");
    expect(vars["--color-conversation"]).toBe("#191724");
  });

  it("resolves a tool's colour with the MCP fallback", () => {
    expect(toolColor("bash", rosePine)).toBe("#31748f");
    expect(toolColor("READ", rosePine)).toBe("#9ccfd8");
    expect(toolColor("some_server_tool", rosePine)).toBe("#c4a7e7");
  });

  it("styles the user bubble from the theme's user colour", () => {
    // Light user colours (rose-pine) become a tinted bubble with that colour
    // as text; dark/saturated ones keep a filled bubble with white text.
    const light = userBubbleColors("#ebbcba");
    expect(light.color).toBe("#ebbcba");
    expect(light.backgroundColor).toMatch(/rgba\(/);
    expect(userBubbleColors("#ff00ff")).toEqual({ backgroundColor: "#ff00ff", color: "#ffffff" });
    expect(userBubbleColors("#0284c7")).toEqual({ backgroundColor: "#0284c7", color: "#ffffff" });
  });
});
