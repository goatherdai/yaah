package yaah

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/spf13/cobra"
)

// configCmd is the `yaah config` subcommand tree.
var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage yaah configuration",
}

// configShowCmd prints the effective config with API keys redacted.
var configShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Print the effective configuration (secrets redacted)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return fmt.Errorf("cannot load config: %w", err)
		}

		cmd.Println("# yaah effective configuration")
		cmd.Println()

		// Default settings
		cmd.Println("[default]")
		cmd.Printf("  model:            %s\n", cfg.Agent.Default.Model)
		cmd.Printf("  compaction_model: %s\n", cfg.Agent.Default.CompactionModel)
		cmd.Printf("  max_iterations: %d\n", cfg.Agent.Default.MaxLoopCycles)
		cmd.Printf("  approval:       %s\n", cfg.Agent.Default.Approval)
		cmd.Println()

		// Providers (with redacted keys)
		if len(cfg.Providers) > 0 {
			cmd.Println("[providers]")
			for name, p := range cfg.Providers {
				cmd.Printf("  %s:\n", name)
				cmd.Printf("    base_url: %s\n", p.BaseURL)
				cmd.Printf("    api_key:  %s\n", redactKey(p.APIKey))
				if p.MaxTokens > 0 {
					cmd.Printf("    max_tokens: %d\n", p.MaxTokens)
				}
			}
		} else {
			cmd.Println("[providers]")
			cmd.Println("  (none configured — run 'yaah config edit' to add one)")
		}

		// Embedding (semantic memory search). The enablement condition is
		// EmbeddingSearchLive — the same predicate embedderFor gates on and
		// the TUI pane displays — so the status here cannot drift from
		// runtime behavior. A half-configured or dangling stanza must say
		// so rather than report "configured".
		cmd.Println()
		cmd.Println("[embedding]")
		switch {
		case cfg.Embedding.Backend == config.EmbeddingBackendGGUF:
			cmd.Printf("  backend:    %s\n", cfg.Embedding.Backend)
			cmd.Printf("  model_path: %s\n", orNotSet(cfg.Embedding.ModelPath))
			if cfg.Embedding.LibPath != "" {
				cmd.Printf("  lib_path:   %s\n", cfg.Embedding.LibPath)
			}
			if !cfg.EmbeddingSearchLive() {
				cmd.Println("  (model_path not set — semantic memory search disabled)")
			}
		case cfg.Embedding.Backend != "" && cfg.Embedding.Backend != config.EmbeddingBackendHTTP:
			cmd.Printf("  backend:  %s\n", cfg.Embedding.Backend)
			cmd.Printf("  (unknown backend — want %q or %q; semantic memory search disabled)\n", config.EmbeddingBackendHTTP, config.EmbeddingBackendGGUF)
		case cfg.Embedding.Provider == "" && cfg.Embedding.Model == "":
			cmd.Println("  (not configured — semantic memory search disabled)")
		case cfg.Embedding.Provider == "" || cfg.Embedding.Model == "":
			cmd.Printf("  provider: %s\n", orNotSet(cfg.Embedding.Provider))
			cmd.Printf("  model:    %s\n", orNotSet(cfg.Embedding.Model))
			cmd.Println("  (incomplete — semantic memory search disabled until provider and model are set)")
		default:
			cmd.Printf("  provider: %s\n", cfg.Embedding.Provider)
			cmd.Printf("  model:    %s\n", cfg.Embedding.Model)
			if !cfg.EmbeddingSearchLive() {
				cmd.Printf("  (provider %s not found in [providers] — semantic memory search disabled)\n", cfg.Embedding.Provider)
			}
		}

		// Supervisor posture (yaah-0nbb, design §4.9): the policy mode and the
		// keys that mode reads, printed through the SAME accessors the wiring
		// reads (PolicyMode/TickInterval/TriggerMode/ActionMask/...), so this
		// section cannot drift from runtime behavior. The tuning keys render
		// only under a policy that consumes them; under none the rules-engine
		// switch is the only live behavior.
		cmd.Println()
		cmd.Println("[supervisor]")
		sup := cfg.Agent.Default.Supervisor
		if sup.Enabled == nil {
			cmd.Println("  enabled:            (not set — rules engine on by default)")
		} else {
			cmd.Printf("  enabled:            %v\n", *sup.Enabled)
		}
		cmd.Printf("  require_reversible: %v\n", sup.RequireReversible)
		cmd.Printf("  policy:             %s\n", sup.PolicyMode())
		if sup.PolicyMode() != config.SupervisorPolicyNone {
			cmd.Printf("  interval:           %s\n", sup.TickInterval())
			cmd.Printf("  trigger:            %s\n", sup.TriggerMode())
			if actions, explicit := sup.ActionMask(); explicit && len(actions) == 0 {
				cmd.Println("  actions:            [] (all masked)")
			} else {
				cmd.Printf("  actions:            %s\n", strings.Join(actions, ", "))
			}
			cmd.Printf("  cooldown_ticks:     %d\n", sup.CooldownTicks())
			cmd.Printf("  max_interventions:  %d (0 = unlimited)\n", sup.MaxInterventions())
			if sup.PolicyHeadless() {
				// prompt is read by headless mode only — in agent mode the
				// decider is the model itself and the meta-prompt asset is
				// never consulted (PR #417 review round 2, finding 8), so the
				// line renders only under the mode that consumes it.
				cmd.Printf("  prompt:             %s\n", sup.PromptVersion())
				cmd.Printf("  policy_model:       %s\n", sup.PolicyModelName())
			}
		}

		cmd.Println()
		cmd.Printf("[other]\n")
		cmd.Printf("  editor:    %s\n", config.ResolveEditor(cfg))

		return nil
	},
}

// configEditCmd opens the config file in $EDITOR.
var configEditCmd = &cobra.Command{
	Use:   "edit",
	Short: "Open ~/.yaah/config.yaml in $EDITOR",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Ensure config exists before editing
		if err := config.CreateDefault(); err != nil {
			return err
		}

		path, err := config.ConfigPath()
		if err != nil {
			return err
		}

		cfg, err := config.Load()
		if err != nil {
			// Log the error but still open the editor so the user can
			// repair a broken config file via the very command designed
			// for that purpose.
			slog.Warn("config failed to load; opening the editor anyway", "err", err)
			cfg = nil
		}
		editor := config.ResolveEditor(cfg)

		cmd.Printf("Opening %s with %s\n", path, editor)

		editCmd := exec.Command(editor, path)
		editCmd.Stdin = os.Stdin
		editCmd.Stdout = os.Stdout
		editCmd.Stderr = os.Stderr
		if err := editCmd.Run(); err != nil {
			return fmt.Errorf("launch editor %s: %w", editor, err)
		}
		return nil
	},
}

// orNotSet renders an empty config value as "(not set)", the convention
// redactKey established for empty API keys.
func orNotSet(v string) string {
	if v == "" {
		return "(not set)"
	}
	return v
}

// redactKey masks all but the last 4 characters of an API key.
// Empty keys return "(not set)". Keys shorter than 8 chars return "(too short)".
func redactKey(key string) string {
	if key == "" {
		return "(not set)"
	}
	if len(key) < 8 {
		return "(too short)"
	}
	return strings.Repeat("*", len(key)-4) + key[len(key)-4:]
}

func init() {
	configCmd.AddCommand(configShowCmd)
	configCmd.AddCommand(configEditCmd)
	rootCmd.AddCommand(configCmd)
}
