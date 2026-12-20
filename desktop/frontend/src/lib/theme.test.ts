import { describe, expect, it } from "vitest";
import type { ThemeInfo } from "../types/theme";
import { themeCssVars } from "./theme";

const rosePine: ThemeInfo = {
  name: "rose-pine",
  appearance: "dark",
  accent: "purple",
  gray: "mauve",
  headingHex: "#c4a7e7",
  surroundBgHex: "#1f1d2e",
  conversationBgHex: "#191724",
};

describe("themeCssVars", () => {
  it("maps the TUI two-surface model onto the desktop tokens", () => {
    const vars = themeCssVars(rosePine);
    expect(vars["--color-canvas"]).toBe("#1f1d2e");
    expect(vars["--color-conversation"]).toBe("#191724");
    // Surface and panel are lighter than the surround in a dark theme.
    expect(vars["--color-surface"]).not.toBe("#1f1d2e");
    expect(vars["--color-panel"]).not.toBe("#1f1d2e");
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
});
