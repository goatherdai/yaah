import { Select } from "@radix-ui/themes";
import type { ACPConfigOption } from "../types/acp";

// The item list for a flat config select. The model option does not come
// through here: it renders ModelSelect instead, whose provider-grouped
// picker lives in its own component.
export function ConfigOptionItems({ option }: { option: ACPConfigOption }) {
  return (
    <>
      {(option.options ?? []).map((choice) => (
        <Select.Item key={choice.value} value={choice.value}>
          {choice.name}
        </Select.Item>
      ))}
    </>
  );
}
