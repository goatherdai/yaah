import type {
  ACPAvailableCommand,
  ACPConfigOption,
  ACPContentBlock,
  ACPPlanEntry,
  ACPSessionUpdate,
  ACPUnknownSessionUpdate,
} from "../../types/acp";
import type { PermissionOption } from "../../types/session";

export interface UserItem {
  kind: "user";
  id: string;
  text: string;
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
  toolKind?: string;
  status: string;
  content: unknown[];
  locations: unknown[];
  rawInput?: unknown;
}

export interface PlanItem {
  kind: "plan";
  id: string;
  entries: ACPPlanEntry[];
}

export type ConversationItem = UserItem | AssistantItem | ToolItem | PlanItem;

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
  nextId: number;
  turn: ConversationTurn;
  streamingAssistantId: string | null;
  configOptions: ACPConfigOption[];
  availableCommands: ACPAvailableCommand[];
  permission: PendingPermission | null;
  elicitation: PendingElicitation | null;
  usage: { used?: number; size?: number } | null;
  stopReason: string | null;
  error: string | null;
}

export const initialConversationState: ConversationState = {
  sessionId: null,
  items: [],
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
};

export type ConversationAction =
  | { type: "session_reset"; sessionId: string | null }
  | { type: "user_prompt"; text: string }
  | { type: "session_update"; update: ACPSessionUpdate | ACPUnknownSessionUpdate }
  | { type: "permission_request"; request: PendingPermission }
  | { type: "permission_clear" }
  | { type: "elicitation_request"; request: PendingElicitation }
  | { type: "elicitation_clear" }
  | { type: "config_options"; options: ACPConfigOption[] }
  | { type: "usage"; used?: number; size?: number }
  | { type: "turn_complete"; stopReason: string }
  | { type: "error"; message: string };

function textOf(content: ACPContentBlock | undefined): string {
  if (!content || typeof content !== "object") return "";
  if (content.type === "text") return content.text;
  return "";
}

function upsertAssistant(state: ConversationState): { state: ConversationState; id: string } {
  if (state.streamingAssistantId) return { state, id: state.streamingAssistantId };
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
    toolKind: fields.toolKind,
    status: fields.status ?? "pending",
    content: fields.content ?? [],
    locations: fields.locations ?? [],
    rawInput: fields.rawInput,
  };
  return { ...state, items: [...items, tool], nextId: state.nextId + 1 };
}

function applyUpdate(
  state: ConversationState,
  update: ACPSessionUpdate | ACPUnknownSessionUpdate,
): ConversationState {
  switch (update.sessionUpdate) {
    case "agent_message_chunk": {
      const next = upsertAssistant(state);
      const text = textOf((update as { content?: ACPContentBlock }).content);
      return patchAssistant(next.state, next.id, (item) => ({ ...item, text: item.text + text }));
    }
    case "agent_thought_chunk": {
      const next = upsertAssistant(state);
      const text = textOf((update as { content?: ACPContentBlock }).content);
      return patchAssistant(next.state, next.id, (item) => ({ ...item, thinking: item.thinking + text }));
    }
    case "user_message_chunk": {
      const text = textOf((update as { content?: ACPContentBlock }).content);
      if (!text) return state;
      const id = `user-${state.nextId}`;
      return {
        ...state,
        // A new user turn ends the previous assistant segment so later
        // assistant chunks start a fresh item after this message.
        streamingAssistantId: null,
        items: [...state.items, { kind: "user", id, text }],
        nextId: state.nextId + 1,
      };
    }
    case "tool_call":
    case "tool_call_update": {
      const u = update as {
        toolCallId?: string;
        title?: string;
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
        ...(u.kind !== undefined ? { toolKind: u.kind } : {}),
        ...(u.status !== undefined ? { status: u.status } : {}),
        ...(u.content !== undefined ? { content: u.content } : {}),
        ...(u.locations !== undefined ? { locations: u.locations } : {}),
        ...(u.rawInput !== undefined ? { rawInput: u.rawInput } : {}),
      });
    }
    case "plan": {
      const entries = (update as { entries?: ACPPlanEntry[] }).entries ?? [];
      const id = `plan-${state.nextId}`;
      return {
        ...state,
        streamingAssistantId: null,
        items: [...state.items, { kind: "plan", id, entries }],
        nextId: state.nextId + 1,
      };
    }
    case "usage_update": {
      const u = update as { used?: number; size?: number };
      return { ...state, usage: { used: u.used, size: u.size } };
    }
    case "config_option_update": {
      const options = (update as { configOptions?: ACPConfigOption[] }).configOptions ?? [];
      return { ...state, configOptions: options };
    }
    case "available_commands_update": {
      const commands = (update as { availableCommands?: ACPAvailableCommand[] }).availableCommands ?? [];
      return { ...state, availableCommands: commands };
    }
    default:
      return state;
  }
}

export function conversationReducer(
  state: ConversationState,
  action: ConversationAction,
): ConversationState {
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
  }
}
