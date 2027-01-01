package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoad_returnsDefaultsWhenFileMissing(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	// Defaults from the plan §3.2
	if cfg.Agent.Default.Model != "deepseek/deepseek-v4-pro" {
		t.Errorf("Default.Model = %q, want %q", cfg.Agent.Default.Model, "deepseek/deepseek-v4-pro")
	}
	if cfg.Agent.Default.CompactionModel != "deepseek/deepseek-v4-flash" {
		t.Errorf("Default.CompactionModel = %q, want %q", cfg.Agent.Default.CompactionModel, "deepseek/deepseek-v4-flash")
	}
	if cfg.Agent.Default.MaxLoopCycles != 50 {
		t.Errorf("Default.MaxLoopCycles = %d, want 50", cfg.Agent.Default.MaxLoopCycles)
	}
	if cfg.Agent.Default.Approval != "ask" {
		t.Errorf("Default.Approval = %q, want %q", cfg.Agent.Default.Approval, "ask")
	}
	if cfg.Review.PassesPerRound != DefaultReviewPassesPerRound {
		t.Errorf("Review.PassesPerRound = %d, want %d", cfg.Review.PassesPerRound, DefaultReviewPassesPerRound)
	}
}

func TestLoad_invalidThemeNameStillLoads(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	// A theme naming a file that does not exist must NOT fail Load: theme
	// resolution is TUI-only (resolveTUITheme), so a bad theme fails `yaah tui`
	// and never blocks `yaah run`, `yaah acp serve`, or any other command.
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte("theme: does-not-exist\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() with an invalid theme name should still load, got: %v", err)
	}
	if cfg.Theme != "does-not-exist" {
		t.Errorf("Theme = %q, want %q", cfg.Theme, "does-not-exist")
	}
}

func TestLoad_parsesYAMLConfig(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	// Write a config with custom values
	configContent := `
providers:
  openai:
    base_url: https://api.openai.com/v1
    api_key: sk-test123
  ollama:
    base_url: http://localhost:11434/v1
    api_key: ollama

agents:
  default:
    model: openai/gpt-4o
    compaction_model: openai/gpt-4o-mini
    max_iterations: 25
    approval: allow
`
	err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644)
	if err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Agent.Default.Model != "openai/gpt-4o" {
		t.Errorf("Default.Model = %q, want %q", cfg.Agent.Default.Model, "openai/gpt-4o")
	}
	if cfg.Agent.Default.MaxLoopCycles != 25 {
		t.Errorf("Default.MaxLoopCycles = %d, want 25", cfg.Agent.Default.MaxLoopCycles)
	}
	if cfg.Agent.Default.Approval != "allow" {
		t.Errorf("Default.Approval = %q, want %q", cfg.Agent.Default.Approval, "allow")
	}

	// Check providers
	if len(cfg.Providers) != 2 {
		t.Fatalf("Providers count = %d, want 2", len(cfg.Providers))
	}
	if cfg.Providers["openai"].APIKey != "sk-test123" {
		t.Errorf("Providers[openai].APIKey = %q, want %q", cfg.Providers["openai"].APIKey, "sk-test123")
	}
	if cfg.Providers["ollama"].BaseURL != "http://localhost:11434/v1" {
		t.Errorf("Providers[ollama].BaseURL = %q, want %q", cfg.Providers["ollama"].BaseURL, "http://localhost:11434/v1")
	}

	if cfg.Observability.Otel.Enabled {
		t.Error("Observability.Otel.Enabled should default to false")
	}
}

func TestLoad_envVarSubstitution(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	t.Setenv("OPENAI_API_KEY", "sk-from-env-456")

	configContent := `
providers:
  openai:
    base_url: https://api.openai.com/v1
    api_key: ${OPENAI_API_KEY}
`
	err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644)
	if err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	// Load preserves raw ${VAR} references — Resolve() substitutes them.
	if cfg.Providers["openai"].APIKey != "${OPENAI_API_KEY}" {
		t.Errorf("Providers[openai].APIKey = %q, want %q (raw ${VAR} not preserved)",
			cfg.Providers["openai"].APIKey, "${OPENAI_API_KEY}")
	}

	resolved := Resolve(cfg.Providers["openai"])
	if resolved.APIKey != "sk-from-env-456" {
		t.Errorf("Resolve().APIKey = %q, want %q (env substitution failed)",
			resolved.APIKey, "sk-from-env-456")
	}
}

