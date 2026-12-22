import type {
  ACPContentBlock,
  ACPDiffContent,
  ACPSessionUpdate,
  ACPTextContent,
  ACPUnknownSessionUpdate,
} from "../types/acp";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

export function isTextContent(value: unknown): value is ACPTextContent {
  return isRecord(value) && value.type === "text" && typeof value.text === "string";
}

export function isDiffContent(value: unknown): value is ACPDiffContent {
  return isRecord(value) && value.type === "diff" && typeof value.path === "string";
}

export function isACPContentBlock(value: unknown): value is ACPContentBlock {
  return isTextContent(value) || isDiffContent(value);
}

const KNOWN_SESSION_UPDATES = new Set([
  "agent_message_chunk",
  "agent_thought_chunk",
  "user_message_chunk",
  "tool_call",
  "tool_call_update",
  "plan",
  "plan_update",
  "plan_removed",
  "usage_update",
  "available_commands_update",
  "config_option_update",
  "compaction_update",
  "compaction_summary_chunk",
  "session_info_update",
]);

export function isKnownSessionUpdate(value: unknown): value is ACPSessionUpdate {
  return isRecord(value) && typeof value.sessionUpdate === "string" && KNOWN_SESSION_UPDATES.has(value.sessionUpdate);
}

// Decode at the boundary: known variants narrow into ACPSessionUpdate,
// anything else is preserved as an unknown update without widening the
// known union.
export function decodeSessionUpdate(value: unknown): ACPSessionUpdate | ACPUnknownSessionUpdate {
  if (!isRecord(value) || typeof value.sessionUpdate !== "string") {
    return { sessionUpdate: "unknown" };
  }
  if (isKnownSessionUpdate(value)) return value;
  return value as ACPUnknownSessionUpdate;
}
