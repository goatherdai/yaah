package yaah

import (
	"log/slog"
	"os"

	"github.com/goatherdai/yaah/internal/config"
)

// applyAgentPath prepends the configured agents.path directories to the
// process PATH. Every child the harness spawns — bash, go_test, staticcheck,
// git, rg, and each sub-agent's tools — inherits the process environment, so
// one Setenv here covers the main agent and sub-agents alike. A process
// launched without the user's shell PATH (Finder, launchd) can then resolve
// go, gofmt, node, npm, and staticcheck without per-command PATH prefixes.
//
// The prepend is idempotent: config.PrependPath skips directories already on
// PATH, so calling this more than once never accumulates duplicates and no
// once guard is needed. An empty agents.path leaves PATH untouched (as does
// one whose directories are all already present); the only failure mode is
// Setenv's, which is logged and never fatal.
func applyAgentPath(cfg *config.Config) {
	if cfg.Agent.Path == "" {
		return
	}
	current := os.Getenv("PATH")
	next := config.PrependPath(cfg.Agent.Path, current)
	if next == current {
		return
	}
	if err := os.Setenv("PATH", next); err != nil {
		slog.Warn("could not apply agents.path to PATH", "err", err)
	}
}

// applyConfiguredAgentPath loads the config and applies agents.path. It runs
// from the root command's persistent pre-run so the PATH is in place before
// any subcommand — and therefore any tool — runs. It is safe to call more
// than once: the prepend is idempotent, so directories already present are
// not duplicated. A config load failure is swallowed: the command itself
// reports it, and the pre-run must not turn a malformed config into its own
// error. The load is warning-silent so advisory notices (unknown, retired,
// or legacy keys) are emitted once — by the command's own load — not twice.
func applyConfiguredAgentPath() {
	cfg, err := config.LoadSilent()
	if err != nil {
		return
	}
	applyAgentPath(cfg)
}
