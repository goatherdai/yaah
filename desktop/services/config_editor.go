package services

// config_editor.go backend for the desktop's guided config editor.
//
// It exposes a display-safe snapshot of the editable parts of config.yaml and
// a guarded writer that only touches those keys. Everything else in the file —
// provider credentials, MCP env/headers, comments, unknown keys and the order
// of untouched nodes — is preserved by mutating a yaml.Node document in place.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/subagent"
	"gopkg.in/yaml.v3"
)

// ConfigEditorDefaults is the editable subset of agents.default returned by
// LoadConfigEditor. It contains no provider credentials or secrets.
type ConfigEditorDefaults struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	Agent           string `json:"agent"`
	CompactionModel string `json:"compaction_model"`
	Approval        string `json:"approval"`
	MCPApproval     string `json:"mcp_approval"`
	Mode            string `json:"mode"`
	MaxIterations   int    `json:"max_iterations"`
	MaxTurns        int    `json:"max_turns"`
	ContextWindow   int    `json:"context_window"`
	// WorkspaceDenyPatterns is nil when the config leaves the key unset
	// (the built-in secret-file defaults apply), an empty non-nil slice
	// when the key is explicitly [] (deny list disabled), or the explicit
	// glob list. A nil input leaves any existing key untouched.
	WorkspaceDenyPatterns []string `json:"workspace_deny_patterns"`
}

// ConfigEditorSubAgent is the editable provider/model routing for sub-agents.
// Empty values inherit the orchestrator's provider or model. A nil pointer in
// ConfigEditorInput leaves the existing routing untouched for older clients.
type ConfigEditorSubAgent struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// ConfigEditorMCPServer is the display-safe, editable view of one MCP server.
// Env and headers are deliberately absent so their values are not sent to
// the renderer. Command, args and URL remain editable and can themselves
// contain literal credentials, so treat this snapshot as sensitive too.
type ConfigEditorMCPServer struct {
	Name      string   `json:"name"`
	Transport string   `json:"transport"`
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	URL       string   `json:"url,omitempty"`
	Framing   string   `json:"framing,omitempty"`
}

// ConfigEditorProviderModel is one structured model entry in a provider's
// model list. Thinking preserves the tri-state override: nil omits the key
// (use registry auto-detection), true forces thinking on, false forces it off.
type ConfigEditorProviderModel struct {
	Name     string `json:"name"`
	Thinking *bool  `json:"thinking,omitempty"`
}

// ConfigEditorProvider is the secret-free provider view used to guide
// provider and default model selection. It carries only the safe editable
// fields: api_key, headers and oauth_* are deliberately absent.
type ConfigEditorProvider struct {
	Name                 string                      `json:"name"`
	DisplayName          string                      `json:"display_name,omitempty"`
	API                  string                      `json:"api,omitempty"`
	Auth                 string                      `json:"auth,omitempty"`
	BaseURL              string                      `json:"base_url,omitempty"`
	Models               []ConfigEditorProviderModel `json:"models"`
	Timeout              int                         `json:"timeout,omitempty"`
	ReasoningReplay      string                      `json:"reasoning_replay,omitempty"`
	SupportsCacheControl bool                        `json:"supports_cache_control,omitempty"`
	MaxTokens            int                         `json:"max_tokens,omitempty"`
}

// ConfigEditorPermissionRule is one ordered permission rule under
// agents.default.permissions. Order is significant: rules are evaluated
// last-match-wins.
type ConfigEditorPermissionRule struct {
	Tool     string `json:"tool"`
	Resource string `json:"resource,omitempty"`
	Effect   string `json:"effect"`
}

// ConfigEditorState is the JSON-safe snapshot LoadConfigEditor returns.
type ConfigEditorState struct {
	Path        string                       `json:"path"`
	Digest      string                       `json:"digest"`
	Defaults    ConfigEditorDefaults         `json:"defaults"`
	SubAgent    ConfigEditorSubAgent         `json:"subagent"`
	Theme       string                       `json:"theme"`
	Providers   []ConfigEditorProvider       `json:"providers"`
	Permissions []ConfigEditorPermissionRule `json:"permissions"`
	MCPServers  []ConfigEditorMCPServer      `json:"mcp_servers"`
	// Agents and Themes are read-only option lists for the editor's
	// selects: the primary-capable persona names and the resolvable theme
	// names. They are never part of ConfigEditorInput — saving cannot
	// change them.
	Agents []string `json:"agents"`
	Themes []string `json:"themes"`
}

// ConfigEditorInput is the complete desired editable state for
// SaveConfigEditor. ExpectedDigest must be the Digest from the load that the
// edits were based on; a mismatch is refused as a stale write. MCPServers is
// the full desired server list: servers omitted from it are removed.
//
// Providers and Permissions are likewise full desired lists, with one
// compatibility nuance: a nil slice (a legacy caller that never sent the
// field) leaves the existing providers/permissions untouched, while a
// non-nil empty slice explicitly removes them all.
type ConfigEditorInput struct {
	ExpectedDigest string                       `json:"expected_digest"`
	Defaults       ConfigEditorDefaults         `json:"defaults"`
	SubAgent       *ConfigEditorSubAgent        `json:"subagent,omitempty"`
	Theme          string                       `json:"theme"`
	Providers      []ConfigEditorProvider       `json:"providers"`
	Permissions    []ConfigEditorPermissionRule `json:"permissions"`
	MCPServers     []ConfigEditorMCPServer      `json:"mcp_servers"`
}

// ConfigEditorSaveResult reports where the write landed, the timestamped
// backup of the previous file (empty when there was no previous file), and the
// digest of the new content for the next save's ExpectedDigest.
type ConfigEditorSaveResult struct {
	Path       string `json:"path"`
	BackupPath string `json:"backup_path"`
	Digest     string `json:"digest"`
}

