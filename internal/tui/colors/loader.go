package colors

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// hexColorRe matches a canonical #RRGGBB colour. The loader rejects every
// other spelling: colors.bgColor and tcell.GetColor both degrade a malformed
// hex to tcell.ColorDefault silently, so an unchecked typo would paint the
// terminal's own background instead of the colour the user asked for — the
// silent-degradation class this loader exists to close. A hard error at load
// is the point.
var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// yamlNullTag is the resolved tag of a YAML null — an empty value (`heading:`),
// or a value that is really a comment (`heading: #00ffff`), or an explicit
// `~`/`null`.
const yamlNullTag = "!!null"

// themeFile is the YAML decode target for a ~/.yaah/themes/<name>.yml file.
//
// Every colour-bearing field decodes to a yaml.Node rather than to a string or
// a *string, because only the raw node separates the three states the merge
// depends on:
//
//   - the key is ABSENT — the zero node (Kind 0), so the base template's value
//     survives untouched;
//   - the key is PRESENT and NULL — a scalar node tagged !!null, which is
//     always a mistake and is rejected (see nullValueError);
//   - the key is PRESENT with a value — a scalar node whose text is the
//     override, deliberately including the empty string that the two
//     background keys document as a sentinel.
//
// A *string cannot express the middle state: yaml.v3 decodes a null node into a
// nil pointer, making `heading: #00ffff` — the natural unquoted spelling of a
// hex colour, where the # starts a comment — indistinguishable from an omitted
// key, so the default would survive SILENTLY. A type with an UnmarshalYAML
// method cannot express it either: yaml.v3 short-circuits null nodes before it
// consults the unmarshaler, so the method never runs. Only the node carries the
// tag. The maps and the md_heading list are nodes for the same reason: a null
// `tool_colors:`/`role_colors:`/`md_heading:` is a present-but-empty key, not an
// omission, and every entry inside them can be null on its own.
//
// The struct is deliberately separate from Theme: Theme carries no yaml tags,
// so a decode straight onto it would accept arbitrary key spellings, and a typo
// would be dropped by yaml.v3 without a word. KnownFields on this struct makes
// every unknown key a hard error instead, node-typed fields included.
type themeFile struct {
	Heading   yaml.Node `yaml:"heading"`
	Detail    yaml.Node `yaml:"detail"`
	Secondary yaml.Node `yaml:"secondary"`
	Dim       yaml.Node `yaml:"dim"`

	User   yaml.Node `yaml:"user"`
	System yaml.Node `yaml:"system"`
	Error  yaml.Node `yaml:"error"`

	Connected yaml.Node `yaml:"connected"`

	ConversationBg yaml.Node `yaml:"conversation_bg"`
	SurroundBg     yaml.Node `yaml:"surround_bg"`
	ConversationFg yaml.Node `yaml:"conversation_fg"`
	SurroundFg     yaml.Node `yaml:"surround_fg"`

	// Desktop surfaces — authorable so a theme file can set the desktop's
	// derived surfaces directly. Unlike the two background keys above they
	// carry NO empty-string sentinel: empty means "derive at the desktop
	// layer" only when the key is OMITTED, and an explicit "" is rejected
	// like any other non-sentinel key.
	SurroundPane        yaml.Node `yaml:"surround_pane"`
	PaneHeader          yaml.Node `yaml:"pane_header"`
	SurroundPanel       yaml.Node `yaml:"surround_panel"`
	ConversationSurface yaml.Node `yaml:"conversation_surface"`
	ConversationInset   yaml.Node `yaml:"conversation_inset"`
	Selection           yaml.Node `yaml:"selection"`
	StatusSuccess       yaml.Node `yaml:"status_success"`
	StatusDanger        yaml.Node `yaml:"status_danger"`
	StatusInfo          yaml.Node `yaml:"status_info"`
	StatusWarning       yaml.Node `yaml:"status_warning"`

	WatchFire yaml.Node `yaml:"watch_fire"`

	MCPTool    yaml.Node `yaml:"mcp_tool"`
	Reasoning  yaml.Node `yaml:"reasoning"`
	ToolDetail yaml.Node `yaml:"tool_detail"`

	InputBorder        yaml.Node `yaml:"input_border"`
	InfoPaneBorder     yaml.Node `yaml:"info_pane_border"`
	TasksPaneBorder    yaml.Node `yaml:"tasks_pane_border"`
	SubAgentsBorder    yaml.Node `yaml:"subagents_border"`
	WorkflowPaneBorder yaml.Node `yaml:"workflow_pane_border"`
	ConversationBorder yaml.Node `yaml:"conversation_border"`

	ToolColors yaml.Node `yaml:"tool_colors"`
	RoleColors yaml.Node `yaml:"role_colors"`

	MDHeading yaml.Node `yaml:"md_heading"`
	MDLink    yaml.Node `yaml:"md_link"`
	MDCodeFG  yaml.Node `yaml:"md_code_fg"`
	MDQuoteFG yaml.Node `yaml:"md_quote_fg"`
	MDHr      yaml.Node `yaml:"md_hr"`
}

