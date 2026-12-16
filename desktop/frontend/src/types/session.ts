import type { ACPConfigOption } from "./acp";

export interface SessionInfo {
  sessionId: string;
  cwd?: string;
  title?: string;
  updatedAt?: string;
  messageCount?: number;
}

export interface SessionStartResult {
  sessionId: string;
  agentSessionId?: string;
  agentName?: string;
  configOptions?: ACPConfigOption[];
}

export interface PermissionOption {
  optionId: string;
  label: string;
  kind: "allow_once" | "allow_always" | "reject_once" | "reject_always";
}

export interface PermissionRequest {
  sessionId: string;
  requestId: string;
  toolCallId?: string;
  options: PermissionOption[];
}