// LoadConfigEditor reads the config at path and returns its display-safe
// editable snapshot. An empty path resolves through YaahConfigPath. A missing
// file is not an error: it returns the built-in defaults with an empty Digest,
// matching what a first save from a fresh config would expect.
func LoadConfigEditor(path string) (ConfigEditorState, error) {
	resolved, err := configEditorPath(path)
	if err != nil {
		return ConfigEditorState{}, err
	}
	data, exists, err := readConfigEditorBytes(resolved)
	if err != nil {
		return ConfigEditorState{}, fmt.Errorf("read config: %w", err)
	}

	cfg, err := config.LoadFromBytes(data)
	if err != nil {
		return ConfigEditorState{}, fmt.Errorf("load config %s: %w", resolved, err)
	}

	digest := ""
	if exists {
		digest = configEditorDigest(data)
	}
	return ConfigEditorState{
		Path:     resolved,
		Digest:   digest,
		Defaults: editorDefaultsFromConfig(cfg.Agent.Default),
		SubAgent: ConfigEditorSubAgent{
			Provider: cfg.Agent.SubAgent.Provider,
			Model:    cfg.Agent.SubAgent.Model,
		},
		Theme:       cfg.Theme,
		Providers:   editorDisplayProviders(cfg.Providers),
		Permissions: editorDisplayPermissions(cfg.Agent.Default.Permissions),
		MCPServers:  editorDisplayMCPServers(cfg.MCPServers),
		Agents:      editorPersonaNames(),
		Themes:      listThemes(filepath.Join(config.HomeDir(), "themes")),
	}, nil
}

// editorPersonaNames returns the primary-capable persona names in
// subagent.Personas() order for a fresh registry — built-in roles only, since
// the config editor has no session-scoped registry to discover user roles.
func editorPersonaNames() []string {
	personas := subagent.NewRoleRegistry().Personas()
	names := make([]string, 0, len(personas))
	for _, persona := range personas {
		names = append(names, persona.Name)
	}
	return names
}

// listThemes returns the theme names selectable in the editor: the builtins
// (default, dark, light) first, then the base names of *.yml / *.yaml files
// under dir, sorted and deduplicated against the builtins. A missing or
// unreadable dir yields just the builtins — theme discovery is advisory,
// never an error path.
func listThemes(dir string) []string {
	names := []string{"default", "dark", "light"}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		seen[name] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return names
	}
	var extra []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := filepath.Ext(entry.Name())
		if ext != ".yml" && ext != ".yaml" {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ext)
		lower := strings.ToLower(name)
		if name == "" || seen[name] || lower == "default" || lower == "dark" || lower == "light" {
			continue
		}
		seen[name] = true
		extra = append(extra, name)
	}
	sort.Strings(extra)
	return append(names, extra...)
}

// SaveConfigEditor validates the candidate produced from input and commits it
// to the config at path (empty resolves through YaahConfigPath).
//
// The existing file is never touched until validation succeeds: the current
// file's digest must equal input.ExpectedDigest, the edited document is
// validated through a config load plus config.Validate, and only then is a
// timestamped backup written beside the config and the candidate replaced
// atomically (preserving mode and writing through symlinks).
func SaveConfigEditor(path string, input ConfigEditorInput) (ConfigEditorSaveResult, error) {
	resolved, err := configEditorPath(path)
	if err != nil {
		return ConfigEditorSaveResult{}, err
	}
	data, exists, err := readConfigEditorBytes(resolved)
	if err != nil {
		return ConfigEditorSaveResult{}, fmt.Errorf("read config: %w", err)
	}
	currentDigest := ""
	if exists {
		currentDigest = configEditorDigest(data)
	}
	if input.ExpectedDigest != currentDigest {
		return ConfigEditorSaveResult{}, fmt.Errorf(
			"config changed since it was loaded: expected digest %q, current digest %q",
			input.ExpectedDigest, currentDigest)
	}
	currentCfg, err := config.LoadFromBytes(data)
	if err != nil {
		return ConfigEditorSaveResult{}, fmt.Errorf("load current config: %w", err)
	}
	if err := validateConfigEditorInput(input, currentCfg.Providers); err != nil {
		return ConfigEditorSaveResult{}, err
	}

	doc, err := readConfigEditorNode(data)
	if err != nil {
		return ConfigEditorSaveResult{}, err
	}
	root := doc.Content[0]

	baselineCfg, err := config.LoadFromBytes(nil)
	if err != nil {
		return ConfigEditorSaveResult{}, fmt.Errorf("load config defaults: %w", err)
	}
	if err := applyEditorDefaults(root, input.Defaults, editorDefaultsFromConfig(baselineCfg.Agent.Default), input.Permissions); err != nil {
		return ConfigEditorSaveResult{}, err
	}
	if err := applyEditorSubAgent(root, input.SubAgent); err != nil {
		return ConfigEditorSaveResult{}, err
	}
	applyEditorTheme(root, input.Theme)
	if err := applyEditorProviders(root, input.Providers); err != nil {
		return ConfigEditorSaveResult{}, err
	}
	if err := applyEditorMCPServers(root, input.MCPServers); err != nil {
		return ConfigEditorSaveResult{}, err
	}

	candidate, err := yaml.Marshal(doc)
	if err != nil {
		return ConfigEditorSaveResult{}, fmt.Errorf("marshal config: %w", err)
	}
	if err := validateConfigEditorCandidate(candidate); err != nil {
		return ConfigEditorSaveResult{}, err
	}

	// Re-read after validation to narrow the race between the digest check and
	// the commit: if the file changed while the candidate was built, refuse
	// rather than overwrite another writer's edit.
	dataAtCommit, existsAtCommit, err := readConfigEditorBytes(resolved)
	if err != nil {
		return ConfigEditorSaveResult{}, fmt.Errorf("read config: %w", err)
	}
	commitDigest := ""
	if existsAtCommit {
		commitDigest = configEditorDigest(dataAtCommit)
	}
	if commitDigest != input.ExpectedDigest {
		return ConfigEditorSaveResult{}, fmt.Errorf(
			"config changed while saving: expected digest %q, current digest %q",
			input.ExpectedDigest, commitDigest)
	}

	backupPath := ""
	if existsAtCommit {
		backupPath, err = writeConfigEditorBackup(resolved, dataAtCommit)
		if err != nil {
			return ConfigEditorSaveResult{}, fmt.Errorf("backup config: %w", err)
		}
	}
	if err := config.WriteConfigNodeAtomic(resolved, doc); err != nil {
		if backupPath != "" {
			return ConfigEditorSaveResult{}, fmt.Errorf("write config: %w (backup at %s)", err, backupPath)
		}
		return ConfigEditorSaveResult{}, fmt.Errorf("write config: %w", err)
	}
	return ConfigEditorSaveResult{
		Path:       resolved,
		BackupPath: backupPath,
		Digest:     configEditorDigest(candidate),
	}, nil
}

