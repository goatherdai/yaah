package permissions

// RetiredToolWarning surfaces the permission-rule consequence of a tool
// rename. The ruleset keys on the tool name an operator wrote, so a rule
// naming a retired tool still parses cleanly but can never match the
// renamed tool — an explicit allow/deny/ask silently stops applying.
//
// It returns one warning line when rules contains a rule naming the
// retired `supervisor` tool (renamed to `scope_ops`), and "" otherwise.
// The check is warning-only: it never changes matching and never rewrites
// the rule. It is deliberately scoped to this one rename rather than a
// general registry of retired names — add a case here only when another
// tool is actually renamed.
func RetiredToolWarning(rules Rules) string {
	for _, r := range rules {
		if r.Tool == "supervisor" {
			return "permission rule names the retired tool `supervisor` (renamed to `scope_ops`); this rule no longer matches any tool call — update it to `scope_ops`"
		}
	}
	return ""
}
