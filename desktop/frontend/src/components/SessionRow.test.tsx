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

// The revealed controls would otherwise sit in flow at opacity-0 and reserve
// a ~84px column after every title, which is the bug these guard.
describe("SessionRow action cluster", () => {
  it("overlays the row instead of reserving space while hidden", () => {
    renderRow();
    const cluster = screen.getByLabelText("Pin session fix the flaky test").parentElement;
    expect(cluster?.className).toContain("absolute");
    expect(cluster?.className).toContain("pointer-events-none");
    expect(cluster?.className).toContain("opacity-0");
    expect(cluster?.className).toContain("group-hover:opacity-100");
  });

  it("keeps the visible cluster in flow for the active or pinned row", () => {
    const { unmount } = renderRow({ active: true });
    const activeCluster = screen.getByLabelText("Pin session fix the flaky test").parentElement;
    expect(activeCluster?.className).toContain("shrink-0");
    expect(activeCluster?.className).not.toContain("absolute");
    expect(activeCluster?.className).not.toContain("pointer-events-none");
    unmount();

    renderRow({ pinned: true });
    const pinnedCluster = screen.getByLabelText("Unpin session fix the flaky test").parentElement;
    expect(pinnedCluster?.className).toContain("shrink-0");
    expect(pinnedCluster?.className).not.toContain("absolute");
  });

  it("leaves the title button with its plain padding, not a reserved gutter", () => {
    renderRow();
    const open = screen.getByTitle("fix the flaky test");
    expect(open.className).toBe("min-w-0 flex-1 px-2.5 py-2 text-left");
  });
});
