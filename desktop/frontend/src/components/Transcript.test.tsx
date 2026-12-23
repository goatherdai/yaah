// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import type { ConversationItem } from "../lib/conversation/reducer";
import { Transcript } from "./Transcript";

afterEach(cleanup);

const items: ConversationItem[] = [{ kind: "user", id: "u1", text: "hello there" }];

function renderTranscript(wide?: boolean) {
  return render(
    <Transcript items={items} sessionId="sess-1" error={null} stopReason={null} zoomLevel={1} wide={wide} />,
  );
}

// When both side panes are collapsed the transcript may use more of the window,
// but only past the xl breakpoint: on a narrow window the extra room is not
// there to take, and a wider measure would just shorten the reading column.
describe("Transcript measure", () => {
  it("keeps the reading column at max-w-4xl while a side pane is open", () => {
    renderTranscript();
    const list = screen.getByTestId("transcript-list");
    expect(list.className).toContain("max-w-4xl");
    expect(list.className).not.toContain("xl:max-w-5xl");
    expect(list.className).not.toContain("2xl:max-w-6xl");
  });

  // The composer renders a px-4 surface around its max-w-4xl column, so the
  // gutter has to live on the transcript's scroll container and the list must
  // carry no horizontal padding of its own — otherwise card edges sit inside
  // the prompt box's edges at every width.
  it("matches the composer's gutter so card edges align with the prompt box", () => {
    renderTranscript();
    expect(screen.getByTestId("transcript").className).toContain("px-4");
    const list = screen.getByTestId("transcript-list");
    expect(/\b(px|pl|pr)-[0-9]/.test(list.className)).toBe(false);
  });

  it("widens in steps on wide screens when the side panes are collapsed", () => {
    renderTranscript(true);
    const list = screen.getByTestId("transcript-list");
    expect(list.className).toContain("max-w-4xl");
    expect(list.className).toContain("xl:max-w-5xl");
    expect(list.className).toContain("2xl:max-w-6xl");
  });
});