func configEditorPath(path string) (string, error) {
	if strings.TrimSpace(path) != "" {
		return path, nil
	}
	return YaahConfigPath()
}

func readConfigEditorBytes(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

func configEditorDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func editorDefaultsFromConfig(d config.Defaults) ConfigEditorDefaults {
	var denyPatterns []string
	if d.WorkspaceDenyPatterns != nil {
		denyPatterns = make([]string, len(d.WorkspaceDenyPatterns))
		copy(denyPatterns, d.WorkspaceDenyPatterns)
	}
	return ConfigEditorDefaults{
		Provider:              d.Provider,
		Model:                 d.Model,
		Agent:                 d.Agent,
		CompactionModel:       d.CompactionModel,
		Approval:              d.Approval,
		MCPApproval:           d.MCPApproval,
		Mode:                  d.Mode,
		MaxIterations:         d.MaxLoopCycles,
		MaxTurns:              d.MaxToolTurns,
		ContextWindow:         d.ContextWindow,
		WorkspaceDenyPatterns: denyPatterns,
	}
}

func editorDisplayProviders(providers map[string]config.Provider) []ConfigEditorProvider {
	names := make([]string, 0, len(providers))
	for name := range providers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]ConfigEditorProvider, 0, len(names))
	for _, name := range names {
		p := providers[name]
		models := make([]ConfigEditorProviderModel, 0, len(p.Models))
		for _, m := range p.Models {
			entry := ConfigEditorProviderModel{Name: m.Name}
			if m.Thinking != nil {
				thinking := *m.Thinking
				entry.Thinking = &thinking
			}
			models = append(models, entry)
		}
		out = append(out, ConfigEditorProvider{
			Name:                 name,
			DisplayName:          p.Name,
			API:                  p.API,
			Auth:                 p.Auth,
			BaseURL:              p.BaseURL,
			Models:               models,
			Timeout:              p.TimeoutSeconds,
			ReasoningReplay:      p.ReasoningReplay,
			SupportsCacheControl: p.SupportsCacheControl,
			MaxTokens:            p.MaxTokens,
		})
	}
	return out
}

func editorDisplayPermissions(rules permissions.Rules) []ConfigEditorPermissionRule {
	out := make([]ConfigEditorPermissionRule, 0, len(rules))
	for _, rule := range rules {
		out = append(out, ConfigEditorPermissionRule{
			Tool:     rule.Tool,
			Resource: rule.Resource,
			Effect:   string(rule.Effect),
		})
	}
	return out
}

func editorDisplayMCPServers(servers map[string]config.MCPServerConfig) []ConfigEditorMCPServer {
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]ConfigEditorMCPServer, 0, len(names))
	for _, name := range names {
		entry := servers[name]
		transport := entry.Transport
		if transport == "" {
			switch {
			case entry.Command != "":
				transport = "stdio"
			case entry.URL != "":
				transport = "http"
			}
		}
		var args []string
		if len(entry.Args) > 0 {
			args = append([]string(nil), entry.Args...)
		}
		out = append(out, ConfigEditorMCPServer{
			Name:      name,
			Transport: transport,
			Command:   entry.Command,
			Args:      args,
			URL:       entry.URL,
			Framing:   entry.Framing,
		})
	}
	return out
}