func TestResolve_oauthScopeEnvSubstitution(t *testing.T) {
	t.Setenv("YAAH_TEST_OAUTH_SCOPE", "openid profile")

	got := Resolve(Provider{
		Auth:       "oauth",
		OAuthScope: "${YAAH_TEST_OAUTH_SCOPE}",
	}).OAuthScope

	if got != "openid profile" {
		t.Errorf("Resolve().OAuthScope = %q, want %q (scope not env-substituted)", got, "openid profile")
	}
}

func TestLoad_providerModelsOverride(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	configContent := `
providers:
  openai:
    base_url: https://api.openai.com/v1
    api_key: sk-test
    models:
      - gpt-4o
      - gpt-4o-mini
      - o1
  ollama:
    base_url: http://localhost:11434/v1
    api_key: ollama

agents:
  default:
    model: openai/gpt-4o-mini
    compaction_model: openai/gpt-4o-mini
    max_iterations: 50
  approval: ask
`
	err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644)
	if err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	openaiModels := cfg.Providers["openai"].ModelNames()
	if len(openaiModels) != 3 {
		t.Fatalf("expected 3 openai models, got %d: %v", len(openaiModels), openaiModels)
	}
	if openaiModels[0] != "gpt-4o" || openaiModels[1] != "gpt-4o-mini" || openaiModels[2] != "o1" {
		t.Errorf("openai models = %v, want [gpt-4o gpt-4o-mini o1]", openaiModels)
	}

	// Provider without models should have nil/empty slice
	ollamaModels := cfg.Providers["ollama"].Models
	if len(ollamaModels) != 0 {
		t.Errorf("ollama models should be empty, got %v", ollamaModels)
	}
}

func TestLoad_goatherdTracePathExpandsTilde(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	configContent := `
agents:
  default:
    goatherd_trace_path: ~/custom-traces
    model: test/model
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	home, _ := os.UserHomeDir()
	expected := filepath.Join(home, "custom-traces")
	if cfg.Agent.Default.GoatherdTracePath != expected {
		t.Errorf("GoatherdTracePath = %q, want %q (tilde expanded)", cfg.Agent.Default.GoatherdTracePath, expected)
	}
}

func TestLoad_embeddingPathsExpandTilde(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	configContent := `
embedding:
  backend: gguf
  model_path: ~/.yaah/embedding/model.gguf
  lib_path: ~/.yaah/embedding
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	home, _ := os.UserHomeDir()
	if want := filepath.Join(home, ".yaah/embedding/model.gguf"); cfg.Embedding.ModelPath != want {
		t.Errorf("ModelPath = %q, want %q (tilde expanded)", cfg.Embedding.ModelPath, want)
	}
	if want := filepath.Join(home, ".yaah/embedding"); cfg.Embedding.LibPath != want {
		t.Errorf("LibPath = %q, want %q (tilde expanded)", cfg.Embedding.LibPath, want)
	}
}

