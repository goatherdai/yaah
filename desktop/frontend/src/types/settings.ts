export interface ProviderCredentialInfo {
  name: string;
  environmentVariable?: string;
  source: "keyring" | "environment" | "config" | "oauth" | "missing";
  configured: boolean;
  editable: boolean;
}

export interface MCPServerInfo {
  name: string;
  transport: string;
  command?: string;
  args?: string[];
  url?: string;
  framing?: string;
}

// Guided config editor snapshot, read from and written back to
// ~/.yaah/config.yaml through the DesktopBridge. Secrets are deliberately
// absent: credentials stay behind the provider-credential surface.
//
// These wire types mirror the Go structs in desktop/services/config_editor.go
// exactly (snake_case JSON keys) so callers never translate field names.
export interface ConfigEditorDefaults {
  provider: string;
  model: string;
  agent: string;
  compaction_model: string;
  approval: string;
  mcp_approval: string;
  mode: string;
  max_iterations: number;
  max_turns: number;
  context_window: number;
}

export interface ConfigEditorSubAgent {
  /** Blank inherits the orchestrator's provider. */
  provider: string;
  /** Blank inherits the orchestrator's model. */
  model: string;
}

export interface ConfigEditorProviderModel {
  name: string;
  /** Omitted = let the registry decide; true/false overrides detection. */
  thinking?: boolean;
}

// Display-safe provider config. api_key, headers and oauth_* values are never
// part of this wire shape — the backend preserves them when saving.
export interface ConfigEditorProvider {
  name: string;
  display_name?: string;
  api?: string;
  auth?: string;
  base_url?: string;
  timeout?: number;
  reasoning_replay?: string;
  supports_cache_control?: boolean;
  max_tokens?: number;
  models: ConfigEditorProviderModel[];
}

export type ConfigEditorPermissionEffect = "allow" | "allow_prefix" | "deny" | "ask";

export interface ConfigEditorPermission {
  tool: string;
  /** Empty/omitted matches every invocation except for allow_prefix, which requires a bash command prefix. */
  resource?: string;
  effect: ConfigEditorPermissionEffect;
}

export interface ConfigEditorMCPServer {
  name: string;
  transport: string;
  command?: string;
  args?: string[];
  url?: string;
  framing?: string;
}

export interface ConfigEditorSnapshot {
  path: string;
  digest: string;
  defaults: ConfigEditorDefaults;
  subagent: ConfigEditorSubAgent;
  theme: string;
  providers: ConfigEditorProvider[];
  mcp_servers: ConfigEditorMCPServer[];
  permissions: ConfigEditorPermission[];
  /** Primary-capable persona names (build, plan first), for the Default agent select. Read-only. */
  agents: string[];
  /** Resolvable theme names (default, dark, light first), for the Theme select. Read-only. */
  themes: string[];
}

export interface ConfigEditorInput {
  expected_digest: string;
  defaults: ConfigEditorDefaults;
  /** Optional for compatibility with older clients; the current UI always sends it. */
  subagent?: ConfigEditorSubAgent;
  theme: string;
  providers: ConfigEditorProvider[];
  mcp_servers: ConfigEditorMCPServer[];
  permissions: ConfigEditorPermission[];
}

export interface ConfigEditorSaveResult {
  path: string;
  backup_path: string;
  digest: string;
  restarted: number;
  /** Absent only when the file saved but the post-save snapshot could not be read. */
  snapshot?: ConfigEditorSnapshot;
  /** The file saved, but a follow-up restart or reload needs attention. */
  warning?: string;
}
