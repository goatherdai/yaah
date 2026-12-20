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
    // Surface and panel are lighter than the surround in a dark theme.
    expect(vars["--color-surface"]).not.toBe("#1f1d2e");
    expect(vars["--color-panel"]).not.toBe("#1f1d2e");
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

  it("publishes the markdown colours for the themed answer register", () => {
    const vars = themeCssVars(rosePine);
    expect(vars["--md-heading-1"]).toBe("#ebbcba");
    expect(vars["--md-heading-6"]).toBe("#c4a7e7");
    expect(vars["--md-link"]).toBe("#9ccfd8");
    expect(vars["--md-code-fg"]).toBe("#31748f");
    expect(vars["--md-quote-fg"]).toBe("#908caa");
    expect(vars["--md-hr"]).toBe("#6e6a86");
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
