package services

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/subagent"
	"gopkg.in/yaml.v3"
)

// configEditorFixture holds every shape the editor must preserve: comments,
// unknown root/nested/server keys, provider credentials and headers, OAuth
// fields, and MCP env/headers secrets.
const configEditorFixture = `# leading comment — keep me
providers:
  deepseek:
    name: DeepSeek
    base_url: https://api.deepseek.com/v1
    api_key: provider-secret-key
    headers:
      Authorization: Bearer provider-header-secret
    oauth_client_id: oauth-client-secret
    oauth_scope: oauth-scope-secret
    oauth_domain: oauth-domain-secret
    reasoning_replay: auto
  anthropic:
    api: anthropic
    api_key: another-secret
    headers:
      X-Api-Key: another-header-secret
agents:
  default:
    provider: deepseek       # chosen provider
    model: deepseek-v4-pro   # main model
    agent: build
    compaction_model: deepseek-v4-flash
    approval: ask
    mcp_approval: ask
    mode: full
    max_iterations: 50
    max_turns: 0
    context_window: 1048576
    unknown_nested: keep-me  # unknown nested key
  subagent:
    max_concurrency: 3
theme: light
mcp_servers:
  zebra:
    command: npx
    args:
      - -y
      - pkg
    transport: stdio
    env:
      API_TOKEN: mcp-env-secret
    headers:
      Authorization: Bearer mcp-header-secret
    unknown_field: keep-server-unknown
    framing: newline
  alpha:
    url: http://localhost:3333/mcp
    transport: http
    headers:
      Authorization: Bearer alpha-header-secret
unknown_root: keep-root-unknown
`

func writeConfigEditorFixture(t *testing.T, dir string) (string, []byte) {
	t.Helper()
	path := filepath.Join(dir, "config.yaml")
	data := []byte(configEditorFixture)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("chmod fixture: %v", err)
	}
	return path, data
}

func testDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func editorInputFromState(state ConfigEditorState) ConfigEditorInput {
	return ConfigEditorInput{
		ExpectedDigest: state.Digest,
		Defaults:       state.Defaults,
		SubAgent:       &state.SubAgent,
		Theme:          state.Theme,
		Providers:      copyEditorProviders(state.Providers),
		Permissions:    copyEditorPermissions(state.Permissions),
		MCPServers:     append([]ConfigEditorMCPServer(nil), state.MCPServers...),
	}
}

func copyEditorProviders(in []ConfigEditorProvider) []ConfigEditorProvider {
	if in == nil {
		return nil
	}
	out := make([]ConfigEditorProvider, len(in))
	for i, p := range in {
		cp := p
		if p.Models != nil {
			cp.Models = make([]ConfigEditorProviderModel, len(p.Models))
			for j, m := range p.Models {
				mc := m
				if m.Thinking != nil {
					v := *m.Thinking
					mc.Thinking = &v
				}
				cp.Models[j] = mc
			}
		}
		out[i] = cp
	}
	return out
}

func copyEditorPermissions(in []ConfigEditorPermissionRule) []ConfigEditorPermissionRule {
	if in == nil {
		return nil
	}
	out := make([]ConfigEditorPermissionRule, len(in))
	copy(out, in)
	return out
}

func boolPtr(v bool) *bool { return &v }

func findEditorMCP(servers []ConfigEditorMCPServer, name string) *ConfigEditorMCPServer {
	for i := range servers {
		if servers[i].Name == name {
			return &servers[i]
		}
	}
	return nil
}

func backupEntries(t *testing.T, dir, base string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	var out []string
	prefix := base + ".bak-"
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), prefix) {
			out = append(out, filepath.Join(dir, entry.Name()))
		}
	}
	return out
}

func TestLoadConfigEditorSnapshot(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("YAAH_HOME", dir)
	path, data := writeConfigEditorFixture(t, dir)

	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	if state.Path != path {
		t.Errorf("Path = %q, want %q", state.Path, path)
	}
	if state.Digest != testDigest(data) {
		t.Errorf("Digest = %q, want sha256 of the file %q", state.Digest, testDigest(data))
	}
	wantDefaults := ConfigEditorDefaults{
		Provider:        "deepseek",
		Model:           "deepseek-v4-pro",
		Agent:           "build",
		CompactionModel: "deepseek-v4-flash",
		Approval:        "ask",
		MCPApproval:     "ask",
		Mode:            "full",
		MaxIterations:   50,
		MaxTurns:        0,
		ContextWindow:   1048576,
	}
	if !reflect.DeepEqual(state.Defaults, wantDefaults) {
		t.Errorf("Defaults = %+v, want %+v", state.Defaults, wantDefaults)
	}
	if state.Theme != "light" {
		t.Errorf("Theme = %q, want light", state.Theme)
	}
	if len(state.Agents) < 2 || state.Agents[0] != "build" || state.Agents[1] != "plan" {
		t.Errorf("Agents = %v, want the built-in personas build, plan first", state.Agents)
	}
	if !reflect.DeepEqual(state.Themes, []string{"default", "dark", "light"}) {
		t.Errorf("Themes = %v, want only the builtins with an isolated YAAH_HOME", state.Themes)
	}
	if len(state.MCPServers) != 2 {
		t.Fatalf("MCPServers = %+v, want 2 sorted entries", state.MCPServers)
	}
	if state.MCPServers[0].Name != "alpha" || state.MCPServers[1].Name != "zebra" {
		t.Fatalf("MCPServers order = %q, %q; want alpha, zebra", state.MCPServers[0].Name, state.MCPServers[1].Name)
	}
	alpha := state.MCPServers[0]
	if alpha.Transport != "http" || alpha.URL != "http://localhost:3333/mcp" {
		t.Errorf("alpha = %+v", alpha)
	}
	zebra := state.MCPServers[1]
	if zebra.Transport != "stdio" || zebra.Command != "npx" || len(zebra.Args) != 2 || zebra.Framing != "newline" {
		t.Errorf("zebra = %+v", zebra)
	}
}

func TestListThemes(t *testing.T) {
	t.Run("missing dir yields only the builtins", func(t *testing.T) {
		got := listThemes(filepath.Join(t.TempDir(), "no-such-dir"))
		want := []string{"default", "dark", "light"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("listThemes = %v, want %v", got, want)
		}
	})

	t.Run("sorted yaml bases deduplicated against builtins", func(t *testing.T) {
		dir := t.TempDir()
		for _, name := range []string{"zeta.yml", "alpha.yaml", "dark.yml", "Dark.yaml", "notes.txt", "beta.yml", "UPPER.YML"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("heading: \"#00ffff\"\n"), 0o600); err != nil {
				t.Fatalf("write %s: %v", name, err)
			}
		}
		if err := os.Mkdir(filepath.Join(dir, "nested.yml"), 0o700); err != nil {
			t.Fatalf("mkdir nested.yml: %v", err)
		}
		got := listThemes(dir)
		want := []string{"default", "dark", "light", "alpha", "beta", "zeta"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("listThemes = %v, want %v", got, want)
		}
	})
}

func TestEditorPersonaNamesMatchSubagentPersonas(t *testing.T) {
	personas := subagent.NewRoleRegistry().Personas()
	want := make([]string, 0, len(personas))
	for _, persona := range personas {
		want = append(want, persona.Name)
	}
	if got := editorPersonaNames(); !reflect.DeepEqual(got, want) {
		t.Errorf("editorPersonaNames = %v, want %v", got, want)
	}
}

func TestLoadConfigEditorMissingFileDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	if state.Path != path {
		t.Errorf("Path = %q, want %q", state.Path, path)
	}
	if state.Digest != "" {
		t.Errorf("Digest = %q, want empty for a missing file", state.Digest)
	}
	if state.Defaults.Model != "deepseek/deepseek-v4-pro" ||
		state.Defaults.CompactionModel != "deepseek/deepseek-v4-flash" ||
		state.Defaults.Approval != "ask" ||
		state.Defaults.MCPApproval != "ask" ||
		state.Defaults.MaxIterations != 50 ||
		state.Defaults.ContextWindow != 1048576 {
		t.Errorf("Defaults = %+v, want the shipped defaults", state.Defaults)
	}
	if len(state.MCPServers) != 0 {
		t.Errorf("MCPServers = %+v, want empty", state.MCPServers)
	}
}