func validateConfigEditorInput(input ConfigEditorInput, currentProviders map[string]config.Provider) error {
	// The default provider is checked against the candidate provider set, not
	// the current file: a save that adds a provider and selects it in one go
	// must pass, and a save that removes the current default provider must fail
	// even though the name still exists in the file being replaced.
	candidateProviders := make(map[string]struct{}, len(input.Providers))
	if input.Providers != nil {
		seen := make(map[string]bool, len(input.Providers))
		for i, p := range input.Providers {
			if strings.TrimSpace(p.Name) == "" {
				return fmt.Errorf("providers[%d].name is required", i)
			}
			if strings.TrimSpace(p.Name) != p.Name {
				return fmt.Errorf("providers[%d].name must not have leading or trailing whitespace", i)
			}
			if seen[p.Name] {
				return fmt.Errorf("duplicate provider %q", p.Name)
			}
			seen[p.Name] = true
			candidateProviders[p.Name] = struct{}{}
			switch p.API {
			case "", "openai", "anthropic", "copilot":
			default:
				return fmt.Errorf("providers.%s.api %q is invalid (must be openai, anthropic, or copilot)", p.Name, p.API)
			}
			switch p.Auth {
			case "", "api_key", "oauth":
			default:
				return fmt.Errorf("providers.%s.auth %q is invalid (must be api_key or oauth)", p.Name, p.Auth)
			}
			switch p.ReasoningReplay {
			case "", "auto", "text", "omit":
			default:
				return fmt.Errorf("providers.%s.reasoning_replay %q is invalid (must be auto, text, or omit)", p.Name, p.ReasoningReplay)
			}
			if p.Timeout < 0 {
				return fmt.Errorf("providers.%s.timeout must not be negative", p.Name)
			}
			if p.MaxTokens < 0 {
				return fmt.Errorf("providers.%s.max_tokens must not be negative", p.Name)
			}
			modelSeen := make(map[string]bool, len(p.Models))
			for j, m := range p.Models {
				if strings.TrimSpace(m.Name) == "" {
					return fmt.Errorf("providers.%s.models[%d].name is required", p.Name, j)
				}
				if modelSeen[m.Name] {
					return fmt.Errorf("duplicate model %q in provider %s", m.Name, p.Name)
				}
				modelSeen[m.Name] = true
			}
		}
	} else {
		for name := range currentProviders {
			candidateProviders[name] = struct{}{}
		}
	}
	if input.Defaults.Provider != "" {
		if _, ok := candidateProviders[input.Defaults.Provider]; !ok {
			return fmt.Errorf("agents.default.provider %q is not defined in providers", input.Defaults.Provider)
		}
	}
	if input.SubAgent != nil && input.SubAgent.Provider != "" {
		if _, ok := candidateProviders[input.SubAgent.Provider]; !ok {
			return fmt.Errorf("agents.subagent.provider %q is not defined in providers", input.SubAgent.Provider)
		}
	}
	if input.Defaults.MaxTurns < 0 {
		return fmt.Errorf("agents.default.max_turns must not be negative")
	}
	if input.Defaults.MaxIterations < 0 {
		return fmt.Errorf("agents.default.max_iterations must not be negative")
	}
	if input.Defaults.ContextWindow < 0 {
		return fmt.Errorf("agents.default.context_window must not be negative")
	}
	seen := make(map[string]bool, len(input.MCPServers))
	for i, srv := range input.MCPServers {
		if strings.TrimSpace(srv.Name) == "" {
			return fmt.Errorf("mcp_servers[%d].name is required", i)
		}
		if seen[srv.Name] {
			return fmt.Errorf("duplicate MCP server %q", srv.Name)
		}
		seen[srv.Name] = true
		if strings.TrimSpace(srv.Name) != srv.Name {
			return fmt.Errorf("mcp_servers[%d].name must not have leading or trailing whitespace", i)
		}
		switch srv.Transport {
		case "stdio", "http":
		default:
			return fmt.Errorf("mcp_servers.%s.transport %q is invalid (must be stdio or http)", srv.Name, srv.Transport)
		}
		if srv.Transport == "stdio" && strings.TrimSpace(srv.Command) == "" {
			return fmt.Errorf("mcp_servers.%s.command is required for stdio transport", srv.Name)
		}
		if srv.Transport == "http" && strings.TrimSpace(srv.URL) == "" {
			return fmt.Errorf("mcp_servers.%s.url is required for http transport", srv.Name)
		}
		switch srv.Framing {
		case "", "newline", "framed":
		default:
			return fmt.Errorf("mcp_servers.%s.framing %q is invalid (must be newline or framed)", srv.Name, srv.Framing)
		}
	}
	if input.Permissions != nil {
		seenRules := make(map[string]bool, len(input.Permissions))
		seenTools := make(map[string]bool, len(input.Permissions))
		lastTool := ""
		for i, rule := range input.Permissions {
			if strings.TrimSpace(rule.Tool) == "" {
				return fmt.Errorf("permissions[%d].tool is required", i)
			}
			switch rule.Effect {
			case "allow", "deny", "ask":
			case "allow_prefix":
				if rule.Tool != "bash" {
					return fmt.Errorf("permissions[%d].effect allow_prefix is supported only for bash", i)
				}
				if strings.TrimSpace(rule.Resource) == "" {
					return fmt.Errorf("permissions[%d].resource is required for allow_prefix", i)
				}
			default:
				return fmt.Errorf("permissions[%d].effect %q is invalid (must be allow, allow_prefix, deny, or ask)", i, rule.Effect)
			}
			key := rule.Tool + "\x00" + rule.Resource
			if seenRules[key] {
				return fmt.Errorf("duplicate permission rule for tool %q and resource %q", rule.Tool, rule.Resource)
			}
			seenRules[key] = true
			// YAML's per-tool mapping cannot represent interleaved tools. Keep
			// each tool in one contiguous block so the UI order round-trips.
			if rule.Tool != lastTool {
				if seenTools[rule.Tool] {
					return fmt.Errorf("permission rules for tool %q must be contiguous; reorder them into one group", rule.Tool)
				}
				seenTools[rule.Tool] = true
				lastTool = rule.Tool
			}
		}
	}
	return nil
}

func validateConfigEditorCandidate(data []byte) error {
	cfg, err := config.LoadFromBytes(data)
	if err != nil {
		return fmt.Errorf("candidate config is invalid: %w", err)
	}
	if err := config.Validate(cfg); err != nil {
		return fmt.Errorf("candidate config is invalid: %w", err)
	}
	return nil
}

