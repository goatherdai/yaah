import type { ACPAvailableCommand } from "../types/acp";

// Mirrors internal/acp's advertised built-in catalog. Stop is deliberately
// absent: the composer already has a Stop button wired to session/cancel.
export const BUILTIN_COMMANDS: ACPAvailableCommand[] = [
  { name: "compact", description: "Compact the session's conversation context" },
  { name: "steer", description: "Redirect the running turn", input: { hint: "steering guidance" } },
  {
    name: "followup",
    description: "Queue a follow-up prompt for after the running turn",
    input: { hint: "prompt to run next" },
  },
  { name: "model", description: "Show or switch the model", input: { hint: "<provider>/<model>" } },
  { name: "agent", description: "Show or switch the agent persona", input: { hint: "persona name" } },
  { name: "mode", description: "Show or switch the mode (build or plan)", input: { hint: "build or plan" } },
  { name: "roles", description: "Reload the role registry" },
];

const RESERVED_COMMANDS = new Set([...BUILTIN_COMMANDS.map((command) => command.name), "stop"]);

export interface ColonCommand {
  name: string;
  args: string;
}

export function commandCatalog(advertised: ACPAvailableCommand[]): ACPAvailableCommand[] {
  const commands = [...BUILTIN_COMMANDS];
  const names = new Set(RESERVED_COMMANDS);
  for (const command of advertised) {
    if (!command.name || names.has(command.name)) continue;
    names.add(command.name);
    commands.push(command);
  }
  return commands;
}

export function isBuiltInCommand(name: string): boolean {
  return RESERVED_COMMANDS.has(name);
}

export function requiresCommandArgument(name: string): boolean {
  return name === "steer" || name === "followup";
}

export function commandUsage(name: string): string {
  return requiresCommandArgument(name) ? `:${name} <text>` : `:${name}`;
}

export function parseColonCommand(text: string): ColonCommand | null {
  const body = text.trim().slice(0, 1) === ":" ? text.trim().slice(1) : "";
  if (!body) return null;
  const match = /^(\S+)(?:\s+([\s\S]*))?$/.exec(body);
  const name = match?.[1] ?? "";
  // Match the TUI: emoticons and punctuation are prose, not failed commands.
  if (!/^(?=.*[A-Za-z])[A-Za-z0-9_-]+$/.test(name)) return null;
  return { name, args: match?.[2]?.trim() ?? "" };
}

export function completeCommands(text: string, commands: ACPAvailableCommand[]): ACPAvailableCommand[] {
  if (!text.startsWith(":")) return [];
  const body = text.slice(1);
  if (/\s/.test(body)) return [];
  const prefix = body.toLowerCase();
  const exact: ACPAvailableCommand[] = [];
  const matches: ACPAvailableCommand[] = [];
  for (const command of commands) {
    if (!command.name.toLowerCase().startsWith(prefix)) continue;
    if (command.name.toLowerCase() === prefix) exact.push(command);
    else matches.push(command);
  }
  return [...exact, ...matches];
}

export function commandInsertion(command: ACPAvailableCommand): string {
  const argumentPending =
    requiresCommandArgument(command.name) ||
    command.name === "model" ||
    (!isBuiltInCommand(command.name) && Boolean(command.input?.hint));
  return `:${command.name}${argumentPending ? " " : ""}`;
}