// TestLoad_agentsPath pins the process-wide toolchain PATH knob: segments
// expand like the other path fields (`~/` and `$HOME/`), an empty segment is
// dropped rather than surviving as an entry meaning "the current directory",
// and an absent key leaves the field empty so PATH stays as inherited.
func TestLoad_agentsPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("cannot resolve the user home directory")
	}
	sep := string(os.PathListSeparator)

	t.Run("expands tilde and HOME segments", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("YAAH_HOME", tmp)

		configContent := "agents:\n  path: \"" + strings.Join([]string{"~/go/bin", "$HOME/.local/bin", "/opt/homebrew/bin"}, sep) + "\"\n"
		if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644); err != nil {
			t.Fatalf("WriteFile() error: %v", err)
		}
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		want := strings.Join([]string{
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".local", "bin"),
			"/opt/homebrew/bin",
		}, sep)
		if cfg.Agent.Path != want {
			t.Errorf("Agent.Path = %q, want %q", cfg.Agent.Path, want)
		}
	})

	t.Run("empty segments are dropped", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("YAAH_HOME", tmp)

		content := "agents:\n  path: \"" + sep + strings.Join([]string{"/opt/homebrew/bin", "/usr/local/bin"}, sep+sep) + sep + "\"\n"
		if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile() error: %v", err)
		}
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if want := strings.Join([]string{"/opt/homebrew/bin", "/usr/local/bin"}, sep); cfg.Agent.Path != want {
			t.Errorf("Agent.Path = %q, want %q", cfg.Agent.Path, want)
		}
	})

	t.Run("absent leaves the field empty", func(t *testing.T) {
		tmp := t.TempDir()
		t.Setenv("YAAH_HOME", tmp)

		if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte("agents:\n  default:\n    model: test/model\n"), 0o644); err != nil {
			t.Fatalf("WriteFile() error: %v", err)
		}
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if cfg.Agent.Path != "" {
			t.Errorf("Agent.Path = %q, want empty when agents.path is absent", cfg.Agent.Path)
		}
	})
}

// TestLoadSilent_suppressesAdvisoryWarnings pins the warning-silent entry
// point the agents.path pre-run uses: a config carrying an unknown key must
// decode identically to Load, but without the advisory warning — so the
// command's own Load is the only one that narrates it.
func TestLoadSilent_suppressesAdvisoryWarnings(t *testing.T) {
	content := `
agents:
  default:
    model: test/model
  stray_key_that_does_not_exist: true
`
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	var loadErr error
	loud := captureWarnMessages(t, func() { _, loadErr = Load() })
	if loadErr != nil {
		t.Fatalf("Load() error: %v", loadErr)
	}
	if loud == "" {
		t.Fatal("Load() emitted no warning for an unknown key; the silent assertion below would be vacuous")
	}

	var silentErr error
	var silentCfg *Config
	silent := captureWarnMessages(t, func() { silentCfg, silentErr = LoadSilent() })
	if silentErr != nil {
		t.Fatalf("LoadSilent() error: %v", silentErr)
	}
	if silent != "" {
		t.Errorf("LoadSilent() must emit no advisory warnings, got %q", silent)
	}
	if silentCfg == nil || silentCfg.Agent.Default.Model != "test/model" {
		t.Errorf("LoadSilent() must decode the config like Load, got %+v", silentCfg)
	}
}

func TestLoad_goatherdTracePathDefaultsToHome(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	// The raw field stays empty so TracePath() can apply the default.
	if cfg.Agent.Default.GoatherdTracePath != "" {
		t.Errorf("GoatherdTracePath should be empty by default, got %q", cfg.Agent.Default.GoatherdTracePath)
	}
	if got, want := cfg.Agent.Default.TracePath(), filepath.Join(tmp, "trace.db"); got != want {
		t.Errorf("TracePath() = %q, want %q", got, want)
	}
}

// TestLoad_subAgentCoopFlag pins the coop arm's config gate (yaah-cny5, Robin
// on PR #589): the boolean gates the whole relay, so a typo in the yaml tag or
// the default would silently disable the arm. True must load; absent must be
// false.
func TestLoad_subAgentCoopFlag(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	configContent := `
agents:
  subagent:
    coop: true
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !cfg.Agent.SubAgent.Coop {
		t.Error("agents.subagent.coop: true did not load; the coop arm would be silently disabled")
	}
}

func TestLoad_subAgentCoopDefaultsFalse(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte("agents:\n  subagent:\n    mode: \"\"\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Agent.SubAgent.Coop {
		t.Error("the coop arm must default to off")
	}
}

func TestLoad_acpAgentAutoApprove(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	configContent := `
agents:
  subagent:
    acp_agents:
      vibe:
        command: vibe-acp
        auto_approve: true
      plain:
        command: plain-acp
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if !cfg.Agent.SubAgent.ACPAgents["vibe"].AutoApprove {
		t.Error("vibe.AutoApprove = false, want true (explicit opt-in)")
	}
	if cfg.Agent.SubAgent.ACPAgents["plain"].AutoApprove {
		t.Error("plain.AutoApprove = true, want false (deny by default)")
	}
}

