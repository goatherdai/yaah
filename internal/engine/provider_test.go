package engine

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/providers"
)

// TestResolveCompact_UsesConfiguredModel pins yaah-v378.4: the resolved
// compaction provider carries the configured model, and an unset value falls
// back to the main model (nil provider) — the resolution the warning exists
// to make visible.
func TestResolveCompact_UsesConfiguredModel(t *testing.T) {
	cfg := &config.Config{
		Providers: map[string]config.Provider{
			"p": {
				API:     "anthropic",
				BaseURL: "https://example.invalid",
				APIKey:  "k",
			},
		},
	}
	cfg.Agent.Default.Provider = "p"
	cfg.Agent.Default.Model = "main-model"
	cfg.Agent.Default.CompactionModel = "compact-model"

	prov, model := ResolveCompact(cfg)
	if prov == nil {
		t.Fatal("expected a resolved compaction provider")
	}
	if model != "compact-model" {
		t.Errorf("model = %q, want compact-model", model)
	}
}

// TestResolveCompact_PrefixedModelStripsProvider: "p/compact-model" must
// resolve to provider p and model compact-model.
func TestResolveCompact_PrefixedModelStripsProvider(t *testing.T) {
	cfg := &config.Config{
		Providers: map[string]config.Provider{
			"p": {API: "anthropic", BaseURL: "https://example.invalid", APIKey: "k"},
		},
	}
	cfg.Agent.Default.Provider = "p"
	cfg.Agent.Default.Model = "main-model"
	cfg.Agent.Default.CompactionModel = "p/compact-model"

	prov, model := ResolveCompact(cfg)
	if prov == nil || model != "compact-model" {
		t.Fatalf("resolveCompact = (%v, %q), want (provider, compact-model)", prov != nil, model)
	}
}

// TestResolveCompact_UnsetFallsBackToMain: unset means the main provider and
// model (nil, ""), with the warning explaining the consequence.
func TestResolveCompact_UnsetFallsBackToMain(t *testing.T) {
	cfg := &config.Config{Providers: map[string]config.Provider{}}
	cfg.Agent.Default.Model = "main-model"

	prov, model := ResolveCompact(cfg)
	if prov != nil || model != "" {
		t.Fatalf("resolveCompact = (%v, %q), want (nil, \"\")", prov != nil, model)
	}
}

// TestResolveCompact_WarnsWhenEqualToMain pins the degenerate-config warning
// (yaah-1181): a compaction_model identical to the main model still resolves,
// but the startup log must flag it — the 2026-10-26 incident (yaah-v378) ran
// summaries on the main model silently.
func TestResolveCompact_WarnsWhenEqualToMain(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	cfg := &config.Config{
		Providers: map[string]config.Provider{
			"p": {API: "anthropic", BaseURL: "https://example.invalid", APIKey: "k"},
		},
	}
	cfg.Agent.Default.Provider = "p"
	cfg.Agent.Default.Model = "main-model"
	cfg.Agent.Default.CompactionModel = "main-model"

	prov, model := ResolveCompact(cfg)
	if prov == nil || model != "main-model" {
		t.Fatalf("resolveCompact = (%v, %q), want the configured pair", prov != nil, model)
	}
	if !strings.Contains(buf.String(), "compaction_model equals the main model") {
		t.Errorf("degenerate-config warning not logged, log = %q", buf.String())
	}
}

// TestIsCopilotEndpoint pins the host matching: a lookalike host must not
// claim Copilot's cache_control opt-in by substring (review 616).
func TestIsCopilotEndpoint(t *testing.T) {
	cases := []struct {
		name string
		r    config.Provider
		want bool
	}{
		{name: "api name", r: config.Provider{API: "copilot", BaseURL: "https://example.com"}, want: true},
		{name: "host exact", r: config.Provider{BaseURL: "https://githubcopilot.com"}, want: true},
		{name: "host subdomain", r: config.Provider{BaseURL: "https://api.githubcopilot.com"}, want: true},
		{name: "host case-insensitive", r: config.Provider{BaseURL: "https://API.GITHUBCOPILOT.COM"}, want: true},
		{name: "lookalike host prefix", r: config.Provider{BaseURL: "https://api-githubcopilot.com.attacker.example"}, want: false},
		{name: "lookalike host suffix", r: config.Provider{BaseURL: "https://githubcopilot.com.evil.example"}, want: false},
		{name: "substring in path", r: config.Provider{BaseURL: "https://evil.example/githubcopilot.com"}, want: false},
		{name: "substring in userinfo", r: config.Provider{BaseURL: "https://githubcopilot.com@evil.example/"}, want: false},
		{name: "unrelated", r: config.Provider{BaseURL: "https://api.z.ai"}, want: false},
	}
	for _, tc := range cases {
		if got := isCopilotEndpoint(tc.r); got != tc.want {
			t.Errorf("isCopilotEndpoint(%q) = %v, want %v", tc.r.BaseURL, got, tc.want)
		}
	}
}