func TestConfigEditorSaveRoundtripAndPreservation(t *testing.T) {
	dir := t.TempDir()
	path, original := writeConfigEditorFixture(t, dir)

	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	input := editorInputFromState(state)
	input.Defaults.Model = "deepseek-v4-turbo"
	input.Defaults.MaxIterations = 80
	input.Defaults.Approval = "ask"
	input.Theme = "dark"
	zebra := findEditorMCP(input.MCPServers, "zebra")
	if zebra == nil {
		t.Fatal("zebra missing from snapshot")
	}
	zebra.Command = "uvx"
	zebra.Args = []string{"mcp-server-fetch"}

	result, err := SaveConfigEditor(path, input)
	if err != nil {
		t.Fatalf("SaveConfigEditor: %v", err)
	}
	if result.Path != path {
		t.Errorf("result.Path = %q, want %q", result.Path, path)
	}
	if result.BackupPath == "" {
		t.Fatal("result.BackupPath is empty, want a timestamped backup")
	}
	if filepath.Dir(result.BackupPath) != dir {
		t.Errorf("backup dir = %q, want %q", filepath.Dir(result.BackupPath), dir)
	}
	if !strings.HasPrefix(filepath.Base(result.BackupPath), "config.yaml.bak-") {
		t.Errorf("backup name = %q, want a timestamped config.yaml.bak-* sibling", filepath.Base(result.BackupPath))
	}
	backupData, err := os.ReadFile(result.BackupPath)
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if string(backupData) != string(original) {
		t.Errorf("backup does not hold the original bytes")
	}

	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if result.Digest != testDigest(written) {
		t.Errorf("result.Digest = %q, want sha256 of written file %q", result.Digest, testDigest(written))
	}
	text := string(written)
	for _, want := range []string{
		"# leading comment — keep me",
		"# chosen provider",
		"# main model",
		"# unknown nested key",
		"deepseek-v4-turbo",
		"max_iterations: 80",
		"theme: dark",
		"provider-secret-key",
		"Bearer provider-header-secret",
		"oauth-client-secret",
		"another-secret",
		"mcp-env-secret",
		"Bearer mcp-header-secret",
		"keep-server-unknown",
		"keep-root-unknown",
		"unknown_nested: keep-me",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("written config lost %q:\n%s", want, text)
		}
	}
	for _, stale := range []string{"model: deepseek-v4-pro", "max_iterations: 50", "theme: light"} {
		if strings.Contains(text, stale) {
			t.Errorf("written config still contains %q:\n%s", stale, text)
		}
	}

	// The edited existing MCP server keeps env/headers/unknown fields while
	// only its named safe fields changed.
	var parsed struct {
		MCPServers map[string]map[string]any `yaml:"mcp_servers"`
	}
	if err := yaml.Unmarshal(written, &parsed); err != nil {
		t.Fatalf("parse written config: %v", err)
	}
	zb := parsed.MCPServers["zebra"]
	if zb == nil {
		t.Fatal("zebra missing from written config")
	}
	if zb["command"] != "uvx" {
		t.Errorf("zebra.command = %v, want uvx", zb["command"])
	}
	if _, ok := zb["env"]; !ok {
		t.Errorf("zebra.env was lost: %#v", zb)
	}
	if _, ok := zb["headers"]; !ok {
		t.Errorf("zebra.headers was lost: %#v", zb)
	}
	if zb["unknown_field"] != "keep-server-unknown" {
		t.Errorf("zebra.unknown_field = %v, want keep-server-unknown", zb["unknown_field"])
	}
	if zb["framing"] != "newline" {
		t.Errorf("zebra.framing = %v, want newline", zb["framing"])
	}

	reloaded, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Digest != result.Digest {
		t.Errorf("reloaded digest = %q, want %q", reloaded.Digest, result.Digest)
	}
	if reloaded.Defaults.Model != "deepseek-v4-turbo" || reloaded.Defaults.MaxIterations != 80 || reloaded.Theme != "dark" {
		t.Errorf("reloaded state = %+v", reloaded)
	}
	rz := findEditorMCP(reloaded.MCPServers, "zebra")
	if rz == nil || rz.Command != "uvx" || len(rz.Args) != 1 || rz.Args[0] != "mcp-server-fetch" {
		t.Errorf("reloaded zebra = %+v", rz)
	}
}

func TestConfigEditorSaveMCPUpdates(t *testing.T) {
	t.Run("preserves env/headers and adds/removes explicitly", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixture(t, dir)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		// Add without removing a secret-bearing entry in the same save.
		input.MCPServers = append(input.MCPServers,
			ConfigEditorMCPServer{Name: "new-filesystem", Transport: "stdio", Command: "node", Args: []string{"server.js"}},
		)
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor add: %v", err)
		}
		state, err = LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor after add: %v", err)
		}
		input = editorInputFromState(state)
		// Remove alpha in a separate, explicit save.
		input.MCPServers = []ConfigEditorMCPServer{
			{Name: "new-filesystem", Transport: "stdio", Command: "node", Args: []string{"server.js"}},
			{Name: "zebra", Transport: "stdio", Command: "npx", Args: []string{"-y", "pkg"}, Framing: "newline"},
		}
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor remove: %v", err)
		}
		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		if strings.Contains(string(written), "alpha") || strings.Contains(string(written), "alpha-header-secret") {
			t.Errorf("removed server alpha survived the save:\n%s", written)
		}
		var parsed struct {
			MCPServers map[string]map[string]any `yaml:"mcp_servers"`
		}
		if err := yaml.Unmarshal(written, &parsed); err != nil {
			t.Fatalf("parse written config: %v", err)
		}
		if _, ok := parsed.MCPServers["alpha"]; ok {
			t.Error("alpha still present in mcp_servers")
		}
		zebra := parsed.MCPServers["zebra"]
		if _, ok := zebra["env"]; !ok {
			t.Errorf("zebra env was not preserved: %#v", zebra)
		}
		if _, ok := zebra["headers"]; !ok {
			t.Errorf("zebra headers were not preserved: %#v", zebra)
		}
		if zebra["unknown_field"] != "keep-server-unknown" {
			t.Errorf("zebra unknown_field = %v", zebra["unknown_field"])
		}
		newServer := parsed.MCPServers["new-filesystem"]
		if newServer == nil {
			t.Fatal("new-filesystem was not added")
		}
		for key := range newServer {
			switch key {
			case "command", "args", "transport", "url", "framing":
			default:
				t.Errorf("new server carries unexpected key %q (secrets must not be synthesized): %#v", key, newServer)
			}
		}
		if _, ok := newServer["env"]; ok {
			t.Errorf("new server must not include env: %#v", newServer)
		}
		if _, ok := newServer["headers"]; ok {
			t.Errorf("new server must not include headers: %#v", newServer)
		}
		if newServer["transport"] != "stdio" {
			t.Errorf("new server transport = %v, want stdio", newServer["transport"])
		}
		sorted := editorDisplayMCPServersMustReload(t, path)
		if len(sorted) != 2 || sorted[0].Name != "new-filesystem" || sorted[1].Name != "zebra" {
			t.Errorf("reloaded servers = %+v, want new-filesystem then zebra", sorted)
		}
	})

	t.Run("empty desired list removes all servers", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixture(t, dir)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.MCPServers = []ConfigEditorMCPServer{}
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor: %v", err)
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if len(reloaded.MCPServers) != 0 {
			t.Errorf("MCPServers = %+v, want empty after explicit removal", reloaded.MCPServers)
		}
	})
}

func editorDisplayMCPServersMustReload(t *testing.T, path string) []ConfigEditorMCPServer {
	t.Helper()
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	return state.MCPServers
}

