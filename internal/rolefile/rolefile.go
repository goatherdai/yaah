// Package rolefile is the single parser/marshaler for sub-agent role
// files (markdown with YAML frontmatter). Both the role registry
// (internal/agent/subagent) and the role tool (internal/tools) consume
// it, so the read and write paths cannot drift apart — a drift that
// once silently dropped the response contract on edit (review B3).
// It is a leaf package: no yaah imports.
package rolefile

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/goatherdai/yaah/internal/permissions"
	"gopkg.in/yaml.v3"
)

// ContractField names a field in a sub-agent's response contract and
// optionally classifies it as evidence (raw tool output, verifiable) or
// interpretation (model synthesis, may need verification).
type ContractField struct {
	Name string `yaml:"name"`
	Kind string `yaml:"kind"` // "evidence" or "interpretation"; empty = interpretation
}

// UnmarshalYAML accepts both string and map forms so existing role YAMLs
// remain valid:
//   - "fieldname"            → ContractField{Name: "fieldname"}
//   - {name: field, kind: e} → ContractField{Name: "field", Kind: "e"}
func (f *ContractField) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		f.Name = value.Value
		return nil
	case yaml.MappingNode:
		type raw ContractField
		return value.Decode((*raw)(f))
	default:
		return fmt.Errorf("contract field must be a string or map, got %v", value.Tag)
	}
}

// ContractDef describes the structured output block a sub-agent must
// append to its response so the main agent can extract data reliably.
type ContractDef struct {
	Heading string          `yaml:"heading"`
	Fields  []ContractField `yaml:"fields"`
}

// Frontmatter is the full YAML frontmatter of a role file. It must stay
// field-for-field complete: any role field missing here is silently
// dropped when a role file is rewritten.
type Frontmatter struct {
	Name        string      `yaml:"name"`
	Description string      `yaml:"description"`
	Specialty   string      `yaml:"specialty"`
	Contract    ContractDef `yaml:"contract,omitempty"`
	Tools       []string    `yaml:"tools"`
	// Output selects the dispatch output contract: "report" returns the
	// sub-agent's text directly (isolated-report or shared lane), "proposal"
	// seals an isolated worktree delta for the orchestrator to settle. Empty
	// means proposal — the historical behavior.
	Output string `yaml:"output,omitempty"`
	// Mode selects the agent capability (yaah-21uk D1): "primary" is
	// orchestrator-eligible, "subagent" is delegate-only, "all" is both.
	// Empty means "all" — files are orchestrator-capable unless marked
	// otherwise (parity W3); the registry normalizes on load.
	// Schema only: the registry normalizes on load; nothing here filters
	// dispatch behavior.
	Mode          string `yaml:"mode,omitempty"`
	MaxLoopCycles int    `yaml:"max_iterations"`
	MinLoopCycles int    `yaml:"min_iterations"` // budget floor; 0 = none
	MaxToolTurns  int    `yaml:"max_turns"`
	MinToolTurns  int    `yaml:"min_turns"` // budget floor; 0 = none
	JSONMode      bool   `yaml:"json_mode"`
	Timeout       int    `yaml:"timeout"` // seconds; 0 = no timeout

	// System selects how the body enters the session system prompt
	// (parity W2): empty layers it after the embedded identity as
	// persona guidance (the historical behavior); "replace" swaps the
	// body in for the embedded identity — environment, project
	// instructions, memory, skills, and session directives still layer
	// after it. Schema only: the registry normalizes the value and
	// warns on anything but "replace".
	System string `yaml:"system,omitempty"`

	// Provider and Model carry per-role routing (parity W1, un-parking
	// yaah-21uk.15): the registry maps them into RoleDef for every role
	// — a persona's session routes through the persona's provider/model
	// when set, falling back to agents.default; a dispatch role routes
	// call > config role entry > role file > parent session model >
	// config default. Previously config-only (yaah-21uk.8) with a
	// warning; the keys keep omitempty so files without them marshal
	// exactly as before.
	Provider string `yaml:"provider,omitempty"`
	Model    string `yaml:"model,omitempty"`

	// Permissions is the role's permission ruleset (parity W5): ordered
	// per-tool allow/allow_prefix/deny/ask rules, evaluated last-match-wins.
	// Resources are globs except for bash allow_prefix literal command
	// prefixes. The deny rules refine within the role's tool belt
	// (they can never re-enable a tool the belt or the mode axis withholds);
	// ask rules route through the session's approval pipeline. Parsed and
	// validated by the permissions package; an unknown effect fails the
	// file's parse. The key keeps omitempty so files without it marshal
	// exactly as before.
	Permissions permissions.Rules `yaml:"permissions,omitempty"`

	// AllowCommands is the role's shell-command allowlist for the
	// blocking sub-agent guard: patterns matched in full against the raw
	// command line, `*`/`?` globs (`git status*` admits `git status -s`).
	// Nil inherits the global default
	// (agents.default.supervisor.rules.destructive_guard.allow_commands);
	// an explicit empty list denies every shell call. The key keeps
	// omitempty so files without it marshal exactly as before.
	AllowCommands []string `yaml:"allow_commands,omitempty"`

	// Headless declares what a headless run does with this role's `ask`
	// permission rules. A sub-agent dispatch installs no approval
	// middleware — nobody is attached to the run — so an `ask` rule is
	// enforced as a denial there (parity: Kilo's headless agents deny
	// sub-agent asks). "deny" is the only value and states that the
	// denial is the intent; declaring it silences the load-time warning
	// that a subagent-capable role with `ask` rules raises (see
	// agent/subagent.roleDefFrom). Empty is the historical default.
	Headless string `yaml:"headless,omitempty"`

	// Temperature and TopP are per-role sampling overrides passed
	// through to the provider request (parity W1.4). Pointers keep
	// "unset" distinct from an explicit 0 — the most common determinism
	// setting; nil omits the field, so files without the keys marshal
	// exactly as before.
	Temperature *float64 `yaml:"temperature,omitempty"`
	TopP        *float64 `yaml:"top_p,omitempty"`

	// extra holds frontmatter keys this struct does not model, in source
	// order. They are preserved through Parse→Marshal so editing a role does
	// not silently drop provider/project extensions.
	extra []extraField
	// order records every top-level key in source order, so rewrites do not
	// move extensions relative to modeled fields.
	order []string
}