func TestLoad_roleTurnCheckpoints(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	configContent := `
agents:
  default:
    model: test/model
  subagent:
    roles:
      developer:
        turn_checkpoints: true
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	dev := cfg.Agent.SubAgent.Roles["developer"]
	if !dev.TurnCheckpoints {
		t.Error("developer.TurnCheckpoints = false, want true")
	}

	// A role with no checkpoint key defaults it to false.
	other := cfg.Agent.SubAgent.Roles["unset-role"]
	if other.TurnCheckpoints {
		t.Error("unset role TurnCheckpoints = true, want false")
	}
}

func TestLoad_supervisorHaltRoot(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	// Off by default: root halt is a big hammer (adoption plan A3's
	// gate), so an absent key must read false.
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() (defaults) error: %v", err)
	}
	if cfg.Agent.Default.SupervisorHaltRoot {
		t.Error("supervisor_halt_root must default to false")
	}

	configContent := `
agents:
  default:
    supervisor_halt_root: true
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !cfg.Agent.Default.SupervisorHaltRoot {
		t.Error("supervisor_halt_root: true must parse into SupervisorHaltRoot")
	}
}

// TestLoad_removedSupervisedKeysAreSilentlyDead pins the end of the
// supervised_task deprecation window: its keys and the per-role
// `supervised` flag are gone, load without warnings, and behave like any
// unknown key.
func TestLoad_removedSupervisedKeysAreSilentlyDead(t *testing.T) {
	content := `
agents:
  default:
    model: test/model
    supervised_worktree: true
    supervised_max_retries: 2
    supervised_repo_path: /tmp/repo
    supervised_worktree_root: /tmp/wt
    supervised_worktree_bootstrap: npm ci
  subagent:
    roles:
      developer:
        supervised: true
`
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	var loadErr error
	warnings := captureWarnMessages(t, func() { _, loadErr = Load() })

	if loadErr != nil {
		t.Fatalf("Load() error: %v", loadErr)
	}
	if strings.Contains(warnings, "supervised") {
		t.Errorf("removed supervised keys must die silently, got warnings %q", warnings)
	}
}

// TestLoad_toolBeltAllowlist pins the tool-belt config key (yaah-w8x):
// `agents.default.tools` names the tools the session may call; an unset
// key keeps every tool.
func TestLoad_toolBeltAllowlist(t *testing.T) {
	content := `
agents:
  default:
    model: test/model
    tools: [read, bash, write]
`
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	got := cfg.Agent.Default.Tools
	if len(got) != 3 || got[0] != "read" || got[1] != "bash" || got[2] != "write" {
		t.Errorf("tools = %v, want [read bash write]", got)
	}
}

func TestLoad_reviewPassesPerRound(t *testing.T) {
	for _, tc := range []struct {
		yaml string
		want int
	}{
		{"review:\n  passes_per_round: 3\n", 3},
		{"review:\n  passes_per_round: 5\n", 5},
		{"", DefaultReviewPassesPerRound},
	} {
		tmp := t.TempDir()
		t.Setenv("YAAH_HOME", tmp)
		if tc.yaml != "" {
			if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(tc.yaml), 0o644); err != nil {
				t.Fatalf("WriteFile() error: %v", err)
			}
		}
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load(%q) error: %v", tc.yaml, err)
		}
		if cfg.Review.PassesPerRound != tc.want {
			t.Errorf("Load(%q).Review.PassesPerRound = %d, want %d", tc.yaml, cfg.Review.PassesPerRound, tc.want)
		}
		if err := Validate(cfg); err != nil {
			t.Errorf("Load(%q) should validate: %v", tc.yaml, err)
		}
	}
}

