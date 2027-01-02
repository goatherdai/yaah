// Package permissions is the ruleset engine behind role-file and global
// `permissions:` configuration (parity W5): ordered per-tool rules with an
// allow/allow_prefix/deny/ask effect, evaluated last-match-wins. Resources are
// globs except for bash allow_prefix, which delegates to the leaf commandgate
// package's strict literal-command matcher.
//
// The rule vocabulary itself — Effect, Rule, Rules and their YAML decoding —
// lives in the dependency-free leaf internal/permissionrules, so the config
// loader can store a loaded ruleset without importing this package. This
// package re-exports those types as aliases and owns the policy built on
// them: Match, Stricter, AskRules, GlobMatch, ResourceFor and the sub-agent
// inheritance ceiling.
//
// It has no dependency on the rolefile parser, config loader, agent loop, or
// tool surface, so those layers can all share one rule vocabulary without
// dragging the dependency graph along.
//
// The YAML shape (plan W5.1):
//
//	permissions:
//	  edit: { "*.md": allow, "*": deny }
//	  bash: { "git push*": ask, "git status*": allow, "git diff": allow_prefix }
//	  webfetch: deny
//
// A tool mapped to a bare allow/deny/ask effect matches every invocation of
// that tool (tool-name-only match); a resource map normally matches the call's
// resource string glob-style. Bash allow_prefix instead requires a non-empty
// literal command prefix and matches only one simple command. Rules keep their
// source order, and the LAST matching rule wins — the example denies every edit
// except *.md files.
package permissions

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/goatherdai/yaah/internal/commandgate"
	"github.com/goatherdai/yaah/internal/permissionrules"
	"github.com/goatherdai/yaah/internal/toolcontract"
)

// Effect, Rule and Rules alias the vocabulary types in the dependency-free
// leaf internal/permissionrules: the loaded config stores a Rules value, and
// the alias makes it the same type the policy functions below take, so every
// existing permissions.Rule / permissions.Rules reference keeps compiling
// unchanged.
type (
	Effect = permissionrules.Effect
	Rule   = permissionrules.Rule
	Rules  = permissionrules.Rules
)

// The effect vocabulary, re-exported from internal/permissionrules so every
// bare Allow / AllowPrefix / Deny / Ask inside this package and every
// permissions.Allow at a call site keeps compiling. What each value means is
// documented on the leaf's constants.
const (
	Allow       = permissionrules.Allow
	AllowPrefix = permissionrules.AllowPrefix
	Deny        = permissionrules.Deny
	Ask         = permissionrules.Ask
)

// Stricter returns the more restrictive of two effects, ordered
// Deny > Ask > Allow. The empty effect means "no constraint" and ranks as
// Allow, so Stricter("", Ask) is Ask and Stricter("", "") is Allow. AllowPrefix
// also ranks as Allow; Match normalizes a successful prefix match to
// Allow before authorization combines effects.
//
// It is the combinator behind the single authorization evaluator: a call's
// verdict is the stricter of its user-ruleset effect and the posture effect
// its class derives (the global `approval` posture for a dangerous call, the
// `mcp_approval` posture for an MCP-origin call). Expressing "a posture can be
// narrowed but never widened by a rule" as one comparison is what retires the
// per-origin branches: every origin now feeds the same ordering, so no stage
// can widen what another narrowed.
func Stricter(a, b Effect) Effect {
	switch {
	case a == Deny || b == Deny:
		return Deny
	case a == Ask || b == Ask:
		return Ask
	default:
		return Allow
	}
}