// readConfigEditorNode parses data into a YAML document whose root is a
// mapping, creating an empty mapping for absent/empty content.
func readConfigEditorNode(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if len(data) > 0 {
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parse config: %w", err)
		}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return &yaml.Node{
			Kind:    yaml.DocumentNode,
			Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}},
		}, nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		if isEditorNull(root) {
			toEditorMapping(root)
		} else {
			return nil, fmt.Errorf("config root is not a mapping")
		}
	}
	return &doc, nil
}

// applyEditorSubAgent updates only provider and model beneath agents.subagent.
// Concurrency, timeouts, roles, containment, unknown keys and comments are
// preserved. Nil is the legacy-client compatibility path and changes nothing.
func applyEditorSubAgent(root *yaml.Node, desired *ConfigEditorSubAgent) error {
	if desired == nil {
		return nil
	}
	agentsVal := editorFindValue(root, "agents")
	if agentsVal != nil && !isEditorNull(agentsVal) && agentsVal.Kind != yaml.MappingNode {
		return fmt.Errorf("config key `agents` is not a mapping")
	}
	subAgentVal := editorFindValue(agentsVal, "subagent")
	if subAgentVal != nil && !isEditorNull(subAgentVal) && subAgentVal.Kind != yaml.MappingNode {
		return fmt.Errorf("config key `agents.subagent` is not a mapping")
	}
	existingProvider := editorFindValue(subAgentVal, "provider")
	existingModel := editorFindValue(subAgentVal, "model")
	if existingProvider == nil && existingModel == nil && desired.Provider == "" && desired.Model == "" {
		return nil
	}

	agentsMap := agentsVal
	if agentsMap == nil || isEditorNull(agentsMap) {
		if agentsMap == nil {
			agentsMap = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			root.Content = append(root.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "agents"},
				agentsMap,
			)
		} else {
			toEditorMapping(agentsMap)
		}
	}
	subAgentMap := editorFindValue(agentsMap, "subagent")
	if subAgentMap == nil {
		subAgentMap = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		agentsMap.Content = append(agentsMap.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "subagent"},
			subAgentMap,
		)
	} else if isEditorNull(subAgentMap) {
		toEditorMapping(subAgentMap)
	}
	editorSetOptionalString(subAgentMap, "provider", desired.Provider)
	editorSetOptionalString(subAgentMap, "model", desired.Model)
	return nil
}

type editorStringField struct {
	key      string
	value    string
	baseline string
}

type editorIntField struct {
	key      string
	value    int
	baseline int
}

func applyEditorDefaults(root *yaml.Node, desired, baseline ConfigEditorDefaults, desiredPermissions []ConfigEditorPermissionRule) error {
	agentsVal := editorFindValue(root, "agents")
	var agentsMap, agentsNull *yaml.Node
	if agentsVal != nil {
		switch {
		case isEditorNull(agentsVal):
			agentsNull = agentsVal
		case agentsVal.Kind == yaml.MappingNode:
			agentsMap = agentsVal
		default:
			return fmt.Errorf("config key `agents` is not a mapping")
		}
	}

	var defaultMap, defaultNull *yaml.Node
	if agentsMap != nil {
		if v := editorFindValue(agentsMap, "default"); v != nil {
			switch {
			case isEditorNull(v):
				defaultNull = v
			case v.Kind == yaml.MappingNode:
				defaultMap = v
			default:
				return fmt.Errorf("config key `agents.default` is not a mapping")
			}
		}
	}

	stringFields := []editorStringField{
		{"provider", desired.Provider, baseline.Provider},
		{"model", desired.Model, baseline.Model},
		{"agent", desired.Agent, baseline.Agent},
		{"compaction_model", desired.CompactionModel, baseline.CompactionModel},
		{"approval", desired.Approval, baseline.Approval},
		{"mcp_approval", desired.MCPApproval, baseline.MCPApproval},
		{"mode", desired.Mode, baseline.Mode},
	}
	intFields := []editorIntField{
		{"max_iterations", desired.MaxIterations, baseline.MaxIterations},
		{"max_turns", desired.MaxTurns, baseline.MaxTurns},
		{"context_window", desired.ContextWindow, baseline.ContextWindow},
	}

	needsChange := false
	for _, f := range stringFields {
		if (defaultMap != nil && editorFindValue(defaultMap, f.key) != nil) || f.value != f.baseline {
			needsChange = true
			break
		}
	}
	if !needsChange {
		for _, f := range intFields {
			if (defaultMap != nil && editorFindValue(defaultMap, f.key) != nil) || f.value != f.baseline {
				needsChange = true
				break
			}
		}
	}
	if !needsChange && desired.WorkspaceDenyPatterns != nil {
		needsChange = true
	}
	if !needsChange && desiredPermissions != nil {
		if len(desiredPermissions) > 0 || (defaultMap != nil && editorFindValue(defaultMap, "permissions") != nil) {
			needsChange = true
		}
	}
	if !needsChange {
		return nil
	}

	if agentsMap == nil {
		if agentsNull != nil {
			toEditorMapping(agentsNull)
			agentsMap = agentsNull
		} else {
			agentsMap = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			root.Content = append(root.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "agents"},
				agentsMap,
			)
		}
	}
	if defaultMap == nil {
		if defaultNull != nil {
			toEditorMapping(defaultNull)
			defaultMap = defaultNull
		} else {
			defaultMap = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			agentsMap.Content = append(agentsMap.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "default"},
				defaultMap,
			)
		}
	}

	for _, f := range stringFields {
		if editorFindValue(defaultMap, f.key) == nil && f.value == f.baseline {
			continue
		}
		editorSetStringKey(defaultMap, f.key, f.value)
	}
	for _, f := range intFields {
		if editorFindValue(defaultMap, f.key) == nil && f.value == f.baseline {
			continue
		}
		editorSetIntKey(defaultMap, f.key, f.value)
	}
	if desired.WorkspaceDenyPatterns != nil {
		editorSetStringListKey(defaultMap, "workspace_deny_patterns", desired.WorkspaceDenyPatterns)
	}
	if desiredPermissions != nil {
		if len(desiredPermissions) == 0 {
			// An explicit empty list clears the ruleset by removing the key.
			editorRemoveKey(defaultMap, "permissions")
		} else if !editorPermissionsMatch(defaultMap, desiredPermissions) {
			rules := make(permissions.Rules, 0, len(desiredPermissions))
			for _, rule := range desiredPermissions {
				rules = append(rules, permissions.Rule{
					Tool:     rule.Tool,
					Resource: rule.Resource,
					Effect:   permissions.Effect(rule.Effect),
				})
			}
			marshaled, err := rules.MarshalYAML()
			if err != nil {
				return fmt.Errorf("marshal permissions: %w", err)
			}
			node, ok := marshaled.(*yaml.Node)
			if !ok {
				return fmt.Errorf("marshal permissions: unexpected node type %T", marshaled)
			}
			editorSetNodeKey(defaultMap, "permissions", node)
		}
	}
	return nil
}