// TestLoad_reasoningReplayValidation: the knob has exactly three values; a
// typo must fail the load instead of silently degrading to the default at
// replay time (yaah-v378.6).
func TestLoad_reasoningReplayValidation(t *testing.T) {
	valid := []string{"auto", "text", "omit", "Auto", ""}
	for _, v := range valid {
		tmp := t.TempDir()
		t.Setenv("YAAH_HOME", tmp)
		content := fmt.Sprintf(`
providers:
  p:
    api: anthropic
    base_url: https://example.com
    api_key: k
    reasoning_replay: %q
`, v)
		if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile() error: %v", err)
		}
		if _, err := Load(); err != nil {
			t.Errorf("reasoning_replay %q: Load() error = %v", v, err)
		}
	}

	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	content := `
providers:
  p:
    api: anthropic
    base_url: https://example.com
    api_key: k
    reasoning_replay: maybe
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "reasoning_replay must be one of") {
		t.Errorf("invalid reasoning_replay must fail the load, got %v", err)
	}
}

// TestResolve_preservesReasoningReplay pins the wiring gap found in review:
// config.Resolve builds a fresh Provider and must carry every field the
// provider layer reads, or per-provider knobs silently vanish.
func TestResolve_preservesReasoningReplay(t *testing.T) {
	got := Resolve(Provider{ReasoningReplay: "text", APIKey: "$NOT_SET"})
	if got.ReasoningReplay != "text" {
		t.Errorf("Resolve dropped reasoning_replay: %q", got.ReasoningReplay)
	}
}

// TestResolve_preservesSupportsCacheControl pins the same wiring gap as
// TestResolve_preservesReasoningReplay for the cache_control opt-in
// (yaah-2dgd): Resolve builds a fresh Provider, so a field it forgets is
// silently false at the client and the provider keeps or drops cache_control
// for the wrong reason.
func TestResolve_preservesSupportsCacheControl(t *testing.T) {
	if Resolve(Provider{APIKey: "k"}).SupportsCacheControl {
		t.Error("supports_cache_control must default to false")
	}
	if got := Resolve(Provider{SupportsCacheControl: true, APIKey: "k"}); !got.SupportsCacheControl {
		t.Error("Resolve dropped supports_cache_control")
	}
}

// TestLoad_supportsCacheControlParses pins the YAML key itself: a wrong tag
// would leave every provider un-opted-in and cache_control silently absent.
func TestLoad_supportsCacheControlParses(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	content := `
providers:
  strict:
    base_url: https://example.com
    api_key: k
  caching:
    base_url: https://example.com
    api_key: k
    supports_cache_control: true
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Providers["strict"].SupportsCacheControl {
		t.Error("omitting supports_cache_control must leave the provider opted out")
	}
	if !cfg.Providers["caching"].SupportsCacheControl {
		t.Error("supports_cache_control: true did not reach the provider")
	}
}

// TestResolve_preservesMaxInflight pins the same wiring gap as
// TestResolve_preservesSupportsCacheControl for the in-flight cap:
// Resolve builds a fresh Provider, so a field it forgets is silently zero
// at the client and the cap never applies.
func TestResolve_preservesMaxInflight(t *testing.T) {
	if got := Resolve(Provider{APIKey: "k"}).MaxInflight; got != 0 {
		t.Errorf("max_inflight must default to 0 (uncapped), got %d", got)
	}
	if got := Resolve(Provider{MaxInflight: 4, APIKey: "k"}).MaxInflight; got != 4 {
		t.Errorf("Resolve dropped max_inflight: got %d, want 4", got)
	}
}

