import type { ConversationItem, ToolItem } from "./conversation/reducer";
import { thinkingActive } from "./transcript-activity";
import { toolNameOf } from "./tool-icons";

/**
 * Deterministic descriptors for transcript cards and the activity line,
 * derived from a row's own fields (name, title, rawInput, content) — never
 * from a `_meta` override — so a replayed session renders the same header as
 * the live one. Pure string work: no React, no I/O.
 */

export interface CardDescriptor {
  title: string;
  runningSummary?: string;
  completedSummary?: string;
  /** Bare activity-line phrase; the caller adds the trailing ellipsis. */
  activity: string;
}

/** The facets of a tool row a label or summary is derived from. */
export interface ToolSummaryItem {
  name?: string;
  title?: string;
  rawInput?: unknown;
  content?: unknown[];
}

interface SummaryPair {
  running?: string;
  completed?: string;
}

const SUMMARY_MAX = 100;
const COMMAND_MAX = 80;

/** clip bounds a summary to `max` chars, marking the cut with an ellipsis. */
function clip(text: string, max: number = SUMMARY_MAX): string {
  if (text.length <= max) return text;
  return `${text.slice(0, max - 1).trimEnd()}…`;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * argsOf decodes rawInput, which arrives as the decoded object on a live
 * update and may arrive as a JSON string on replay.
 */
function argsOf(rawInput: unknown): Record<string, unknown> | undefined {
  if (isRecord(rawInput)) return rawInput;
  if (typeof rawInput !== "string" || rawInput.trim() === "") return undefined;
  try {
    const parsed: unknown = JSON.parse(rawInput);
    return isRecord(parsed) ? parsed : undefined;
  } catch {
    return undefined;
  }
}

/** arg reads the first present key; ACP sends camelCase, the Go tools snake_case. */
function arg(args: Record<string, unknown>, keys: string[]): unknown {
  for (const key of keys) {
    const value = args[key];
    if (value !== undefined && value !== null && value !== "") return value;
  }
  return undefined;
}

function argString(args: Record<string, unknown>, ...keys: string[]): string | undefined {
  const value = arg(args, keys);
  return typeof value === "string" && value.trim() !== "" ? value : undefined;
}

function argNumber(args: Record<string, unknown>, ...keys: string[]): number | undefined {
  const value = arg(args, keys);
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string" && value.trim() !== "") {
    const parsed = Number(value);
    if (Number.isFinite(parsed)) return parsed;
  }
  return undefined;
}

const PATH_KEYS = ["filePath", "file_path", "path"];

function pathArg(args: Record<string, unknown>): string | undefined {
  return argString(args, ...PATH_KEYS);
}

/** lineCount counts terminated lines; a trailing newline opens no new line. */
function lineCount(text: string): number {
  if (text === "") return 0;
  const body = text.endsWith("\n") ? text.slice(0, -1) : text;
  return body.split("\n").length;
}

/** firstTextBlock returns the first ACP text content block's text, if any. */
function firstTextBlock(content: unknown[]): string | undefined {
  for (const block of content) {
    if (!isRecord(block) || block.type !== "content") continue;
    const inner = block.content;
    if (isRecord(inner) && inner.type === "text" && typeof inner.text === "string") return inner.text;
  }
  return undefined;
}

/** looksLikeJson keeps raw JSON out of the header summary. */
function looksLikeJson(text: string): boolean {
  const trimmed = text.trim();
  return trimmed.startsWith("{") || trimmed.startsWith("[");
}

/** toolLabel is the card's header label: the ACP tool name, not the raw title. */
export function toolLabel(item: Pick<ToolSummaryItem, "name" | "title">): string {
  const name = item.name?.trim();
  if (name) return name;
  return toolNameOf(item.title ?? "") || "tool";
}

function makeDescriptor(
  title: string,
  activity: string,
  running: string | undefined,
  completed: string | undefined,
): CardDescriptor {
  return {
    title,
    runningSummary: running ? clip(running) : undefined,
    completedSummary: completed ? clip(completed) : undefined,
    activity,
  };
}

/** targetDescriptor builds the shared `<verb> <target>` running/past pair. */
function targetDescriptor(
  title: string,
  activity: string,
  target: string | undefined,
  runningVerb: string,
  completedVerb: string,
): CardDescriptor {
  if (!target) return makeDescriptor(title, activity, undefined, undefined);
  return makeDescriptor(title, activity, `${runningVerb} ${target}`, `${completedVerb} ${target}`);
}

