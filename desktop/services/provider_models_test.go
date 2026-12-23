package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/config"
)

// writeProviderModelsConfig writes one config fixture for the model-listing
// tests and returns its path.
func writeProviderModelsConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// TestListProviderModels_OpenAICompatibleDiscovery exercises the live
// /models path end to end through the real OpenAIClient against httptest.
func TestListProviderModels_OpenAICompatibleDiscovery(t *testing.T) {
	var requests atomic.Int32
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %q, want /v1/models", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"gpt-4o-mini"},{"id":"gpt-4o"},{"id":"gpt-4o-mini"}]}`)
	}))
	defer server.Close()

	path := writeProviderModelsConfig(t, `
providers:
  openai:
    base_url: `+server.URL+`/v1
    api_key: ${YAAH_TEST_MODELS_KEY}
`)
	store := &fakeCredentialStore{values: map[string]string{"YAAH_TEST_MODELS_KEY": "vault-secret"}}
	credentials := NewProviderCredentialService(path, store)
	svc := NewProviderModelService(path, credentials.Environment)

	names, err := svc.ListProviderModels(context.Background(), "openai")
	if err != nil {
		t.Fatalf("ListProviderModels: %v", err)
	}
	// Sorted and deduplicated, as the bridge promises.
	if !reflect.DeepEqual(names, []string{"gpt-4o", "gpt-4o-mini"}) {
		t.Fatalf("names = %v, want [gpt-4o gpt-4o-mini]", names)
	}
	if gotAuth != "Bearer vault-secret" {
		t.Fatalf("Authorization = %q, want the vault-resolved key", gotAuth)
	}
	if _, ok := os.LookupEnv("YAAH_TEST_MODELS_KEY"); ok {
		t.Fatal("credential overlay leaked into the process environment")
	}

	// A second call within the TTL is served from the cache: no new request.
	names, err = svc.ListProviderModels(context.Background(), "openai")
	if err != nil {
		t.Fatalf("cached ListProviderModels: %v", err)
	}
	if !reflect.DeepEqual(names, []string{"gpt-4o", "gpt-4o-mini"}) {
		t.Fatalf("cached names = %v", names)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1 (cache should suppress the refetch)", got)
	}
}

// TestListProviderModels_DeclaredModelsSuppressDiscovery pins the curated
// whitelist rule: a declared models: list is returned with no network call,
// even when a lister is installed that would fail the test if invoked.
func TestListProviderModels_DeclaredModelsSuppressDiscovery(t *testing.T) {
	path := writeProviderModelsConfig(t, `
providers:
  curated:
    base_url: http://127.0.0.1:1/v1
    api_key: literal-key
    models:
      - name: declared-b
      - declared-a
      - name: ""
`)
	svc := NewProviderModelService(path, nil)
	svc.listModels = func(context.Context, config.Provider) ([]string, error) {
		t.Error("listModels called for a provider with a declared models: override")
		return nil, errors.New("must not be called")
	}

	names, err := svc.ListProviderModels(context.Background(), "curated")
	if err != nil {
		t.Fatalf("ListProviderModels: %v", err)
	}
	if !reflect.DeepEqual(names, []string{"declared-b", "declared-a"}) {
		t.Fatalf("names = %v, want the declared order with blanks dropped", names)
	}
}

// TestListProviderModels_NoCredentialAndUnknown covers the empty-list cases:
// an absent provider, a blank name, and a configured provider that cannot
// authenticate all return no models and no error, without any network call.
func TestListProviderModels_NoCredentialAndUnknown(t *testing.T) {
	path := writeProviderModelsConfig(t, `
providers:
  keyless-remote:
    base_url: https://api.example.com/v1
    api_key: ${YAAH_TEST_MODELS_UNSET}
  oauth:
    auth: oauth
    base_url: https://api.example.com/v1
`)
	t.Setenv("YAAH_TEST_MODELS_UNSET", "")
	svc := NewProviderModelService(path, nil)
	var calls atomic.Int32
	svc.listModels = func(context.Context, config.Provider) ([]string, error) {
		calls.Add(1)
		return []string{"should-not-appear"}, nil
	}

	for _, name := range []string{"unknown", "", "  ", "keyless-remote", "oauth"} {
		t.Run(fmt.Sprintf("provider_%q", name), func(t *testing.T) {
			names, err := svc.ListProviderModels(context.Background(), name)
			if err != nil {
				t.Fatalf("ListProviderModels(%q): %v", name, err)
			}
			if len(names) != 0 {
				t.Fatalf("ListProviderModels(%q) = %v, want empty", name, names)
			}
			if names == nil {
				t.Fatalf("ListProviderModels(%q) returned nil; the bridge should serialize []", name)
			}
		})
	}
	// None of these may reach the lister: unknown/blank names, an
	// unauthenticated remote provider, and an OAuth entry whose token the
	// desktop does not read.
	if got := calls.Load(); got != 0 {
		t.Fatalf("listModels calls = %d, want 0 for the unauthenticated cases", got)
	}
}

