// Hand-written bindings for the DesktopBridge service (package main).
// The wails3 CLI's generator is not available on this dev box (its GTK4
// backend needs webkitgtk-6.0); Call.ByName keeps the same wire contract
// the generated bindings use, and these can be replaced by generated code
// once the toolchain lands (epic yaah-gtka). main_test.go enforces parity
// between these bindings and the Go DesktopBridge methods.
import { Call } from "@wailsio/runtime";
import type { ACPConfigOption, ACPWorkflowListResult } from "../src/types/acp";
import type { WorkflowGraph } from "../src/lib/workflow-graph";
import type {
  ConfigEditorInput,
  ConfigEditorSaveResult,
  ConfigEditorSnapshot,
  MCPServerInfo,
  ProviderCredentialInfo,
} from "../src/types/settings";
import type {
  FileContent,
  FileList,
  GitBranch,
  GitLogEntry,
  GitStatusResult,
  StoredMessage,
  StoredSession,
  TraceRecord,
} from "../src/types/panels";
import type { SessionListResult, SessionNewResult, SessionLoadResult, PromptResult } from "../src/types/session";
import type { WorkspaceInfo } from "../src/types/workspace";
import type { ThemeInfo } from "../src/types/theme";

export function OpenWorkspace(workspaceID: string, dir: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.OpenWorkspace", workspaceID, dir);
}

export function CloseWorkspace(workspaceID: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.CloseWorkspace", workspaceID);
}

export function WorkspaceRunning(workspaceID: string): Promise<boolean> {
  return Call.ByName("main.DesktopBridge.WorkspaceRunning", workspaceID);
}

export function PickWorkspaceDirectory(): Promise<string> {
  return Call.ByName("main.DesktopBridge.PickWorkspaceDirectory");
}

export function ListWorkspaces(): Promise<WorkspaceInfo[]> {
  return Call.ByName("main.DesktopBridge.ListWorkspaces");
}

export function GetTheme(): Promise<ThemeInfo> {
  return Call.ByName("main.DesktopBridge.GetTheme");
}

export function AddWorkspace(dir: string): Promise<WorkspaceInfo> {
  return Call.ByName("main.DesktopBridge.AddWorkspace", dir);
}

export function RemoveWorkspace(workspaceID: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.RemoveWorkspace", workspaceID);
}

export function SessionList(workspaceID: string, cwd: string, cursor: string): Promise<SessionListResult> {
  return Call.ByName("main.DesktopBridge.SessionList", workspaceID, cwd, cursor);
}

export function SessionNew(workspaceID: string, cwd: string): Promise<SessionNewResult> {
  return Call.ByName("main.DesktopBridge.SessionNew", workspaceID, cwd);
}

export function SessionLoad(workspaceID: string, sessionID: string, cwd: string): Promise<SessionLoadResult> {
  return Call.ByName("main.DesktopBridge.SessionLoad", workspaceID, sessionID, cwd);
}

export function SessionResume(workspaceID: string, sessionID: string, cwd: string): Promise<SessionLoadResult> {
  return Call.ByName("main.DesktopBridge.SessionResume", workspaceID, sessionID, cwd);
}

export function SessionPrompt(workspaceID: string, sessionID: string, text: string): Promise<PromptResult> {
  return Call.ByName("main.DesktopBridge.SessionPrompt", workspaceID, sessionID, text);
}

export function SessionCancel(workspaceID: string, sessionID: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.SessionCancel", workspaceID, sessionID);
}

export function SessionCompact(workspaceID: string, sessionID: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.SessionCompact", workspaceID, sessionID);
}

export function SessionSteer(workspaceID: string, sessionID: string, text: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.SessionSteer", workspaceID, sessionID, text);
}

export function SessionFollowUp(workspaceID: string, sessionID: string, text: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.SessionFollowUp", workspaceID, sessionID, text);
}

export function SessionClose(workspaceID: string, sessionID: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.SessionClose", workspaceID, sessionID);
}

export function SessionDelete(workspaceID: string, sessionID: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.SessionDelete", workspaceID, sessionID);
}

export function ListStoredSessions(cwd: string): Promise<StoredSession[]> {
  return Call.ByName("main.DesktopBridge.ListStoredSessions", cwd);
}

export function StoredSessionMessages(sessionID: string): Promise<StoredMessage[]> {
  return Call.ByName("main.DesktopBridge.StoredSessionMessages", sessionID);
}

