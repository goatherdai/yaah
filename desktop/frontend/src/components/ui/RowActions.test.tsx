// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { RowActionButton, RowActions } from "./RowActions";

afterEach(cleanup);

// Session rows and workspace rows share this control cluster; these guard the
// treatment both of them rely on.
describe("RowActions", () => {
  it("overlays the row on a fade of the selection colour, never in flow", () => {
    render(
      <RowActions>
        <RowActionButton aria-label="Pin">x</RowActionButton>
      </RowActions>,
    );
    const cluster = screen.getByLabelText("Pin").parentElement;
    expect(cluster?.className).toContain("absolute");
    expect(cluster?.className).toContain("bg-linear-to-l");
    expect(cluster?.className).toContain("from-selection");
    expect(cluster?.className).toContain("to-transparent");
    expect(cluster?.className).not.toContain("shrink-0");
  });

  it("reveals on row hover and focus, and keeps the fade click-through", () => {
    render(
      <RowActions>
        <RowActionButton aria-label="Pin">x</RowActionButton>
      </RowActions>,
    );
    const cluster = screen.getByLabelText("Pin").parentElement;
    expect(cluster?.className).toContain("pointer-events-none");
    expect(cluster?.className).toContain("opacity-0");
    expect(cluster?.className).toContain("group-hover:opacity-100");
    expect(cluster?.className).toContain("group-focus-within:opacity-100");
    expect(cluster?.className).toContain("group-hover:[&_button]:pointer-events-auto");
    expect(cluster?.className).toContain("group-focus-within:[&_button]:pointer-events-auto");
  });

  it("keeps the controls on show, still clickable, for the selected row", () => {
    render(
      <RowActions shown>
        <RowActionButton aria-label="Pin">x</RowActionButton>
      </RowActions>,
    );
    const cluster = screen.getByLabelText("Pin").parentElement;
    expect(cluster?.className).toContain("absolute");
    expect(cluster?.className).toContain("[&_button]:pointer-events-auto");
    expect(cluster?.className).not.toContain("opacity-0");
  });

  it("paints the controls in the row's foreground so they read on the tint", () => {
    render(
      <RowActions shown>
        <RowActionButton aria-label="Pin">x</RowActionButton>
      </RowActions>,
    );
    const button = screen.getByLabelText("Pin");
    expect(button.className).toContain("text-surround-fg");
    expect(button.className).not.toContain("text-fg-faint");
    expect(button.getAttribute("type")).toBe("button");
  });

  it("gives each tone its own hover colour and a danger hover surface only", () => {
    render(
      <RowActions shown>
        <RowActionButton aria-label="Pin" tone="warning">
          x
        </RowActionButton>
        <RowActionButton aria-label="Rename" tone="info">
          x
        </RowActionButton>
        <RowActionButton aria-label="Archive">x</RowActionButton>
        <RowActionButton aria-label="Delete" tone="danger">
          x
        </RowActionButton>
      </RowActions>,
    );
    expect(screen.getByLabelText("Pin").className).toContain("hover:text-status-warning");
    expect(screen.getByLabelText("Rename").className).toContain("hover:text-status-info");
    expect(screen.getByLabelText("Archive").className).toContain("hover:text-surround-fg");
    expect(screen.getByLabelText("Delete").className).toContain("hover:text-status-danger");
    expect(screen.getByLabelText("Delete").className).toContain("hover:bg-rose-500/15");
  });
});
