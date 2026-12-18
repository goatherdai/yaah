package services

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/zalando/go-keyring"
)

const credentialVaultService = "yaah-desktop"

var environmentReference = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)

// ProviderCredentialInfo describes how a provider gets its credential. It
// intentionally contains no credential value.
type ProviderCredentialInfo struct {
	Name                string `json:"name"`
	EnvironmentVariable string `json:"environmentVariable,omitempty"`
	Source              string `json:"source"`
	Configured          bool   `json:"configured"`
	Editable            bool   `json:"editable"`
}

// CredentialStore is the OS credential-vault seam. Accounts are environment
// variable names so providers sharing ${ENV_VAR} also share one vault entry.
type CredentialStore interface {
	Get(account string) (string, error)
	Set(account, secret string) error
	Delete(account string) error
}

type systemCredentialStore struct{}

func (systemCredentialStore) Get(account string) (string, error) {
	return keyring.Get(credentialVaultService, account)
}

func (systemCredentialStore) Set(account, secret string) error {
	return keyring.Set(credentialVaultService, account, secret)
}

func (systemCredentialStore) Delete(account string) error {
	return keyring.Delete(credentialVaultService, account)
}

// ProviderCredentialService reads provider definitions and stores only their
// environment-backed API keys in the system credential vault.
type ProviderCredentialService struct {
	configPath string
	store      CredentialStore
}

func NewProviderCredentialService(configPath string, store CredentialStore) *ProviderCredentialService {
	if store == nil {
		store = systemCredentialStore{}
	}
	return &ProviderCredentialService{configPath: configPath, store: store}
}

func providerCredentialDefinition(name, auth, apiKey string) (ProviderCredentialInfo, string) {
	info := ProviderCredentialInfo{Name: name, Source: "missing"}
	if strings.EqualFold(auth, "oauth") {
		info.Source = "oauth"
		return info, ""
	}
	if apiKey == "" {
		return info, ""
	}
	match := environmentReference.FindStringSubmatch(apiKey)
	if match == nil {
		info.Source = "config"
		info.Configured = true
		return info, ""
	}
	info.EnvironmentVariable = match[1]
	info.Editable = true
	return info, match[1]
}

func (s *ProviderCredentialService) provider(name string) (ProviderCredentialInfo, string, error) {
	cfg, err := loadYaahConfig(s.configPath)
	if err != nil {
		return ProviderCredentialInfo{}, "", err
	}
	provider, ok := cfg.Providers[name]
	if !ok {
		return ProviderCredentialInfo{}, "", fmt.Errorf("provider %q is not configured", name)
	}
	info, account := providerCredentialDefinition(name, provider.Auth, provider.APIKey)
	return info, account, nil
}

func (s *ProviderCredentialService) status(info ProviderCredentialInfo) (ProviderCredentialInfo, error) {
	if !info.Editable {
		return info, nil
	}
	_, err := s.store.Get(info.EnvironmentVariable)
	switch {
	case err == nil:
		info.Source = "keyring"
		info.Configured = true
		return info, nil
	case !errors.Is(err, keyring.ErrNotFound):
		return ProviderCredentialInfo{}, fmt.Errorf("read %s from system credential vault: %w", info.EnvironmentVariable, err)
	}
	if _, ok := os.LookupEnv(info.EnvironmentVariable); ok {
		info.Source = "environment"
		info.Configured = true
	}
	return info, nil
}

// List returns display-safe status for every configured provider.
func (s *ProviderCredentialService) List() ([]ProviderCredentialInfo, error) {
	cfg, err := loadYaahConfig(s.configPath)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(cfg.Providers))
	for name := range cfg.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]ProviderCredentialInfo, 0, len(names))
	for _, name := range names {
		provider := cfg.Providers[name]
		info, _ := providerCredentialDefinition(name, provider.Auth, provider.APIKey)
		info, err = s.status(info)
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, nil
}

func (s *ProviderCredentialService) editableAccount(provider string) (string, error) {
	info, account, err := s.provider(provider)
	if err != nil {
		return "", err
	}
	if !info.Editable {
		return "", fmt.Errorf("provider %q does not use an environment-backed API key", provider)
	}
	return account, nil
}

func (s *ProviderCredentialService) Set(provider, secret string) error {
	if secret == "" {
		return errors.New("API key is required")
	}
	account, err := s.editableAccount(provider)
	if err != nil {
		return err
	}
	if err := s.store.Set(account, secret); err != nil {
		return fmt.Errorf("save %s to system credential vault: %w", account, err)
	}
	return nil
}

func (s *ProviderCredentialService) Delete(provider string) error {
	account, err := s.editableAccount(provider)
	if err != nil {
		return err
	}
	if err := s.store.Delete(account); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("delete %s from system credential vault: %w", account, err)
	}
	return nil
}

// Environment resolves current vault values for a new sidecar. Missing vault
// entries are omitted so the child can inherit an existing process variable.
func (s *ProviderCredentialService) Environment() (map[string]string, error) {
	cfg, err := loadYaahConfig(s.configPath)
	if err != nil {
		return nil, err
	}
	env := make(map[string]string)
	for name, provider := range cfg.Providers {
		info, account := providerCredentialDefinition(name, provider.Auth, provider.APIKey)
		if !info.Editable {
			continue
		}
		secret, err := s.store.Get(account)
		if errors.Is(err, keyring.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read %s from system credential vault: %w", account, err)
		}
		env[account] = secret
	}
	return env, nil
}