// Load reads a single theme YAML file and merges it onto the default dark
// template. An omitted key keeps the template's value; an explicit string —
// including the empty string — overrides it. Every colour is validated as
// #RRGGBB before it is accepted (the empty string is accepted only for the two
// background sentinels). A key that is present but empty or null is rejected
// rather than treated as omitted, and unknown keys and malformed input are hard
// errors. NO_COLOR is honoured, matching DetectTheme, so a theme selected from a
// file obeys the same opt-out as one detected from the environment.
func Load(path string) (Theme, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Theme{}, fmt.Errorf("theme: read %s: %w", path, err)
	}
	th, err := decode(data, path)
	if err != nil {
		return Theme{}, err
	}
	return applyEnv(th), nil
}

// FromName resolves a theme selection (from config) to a loaded Theme.
//
// The empty string and the builtin names "default", "dark" and "light"
// (case-insensitive) return the builtin themes; builtin names take precedence
// over files of the same name. Anything else is treated as a flat file base name under dir —
// <dir>/<name>.yml, or <dir>/<name> when it already has an extension. Only the
// base name is used, so a name cannot escape dir. A missing or unreadable file
// is an error, never a silent fall-back to dark: a configured theme that does
// not load is a misconfiguration the user must see.
func FromName(name, dir string) (Theme, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "default", "dark":
		return applyEnv(NewDarkTheme()), nil
	case "light":
		return applyEnv(NewLightTheme()), nil
	}
	file := filepath.Base(name)
	if filepath.Ext(file) == "" {
		file += ".yml"
	}
	return Load(filepath.Join(dir, file))
}

// decode parses one theme document onto the dark template. source names the
// file in errors.
func decode(data []byte, source string) (Theme, error) {
	var tf themeFile
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&tf); err != nil {
		// An empty file (or one holding only comments) decodes to EOF with no
		// document: treat it as "no overrides" and keep the template rather
		// than failing on a file the user may have just created.
		if errors.Is(err, io.EOF) {
			return NewDarkTheme(), nil
		}
		return Theme{}, fmt.Errorf("theme %s: %w", source, err)
	}
	// A theme file is ONE document. A second `---` document is a hard error,
	// not a silent ignore — the same silent-degradation class as an unknown
	// key, a null colour, or a malformed hex value.
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return Theme{}, fmt.Errorf("theme %s: %w", source, err)
		}
		return Theme{}, fmt.Errorf("theme %s: a theme file holds one YAML document; remove the extra --- document", source)
	}
	return mergeInto(NewDarkTheme(), &tf, source)
}

