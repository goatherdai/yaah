package services

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

type fakeCredentialStore struct {
	values map[string]string
	err    error
}

func (f *fakeCredentialStore) Get(account string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	value, ok := f.values[account]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return value, nil
}

func (f *fakeCredentialStore) Set(account, secret string) error {
	if f.err != nil {
		return f.err
	}
	if f.values == nil {
		f.values = make(map[string]string)
	}
	f.values[account] = secret
	return nil
}

func (f *fakeCredentialStore) Delete(account string) error {
	if f.err != nil {
		return f.err
	}
	if _, ok := f.values[account]; !ok {
		return keyring.ErrNotFound
	}
	delete(f.values, account)
	return nil
}

func writeProviderConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := `
providers:
  inherited:
    api_key: ${INHERITED_API_KEY}
  stored:
    api_key: ${STORED_API_KEY}
  shared:
    api_key: ${STORED_API_KEY}
  missing:
    api_key: ${MISSING_API_KEY}
  literal:
    api_key: literal-secret
  oauth:
    auth: oauth
    api_key: ignored
  empty: {}
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProviderCredentialsListIsSecretFree(t *testing.T) {
	t.Setenv("INHERITED_API_KEY", "inherited-secret")
	store := &fakeCredentialStore{values: map[string]string{"STORED_API_KEY": "vault-secret"}}
	svc := NewProviderCredentialService(writeProviderConfig(t), store)

	infos, err := svc.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	got := make(map[string]ProviderCredentialInfo, len(infos))
	for _, info := range infos {
		got[info.Name] = info
	}
	want := map[string]ProviderCredentialInfo{
		"empty":     {Name: "empty", Source: "missing"},
		"inherited": {Name: "inherited", EnvironmentVariable: "INHERITED_API_KEY", Source: "environment", Configured: true, Editable: true},
		"literal":   {Name: "literal", Source: "config", Configured: true},
		"missing":   {Name: "missing", EnvironmentVariable: "MISSING_API_KEY", Source: "missing", Editable: true},
		"oauth":     {Name: "oauth", Source: "oauth"},
		"shared":    {Name: "shared", EnvironmentVariable: "STORED_API_KEY", Source: "keyring", Configured: true, Editable: true},
		"stored":    {Name: "stored", EnvironmentVariable: "STORED_API_KEY", Source: "keyring", Configured: true, Editable: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List = %#v, want %#v", got, want)
	}
	encoded, err := json.Marshal(infos)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"vault-secret", "inherited-secret", "literal-secret", "ignored"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("List exposed %q in %s", secret, encoded)
		}
	}
}

func TestProviderCredentialsSetDeleteAndEnvironment(t *testing.T) {
	store := &fakeCredentialStore{}
	svc := NewProviderCredentialService(writeProviderConfig(t), store)

	if err := svc.Set("stored", "new-secret"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	env, err := svc.Environment()
	if err != nil {
		t.Fatalf("Environment: %v", err)
	}
	if !reflect.DeepEqual(env, map[string]string{"STORED_API_KEY": "new-secret"}) {
		t.Fatalf("Environment = %#v", env)
	}
	if err := svc.Set("shared", "shared-secret"); err != nil {
		t.Fatalf("Set shared: %v", err)
	}
	if got := store.values["STORED_API_KEY"]; got != "shared-secret" {
		t.Fatalf("shared vault value = %q", got)
	}
	if err := svc.Delete("stored"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := svc.Delete("stored"); err != nil {
		t.Fatalf("Delete missing entry: %v", err)
	}
	for _, provider := range []string{"literal", "oauth", "empty", "unknown"} {
		if err := svc.Set(provider, "secret"); err == nil {
			t.Errorf("Set(%q) succeeded", provider)
		}
	}
	if err := svc.Set("stored", ""); err == nil {
		t.Fatal("Set accepted an empty secret")
	}
}

func TestProviderCredentialsVaultFailure(t *testing.T) {
	store := &fakeCredentialStore{err: errors.New("vault unavailable")}
	svc := NewProviderCredentialService(writeProviderConfig(t), store)
	if _, err := svc.List(); err == nil {
		t.Fatal("List succeeded with an unavailable vault")
	}
	if _, err := svc.Environment(); err == nil {
		t.Fatal("Environment succeeded with an unavailable vault")
	}
}
