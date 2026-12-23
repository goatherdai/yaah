// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { cn } from "./cn";
import { Card } from "./Card";
import { listRowClass, listRowHoverClass } from "./ListRow";
import { SectionHeader, sectionHeaderClass } from "./SectionHeader";
import { Surface, hoverSurfaceClass, surfaceClass, type SurfaceShade, type SurfaceTone } from "./Surface";

afterEach(cleanup);

// Build expected utilities from the theme token names rather than repeating
// the production class literals in this test file.
const background = (token: string, shade?: number) => `bg-${token}${shade === undefined ? "" : `/${shade}`}`;
const hoverBackground = (token: string, shade?: number) => `hover:${background(token, shade)}`;
// Class order is an implementation detail (Tailwind ignores it); compare sorted sets.
const sortedClasses = (value: string) => value.split(/\s+/).filter(Boolean).sort();

describe("cn", () => {
  it("joins only truthy string fragments", () => {
    expect(cn("one", false, null, undefined, "two", "")).toBe("one two");
  });
});

describe("Surface", () => {
  it("owns the complete tone-to-token mapping", () => {
    const tones: Array<[SurfaceTone, string]> = [
      ["pane", "surround-pane"],
      ["pane-header", "pane-header"],
      ["panel", "surround-panel"],
      ["conversation", "conversation"],
      ["conversation-surface", "conversation-surface"],
      ["conversation-inset", "conversation-inset"],
      ["selection", "selection"],
    ];
    for (const [tone, token] of tones) {
      expect(surfaceClass(tone)).toBe(background(token));
      expect(hoverSurfaceClass(tone)).toBe(hoverBackground(token));
    }
  });

  it("supports every opacity shade used by the migrated components", () => {
    const shades: SurfaceShade[] = [40, 45, 50, 55, 60, 65, 75, 80, 95];
    for (const shade of shades) {
      expect(surfaceClass("panel", shade)).toBe(background("surround-panel", shade));
      expect(surfaceClass("conversation-surface", shade)).toBe(background("conversation-surface", shade));
      expect(hoverSurfaceClass("selection", shade)).toBe(hoverBackground("selection", shade));
    }
  });

  it("renders a div with passthrough props and caller classes", () => {
    render(
      <Surface tone="pane-header" shade={65} className="px-3" data-testid="surface" aria-label="header surface">
        content
      </Surface>,
    );
    const element = screen.getByTestId("surface");
    expect(element.tagName).toBe("DIV");
    expect(element.getAttribute("aria-label")).toBe("header surface");
    expect(element.className).toBe(`${background("pane-header", 65)} px-3`);
    expect(element.textContent).toBe("content");
  });

  it("can preserve a semantic container element", () => {
    render(
      <Surface as="main" tone="conversation" data-testid="surface">
        conversation
      </Surface>,
    );
    expect(screen.getByTestId("surface").tagName).toBe("MAIN");
  });
});