// TestListProviderModels_KeylessLocalEndpoint lists a local provider that
// needs no key, mirroring HasCredential's keyless-endpoint rule.
func TestListProviderModels_KeylessLocalEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"local-model"}]}`)
	}))
	defer server.Close()
	// httptest binds 127.0.0.1, which IsKeylessEndpoint accepts.
	path := writeProviderModelsConfig(t, `
providers:
  local:
    base_url: `+server.URL+`
`)
	svc := NewProviderModelService(path, nil)
	names, err := svc.ListProviderModels(context.Background(), "local")
	if err != nil {
		t.Fatalf("ListProviderModels: %v", err)
	}
	if !reflect.DeepEqual(names, []string{"local-model"}) {
		t.Fatalf("names = %v, want [local-model]", names)
	}
}

// TestListProviderModels_DiscoveryFailureIsNotCached asserts that a failure
// is returned to the caller (which degrades to config-declared models) and
// that the next call retries instead of serving a cached error forever.
func TestListProviderModels_DiscoveryFailureIsNotCached(t *testing.T) {
	path := writeProviderModelsConfig(t, `
providers:
  flaky:
    base_url: https://api.example.com/v1
    api_key: literal-key
`)
	svc := NewProviderModelService(path, nil)
	var calls atomic.Int32
	svc.listModels = func(context.Context, config.Provider) ([]string, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("endpoint unreachable")
		}
		return []string{"recovered-model"}, nil
	}

	if _, err := svc.ListProviderModels(context.Background(), "flaky"); err == nil {
		t.Fatal("first call succeeded, want the discovery error")
	}
	names, err := svc.ListProviderModels(context.Background(), "flaky")
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if !reflect.DeepEqual(names, []string{"recovered-model"}) {
		t.Fatalf("names = %v, want [recovered-model]", names)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("listModels calls = %d, want 2 (failures are not cached)", got)
	}
}

// TestListProviderModels_CacheTTL verifies the TTL boundary with an injected
// clock: inside the TTL the cache answers, past it a fresh fetch runs.
func TestListProviderModels_CacheTTL(t *testing.T) {
	path := writeProviderModelsConfig(t, `
providers:
  p:
    base_url: https://api.example.com/v1
    api_key: literal-key
`)
	svc := NewProviderModelService(path, nil)
	now := time.Now()
	svc.now = func() time.Time { return now }
	var calls atomic.Int32
	svc.listModels = func(context.Context, config.Provider) ([]string, error) {
		calls.Add(1)
		return []string{"model"}, nil
	}

	if _, err := svc.ListProviderModels(context.Background(), "p"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(providerModelsTTL - time.Second)
	if _, err := svc.ListProviderModels(context.Background(), "p"); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("calls inside TTL = %d, want 1", got)
	}
	now = now.Add(2 * time.Second)
	if _, err := svc.ListProviderModels(context.Background(), "p"); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("calls past TTL = %d, want 2", got)
	}
}

// TestListProviderModels_ConcurrentCallersShareOneFetch guards the in-flight
// coalescing: N simultaneous callers for one provider produce one listing.
func TestListProviderModels_ConcurrentCallersShareOneFetch(t *testing.T) {
	path := writeProviderModelsConfig(t, `
providers:
  p:
    base_url: https://api.example.com/v1
    api_key: literal-key
`)
	svc := NewProviderModelService(path, nil)
	var calls atomic.Int32
	release := make(chan struct{})
	svc.listModels = func(context.Context, config.Provider) ([]string, error) {
		calls.Add(1)
		<-release
		return []string{"model"}, nil
	}

	const waiters = 8
	var wg sync.WaitGroup
	errs := make(chan error, waiters)
	for i := 0; i < waiters; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			names, err := svc.ListProviderModels(context.Background(), "p")
			if err != nil {
				errs <- err
				return
			}
			if !reflect.DeepEqual(names, []string{"model"}) {
				errs <- fmt.Errorf("names = %v", names)
			}
		}()
	}
	// Give every waiter a chance to join the in-flight call before it ends.
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("listModels calls = %d, want 1 shared fetch", got)
	}
}

// TestListProviderModels_EnvironmentError surfaces a vault failure as an
// error rather than silently listing against the wrong credential.
func TestListProviderModels_EnvironmentError(t *testing.T) {
	path := writeProviderModelsConfig(t, `
providers:
  p:
    base_url: https://api.example.com/v1
    api_key: ${YAAH_TEST_MODELS_KEY}
`)
	svc := NewProviderModelService(path, func() (map[string]string, error) {
		return nil, errors.New("vault unavailable")
	})
	if _, err := svc.ListProviderModels(context.Background(), "p"); err == nil {
		t.Fatal("ListProviderModels succeeded with an unavailable vault")
	}
}