type extraField struct {
	key   yaml.Node
	value yaml.Node
}

var knownFrontmatterKeys = func() map[string]bool {
	keys := make(map[string]bool)
	t := reflect.TypeOf(Frontmatter{})
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("yaml")
		if tag == "" {
			continue
		}
		keys[strings.Split(tag, ",")[0]] = true
	}
	return keys
}()

// cloneNode returns a deep copy with aliases inlined and anchors cleared.
// Cycles (a self-referential anchor) collapse to null. A shallow alias copy
// would share the target's Content slice and could create a cyclic node graph
// the YAML emitter never finishes.
func cloneNode(src *yaml.Node, stack map[*yaml.Node]bool) yaml.Node {
	if src == nil {
		return yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	}
	if src.Kind == yaml.AliasNode && src.Alias != nil {
		if stack[src.Alias] {
			return yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
		}
		stack[src.Alias] = true
		expanded := cloneNode(src.Alias, stack)
		stack[src.Alias] = false
		expanded.Anchor = ""
		return expanded
	}
	out := *src
	out.Anchor = ""
	out.Alias = nil
	out.Content = make([]*yaml.Node, len(src.Content))
	stack[src] = true
	for i, child := range src.Content {
		copied := cloneNode(child, stack)
		out.Content[i] = &copied
	}
	stack[src] = false
	return out
}

