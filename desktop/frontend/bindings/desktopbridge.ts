// Hand-written bindings for the DesktopBridge service (package main).
// The wails3 CLI's generator is not available on this dev box (its GTK4
// backend needs webkitgtk-6.0); Call.ByName keeps the same wire contract
// the generated bindings use, and these can be replaced by generated code
// once the toolchain lands (epic yaah-gtka).
import { Call } from "@wailsio/runtime";

export function OpenWorkspace(workspaceID: string, dir: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.OpenWorkspace", workspaceID, dir);
}

export function CloseWorkspace(workspaceID: string): Promise<void> {
  return Call.ByName("main.DesktopBridge.CloseWorkspace", workspaceID);
}

export function WorkspaceRunning(workspaceID: string): Promise<boolean> {
  return Call.ByName("main.DesktopBridge.WorkspaceRunning", workspaceID);
}
