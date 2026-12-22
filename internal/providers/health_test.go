package providers

import "testing"

func TestCredentialKeyMatchesInflightFingerprint(t *testing.T) {
	const baseURL = "https://provider.example/v1"
	const apiKey = "sk-health-test"
	openAI := NewOpenAIClient(baseURL, apiKey, 0)
	if got, want := openAI.CredentialKey(), inflightKey(baseURL, apiKey); got != want {
		t.Fatalf("OpenAI CredentialKey() = %q, want shared fingerprint %q", got, want)
	}
	if openAI.CredentialKey() == apiKey {
		t.Fatal("OpenAI CredentialKey exposed the raw API key")
	}

	anthropic := NewAnthropicClient(baseURL, apiKey, 0)
	if got, want := anthropic.CredentialKey(), inflightKey(baseURL, apiKey); got != want {
		t.Fatalf("Anthropic CredentialKey() = %q, want shared fingerprint %q", got, want)
	}
	if anthropic.CredentialKey() == apiKey {
		t.Fatal("Anthropic CredentialKey exposed the raw API key")
	}
}
