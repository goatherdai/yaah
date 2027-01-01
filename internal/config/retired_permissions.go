package config

import (
	"log/slog"

	"github.com/goatherdai/yaah/internal/permissionrules"
)

// warnRetiredPermissionRules emits one load-time warning per permission
// rule that still names a retired tool. Such a rule parses cleanly (the
// ruleset keys on whatever tool string the operator wrote) but never
// matches the renamed tool, so an explicit allow/deny/ask would silently
// stop applying. Warning only: matching and the rule itself are left
// untouched, and a stale rule is never rewritten.
func warnRetiredPermissionRules(rules permissionrules.Rules) {
	if w := permissionrules.RetiredToolWarning(rules); w != "" {
		slog.Warn(w)
	}
}
