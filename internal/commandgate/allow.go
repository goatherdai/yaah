package commandgate

import (
	"path"
	"sort"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// MatchAllowPrefix applies an allow-list rule to exactly one literal simple
// command. The first len(prefix) words must match exactly; flags and arguments
// after that prefix are unconstrained. The longest matching prefix wins. An
// unqualified word-zero prefix matches the command's basename; a prefix that
// contains a slash must match the command path exactly, so an absolute prefix
// can pin a specific binary.
//
// ok=false means the line is not an exact single simple command or cannot be
// decoded confidently. Pipelines, chains, redirections, assignments,
// substitutions, compound commands, and wrappers all return ok=false so an
// allow rule can never be inherited by another execution shape.
func MatchAllowPrefix(cmd string, prefixes ...[]string) (matched bool, prefix []string, ok bool) {
	words, ok := allowSimpleCommandWords(cmd)
	if !ok {
		return false, nil, false
	}

	candidates := make([][]string, 0, len(prefixes))
	for _, candidate := range prefixes {
		if len(candidate) == 0 || len(candidate) > len(words) {
			continue
		}
		valid := true
		for _, word := range candidate {
			if word == "" {
				valid = false
				break
			}
		}
		if valid {
			candidates = append(candidates, candidate)
		}
	}
	if len(candidates) == 0 {
		return false, nil, false
	}
	sort.SliceStable(candidates, func(i, j int) bool { return len(candidates[i]) > len(candidates[j]) })
	for _, candidate := range candidates {
		if allowWordsMatch(words, candidate) {
			return true, append([]string(nil), candidate...), true
		}
	}
	return false, nil, true
}

// MatchAllowPrefixLine adapts one configuration resource to MatchAllowPrefix.
// The prefix is parsed as shell words rather than split on whitespace, so
// quoted words and escaped spaces retain their meaning. One unescaped trailing
// '*' is accepted as a compatibility marker and removed; it does not turn the
// final word into a partial-word glob. Thus "git stat*" means the exact prefix
// "git stat", not "git status". Other glob syntax has no special meaning.
func MatchAllowPrefixLine(cmd, prefixLine string) (matched bool, ok bool) {
	prefixLine = strings.TrimSpace(prefixLine)
	if hasAllowPrefixMarker(prefixLine) {
		prefixLine = strings.TrimSpace(prefixLine[:len(prefixLine)-1])
	}
	if prefixLine == "" {
		return false, false
	}
	prefix, ok := allowSimpleCommandWords(prefixLine)
	if !ok {
		return false, false
	}
	matched, _, ok = MatchAllowPrefix(cmd, prefix)
	return matched, ok
}

func hasAllowPrefixMarker(line string) bool {
	if !strings.HasSuffix(line, "*") {
		return false
	}
	backslashes := 0
	for i := len(line) - 2; i >= 0 && line[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 0
}

func allowSimpleCommandWords(cmd string) ([]string, bool) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil || file == nil || len(file.Stmts) != 1 {
		return nil, false
	}
	stmt := file.Stmts[0]
	if stmt.Negated || stmt.Background || stmt.Coprocess || stmt.Disown || len(stmt.Redirs) != 0 {
		return nil, false
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) != 0 || len(call.Args) == 0 {
		return nil, false
	}
	words, ok := literalWords(call.Args)
	if !ok || len(words) == 0 || allowWrapperVerbs[normalizedVerb(words[0])] {
		return nil, false
	}
	return words, true
}

func allowWordsMatch(words, prefix []string) bool {
	for i, want := range prefix {
		got := words[i]
		if i == 0 && !strings.ContainsRune(want, '/') {
			got = path.Base(got)
		}
		if got != want {
			return false
		}
	}
	return true
}

var allowWrapperVerbs = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "fish": true,
	"python": true, "python3": true, "perl": true, "ruby": true, "node": true,
	"awk": true, "gawk": true,
	"env": true, "sudo": true, "doas": true, "command": true, "exec": true,
	"eval": true, "nice": true, "nohup": true, "timeout": true, "setsid": true,
	"stdbuf": true, "su": true, "xargs": true, "flock": true,
	"source": true, ".": true,
}