// TestLoad_maxInflightParses pins the YAML key itself: a wrong tag would
// leave every provider uncapped and the 429 fan-out unfixed.
func TestLoad_maxInflightParses(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	content := `
providers:
  open:
    base_url: https://example.com
    api_key: k
  capped:
    base_url: https://example.com
    api_key: k
    max_inflight: 4
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if got := cfg.Providers["open"].MaxInflight; got != 0 {
		t.Errorf("omitting max_inflight must leave the provider uncapped, got %d", got)
	}
	if got := cfg.Providers["capped"].MaxInflight; got != 4 {
		t.Errorf("max_inflight: 4 did not reach the provider, got %d", got)
	}
}

// TestLoad_compactionModelParses pins the yaah-v378.4 rename: the key lives
// under agents.default and must land in Defaults.CompactionModel.
func TestLoad_compactionModelParses(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	content := `
agents:
  default:
    model: main/model
    compaction_model: compact/model
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Agent.Default.CompactionModel != "compact/model" {
		t.Errorf("CompactionModel = %q, want compact/model", cfg.Agent.Default.CompactionModel)
	}
}

// TestLoad_intentKnobValidation: the intent-loop knobs are validated at load
// TestIntentLoopDefaultsMatchPipeline pins this package's copy of the
// intent-loop defaults to the values the middleware applies. The pipeline
// owns the defaults (internal/agent/pipeline); config repeats them only to
// validate the effective pair without importing the engine, so the two
// copies must stay equal or validation would check a different pair than
// the one that runs (yaah-jft9).
func TestIntentLoopDefaultsMatchPipeline(t *testing.T) {
	const pipelineSteer, pipelineHalt = 3, 8
	if DefaultIntentSteerAfter != pipelineSteer {
		t.Errorf("DefaultIntentSteerAfter = %d, but the intent-loop middleware defaults to %d", DefaultIntentSteerAfter, pipelineSteer)
	}
	if DefaultIntentHaltAfter != pipelineHalt {
		t.Errorf("DefaultIntentHaltAfter = %d, but the intent-loop middleware defaults to %d", DefaultIntentHaltAfter, pipelineHalt)
	}
}

