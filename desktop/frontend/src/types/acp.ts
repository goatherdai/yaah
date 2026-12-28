// Wire types mirroring the ACP v1 surface exposed by `yaah acp serve`.
// These are presentation-side types only: the Go bridge owns the protocol.
// Reference: docs/acp.md:47-88 and docs/acp.md:438-448.

export interface ACPStreamEvent {
  method: string;
  /** JSON-encoded params string forwarded from the Go sidecar. */
  params: string;
}

export interface ACPTextContent {
  type: "text";
  text: string;
}

// ACP diff blocks carry flattened path/oldText/newText fields
// (internal/acp/protocol.go UpdateContent), not a text body.
export interface ACPDiffContent {
  type: "diff";
  path?: string;
  oldText?: string | null;
  newText?: string;
}

export interface ACPUnknownContentBlock {
  type: string;
  [key: string]: unknown;
}

export type ACPContentBlock = ACPTextContent | ACPDiffContent;

export interface ACPLocation {
  path: string;
  line?: number | null;
}

export interface ACPConfigOption {
  id: string;
  name: string;
  description?: string;
  type?: string;
  category?: string;
  currentValue?: string;
  options?: Array<{ value: string; name: string; description?: string }>;
}

export interface ACPAvailableCommand {
  name: string;
  description?: string;
  input?: { hint?: string };
}

export interface ACPWorkflowInfo {
  name: string;
  path: string;
}

export interface ACPWorkflowListResult {
  workflows: ACPWorkflowInfo[];
}

export interface ACPPlanEntry {
  content: string;
  status?: string;
  priority?: string;
}

// One side of the session-cumulative token usage split the server folds into
// a usage_update _meta bag (control.UsageInfo, ACP-17).
export interface UsageCounts {
  promptTokens?: number;
  promptTokensInclusive?: number;
  completionTokens?: number;
  cachedPromptTokens?: number;
  totalTokens?: number;
}

// The split between the orchestrator's own spend and the sub-agent share
// (already included in the session totals).
export interface UsageSplitMeta {
  agent?: UsageCounts;
  sub?: UsageCounts;
}

export interface ACPToolContent {
  type: string;
  [key: string]: unknown;
}

// Structured payload emitted on yaah:stream:<workspaceId> by the Go bridge.
export interface ACPUIEvent {
  type: "session_update" | "permission_request" | "elicitation_request" | "wake" | "notification" | "request" | string;
  workspaceId?: string;
  sessionId?: string;
  update?: ACPSessionUpdate | ACPUnknownSessionUpdate;
  requestId?: string | number;
  params?: unknown;
  method?: string;
}

// The discriminated union the conversation reducer consumes.
// The ingest echo of a queued message the loop just took: the server tags the
// user_message_chunk with the queue entry's id and kind so the client can
// settle its local row. A chunk without this meta is an ordinary (replay)
// user message.
export interface QueuedEchoMeta {
  yaah?: {
    queued?: {
      id: string;
      kind: "steer" | "followup";
    };
  };
}

export type ACPSessionUpdate =
  | { sessionUpdate: "agent_message_chunk"; content: ACPContentBlock }
  | { sessionUpdate: "agent_thought_chunk"; content: ACPContentBlock }
  | { sessionUpdate: "user_message_chunk"; content: ACPContentBlock; _meta?: QueuedEchoMeta }
  | {
      sessionUpdate: "tool_call" | "tool_call_update";
      toolCallId: string;
      title?: string;
      name?: string;
      kind?: string;
      status?: string;
      content?: ACPToolContent[];
      locations?: ACPLocation[];
      rawInput?: unknown;
    }
  | { sessionUpdate: "plan"; entries?: ACPPlanEntry[] }
  | { sessionUpdate: "plan_update"; plan?: { type?: string; planId?: string; entries?: ACPPlanEntry[] } }
  | { sessionUpdate: "plan_removed"; planId?: string }
  | { sessionUpdate: "usage_update"; used?: number; size?: number; _meta?: UsageSplitMeta }
  | { sessionUpdate: "available_commands_update"; availableCommands?: ACPAvailableCommand[] }
  | { sessionUpdate: "config_option_update"; configOptions?: ACPConfigOption[] }
  | {
      sessionUpdate: "compaction_update";
      compactionId: string;
      status: string;
      error?: string;
      summary?: ACPContentBlock[];
      _meta?: Record<string, unknown>;
    }
  | { sessionUpdate: "compaction_summary_chunk"; compactionId: string; content: ACPContentBlock }
  | { sessionUpdate: "session_info_update"; title?: string; updatedAt?: string };

// Unknown/future variants stay separate so narrowing on a known
// sessionUpdate value still narrows the rest of the object.
export interface ACPUnknownSessionUpdate {
  sessionUpdate: string;
  [key: string]: unknown;
}
