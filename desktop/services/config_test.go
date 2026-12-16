package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMCPServers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
providers:
  deepseek:
    api_key: secret-provider-key
mcp_servers:
  github:
    url: http://localhost:3333/mcp
    transport: http
    headers:
      Authorization: Bearer secret-token
  filesystem:
    command: npx
    args:
      - -y
      - "@modelcontextprotocol/server-filesystem"
      - /tmp
    env:
      SECRET: hidden
  implicit-http:
    url: http://localhost:4444/mcp
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	servers, err := LoadMCPServers(path)
	if err != nil {
		t.Fatalf("LoadMCPServers: %v", err)
	}
	if len(servers) != 3 {
		t.Fatalf("servers = %+v, want 3", servers)
	}
	if servers[0].Name != "filesystem" || servers[0].Transport != "stdio" || servers[0].Command != "npx" || len(servers[0].Args) != 3 {
		t.Errorf("filesystem = %+v", servers[0])
	}
	if servers[1].Name != "github" || servers[1].Transport != "http" || servers[1].URL != "http://localhost:3333/mcp" {
		t.Errorf("github = %+v", servers[1])
	}
	if servers[2].Name != "implicit-http" || servers[2].Transport != "http" {
		t.Errorf("implicit-http = %+v", servers[2])
	}
}

func TestLoadMCPServersMissingFile(t *testing.T) {
	servers, err := LoadMCPServers(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(servers) != 0 {
		t.Fatalf("servers = %+v, want empty", servers)
	}
}