// like the other guards' bounds — negative values and a halt at or below the
// steer fail instead of silently degrading.
func TestLoad_intentKnobValidation(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantErr string
	}{
		{"valid", "intent_steer_after: 4\n    intent_halt_after: 8", ""},
		{"defaults", "", ""},
		{"zero halt", "intent_steer_after: 4\n    intent_halt_after: 0", ""},
		{"negative", "intent_steer_after: -1", "must not be negative"},
		{"halt below steer", "intent_steer_after: 6\n    intent_halt_after: 6", "must be greater than"},
		{"halt below DEFAULT steer", "intent_halt_after: 2", "must be greater than"},
		{"steer above DEFAULT halt", "intent_steer_after: 10", "must be greater than"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("YAAH_HOME", tmp)
			content := "agents:\n  default:\n    model: m/m\n    " + tt.body + "\n"
			if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
				t.Fatalf("WriteFile() error: %v", err)
			}
			_, err := Load()
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("Load() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Load() error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestIdleWakeTurnsEnabled(t *testing.T) {
	var unset Defaults
	if !unset.IdleWakeTurnsEnabled() {
		t.Error("nil idle_wake_turns must default to enabled")
	}
	off := false
	on := true
	if (Defaults{IdleWakeTurns: &off}).IdleWakeTurnsEnabled() {
		t.Error("idle_wake_turns: false must disable idle wake turns")
	}
	if !(Defaults{IdleWakeTurns: &on}).IdleWakeTurnsEnabled() {
		t.Error("idle_wake_turns: true must enable idle wake turns")
	}
}

func TestLoad_agentPersonaKey(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	// The absent key is the zero value: session wiring treats "" as the
	// default build persona.
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() (defaults) error: %v", err)
	}
	if cfg.Agent.Default.Agent != "" {
		t.Errorf("agents.default.agent unset = %q, want empty", cfg.Agent.Default.Agent)
	}

	configContent := `
agents:
  default:
    agent: plan
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Agent.Default.Agent != "plan" {
		t.Errorf("agents.default.agent = %q, want %q", cfg.Agent.Default.Agent, "plan")
	}

	// Any value passes Validate — resolution (and its warn-and-fallback)
	// happens at session wiring, where the role registry lives; the
	// config layer cannot fail-fast on a dynamic namespace.
	cfg.Agent.Default.Agent = "not-even-a-role"
	if err := Validate(cfg); err != nil {
		t.Errorf("Validate refused agents.default.agent %q: %v", cfg.Agent.Default.Agent, err)
	}
}

// TestLoad_permissionsRuleset pins the global `permissions:` key (parity
// W5): ordered rules parse with source order intact, and an unknown
// effect fails the load — config-level floors are hard-validated, unlike
// role files which warn.
func TestLoad_permissionsRuleset(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	configContent := `
agents:
  default:
    permissions:
      edit: { "*": deny, "*.md": allow }
      bash: { "git push*": ask, "git diff": allow_prefix }
      webfetch: deny
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	rules := cfg.Agent.Default.Permissions
	if len(rules) != 5 {
		t.Fatalf("parsed %d rules, want 5: %+v", len(rules), rules)
	}
	if rules[0].Tool != "edit" || rules[0].Resource != "*" || rules[0].Effect != "deny" {
		t.Errorf("rule 0 = %+v, want the * deny in source order", rules[0])
	}
	if rules[3].Tool != "bash" || rules[3].Resource != "git diff" || rules[3].Effect != "allow_prefix" {
		t.Errorf("rule 3 = %+v, want the bash allow_prefix rule", rules[3])
	}
	if rules[4].Tool != "webfetch" || rules[4].Effect != "deny" {
		t.Errorf("rule 4 = %+v, want the bare webfetch deny", rules[4])
	}

	t.Run("unknown effect fails the load", func(t *testing.T) {
		bad := t.TempDir()
		t.Setenv("YAAH_HOME", bad)
		if err := os.WriteFile(filepath.Join(bad, "config.yaml"),
			[]byte("agents:\n  default:\n    permissions:\n      edit: { \"*.md\": allo }\n"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if _, err := Load(); err == nil {
			t.Error("unknown effect must fail the config load")
		}
	})

	t.Run("allow_prefix outside bash fails the load", func(t *testing.T) {
		bad := t.TempDir()
		t.Setenv("YAAH_HOME", bad)
		if err := os.WriteFile(filepath.Join(bad, "config.yaml"),
			[]byte("agents:\n  default:\n    permissions:\n      edit: { \"*\": allow_prefix }\n"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if _, err := Load(); err == nil {
			t.Error("allow_prefix outside bash must fail the config load")
		}
	})
}

// TestMCPServerConfigResolve pins the MCP counterpart of Provider.Resolve:
// Load keeps ${VAR} references raw (the config round-trips), and the
// consumer substitutes them at manifest construction. Without it a
// `Authorization: Bearer ${GITHUB_TOKEN}` header reaches the server
// literally and the initialize handshake fails, so no tools register.
func TestMCPServerConfigResolve(t *testing.T) {
	t.Setenv("YAAH_TEST_MCP_TOKEN", "ghp_from_env")
	t.Setenv("YAAH_TEST_MCP_HOME", "/opt/yaah")

	in := MCPServerConfig{
		Command:   "${YAAH_TEST_MCP_HOME}/bin/server",
		Args:      []string{"--token", "${YAAH_TEST_MCP_TOKEN}", "--literal", "$NOT_A_REF"},
		Env:       map[string]string{"TOKEN": "${YAAH_TEST_MCP_TOKEN}", "PLAIN": "value"},
		URL:       "https://example.test/${YAAH_TEST_MCP_TOKEN}",
		Transport: "http",
		Headers:   map[string]string{"Authorization": "Bearer ${YAAH_TEST_MCP_TOKEN}", "X-Plain": "value"},
	}

	got := in.Resolve()

	if got.Command != "/opt/yaah/bin/server" {
		t.Errorf("Command = %q, want substituted path", got.Command)
	}
	wantArgs := []string{"--token", "ghp_from_env", "--literal", "$NOT_A_REF"}
	if !slices.Equal(got.Args, wantArgs) {
		t.Errorf("Args = %q, want %q", got.Args, wantArgs)
	}
	if got.Env["TOKEN"] != "ghp_from_env" || got.Env["PLAIN"] != "value" {
		t.Errorf("Env = %v, want substituted TOKEN and untouched PLAIN", got.Env)
	}
	if got.URL != "https://example.test/ghp_from_env" {
		t.Errorf("URL = %q, want substituted token", got.URL)
	}
	if got.Headers["Authorization"] != "Bearer ghp_from_env" || got.Headers["X-Plain"] != "value" {
		t.Errorf("Headers = %v, want substituted Authorization and untouched X-Plain", got.Headers)
	}

	// The receiver is a value copy: resolving must not mutate the parsed
	// config the caller still holds.
	if in.Headers["Authorization"] != "Bearer ${YAAH_TEST_MCP_TOKEN}" {
		t.Errorf("Resolve mutated the receiver: %q", in.Headers["Authorization"])
	}
	if in.Args[1] != "${YAAH_TEST_MCP_TOKEN}" {
		t.Errorf("Resolve mutated the receiver args: %q", in.Args[1])
	}

	// An unset variable substitutes to empty, the same semantics as
	// Provider.Resolve; it must not leave the literal reference on the wire.
	t.Setenv("YAAH_TEST_MCP_HOME", "")
	if got := in.Resolve(); got.Command != "/bin/server" {
		t.Errorf("Command with unset var = %q, want the empty expansion", got.Command)
	}
}

// TestLoad_roleAllowCommands pins the config role entry's shell-command
// allowlist: a declared list parses, an absent key stays nil (the role
// inherits the role file, then the global default), and an explicit empty
// list stays empty — deny-all, not inherit.
func TestLoad_roleAllowCommands(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	configContent := `
agents:
  default:
    model: test/model
  subagent:
    roles:
      developer:
        allow_commands:
          - "git status*"
          - "go test*"
      reviewer:
        allow_commands: []
`
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	dev := cfg.Agent.SubAgent.Roles["developer"]
	if want := []string{"git status*", "go test*"}; !slices.Equal(dev.AllowCommands, want) {
		t.Errorf("developer.AllowCommands = %v, want %v", dev.AllowCommands, want)
	}
	if rev := cfg.Agent.SubAgent.Roles["reviewer"]; rev.AllowCommands == nil || len(rev.AllowCommands) != 0 {
		t.Errorf("reviewer.AllowCommands = %v, want an explicit empty (deny-all) list", rev.AllowCommands)
	}
	if other := cfg.Agent.SubAgent.Roles["unset-role"]; other.AllowCommands != nil {
		t.Errorf("unset-role.AllowCommands = %v, want nil (inherit)", other.AllowCommands)
	}
}

// TestLoad_prunePressureFraction pins the yaah-waxn.3 config surface: the
// pressure fraction parses from `prune_pressure_fraction`, a negative value
// stays negative (it is the explicit "gate off" sentinel, not a typo to be
// normalised away), and the key is absent from a config that does not set it.
func TestLoad_prunePressureFraction(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want float64
	}{
		{
			name: "explicit fraction",
			yaml: "    prune_pressure_fraction: 0.6\n",
			want: 0.6,
		},
		{
			name: "negative disables the gate",
			yaml: "    prune_pressure_fraction: -1\n",
			want: -1,
		},
		{name: "absent leaves the zero value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("YAAH_HOME", tmp)
			content := "agents:\n  default:\n    model: test/model\n" + tc.yaml
			if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(content), 0o644); err != nil {
				t.Fatalf("WriteFile() error: %v", err)
			}
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() error: %v", err)
			}
			if got := cfg.Agent.Default.PrunePressureFraction; got != tc.want {
				t.Errorf("PrunePressureFraction = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestLoad_themeDecodes pins the new top-level `theme:` key: it must land on
// Config.Theme, and (via the reflection walk) must not draw an unknown-key
// warning.
func TestLoad_themeDecodes(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte("theme: light\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Theme != "light" {
		t.Errorf("Theme = %q, want light", cfg.Theme)
	}
}
