import type { ConversationItem } from "./conversation/reducer";
import type { IconName } from "../components/Icon";

// Per-tool glyphs, mirroring the TUI's toolblock.Icon table
// (internal/tui/components/toolblock/toolblock.go) where its names exist, and
// mapped to lucide icons where the TUI has no counterpart. The TUI draws emoji
// because a terminal has no icon font; the desktop has one, so the mapping is
// by MEANING, not by codepoint: "read" is a book there and a magnifying glass
// over a file here.
//
// A tool row's title is usually "name: summary" ("bash: go test"), so the name
// is read from the prefix before the first colon or whitespace. Unknown tools
// get the wrench — the TUI's 🔧 fallback — so a new tool degrades visibly
// instead of borrowing an icon that means something else.
const TOOL_ICONS: Record<string, IconName> = {
  // Shells.
  bash: "terminal",
  shell: "terminal",
  powershell: "terminal",
  terminal: "terminal",
  // File reading and writing.
  read: "file-search",
  write: "file-plus",
  edit: "file-pen",
  append: "file-pen",
  patch: "file-pen",
  replace: "file-pen",
  apply_out: "file-plus",
  // Searching.
  glob: "list-tree",
  grep: "search",
  find: "compass",
  ls: "folder-open",
  file_info: "folder-open",
  // Moving files around.
  delete: "trash",
  rmdir: "trash",
  copy: "copy",
  copy_tree: "trees",
  move: "truck",
  move_tree: "trees",
  mkdir: "folder-plus",
  bulk_files: "library",
  tail: "feather",
  checksum: "key",
  // Network.
  http: "globe",
  webfetch: "globe",
  mcp: "plug",
  // Version control.
  git: "package",
  diff: "package",
  bisect: "package",
  // Go toolchain.
  go_test: "flask",
  go_outline: "flask",
  go_refactor: "flask",
  staticcheck: "flask",
  go_mod: "flask",
  // Structured data and arithmetic.
  json_query: "file-text",
  calculate: "calculator",
  // Session machinery.
  review_panel: "glasses",
  compact: "shrink",
  todowrite: "list-checks",
  todo: "list-checks",
  question: "help-circle",
  plan: "clipboard-list",
  list_subagents: "clipboard-list",
  skill: "book-open",
  role: "masks",
  memory_search: "database",
  memory_add: "database",
  memory_update: "database",
  memory_delete: "database",
  memory_promote: "database",
  memory_search_sessions: "database",
  background_process: "waves",
  task: "link",
  subagent_jobs: "contact",
  delegate: "users",
  "sub-agent": "users",
  supervise: "radio",
  scope_ops: "crown",
  proposal: "handshake",
  relay: "mail",
  toolbelt: "tool-case",
  wait_for: "hourglass",
  watch: "watch",
  workflow_run: "rocket",
  workflow_list: "scroll",
};

/** The facets of a tool row the icon depends on. */
export type ToolIconInput = Pick<ConversationItem, "kind"> & {
  title?: string;
  name?: string;
  toolKind?: string;
};

/**
 * toolNameOf reads the tool's name out of a row title: "bash: go test" is
 * "bash", "read /a/b.ts" is "read", "Read" is "read".
 */
export function toolNameOf(title: string): string {
  const match = /^\s*([A-Za-z_][\w.-]*)/.exec(title);
  return match ? match[1].toLowerCase() : "";
}

/** toolIconName maps a tool name to the icon its transcript row paints. */
export function toolIconName(name: string): IconName {
  return TOOL_ICONS[name.toLowerCase()] ?? "wrench";
}

/**
 * toolIconFor picks the icon for a tool row: the ACP tool name when the
 * update carried one, else the name read from the title, else the ACP kind.
 */
export function toolIconFor(item: ToolIconInput): IconName {
  if (item.kind !== "tool") return "wrench";
  const explicit = item.name?.trim().toLowerCase() ?? "";
  if (explicit && TOOL_ICONS[explicit]) return TOOL_ICONS[explicit];
  const name = toolNameOf(item.title ?? "");
  if (name && TOOL_ICONS[name]) return TOOL_ICONS[name];
  const byKind = KIND_TOOL_NAMES[item.toolKind ?? ""];
  if (byKind) return byKind;
  return "wrench";
}

// ACP's tool-call kinds (execute, read, edit, delete, move, search, think,
// fetch) are a coarser vocabulary than yaah's tool names. A row whose title
// yaah does not know — an MCP server's tool, say — still says what it does.
const KIND_TOOL_NAMES: Record<string, IconName> = {
  execute: "terminal",
  read: "file-search",
  edit: "file-pen",
  delete: "trash",
  move: "truck",
  search: "search",
  think: "brain",
  fetch: "globe",
  switch_mode: "masks",
  other: "wrench",
};
