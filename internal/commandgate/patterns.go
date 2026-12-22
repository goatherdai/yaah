package commandgate

import (
	"path"
	"strings"
)

var shellInterpreters = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "fish": true,
}

var opaqueInterpreters = map[string]bool{
	"python": true, "python3": true, "perl": true, "ruby": true, "node": true,
	"awk": true, "gawk": true,
}

var wrapperVerbs = map[string]bool{
	"sudo": true, "doas": true, "nohup": true, "timeout": true,
	"setsid": true, "nice": true, "stdbuf": true,
}

func normalizedVerb(word string) string { return strings.ToLower(path.Base(word)) }

func (a *analyzer) analyzeWords(words []string, segment string, depth int) {
	if depth > maxWrapperDepth {
		a.addUncertain(Denial{Rule: "wrapper recursion depth cap", Segment: segment})
		return
	}
	if len(words) == 0 {
		return
	}
	a.addCommand(words, segment)
	verb := normalizedVerb(words[0])
	args := words[1:]

	switch {
	case verb == "eval":
		if len(args) > 0 {
			a.parse(strings.Join(args, " "), depth+1)
		}
		return
	case shellInterpreters[verb]:
		code, ok := shellCode(args)
		if !ok {
			a.addUncertain(Denial{Rule: "interpreter program is not a literal -c string", Verb: words[0], Segment: segment})
			return
		}
		a.parse(code, depth+1)
		return
	case opaqueInterpreters[verb]:
		a.addUncertain(Denial{Rule: "opaque non-shell interpreter", Verb: words[0], Segment: segment})
		return
	case verb == "source" || verb == ".":
		a.addUncertain(Denial{Rule: "script file is outside the shell AST", Verb: words[0], Segment: segment})
		return
	case verb == "env":
		a.analyzeEnv(args, segment, depth)
		return
	case verb == "flock":
		if code, ok := flagValue(args, "-c", "--command"); ok {
			a.parse(code, depth+1)
			return
		}
		a.addUncertain(Denial{Rule: "flock command form is not literal -c", Verb: words[0], Segment: segment})
		return
	case verb == "su":
		if code, ok := flagValue(args, "-c", "--command"); ok {
			a.parse(code, depth+1)
			return
		}
		a.addUncertain(Denial{Rule: "su command form is not literal -c", Verb: words[0], Segment: segment})
		return
	case verb == "command":
		if len(args) > 0 && (args[0] == "-v" || args[0] == "-V") {
			return // command -v/-V queries a name; it does not execute it
		}
		normalized, ok := stripWrapper(verb, args)
		if !ok {
			a.addUncertain(Denial{Rule: "unknown command-wrapper flag", Verb: words[0], Segment: segment})
			return
		}
		a.analyzeWords(normalized, segment, depth+1)
		return
	case verb == "exec":
		normalized, ok := stripWrapper(verb, args)
		if !ok {
			a.addUncertain(Denial{Rule: "unknown exec flag", Verb: words[0], Segment: segment})
			return
		}
		if len(normalized) == 0 {
			a.addUncertain(Denial{Rule: "exec leaves no literal program", Verb: words[0], Segment: segment})
			return
		}
		a.analyzeWords(normalized, segment, depth+1)
		return
	case verb == "xargs":
		normalized, ok := stripWrapper(verb, args)
		if !ok {
			a.addUncertain(Denial{Rule: "unknown xargs flag", Verb: words[0], Segment: segment})
			return
		}
		if len(normalized) == 0 {
			a.addUncertain(Denial{Rule: "xargs leaves no literal command", Verb: words[0], Segment: segment})
			return
		}
		a.analyzeWords(normalized, segment, depth+1)
		// xargs appends runtime stdin lines to the command it runs, so the
		// effective argv is never fully literal. Static matches above still
		// deny; otherwise degrade to ask rather than allow.
		a.addUncertain(Denial{Rule: "xargs appends runtime stdin arguments", Verb: words[0], Segment: segment})
		return
	case wrapperVerbs[verb]:
		normalized, ok := stripWrapper(verb, args)
		if !ok {
			a.addUncertain(Denial{Rule: "unknown " + verb + " flag", Verb: words[0], Segment: segment})
			return
		}
		if len(normalized) == 0 {
			// Flag-only forms such as `sudo -s`/`sudo -i` start a shell whose
			// program is derived from user configuration, not the command
			// line; that execution shape cannot be proven safe.
			a.addUncertain(Denial{Rule: "wrapper flags leave no literal program", Verb: words[0], Segment: segment})
			return
		}
		a.analyzeWords(normalized, segment, depth+1)
		return
	case verb == "trap":
		// trap [action] [signal ...]: the action is shell code that runs when
		// the signal fires, so it must be analyzed recursively. -l/-p list and
		// - resets; those execute nothing.
		if len(args) > 0 {
			switch args[0] {
			case "-", "-l", "-p":
			default:
				a.parse(args[0], depth+1)
			}
		}
		return
	case verb == "alias":
		// alias name='value' defines command text that later invocations
		// expand; the value is shell code and must be analyzed recursively.
		// A bare name or `alias` only lists and executes nothing.
		for _, arg := range args {
			if eq := strings.IndexByte(arg, '='); eq > 0 {
				a.parse(arg[eq+1:], depth+1)
			}
		}
		return
	}

	if verb == "find" {
		a.analyzeFind(args, segment, depth)
	}
	a.analyzeCodeFlags(verb, args, segment, depth)
	a.matchWords(words, segment)
}

