// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { Markdown } from "./Markdown";

const { openExternalURL } = vi.hoisted(() => ({
  openExternalURL: vi.fn(async (_url: string) => {}),
}));

vi.mock("../../bindings/github.com/goatherdai/yaah/desktop/desktopbridge.js", () => ({
  OpenExternalURL: (url: string) => openExternalURL(url),
}));

afterEach(() => {
  cleanup();
  openExternalURL.mockClear();
});

describe("Markdown links", () => {
  it("opens http(s) links in the system browser instead of navigating", () => {
    render(<Markdown text="see [the docs](https://example.com/docs)" />);
    fireEvent.click(screen.getByRole("link", { name: "the docs" }));
    expect(openExternalURL).toHaveBeenCalledWith("https://example.com/docs");
  });

  it("swallows non-http(s) links rather than handing them to the bridge", () => {
    render(<Markdown text="mail [me](mailto:hi@example.com)" />);
    fireEvent.click(screen.getByRole("link", { name: "me" }));
    expect(openExternalURL).not.toHaveBeenCalled();
  });
});