describe("Card", () => {
  it("defaults to the raised surround-panel settings card", () => {
    render(<Card data-testid="card">settings</Card>);
    expect(sortedClasses(screen.getByTestId("card").className)).toEqual(
      sortedClasses(`rounded-lg border border-slate-800/80 ${background("surround-panel", 60)}`),
    );
  });

  it("reproduces the larger info/tasks section card", () => {
    render(
      <Card as="section" shade={50} radius="xl" className="p-3.5" data-testid="card">
        info
      </Card>,
    );
    const card = screen.getByTestId("card");
    expect(card.tagName).toBe("SECTION");
    expect(sortedClasses(card.className)).toEqual(
      sortedClasses(`rounded-xl border border-slate-800/80 ${background("surround-panel", 50)} p-3.5`),
    );
  });

  it("keeps conversation cards on conversation-surface, not surround-panel", () => {
    render(
      <Card tone="conversation-surface" shade={55} radius="xl" border="slate-800/90" data-testid="card">
        transcript
      </Card>,
    );
    const className = screen.getByTestId("card").className;
    expect(className).toContain(background("conversation-surface", 55));
    expect(className).toContain("border-slate-800/90");
    expect(className).not.toContain(background("surround-panel"));
  });

  it("supports conversation-inset cards", () => {
    render(
      <Card tone="conversation-inset" shade={75} data-testid="card">
        inset
      </Card>,
    );
    expect(screen.getByTestId("card").className).toContain(background("conversation-inset", 75));
  });

  it("folds the unfilled dashed empty state into the same primitive", () => {
    render(
      <Card as="p" dashed className="p-3 text-fg-faint" data-testid="card">
        empty
      </Card>,
    );
    const card = screen.getByTestId("card");
    expect(card.tagName).toBe("P");
    expect(card.className).toBe("rounded-lg border border-dashed border-slate-800/80 p-3 text-fg-faint");
    expect(card.className).not.toContain("bg-");
  });

  it("supports pill cards without changing their border or radius", () => {
    render(
      <Card tone="conversation-surface" shade={50} radius="full" border="slate-800" data-testid="card">
        hint
      </Card>,
    );
    expect(sortedClasses(screen.getByTestId("card").className)).toEqual(
      sortedClasses(`rounded-full border border-slate-800 ${background("conversation-surface", 50)}`),
    );
  });
});

describe("list rows", () => {
  it("locks the plain selected and idle button-row styles", () => {
    expect(listRowClass(true)).toBe(`${background("selection")} text-surround-fg`);
    expect(listRowClass(false)).toBe(`text-fg-muted ${hoverBackground("selection")}`);
  });

  it("locks the bordered sidebar selected and idle styles", () => {
    expect(listRowClass(true, "bordered")).toBe(
      `border transition-colors border-slate-700/80 ${background("selection")} text-surround-fg shadow-sm`,
    );
    expect(listRowClass(false, "bordered")).toBe(
      `border transition-colors border-transparent text-fg-muted ${hoverBackground("selection")} hover:text-surround-fg`,
    );
  });

  it("locks the git row's separate selected border shade", () => {
    expect(listRowClass(true, "git")).toBe(
      `border border-transparent transition-colors ${hoverBackground("selection")} border-slate-700/60 ${background("selection")}`,
    );
    expect(listRowClass(false, "git")).toBe(
      `border border-transparent transition-colors ${hoverBackground("selection")}`,
    );
  });

  it("locks the translucent hover rows and icon-button hover", () => {
    expect(listRowHoverClass(40)).toBe(hoverBackground("selection", 40));
    expect(listRowHoverClass(80)).toBe(hoverBackground("selection", 80));
    expect(listRowHoverClass()).toBe(hoverBackground("selection"));
  });
});

describe("SectionHeader", () => {
  it("owns the standard uppercase label", () => {
    expect(sectionHeaderClass()).toBe("text-[10px] font-semibold uppercase tracking-[0.14em] text-fg-faint");
    expect(sectionHeaderClass({ tone: "muted" })).toBe(
      "text-[10px] font-semibold uppercase tracking-[0.14em] text-fg-muted",
    );
  });

  it("preserves compact and unweighted existing labels", () => {
    expect(sectionHeaderClass({ size: 9 })).toBe("text-[9px] font-semibold uppercase tracking-[0.14em] text-fg-faint");
    expect(sectionHeaderClass({ weight: "normal" })).toBe("text-[10px] uppercase tracking-[0.14em] text-fg-faint");
    expect(sectionHeaderClass({ weight: "medium" })).toBe(
      "text-[10px] font-medium uppercase tracking-[0.14em] text-fg-faint",
    );
  });

  it("renders the requested element and keeps layout classes", () => {
    render(
      <SectionHeader as="h3" tone="muted" className="mb-3 flex" data-testid="heading">
        Workspace
      </SectionHeader>,
    );
    const heading = screen.getByTestId("heading");
    expect(heading.tagName).toBe("H3");
    expect(heading.className).toBe("text-[10px] font-semibold uppercase tracking-[0.14em] text-fg-muted mb-3 flex");
    expect(heading.textContent).toBe("Workspace");
  });
});
