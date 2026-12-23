import { toolNameOf } from "./tool-icons";

/**
 * Deterministic one-line summaries for transcript cards, derived from a tool
 * row's own fields (name, title, rawInput, content) — never from a `_meta`
 * override — so a replayed session renders the same header as the live one.
 * Pure string work: no React, no I/O.
 */

/** The facets of a tool row a label or summary is derived from. */
export interface ToolSummaryItem {
  name?: string;
  title?: string;
  rawInput?: unknown;
  content?: unknown[];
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

/**
 * toolSummary derives the one-line dim meta for a tool card, or undefined
 * when nothing short of raw JSON can be said about the call.
 */
export function toolSummary(item: ToolSummaryItem): string | undefined {
  const label = toolLabel(item);
  const args = argsOf(item.rawInput);
  const summary =
    ruleSummary(label.toLowerCase(), args, item.content ?? []) ?? fallbackSummary(label, item.title ?? "", args);
  if (!summary) return undefined;
  return clip(summary);
}

/** ruleSummary maps a known tool name to its summary rule. */
function ruleSummary(
  name: string,
  args: Record<string, unknown> | undefined,
  content: unknown[],
): string | undefined {
  switch (name) {
    case "read":
      return readSummary(args, content);
    case "write":
      return writeSummary(args);
    case "edit":
    case "append":
    case "patch":
    case "replace":
      return args ? pathArg(args) : undefined;
    case "bash":
    case "shell":
    case "powershell":
    case "terminal":
      return args ? commandSummary(args) : undefined;
    case "grep":
      return args ? grepSummary(args) : undefined;
    case "glob":
      return args ? argString(args, "pattern") : undefined;
    case "ls":
    case "find":
    case "file_info":
      return args ? (pathArg(args) ?? ".") : undefined;
    case "delete":
    case "rmdir":
      return args ? pathArg(args) : undefined;
    case "copy":
    case "move":
      return args ? moveSummary(args) : undefined;
    case "webfetch":
    case "http":
      return args ? argString(args, "url") : undefined;
    case "delegate":
      return args ? delegateSummary(args) : undefined;
    case "skill":
      return args ? argString(args, "name") : undefined;
    case "mcp":
      return args ? mcpSummary(args) : undefined;
    default:
      return undefined;
  }
}

function readSummary(args: Record<string, unknown> | undefined, content: unknown[]): string | undefined {
  if (!args) return undefined;
  const path = pathArg(args);
  if (!path) return undefined;
  const text = firstTextBlock(content);
  if (text !== undefined) return `${path} · ${lineCount(text)} lines`;
  const limit = argNumber(args, "limit");
  if (limit !== undefined) {
    const from = argNumber(args, "offset") ?? 1;
    return `${path} · lines ${from}–${from + limit - 1}`;
  }
  return path;
}

function writeSummary(args: Record<string, unknown> | undefined): string | undefined {
  if (!args) return undefined;
  const path = pathArg(args);
  if (!path) return undefined;
  const content = arg(args, ["content"]);
  if (typeof content !== "string") return path;
  return `${path} · ${lineCount(content)} lines`;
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

/**
 * fallbackSummary covers tools without their own rule: up to two scalar args
 * rendered `key value`, else the title's text after a leading "label:" prefix.
 */
function fallbackSummary(
  label: string,
  title: string,
  args: Record<string, unknown> | undefined,
): string | undefined {
  if (args) {
    const parts: string[] = [];
    for (const [key, value] of Object.entries(args)) {
      if (parts.length === 2) break;
      if (typeof value !== "string" && typeof value !== "number" && typeof value !== "boolean") continue;
      const rendered = String(value);
      if (looksLikeJson(rendered)) continue;
      parts.push(`${key} ${rendered}`);
    }
    if (parts.length > 0) return parts.join(" · ");
  }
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

/** compactionSummary counts the summary parts a compaction card holds. */
export function compactionSummary(item: { summary: string[] }): string | undefined {
  const parts = item.summary.length;
  if (parts === 0) return undefined;
  return `${parts} ${parts === 1 ? "part" : "parts"}`;
}