// Match returns the effect of the last rule matching this call. A matching
// allow_prefix rule returns Allow, never AllowPrefix, so callers see only the
// ordinary authorization vocabulary. The second return is false when no rule
// matches, which is not a verdict: the caller falls through to the configured
// approval posture.
func Match(rules Rules, tool, resource string) (Effect, bool) {
	var hit Effect
	found := false
	for _, rule := range rules {
		if rule.Tool != tool {
			continue
		}
		if rule.Effect == AllowPrefix {
			// Programmatically constructed invalid rules fail closed just like
			// invalid YAML: allow_prefix is meaningful only for a non-empty
			// bash command prefix. A successful strict match is an ordinary
			// Allow, so posture and last-match-wins semantics do not change.
			if tool != "bash" || rule.Resource == "" {
				continue
			}
			matched, ok := commandgate.MatchAllowPrefixLine(resource, rule.Resource)
			if !ok || !matched {
				continue
			}
			hit = Allow
			found = true
			continue
		}
		if rule.Resource != "" && !GlobMatch(rule.Resource, resource) {
			continue
		}
		hit = rule.Effect
		found = true
	}
	return hit, found
}

// AskRules returns the rules whose effect is Ask, in source order. It is
// what a loading surface needs to name the exact boundaries a headless run
// cannot honour: a sub-agent dispatch has no approval bridge, so an `ask`
// rule there is a boundary whose enforcement point does not exist (the
// dispatch denies it — see the role registry's load-time warning).
func AskRules(rules Rules) []Rule {
	var out []Rule
	for _, rule := range rules {
		if rule.Effect == Ask {
			out = append(out, rule)
		}
	}
	return out
}

// GlobMatch reports whether pattern matches value, anchored: the pattern
// must describe the whole value, not a substring. Patterns are
// workspace-relative globs using forward slashes; the value is normalized
// the same way so Windows backslash paths match. Commands match the same
// way, so `git status*` admits `git status -s` and refuses `echo git status`.
//
// Exported because it is the whole glob vocabulary the `permissions:`
// ruleset uses: the blocking shell guard's per-role `allow_commands`
// allowlist (internal/supervision) compiles its patterns with this
// same matcher, so an allowlist entry and a permission resource glob
// behave identically.
//
// Both `*` and `**` cross directory separators and `?` matches any single
// character — broader than a shell glob or gitignore pattern, where `*`
// stays within one path segment. That breadth is what makes the plan's
// example behave as written: `"*.md": allow` followed by `"*": deny`
// allows any markdown file anywhere and denies the rest, and a command
// glob like `git push*` prefixes the whole command. Escaping is not
// supported; an invalid pattern (unbalanced bracket) matches nothing: a
// rule that cannot be interpreted must not widen what its author wrote.
func GlobMatch(pattern, value string) bool {
	re, err := globRegexp(NormalizeGlobValue(pattern))
	if err != nil {
		return false
	}
	return re.MatchString(NormalizeGlobValue(value))
}

// GlobRegexp returns the anchored regular expression GlobMatch compiles from
// pattern — "^", the glob vocabulary translated, "$" — so a caller that needs
// the expression rather than one verdict can match many values itself.
//
// The blocking shell guard's plan (internal/supervision) is that
// caller: it expresses "this command matches the allowlist" as one field atom
// over this expression. Deriving it here keeps one translation of the pattern
// language, so an allowlist glob and a permission resource glob can never
// drift apart. An invalid pattern (unbalanced bracket) is an error and admits
// nothing, the same refusal GlobMatch makes.
func GlobRegexp(pattern string) (string, error) {
	re, err := globRegexp(NormalizeGlobValue(pattern))
	if err != nil {
		return "", err
	}
	return re.String(), nil
}

// NormalizeGlobValue returns a pattern or a value in the one form globs are
// compared in: backslashes become forward slashes, so Windows paths and
// commands match a pattern written with forward slashes. GlobMatch normalizes
// both sides; a caller that compiles with GlobRegexp must normalize the value
// it tests with this too, or the two disagree on Windows input.
func NormalizeGlobValue(s string) string {
	return strings.ReplaceAll(s, "\\", "/")
}

