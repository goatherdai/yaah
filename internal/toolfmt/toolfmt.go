// Package toolfmt provides shared tool result formatting helpers used
// by the ACP view, the REPL terminal view, and the web view. These were
// previously duplicated between those surfaces.
//
// The tview TUI's driver uses Summary for collapsed tool-block labels;
// the block component itself only renders what it is given.
package toolfmt

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/goatherdai/yaah/internal/agent/subagent"
)

var grepMatchRe = regexp.MustCompile(`^\d+:`)

// Summary returns a one-line description of a tool's result for
// collapsed display, following the hermes-agent pattern.
func Summary(toolName, toolArgs, content string) string {
	switch toolName {
	case "grep":
		return GrepSummary(content)
	case "glob":
		return GlobSummary(content)
	case "ls":
		return LsSummary(content)
	case "bash":
		return BashSummary(content)
	case "read":
		return fmt.Sprintf("read %s (%s chars)", FilePath(toolArgs), Num(len(content)))
	case "write":
		return fmt.Sprintf("wrote %s (%s chars)", FilePath(toolArgs), Num(len(content)))
	case "edit":
		return "edited " + FilePath(toolArgs)
	case "delete":
		return "deleted " + FilePath(toolArgs)
	case "http":
		if u := MatchJSONField(toolArgs, "url"); u != "" {
			return u
		}
		return ""
	case "webfetch":
		if u := MatchJSONField(toolArgs, "url"); u != "" {
			return u
		}
		if u := MatchJSONField(toolArgs, "urls"); u != "" {
			return u
		}
		return ""
	case "git":
		if a := MatchJSONField(toolArgs, "action"); a != "" {
			return a
		}
		return ""
	case "replace":
		return "replaced in " + FilePath(toolArgs)
	case "delegate":
		role := MatchJSONField(toolArgs, "role")
		desc := MatchJSONField(toolArgs, "description")
		return SubagentLabel(role, desc)
	default:
		firstLine, _, _ := strings.Cut(strings.TrimSpace(content), "\n")
		// A result that is itself a JSON object (an MCP tool's payload,
		// a status line) renders through the same one-line display form
		// the args use, so the fallback summary carries facts rather
		// than braces.
		firstLine = InlineJSON(firstLine)
		if len(firstLine) > 80 {
			return firstLine[:77] + "..."
		}
		return firstLine
	}
}

// GrepSummary summarizes ripgrep output — match count and file count.
func GrepSummary(content string) string {
	if content == "" {
		return "0 matches"
	}
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	totalLines := len(lines)
	matches := 0
	matchLines := 0
	for _, line := range lines {
		if grepMatchRe.MatchString(line) {
			matchLines++
			matches += strings.Count(line, "\x1b[31m") // ANSI red highlight marker
		}
	}
	if matches == 0 {
		matches = matchLines
	}
	return fmt.Sprintf("%d matches in %d files", matches, totalLines-matchLines+1)
}

// GlobSummary summarizes glob output — file count.
func GlobSummary(content string) string {
	lines := strings.Count(strings.TrimRight(content, "\n"), "\n") + 1
	if content == "" {
		lines = 0
	}
	if lines == 0 {
		return "0 files"
	}
	return fmt.Sprintf("%d files", lines)
}

// LsSummary summarizes ls output — entry count.
func LsSummary(content string) string {
	lines := strings.Count(content, "\n")
	if content == "" {
		lines = -1
	}
	if lines < 0 {
		return "0 entries"
	}
	return fmt.Sprintf("%d entries", lines+1)
}

// BashSummary summarizes shell command output — first line, truncated.
func BashSummary(content string) string {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return ""
	}
	firstLine, _, _ := strings.Cut(trimmed, "\n")
	if len(firstLine) > 60 {
		return firstLine[:57] + "..."
	}
	return firstLine
}

// FilePath extracts a filename from tool arguments by searching for
// "filePath" or "path" fields in the JSON.
func FilePath(args string) string {
	re := regexp.MustCompile(`"filePath"\s*:\s*"([^"]*)"`)
	if match := re.FindStringSubmatch(args); len(match) > 1 && match[1] != "" {
		parts := strings.Split(match[1], "/")
		return parts[len(parts)-1]
	}
	re = regexp.MustCompile(`"path"\s*:\s*"([^"]*)"`)
	if match := re.FindStringSubmatch(args); len(match) > 1 && match[1] != "" {
		parts := strings.Split(match[1], "/")
		return parts[len(parts)-1]
	}
	return ""
}

