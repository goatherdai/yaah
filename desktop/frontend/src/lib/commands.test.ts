import { describe, expect, it } from "vitest";
import { BUILTIN_COMMANDS, commandCatalog, commandInsertion, completeCommands, parseColonCommand } from "./commands";

const skills = [
  { name: "skill-one", description: "Does one", input: { hint: "query" } },
  { name: "plain-skill", description: "No argument" },
];

describe("desktop colon commands", () => {
  it("offers built-ins and skills for a bare colon, but never stop", () => {
    const catalog = commandCatalog([...BUILTIN_COMMANDS, { name: "stop" }, ...skills]);
    const suggestions = completeCommands(":", catalog);
    expect(suggestions.map((command) => command.name)).toEqual([
      "compact",
      "steer",
      "followup",
      "model",
      "agent",
      "mode",
      "roles",
      "skill-one",
      "plain-skill",
    ]);
  });

  it("puts an exact match before longer names and hides suggestions in arguments", () => {
    const catalog = commandCatalog(skills);
    expect(completeCommands(":mode", catalog)[0]?.name).toBe("mode");
    expect(completeCommands(":ste", catalog).map((command) => command.name)).toEqual(["steer"]);
    expect(completeCommands(":steer focus", catalog)).toEqual([]);
    expect(completeCommands("hello", catalog)).toEqual([]);
  });

  it("leaves the cursor at required arguments and skill hints", () => {
    const catalog = commandCatalog(skills);
    expect(commandInsertion(catalog.find((command) => command.name === "steer")!)).toBe(":steer ");
    expect(commandInsertion(catalog.find((command) => command.name === "model")!)).toBe(":model ");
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