export function LoadWorkflowGraph(path: string): Promise<WorkflowGraph> {
  return Call.ByName("main.DesktopBridge.LoadWorkflowGraph", path);
}

export function ListTraceRecords(limit: number): Promise<TraceRecord[]> {
  return Call.ByName("main.DesktopBridge.ListTraceRecords", limit);
}

export function ListSupervisionRecords(limit: number): Promise<TraceRecord[]> {
  return Call.ByName("main.DesktopBridge.ListSupervisionRecords", limit);
}

export function OpenExternalURL(url: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.OpenExternalURL", url);
}

export function TerminalCreate(cwd: string, cols: number, rows: number): Promise<string> {
  return Call.ByName("main.DesktopBridge.TerminalCreate", cwd, cols, rows);
}

export function TerminalWrite(id: string, data: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.TerminalWrite", id, data);
}

export function TerminalResize(id: string, cols: number, rows: number): Promise<void> {
  return Call.ByName("main.DesktopBridge.TerminalResize", id, cols, rows);
}

export function TerminalClose(id: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.TerminalClose", id);
}

export function GitStatus(cwd: string): Promise<GitStatusResult> {
  return Call.ByName("main.DesktopBridge.GitStatus", cwd);
}

export function GitDiff(cwd: string, path: string, staged: boolean): Promise<string> {
  return Call.ByName("main.DesktopBridge.GitDiff", cwd, path, staged);
}

export function GitStage(cwd: string, paths: string[]): Promise<void> {
  return Call.ByName("main.DesktopBridge.GitStage", cwd, paths);
}

export function GitUnstage(cwd: string, paths: string[]): Promise<void> {
  return Call.ByName("main.DesktopBridge.GitUnstage", cwd, paths);
}

export function GitCommit(cwd: string, message: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.GitCommit", cwd, message);
}

export function GitLog(cwd: string, limit: number): Promise<GitLogEntry[]> {
  return Call.ByName("main.DesktopBridge.GitLog", cwd, limit);
}

export function GitBranches(cwd: string): Promise<GitBranch[]> {
  return Call.ByName("main.DesktopBridge.GitBranches", cwd);
}

export function ListFiles(root: string): Promise<FileList> {
  return Call.ByName("main.DesktopBridge.ListFiles", root);
}

export function ReadWorkspaceFile(root: string, relPath: string): Promise<FileContent> {
  return Call.ByName("main.DesktopBridge.ReadWorkspaceFile", root, relPath);
}

export function ListMCPServers(): Promise<MCPServerInfo[]> {
  return Call.ByName("main.DesktopBridge.ListMCPServers");
}

export function ListProviderCredentials(): Promise<ProviderCredentialInfo[]> {
  return Call.ByName("main.DesktopBridge.ListProviderCredentials");
}

export function ListProviderModels(provider: string): Promise<string[]> {
  return Call.ByName("main.DesktopBridge.ListProviderModels", provider);
}

export function SetProviderCredential(provider: string, secret: string): Promise<number> {
  return Call.ByName("main.DesktopBridge.SetProviderCredential", provider, secret);
}

export function DeleteProviderCredential(provider: string): Promise<number> {
  return Call.ByName("main.DesktopBridge.DeleteProviderCredential", provider);
}

export function GetConfigEditor(): Promise<ConfigEditorSnapshot> {
  return Call.ByName("main.DesktopBridge.GetConfigEditor");
}

export function SaveConfigEditor(input: ConfigEditorInput): Promise<ConfigEditorSaveResult> {
  return Call.ByName("main.DesktopBridge.SaveConfigEditor", input);
}

export function ListWorkflows(workspaceID: string, cwd: string): Promise<ACPWorkflowListResult> {
  return Call.ByName("main.DesktopBridge.ListWorkflows", workspaceID, cwd);
}

export function SetConfigOption(
  workspaceID: string,
  sessionID: string,
  configID: string,
  value: string,
): Promise<ACPConfigOption[]> {
  return Call.ByName("main.DesktopBridge.SetConfigOption", workspaceID, sessionID, configID, value);
}

export function RespondPermission(workspaceID: string, requestID: string, optionID: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.RespondPermission", workspaceID, requestID, optionID);
}

export function RespondElicitation(
  workspaceID: string,
  requestID: string,
  action: string,
  contentJSON: string,
): Promise<void> {
  return Call.ByName("main.DesktopBridge.RespondElicitation", workspaceID, requestID, action, contentJSON);
}