// mergeInto applies the decoded overrides onto base and validates every colour.
// Maps merge entry-by-entry, so a user can add or override individual tool and
// role colours but cannot delete one (documented).
func mergeInto(base Theme, tf *themeFile, source string) (Theme, error) {
	scalars := []struct {
		key  string
		node yaml.Node
		dst  *string
	}{
		{"heading", tf.Heading, &base.Heading},
		{"detail", tf.Detail, &base.Detail},
		{"secondary", tf.Secondary, &base.Secondary},
		{"dim", tf.Dim, &base.Dim},
		{"user", tf.User, &base.User},
		{"system", tf.System, &base.System},
		{"error", tf.Error, &base.Error},
		{"connected", tf.Connected, &base.Connected},
		{"conversation_bg", tf.ConversationBg, &base.ConversationBg},
		{"surround_bg", tf.SurroundBg, &base.SurroundBg},
		{"conversation_fg", tf.ConversationFg, &base.ConversationFg},
		{"surround_fg", tf.SurroundFg, &base.SurroundFg},
		{"surround_pane", tf.SurroundPane, &base.SurroundPane},
		{"pane_header", tf.PaneHeader, &base.PaneHeader},
		{"surround_panel", tf.SurroundPanel, &base.SurroundPanel},
		{"conversation_surface", tf.ConversationSurface, &base.ConversationSurface},
		{"conversation_inset", tf.ConversationInset, &base.ConversationInset},
		{"selection", tf.Selection, &base.Selection},
		{"status_success", tf.StatusSuccess, &base.StatusSuccess},
		{"status_danger", tf.StatusDanger, &base.StatusDanger},
		{"status_info", tf.StatusInfo, &base.StatusInfo},
		{"status_warning", tf.StatusWarning, &base.StatusWarning},
		{"watch_fire", tf.WatchFire, &base.WatchFire},
		{"mcp_tool", tf.MCPTool, &base.MCPTool},
		{"reasoning", tf.Reasoning, &base.Reasoning},
		{"tool_detail", tf.ToolDetail, &base.ToolDetail},
		{"input_border", tf.InputBorder, &base.InputBorder},
		{"info_pane_border", tf.InfoPaneBorder, &base.InfoPaneBorder},
		{"tasks_pane_border", tf.TasksPaneBorder, &base.TasksPaneBorder},
		{"subagents_border", tf.SubAgentsBorder, &base.SubAgentsBorder},
		{"workflow_pane_border", tf.WorkflowPaneBorder, &base.WorkflowPaneBorder},
		{"conversation_border", tf.ConversationBorder, &base.ConversationBorder},
		{"md_link", tf.MDLink, &base.MDLink},
		{"md_code_fg", tf.MDCodeFG, &base.MDCodeFG},
		{"md_quote_fg", tf.MDQuoteFG, &base.MDQuoteFG},
		{"md_hr", tf.MDHr, &base.MDHr},
	}
	for _, s := range scalars {
		val, present, err := scalarOverride(source, s.key, s.node)
		if err != nil {
			return Theme{}, err
		}
		if !present {
			continue
		}
		if err := checkHex(source, s.key, val); err != nil {
			return Theme{}, err
		}
		*s.dst = val
	}

	toolColors, err := colorMap(source, "tool_colors", tf.ToolColors)
	if err != nil {
		return Theme{}, err
	}
	for k, v := range toolColors {
		if err := checkHex(source, "tool_colors."+k, v); err != nil {
			return Theme{}, err
		}
		base.ToolColors[k] = v
	}

	roleColors, err := colorMap(source, "role_colors", tf.RoleColors)
	if err != nil {
		return Theme{}, err
	}
	for k, v := range roleColors {
		if err := checkHex(source, "role_colors."+k, v); err != nil {
			return Theme{}, err
		}
		base.RoleColors[k] = v
	}

	mdHeading, err := colorList(source, "md_heading", tf.MDHeading)
	if err != nil {
		return Theme{}, err
	}
	if mdHeading != nil {
		if len(mdHeading) != len(base.MDHeading) {
			return Theme{}, fmt.Errorf(
				"theme %s: md_heading must have exactly %d entries, got %d",
				source, len(base.MDHeading), len(mdHeading))
		}
		for i, v := range mdHeading {
			if err := checkHex(source, fmt.Sprintf("md_heading[%d]", i), v); err != nil {
				return Theme{}, err
			}
			base.MDHeading[i] = v
		}
	}

	return base, nil
}