func shellCode(args []string) (string, bool) {
	for i, arg := range args {
		if arg == "-c" || arg == "--command" {
			if i+1 < len(args) {
				return args[i+1], true
			}
			return "", false
		}
		if strings.HasPrefix(arg, "-c") && len(arg) > 2 {
			return arg[2:], true
		}
	}
	return "", false
}

func flagValue(args []string, names ...string) (string, bool) {
	for i, arg := range args {
		for _, name := range names {
			if arg == name && i+1 < len(args) {
				return args[i+1], true
			}
			if strings.HasPrefix(arg, name+"=") {
				return strings.TrimPrefix(arg, name+"="), true
			}
		}
	}
	return "", false
}

func (a *analyzer) analyzeEnv(args []string, segment string, depth int) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-S" || arg == "--split-string" {
			if i+1 >= len(args) {
				a.addUncertain(Denial{Rule: "env -S without a split string", Segment: segment})
				return
			}
			a.parse(args[i+1], depth+1)
			return
		}
		if strings.HasPrefix(arg, "--split-string=") {
			a.parse(strings.TrimPrefix(arg, "--split-string="), depth+1)
			return
		}
		if arg == "--" {
			a.analyzeWords(args[i+1:], segment, depth+1)
			return
		}
		if isEnvAssignment(arg) {
			continue
		}
		if strings.HasPrefix(arg, "-") {
			name := arg
			if idx := strings.IndexByte(name, '='); idx >= 0 {
				name = name[:idx]
			}
			switch name {
			case "-u", "--unset", "-C", "--chdir", "--block-signal", "--default-signal":
				i++ // value-taking flags
				continue
			case "-0", "--null", "-i", "--ignore-environment", "-v", "--debug":
				continue
			default:
				a.addUncertain(Denial{Rule: "unknown env flag", Verb: "env", Segment: segment})
				return
			}
		}
		a.analyzeWords(args[i:], segment, depth+1)
		return
	}
	// Bare env prints the environment; it executes no second command.
}

func isEnvAssignment(word string) bool {
	eq := strings.IndexByte(word, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		c := word[i]
		switch {
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		case i > 0 && c >= '0' && c <= '9':
		default:
			return false
		}
	}
	return true
}

// wrapperFlags maps a wrapper flag to whether it consumes the next word.
// Unknown flags stop normalization and become uncertainty rather than being
// guessed away.
var wrapperFlags = map[string]map[string]bool{
	"sudo": {
		"-u": true, "--user": true, "-g": true, "--group": true,
		"-h": true, "--host": true, "-p": true, "--prompt": true,
		"-C": true, "--close-from": true, "-D": true, "--chdir": true,
		"-R": true, "--chroot": true, "-T": true, "--command-timeout": true,
		"-U": true, "--other-user": true,
		"-E": false, "-H": false, "-K": false, "-k": false, "-n": false,
		"-S": false, "-s": false, "-i": false, "--": false,
	},
	"doas":  {"-u": true, "--user": true, "-n": false, "-s": false, "-L": false},
	"nohup": {"--": false},
	"timeout": {
		"-s": true, "--signal": true, "-k": true, "--kill-after": true,
		"--preserve-status": false, "-v": false, "--verbose": false, "--": false,
	},
	"setsid": {"-f": false, "--fork": false, "-w": false, "--wait": false, "-c": false, "--ctty": false, "--": false},
	"nice":   {"-n": true, "--adjustment": true, "--": false},
	"stdbuf": {
		"-i": true, "--input": true, "-o": true, "--output": true,
		"-e": true, "--error": true, "--": false,
	},
	"command": {"-p": false, "--": false},
	"exec":    {"-a": true, "-c": false, "-l": false, "--": false},
	"xargs": {
		"-I": true, "--replace": true, "-L": true, "--max-lines": true,
		"-n": true, "--max-args": true, "-P": true, "--max-procs": true,
		"-s": true, "--max-chars": true, "-d": true, "--delimiter": true,
		"-E": true, "--eof": true,
		"-0": false, "--null": false, "-r": false, "--no-run-if-empty": false,
		"-t": false, "--verbose": false, "-p": false, "--interactive": false,
		"-x": false, "--exit": false, "--": false,
	},
}

