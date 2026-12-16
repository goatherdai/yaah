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

export interface ACPDiffContent {
  type: "diff";
  text: string;
  oldText?: string;
}

export type ACPContentBlock = ACPTextContent | ACPDiffContent | { type: string; [key: string]: unknown };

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

export interface ACPPlanEntry {
  content: string;
  status?: string;
}

export interface ACPToolContent {
  type: string;
  [key: string]: unknown;
}

// The discriminated union the conversation reducer consumes.
export type ACPSessionUpdate =
  | { sessionUpdate: "agent_message_chunk"; content: ACPContentBlock }
  | { sessionUpdate: "agent_thought_chunk"; content: ACPContentBlock }
  | { sessionUpdate: "user_message_chunk"; content: ACPContentBlock }
  | {
      sessionUpdate: "tool_call" | "tool_call_update";
      toolCallId: string;
      title?: string;
      kind?: string;
      status?: string;
      content?: ACPToolContent[];
      locations?: ACPLocation[];
    }
  | { sessionUpdate: "plan"; entries?: ACPPlanEntry[] }
  | { sessionUpdate: "usage_update"; used?: number; size?: number; _meta?: Record<string, unknown> }
  | { sessionUpdate: "available_commands_update"; availableCommands?: ACPAvailableCommand[] }
  | { sessionUpdate: "config_option_update"; configOptions?: ACPConfigOption[] }
  | { sessionUpdate: "session_info_update"; title?: string; updatedAt?: string }
  | { sessionUpdate: string; [key: string]: unknown };