// UnmarshalYAML decodes the modeled fields, records the source key order, and
// stashes every other key with its original key/value nodes. It deliberately
// decodes through an alias type so this method is not re-entered for the
// known fields.
func (f *Frontmatter) UnmarshalYAML(value *yaml.Node) error {
	type plain Frontmatter
	var p plain
	if err := value.Decode(&p); err != nil {
		return err
	}
	*f = Frontmatter(p)
	if value.Kind != yaml.MappingNode {
		return nil
	}
	seen := make(map[string]bool)
	for i := 0; i+1 < len(value.Content); i += 2 {
		keyNode := value.Content[i]
		if keyNode.Kind != yaml.ScalarNode {
			return fmt.Errorf("role frontmatter keys must be scalar strings")
		}
		name := keyNode.Value
		if seen[name] {
			// Duplicate keys are invalid YAML; keep the first so a rewrite
			// does not emit an invalid mapping.
			continue
		}
		seen[name] = true
		f.order = append(f.order, name)
		if knownFrontmatterKeys[name] {
			continue
		}
		val := cloneNode(value.Content[i+1], make(map[*yaml.Node]bool))
		f.extra = append(f.extra, extraField{key: *keyNode, value: val})
	}
	return nil
}

// Parse splits role file content into its YAML frontmatter and markdown
// body. The content must start with a "---" fence; the frontmatter is
// unmarshaled into a Frontmatter and the trimmed remainder is returned
// as the body.
func Parse(content string) (Frontmatter, string, error) {
	var fm Frontmatter
	content = strings.TrimSpace(content)
	if !strings.HasPrefix(content, "---") {
		return fm, "", fmt.Errorf("role file must start with YAML frontmatter (---)")
	}
	rest := content[3:]
	closingLen := 4
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		idx = strings.Index(rest, "\r\n---")
		closingLen = 5
	}
	if idx < 0 {
		return fm, "", fmt.Errorf("role file has unterminated YAML frontmatter (missing closing ---)")
	}
	yamlBlock := rest[:idx]
	body := strings.TrimSpace(rest[idx+closingLen:])

	if err := yaml.Unmarshal([]byte(yamlBlock), &fm); err != nil {
		return fm, "", fmt.Errorf("invalid YAML frontmatter: %w", err)
	}
	return fm, body, nil
}

// Marshal serializes frontmatter plus body back into the role file
// format (--- fences around YAML, blank line before the body). An empty
// body produces a frontmatter-only file.
// Marshal serializes frontmatter plus body back into the role file
// format (--- fences around YAML, blank line before the body). An empty
// body produces a frontmatter-only file.
func Marshal(fm Frontmatter, body string) (string, error) {
	type plain Frontmatter
	knownBytes, err := yaml.Marshal((*plain)(&fm))
	if err != nil {
		return "", err
	}
	var knownDoc yaml.Node
	if err := yaml.Unmarshal(knownBytes, &knownDoc); err != nil {
		return "", err
	}
	if len(knownDoc.Content) == 0 || knownDoc.Content[0].Kind != yaml.MappingNode {
		return "", fmt.Errorf("marshal role frontmatter: unexpected YAML shape")
	}
	knownMap := knownDoc.Content[0]
	knownValues := make(map[string]*yaml.Node, len(knownMap.Content)/2)
	for i := 0; i+1 < len(knownMap.Content); i += 2 {
		knownValues[knownMap.Content[i].Value] = knownMap.Content[i+1]
	}
	extraByKey := make(map[string]extraField, len(fm.extra))
	for _, extra := range fm.extra {
		extraByKey[extra.key.Value] = extra
	}

	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	used := make(map[string]bool)
	appendKey := func(name string) {
		if used[name] {
			return
		}
		if value, ok := knownValues[name]; ok {
			out.Content = append(out.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name},
				value)
			used[name] = true
			return
		}
		if extra, ok := extraByKey[name]; ok {
			key := extra.key
			value := extra.value
			out.Content = append(out.Content, &key, &value)
			used[name] = true
		}
	}
	for _, name := range fm.order {
		appendKey(name)
	}
	for i := 0; i+1 < len(knownMap.Content); i += 2 {
		appendKey(knownMap.Content[i].Value)
	}
	for _, extra := range fm.extra {
		appendKey(extra.key.Value)
	}

	fmBytes, err := yaml.Marshal(out)
	if err != nil {
		return "", err
	}
	fmText := strings.TrimRight(string(fmBytes), "\n")
	if strings.TrimSpace(body) == "" {
		return fmt.Sprintf("---\n%s\n---\n", fmText), nil
	}
	body = strings.TrimSpace(body)
	return fmt.Sprintf("---\n%s\n---\n\n%s\n", fmText, body), nil
}