// globRegexp compiles a resource glob into an anchored regexp. Only the
// metacharacters the glob vocabulary defines are interpreted; everything
// else — including regex metacharacters — is literal.
func globRegexp(pattern string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(pattern[i])))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// shellTools take a command string as their permission resource.
var shellTools = map[string]bool{
	"bash":       true,
	"powershell": true,
}

// resourceKeys are the argument names a non-shell tool's target can
// arrive under, in probe order: the file-mutating tools carry
// "filePath" (write/edit/append/delete/patch), the move-family tools
// (move/copy/bulk/replace/mkdir/rmdir) carry "path" and a destination
// "to", and webfetch carries "url". A rule matches against the first
// non-empty value, so e.g. `move: { "docs/*": deny }` and
// `webfetch: { "*evil*": deny }` do exactly what they read like.
var resourceKeys = []string{"filePath", "path", "to", "url"}

// ResourceFor extracts the string a permission rule matches against for
// this call: the shell command for shell tools, the first non-empty
// target argument (filePath/path/to/url) for everything else, and ""
// (tool-name-only matching) when none is present. Unparseable JSON
// yields "" — an unparseable call cannot be shown to match a narrowing
// glob, so only name-only rules catch it.
func ResourceFor(tool, argsJSON string) string {
	if shellTools[tool] {
		var shell struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &shell); err != nil {
			return ""
		}
		return shell.Command
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &payload); err != nil {
		return ""
	}
	for _, key := range resourceKeys {
		if v, ok := payload[key].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// MutatingFileTools returns the tools whose calls mutate the file tree:
// the write/edit family, the move/copy family, and the bulk/patch/replace
// forms. It is the set the delegate-inheritance ceiling (parity W5.7)
// propagates: a deny rule on one of these binds every sub-agent dispatch.
// Shell tools are deliberately absent — inheriting broad shell denies
// breaks sub-agents in confusing ways (the Kilo #11523 lesson): a
// sub-agent that cannot run git cannot do its job, and the failure shows
// up as a baffling tool error one level removed from the rule that caused
// it. Shell restriction stays the parent's job (the mode axis and the
// supervision guard already act there).
//
// The set is derived from the capability table's MutatesFiles flag
// (toolcontract.Policy), not a second list.
func MutatingFileTools() map[string]bool {
	out := make(map[string]bool)
	for name, p := range toolcontract.Policies() {
		if p.MutatesFiles {
			out[name] = true
		}
	}
	return out
}

// IsMutatingFileTool reports whether name is declared in the capability table
// as mutating the file tree.
func IsMutatingFileTool(name string) bool {
	p, ok := toolcontract.PolicyFor(name)
	return ok && p.MutatesFiles
}

// InheritedCeiling filters a ruleset down to what sub-agent dispatches
// inherit (parity W5.7): deny rules on mutating file tools, nothing else.
// ask rules cannot propagate (a sub-agent has no one to ask), allow rules
// must not (a ceiling only narrows), and everything outside the mutating
// set stays the parent's own gate.
func InheritedCeiling(rules Rules) Rules {
	var out Rules
	for _, rule := range rules {
		if rule.Effect == Deny && IsMutatingFileTool(rule.Tool) {
			out = append(out, rule)
		}
	}
	return out
}

// inheritedKey is the context key the parent loop's dispatch uses to hand
// its inherited ceiling to the sub-agent runner. It lives here — a leaf
// package both sides already import — because the agent and runner
// packages cannot import each other.
type inheritedKey struct{}

// WithInherited returns a context carrying the inherited ceiling for a
// sub-agent dispatch. Nil or empty rules inherit nothing (the zero-value
// read below) — behavior is exactly the pre-W5.7 dispatch.
func WithInherited(ctx context.Context, rules Rules) context.Context {
	return context.WithValue(ctx, inheritedKey{}, rules)
}

// Inherited extracts the ceiling a parent dispatch carried. Nil when the
// context carries none.
func Inherited(ctx context.Context) Rules {
	rules, _ := ctx.Value(inheritedKey{}).(Rules)
	return rules
}