// editorPermissionsMatch reports whether the existing permissions node already
// decodes to the desired ordered rules, so an untouched ruleset keeps its
// original formatting and comments.
func editorPermissionsMatch(defaultMap *yaml.Node, desired []ConfigEditorPermissionRule) bool {
	existing := editorFindValue(defaultMap, "permissions")
	if existing == nil {
		return false
	}
	var rules permissions.Rules
	if err := existing.Decode(&rules); err != nil {
		return false
	}
	if len(rules) != len(desired) {
		return false
	}
	for i, rule := range rules {
		want := desired[i]
		if rule.Tool != want.Tool || rule.Resource != want.Resource || string(rule.Effect) != want.Effect {
			return false
		}
	}
	return true
}

func applyEditorProviders(root *yaml.Node, desired []ConfigEditorProvider) error {
	if desired == nil {
		// A nil list is a legacy input that never carried providers: leave the
		// existing provider nodes untouched.
		return nil
	}
	slot := editorFindValue(root, "providers")
	var mapping, nullVal *yaml.Node
	if slot != nil {
		switch {
		case isEditorNull(slot):
			nullVal = slot
		case slot.Kind == yaml.MappingNode:
			mapping = slot
		default:
			return fmt.Errorf("config key `providers` is not a mapping")
		}
	}

	if len(desired) == 0 {
		if mapping == nil {
			return nil
		}
		mapping.Content = nil
		return nil
	}

	if mapping == nil {
		if nullVal != nil {
			toEditorMapping(nullVal)
			mapping = nullVal
		} else {
			mapping = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			root.Content = append(root.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "providers"},
				mapping,
			)
		}
	}

	wanted := make(map[string]ConfigEditorProvider, len(desired))
	for _, p := range desired {
		wanted[p.Name] = p
	}
	// A remove-and-recreate in one save is indistinguishable from a rename.
	// Refuse that shape when the removed provider carries secrets or other
	// non-editable fields rather than silently dropping them; the UI directs
	// users to two saves.
	additions := 0
	for _, p := range desired {
		if editorFindValue(mapping, p.Name) == nil {
			additions++
		}
	}
	if additions > 0 {
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			nameNode, valueNode := mapping.Content[i], mapping.Content[i+1]
			if _, ok := wanted[nameNode.Value]; ok {
				continue
			}
			if editorProviderHasSecrets(valueNode) {
				return fmt.Errorf("providers.%s has credentials or non-editable fields: remove it in one save before creating a replacement in another", nameNode.Value)
			}
		}
	}
	kept := make([]*yaml.Node, 0, len(mapping.Content))
	handled := make(map[string]bool, len(desired))
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		nameNode, valueNode := mapping.Content[i], mapping.Content[i+1]
		p, ok := wanted[nameNode.Value]
		if !ok {
			continue
		}
		if isEditorNull(valueNode) {
			toEditorMapping(valueNode)
		} else if valueNode.Kind != yaml.MappingNode {
			return fmt.Errorf("providers.%s is not a mapping", nameNode.Value)
		}
		applyEditorProviderFields(valueNode, p)
		kept = append(kept, nameNode, valueNode)
		handled[p.Name] = true
	}
	for _, p := range desired {
		if handled[p.Name] {
			continue
		}
		node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		applyEditorProviderFields(node, p)
		kept = append(kept,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: p.Name},
			node,
		)
	}
	mapping.Content = kept
	return nil
}

// editorProviderHasSecrets reports whether an existing provider mapping carries
// any field the editor may not rewrite: credentials, headers, OAuth settings, or
// unknown keys. Those providers must be removed in their own save before a
// replacement can be created.
func editorProviderHasSecrets(valueNode *yaml.Node) bool {
	if valueNode == nil || valueNode.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(valueNode.Content); i += 2 {
		switch valueNode.Content[i].Value {
		case "name", "api", "auth", "base_url", "models", "timeout", "reasoning_replay", "supports_cache_control", "max_tokens":
		default:
			return true
		}
	}
	return false
}

// applyEditorProviderFields rewrites only the named safe fields of one provider
// mapping. Credentials, headers, OAuth fields and unknown keys are left untouched.
func applyEditorProviderFields(mapping *yaml.Node, p ConfigEditorProvider) {
	editorSetOptionalString(mapping, "name", p.DisplayName)
	editorSetOptionalString(mapping, "api", p.API)
	editorSetOptionalString(mapping, "auth", p.Auth)
	editorSetOptionalString(mapping, "base_url", p.BaseURL)
	editorSetOptionalInt(mapping, "timeout", p.Timeout)
	editorSetOptionalString(mapping, "reasoning_replay", p.ReasoningReplay)
	editorSetOptionalBool(mapping, "supports_cache_control", p.SupportsCacheControl)
	editorSetOptionalInt(mapping, "max_tokens", p.MaxTokens)
	applyEditorProviderModels(mapping, p.Models)
}

