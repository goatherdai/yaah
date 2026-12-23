package acp

import (
	"encoding/json"
	"strconv"
	"strings"
)

// toolTitleMax caps the derived tool_call title so it stays a short
// one-line label in client UIs (Zed & friends).
const toolTitleMax = 80

// toolTitle derives the short human label an ACP client shows on a
// tool_call row. The ACP ecosystem contract keeps raw input out of the
// title ("Input is never copied into title or _meta"; the title is a
// short label, not the output), so the label is composed from recognised
// scalar arguments instead of dumping the args JSON. Both yaah's
// camelCase keys (filePath) and external agents' snake_case keys
// (file_path) are accepted. Unrecognised or missing arguments degrade to
// the bare tool name, and the result never contains raw JSON braces.
func toolTitle(name, rawArgs string) string {
	args := parseTitleArgs(rawArgs)
	title := name
	switch name {
	case "read":
		title = name + pathSuffix(args)
		offset := args.int("offset")
		if offset > 0 {
			title += " (from line " + strconv.Itoa(offset) + ")"
		}
		if limit := args.int("limit"); limit > 0 {
			from := offset
			if from <= 0 {
				from = 1
			}
			title += " (lines " + strconv.Itoa(from) + "–" + strconv.Itoa(from+limit-1) + ")"
		}
	case "write", "edit", "append", "patch", "replace", "delete", "rmdir", "apply_out":
		// File-modifying calls name their target; without a path the
		// bare name is honest (the default fallback could otherwise
		// promote a large content payload into the title).
		title = name + pathSuffix(args)
	case "bash", "shell", "powershell", "terminal":
		if cmd := args.str("command"); cmd != "" {
			title = name + " " + firstLine(cmd)
		}
	case "grep":
		if pattern := args.str("pattern"); pattern != "" {
			title = name + " " + clean(pattern)
			if p := args.path(); p != "" {
				title += " in " + p
			}
		}
	case "glob":
		if pattern := args.str("pattern"); pattern != "" {
			title = name + " " + clean(pattern)
		}
	case "ls", "find", "file_info":
		p := args.path()
		if p == "" {
			p = "."
		}
		title = name + " " + p
	case "webfetch", "http":
		if u := args.str("url"); u != "" {
			title = name + " " + clean(u)
		}
	case "delegate":
		role := args.str("role")
		desc := args.str("description")
		switch {
		case role != "" && desc != "":
			title = name + " " + clean(role) + ": " + clean(desc)
		case role != "":
			title = name + " " + clean(role)
		}
	case "skill":
		if n := args.str("name"); n != "" {
			title = name + " " + clean(n)
		}
	case "mcp":
		server, tool := args.str("server"), args.str("tool")
		if server != "" && tool != "" {
			title = name + " " + clean(server) + ":" + clean(tool)
		}
	default:
		title = defaultToolTitle(name, args)
	}
	// Scalar values can themselves carry braces (shell brace expansion,
	// glob patterns); the contract forbids raw JSON in the title, so
	// brace characters are dropped rather than passed through.
	title = strings.NewReplacer("{", "", "}", "").Replace(title)
	return truncate(title, toolTitleMax)
}

// defaultToolTitle is the fallback for tools without a dedicated rule:
// the bare name, or the name plus the first scalar string argument in
// document order when one exists.
func defaultToolTitle(name string, args titleArgs) string {
	if s := args.firstString(); s != "" {
		return name + " " + s
	}
	return name
}

// pathSuffix renders the leading " <path>" shared by the file-targeted
// tools, or "" when no path argument is present.
func pathSuffix(args titleArgs) string {
	if p := args.path(); p != "" {
		return " " + p
	}
	return ""
}

// firstLine keeps the first line of s with whitespace collapsed, so a
// multi-line shell command still yields a one-line title.
func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return clean(s)
}

// clean collapses all whitespace runs to single spaces, keeping titles
// on one line.
func clean(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// titleArgs is a parsed JSON argument object that preserves document
// order (for the default rule's "first scalar string arg") alongside
// key lookup. Non-object or invalid JSON yields empty args.
type titleArgs struct {
	order []string
	vals  map[string]json.RawMessage
}

func parseTitleArgs(raw string) titleArgs {
	args := titleArgs{vals: map[string]json.RawMessage{}}
	if raw == "" || !json.Valid([]byte(raw)) {
		return args
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return args
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return args
	}
	for dec.More() {
		ktok, err := dec.Token()
		if err != nil {
			break
		}
		key, ok := ktok.(string)
		if !ok {
			break
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			break
		}
		args.order = append(args.order, key)
		args.vals[key] = v
	}
	return args
}

// str returns the first present, non-empty string value among keys.
func (a titleArgs) str(keys ...string) string {
	for _, k := range keys {
		raw, ok := a.vals[k]
		if !ok {
			continue
		}
		var s string
		if err := json.Unmarshal(raw, &s); err == nil && s != "" {
			return s
		}
	}
	return ""
}

// path returns the file-path argument under any of its spellings.
func (a titleArgs) path() string {
	if p := a.str("filePath", "file_path", "path"); p != "" {
		return clean(p)
	}
	return ""
}

// int returns the first present integer value among keys, or 0.
func (a titleArgs) int(keys ...string) int {
	for _, k := range keys {
		raw, ok := a.vals[k]
		if !ok {
			continue
		}
		var n json.Number
		if err := json.Unmarshal(raw, &n); err != nil {
			continue
		}
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
		if f, err := n.Float64(); err == nil {
			return int(f)
		}
	}
	return 0
}

// firstString returns the first scalar string value in document order,
// whitespace-collapsed, or "" when no argument is a non-empty string.
func (a titleArgs) firstString() string {
	for _, k := range a.order {
		var s string
		if err := json.Unmarshal(a.vals[k], &s); err == nil && s != "" {
			return clean(s)
		}
	}
	return ""
}
