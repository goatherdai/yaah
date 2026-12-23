package services

// provider_models.go backs DesktopBridge.ListProviderModels: the model names
// the Settings dialog offers for one provider. The engine discovers models
// live from each provider's /models endpoint when config declares no models:
// override, so a config-only option list is usually empty. This mirrors the
// engine's own rule (internal/providers/models.go FetchAllModelInfo): a
// declared models: list is a curated whitelist that suppresses discovery and
// is returned with no network call; otherwise the provider's client lists its
// models under a bounded timeout.

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/providers"
)

const (
	// ProviderModelsCallTimeout bounds one bridge call end to end, including
	// any wait on a discovery another caller started. It sits just above the
	// per-fetch budget so a waiter cannot outlive the fetch it joined.
	ProviderModelsCallTimeout = 15 * time.Second

	// providerModelsTimeout bounds one live /models listing. Discovery is a
	// convenience for a select's options, never a dialog blocker.
	providerModelsTimeout = 10 * time.Second
	// providerModelsTTL is how long a successful listing is reused. Failures
	// are never cached, so fixing a credential or endpoint takes effect on
	// the next call instead of after a cooldown.
	providerModelsTTL = 5 * time.Minute
)

// modelLister is the narrow capability both provider clients satisfy.
type modelLister interface {
	ListModels(ctx context.Context) ([]string, error)
}

// providerModelCache is one successful listing plus when it was fetched.
type providerModelCache struct {
	names []string
	at    time.Time
}

// ProviderModelService resolves model names for the Settings dialog's model
// selects. It belongs to the bridge (one instance per app), not to package
// state; the cache lives on the service and is guarded for concurrent
// renderer calls.
type ProviderModelService struct {
	configPath string
	// environment supplies the vault values a sidecar would receive; nil
	// means the process environment alone.
	environment func() (map[string]string, error)
	// listModels lists a resolved provider entry; tests substitute it to
	// assert discovery is skipped or to avoid the network.
	listModels func(ctx context.Context, p config.Provider) ([]string, error)
	now        func() time.Time
	ttl        time.Duration

	mu    sync.Mutex
	cache map[string]providerModelCache
	// inflight coalesces concurrent callers for the same provider so a
	// dialog reopening mid-fetch does not fire a second network round.
	inflight map[string]*providerModelCall
	// envMu serializes the brief process-environment overlay that
	// config.Resolve needs, so two discoveries cannot interleave it.
	envMu sync.Mutex
}

// providerModelCall is one in-flight discovery shared by its waiters.
type providerModelCall struct {
	done  chan struct{}
	names []string
	err   error
}

// savedEnvValue is one process-environment value the credential overlay
// replaced, so resolveProvider can restore it afterwards.
type savedEnvValue struct {
	value string
	set   bool
}

// NewProviderModelService creates the service for the yaah config at
// configPath (empty resolves through YaahConfigPath, like the config editor).
func NewProviderModelService(configPath string, environment func() (map[string]string, error)) *ProviderModelService {
	return &ProviderModelService{
		configPath:  configPath,
		environment: environment,
		listModels:  listProviderModels,
		now:         time.Now,
		ttl:         providerModelsTTL,
		cache:       make(map[string]providerModelCache),
		inflight:    make(map[string]*providerModelCall),
	}
}