func TestConfigEditorSaveRejectsInvalidCandidate(t *testing.T) {
	t.Run("invalid values", func(t *testing.T) {
		cases := []struct {
			name    string
			mutate  func(*ConfigEditorInput)
			wantErr string
		}{
			{
				name:    "invalid approval",
				mutate:  func(in *ConfigEditorInput) { in.Defaults.Approval = "banana" },
				wantErr: "approval",
			},
			{
				name:    "invalid mcp_approval",
				mutate:  func(in *ConfigEditorInput) { in.Defaults.MCPApproval = "yolo" },
				wantErr: "mcp_approval",
			},
			{
				name:    "invalid mode",
				mutate:  func(in *ConfigEditorInput) { in.Defaults.Mode = "sideways" },
				wantErr: "mode",
			},
			{
				name:    "negative max_iterations",
				mutate:  func(in *ConfigEditorInput) { in.Defaults.MaxIterations = -1 },
				wantErr: "max_iterations",
			},
			{
				name:    "negative max_turns",
				mutate:  func(in *ConfigEditorInput) { in.Defaults.MaxTurns = -1 },
				wantErr: "max_turns",
			},
			{
				name:    "negative context_window",
				mutate:  func(in *ConfigEditorInput) { in.Defaults.ContextWindow = -5 },
				wantErr: "context_window",
			},
			{
				name: "invalid mcp transport",
				mutate: func(in *ConfigEditorInput) {
					in.MCPServers = append(in.MCPServers, ConfigEditorMCPServer{
						Name:      "bad",
						Transport: "carrier-pigeon",
						Command:   "echo",
					})
				},
				wantErr: "transport",
			},
			{
				name: "duplicate mcp server name",
				mutate: func(in *ConfigEditorInput) {
					in.MCPServers = append(in.MCPServers, ConfigEditorMCPServer{
						Name:      "alpha",
						Transport: "http",
						URL:       "http://localhost:1/mcp",
					})
				},
				wantErr: "duplicate",
			},
			{
				name: "empty mcp server name",
				mutate: func(in *ConfigEditorInput) {
					in.MCPServers = append(in.MCPServers, ConfigEditorMCPServer{Name: "   "})
				},
				wantErr: "name is required",
			},
		}
		for _, tt := range cases {
			t.Run(tt.name, func(t *testing.T) {
				dir := t.TempDir()
				path, original := writeConfigEditorFixture(t, dir)
				state, err := LoadConfigEditor(path)
				if err != nil {
					t.Fatalf("LoadConfigEditor: %v", err)
				}
				input := editorInputFromState(state)
				tt.mutate(&input)

				if _, err := SaveConfigEditor(path, input); err == nil {
					t.Fatalf("SaveConfigEditor succeeded, want an error mentioning %q", tt.wantErr)
				} else if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %v, want it to mention %q", err, tt.wantErr)
				}
				assertEditorConfigUntouched(t, path, original, dir)
			})
		}
	})

	t.Run("unsafe existing shapes", func(t *testing.T) {
		cases := []struct {
			name    string
			fixture string
			wantErr string
		}{
			{
				name:    "agents is a scalar",
				fixture: "agents: nope\n",
				wantErr: "AgentConfig",
			},
			{
				name:    "agents.default is a scalar",
				fixture: "agents:\n  default: nope\n",
				wantErr: "Defaults",
			},
			{
				name:    "mcp_servers is a sequence",
				fixture: "mcp_servers:\n  - bad\n",
				wantErr: "MCPServerConfig",
			},
			{
				name:    "mcp server entry is a scalar",
				fixture: "mcp_servers:\n  broken: nope\n",
				wantErr: "MCPServerConfig",
			},
		}
		for _, tt := range cases {
			t.Run(tt.name, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "config.yaml")
				original := []byte(tt.fixture)
				if err := os.WriteFile(path, original, 0o600); err != nil {
					t.Fatalf("write fixture: %v", err)
				}
				input := ConfigEditorInput{
					ExpectedDigest: testDigest(original),
					MCPServers: []ConfigEditorMCPServer{
						{Name: "broken", Transport: "stdio", Command: "nope"},
					},
				}
				if _, err := SaveConfigEditor(path, input); err == nil {
					t.Fatalf("SaveConfigEditor succeeded, want an error mentioning %q", tt.wantErr)
				} else if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %v, want it to mention %q", err, tt.wantErr)
				}
				assertEditorConfigUntouched(t, path, original, dir)
			})
		}
	})
}

func TestConfigEditorSaveRefusesSecretBearingServerReplacement(t *testing.T) {
	dir := t.TempDir()
	path, original := writeConfigEditorFixture(t, dir)
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	input := editorInputFromState(state)
	input.MCPServers = []ConfigEditorMCPServer{
		{Name: "alpha", Transport: "http", URL: "http://localhost:3333/mcp"},
		{Name: "zebra-renamed", Transport: "stdio", Command: "npx"},
	}
	if _, err := SaveConfigEditor(path, input); err == nil || !strings.Contains(err.Error(), "remove it in one save") {
		t.Fatalf("SaveConfigEditor error = %v, want secret-bearing replacement refusal", err)
	}
	assertEditorConfigUntouched(t, path, original, dir)
}

func TestConfigEditorSubAgentRoutingRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path, _ := writeConfigEditorFixtureWith(t, dir, `providers:
  main:
    api_key: main-secret
    models: [main-model]
  alternate:
    api_key: alternate-secret
    models: [alt-model]
agents:
  default:
    provider: main
    model: main-model
  subagent:
    provider: main # routing provider comment
    model: main-model
    max_concurrency: 4
    roles:
      reviewer:
        provider: alternate
        model: alt-model
        unknown_role_field: keep-role
    unknown_subagent_field: keep-subagent
`)
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	if state.SubAgent.Provider != "main" || state.SubAgent.Model != "main-model" {
		t.Fatalf("SubAgent = %+v, want main/main-model", state.SubAgent)
	}

	input := editorInputFromState(state)
	if input.SubAgent == nil {
		t.Fatal("editor input omitted subagent routing")
	}
	input.SubAgent.Provider = "alternate"
	input.SubAgent.Model = "alt-model"
	if _, err := SaveConfigEditor(path, input); err != nil {
		t.Fatalf("SaveConfigEditor routing: %v", err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	text := string(written)
	for _, want := range []string{
		"# routing provider comment",
		"provider: alternate",
		"model: alt-model",
		"max_concurrency: 4",
		"unknown_role_field: keep-role",
		"unknown_subagent_field: keep-subagent",
		"main-secret",
		"alternate-secret",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("routing save lost %q:\n%s", want, text)
		}
	}
	cfg, err := config.LoadFromBytes(written)
	if err != nil {
		t.Fatalf("LoadFromBytes written: %v", err)
	}
	if cfg.Agent.SubAgent.Provider != "alternate" || cfg.Agent.SubAgent.Model != "alt-model" || cfg.Agent.SubAgent.MaxConcurrency != 4 {
		t.Errorf("written subagent = %+v", cfg.Agent.SubAgent)
	}
	reviewer := cfg.Agent.SubAgent.Roles["reviewer"]
	if reviewer.Provider != "alternate" || reviewer.Model != "alt-model" {
		t.Errorf("role routing was not preserved: %+v", reviewer)
	}

	// Older clients that do not know about the subagent field must not clear
	// existing routing when they save an unrelated setting.
	reloaded, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("reload routing: %v", err)
	}
	legacy := editorInputFromState(reloaded)
	legacy.SubAgent = nil
	legacy.Theme = "dark"
	if _, err := SaveConfigEditor(path, legacy); err != nil {
		t.Fatalf("SaveConfigEditor legacy client: %v", err)
	}
	afterLegacy, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("reload legacy save: %v", err)
	}
	if afterLegacy.SubAgent.Provider != "alternate" || afterLegacy.SubAgent.Model != "alt-model" {
		t.Errorf("legacy save changed routing: %+v", afterLegacy.SubAgent)
	}

	// Clearing both controls restores inheritance by removing only those keys.
	clear := editorInputFromState(afterLegacy)
	clear.SubAgent.Provider = ""
	clear.SubAgent.Model = ""
	if _, err := SaveConfigEditor(path, clear); err != nil {
		t.Fatalf("SaveConfigEditor clear routing: %v", err)
	}
	written, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read cleared config: %v", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(written, &doc); err != nil {
		t.Fatalf("parse cleared config: %v", err)
	}
	subagent := editorFindValue(editorFindValue(doc.Content[0], "agents"), "subagent")
	if editorFindValue(subagent, "provider") != nil || editorFindValue(subagent, "model") != nil {
		t.Errorf("cleared routing keys remain:\n%s", written)
	}
	if editorFindValue(subagent, "max_concurrency") == nil || editorFindValue(subagent, "roles") == nil || editorFindValue(subagent, "unknown_subagent_field") == nil {
		t.Errorf("clearing routing removed unrelated subagent settings:\n%s", written)
	}
	cleared, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("reload cleared routing: %v", err)
	}
	if cleared.SubAgent.Provider != "" || cleared.SubAgent.Model != "" {
		t.Errorf("cleared SubAgent = %+v, want inheritance", cleared.SubAgent)
	}
}

func TestConfigEditorSaveRejectsUnknownSubAgentProvider(t *testing.T) {
	dir := t.TempDir()
	path, original := writeConfigEditorFixture(t, dir)
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	input := editorInputFromState(state)
	input.SubAgent = &ConfigEditorSubAgent{Provider: "missing-provider", Model: "some-model"}
	if _, err := SaveConfigEditor(path, input); err == nil || !strings.Contains(err.Error(), "agents.subagent.provider") {
		t.Fatalf("SaveConfigEditor error = %v, want unknown subagent provider refusal", err)
	}
	assertEditorConfigUntouched(t, path, original, dir)
}

func TestConfigEditorSaveRejectsUnknownDefaultProvider(t *testing.T) {
	dir := t.TempDir()
	path, original := writeConfigEditorFixture(t, dir)
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	input := editorInputFromState(state)
	input.Defaults.Provider = "missing-provider"
	if _, err := SaveConfigEditor(path, input); err == nil || !strings.Contains(err.Error(), "not defined in providers") {
		t.Fatalf("SaveConfigEditor error = %v, want unknown provider refusal", err)
	}
	assertEditorConfigUntouched(t, path, original, dir)
}

func assertEditorConfigUntouched(t *testing.T, path string, original []byte, dir string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if string(got) != string(original) {
		t.Errorf("a refused save changed the config:\n%s", got)
	}
	if backups := backupEntries(t, dir, filepath.Base(path)); len(backups) != 0 {
		t.Errorf("a refused save created backups: %v", backups)
	}
}

