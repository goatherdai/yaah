package doctor

import (
	"fmt"
	"sort"
	"strings"

	"github.com/goatherdai/yaah/internal/config"
)

// CheckProvider checks the provider configuration.
func CheckProvider(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Providers", Status: "WARN", Detail: "config not loaded"}
	}
	if len(cfg.Providers) == 0 {
		return Check{Label: "Providers", Status: "FAIL", Detail: "no providers configured — add at least one provider in config.yaml"}
	}

	providerName := cfg.Agent.Default.Provider
	if providerName == "" {
		providerName = resolveProviderName(cfg)
	}

	if _, ok := cfg.Providers[providerName]; !ok {
		return Check{
			Label:  "Default provider",
			Status: "WARN",
			Detail: fmt.Sprintf("no provider key %q found — check default.provider or set a provider prefix on default.model", providerName),
		}
	}

	var issues []string
	for name, p := range cfg.Providers {
		r := config.Resolve(p)
		// OAuth credentials live in the token store (yaah login), not
		// in the config — nothing to resolve here.
		if r.Auth == "oauth" {
			continue
		}
		if p.HasCredential() {
			continue
		}
		// Name the referenced env var when one was: that is the
		// actionable form of the message.
		if strings.HasPrefix(p.APIKey, "${") && strings.HasSuffix(p.APIKey, "}") {
			envVar := p.APIKey[2 : len(p.APIKey)-1]
			issues = append(issues, fmt.Sprintf("%s: env var %s is empty or unset", name, envVar))
			continue
		}
		issues = append(issues, fmt.Sprintf("%s: no api_key resolves and the base URL is not a keyless local endpoint — this provider cannot authenticate", name))
	}

	if len(issues) > 0 {
		return Check{
			Label:  "Provider API keys",
			Status: "WARN",
			Detail: strings.Join(issues, "; "),
		}
	}

	return Check{Label: "Providers", Status: "OK", Detail: fmt.Sprintf("%d configured, default is %q", len(cfg.Providers), providerName)}
}

// CheckModel checks the default model configuration.
func CheckModel(cfg *config.Config, cfgErr error) Check {
	if cfgErr != nil {
		return Check{Label: "Default model", Status: "WARN", Detail: "config not loaded"}
	}
	if cfg.Agent.Default.Model == "" {
		return Check{Label: "Default model", Status: "FAIL", Detail: "default.model is not set"}
	}
	return Check{Label: "Default model", Status: "OK", Detail: cfg.Agent.Default.Model}
}

// resolveProviderName extracts the provider name from the config.
// This is a helper function used by multiple check functions.
func resolveProviderName(cfg *config.Config) string {
	// 1. Explicit default.provider setting
	if cfg.Agent.Default.Provider != "" {
		if _, ok := cfg.Providers[cfg.Agent.Default.Provider]; ok {
			return cfg.Agent.Default.Provider
		}
	}
	// 2. Provider/model prefix in default.model
	if parts := strings.SplitN(cfg.Agent.Default.Model, "/", 2); len(parts) == 2 {
		if _, ok := cfg.Providers[parts[0]]; ok {
			return parts[0]
		}
	}
	// 3. First provider alphabetically
	names := make([]string, 0, len(cfg.Providers))
	for name := range cfg.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) > 0 {
		return names[0]
	}
	return "local"
}
