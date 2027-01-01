// Package permissionrules is the permission-rule vocabulary leaf: the Effect
// type, the Rule record, the ordered Rules list, and their YAML decoding
// (parity W5.1). It is pure data plus decoding — the rule order the
// last-match-wins rule depends on, the effect vocabulary, and the scope
// validation an allow_prefix rule must pass at parse time.
//
// It exists so the loaded config can store a ruleset without importing the
// policy package. internal/permissions owns the policy built on these types
// (Match, Stricter, AskRules, glob matching, resource extraction and the
// sub-agent inheritance ceiling) and re-exports the types as aliases, so
// every existing permissions.Rule / permissions.Rules / permissions.Allow
// reference keeps compiling.
//
// The package imports only the standard library's fmt and
// gopkg.in/yaml.v3: it is a leaf, and a leaf gaining an internal import is a
// layering change, not a local convenience.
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
package permissionrules

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Effect is what a matching rule does to a tool call.
type Effect string

const (
	// Allow lets the call proceed (still subject to the mode-axis floor:
	// a withheld tool is never re-enabled, and a dangerous call's global
	// approval posture still applies).
	Allow Effect = "allow"
	// AllowPrefix is a bash-only resource effect that compiles to Allow when
	// commandgate.MatchAllowPrefixLine accepts the complete call. Unlike Allow,
	// its resource is a literal shell-word prefix, not a raw-string glob.
	AllowPrefix Effect = "allow_prefix"
	// Deny strips the call before dispatch; the user cannot approve past it.
	Deny Effect = "deny"
	// Ask routes the call through the approval pipeline: the surface's
	// approve bridge prompts, and a refusal becomes a synthesized denial.
	Ask Effect = "ask"
)

// Rule is one permission rule: an effect applied to calls of one tool whose
// resource matches a glob, or a literal command prefix for bash AllowPrefix.
// An empty Resource matches every invocation of the tool for ordinary effects
// (tool-name-only); AllowPrefix rejects an empty resource at parse time.
type Rule struct {
	Tool     string `json:"tool"`
	Resource string `json:"resource,omitempty"`
	Effect   Effect `json:"effect"`
}

// Rules is an ordered rule list, evaluated last-match-wins. The order is
// the YAML source order within one document; composition (global config
// rules then persona rules) appends so the later — persona — rules win on
// overlap, the opencode semantics the plan pins.
type Rules []Rule

// UnmarshalYAML decodes the permission map preserving source order.
//
// Each key is a tool name; its value is either a bare allow/deny/ask effect
// (every call of that tool) or a mapping of resource → effect. Resources are
// globs except for bash allow_prefix literal prefixes. A plain Go map would
// lose the order the last-match-wins rule depends on, so the node tree is
// walked directly.
func (r *Rules) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("permissions must be a mapping of tool names, got %v", value.Tag)
	}
	var out Rules
	for i := 0; i+1 < len(value.Content); i += 2 {
		key, val := value.Content[i], value.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			return fmt.Errorf("permissions keys must be tool names, got %v", key.Tag)
		}
		switch val.Kind {
		case yaml.ScalarNode:
			effect, err := parseEffect(val.Value)
			if err != nil {
				return fmt.Errorf("permissions.%s: %w", key.Value, err)
			}
			if err := validateRuleScope(key.Value, "", effect); err != nil {
				return fmt.Errorf("permissions.%s: %w", key.Value, err)
			}
			out = append(out, Rule{Tool: key.Value, Effect: effect})
		case yaml.MappingNode:
			for j := 0; j+1 < len(val.Content); j += 2 {
				res, effNode := val.Content[j], val.Content[j+1]
				if res.Kind != yaml.ScalarNode || effNode.Kind != yaml.ScalarNode {
					return fmt.Errorf("permissions.%s: entries must be resource: effect pairs", key.Value)
				}
				effect, err := parseEffect(effNode.Value)
				if err != nil {
					return fmt.Errorf("permissions.%s.%s: %w", key.Value, res.Value, err)
				}
				if err := validateRuleScope(key.Value, res.Value, effect); err != nil {
					return fmt.Errorf("permissions.%s.%s: %w", key.Value, res.Value, err)
				}
				out = append(out, Rule{Tool: key.Value, Resource: res.Value, Effect: effect})
			}
		default:
			return fmt.Errorf("permissions.%s: expected an effect or a resource map, got %v", key.Value, val.Tag)
		}
	}
	*r = out
	return nil
}

// MarshalYAML renders rules back into the map form the parser reads, so a
// role-file rewrite emits the compact shape rather than a rule array.
// Lossless for parsed input: source order is preserved.
func (r Rules) MarshalYAML() (any, error) {
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	// Group consecutive same-tool rules to reconstruct the per-tool maps;
	// grouping by first occurrence keeps source order stable.
	order := make([]string, 0, len(r))
	byTool := make(map[string][]Rule, len(r))
	for _, rule := range r {
		if _, seen := byTool[rule.Tool]; !seen {
			order = append(order, rule.Tool)
		}
		byTool[rule.Tool] = append(byTool[rule.Tool], rule)
	}
	for _, tool := range order {
		rules := byTool[tool]
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: tool}
		if len(rules) == 1 && rules[0].Resource == "" {
			out.Content = append(out.Content, key,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: string(rules[0].Effect)})
			continue
		}
		val := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, rule := range rules {
			val.Content = append(val.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: rule.Resource},
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: string(rule.Effect)})
		}
		out.Content = append(out.Content, key, val)
	}
	return out, nil
}

// validateRuleScope rejects an allow_prefix rule whose shape could never
// match safely. Ordinary effects keep their existing tool and resource scope.
func validateRuleScope(tool, resource string, effect Effect) error {
	if effect != AllowPrefix {
		return nil
	}
	if tool != "bash" {
		return fmt.Errorf("allow_prefix is supported only for bash, not %s", tool)
	}
	if resource == "" {
		return fmt.Errorf("allow_prefix requires a non-empty command prefix")
	}
	return nil
}

// parseEffect validates the effect vocabulary. An unknown value is an
// error, not a fallback: defaulting a typo to allow would widen what the
// file meant to narrow, and defaulting it to deny would silently break
// every rule after a rename. The failure is loud at load.
func parseEffect(v string) (Effect, error) {
	switch Effect(v) {
	case Allow, AllowPrefix, Deny, Ask:
		return Effect(v), nil
	default:
		return "", fmt.Errorf("unknown effect %q (want allow, allow_prefix, deny, or ask)", v)
	}
}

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
