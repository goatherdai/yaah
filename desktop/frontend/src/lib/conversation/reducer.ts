import type {
  ACPAvailableCommand,
  ACPConfigOption,
  ACPContentBlock,
  ACPPlanEntry,
  ACPSessionUpdate,
  ACPUnknownSessionUpdate,
  UsageCounts,
  UsageSplitMeta,
} from "../../types/acp";
import type { PermissionOption, QueuedKind } from "../../types/session";

// One message held for the running turn, oldest first. The id is the server's
// queue id: the ingest echo and the unqueue/move RPCs all address it.
export interface QueuedMessage {
  id: string;
  kind: QueuedKind;
  text: string;
}

export interface UserItem {
  kind: "user";
  id: string;
  text: string;
  /** Set when the row is a delivered steer/follow-up, not an ordinary prompt. */
  channel?: QueuedKind;
}

export interface AssistantItem {
  kind: "assistant";
  id: string;
  text: string;
  thinking: string;
}

export interface ToolItem {
  kind: "tool";
  id: string;
  toolCallId: string;
  title: string;
  /** ACP's stable tool name; unlike title, completion updates may omit it. */
  name?: string;
  toolKind?: string;
  status: string;
  content: unknown[];
  locations: unknown[];
  rawInput?: unknown;
}

// One context-compaction card, upserted by compactionId: the first
// compaction_update fixes its timeline position, later ones patch by
// omission, and compaction_summary_chunk appends the pass's summary text.
export interface CompactionItem {
  kind: "compaction";
  id: string;
  compactionId: string;
  status: string;
  error?: string;
  summary: string[];
  meta?: Record<string, unknown>;
}

// A one-line transcript annotation (wake firings, dev-only unknown-update
// markers) — rendered like the turn-ended divider, not as chat content.
export interface NoticeItem {
  kind: "notice";
  id: string;
  text: string;
}

export type ConversationItem = UserItem | AssistantItem | ToolItem | CompactionItem | NoticeItem;

export interface PendingPermission {
  requestId: string | number;
  sessionId?: string;
  toolCall?: { toolCallId?: string; title?: string };
  options: PermissionOption[];
}

export interface PendingElicitation {
  requestId: string | number;
  sessionId?: string;
  message: string;
  schema: unknown;
}

// A turn is "running" from the moment a prompt is accepted until the prompt
// call settles. It lives in the conversation state so every view reads one
// source of truth for busy/cancel affordances instead of a parallel map.
export type ConversationTurn = "idle" | "running";

export interface ConversationState {
  sessionId: string | null;
  items: ConversationItem[];
  /** Live plan/todo entries surfaced in the Tasks panel, not transcript items. */
  todos: ACPPlanEntry[];
  nextId: number;
  turn: ConversationTurn;
  streamingAssistantId: string | null;
  configOptions: ACPConfigOption[];
  availableCommands: ACPAvailableCommand[];
  permission: PendingPermission | null;
  elicitation: PendingElicitation | null;
  usage: { used?: number; size?: number; agent?: UsageCounts; sub?: UsageCounts } | null;
  stopReason: string | null;
  error: string | null;
  /** Messages held for the running turn, oldest first (empty when idle). */
  queued: QueuedMessage[];
  /** Live session metadata from session_info_update (not replayed on reset). */
  sessionTitle?: string;
  sessionUpdatedAt?: string;
}

export const initialConversationState: ConversationState = {
  sessionId: null,
  items: [],
  todos: [],
  nextId: 1,
  turn: "idle",
  streamingAssistantId: null,
  configOptions: [],
  availableCommands: [],
  permission: null,
  elicitation: null,
  usage: null,
  stopReason: null,
  error: null,
  queued: [],
};

export type ConversationAction =
  | { type: "session_reset"; sessionId: string | null }
  | { type: "user_prompt"; text: string }
  | { type: "session_update"; update: ACPSessionUpdate | ACPUnknownSessionUpdate }
  | { type: "notice"; text: string }
  | { type: "permission_request"; request: PendingPermission }
  | { type: "permission_clear" }
  | { type: "elicitation_request"; request: PendingElicitation }
  | { type: "elicitation_clear" }
  | { type: "config_options"; options: ACPConfigOption[] }
  | { type: "usage"; used?: number; size?: number }
  | { type: "turn_complete"; stopReason: string }
  | { type: "error"; message: string }
  | { type: "queued_add"; entry: QueuedMessage }
  | { type: "queued_remove"; id: string }
  | { type: "queued_kind"; id: string; kind: QueuedKind };