func applyEditorProviderModels(mapping *yaml.Node, models []ConfigEditorProviderModel) {
	existing := editorFindValue(mapping, "models")
	if len(models) == 0 {
		if existing != nil {
			editorRemoveKey(mapping, "models")
		}
		return
	}
	if existing != nil && editorProviderModelsMatch(existing, models) {
		return
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, m := range models {
		entry := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		entry.Content = append(entry.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: m.Name},
		)
		if m.Thinking != nil {
			entry.Content = append(entry.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "thinking"},
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(*m.Thinking)},
			)
		}
		seq.Content = append(seq.Content, entry)
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == "models" {
			mapping.Content[i+1] = seq
			return
		}
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "models"},
		seq,
	)
}

func editorProviderModelsMatch(node *yaml.Node, desired []ConfigEditorProviderModel) bool {
	if node == nil || node.Kind != yaml.SequenceNode || len(node.Content) != len(desired) {
		return false
	}
	for i, want := range desired {
		name, thinking, ok := editorModelEntry(node.Content[i])
		if !ok || name != want.Name || !editorThinkingEqual(thinking, want.Thinking) {
			return false
		}
	}
	return true
}

func editorModelEntry(node *yaml.Node) (string, *bool, bool) {
	if node == nil {
		return "", nil, false
	}
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag == "!!null" {
			return "", nil, false
		}
		return node.Value, nil, true
	case yaml.MappingNode:
		nameNode := editorFindValue(node, "name")
		if nameNode == nil || nameNode.Kind != yaml.ScalarNode {
			return "", nil, false
		}
		thinkingNode := editorFindValue(node, "thinking")
		if thinkingNode == nil || isEditorNull(thinkingNode) {
			return nameNode.Value, nil, true
		}
		if thinkingNode.Kind != yaml.ScalarNode {
			return "", nil, false
		}
		switch thinkingNode.Value {
		case "true":
			v := true
			return nameNode.Value, &v, true
		case "false":
			v := false
			return nameNode.Value, &v, true
		default:
			return "", nil, false
		}
	default:
		return "", nil, false
	}
}

func editorThinkingEqual(a, b *bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func applyEditorTheme(root *yaml.Node, theme string) {
	if editorFindValue(root, "theme") != nil {
		editorSetStringKey(root, "theme", theme)
		return
	}
	if theme == "" {
		return
	}
	editorSetStringKey(root, "theme", theme)
}

func applyEditorMCPServers(root *yaml.Node, desired []ConfigEditorMCPServer) error {
	slot := editorFindValue(root, "mcp_servers")
	var mapping, nullVal *yaml.Node
	if slot != nil {
		switch {
		case isEditorNull(slot):
			nullVal = slot
		case slot.Kind == yaml.MappingNode:
			mapping = slot
		default:
			return fmt.Errorf("config key `mcp_servers` is not a mapping")
		}
	}

	if len(desired) == 0 {
		if mapping == nil {
			return nil
		}
		// The desired list is the complete server set: no entries means every
		// existing server is removed explicitly.
		mapping.Content = nil
		return nil
	}

	if mapping == nil {
		if nullVal != nil {
			toEditorMapping(nullVal)
			mapping = nullVal
		} else {
			mapping = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			root.Content = append(root.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "mcp_servers"},
				mapping,
			)
		}
	}

	wanted := make(map[string]ConfigEditorMCPServer, len(desired))
	for _, srv := range desired {
		wanted[srv.Name] = srv
	}
	// A remove-and-recreate in one save is indistinguishable from a rename.
	// Refuse that shape when the removed entry carries secrets rather than
	// silently dropping its env/headers; the UI directs users to two saves.
	additions := 0
	for _, srv := range desired {
		if editorFindValue(mapping, srv.Name) == nil {
			additions++
		}
	}
	if additions > 0 {
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			nameNode, valueNode := mapping.Content[i], mapping.Content[i+1]
			if _, ok := wanted[nameNode.Value]; ok {
				continue
			}
			if editorMCPServerHasProtectedFields(valueNode) {
				return fmt.Errorf("mcp_servers.%s has environment, headers, credentials, or non-editable fields: remove it in one save before creating a replacement in another", nameNode.Value)
			}
		}
	}
	kept := make([]*yaml.Node, 0, len(mapping.Content))
	handled := make(map[string]bool, len(desired))
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		nameNode, valueNode := mapping.Content[i], mapping.Content[i+1]
		srv, ok := wanted[nameNode.Value]
		if !ok {
			continue
		}
		if isEditorNull(valueNode) {
			toEditorMapping(valueNode)
		} else if valueNode.Kind != yaml.MappingNode {
			return fmt.Errorf("mcp_servers.%s is not a mapping", nameNode.Value)
		}
		applyEditorMCPServerFields(valueNode, srv)
		kept = append(kept, nameNode, valueNode)
		handled[srv.Name] = true
	}
	for _, srv := range desired {
		if handled[srv.Name] {
			continue
		}
		node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		applyEditorMCPServerFields(node, srv)
		kept = append(kept,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: srv.Name},
			node,
		)
	}
	mapping.Content = kept
	return nil
}

