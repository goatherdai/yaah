// Package engine holds the provider and model resolution the composition
// root shares with the rest of the harness: which provider a config
// selects, how a persona routes, and which clients the config's provider
// entries build; plus the session's pending-event buffer (EventBuffer). It
// targets the engine layer of the dependency matrix —
// stdlib plus internal/* only, never cmd/yaah — a row the parity matrix
// does not hold yet.
package engine

import (
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/providers"
)

// ResolveMCPApproval returns the effective approval policy for
// MCP-served tools: config file → "ask" default. Remote tools cannot
// classify their own danger, so the default gates them behind user
// approval (review finding S3).
func ResolveMCPApproval(cfg *config.Config) string {
	switch cfg.Agent.Default.MCPApproval {
	case "allow", "ask", "deny":
		return cfg.Agent.Default.MCPApproval
	default:
		return "ask"
	}
}

// ResolveReadOnlyMode returns the session mode axis's default: whether
// new sessions may mutate the workspace. Config-driven
// (agents.default.mode); empty and unknown values mean full — a session
// must never lose the ability to write because of a typo'd config key
// (validation catches typos, this is the last line of defense).
func ResolveReadOnlyMode(cfg *config.Config) bool {
	return cfg.Agent.Default.Mode == "read-only"
}

// PersonaRoute is the routing a persona session runs (parity W1,
// yaah-21uk.15): the persona file's provider/model keys when set, the
// config default otherwise. Provider is nil when the caller should keep
// the provider instance it already holds (no persona routing, or the
// declared provider was unusable — warned).
type PersonaRoute struct {
	Provider     agent.Provider
	ProviderName string
	ModelName    string
}

// PersonaRouteFor resolves the routing for the given persona against cfg.
// A model routing without an explicit provider may still carry the
// "provider/model" wire form; a prefix naming a configured provider
// splits off and selects that provider.
func PersonaRouteFor(cfg *config.Config, persona subagent.Persona) PersonaRoute {
	providerName := ResolveProviderName(cfg)
	modelName := ResolveModel(cfg)
	var provider agent.Provider

	if persona.Provider != "" {
		if p, ok := cfg.Providers[persona.Provider]; ok {
			if prov, usable := MakeProvider(persona.Provider, p); usable {
				provider = prov
				providerName = persona.Provider
			} else {
				slog.Warn("persona routing: provider not usable (missing key?); falling back to the config default",
					"role", persona.Name, "provider", persona.Provider)
			}
		} else {
			slog.Warn("persona routing: unknown provider; falling back to the config default",
				"role", persona.Name, "provider", persona.Provider)
		}
	}
	if persona.Model != "" {
		model := persona.Model
		if persona.Provider == "" {
			// "provider/model" without an explicit provider: split the
			// prefix when it names a configured provider (the same
			// convention agents.default.model uses). An unusable prefix —
			// configured but missing a key/URL — falls back to the config
			// default provider and keeps only the model part; naming the
			// prefix as the session's provider while running the default
			// one's client would send the model to the wrong endpoint.
			if parts := strings.SplitN(model, "/", 2); len(parts) == 2 {
				if p, ok := cfg.Providers[parts[0]]; ok {
					if prov, usable := MakeProvider(parts[0], p); usable {
						provider = prov
						providerName = parts[0]
					} else {
						slog.Warn("persona routing: model's provider prefix names an unusable provider; falling back to the config default",
							"role", persona.Name, "provider", parts[0])
					}
					model = parts[1]
				}
			}
		}
		modelName = model
	}
	return PersonaRoute{Provider: provider, ProviderName: providerName, ModelName: modelName}
}