// Dev builds surface unknown session-update variants as visible transcript
// notices so a new server-side variant degrades observably instead of
// silently; production drops them. The setter exists for tests.
let surfaceUnknownUpdates = import.meta.env.DEV;
export function setSurfaceUnknownUpdates(value: boolean): void {
  surfaceUnknownUpdates = value;
}

function textOf(content: ACPContentBlock | undefined): string {
  if (!content || typeof content !== "object") return "";
  if (content.type === "text") return content.text;
  return "";
}

function upsertAssistant(state: ConversationState): { state: ConversationState; id: string } {
  if (state.streamingAssistantId) return { state, id: state.streamingAssistantId };
  // A chunk can arrive after turn_complete cleared the streaming pointer
  // (the RPC that ends the turn resolves before the last streamed token is
  // flushed through the frame batcher). When the trailing item is still an
  // assistant message, keep appending to it rather than opening a new
  // one-item message for the straggler; a real boundary (user message, tool
  // card, notice) always leaves a non-assistant item last.
  const last = state.items[state.items.length - 1];
  if (last?.kind === "assistant") return { state, id: last.id };
  const id = `asst-${state.nextId}`;
  const item: AssistantItem = { kind: "assistant", id, text: "", thinking: "" };
  return {
    state: { ...state, items: [...state.items, item], nextId: state.nextId + 1, streamingAssistantId: id },
    id,
  };
}

function patchAssistant(
  state: ConversationState,
  id: string,
  patch: (item: AssistantItem) => AssistantItem,
): ConversationState {
  return {
    ...state,
    items: state.items.map((item) => (item.id === id && item.kind === "assistant" ? patch(item) : item)),
  };
}

function upsertTool(
  state: ConversationState,
  toolCallId: string,
  fields: Partial<Omit<ToolItem, "kind" | "id" | "toolCallId">>,
): ConversationState {
  let found = false;
  const items = state.items.map((item) => {
    if (item.kind !== "tool" || item.toolCallId !== toolCallId) return item;
    found = true;
    return { ...item, ...fields };
  });
  if (found) return { ...state, items };
  const id = `tool-${state.nextId}`;
  const tool: ToolItem = {
    kind: "tool",
    id,
    toolCallId,
    title: fields.title ?? "tool",
    name: fields.name,
    toolKind: fields.toolKind,
    status: fields.status ?? "pending",
    content: fields.content ?? [],
    locations: fields.locations ?? [],
    rawInput: fields.rawInput,
  };
  return { ...state, items: [...items, tool], nextId: state.nextId + 1 };
}

// upsertCompaction patches an existing compaction card by omission (the
// server never sends explicit-null clears) or creates it at the current
// timeline position, closing the streaming assistant segment like a tool
// call so later text starts a fresh item after the card.
function upsertCompaction(
  state: ConversationState,
  compactionId: string,
  fields: Partial<Pick<CompactionItem, "status" | "error" | "summary" | "meta">>,
): ConversationState {
  let found = false;
  const items = state.items.map((item) => {
    if (item.kind !== "compaction" || item.compactionId !== compactionId) return item;
    found = true;
    return { ...item, ...fields };
  });
  if (found) return { ...state, items };
  const id = `compaction-${state.nextId}`;
  const item: CompactionItem = {
    kind: "compaction",
    id,
    compactionId,
    status: fields.status ?? "in_progress",
    ...(fields.error !== undefined ? { error: fields.error } : {}),
    summary: fields.summary ?? [],
    ...(fields.meta !== undefined ? { meta: fields.meta } : {}),
  };
  return {
    ...state,
    streamingAssistantId: null,
    items: [...state.items, item],
    nextId: state.nextId + 1,
  };
}

