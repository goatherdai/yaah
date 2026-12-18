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
}