// editorMCPServerHasProtectedFields reports whether an existing server has
// anything the guided editor does not rewrite. This includes env/headers and
// unknown future fields; command/args/url can also carry literal credentials,
// so replacing such an entry requires an explicit separate removal save.
func editorMCPServerHasProtectedFields(valueNode *yaml.Node) bool {
	if valueNode == nil || valueNode.Kind != yaml.MappingNode {
		return true
	}
	for i := 0; i+1 < len(valueNode.Content); i += 2 {
		switch valueNode.Content[i].Value {
		case "command", "args", "url", "transport", "framing":
		default:
			return true
		}
	}
	// Connection fields themselves may contain literal credentials. Since the
	// snapshot necessarily exposes them for editing, only a same-name update is
	// safe; a remove+add must always be split when the old entry had content.
	return len(valueNode.Content) > 0
}

// applyEditorMCPServerFields rewrites only the named safe fields of one MCP
// server mapping. Env, headers and unknown keys are left untouched. Transport
// is always written explicitly because the runtime rejects an empty transport.
func applyEditorMCPServerFields(mapping *yaml.Node, srv ConfigEditorMCPServer) {
	editorSetOptionalString(mapping, "command", srv.Command)
	editorSetOptionalStringList(mapping, "args", srv.Args)
	editorSetOptionalString(mapping, "url", srv.URL)
	editorSetStringKey(mapping, "transport", srv.Transport)
	editorSetOptionalString(mapping, "framing", srv.Framing)
}

func editorSetOptionalString(mapping *yaml.Node, key, value string) {
	if value == "" {
		editorRemoveKey(mapping, key)
		return
	}
	editorSetStringKey(mapping, key, value)
}

func editorSetOptionalStringList(mapping *yaml.Node, key string, values []string) {
	if len(values) == 0 {
		editorRemoveKey(mapping, key)
		return
	}
	editorSetStringListKey(mapping, key, values)
}

func editorSetOptionalInt(mapping *yaml.Node, key string, value int) {
	if value == 0 {
		editorRemoveKey(mapping, key)
		return
	}
	editorSetIntKey(mapping, key, value)
}

func editorSetOptionalBool(mapping *yaml.Node, key string, value bool) {
	if !value {
		editorRemoveKey(mapping, key)
		return
	}
	editorSetBoolKey(mapping, key, true)
}

func editorFindValue(mapping *yaml.Node, key string) *yaml.Node {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func isEditorNull(n *yaml.Node) bool {
	if n == nil || n.Kind == 0 || n.Tag == "!!null" {
		return true
	}
	return n.Kind == yaml.ScalarNode && n.Tag == "" && n.Value == ""
}

func toEditorMapping(n *yaml.Node) {
	n.Kind = yaml.MappingNode
	n.Tag = "!!map"
	n.Value = ""
	n.Style = 0
	n.Content = nil
}

func editorSetStringKey(mapping *yaml.Node, key, value string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		v := mapping.Content[i+1]
		if v.Kind == yaml.ScalarNode && v.Tag == "!!str" && v.Value == value {
			return
		}
		v.Kind = yaml.ScalarNode
		v.Tag = "!!str"
		v.Style = 0
		v.Value = value
		v.Content = nil
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value},
	)
}

func editorSetIntKey(mapping *yaml.Node, key string, value int) {
	text := strconv.Itoa(value)
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		v := mapping.Content[i+1]
		if v.Kind == yaml.ScalarNode && v.Tag == "!!int" && v.Value == text {
			return
		}
		v.Kind = yaml.ScalarNode
		v.Tag = "!!int"
		v.Style = 0
		v.Value = text
		v.Content = nil
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: text},
	)
}

func editorSetBoolKey(mapping *yaml.Node, key string, value bool) {
	text := strconv.FormatBool(value)
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		v := mapping.Content[i+1]
		if v.Kind == yaml.ScalarNode && v.Tag == "!!bool" && v.Value == text {
			return
		}
		v.Kind = yaml.ScalarNode
		v.Tag = "!!bool"
		v.Style = 0
		v.Value = text
		v.Content = nil
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: text},
	)
}

func editorSetNodeKey(mapping *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		mapping.Content[i+1] = value
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		value,
	)
}

func editorSetStringListKey(mapping *yaml.Node, key string, values []string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		v := mapping.Content[i+1]
		if editorSequenceMatches(v, values) {
			return
		}
		v.Kind = yaml.SequenceNode
		v.Tag = "!!seq"
		v.Style = 0
		v.Value = ""
		v.Content = make([]*yaml.Node, 0, len(values))
		for _, value := range values {
			v.Content = append(v.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
		}
		return
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, value := range values {
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		seq,
	)
}

func editorSequenceMatches(n *yaml.Node, values []string) bool {
	if n.Kind != yaml.SequenceNode || n.Tag != "!!seq" || len(n.Content) != len(values) {
		return false
	}
	for i, value := range values {
		item := n.Content[i]
		if item.Kind != yaml.ScalarNode || item.Tag != "!!str" || item.Value != value {
			return false
		}
	}
	return true
}

func editorRemoveKey(mapping *yaml.Node, key string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return
		}
	}
}

// writeConfigEditorBackup copies the current config bytes to a timestamped
// sibling file in the same directory as path. The backup is created with the
// original file's permission bits and synced before it is reported.
func writeConfigEditorBackup(path string, data []byte) (string, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	mode := os.FileMode(0o600)
	fi, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err == nil {
		mode = fi.Mode().Perm()
	}
	stamp := time.Now().UTC().Format("20060102-150405")
	f, err := os.CreateTemp(dir, filepath.Base(path)+".bak-"+stamp+"-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	discard := func(err error) (string, error) {
		f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		return discard(err)
	}
	if err := f.Sync(); err != nil {
		return discard(err)
	}
	if err := f.Chmod(mode); err != nil {
		return discard(err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}
