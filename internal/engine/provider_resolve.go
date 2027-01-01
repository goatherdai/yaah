package engine

import (
	"os"

	"github.com/goatherdai/yaah/internal/config"
)

// ResolveApproval returns the effective approval mode.
// Order: CLI --approval flag → YAAH_APPROVAL env var → config file → "ask" default.
func ResolveApproval(cfg *config.Config, opts SessionOptions) string {
	mode := cfg.Agent.Default.Approval
	if v := os.Getenv("YAAH_APPROVAL"); v != "" {
		mode = v
	}
	if opts.ApprovalOverride != "" {
		mode = opts.ApprovalOverride
	}
	switch mode {
	case "allow", "ask", "deny":
		return mode
	default:
		return "ask"
	}
}

// ResolveDirectives merges CLI --directive flags (prepended) with config
// directives. CLI flags take positional priority.
func ResolveDirectives(cfg *config.Config, opts SessionOptions) []string {
	if len(opts.DirectiveOverrides) == 0 {
		return cfg.Agent.Default.Directives
	}
	if len(cfg.Agent.Default.Directives) == 0 {
		return opts.DirectiveOverrides
	}
	out := make([]string, 0, len(opts.DirectiveOverrides)+len(cfg.Agent.Default.Directives))
	out = append(out, opts.DirectiveOverrides...)
	out = append(out, cfg.Agent.Default.Directives...)
	return out
}