func TestConfigEditorSaveStaleDigestRefused(t *testing.T) {
	t.Run("changed file", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixture(t, dir)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Theme = "dark"

		modified := append([]byte(configEditorFixture), []byte("# external edit\n")...)
		if err := os.WriteFile(path, modified, 0o600); err != nil {
			t.Fatalf("external edit: %v", err)
		}
		if _, err := SaveConfigEditor(path, input); err == nil {
			t.Fatal("SaveConfigEditor with stale digest succeeded, want refusal")
		} else if !strings.Contains(err.Error(), "changed") {
			t.Errorf("error = %v, want it to mention the changed digest", err)
		}
		got, _ := os.ReadFile(path)
		if string(got) != string(modified) {
			t.Errorf("stale save changed the file:\n%s", got)
		}
		if backups := backupEntries(t, dir, filepath.Base(path)); len(backups) != 0 {
			t.Errorf("stale save created backups: %v", backups)
		}
	})

	t.Run("missing file appeared", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		if state.Digest != "" {
			t.Fatalf("missing-file digest = %q, want empty", state.Digest)
		}
		original := []byte("theme: light\n")
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatalf("create config: %v", err)
		}
		input := editorInputFromState(state)
		input.Theme = "dark"
		if _, err := SaveConfigEditor(path, input); err == nil {
			t.Fatal("SaveConfigEditor with empty digest succeeded after the file appeared")
		}
		assertEditorConfigUntouched(t, path, original, dir)
	})
}

func TestConfigEditorPreservesModeAndSymlink(t *testing.T) {
	t.Run("existing 0600 file stays 0600", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("windows has no unix permission bits")
		}
		dir := t.TempDir()
		path, _ := writeConfigEditorFixture(t, dir)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Theme = "dark"
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor: %v", err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat config: %v", err)
		}
		if got := fi.Mode().Perm(); got != 0o600 {
			t.Errorf("mode = %04o, want 0600", got)
		}
	})

	t.Run("writes through symlink and keeps it a link", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("creating symlinks needs elevation on windows")
		}
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatalf("resolve temp dir: %v", err)
		}
		dots := filepath.Join(dir, "dotfiles")
		if err := os.MkdirAll(dots, 0o755); err != nil {
			t.Fatalf("mkdir dotfiles: %v", err)
		}
		real := filepath.Join(dots, "config.yaml")
		original := []byte(configEditorFixture)
		if err := os.WriteFile(real, original, 0o600); err != nil {
			t.Fatalf("write real config: %v", err)
		}
		if err := os.Chmod(real, 0o600); err != nil {
			t.Fatalf("chmod real config: %v", err)
		}
		link := filepath.Join(dir, "config.yaml")
		if err := os.Symlink(real, link); err != nil {
			t.Skipf("cannot create symlink: %v", err)
		}

		state, err := LoadConfigEditor(link)
		if err != nil {
			t.Fatalf("LoadConfigEditor(link): %v", err)
		}
		input := editorInputFromState(state)
		input.Theme = "dark"
		result, err := SaveConfigEditor(link, input)
		if err != nil {
			t.Fatalf("SaveConfigEditor(link): %v", err)
		}

		fi, err := os.Lstat(link)
		if err != nil {
			t.Fatalf("lstat link: %v", err)
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("the save replaced the symlink with a regular file (mode %v)", fi.Mode())
		}
		dest, err := os.Readlink(link)
		if err != nil {
			t.Fatalf("readlink: %v", err)
		}
		if dest != real {
			t.Errorf("link points at %q, want %q", dest, real)
		}
		data, err := os.ReadFile(real)
		if err != nil {
			t.Fatalf("read target: %v", err)
		}
		if !strings.Contains(string(data), "theme: dark") {
			t.Errorf("target was not updated:\n%s", data)
		}
		realInfo, err := os.Stat(real)
		if err != nil {
			t.Fatalf("stat target: %v", err)
		}
		if got := realInfo.Mode().Perm(); got != 0o600 {
			t.Errorf("target mode = %04o, want 0600", got)
		}
		if result.BackupPath == "" {
			t.Fatal("no backup path returned")
		}
		if filepath.Dir(result.BackupPath) != dir {
			t.Errorf("backup dir = %q, want beside the config link %q", filepath.Dir(result.BackupPath), dir)
		}
		backupData, err := os.ReadFile(result.BackupPath)
		if err != nil {
			t.Fatalf("read backup: %v", err)
		}
		if string(backupData) != string(original) {
			t.Errorf("backup does not hold the original bytes")
		}
	})
}

func TestConfigEditorSaveMissingFileCreatesIt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	input := editorInputFromState(state)
	input.Theme = "light"
	result, err := SaveConfigEditor(path, input)
	if err != nil {
		t.Fatalf("SaveConfigEditor: %v", err)
	}
	if result.BackupPath != "" {
		t.Errorf("BackupPath = %q, want empty for a fresh file", result.BackupPath)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read new config: %v", err)
	}
	if !strings.Contains(string(data), "theme: light") {
		t.Errorf("new config = %q, want theme: light", data)
	}
	if result.Digest != testDigest(data) {
		t.Errorf("result.Digest = %q, want %q", result.Digest, testDigest(data))
	}
	if backups := backupEntries(t, dir, filepath.Base(path)); len(backups) != 0 {
		t.Errorf("fresh save created backups: %v", backups)
	}
}

