import { describe, expect, it } from "vitest";
import { groupModelChoices, UNGROUPED_PROVIDER } from "./model-groups";

describe("model choice grouping", () => {
  it("groups on the first slash only, preserving first-appearance order", () => {
    const groups = groupModelChoices([
      { value: "mistral/mistral-large-latest", name: "Mistral Large" },
      { value: "openrouter/anthropic/claude-3.5-sonnet", name: "Claude 3.5 Sonnet" },
      { value: "mistral/mistral-small-latest", name: "Mistral Small" },
    ]);
    expect(groups.map((g) => g.provider)).toEqual(["mistral", "openrouter"]);
    expect(groups[0].choices.map((c) => c.value)).toEqual([
      "mistral/mistral-large-latest",
      "mistral/mistral-small-latest",
    ]);
    // The model id's own slash must not become its own group.
    expect(groups[1].choices[0].value).toBe("openrouter/anthropic/claude-3.5-sonnet");
  });

  it("keeps choices without a provider prefix under one fallback heading", () => {
    const groups = groupModelChoices([
      { value: "solo-model", name: "Solo" },
      { value: "mistral/mistral-large-latest", name: "Mistral Large" },
      { value: "another-solo", name: "Solo 2" },
    ]);
    expect(groups.map((g) => g.provider)).toEqual([UNGROUPED_PROVIDER, "mistral"]);
    expect(groups[0].choices).toHaveLength(2);
  });

  it("returns no groups for an empty picker", () => {
    expect(groupModelChoices([])).toEqual([]);
  });
});