function lineRange(args: Record<string, unknown>): string | undefined {
  const limit = argNumber(args, "limit");
  if (limit === undefined) return undefined;
  const from = argNumber(args, "offset") ?? 1;
  return `lines ${from}–${from + limit - 1}`;
}

function readSummaries(args: Record<string, unknown> | undefined, content: unknown[]): SummaryPair {
  if (!args) return {};
  const path = pathArg(args);
  if (!path) return {};
  const text = firstTextBlock(content);
  const range = text === undefined ? lineRange(args) : undefined;
  const running = `reading ${path}${range ? ` · ${range}` : ""}`;
  let completed = `read ${path}`;
  if (text !== undefined) completed += ` · ${lineCount(text)} lines`;
  else if (range) completed += ` · ${range}`;
  return { running, completed };
}

function writeSummaries(args: Record<string, unknown> | undefined): SummaryPair {
  if (!args) return {};
  const path = pathArg(args);
  if (!path) return {};
  const content = arg(args, ["content"]);
  const completed =
    typeof content === "string" ? `wrote ${path} · ${lineCount(content)} lines` : `wrote ${path}`;
  return { running: `writing ${path}`, completed };
}

function commandSummary(args: Record<string, unknown>): string | undefined {
  const command = argString(args, "command", "cmd");
  if (!command) return undefined;
  const firstLine = command.split("\n")[0].replace(/\s+/g, " ").trim();
  if (!firstLine) return undefined;
  return clip(firstLine, COMMAND_MAX);
}

function grepSummary(args: Record<string, unknown>): string | undefined {
  const pattern = argString(args, "pattern", "query");
  if (!pattern) return undefined;
  const path = pathArg(args);
  return path ? `${pattern} in ${path}` : pattern;
}

function moveSummary(args: Record<string, unknown>): string | undefined {
  const from = argString(args, "path", "filePath", "file_path", "from", "from_path", "source");
  const to = argString(args, "to", "toPath", "to_path", "destination", "dest");
  if (from && to) return `${from} → ${to}`;
  return from ?? to;
}

function delegateSummary(args: Record<string, unknown>): string | undefined {
  const role = argString(args, "role");
  const description = argString(args, "description");
  if (role && description) return `${role} — ${description}`;
  return role ?? description;
}

function mcpSummary(args: Record<string, unknown>): string | undefined {
  const server = argString(args, "server");
  const tool = argString(args, "tool", "name");
  if (!server || !tool) return undefined;
  return `${server}: ${tool}`;
}

/** scalarPairs renders up to two scalar args as `key value`, skipping JSON. */
function scalarPairs(args: Record<string, unknown> | undefined): string | undefined {
  if (!args) return undefined;
  const parts: string[] = [];
  for (const [key, value] of Object.entries(args)) {
    if (parts.length === 2) break;
    if (typeof value !== "string" && typeof value !== "number" && typeof value !== "boolean") continue;
    const rendered = String(value);
    if (looksLikeJson(rendered)) continue;
    parts.push(`${key} ${rendered}`);
  }
  return parts.length > 0 ? parts.join(" · ") : undefined;
}

/**
 * fallbackSummary covers tools without their own rule: up to two scalar args
 * rendered `key value`, else the title's text after a leading "label:" prefix.
 */
function fallbackSummary(
  label: string,
  title: string,
  args: Record<string, unknown> | undefined,
): string | undefined {
  const pairs = scalarPairs(args);
  if (pairs) return pairs;
  const rest = stripLabel(title, label);
  if (!rest || rest === label || looksLikeJson(rest)) return undefined;
  return rest;
}

/** stripLabel removes a leading "label:" prefix from a raw ACP title. */
function stripLabel(title: string, label: string): string {
  const trimmed = title.trim();
  const prefix = `${label}:`;
  if (trimmed.toLowerCase().startsWith(prefix.toLowerCase())) {
    return trimmed.slice(prefix.length).trim();
  }
  return trimmed;
}

function subAgentRole(title: string): string {
  const match = /^Sub-agent\s+(.+?)(?::|\s*$)/.exec(title);
  return match?.[1]?.trim() || "agent";
}

