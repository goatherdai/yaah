package doctor

import (
	"fmt"
	"os"

	"github.com/goatherdai/yaah/internal/config"
)

// CheckConfigFile checks the configuration file existence and validity.
func CheckConfigFile(path string, cfg *config.Config, cfgErr, pathErr error) Check {
	if pathErr != nil {
		return Check{Label: "Config path", Status: "FAIL", Detail: pathErr.Error()}
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return Check{
			Label:  "Config file",
			Detail: fmt.Sprintf("not found at %s — using built-in defaults", path),
			Status: "WARN",
		}
	}
	if cfgErr != nil {
		return Check{Label: "Config file", Status: "FAIL", Detail: cfgErr.Error()}
	}
	detail := fmt.Sprintf("%s (model: %s, %d provider(s))", path, cfg.Agent.Default.Model, len(cfg.Providers))
	return Check{Label: "Config file", Status: "OK", Detail: detail}
}

// CheckOldConfig checks if the config file uses the old format.
func CheckOldConfig(path string) Check {
	if path == "" {
		return Check{Label: "Config format", Status: "OK", Detail: "no config file"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Check{Label: "Config format", Status: "WARN", Detail: fmt.Sprintf("cannot read: %v", err)}
	}
	if config.HasOldConfig(data) {
		return Check{
			Label:  "Config format",
			Status: "WARN",
			Detail: "old-style config detected — rename 'default:' to 'agents: default:' and 'agent:' to 'agents:'",
		}
	}
	return Check{Label: "Config format", Status: "OK", Detail: "agents.* format"}
}