func stripWrapper(verb string, args []string) ([]string, bool) {
	duration := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return args[i+1:], true
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			if verb == "timeout" && !duration {
				duration = true // the first positional is the duration
				continue
			}
			return args[i:], true
		}
		name := arg
		attached := false
		if idx := strings.IndexByte(name, '='); idx >= 0 {
			name, attached = name[:idx], true
		}
		takesValue, known := wrapperFlags[verb][name]
		if !known {
			return nil, false
		}
		if takesValue && !attached {
			i++
			if i >= len(args) {
				return nil, false
			}
		}
	}
	return nil, true
}

func (a *analyzer) analyzeFind(args []string, segment string, depth int) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-exec", "-execdir", "-ok", "-okdir":
			start := i + 1
			end := start
			for end < len(args) && args[end] != ";" && args[end] != "+" {
				end++
			}
			if end >= len(args) {
				a.addUncertain(Denial{Rule: "unterminated find exec action", Verb: "find", Segment: segment})
				return
			}
			execArgs := args[start:end]
			for _, arg := range execArgs {
				if strings.Contains(arg, "{}") {
					a.addUncertain(Denial{Rule: "find exec placeholder is a runtime substitution", Verb: "find", Segment: segment})
					break
				}
			}
			a.analyzeWords(execArgs, segment, depth+1)
			i = end
		}
	}
}

func (a *analyzer) analyzeCodeFlags(verb string, args []string, segment string, depth int) {
	switch verb {
	case "sort":
		if code, ok := flagValue(args, "--compress-program"); ok {
			a.parse(code, depth+1)
		}
	case "git":
		for i, arg := range args {
			if arg == "-c" && i+1 < len(args) {
				a.parseGitConfig(args[i+1], depth)
				continue
			}
			if strings.HasPrefix(arg, "-c") && len(arg) > 2 {
				a.parseGitConfig(arg[2:], depth)
			}
		}
		if code, ok := flagValue(args, "--open-files-in-pager"); ok {
			a.parse(code, depth+1)
		}
		if sub, rest, ok := GitSubcommand(args); ok && sub == "grep" {
			for _, code := range gitGrepPagerValues(rest) {
				a.parse(code, depth+1)
			}
		}
		if hasFlag(args, "--ext-diff") {
			a.addUncertain(Denial{Rule: "external diff program", Verb: "git", Segment: segment})
		}
	}
}

func (a *analyzer) parseGitConfig(config string, depth int) {
	lower := strings.ToLower(config)
	for _, key := range []string{"core.pager=", "core.sshcommand=", "alias."} {
		if strings.HasPrefix(lower, key) {
			a.parse(config[len(key):], depth+1)
			return
		}
	}
}

func hasFlag(args []string, name string) bool {
	for _, arg := range args {
		if arg == name || strings.HasPrefix(arg, name+"=") {
			return true
		}
	}
	return false
}

func (a *analyzer) matchWords(words []string, segment string) {
	if len(words) == 0 {
		return
	}
	verb := normalizedVerb(words[0])
	if verb == "systemctl" {
		for _, arg := range words[1:] {
			if strings.HasPrefix(arg, "-") {
				continue
			}
			candidate := strings.ToLower(arg)
			if powerVerbs[candidate] {
				a.addMatch(Denial{Pattern: candidate, Verb: words[0], Segment: segment})
			}
			break
		}
	}
	for _, pattern := range dangerousPatterns {
		if pattern == ":(){ :|:& };:" {
			continue // handled structurally from FuncDecl
		}
		if matchDenyPattern(pattern, words) {
			a.addMatch(Denial{Pattern: pattern, Verb: words[0], Segment: segment})
		}
	}
}

func matchDenyPattern(pattern string, words []string) bool {
	if len(words) == 0 {
		return false
	}
	fields := strings.Fields(pattern)
	if len(fields) == 0 {
		return false
	}
	if len(fields) == 1 {
		verb := normalizedVerb(words[0])
		if powerVerbs[pattern] {
			return verb == pattern
		}
		return strings.HasPrefix(verb, pattern)
	}
	if normalizedVerb(words[0]) != fields[0] {
		return false
	}
	if pattern == "rm -rf ." {
		return len(words) >= 3 && strings.EqualFold(words[1], "-rf") && isDotTarget(words[2])
	}

	wordIndex := 1
	for fieldIndex := 1; fieldIndex < len(fields); fieldIndex++ {
		found := false
		for ; wordIndex < len(words); wordIndex++ {
			candidate := strings.ToLower(words[wordIndex])
			want := fields[fieldIndex]
			matched := candidate == want
			if fieldIndex == len(fields)-1 {
				matched = strings.HasPrefix(candidate, want)
			}
			if matched {
				found = true
				wordIndex++
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func isDotTarget(word string) bool {
	for _, dots := range []string{"..", "."} {
		if !strings.HasPrefix(word, dots) {
			continue
		}
		rest := strings.TrimPrefix(word[len(dots):], "/")
		if rest == "" {
			return true
		}
		first := rest[0]
		if !(first == '_' || first >= 'a' && first <= 'z' || first >= 'A' && first <= 'Z' || first >= '0' && first <= '9') {
			return true
		}
	}
	return false
}
