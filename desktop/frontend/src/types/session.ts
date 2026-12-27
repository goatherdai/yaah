import type { ACPConfigOption } from "./acp";

export interface SessionInfo {
  sessionId: string;
  cwd?: string;
  title?: string;
  updatedAt?: string;
  messageCount?: number;
}

export interface SessionSummary {
  sessionId: string;
  cwd?: string;
  title?: string;
  updatedAt?: string;
  _meta?: { messageCount?: number };
}

export interface SessionListResult {
  sessions: SessionSummary[];
  nextCursor?: string;
}

export interface SessionNewResult {
  sessionId: string;
  configOptions?: ACPConfigOption[];
}

export interface SessionLoadResult {
  configOptions?: ACPConfigOption[];
}

export interface PromptResult {
  stopReason: string;
}

// A message held for the running turn: a steer is delivered at the turn's
// next step, a follow-up waits for the turn to end.
export type QueuedKind = "steer" | "followup";

export interface QueuedResult {
  queuedId?: string;
}

export interface MoveQueuedResult {
  moved: boolean;
}

export interface UnqueueResult {
  removed: boolean;
  kind?: QueuedKind;
  text?: string;
}

export interface PermissionOption {
  optionId: string;
  name: string;
  kind: "allow_once" | "allow_always" | "reject_once" | "reject_always";
}

export interface PermissionRequest {
  sessionId: string;
  requestId: string;
  toolCallId?: string;
  options: PermissionOption[];
}

export interface PermissionRequestParams {
  sessionId?: string;
  toolCall?: { toolCallId?: string; title?: string };
  options?: PermissionOption[];
}

export interface ElicitationRequestParams {
  sessionId?: string;
  message?: string;
  mode?: string;
  requestedSchema?: unknown;
}