// ResolveProviderName extracts the provider name from the config.
func ResolveProviderName(cfg *config.Config) string {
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

// ResolveModel extracts the model name part after the provider prefix.
// "openai/gpt-4o-mini" → "gpt-4o-mini", "gpt-4o-mini" → "gpt-4o-mini".
// When the prefix before "/" is not a known provider, the full model name
// is kept (e.g. "prism-ml/Bonsai-27B-gguf:Q1_0" stays intact).
func ResolveModel(cfg *config.Config) string {
	parts := strings.SplitN(cfg.Agent.Default.Model, "/", 2)
	if len(parts) == 2 {
		if _, ok := cfg.Providers[parts[0]]; ok {
			return parts[1]
		}
	}
	return cfg.Agent.Default.Model
}

// MakeProvider returns a provider for the given config entry if it's usable
// (has a real API key, an OAuth token, or a local base URL). Returns nil, false otherwise.
func MakeProvider(name string, p config.Provider) (agent.Provider, bool) {
	r := config.Resolve(p)

	// OAuth-authenticated providers load their token from disk.
	if r.Auth == "oauth" {
		return makeOAuthProvider(name, r)
	}

	// A provider that cannot authenticate is rejected here, not at first
	// request: an empty or unresolved api_key against a remote base URL
	// fails 401 no matter how often it is replayed, and dispatching on it
	// only burns wall clock. Local inference endpoints (Ollama and friends)
	// authenticate nothing and stay usable with an empty key.
	if !p.HasCredential() {
		return nil, false
	}
	switch r.API {
	case "anthropic":
		return newAnthropicProvider(r, r.APIKey), true
	default:
		return newOpenAICompatProvider(r, r.APIKey), true
	}
}

// newAnthropicProvider builds the native (or Anthropic-compatible) Messages API
// client from a resolved provider config.
func newAnthropicProvider(r config.Provider, apiKey string) *providers.AnthropicClient {
	client := providers.NewAnthropicClient(r.BaseURL, apiKey, r.TimeoutSeconds)
	client.DefaultMaxTokens = r.MaxTokens
	client.MaxInflight = r.MaxInflight
	client.ReasoningReplay = r.ReasoningReplay
	return client
}

// newOpenAICompatProvider builds an OpenAI-compatible client from a resolved
// provider config and is the ONE place that applies provider policy, so the
// api_key and OAuth paths cannot drift apart. Copilot is derived here exactly
// once: it drives both the system-message merge (CopilotMode) and the implicit
// cache_control opt-in below.
func newOpenAICompatProvider(r config.Provider, apiKey string) *providers.OpenAIClient {
	client := providers.NewOpenAIClient(r.BaseURL, apiKey, r.TimeoutSeconds)
	client.ExtraHeaders = r.Headers
	client.DefaultMaxTokens = r.MaxTokens
	client.MaxInflight = r.MaxInflight
	client.CopilotMode = isCopilotEndpoint(r)
	// Copilot is the one OpenAI-compatible endpoint already accepting
	// cache_control breakpoints in practice, so it keeps emitting them;
	// every other OpenAI-shaped provider must opt in explicitly.
	client.CacheControlOptIn = r.SupportsCacheControl || client.CopilotMode
	applyThinkingOverrides(client, r)
	return client
}

// isCopilotEndpoint reports whether the provider talks to GitHub Copilot. The
// API name is authoritative, but Copilot is also configured with a plain
// api_key + base_url by hand, so the host is checked too — missing it would
// silently disable both the system-message merge and the cache_control opt-in.
// The host is parsed and compared on dot boundaries: a substring match would
// also fire for a lookalike like api-githubcopilot.com.attacker.example and
// hand an arbitrary endpoint Copilot's cache_control opt-in.
func isCopilotEndpoint(r config.Provider) bool {
	if r.API == "copilot" {
		return true
	}
	u, err := url.Parse(r.BaseURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "githubcopilot.com" || strings.HasSuffix(host, ".githubcopilot.com")
}

// cacheControlOptedIn reports whether the provider sends cache_control: only
// providers that opted in (supports_cache_control, or Copilot which sets it)
// do; the loop's prompt_caching breakpoints reach the wire only then. The
// capability interface is default-deny — a provider that does not implement
// it (a stub, a client that never learned the field) is NOT opted in, so the
// warning fires instead of the setting silently caching nothing.
func cacheControlOptedIn(prov agent.Provider) bool {
	cc, ok := prov.(agent.CacheControlProvider)
	if !ok {
		return false
	}
	return cc.SupportsCacheControl()
}

// WarnPromptCachingNotOptedIn emits a one-time warning when prompt_caching is
// enabled but the resolved provider has not opted in: the setting then caches
// nothing, and without the warning a caching-enabled config silently sends
// plain messages with no trace of why.
func WarnPromptCachingNotOptedIn(cfg *config.Config, name string, prov agent.Provider) {
	if cfg.Agent.Default.PromptCaching && !cacheControlOptedIn(prov) {
		slog.Warn("prompt_caching is enabled but this provider has not opted in to cache_control; prompt caching is not sent",
			"provider", name)
	}
}

// makeOAuthProvider creates a provider using a stored OAuth token.
// The token is used as a bearer key. If no token is stored, it returns
// a stub that tells the user to run 'yaah login'.
func makeOAuthProvider(name string, r config.Provider) (agent.Provider, bool) {
	token, err := OAuthTokenStore().Load(name)
	if err != nil {
		return &providers.OAuthErrorStub{Provider: name, Err: err}, true
	}
	if token == nil {
		return &providers.OAuthErrorStub{Provider: name}, true
	}

	switch r.API {
	case "anthropic":
		return newAnthropicProvider(r, token.AccessToken), true
	default:
		return newOpenAICompatProvider(r, token.AccessToken), true
	}
}

// applyThinkingOverrides sets per-model thinking overrides from config on an OpenAIClient.
func applyThinkingOverrides(client *providers.OpenAIClient, r config.Provider) {
	overrides := make(map[string]*bool, len(r.Models))
	for _, m := range r.Models {
		if m.Thinking != nil {
			overrides[m.Name] = m.Thinking
		}
	}
	if len(overrides) > 0 {
		client.ThinkingOverrides = overrides
	}
}

// OAuthTokenStore builds the token store rooted at the yaah config
// directory. internal/engine owns the path resolution (via config.HomeDir())
// so the providers package never imports config (finding C4).
func OAuthTokenStore() providers.OAuthTokenStore {
	return providers.OAuthTokenStore{Dir: config.HomeDir()}
}

// ResolveCompact returns the provider and model to use for context compaction.
// Uses the configured compaction_model (no tools, fast summarization) when
// set, otherwise falls back to the main provider and model — with a warning,
// because the main model is slower and worse at summarizing, and a silent
// fallback looks like compaction working while it degrades.
func ResolveCompact(cfg *config.Config) (agent.Provider, string) {
	name := cfg.Agent.Default.CompactionModel
	if name == "" {
		slog.Warn("compaction: no compaction_model configured; context compaction will run on the main model")
		return nil, ""
	}

	compactProviderName, compactModel := "", ""
	if parts := strings.SplitN(name, "/", 2); len(parts) == 2 {
		if _, ok := cfg.Providers[parts[0]]; ok {
			compactProviderName = parts[0]
			compactModel = parts[1]
		} else {
			compactModel = name
			compactProviderName = ResolveProviderName(cfg)
		}
	} else {
		compactModel = name
		compactProviderName = ResolveProviderName(cfg)
	}
	if compactProviderName != "" {
		if p, ok := cfg.Providers[compactProviderName]; ok {
			if prov, ok2 := MakeProvider(compactProviderName, p); ok2 {
				// Compare the resolved pair: the configured main model may
				// carry a "provider/" prefix while compactModel is already
				// stripped.
				mainProvider := ResolveProviderName(cfg)
				if compactModel == ResolveModel(cfg) && compactProviderName == mainProvider {
					slog.Warn("compaction: compaction_model equals the main model; "+
						"set a cheaper compaction_model for faster, more reliable summarization",
						"model", compactModel)
				}
				return prov, compactModel
			}
		}
	}
	slog.Warn("compaction: compaction_model could not be resolved to a usable provider; "+
		"context compaction will run on the main model",
		"compaction_model", name)
	return nil, ""
}

// ResolveFallback returns the provider and model to use when the primary
// provider fails with auth, billing, or rate-limit errors.
// Returns nil if no fallback is configured.
func ResolveFallback(cfg *config.Config) (agent.Provider, string, string) {
	if cfg.Agent.Fallback.Provider == "" {
		return nil, "", ""
	}
	if p, ok := cfg.Providers[cfg.Agent.Fallback.Provider]; ok {
		if prov, ok2 := MakeProvider(cfg.Agent.Fallback.Provider, p); ok2 {
			return prov, cfg.Agent.Fallback.Model, cfg.Agent.Fallback.Provider
		}
	}
	return nil, "", ""
}

// ResolveSubAgent returns the provider and model to use for sub-agents
// spawned via the task tool. When unconfigured, returns nil — sub-agents
// fall back to the loop's provider and model (inherited from the planner).
//
// Use agent.subagent.provider and agent.subagent.model to select a
// different provider or model for sub-agents.
func ResolveSubAgent(cfg *config.Config) (agent.Provider, string) {
	sc := cfg.Agent.SubAgent
	if sc.Provider == "" && sc.Model == "" {
		return nil, ""
	}

	providerName := sc.Provider
	if providerName == "" {
		providerName = ResolveProviderName(cfg)
	}

	model := sc.Model
	if model == "" {
		model = ResolveModel(cfg)
	}

	if p, ok := cfg.Providers[providerName]; ok {
		if prov, ok2 := MakeProvider(providerName, p); ok2 {
			return prov, model
		}
		// Loud, not silent: without this line a configured sub-agent
		// provider with an unresolved credential quietly degrades every
		// dispatch onto the planner's provider, and the mismatch only
		// surfaces as per-dispatch 401s or surprise model routing.
		slog.Warn("sub-agent provider has no usable credential; sub-agents will inherit the planner provider",
			"provider", providerName)
	} else {
		slog.Warn("sub-agent provider is not configured; sub-agents will inherit the planner provider",
			"provider", providerName)
	}
	return nil, ""
}

// ResolveProviderByName looks up a provider by name from the config map.
// Returns nil if the name is not found or the provider has no valid key/URL.
// The caller falls through to the next step in the resolution chain.
func ResolveProviderByName(pmap map[string]config.Provider, name string) agent.Provider {
	if p, ok := pmap[name]; ok {
		if prov, ok2 := MakeProvider(name, p); ok2 {
			return prov
		}
	}
	return nil
}

// ResolveProviderAndName resolves the provider the session will run on and
// returns the name it resolved to in lockstep with the instance (yaah-1614):
// the instance and its name come from one decision, so error envelopes label
// the endpoint that actually served (or would have served) the request.
//
// When the configured provider is usable it wins, exactly as configured. When
// it is not — missing or unresolved credential — resolution does NOT silently
// fall back to another entry. A fallback would send the configured model to an
// endpoint that does not host it, or, worse, an embeddings-only local daemon
// (the memory embedder's keyless endpoint) that answers the chat request with
// a misleading "exceeds context size (2048)" 400. Instead the session fails
// clearly, naming the entry the user must fix; the explicit agents.fallback
// config remains the sanctioned runtime-fallback path.
func ResolveProviderAndName(cfg *config.Config) (agent.Provider, string) {
	configured := ResolveProviderName(cfg)
	if p, ok := cfg.Providers[configured]; ok {
		if prov, usable := MakeProvider(configured, p); usable {
			WarnPromptCachingNotOptedIn(cfg, configured, prov)
			return prov, configured
		}
	}

	slog.Warn("configured provider is not usable; the session will fail clearly until it is fixed",
		"configured", configured,
		"hint", "set the provider's API key (the env var its config references) or fix ~/.yaah/config.yaml")
	return &providers.NoProviderStub{Provider: configured}, configured
}

// MakeModelLister adapts MakeProvider to the providers.ModelLister
// capability for FetchAllModelInfo. Returns nil, false when the provider is
// unavailable or doesn't support model listing.
func MakeModelLister(name string, p config.Provider) (providers.ModelLister, bool) {
	prov, ok := MakeProvider(name, p)
	if !ok {
		return nil, false
	}
	ml, ok := prov.(providers.ModelLister)
	if !ok {
		return nil, false
	}
	return ml, true
}

// BuildStuckChildTimeouts converts per-role StuckChildTimeout seconds from
// config into a map of role name → time.Duration for the Loop.
func BuildStuckChildTimeouts(cfg config.SubAgentConfig) map[string]time.Duration {
	if len(cfg.Roles) == 0 {
		return nil
	}
	m := make(map[string]time.Duration, len(cfg.Roles))
	for name, rc := range cfg.Roles {
		if rc.StuckChildTimeout > 0 {
			m[name] = time.Duration(rc.StuckChildTimeout) * time.Second
		}
	}
	if len(m) == 0 {
		return nil
	}
	return m
}
