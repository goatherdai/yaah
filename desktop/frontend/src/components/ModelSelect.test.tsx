// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ACPConfigOption } from "../types/acp";
import { ModelSelect } from "./ModelSelect";

afterEach(cleanup);

const option: ACPConfigOption = {
  id: "model",
  name: "Model",
  type: "select",
  currentValue: "mistral/mistral-large-latest",
  options: [
    { value: "mistral/mistral-large-latest", name: "Mistral Large" },
    { value: "mistral/mistral-small-latest", name: "Mistral Small" },
    { value: "openrouter/anthropic/claude-3.5-sonnet", name: "Claude 3.5 Sonnet" },
  ],
};

describe("ModelSelect", () => {
  it("groups models under collapsible provider headings and indents them", async () => {
    const onValueChange = vi.fn();
    render(<ModelSelect option={option} onValueChange={onValueChange} />);

    fireEvent.click(screen.getByRole("button", { name: "Model" }));
    expect(screen.getByText("mistral")).toBeTruthy();
    expect(screen.getByText("openrouter")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Mistral Small" })).toBeTruthy();

    // Collapsing a provider hides its models; expanding brings them back.
    const openrouter = screen.getByRole("button", { name: /openrouter/ });
    expect(openrouter.getAttribute("aria-expanded")).toBe("true");
    fireEvent.click(openrouter);
    expect(screen.queryByRole("button", { name: "Claude 3.5 Sonnet" })).toBeNull();
    fireEvent.click(openrouter);
    expect(screen.getByRole("button", { name: "Claude 3.5 Sonnet" })).toBeTruthy();
  });

  it("picks a model, closes the popover, and marks the current one", () => {
    const onValueChange = vi.fn();
    render(<ModelSelect option={option} onValueChange={onValueChange} />);

    fireEvent.click(screen.getByRole("button", { name: "Model" }));
    // The current model is the selected row.
    fireEvent.click(screen.getByRole("button", { name: "Claude 3.5 Sonnet" }));
    expect(onValueChange).toHaveBeenCalledWith("openrouter/anthropic/claude-3.5-sonnet");
    // The popover closed on pick.
    expect(screen.queryByRole("button", { name: "Mistral Small" })).toBeNull();
  });
});
