package services

import (
	"errors"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

// MCPServerInfo is the display-safe summary of one configured MCP server.
// Environment values and headers are deliberately omitted so secrets from
// config.yaml never reach the renderer.
type MCPServerInfo struct {
	Name      string   `json:"name"`
	Transport string   `json:"transport"`
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	URL       string   `json:"url,omitempty"`
}

type yaahConfigFile struct {
	Providers map[string]struct {
		Auth   string `yaml:"auth"`
		APIKey string `yaml:"api_key"`
	} `yaml:"providers"`
	MCPServers map[string]struct {
		Command   string   `yaml:"command"`
		Args      []string `yaml:"args"`
		URL       string   `yaml:"url"`
		Transport string   `yaml:"transport"`
	} `yaml:"mcp_servers"`
	Theme string `yaml:"theme"`
}

// YaahConfigPath resolves the yaah config file: $YAAH_HOME/config.yaml when
// set, otherwise ~/.yaah/config.yaml.
func YaahConfigPath() (string, error) {
	if home := os.Getenv("YAAH_HOME"); home != "" {
		return filepath.Join(home, "config.yaml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".yaah", "config.yaml"), nil
}

func loadYaahConfig(path string) (yaahConfigFile, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return yaahConfigFile{}, nil
	}
	if err != nil {
		return yaahConfigFile{}, err
	}
	var cfg yaahConfigFile
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return yaahConfigFile{}, err
	}
	return cfg, nil
}

// LoadMCPServers reads the MCP server entries from a yaah config file.
// A missing file is not an error (returns an empty list).
func LoadMCPServers(path string) ([]MCPServerInfo, error) {
	cfg, err := loadYaahConfig(path)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(cfg.MCPServers))
	for name := range cfg.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]MCPServerInfo, 0, len(names))
	for _, name := range names {
		entry := cfg.MCPServers[name]
		transport := entry.Transport
		if transport == "" {
			switch {
			case entry.Command != "":
				transport = "stdio"
			case entry.URL != "":
				transport = "http"
			}
		}
		out = append(out, MCPServerInfo{
			Name:      name,
			Transport: transport,
			Command:   entry.Command,
			Args:      entry.Args,
			URL:       entry.URL,
		})
	}
	return out, nil
}