// Num formats an integer with comma separators (e.g. 12345 → "12,345").
func Num(n int) string {
	s := strconv.Itoa(n)
	var result strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			result.WriteRune(',')
		}
		result.WriteRune(c)
	}
	return result.String()
}

// MatchJSONField extracts a string field value from JSON-like text.
// The field name is escaped via regexp.QuoteMeta, so it is safe against
// metacharacters. Returns "" if the field is absent or unparseable.
func MatchJSONField(jsonStr, field string) string {
	re := regexp.MustCompile(`"` + regexp.QuoteMeta(field) + `"\s*:\s*"([^"]*)"`)
	if match := re.FindStringSubmatch(jsonStr); len(match) > 1 {
		return match[1]
	}
	return ""
}

// InlineJSON turns one line of JSON object text into the form the collapsed
// display rows paint: `key: value · key: value`, braces and quotes gone,
// fields in document order. A top-level member whose value is a nested
// object or array renders as an elision that keeps the fact on the line —
// `key: [N items]`, `key: {N fields}` — rather than flattening structure or
// dropping the pair. Anything that is not a whole, valid JSON object — plain
// text, a truncated object, a top-level array — is returned unchanged, so
// callers can pass any candidate line through without a pre-check.
//
// This is the single owner of the JSON-to-one-line-display transform: the
// collapsed tool block's args line (the engine abbreviates the raw arguments
// before they arrive) and Summary's content-derived fallback both go through
// it, so a JSON payload reads the same wherever a one-line row shows it.
func InlineJSON(line string) string {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "{") || !json.Valid([]byte(trimmed)) {
		return line
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return line
	}
	var parts []string
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return line
		}
		key, ok := keyTok.(string)
		if !ok {
			return line
		}
		var val any
		if err := dec.Decode(&val); err != nil {
			return line
		}
		switch v := val.(type) {
		case string:
			parts = append(parts, key+": "+v)
		case json.Number:
			parts = append(parts, key+": "+v.String())
		case bool:
			parts = append(parts, key+": "+strconv.FormatBool(v))
		case nil:
			parts = append(parts, key+": null")
		case []any:
			parts = append(parts, key+": "+inlineJSONArray(v))
		case map[string]any:
			parts = append(parts, key+": "+inlineJSONObject(v))
		default:
			return line
		}
	}
	if len(parts) == 0 {
		return line
	}
	return strings.Join(parts, " · ")
}

// inlineJSONArray summarizes a nested array value for a one-line display:
// its size, never its contents.
func inlineJSONArray(items []any) string {
	if len(items) == 0 {
		return "[]"
	}
	return fmt.Sprintf("[%d items]", len(items))
}

// inlineJSONObject summarizes a nested object value for a one-line display:
// its size, never its contents.
func inlineJSONObject(fields map[string]any) string {
	if len(fields) == 0 {
		return "{}"
	}
	return fmt.Sprintf("{%d fields}", len(fields))
}

// SubagentLabel builds a display label for a sub-agent from its role
// and description fields.
// SubagentRoleLabel renders the display name and specialty for a role
// (e.g. "Researcher — web"), without any "sub-agent" prefix. This is
// the single source for the role label; previously copy-pasted in the
// ACP view and the terminal view.
func SubagentRoleLabel(role string) string {
	displayName := subagent.RoleDisplayName(subagent.SubAgentRole(role))
	specialty := subagent.RoleSpecialty(subagent.SubAgentRole(role))
	if specialty != "" {
		return displayName + " — " + specialty
	}
	return displayName
}

func SubagentLabel(role, desc string) string {
	label := SubagentRoleLabel(role)
	switch {
	case role != "" && desc != "":
		return "sub-agent: " + label + " · " + desc
	case desc != "":
		return "sub-agent · " + desc
	case role != "":
		return "sub-agent: " + label
	default:
		return "sub-agent"
	}
}

// SubagentWorldLabel renders a resolved dispatch world for display. The same
// formatter is used by the TUI, REPL, web, and ACP views so a dispatch reads
// identically everywhere. An empty world (unresolved) renders as nothing.
func SubagentWorldLabel(world string, degraded bool, reason string) string {
	if world == "" {
		return ""
	}
	if !degraded {
		return world
	}
	if reason == "" {
		return world + " (degraded)"
	}
	return world + " (degraded: " + reason + ")"
}