func TestConfigEditorUsesYaahConfigPathWhenPathEmpty(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	wantPath, err := YaahConfigPath()
	if err != nil {
		t.Fatalf("YaahConfigPath: %v", err)
	}
	if err := os.WriteFile(wantPath, []byte("theme: light\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	state, err := LoadConfigEditor("")
	if err != nil {
		t.Fatalf("LoadConfigEditor(\"\"): %v", err)
	}
	if state.Path != wantPath {
		t.Errorf("Path = %q, want %q", state.Path, wantPath)
	}
	input := editorInputFromState(state)
	input.Theme = "dark"
	if _, err := SaveConfigEditor("", input); err != nil {
		t.Fatalf("SaveConfigEditor(\"\"): %v", err)
	}
	data, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(data), "theme: dark") {
		t.Errorf("config = %q, want theme: dark", data)
	}
}

func TestLoadConfigEditorSnapshotIsSecretFree(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("YAAH_HOME", dir)
	path, _ := writeConfigEditorFixture(t, dir)
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	snapshot := string(raw)
	for _, secret := range []string{
		"provider-secret-key",
		"provider-header-secret",
		"oauth-client-secret",
		"oauth-scope-secret",
		"oauth-domain-secret",
		"another-secret",
		"another-header-secret",
		"mcp-env-secret",
		"mcp-header-secret",
		"alpha-header-secret",
		"api_key",
		"oauth",
		"\"env\"",
		"\"headers\"",
	} {
		if strings.Contains(snapshot, secret) {
			t.Errorf("snapshot leaked %q: %s", secret, snapshot)
		}
	}
	for _, want := range []string{"\"path\"", "\"digest\"", "\"defaults\"", "\"mcp_servers\"", "\"agents\"", "\"themes\"", "\"alpha\"", "\"zebra\""} {
		if !strings.Contains(snapshot, want) {
			t.Errorf("snapshot missing %s: %s", want, snapshot)
		}
	}

	var decoded struct {
		MCPServers []map[string]any `json:"mcp_servers"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	for _, entry := range decoded.MCPServers {
		for key := range entry {
			switch key {
			case "name", "transport", "command", "args", "url", "framing":
			default:
				t.Errorf("snapshot MCP entry carries unexpected key %q: %v", key, entry)
			}
		}
	}
}

// configEditorRichFixture exercises structured provider models, safe provider
// fields beside secrets, ordered permissions, workspace deny patterns and
// unknown keys that must survive every save.
const configEditorRichFixture = `# provider models comment — keep me
providers:
  deepseek:
    name: DeepSeek
    api: openai
    auth: api_key
    base_url: https://api.deepseek.com/v1
    api_key: provider-secret-key
    headers:
      Authorization: Bearer provider-header-secret
    oauth_client_id: oauth-client-secret
    oauth_scope: oauth-scope-secret
    oauth_domain: oauth-domain-secret
    timeout: 120
    reasoning_replay: auto
    supports_cache_control: true
    max_tokens: 16384
    unknown_provider_field: keep-provider-unknown
    models:
      - deepseek-v4-pro
      - name: deepseek-v4-flash
        thinking: true
      - name: deepseek-v4-mini
        thinking: false
      - name: deepseek-v4-none
  anthropic:
    api: anthropic
    api_key: another-secret
    headers:
      X-Api-Key: another-header-secret
    models:
      - name: claude-sonnet-4
        thinking: true
agents:
  default:
    provider: deepseek
    model: deepseek-v4-pro
    permissions:
      # shell rules
      bash:
        git push*: ask
        git status*: allow
      edit:
        "*.md": allow
        "*": deny
      webfetch: deny
    workspace_deny_patterns:
      - .env
      - "*.pem"
    unknown_nested: keep-nested
  subagent:
    max_concurrency: 3
theme: dark
unknown_root: keep-root
`

func writeConfigEditorFixtureWith(t *testing.T, dir, content string) (string, []byte) {
	t.Helper()
	path := filepath.Join(dir, "config.yaml")
	data := []byte(content)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("chmod fixture: %v", err)
	}
	return path, data
}

func findEditorProvider(providers []ConfigEditorProvider, name string) *ConfigEditorProvider {
	for i := range providers {
		if providers[i].Name == name {
			return &providers[i]
		}
	}
	return nil
}

func TestLoadConfigEditorProviderAndPermissionsSnapshot(t *testing.T) {
	dir := t.TempDir()
	path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)

	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	if len(state.Providers) != 2 || state.Providers[0].Name != "anthropic" || state.Providers[1].Name != "deepseek" {
		t.Fatalf("Providers order = %+v, want anthropic, deepseek", state.Providers)
	}

	deepseek := findEditorProvider(state.Providers, "deepseek")
	if deepseek == nil {
		t.Fatal("deepseek missing from snapshot")
	}
	wantDeepseekModels := []ConfigEditorProviderModel{
		{Name: "deepseek-v4-pro"},
		{Name: "deepseek-v4-flash", Thinking: boolPtr(true)},
		{Name: "deepseek-v4-mini", Thinking: boolPtr(false)},
		{Name: "deepseek-v4-none"},
	}
	if !reflect.DeepEqual(deepseek.Models, wantDeepseekModels) {
		t.Errorf("deepseek.Models = %+v, want %+v", deepseek.Models, wantDeepseekModels)
	}
	if deepseek.DisplayName != "DeepSeek" || deepseek.API != "openai" || deepseek.Auth != "api_key" ||
		deepseek.BaseURL != "https://api.deepseek.com/v1" || deepseek.Timeout != 120 ||
		deepseek.ReasoningReplay != "auto" || !deepseek.SupportsCacheControl || deepseek.MaxTokens != 16384 {
		t.Errorf("deepseek safe fields = %+v", deepseek)
	}
	anthropic := findEditorProvider(state.Providers, "anthropic")
	if anthropic == nil {
		t.Fatal("anthropic missing from snapshot")
	}
	if !reflect.DeepEqual(anthropic.Models, []ConfigEditorProviderModel{{Name: "claude-sonnet-4", Thinking: boolPtr(true)}}) {
		t.Errorf("anthropic.Models = %+v", anthropic.Models)
	}

	wantPermissions := []ConfigEditorPermissionRule{
		{Tool: "bash", Resource: "git push*", Effect: "ask"},
		{Tool: "bash", Resource: "git status*", Effect: "allow"},
		{Tool: "edit", Resource: "*.md", Effect: "allow"},
		{Tool: "edit", Resource: "*", Effect: "deny"},
		{Tool: "webfetch", Effect: "deny"},
	}
	if !reflect.DeepEqual(state.Permissions, wantPermissions) {
		t.Errorf("Permissions = %+v, want %+v", state.Permissions, wantPermissions)
	}
	if !reflect.DeepEqual(state.Defaults.WorkspaceDenyPatterns, []string{".env", "*.pem"}) {
		t.Errorf("WorkspaceDenyPatterns = %#v, want [.env *.pem]", state.Defaults.WorkspaceDenyPatterns)
	}

	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	snapshot := string(raw)
	for _, secret := range []string{
		"provider-secret-key",
		"provider-header-secret",
		"oauth-client-secret",
		"oauth-scope-secret",
		"oauth-domain-secret",
		"another-secret",
		"another-header-secret",
		"keep-provider-unknown",
	} {
		if strings.Contains(snapshot, secret) {
			t.Errorf("snapshot leaked %q: %s", secret, snapshot)
		}
	}

	var decoded struct {
		Providers   []map[string]json.RawMessage `json:"providers"`
		Permissions []map[string]json.RawMessage `json:"permissions"`
		Defaults    map[string]json.RawMessage   `json:"defaults"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	for _, provider := range decoded.Providers {
		var name string
		if err := json.Unmarshal(provider["name"], &name); err != nil {
			t.Fatalf("provider name: %v", err)
		}
		for key := range provider {
			switch key {
			case "name", "display_name", "api", "auth", "base_url", "models",
				"timeout", "reasoning_replay", "supports_cache_control", "max_tokens":
			default:
				t.Errorf("provider %s carries unexpected key %q: %s", name, key, snapshot)
			}
		}
		if name != "deepseek" {
			continue
		}
		var models []map[string]json.RawMessage
		if err := json.Unmarshal(provider["models"], &models); err != nil {
			t.Fatalf("deepseek models: %v", err)
		}
		if len(models) != 4 {
			t.Fatalf("deepseek models JSON = %s, want 4 entries", provider["models"])
		}
		for _, entry := range models {
			var modelName string
			if err := json.Unmarshal(entry["name"], &modelName); err != nil {
				t.Fatalf("model name: %v", err)
			}
			for key := range entry {
				if key != "name" && key != "thinking" {
					t.Errorf("model %s carries unexpected key %q: %v", modelName, key, entry)
				}
			}
			switch modelName {
			case "deepseek-v4-pro", "deepseek-v4-none":
				if _, ok := entry["thinking"]; ok {
					t.Errorf("model %s emitted thinking for a nil override: %v", modelName, entry)
				}
			case "deepseek-v4-flash":
				if string(entry["thinking"]) != "true" {
					t.Errorf("model %s thinking = %s, want true", modelName, entry["thinking"])
				}
			case "deepseek-v4-mini":
				if string(entry["thinking"]) != "false" {
					t.Errorf("model %s thinking = %s, want false", modelName, entry["thinking"])
				}
			default:
				t.Errorf("unexpected model %q", modelName)
			}
		}
	}

	var round ConfigEditorState
	if err := json.Unmarshal(raw, &round); err != nil {
		t.Fatalf("json.Unmarshal roundtrip: %v", err)
	}
	roundDeepseek := findEditorProvider(round.Providers, "deepseek")
	if roundDeepseek == nil || !reflect.DeepEqual(roundDeepseek.Models, wantDeepseekModels) {
		t.Errorf("JSON roundtrip lost thinking tri-state: %+v", roundDeepseek)
	}
	var patterns []string
	if err := json.Unmarshal(decoded.Defaults["workspace_deny_patterns"], &patterns); err != nil {
		t.Fatalf("workspace_deny_patterns JSON: %v", err)
	}
	if !reflect.DeepEqual(patterns, []string{".env", "*.pem"}) {
		t.Errorf("workspace_deny_patterns JSON = %v, want [.env *.pem]", patterns)
	}
}

func TestConfigEditorProviderModelsRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}

	input := editorInputFromState(state)
	input.Theme = "light"
	if _, err := SaveConfigEditor(path, input); err != nil {
		t.Fatalf("SaveConfigEditor theme-only: %v", err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	text := string(written)
	for _, want := range []string{
		"# provider models comment — keep me",
		"- deepseek-v4-pro",
		"thinking: true",
		"thinking: false",
		"provider-secret-key",
		"keep-provider-unknown",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("theme-only save did not preserve %q:\n%s", want, text)
		}
	}

	state, err = LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	input = editorInputFromState(state)
	dp := findEditorProvider(input.Providers, "deepseek")
	if dp == nil {
		t.Fatal("deepseek missing")
	}
	wantModels := []ConfigEditorProviderModel{
		{Name: "m-nil"},
		{Name: "m-true", Thinking: boolPtr(true)},
		{Name: "m-false", Thinking: boolPtr(false)},
	}
	dp.Models = wantModels
	if _, err := SaveConfigEditor(path, input); err != nil {
		t.Fatalf("SaveConfigEditor models: %v", err)
	}
	written, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	cfg, err := config.LoadFromBytes(written)
	if err != nil {
		t.Fatalf("LoadFromBytes written: %v", err)
	}
	models := cfg.Providers["deepseek"].Models
	if len(models) != 3 {
		t.Fatalf("written models = %+v, want 3", models)
	}
	if models[0].Name != "m-nil" || models[0].Thinking != nil {
		t.Errorf("m-nil = %+v, want nil thinking", models[0])
	}
	if models[1].Name != "m-true" || models[1].Thinking == nil || !*models[1].Thinking {
		t.Errorf("m-true = %+v, want thinking true", models[1])
	}
	if models[2].Name != "m-false" || models[2].Thinking == nil || *models[2].Thinking {
		t.Errorf("m-false = %+v, want thinking false", models[2])
	}
	reloaded, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("reload after models: %v", err)
	}
	rdp := findEditorProvider(reloaded.Providers, "deepseek")
	if rdp == nil || !reflect.DeepEqual(rdp.Models, wantModels) {
		t.Errorf("reloaded models = %+v, want %+v", rdp, wantModels)
	}
}