// ListProviderModels returns the model names for provider. An unknown or
// blank provider, and a provider that cannot authenticate, yield an empty
// list and no error: the select simply has no discovered options. A declared
// models: override is returned as-is (no network call). Discovery failures
// are returned as errors; the caller degrades to the config-declared models.
func (s *ProviderModelService) ListProviderModels(ctx context.Context, provider string) ([]string, error) {
	name := strings.TrimSpace(provider)
	if name == "" {
		return []string{}, nil
	}

	s.mu.Lock()
	if entry, ok := s.cache[name]; ok && s.now().Sub(entry.at) < s.ttl {
		s.mu.Unlock()
		return copyModelNames(entry.names), nil
	}
	if call, ok := s.inflight[name]; ok {
		s.mu.Unlock()
		select {
		case <-call.done:
			return copyModelNames(call.names), call.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &providerModelCall{done: make(chan struct{})}
	s.inflight[name] = call
	s.mu.Unlock()

	names, err := s.fetch(ctx, name)

	s.mu.Lock()
	delete(s.inflight, name)
	call.names, call.err = names, err
	if err == nil {
		s.cache[name] = providerModelCache{names: copyModelNames(names), at: s.now()}
	}
	close(call.done)
	s.mu.Unlock()
	return copyModelNames(names), err
}

// fetch resolves one provider name to its model names, uncached.
func (s *ProviderModelService) fetch(ctx context.Context, name string) ([]string, error) {
	path, err := configEditorPath(s.configPath)
	if err != nil {
		return nil, err
	}
	data, _, err := readConfigEditorBytes(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	cfg, err := config.LoadFromBytes(data)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	p, ok := cfg.Providers[name]
	if !ok {
		return []string{}, nil
	}
	// A declared models: list is the engine's curated whitelist: it
	// suppresses live discovery, so mirror that and never touch the network.
	if len(p.Models) > 0 {
		names := make([]string, 0, len(p.Models))
		for _, m := range p.Models {
			if m.Name != "" {
				names = append(names, m.Name)
			}
		}
		return names, nil
	}
	r, usable, err := s.resolveProvider(p)
	if err != nil {
		return nil, err
	}
	if !usable {
		return []string{}, nil
	}
	fetchCtx, cancel := context.WithTimeout(ctx, providerModelsTimeout)
	defer cancel()
	names, err := s.listModels(fetchCtx, r)
	if err != nil {
		return nil, fmt.Errorf("list models for provider %q: %w", name, err)
	}
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, model := range names {
		model = strings.TrimSpace(model)
		if model == "" || seen[model] {
			continue
		}
		seen[model] = true
		out = append(out, model)
	}
	sort.Strings(out)
	return out, nil
}

// resolveProvider substitutes ${VAR} references the way a sidecar sees them:
// the process environment overlaid with the vault values. config.Resolve and
// HasCredential read os.Getenv, so the overlay is applied for exactly that
// pure computation and restored before any network call; envMu keeps two
// discoveries from interleaving it. The boolean reports whether the provider
// can authenticate at all — OAuth entries are excluded because their token
// lives in the engine's token store, which the desktop does not read here.
func (s *ProviderModelService) resolveProvider(p config.Provider) (config.Provider, bool, error) {
	overrides := map[string]string{}
	if s.environment != nil {
		var err error
		overrides, err = s.environment()
		if err != nil {
			return config.Provider{}, false, fmt.Errorf("resolve provider credentials: %w", err)
		}
	}
	s.envMu.Lock()
	saved := make(map[string]savedEnvValue, len(overrides))
	for name, value := range overrides {
		previous, set := os.LookupEnv(name)
		saved[name] = savedEnvValue{value: previous, set: set}
		if err := os.Setenv(name, value); err != nil {
			s.restoreEnvironment(saved)
			s.envMu.Unlock()
			return config.Provider{}, false, fmt.Errorf("apply credential environment: %w", err)
		}
	}
	resolved := config.Resolve(p)
	usable := resolved.Auth != "oauth" && p.HasCredential()
	s.restoreEnvironment(saved)
	s.envMu.Unlock()
	return resolved, usable, nil
}

// restoreEnvironment undoes the credential overlay. Callers hold envMu.
func (s *ProviderModelService) restoreEnvironment(saved map[string]savedEnvValue) {
	for name, previous := range saved {
		if previous.set {
			_ = os.Setenv(name, previous.value)
		} else {
			_ = os.Unsetenv(name)
		}
	}
}

// copyModelNames returns a non-nil copy so the bridge always serializes an
// empty result as [] rather than null.
func copyModelNames(names []string) []string {
	out := make([]string, len(names))
	copy(out, names)
	return out
}

// listProviderModels constructs the client for the resolved entry the way
// cmd/yaah's makeProvider does ("anthropic" gets the native client, every
// other API the OpenAI-compatible one) and lists its models.
func listProviderModels(ctx context.Context, p config.Provider) ([]string, error) {
	var lister modelLister
	if p.API == "anthropic" {
		lister = providers.NewAnthropicClient(p.BaseURL, p.APIKey, p.TimeoutSeconds)
	} else {
		lister = providers.NewOpenAIClient(p.BaseURL, p.APIKey, p.TimeoutSeconds)
	}
	return lister.ListModels(ctx)
}
