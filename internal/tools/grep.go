package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/goatherdai/yaah/internal/prompts"
)

// GrepTool searches file contents using ripgrep with a Go-native fallback.
type GrepTool struct {
	PV *PathValidator
	WS Workspace
}

var (
	_ PathValidatorSetter = (*GrepTool)(nil)
	_ WorkspaceSetter     = (*GrepTool)(nil)
)

func (t *GrepTool) SetPathValidator(pv *PathValidator) { t.PV = pv }
func (t *GrepTool) SetWorkspace(ws Workspace)          { t.WS = ws }

func (t *GrepTool) Name() string        { return "grep" }
func (t *GrepTool) Description() string { return prompts.ToolDescription("grep") }

func (t *GrepTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"pattern": {"type": "string", "description": "The regular expression pattern to search for"},
			"path": {"type": "string", "description": "Directory or file to search in (default current directory)"},
			"include": {"type": "string", "description": "File pattern to include (e.g. \"*.go\", \"*.{ts,tsx}\")"}
		},
		"required": ["pattern"]
	}`)
}

func (t *GrepTool) Execute(ctx context.Context, args string) (string, error) {
	var params struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
		Include string `json:"include"`
	}
	if err := StrictToolArgs("grep", t.Schema(), args, &params); err != nil {
		return "", err
	}
	if params.Pattern == "" {
		return "", fmt.Errorf("grep: pattern is required")
	}
	if params.Path == "" {
		params.Path = "."
	}
	ws := workspaceOf(t.WS, t.PV)
	resolved, err := ws.ResolvePath(params.Path)
	if err != nil {
		return "", err
	}
	params.Path = resolved

	if rgAvailable() {
		if filter, derr := newNestedWorktreeFilter(ctx, ws, params.Path); derr == nil {
			return t.execRipgrep(ctx, params.Pattern, params.Path, params.Include, filter)
		}
		// Worktree discovery failed; the native walker remains the structural
		// fallback and still skips nested worktrees.
	}
	return t.grepNative(ctx, params.Pattern, params.Path, params.Include)
}

func (t *GrepTool) execRipgrep(ctx context.Context, pattern, path, include string, filter *nestedWorktreeFilter) (string, error) {
	rgArgs := []string{"--no-heading", "--line-number", "--color", "never", "--no-messages", "--null", "-e", pattern}
	if include != "" {
		rgArgs = append(rgArgs, "--glob", include)
	}
	rgArgs = append(rgArgs, "--", path)

	ws := workspaceOf(t.WS, t.PV)
	res, err := ws.Exec(ctx, ExecRequest{Command: "rg", Args: rgArgs})
	// ripgrep uses exit 1 to mean "no matches", which is not a failure. Check the
	// code before the error: a local workspace reports both.
	if res.ExitCode == 1 {
		return "No matches found.", nil
	}
	if err != nil {
		return "", fmt.Errorf("grep: %w\n%s", err, res.Stdout)
	}
	if res.ExitCode != 0 {
		return "", fmt.Errorf("grep: rg exited %d\n%s", res.ExitCode, res.Stdout)
	}

	result := res.Stdout
	if result == "" {
		return "No matches found.", nil
	}
	lines := strings.Split(strings.TrimSpace(result), "\n")
	kept := lines[:0]
	for _, line := range lines {
		if line == "" {
			continue
		}
		// With --null the path is NUL-terminated, so the file/rest split is
		// unambiguous even when a file name contains a colon.
		file, rest, ok := strings.Cut(line, "\x00")
		if !ok {
			// A line without a path separator (e.g. a binary-file note) is kept.
			kept = append(kept, line)
			continue
		}
		if filter.excluded(file) {
			continue
		}
		kept = append(kept, file+":"+rest)
	}

	if len(kept) == 0 {
		return "No matches found.", nil
	}
	result = strings.Join(kept, "\n")
	result = string(truncateOutput([]byte(result)))
	return truncateResult(result), nil
}

func (t *GrepTool) grepNative(ctx context.Context, pattern, path, include string) (string, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("grep: invalid regex: %w", err)
	}

	var includeRe *regexp.Regexp
	if include != "" {
		pat := globToRegex(include)
		includeRe, err = regexp.Compile(pat)
		if err != nil {
			return "", fmt.Errorf("grep: invalid include pattern: %w", err)
		}
	}

	var buf bytes.Buffer
	matchCount := 0

	ws := workspaceOf(t.WS, t.PV)
	walkErr := walkWorkspace(ctx, ws, path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != path && commonIgnoreDirs[d.Name()] {
				return filepath.SkipDir
			}
			if p != path && isNestedWorktreeRoot(ctx, ws, p) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if binaryExtensions[filepath.Ext(p)] {
			return nil
		}
		if includeRe != nil && !includeRe.MatchString(filepath.Base(p)) {
			return nil
		}

		data, ferr := ws.ReadFile(ctx, p)
		if ferr != nil {
			return nil
		}

		scanner := bufio.NewScanner(bytes.NewReader(data))
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		lineNum := 0
		for scanner.Scan() {
			lineNum++
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if re.Match(scanner.Bytes()) {
				matchCount++
				fmt.Fprintf(&buf, "%s:%d:%s\n", p, lineNum, scanner.Text())
				if buf.Len() > toolResultMaxBytes {
					return nil
				}
			}
		}
		return nil
	})

	if walkErr != nil && walkErr != filepath.SkipDir {
		return "", fmt.Errorf("grep: %w", walkErr)
	}

	if matchCount == 0 {
		return "No matches found.", nil
	}

	result := buf.String()
	result = strings.TrimSpace(result)
	return truncateResult(result), nil
}

// globToRegex converts a simplified glob pattern to an anchored regex.
func globToRegex(pattern string) string {
	return "^" + globBodyToRegex(pattern) + "$"
}

// globBodyToRegex converts the unanchored body of a glob. Brace alternatives
// must use this form: nesting a fully anchored globToRegex inside the group
// produced `^[^/]*\.^go$|^html$|^js$$` for `*.{go,html,js}`, which can never
// match and made brace-glob includes silently return no results.
func globBodyToRegex(pattern string) string {
	var buf strings.Builder
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				buf.WriteString(".*")
				i++
			} else {
				buf.WriteString("[^/]*")
			}
		case '?':
			buf.WriteString("[^/]")
		case '.':
			buf.WriteString("\\.")
		case '{':
			buf.WriteString("(?:")
			i++
			var parts []string
			for i < len(pattern) && pattern[i] != '}' {
				start := i
				for i < len(pattern) && pattern[i] != ',' && pattern[i] != '}' {
					i++
				}
				parts = append(parts, globBodyToRegex(pattern[start:i]))
				if i < len(pattern) && pattern[i] == ',' {
					i++
				}
			}
			buf.WriteString(strings.Join(parts, "|"))
			buf.WriteString(")")
		case '[':
			buf.WriteByte('[')
			i++
			for i < len(pattern) && pattern[i] != ']' {
				buf.WriteByte(pattern[i])
				i++
			}
			if i < len(pattern) {
				buf.WriteByte(']')
			}
		default:
			buf.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return buf.String()
}