func TestConfigEditorProviderSafeFieldRoundtripAndSecretPreservation(t *testing.T) {
	dir := t.TempDir()
	path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	input := editorInputFromState(state)
	dp := findEditorProvider(input.Providers, "deepseek")
	if dp == nil {
		t.Fatal("deepseek missing")
	}
	dp.DisplayName = "DeepSeek Updated"
	dp.API = "anthropic"
	dp.Auth = "oauth"
	dp.BaseURL = "https://api.anthropic.com"
	dp.Timeout = 300
	dp.ReasoningReplay = "omit"
	dp.SupportsCacheControl = false
	dp.MaxTokens = 32768
	dp.Models = []ConfigEditorProviderModel{
		{Name: "new-pro"},
		{Name: "new-flash", Thinking: boolPtr(true)},
	}
	if _, err := SaveConfigEditor(path, input); err != nil {
		t.Fatalf("SaveConfigEditor: %v", err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	text := string(written)
	for _, want := range []string{
		"# provider models comment — keep me",
		"provider-secret-key",
		"Bearer provider-header-secret",
		"oauth-client-secret",
		"oauth-scope-secret",
		"oauth-domain-secret",
		"unknown_provider_field: keep-provider-unknown",
		"name: DeepSeek Updated",
		"api: anthropic",
		"auth: oauth",
		"base_url: https://api.anthropic.com",
		"timeout: 300",
		"reasoning_replay: omit",
		"max_tokens: 32768",
		"new-pro",
		"new-flash",
		"thinking: true",
		"keep-nested",
		"keep-root",
		"another-secret",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("written config lost %q:\n%s", want, text)
		}
	}
	for _, stale := range []string{
		"base_url: https://api.deepseek.com/v1",
		"reasoning_replay: auto",
		"timeout: 120",
		"max_tokens: 16384",
		"supports_cache_control",
		"name: DeepSeek\n",
	} {
		if strings.Contains(text, stale) {
			t.Errorf("written config still contains stale %q:\n%s", stale, text)
		}
	}
	var parsed struct {
		Providers map[string]map[string]any `yaml:"providers"`
	}
	if err := yaml.Unmarshal(written, &parsed); err != nil {
		t.Fatalf("parse written config: %v", err)
	}
	ds := parsed.Providers["deepseek"]
	if ds == nil {
		t.Fatal("deepseek missing from written config")
	}
	for _, key := range []string{"api_key", "headers", "oauth_client_id", "oauth_scope", "oauth_domain", "unknown_provider_field"} {
		if _, ok := ds[key]; !ok {
			t.Errorf("deepseek.%s was lost: %#v", key, ds)
		}
	}
	if _, ok := ds["supports_cache_control"]; ok {
		t.Errorf("deepseek.supports_cache_control = %v, want key removed for false", ds["supports_cache_control"])
	}

	reloaded, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	rdp := findEditorProvider(reloaded.Providers, "deepseek")
	if rdp == nil {
		t.Fatal("deepseek missing after reload")
	}
	if rdp.DisplayName != "DeepSeek Updated" || rdp.API != "anthropic" || rdp.Auth != "oauth" ||
		rdp.BaseURL != "https://api.anthropic.com" || rdp.Timeout != 300 ||
		rdp.ReasoningReplay != "omit" || rdp.SupportsCacheControl || rdp.MaxTokens != 32768 ||
		!reflect.DeepEqual(rdp.Models, dp.Models) {
		t.Errorf("reloaded deepseek = %+v, want %+v", rdp, dp)
	}
	raw, err := json.Marshal(reloaded)
	if err != nil {
		t.Fatalf("json.Marshal reloaded: %v", err)
	}
	for _, secret := range []string{
		"provider-secret-key", "provider-header-secret", "oauth-client-secret",
		"oauth-scope-secret", "oauth-domain-secret", "another-secret", "another-header-secret",
	} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("reloaded snapshot leaked %q: %s", secret, raw)
		}
	}
}

func TestConfigEditorProviderAddAndRemove(t *testing.T) {
	t.Run("add provider with safe fields only and select it as default", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		fresh := ConfigEditorProvider{
			Name:                 "fresh",
			DisplayName:          "Fresh",
			API:                  "copilot",
			Auth:                 "oauth",
			BaseURL:              "https://api.githubcopilot.com",
			Models:               []ConfigEditorProviderModel{{Name: "gpt-x", Thinking: boolPtr(false)}},
			Timeout:              45,
			ReasoningReplay:      "text",
			SupportsCacheControl: true,
			MaxTokens:            4096,
		}
		input.Providers = append(input.Providers, fresh)
		input.Defaults.Provider = "fresh"
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor add: %v", err)
		}
		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		text := string(written)
		for _, want := range []string{"fresh:", "Fresh", "api: copilot", "auth: oauth", "base_url: https://api.githubcopilot.com", "timeout: 45", "reasoning_replay: text", "max_tokens: 4096", "provider-secret-key"} {
			if !strings.Contains(text, want) {
				t.Errorf("written config missing %q:\n%s", want, text)
			}
		}
		var parsed struct {
			Providers map[string]map[string]any `yaml:"providers"`
		}
		if err := yaml.Unmarshal(written, &parsed); err != nil {
			t.Fatalf("parse written config: %v", err)
		}
		newProvider := parsed.Providers["fresh"]
		if newProvider == nil {
			t.Fatal("fresh missing from written config")
		}
		for key := range newProvider {
			switch key {
			case "name", "api", "auth", "base_url", "models", "timeout", "reasoning_replay", "supports_cache_control", "max_tokens":
			default:
				t.Errorf("new provider carries unexpected key %q: %#v", key, newProvider)
			}
		}
		for _, forbidden := range []string{"api_key", "headers", "oauth_client_id", "oauth_scope", "oauth_domain"} {
			if _, ok := newProvider[forbidden]; ok {
				t.Errorf("new provider must not synthesize %q: %#v", forbidden, newProvider)
			}
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if reloaded.Defaults.Provider != "fresh" {
			t.Errorf("Default Provider = %q, want fresh", reloaded.Defaults.Provider)
		}
		if len(reloaded.Providers) != 3 || reloaded.Providers[0].Name != "anthropic" || reloaded.Providers[1].Name != "deepseek" || reloaded.Providers[2].Name != "fresh" {
			t.Errorf("reloaded providers = %+v, want anthropic, deepseek, fresh", reloaded.Providers)
		}
		rf := findEditorProvider(reloaded.Providers, "fresh")
		if rf == nil || rf.DisplayName != "Fresh" || rf.API != "copilot" || rf.Auth != "oauth" ||
			rf.BaseURL != "https://api.githubcopilot.com" || rf.Timeout != 45 ||
			rf.ReasoningReplay != "text" || !rf.SupportsCacheControl || rf.MaxTokens != 4096 ||
			!reflect.DeepEqual(rf.Models, fresh.Models) {
			t.Errorf("reloaded fresh = %+v, want %+v", rf, fresh)
		}
	})

	t.Run("remove secret-bearing provider in its own save is allowed", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		kept := make([]ConfigEditorProvider, 0, len(input.Providers))
		for _, p := range input.Providers {
			if p.Name != "deepseek" {
				kept = append(kept, p)
			}
		}
		input.Providers = kept
		input.Defaults.Provider = "anthropic"
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor remove: %v", err)
		}
		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		text := string(written)
		for _, stale := range []string{"provider-secret-key", "provider-header-secret", "oauth-client-secret", "keep-provider-unknown"} {
			if strings.Contains(text, stale) {
				t.Errorf("removed provider secret %q survived:\n%s", stale, text)
			}
		}
		if !strings.Contains(text, "another-secret") || !strings.Contains(text, "another-header-secret") {
			t.Errorf("kept anthropic secrets were lost:\n%s", text)
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if len(reloaded.Providers) != 1 || reloaded.Providers[0].Name != "anthropic" {
			t.Errorf("reloaded providers = %+v, want only anthropic", reloaded.Providers)
		}
	})

	t.Run("removing secret-bearing provider while adding any provider is refused", func(t *testing.T) {
		dir := t.TempDir()
		path, original := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Providers = []ConfigEditorProvider{
			{
				Name:   "anthropic",
				API:    "anthropic",
				Models: []ConfigEditorProviderModel{{Name: "claude-sonnet-4", Thinking: boolPtr(true)}},
			},
			{
				Name:    "deepseek-renamed",
				BaseURL: "https://api.deepseek.com/v1",
			},
		}
		input.Defaults.Provider = "anthropic"
		if _, err := SaveConfigEditor(path, input); err == nil || !strings.Contains(err.Error(), "remove it in one save") {
			t.Fatalf("SaveConfigEditor error = %v, want two-save refusal", err)
		}
		assertEditorConfigUntouched(t, path, original, dir)
	})

	t.Run("removing non-secret provider while adding is allowed", func(t *testing.T) {
		fixture := `providers:
  plain:
    name: Plain
    base_url: https://plain.example/v1
    models:
      - m1
agents:
  default:
    provider: plain
`
		dir := t.TempDir()
		path, _ := writeConfigEditorFixtureWith(t, dir, fixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Providers = []ConfigEditorProvider{{Name: "other", BaseURL: "https://other.example/v1"}}
		input.Defaults.Provider = "other"
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor replace secretless: %v", err)
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if len(reloaded.Providers) != 1 || reloaded.Providers[0].Name != "other" {
			t.Errorf("reloaded providers = %+v, want only other", reloaded.Providers)
		}
	})

	t.Run("explicit empty provider list removes all", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Providers = []ConfigEditorProvider{}
		input.Defaults.Provider = ""
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor empty providers: %v", err)
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if len(reloaded.Providers) != 0 {
			t.Errorf("Providers = %+v, want empty", reloaded.Providers)
		}
		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		if strings.Contains(string(written), "provider-secret-key") {
			t.Errorf("removed providers' secrets survived:\n%s", written)
		}
	})
}

