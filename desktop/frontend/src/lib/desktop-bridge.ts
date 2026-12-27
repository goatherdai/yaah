// Typed boundary between the generated Wails bindings and the renderer's
// display contracts. Generated models mirror the Go structs: enum-like string
// fields, nullable fields, and slices are wider than the narrowed TS types the
// UI uses (e.g. ThemeInfo.appearance: "dark" | "light", a 6-tuple for
// markdown.headings). The bridge calls themselves are generated; only these
// Go-to-display type differences are asserted here.
import {
  GetConfigEditor as generatedGetConfigEditor,
  GetTheme as generatedGetTheme,
  ListProviderCredentials as generatedListProviderCredentials,
  SaveConfigEditor as generatedSaveConfigEditor,
  SessionFollowUp as generatedSessionFollowUp,
  SessionMoveQueued as generatedSessionMoveQueued,
  SessionSteer as generatedSessionSteer,
  SessionUnqueue as generatedSessionUnqueue,
} from "../../bindings/github.com/goatherdai/yaah/desktop/desktopbridge.js";
import type { MoveQueuedResult, QueuedResult, UnqueueResult } from "../types/session";
import type {
  ConfigEditorInput,
  ConfigEditorSaveResult,
  ConfigEditorSnapshot,
  ProviderCredentialInfo,
} from "../types/settings";
import type { ThemeInfo } from "../types/theme";

export async function GetTheme(): Promise<ThemeInfo> {
  return (await generatedGetTheme()) as unknown as ThemeInfo;
}

export async function GetConfigEditor(): Promise<ConfigEditorSnapshot> {
  return (await generatedGetConfigEditor()) as unknown as ConfigEditorSnapshot;
}

export async function ListProviderCredentials(): Promise<ProviderCredentialInfo[]> {
  return (await generatedListProviderCredentials()) as unknown as ProviderCredentialInfo[];
}

export async function SaveConfigEditor(input: ConfigEditorInput): Promise<ConfigEditorSaveResult> {
  return (await generatedSaveConfigEditor(input as never)) as unknown as ConfigEditorSaveResult;
}

export async function SessionSteer(workspaceID: string, sessionID: string, text: string): Promise<QueuedResult> {
  return (await generatedSessionSteer(workspaceID, sessionID, text)) as unknown as QueuedResult;
}

export async function SessionFollowUp(workspaceID: string, sessionID: string, text: string): Promise<QueuedResult> {
  return (await generatedSessionFollowUp(workspaceID, sessionID, text)) as unknown as QueuedResult;
}

export async function SessionMoveQueued(
  workspaceID: string,
  sessionID: string,
  queuedID: string,
  kind: string,
): Promise<MoveQueuedResult> {
  return (await generatedSessionMoveQueued(workspaceID, sessionID, queuedID, kind)) as unknown as MoveQueuedResult;
}

export async function SessionUnqueue(workspaceID: string, sessionID: string, queuedID: string): Promise<UnqueueResult> {
  return (await generatedSessionUnqueue(workspaceID, sessionID, queuedID)) as unknown as UnqueueResult;
}
