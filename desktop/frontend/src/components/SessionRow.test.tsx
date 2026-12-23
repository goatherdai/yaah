// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { SessionRow } from "./SessionRow";
import type { SessionSummary } from "../types/session";

vi.mock("../state/workbench", () => ({
  useActions: () => ({
    openSession: vi.fn(async () => {}),
    deleteSession: vi.fn(async () => {}),
    applySessionMeta: vi.fn(async () => {}),
  }),
}));

afterEach(cleanup);

const session: SessionSummary = { sessionId: "sess-1", title: "fix the flaky test" };

function renderRow(props: Partial<Parameters<typeof SessionRow>[0]> = {}) {
  return render(
    <SessionRow
      session={session}
      name="fix the flaky test"
      active={false}
      pinned={false}
      archived={false}
      running={false}
      attention={false}
      unread={false}
      {...props}
    />,
  );
}

// The controls must never take a column of their own — an in-flow cluster
// shortened every title, and an in-flow-on-selection cluster left the active
// row's text ending at a measured boundary. They always overlay the row's
// right end over a fade of the selection colour instead.
describe("SessionRow action cluster", () => {
  it("overlays the row instead of reserving space while hidden", () => {
    renderRow();
    const cluster = screen.getByLabelText("Pin session fix the flaky test").parentElement;
    expect(cluster?.className).toContain("absolute");
    expect(cluster?.className).toContain("pointer-events-none");
    expect(cluster?.className).toContain("opacity-0");
    expect(cluster?.className).toContain("group-hover:opacity-100");
  });

  it("stays an overlay on the active and pinned rows, so their titles keep the full width", () => {
    const { unmount } = renderRow({ active: true });
    const activeCluster = screen.getByLabelText("Pin session fix the flaky test").parentElement;
    expect(activeCluster?.className).toContain("absolute");
    expect(activeCluster?.className).not.toContain("shrink-0");
    expect(activeCluster?.className).not.toContain("opacity-0");
    expect(activeCluster?.className).toContain("[&_button]:pointer-events-auto");
    unmount();

    renderRow({ pinned: true });
    const pinnedCluster = screen.getByLabelText("Unpin session fix the flaky test").parentElement;
    expect(pinnedCluster?.className).toContain("absolute");
    expect(pinnedCluster?.className).not.toContain("shrink-0");
    expect(pinnedCluster?.className).not.toContain("opacity-0");
    expect(pinnedCluster?.className).toContain("[&_button]:pointer-events-auto");
  });

  // The fade is decoration only: a click on it has to reach the row beneath,
  // and the icons have to be painted in a foreground that reads against the
  // selection tint (faint icons there were invisible, which is what made the
  // cluster look like empty padding).
  it("passes clicks through the fade and paints the icons in the row's own foreground", () => {
    renderRow({ active: true });
    const cluster = screen.getByLabelText("Pin session fix the flaky test").parentElement;
    expect(cluster?.className).toContain("pointer-events-none");
    expect(screen.getByLabelText("Pin session fix the flaky test").className).toContain("text-surround-fg");
    expect(screen.getByLabelText("Pin session fix the flaky test").className).not.toContain("text-fg-faint");
  });

  it("fades the title's tail under the icons instead of cutting it at a hard edge", () => {
    renderRow();
    const cluster = screen.getByLabelText("Pin session fix the flaky test").parentElement;
    expect(cluster?.className).toContain("bg-linear-to-l");
    expect(cluster?.className).toContain("from-selection");
    expect(cluster?.className).toContain("to-transparent");
  });

  it("leaves the title button with its plain padding, not a reserved gutter", () => {
    renderRow();
    const open = screen.getByTitle("fix the flaky test");
    expect(open.className).toBe("min-w-0 flex-1 px-2.5 py-2 text-left");
  });
});
