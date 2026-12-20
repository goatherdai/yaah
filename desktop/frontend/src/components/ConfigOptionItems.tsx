import { Select } from "@radix-ui/themes";
import { groupModelChoices } from "../lib/model-groups";
import type { ACPConfigOption } from "../types/acp";

// The model picker's choices group under their provider heading; every
// other config option renders a flat list. Both surfaces that render
// config selects (the chat banner and the settings panel) share this so
// the two can never disagree.
export function ConfigOptionItems({ option }: { option: ACPConfigOption }) {
  const choices = option.options ?? [];
  if (option.id === "model" && choices.length > 0) {
    return (
      <>
        {groupModelChoices(choices).map((group) => (
          <Select.Group key={group.provider}>
            <Select.Label>{group.provider}</Select.Label>
            {group.choices.map((choice) => (
              <Select.Item key={choice.value} value={choice.value}>
                {choice.name}
              </Select.Item>
            ))}
          </Select.Group>
        ))}
      </>
    );
  }
  return (
    <>
      {choices.map((choice) => (
        <Select.Item key={choice.value} value={choice.value}>
          {choice.name}
        </Select.Item>
      ))}
    </>
  );
}