func TestConfigEditorDefaultProviderValidatedAgainstCandidate(t *testing.T) {
	t.Run("default provider removed from candidate is rejected even though it exists in the file", func(t *testing.T) {
		dir := t.TempDir()
		path, original := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Providers = []ConfigEditorProvider{
			{Name: "anthropic", API: "anthropic", Models: []ConfigEditorProviderModel{{Name: "claude-sonnet-4", Thinking: boolPtr(true)}}},
		}
		// Defaults.Provider still names deepseek, which exists in the current
		// config but not in the candidate provider list.
		if _, err := SaveConfigEditor(path, input); err == nil || !strings.Contains(err.Error(), "not defined in providers") {
			t.Fatalf("SaveConfigEditor error = %v, want candidate default-provider refusal", err)
		}
		assertEditorConfigUntouched(t, path, original, dir)
	})

	t.Run("candidate config.Validate catches references to a removed provider", func(t *testing.T) {
		fixture := `providers:
  only:
    base_url: https://only.example/v1
    api_key: only-secret
  other:
    base_url: https://other.example/v1
    api_key: other-secret
agents:
  default:
    provider: only
  fallback:
    provider: only
    model: m
`
		dir := t.TempDir()
		path, original := writeConfigEditorFixtureWith(t, dir, fixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Providers = []ConfigEditorProvider{
			{Name: "other", BaseURL: "https://other.example/v1"},
		}
		input.Defaults.Provider = "other"
		if _, err := SaveConfigEditor(path, input); err == nil || !strings.Contains(err.Error(), "fallback.provider") {
			t.Fatalf("SaveConfigEditor error = %v, want candidate fallback-provider refusal", err)
		}
		assertEditorConfigUntouched(t, path, original, dir)
	})
}

func TestConfigEditorPermissionsRoundtrip(t *testing.T) {
	t.Run("snapshot order, edited roundtrip and other defaults preserved", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Theme = "light"
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor theme-only: %v", err)
		}
		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		if !strings.Contains(string(written), "# shell rules") {
			t.Errorf("untouched permissions lost their comment:\n%s", written)
		}

		state, err = LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		input = editorInputFromState(state)
		wantPermissions := []ConfigEditorPermissionRule{
			{Tool: "bash", Resource: "git push*", Effect: "deny"},
			{Tool: "bash", Resource: "git status*", Effect: "allow"},
			{Tool: "edit", Resource: "*", Effect: "deny"},
			{Tool: "edit", Resource: "*.md", Effect: "allow"},
			{Tool: "write", Resource: "docs/*", Effect: "ask"},
			{Tool: "webfetch", Effect: "allow"},
		}
		input.Permissions = wantPermissions
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor permissions: %v", err)
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload after permissions: %v", err)
		}
		if !reflect.DeepEqual(reloaded.Permissions, wantPermissions) {
			t.Errorf("Permissions = %+v, want %+v", reloaded.Permissions, wantPermissions)
		}
		written, err = os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		text := string(written)
		for _, want := range []string{
			"unknown_nested: keep-nested",
			"provider: deepseek",
			"model: deepseek-v4-pro",
			"git push*: deny",
			"docs/*: ask",
			"webfetch: allow",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("written config missing %q:\n%s", want, text)
			}
		}
		cfg, err := config.LoadFromBytes(written)
		if err != nil {
			t.Fatalf("LoadFromBytes written: %v", err)
		}
		rules := cfg.Agent.Default.Permissions
		if effect, ok := permissions.Match(rules, "edit", "notes.md"); !ok || effect != "allow" {
			t.Errorf("edit notes.md = %v/%v, want allow (rule order must be preserved)", effect, ok)
		}
		if effect, ok := permissions.Match(rules, "edit", "main.go"); !ok || effect != "deny" {
			t.Errorf("edit main.go = %v/%v, want deny", effect, ok)
		}
		if effect, ok := permissions.Match(rules, "bash", "git push origin"); !ok || effect != "deny" {
			t.Errorf("bash git push = %v/%v, want deny", effect, ok)
		}
	})

	t.Run("empty list removes permissions key", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Permissions = []ConfigEditorPermissionRule{}
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor empty permissions: %v", err)
		}
		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		var parsed struct {
			Agents struct {
				Default map[string]any `yaml:"default"`
			} `yaml:"agents"`
		}
		if err := yaml.Unmarshal(written, &parsed); err != nil {
			t.Fatalf("parse written: %v", err)
		}
		if _, ok := parsed.Agents.Default["permissions"]; ok {
			t.Errorf("permissions key survived explicit clear:\n%s", written)
		}
		if parsed.Agents.Default["unknown_nested"] != "keep-nested" {
			t.Errorf("unknown_nested = %v, want keep-nested", parsed.Agents.Default["unknown_nested"])
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if len(reloaded.Permissions) != 0 {
			t.Errorf("Permissions = %+v, want empty", reloaded.Permissions)
		}
	})

	t.Run("nil permissions list leaves existing rules untouched", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		want := state.Permissions
		input := editorInputFromState(state)
		input.Permissions = nil
		input.Theme = "light"
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor nil permissions: %v", err)
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if !reflect.DeepEqual(reloaded.Permissions, want) {
			t.Errorf("Permissions = %+v, want untouched %+v", reloaded.Permissions, want)
		}
	})
}

func TestConfigEditorAllowPrefixRoundtrip(t *testing.T) {
	fixture := `providers:
  deepseek:
    name: DeepSeek
    api: openai
    base_url: https://api.deepseek.com/v1
    api_key: provider-secret-key
    max_inflight: 4
agents:
  default:
    provider: deepseek
    model: deepseek-v4-pro
    permissions:
      bash:
        git diff: allow_prefix
        git push*: ask
`
	dir := t.TempDir()
	path, _ := writeConfigEditorFixtureWith(t, dir, fixture)
	state, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("LoadConfigEditor: %v", err)
	}
	wantInitial := []ConfigEditorPermissionRule{
		{Tool: "bash", Resource: "git diff", Effect: "allow_prefix"},
		{Tool: "bash", Resource: "git push*", Effect: "ask"},
	}
	if !reflect.DeepEqual(state.Permissions, wantInitial) {
		t.Fatalf("Permissions = %+v, want %+v", state.Permissions, wantInitial)
	}

	input := editorInputFromState(state)
	input.Permissions[0].Resource = "git status"
	if _, err := SaveConfigEditor(path, input); err != nil {
		t.Fatalf("SaveConfigEditor allow_prefix: %v", err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	text := string(written)
	for _, want := range []string{"git status: allow_prefix", "max_inflight: 4", "api_key: provider-secret-key"} {
		if !strings.Contains(text, want) {
			t.Errorf("written config missing %q:\n%s", want, text)
		}
	}

	reloaded, err := LoadConfigEditor(path)
	if err != nil {
		t.Fatalf("reload after allow_prefix save: %v", err)
	}
	wantUpdated := []ConfigEditorPermissionRule{
		{Tool: "bash", Resource: "git status", Effect: "allow_prefix"},
		{Tool: "bash", Resource: "git push*", Effect: "ask"},
	}
	if !reflect.DeepEqual(reloaded.Permissions, wantUpdated) {
		t.Errorf("Permissions = %+v, want %+v", reloaded.Permissions, wantUpdated)
	}
	cfg, err := config.LoadFromBytes(written)
	if err != nil {
		t.Fatalf("LoadFromBytes written: %v", err)
	}
	rules := cfg.Agent.Default.Permissions
	if effect, ok := permissions.Match(rules, "bash", "git status --short"); !ok || effect != "allow" {
		t.Errorf("bash git status --short = %v/%v, want allow", effect, ok)
	}
	if effect, ok := permissions.Match(rules, "bash", "git status --short && shutdown"); ok {
		t.Errorf("bash chained command matched %v, want no allow_prefix match", effect)
	}
}

func TestConfigEditorSaveRejectsInvalidPermissions(t *testing.T) {
	cases := []struct {
		name    string
		rules   []ConfigEditorPermissionRule
		wantErr string
	}{
		{
			name:    "unknown effect",
			rules:   []ConfigEditorPermissionRule{{Tool: "bash", Effect: "block"}},
			wantErr: "effect",
		},
		{
			name:    "uppercase effect",
			rules:   []ConfigEditorPermissionRule{{Tool: "bash", Effect: "ALLOW"}},
			wantErr: "effect",
		},
		{
			name:    "empty effect",
			rules:   []ConfigEditorPermissionRule{{Tool: "bash"}},
			wantErr: "effect",
		},
		{
			name:    "allow_prefix on another tool",
			rules:   []ConfigEditorPermissionRule{{Tool: "edit", Resource: "*.md", Effect: "allow_prefix"}},
			wantErr: "only for bash",
		},
		{
			name:    "allow_prefix without a resource",
			rules:   []ConfigEditorPermissionRule{{Tool: "bash", Effect: "allow_prefix"}},
			wantErr: "resource is required",
		},
		{
			name:    "empty tool",
			rules:   []ConfigEditorPermissionRule{{Tool: "   ", Effect: "allow"}},
			wantErr: "tool is required",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path, original := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
			state, err := LoadConfigEditor(path)
			if err != nil {
				t.Fatalf("LoadConfigEditor: %v", err)
			}
			input := editorInputFromState(state)
			input.Permissions = tt.rules
			if _, err := SaveConfigEditor(path, input); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("SaveConfigEditor error = %v, want it to mention %q", err, tt.wantErr)
			}
			assertEditorConfigUntouched(t, path, original, dir)
		})
	}
}

