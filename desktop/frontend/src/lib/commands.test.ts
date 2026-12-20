import { describe, expect, it } from "vitest";
import {
  BUILTIN_COMMANDS,
  commandCatalog,
  commandInsertion,
  completeCommands,
  isBuiltInCommand,
  parseColonCommand,
} from "./commands";

const skills = [
  { name: "skill-one", description: "Does one", input: { hint: "query" } },
  { name: "plain-skill", description: "No argument" },
];

describe("desktop colon commands", () => {
  it("offers built-ins and skills for a bare colon, but never stop", () => {
    const catalog = commandCatalog([
      ...BUILTIN_COMMANDS,
      { name: "stop" },
      { name: "followup", description: "Queue a follow-up prompt" },
      ...skills,
    ]);
    const suggestions = completeCommands(":", catalog);
    expect(suggestions.map((command) => command.name)).toEqual(["compact", "steer", "skill-one", "plain-skill"]);
  });

  it("keeps picker-covered and subcommand commands out of the palette, even when advertised", () => {
    const advertised = [
      { name: "model", description: "Show or switch the model" },
      { name: "agent", description: "Show or switch the agent persona" },
      { name: "mode", description: "Show or switch the mode" },
      { name: "roles", description: "Reload the role registry" },
      { name: "followup", description: "Queue a follow-up prompt" },
      { name: "workflow", description: "List runnable workflows" },
    ];
    const catalog = commandCatalog(advertised);
    expect(catalog.map((command) => command.name)).toEqual(["compact", "steer"]);
    // Hidden from the palette is not dead: typed input still reaches the
    // server's typed aliases.
    expect(isBuiltInCommand("model")).toBe(true);
    expect(isBuiltInCommand("followup")).toBe(true);
    expect(isBuiltInCommand("workflow")).toBe(true);
  });

  it("puts an exact match before longer names and hides suggestions in arguments", () => {
    const catalog = commandCatalog(skills);
    expect(completeCommands(":compact", catalog)[0]?.name).toBe("compact");
    expect(completeCommands(":ste", catalog).map((command) => command.name)).toEqual(["steer"]);
    expect(completeCommands(":steer focus", catalog)).toEqual([]);
    expect(completeCommands("hello", catalog)).toEqual([]);
  });

  it("leaves the cursor at required arguments and skill hints", () => {
    const catalog = commandCatalog(skills);
    expect(commandInsertion(catalog.find((command) => command.name === "steer")!)).toBe(":steer ");
    expect(commandInsertion(catalog.find((command) => command.name === "compact")!)).toBe(":compact");
    expect(commandInsertion(catalog.find((command) => command.name === "skill-one")!)).toBe(":skill-one ");
    expect(commandInsertion(catalog.find((command) => command.name === "plain-skill")!)).toBe(":plain-skill");
  });

  it("parses command words and leaves emoticons or punctuation as prose", () => {
    expect(parseColonCommand(":steer  focus on tests ")).toEqual({ name: "steer", args: "focus on tests" });
    expect(parseColonCommand(":compact")).toEqual({ name: "compact", args: "" });
    expect(parseColonCommand(":)")).toBeNull();
    expect(parseColonCommand(":3")).toBeNull();
    expect(parseColonCommand("hello")).toBeNull();
    expect(parseColonCommand(":")).toBeNull();
  });
});