// appendCompactionSummary appends one summary chunk's text to its card in
// receive order; a chunk for an unseen compactionId creates the card as
// in-progress (the server contract: the chunk itself is the start signal).
function appendCompactionSummary(state: ConversationState, compactionId: string, text: string): ConversationState {
  let found = false;
  const items = state.items.map((item) => {
    if (item.kind !== "compaction" || item.compactionId !== compactionId) return item;
    found = true;
    return { ...item, summary: [...item.summary, text] };
  });
  if (found) return { ...state, items };
  const id = `compaction-${state.nextId}`;
  const item: CompactionItem = {
    kind: "compaction",
    id,
    compactionId,
    status: "in_progress",
    summary: text ? [text] : [],
  };
  return {
    ...state,
    streamingAssistantId: null,
    items: [...state.items, item],
    nextId: state.nextId + 1,
  };
}

function appendNotice(state: ConversationState, text: string): ConversationState {
  const id = `notice-${state.nextId}`;
  return {
    ...state,
    streamingAssistantId: null,
    items: [...state.items, { kind: "notice", id, text }],
    nextId: state.nextId + 1,
  };
}

// The harness's in-band notices ride agent_message_chunk as one complete
// bracketed line (persona and mode markers, watch digests). A chunk that is
// exactly that shape is a transcript line of its own, not model prose:
// appending it to the streaming assistant text would glue consecutive
// notices onto one line.
function bracketedNotice(text: string): string | null {
  const match = /^\[([^[\]\n]*)\]$/.exec(text);
  return match ? match[1].trim() : null;
}

function applyUpdate(state: ConversationState, update: ACPSessionUpdate | ACPUnknownSessionUpdate): ConversationState {
  switch (update.sessionUpdate) {
    case "agent_message_chunk": {
      const text = textOf((update as { content?: ACPContentBlock }).content);
      const notice = bracketedNotice(text);
      if (notice) return appendNotice(state, notice);
      const next = upsertAssistant(state);
      return patchAssistant(next.state, next.id, (item) => ({ ...item, text: item.text + text }));
    }
    case "agent_thought_chunk": {
      const next = upsertAssistant(state);
      const text = textOf((update as { content?: ACPContentBlock }).content);
      return patchAssistant(next.state, next.id, (item) => ({ ...item, thinking: item.thinking + text }));
    }
    case "user_message_chunk": {
      const u = update as {
        content?: ACPContentBlock;
        _meta?: { yaah?: { queued?: { id: string; kind: QueuedKind } } };
      };
      const text = textOf(u.content);
      if (!text) return state;
      const echo = u._meta?.yaah?.queued;
      const id = `user-${state.nextId}`;
      return {
        ...state,
        // A new user turn ends the previous assistant segment so later
        // assistant chunks start a fresh item after this message. A queued
        // echo also settles its local row; an id the client does not hold
        // (queued from another client) just appends the labelled row.
        streamingAssistantId: null,
        queued: echo ? state.queued.filter((entry) => entry.id !== echo.id) : state.queued,
        items: [...state.items, { kind: "user", id, text, ...(echo ? { channel: echo.kind } : {}) }],
        nextId: state.nextId + 1,
      };
    }
    case "tool_call":
    case "tool_call_update": {
      const u = update as {
        toolCallId?: string;
        title?: string;
        name?: string;
        kind?: string;
        status?: string;
        content?: unknown[];
        locations?: unknown[];
        rawInput?: unknown;
      };
      if (!u.toolCallId) return state;
      // A new tool call closes the assistant segment before it, so any
      // text streamed afterwards becomes a new item after the tool card.
      // tool_call_update patches an existing card in place and leaves the
      // current streaming segment open.
      const base = update.sessionUpdate === "tool_call" ? { ...state, streamingAssistantId: null } : state;
      return upsertTool(base, u.toolCallId, {
        ...(u.title !== undefined ? { title: u.title } : {}),
        ...(u.name !== undefined ? { name: u.name } : {}),
        ...(u.kind !== undefined ? { toolKind: u.kind } : {}),
        ...(u.status !== undefined ? { status: u.status } : {}),
        ...(u.content !== undefined ? { content: u.content } : {}),
        ...(u.locations !== undefined ? { locations: u.locations } : {}),
        ...(u.rawInput !== undefined ? { rawInput: u.rawInput } : {}),
      });
    }
    case "plan": {
      const entries = (update as { entries?: ACPPlanEntry[] }).entries ?? [];
      return { ...state, todos: entries };
    }
    case "plan_update": {
      const entries = (update as { plan?: { entries?: ACPPlanEntry[] } }).plan?.entries ?? [];
      return { ...state, todos: entries };
    }
    case "plan_removed": {
      return { ...state, todos: [] };
    }
    case "usage_update": {
      const u = update as { used?: number; size?: number; _meta?: UsageSplitMeta };
      // The split rides the _meta bag only on updates that carry one; a
      // context-only usage_update must not erase a split already received.
      return {
        ...state,
        usage: {
          ...state.usage,
          used: u.used,
          size: u.size,
          ...(u._meta ? { agent: u._meta.agent, sub: u._meta.sub } : {}),
        },
      };
    }
    case "config_option_update": {
      const options = (update as { configOptions?: ACPConfigOption[] }).configOptions ?? [];
      return { ...state, configOptions: options };
    }
    case "available_commands_update": {
      const commands = (update as { availableCommands?: ACPAvailableCommand[] }).availableCommands ?? [];
      return { ...state, availableCommands: commands };
    }
    case "compaction_update": {
      const u = update as Extract<ACPSessionUpdate, { sessionUpdate: "compaction_update" }>;
      return upsertCompaction(state, u.compactionId, {
        ...(u.status !== undefined ? { status: u.status } : {}),
        ...(u.error !== undefined ? { error: u.error } : {}),
        ...(u.summary !== undefined ? { summary: u.summary.map(textOf).filter(Boolean) } : {}),
        ...(u._meta !== undefined ? { meta: u._meta } : {}),
      });
    }
    case "compaction_summary_chunk": {
      const u = update as Extract<ACPSessionUpdate, { sessionUpdate: "compaction_summary_chunk" }>;
      return appendCompactionSummary(state, u.compactionId, textOf(u.content));
    }
    case "session_info_update": {
      const u = update as Extract<ACPSessionUpdate, { sessionUpdate: "session_info_update" }>;
      return {
        ...state,
        ...(u.title !== undefined ? { sessionTitle: u.title } : {}),
        ...(u.updatedAt !== undefined ? { sessionUpdatedAt: u.updatedAt } : {}),
      };
    }
    default: {
      // A future or unhandled variant: production drops it, a dev build
      // surfaces a visible notice so the degradation is observable
      // instead of silent (ACP-35).
      if (!surfaceUnknownUpdates) return state;
      const name = (update as { sessionUpdate?: unknown }).sessionUpdate;
      if (typeof name !== "string") return state;
      return appendNotice(state, `unhandled session update: ${name}`);
    }
  }
}

