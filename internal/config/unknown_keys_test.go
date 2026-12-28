package config

import (
	"strings"
	"testing"
)

// captureUnknownWarnings records the walk's slog warnings without touching
// os.Stderr.
func captureUnknownWarnings(t *testing.T, data []byte) string {
	t.Helper()
	return captureWarnMessages(t, func() { warnUnknownConfigKeys(data) })
}

// TestWarnUnknownConfigKeys pins the reported case: a stanza indented one
// level too high is named, with the one-level-down spelling as a hint.
func TestWarnUnknownConfigKeys(t *testing.T) {
	got := captureUnknownWarnings(t, []byte(`
agents:
  acp_agents:
    vibe:
      command: vibe
  roles:
    developer: {}
  subagent:
    max_concurrency: 2
providers:
  local:
    api: openai
    typo_key: x
`))
	for _, want := range []string{
		`unknown config key "agents.acp_agents"`,
		`did you mean "agents.subagent.acp_agents"?`,
		`unknown config key "agents.roles"`,
		`unknown config key "providers.local.typo_key"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("warnings missing %q: %q", want, got)
		}
	}
	if strings.Contains(got, `"agents.subagent.max_concurrency"`) {
		t.Errorf("known key was reported unknown: %q", got)
	}
}

// TestWarnUnknownConfigKeys_SilentKeys keeps the existing explicit-warning
// keys and the retired supervised keys from producing a second, generic
// warning.
func TestWarnUnknownConfigKeys_SilentKeys(t *testing.T) {
	got := captureUnknownWarnings(t, []byte(`
tui:
  verbose: true
agents:
  default:
    small_model: old/model
    supervised_worktree: true
    supervised_max_retries: 2
  subagent:
    roles:
      developer:
        supervised: true
`))
	if got != "" {
		t.Errorf("got generic warnings for already-handled keys: %q", got)
	}
}

// TestThemeKeyIsKnown pins that `theme:` is a recognised config key: it was
// added to Config as a top-level string, so the reflection-based unknown-key
// walk must accept it silently.
func TestThemeKeyIsKnown(t *testing.T) {
	got := captureUnknownWarnings(t, []byte("theme: light\n"))
	if strings.Contains(got, "theme") {
		t.Errorf("theme: should be a known key, got warning %q", got)
	}
}