/** toolDescriptor maps a tool row to its card and activity-line wording. */
function toolDescriptor(item: ToolItem): CardDescriptor {
  const label = toolLabel(item);
  const name = label.toLowerCase();
  const title = item.title ?? "";
  const args = argsOf(item.rawInput);
  const content = item.content ?? [];

  // These rows carry their useful text in the ACP title rather than args.
  if (name === "sub-agent") {
    const summary = fallbackSummary(label, title, undefined);
    return makeDescriptor(label, `Sub-agent ${subAgentRole(title)}`, summary, summary);
  }
  if (name === "escalation") {
    const summary = fallbackSummary(label, title, undefined);
    return makeDescriptor(label, "Escalation", summary, summary);
  }

  switch (name) {
    case "read": {
      const summaries = readSummaries(args, content);
      return makeDescriptor(label, "Reading a file", summaries.running, summaries.completed);
    }
    case "write": {
      const summaries = writeSummaries(args);
      return makeDescriptor(label, "Writing a file", summaries.running, summaries.completed);
    }
    case "edit":
    case "append":
    case "patch":
    case "replace":
      return targetDescriptor(label, "Editing a file", args ? pathArg(args) : undefined, "editing", "edited");
    case "bash":
    case "shell":
    case "powershell":
    case "terminal":
      return targetDescriptor(label, "Running a command", args ? commandSummary(args) : undefined, "running", "ran");
    case "grep":
      return targetDescriptor(label, "Searching", args ? grepSummary(args) : undefined, "searching", "searched");
    case "glob":
      return targetDescriptor(
        label,
        "Searching",
        args ? argString(args, "pattern") : undefined,
        "searching",
        "searched",
      );
    case "ls":
    case "find":
    case "file_info":
      return targetDescriptor(label, "Listing files", args ? (pathArg(args) ?? ".") : undefined, "listing", "listed");
    case "delete":
    case "rmdir":
      return targetDescriptor(label, "Deleting", args ? pathArg(args) : undefined, "deleting", "deleted");
    case "copy":
      return targetDescriptor(label, "Moving files", args ? moveSummary(args) : undefined, "copying", "copied");
    case "move":
      return targetDescriptor(label, "Moving files", args ? moveSummary(args) : undefined, "moving", "moved");
    case "webfetch":
    case "http":
      return targetDescriptor(label, "Fetching", args ? argString(args, "url") : undefined, "fetching", "fetched");
    case "delegate":
      return targetDescriptor(label, "Delegating", args ? delegateSummary(args) : undefined, "delegating", "delegated");
    case "skill":
      return targetDescriptor(
        label,
        "Loading a skill",
        args ? argString(args, "name") : undefined,
        "loading skill",
        "loaded skill",
      );
    case "mcp":
      return targetDescriptor(label, "Calling a tool", args ? mcpSummary(args) : undefined, "calling", "called");
    case "go_test": {
      const packages = args ? argString(args, "packages") : undefined;
      const target = args ? `tests${packages ? ` ${packages}` : ""}` : undefined;
      return targetDescriptor(label, "Running tests", target, "running", "ran");
    }
    default: {
      const pairs = scalarPairs(args);
      const running = args ? `running ${label}${pairs ? ` · ${pairs}` : ""}` : undefined;
      const completed = fallbackSummary(label, title, args);
      return makeDescriptor(label, `Running ${label}`, running, completed);
    }
  }
}

/**
 * cardDescriptor is the uniform description of a transcript card. Assistant
 * rows keep their own `yaah` chrome, and user/notice rows have no card.
 */
export function cardDescriptor(item: ConversationItem): CardDescriptor | undefined {
  switch (item.kind) {
    case "tool":
      return toolDescriptor(item);
    case "compaction": {
      const summary = compactionSummary(item);
      return makeDescriptor("Context compaction", "Compacting context", summary, summary);
    }
    case "assistant":
    case "user":
    case "notice":
      return undefined;
  }
}

/** cardSummary selects the running or settled meta from the same descriptor. */
export function cardSummary(item: ConversationItem, active: boolean): string | undefined {
  const descriptor = cardDescriptor(item);
  if (!descriptor) return undefined;
  return active ? descriptor.runningSummary : descriptor.completedSummary;
}

/**
 * assistantActivity is the activity-line projection of an assistant row: only
 * the streaming tail can be responding or reasoning, and never exposes text.
 */
export function assistantActivity(
  item: ConversationItem,
  streaming: boolean,
  isLast: boolean,
): "Responding" | "Reasoning" | undefined {
  if (item.kind !== "assistant") return undefined;
  if (item.text && streaming && isLast) return "Responding";
  if (thinkingActive(item, streaming, isLast)) return "Reasoning";
  return undefined;
}

/** compactionSummary counts the summary parts a compaction card holds. */
export function compactionSummary(item: { summary: string[] }): string | undefined {
  const parts = item.summary.length;
  if (parts === 0) return undefined;
  return `${parts} ${parts === 1 ? "part" : "parts"}`;
}