func TestConfigEditorWorkspaceDenyPatterns(t *testing.T) {
	t.Run("edit patterns roundtrip", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Defaults.WorkspaceDenyPatterns = []string{".env", "*.pem", "secrets/*"}
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor: %v", err)
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if !reflect.DeepEqual(reloaded.Defaults.WorkspaceDenyPatterns, []string{".env", "*.pem", "secrets/*"}) {
			t.Errorf("WorkspaceDenyPatterns = %#v", reloaded.Defaults.WorkspaceDenyPatterns)
		}
		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		if !strings.Contains(string(written), "keep-nested") || !strings.Contains(string(written), "keep-root") {
			t.Errorf("other keys were lost:\n%s", written)
		}
	})

	t.Run("explicit empty list disables deny patterns", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Defaults.WorkspaceDenyPatterns = []string{}
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor: %v", err)
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if reloaded.Defaults.WorkspaceDenyPatterns == nil {
			t.Fatalf("WorkspaceDenyPatterns = nil after explicit empty save, want non-nil empty slice")
		}
		if len(reloaded.Defaults.WorkspaceDenyPatterns) != 0 {
			t.Errorf("WorkspaceDenyPatterns = %#v, want empty", reloaded.Defaults.WorkspaceDenyPatterns)
		}
	})

	t.Run("nil leaves existing patterns untouched", func(t *testing.T) {
		dir := t.TempDir()
		path, _ := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Defaults.WorkspaceDenyPatterns = nil
		input.Theme = "light"
		if _, err := SaveConfigEditor(path, input); err != nil {
			t.Fatalf("SaveConfigEditor: %v", err)
		}
		reloaded, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if !reflect.DeepEqual(reloaded.Defaults.WorkspaceDenyPatterns, []string{".env", "*.pem"}) {
			t.Errorf("WorkspaceDenyPatterns = %#v, want untouched [.env *.pem]", reloaded.Defaults.WorkspaceDenyPatterns)
		}
	})

	t.Run("invalid glob rejected by candidate validation", func(t *testing.T) {
		dir := t.TempDir()
		path, original := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
		state, err := LoadConfigEditor(path)
		if err != nil {
			t.Fatalf("LoadConfigEditor: %v", err)
		}
		input := editorInputFromState(state)
		input.Defaults.WorkspaceDenyPatterns = []string{"["}
		if _, err := SaveConfigEditor(path, input); err == nil || !strings.Contains(err.Error(), "workspace_deny_patterns") {
			t.Fatalf("SaveConfigEditor error = %v, want workspace_deny_patterns validation refusal", err)
		}
		assertEditorConfigUntouched(t, path, original, dir)
	})
}

func TestConfigEditorSaveRejectsInvalidPermissionOrder(t *testing.T) {
	cases := []struct {
		name    string
		rules   []ConfigEditorPermissionRule
		wantErr string
	}{
		{
			name: "duplicate tool and resource",
			rules: []ConfigEditorPermissionRule{
				{Tool: "bash", Resource: "git push*", Effect: "ask"},
				{Tool: "bash", Resource: "git push*", Effect: "deny"},
			},
			wantErr: "duplicate permission rule",
		},
		{
			name: "interleaved tools",
			rules: []ConfigEditorPermissionRule{
				{Tool: "bash", Resource: "git push*", Effect: "ask"},
				{Tool: "edit", Resource: "*.md", Effect: "allow"},
				{Tool: "bash", Resource: "git status*", Effect: "allow"},
			},
			wantErr: "must be contiguous",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path, original := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
			state, err := LoadConfigEditor(path)
			if err != nil {
				t.Fatalf("LoadConfigEditor: %v", err)
			}
			input := editorInputFromState(state)
			input.Permissions = tt.rules
			if _, err := SaveConfigEditor(path, input); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("SaveConfigEditor error = %v, want it to mention %q", err, tt.wantErr)
			}
			assertEditorConfigUntouched(t, path, original, dir)
		})
	}
}

func TestConfigEditorSaveRejectsInvalidProviders(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*ConfigEditorInput)
		wantErr string
	}{
		{
			name:    "invalid api",
			mutate:  func(in *ConfigEditorInput) { findEditorProvider(in.Providers, "deepseek").API = "gemini" },
			wantErr: "api",
		},
		{
			name:    "invalid auth",
			mutate:  func(in *ConfigEditorInput) { findEditorProvider(in.Providers, "deepseek").Auth = "token" },
			wantErr: "auth",
		},
		{
			name:    "invalid reasoning_replay",
			mutate:  func(in *ConfigEditorInput) { findEditorProvider(in.Providers, "deepseek").ReasoningReplay = "always" },
			wantErr: "reasoning_replay",
		},
		{
			name:    "negative timeout",
			mutate:  func(in *ConfigEditorInput) { findEditorProvider(in.Providers, "deepseek").Timeout = -1 },
			wantErr: "timeout",
		},
		{
			name:    "negative max_tokens",
			mutate:  func(in *ConfigEditorInput) { findEditorProvider(in.Providers, "deepseek").MaxTokens = -1 },
			wantErr: "max_tokens",
		},
		{
			name:    "empty provider name",
			mutate:  func(in *ConfigEditorInput) { in.Providers = append(in.Providers, ConfigEditorProvider{Name: "   "}) },
			wantErr: "name is required",
		},
		{
			name: "duplicate provider name",
			mutate: func(in *ConfigEditorInput) {
				in.Providers = append(in.Providers, ConfigEditorProvider{Name: "deepseek"})
			},
			wantErr: "duplicate provider",
		},
		{
			name: "provider name with whitespace",
			mutate: func(in *ConfigEditorInput) {
				in.Providers = append(in.Providers, ConfigEditorProvider{Name: " spaced"})
			},
			wantErr: "whitespace",
		},
		{
			name: "empty model name",
			mutate: func(in *ConfigEditorInput) {
				p := findEditorProvider(in.Providers, "deepseek")
				p.Models = append(p.Models, ConfigEditorProviderModel{Name: "   "})
			},
			wantErr: "name is required",
		},
		{
			name: "duplicate model name",
			mutate: func(in *ConfigEditorInput) {
				p := findEditorProvider(in.Providers, "deepseek")
				p.Models = append(p.Models, ConfigEditorProviderModel{Name: "deepseek-v4-pro"})
			},
			wantErr: "duplicate model",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path, original := writeConfigEditorFixtureWith(t, dir, configEditorRichFixture)
			state, err := LoadConfigEditor(path)
			if err != nil {
				t.Fatalf("LoadConfigEditor: %v", err)
			}
			input := editorInputFromState(state)
			tt.mutate(&input)
			if _, err := SaveConfigEditor(path, input); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("SaveConfigEditor error = %v, want it to mention %q", err, tt.wantErr)
			}
			assertEditorConfigUntouched(t, path, original, dir)
		})
	}
}