// scalarOverride extracts the value a colour key carries. present is false for
// a key the document omits, in which case the caller keeps the base template's
// value; a key that is present but null is an error, never an omission.
func scalarOverride(source, key string, n yaml.Node) (val string, present bool, err error) {
	if n.Kind == 0 {
		// The zero node: yaml.v3 never touched this field, so the key is absent.
		return "", false, nil
	}
	if n.ShortTag() == yamlNullTag {
		return "", false, nullValueError(source, key)
	}
	if n.Kind != yaml.ScalarNode {
		return "", false, fmt.Errorf(
			"theme %s: %s must be a single #RRGGBB value, not a %s",
			source, key, nodeKindName(n.Kind))
	}
	return n.Value, true, nil
}

// colorMap decodes one colour map. A nil map means the key is absent; a null or
// non-mapping value is an error, and so is a null entry inside the mapping.
func colorMap(source, key string, n yaml.Node) (map[string]string, error) {
	if n.Kind == 0 {
		return nil, nil
	}
	if n.ShortTag() == yamlNullTag {
		return nil, nullValueError(source, key)
	}
	if n.Kind != yaml.MappingNode {
		return nil, fmt.Errorf(
			"theme %s: %s must be a mapping of name: \"#RRGGBB\", not a %s",
			source, key, nodeKindName(n.Kind))
	}
	out := make(map[string]string, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		name := n.Content[i].Value
		val, _, err := scalarOverride(source, key+"."+name, *n.Content[i+1])
		if err != nil {
			return nil, err
		}
		out[name] = val
	}
	return out, nil
}

// colorList decodes a colour list (md_heading). A nil slice means the key is
// absent; a null or non-sequence value is an error, and so is a null element.
func colorList(source, key string, n yaml.Node) ([]string, error) {
	if n.Kind == 0 {
		return nil, nil
	}
	if n.ShortTag() == yamlNullTag {
		return nil, nullValueError(source, key)
	}
	if n.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf(
			"theme %s: %s must be a list of #RRGGBB values, not a %s",
			source, key, nodeKindName(n.Kind))
	}
	out := make([]string, 0, len(n.Content))
	for i := range n.Content {
		val, _, err := scalarOverride(source, fmt.Sprintf("%s[%d]", key, i), *n.Content[i])
		if err != nil {
			return nil, err
		}
		out = append(out, val)
	}
	return out, nil
}

// nullValueError reports a colour key that is present but parses as null: an
// empty value, an explicit `~`/`null`, or the natural unquoted
// `heading: #00ffff`, where the value is consumed as a comment. Every one of
// those reads to a user as "set this colour", so keeping the default would be
// exactly the silent degradation this loader exists to prevent.
func nullValueError(source, key string) error {
	return fmt.Errorf(
		"theme %s: %s is empty; quote the value (%s: \"#00ffff\") — an unquoted # starts a comment",
		source, key, key)
}

// nodeKindName names a YAML node kind for an error message.
func nodeKindName(k yaml.Kind) string {
	switch k {
	case yaml.DocumentNode:
		return "document"
	case yaml.SequenceNode:
		return "list"
	case yaml.MappingNode:
		return "mapping"
	case yaml.ScalarNode:
		return "scalar"
	case yaml.AliasNode:
		return "alias"
	default:
		return "value"
	}
}

// checkHex validates one colour value. The empty string is a legal sentinel
// only for the two background keys that document it; anywhere else it is a
// mistake, because an empty foreground also resolves to the terminal default
// and would silently disappear.
func checkHex(source, key, val string) error {
	if val == "" {
		if key == "surround_bg" || key == "conversation_bg" {
			return nil
		}
		return fmt.Errorf(
			"theme %s: %s must be #RRGGBB; the empty string is only a sentinel for surround_bg and conversation_bg",
			source, key)
	}
	if !hexColorRe.MatchString(val) {
		return fmt.Errorf("theme %s: %s %q is not a #RRGGBB colour", source, key, val)
	}
	return nil
}
