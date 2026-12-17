// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { CommandPalette, type PaletteCommand } from "./CommandPalette";

afterEach(cleanup);

function commands(onSelect = vi.fn()): PaletteCommand[] {
  return [
    { id: "one", title: "First command", onSelect },
    { id: "two", title: "Second command", onSelect },
    { id: "three", title: "Third command", onSelect },
  ];
}

function renderPalette(overrides: Partial<Parameters<typeof CommandPalette>[0]> = {}) {
  const props = {
    open: true,
    commands: commands(),
    skills: [{ name: "skill-one", description: "Does one" }],
    onSelectSkill: vi.fn(),
    onClose: vi.fn(),
    ...overrides,
  };
  render(<CommandPalette {...props} />);
  return props;
}

describe("CommandPalette", () => {
  it("exposes a combobox with listbox options", () => {
    renderPalette();
    expect(screen.getByRole("combobox").getAttribute("aria-controls")).toBe("palette-list");
    expect(screen.getAllByRole("option")).toHaveLength(4); // three commands + one skill
  });

  it("moves the active option with the arrow keys and selects it with Enter", () => {
    const onSelect = vi.fn();
    renderPalette({ commands: commands(onSelect) });
    const input = screen.getByRole("combobox");

    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(screen.getByRole("option", { name: /Second command/ }).getAttribute("aria-selected")).toBe("true");

    fireEvent.keyDown(input, { key: "Enter" });
    expect(onSelect).toHaveBeenCalledTimes(1);
  });

  it("wraps around at both ends and honours Home/End", () => {
    renderPalette();
    const input = screen.getByRole("combobox");

    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(screen.getByRole("option", { name: /skill-one/ }).getAttribute("aria-selected")).toBe("true");

    fireEvent.keyDown(input, { key: "Home" });
    expect(screen.getByRole("option", { name: /First command/ }).getAttribute("aria-selected")).toBe("true");

    fireEvent.keyDown(input, { key: "End" });
    expect(screen.getByRole("option", { name: /skill-one/ }).getAttribute("aria-selected")).toBe("true");
  });

  it("selects a skill through the keyboard", () => {
    const onSelectSkill = vi.fn();
    renderPalette({ onSelectSkill });
    const input = screen.getByRole("combobox");

    fireEvent.keyDown(input, { key: "End" });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onSelectSkill).toHaveBeenCalledWith(expect.objectContaining({ name: "skill-one" }));
  });

  it("filters down to the matching option and keeps Enter on the first match", () => {
    const onSelect = vi.fn();
    renderPalette({ commands: commands(onSelect) });
    const input = screen.getByRole("combobox");

    fireEvent.change(input, { target: { value: "third" } });
    expect(screen.getAllByRole("option")).toHaveLength(1);

    fireEvent.keyDown(input, { key: "Enter" });
    expect(onSelect).toHaveBeenCalledTimes(1);
  });
});