// TestCacheControlOptedIn pins the opt-in gate behind the prompt_caching
// warning (review 616, audit P7f): the gate is a default-deny capability
// interface, so a provider that does not implement it — the stubs above all —
// is NOT opted in and the warning fires, instead of a caching-enabled config
// silently caching nothing on a provider that never sends cache_control.
func TestCacheControlOptedIn(t *testing.T) {
	if cacheControlOptedIn(&providers.NoProviderStub{}) {
		t.Error("the unusable-provider stub must report not opted in")
	}
	if cacheControlOptedIn(&providers.OAuthErrorStub{}) {
		t.Error("the OAuth stub must report not opted in")
	}
	if cacheControlOptedIn(&providers.OpenAIClient{}) {
		t.Error("OpenAI client without opt-in must not send cache_control")
	}
	if !cacheControlOptedIn(&providers.OpenAIClient{CacheControlOptIn: true}) {
		t.Error("OpenAI client with opt-in must send cache_control")
	}
	if !cacheControlOptedIn(&providers.AnthropicClient{}) {
		t.Error("the Messages API client honours cache_control by construction, so it is opted in")
	}
	// The OTel wrapper is what a traced session holds, so it has to forward
	// the inner provider's answer in both directions — a forwarding bug here
	// would flip the prompt_caching warning on or off for every traced run.
	// The negative case needs a real streaming provider that simply lacks the
	// opt-in: the Send-only stubs cannot be wrapped at all, so they would not
	// exercise the forwarding path.
	if !cacheControlOptedIn(&observability.InstrumentedProvider{Inner: &providers.OpenAIClient{CacheControlOptIn: true}}) {
		t.Error("the OTel wrapper must forward an inner opt-in")
	}
	if cacheControlOptedIn(&observability.InstrumentedProvider{Inner: &providers.OpenAIClient{}}) {
		t.Error("the OTel wrapper must not invent an opt-in the inner provider does not have")
	}
}

// TestResolveProviderAndName_UnusableConfiguredProviderFailsClearly pins the
// no-silent-fallback rule: when the configured provider is unusable, resolution
// must NOT route the session to a different entry (which would serve the
// configured model on an endpoint that does not host it, or an embeddings-only
// daemon that rejects the chat request with a misleading error). It returns the
// NoProviderStub and names the entry the user has to fix.
func TestResolveProviderAndName_UnusableConfiguredProviderFailsClearly(t *testing.T) {
	cfg := &config.Config{
		Providers: map[string]config.Provider{
			// Remote base URL with an unsubstituted ${VAR}: no credential, so
			// the entry cannot authenticate.
			"broken": {API: "openai", BaseURL: "https://broken.example.invalid", APIKey: "${YAAH_TEST_UNSET_KEY}"},
			"zeta":   {API: "openai", BaseURL: "https://zeta.example.invalid", APIKey: "real-key"},
		},
	}
	cfg.Agent.Default.Provider = "broken"

	prov, name := ResolveProviderAndName(cfg)
	stub, ok := prov.(*providers.NoProviderStub)
	if !ok {
		t.Fatalf("provider = %T, want the NoProviderStub — an unusable configured provider must not silently fall back to another entry", prov)
	}
	if stub.Provider != "broken" {
		t.Errorf("stub.Provider = %q, want %q", stub.Provider, "broken")
	}
	if name != "broken" {
		t.Errorf("name = %q, want %q — the label names the entry that has to be fixed", name, "broken")
	}
}

// TestResolveProviderAndName_ConfiguredProviderKeepsItsName: no fallback means
// the configured provider is both the instance and the label.
func TestResolveProviderAndName_ConfiguredProviderKeepsItsName(t *testing.T) {
	cfg := &config.Config{
		Providers: map[string]config.Provider{
			"alpha": {API: "openai", BaseURL: "https://alpha.example.invalid", APIKey: "real-key"},
			"zeta":  {API: "anthropic", BaseURL: "https://zeta.example.invalid", APIKey: "real-key"},
		},
	}
	cfg.Agent.Default.Provider = "zeta"

	prov, name := ResolveProviderAndName(cfg)
	if _, stub := prov.(*providers.NoProviderStub); stub {
		t.Fatal("the configured provider is usable; the stub must not be returned")
	}
	if name != "zeta" {
		t.Errorf("name = %q, want zeta", name)
	}
}

// TestResolveProviderAndName_NoUsableProviderNamesTheConfiguredOne: nothing
// served the request, so the label stays the entry the user has to fix.
func TestResolveProviderAndName_NoUsableProviderNamesTheConfiguredOne(t *testing.T) {
	cfg := &config.Config{
		Providers: map[string]config.Provider{
			"broken": {API: "openai", BaseURL: "https://broken.example.invalid", APIKey: ""},
		},
	}
	cfg.Agent.Default.Provider = "broken"

	prov, name := ResolveProviderAndName(cfg)
	if _, stub := prov.(*providers.NoProviderStub); !stub {
		t.Fatalf("provider = %T, want the NoProviderStub", prov)
	}
	if name != "broken" {
		t.Errorf("name = %q, want broken — the stub names the entry that has to be fixed", name)
	}
}