export function conversationReducer(state: ConversationState, action: ConversationAction): ConversationState {
  switch (action.type) {
    case "session_reset":
      return { ...initialConversationState, sessionId: action.sessionId };
    case "user_prompt": {
      const id = `user-${state.nextId}`;
      return {
        ...state,
        items: [...state.items, { kind: "user", id, text: action.text }],
        nextId: state.nextId + 1,
        turn: "running",
        streamingAssistantId: null,
        stopReason: null,
        error: null,
      };
    }
    case "session_update":
      return applyUpdate(state, action.update);
    case "notice":
      return appendNotice(state, action.text);
    case "permission_request":
      return { ...state, permission: action.request };
    case "permission_clear":
      return { ...state, permission: null };
    case "elicitation_request":
      return { ...state, elicitation: action.request };
    case "elicitation_clear":
      return { ...state, elicitation: null };
    case "config_options":
      return { ...state, configOptions: action.options };
    case "usage":
      return { ...state, usage: { used: action.used, size: action.size } };
    case "turn_complete":
      return {
        ...state,
        turn: "idle",
        stopReason: action.stopReason,
        streamingAssistantId: null,
      };
    case "error":
      return { ...state, turn: "idle", error: action.message };
    case "queued_add":
      // The server assigns the id; a duplicate echo of the same acceptance
      // must not list the message twice.
      if (state.queued.some((entry) => entry.id === action.entry.id)) return state;
      return { ...state, queued: [...state.queued, action.entry] };
    case "queued_remove": {
      if (!state.queued.some((entry) => entry.id === action.id)) return state;
      return { ...state, queued: state.queued.filter((entry) => entry.id !== action.id) };
    }
    case "queued_kind":
      return {
        ...state,
        queued: state.queued.map((entry) => (entry.id === action.id ? { ...entry, kind: action.kind } : entry)),
      };
  }
}
