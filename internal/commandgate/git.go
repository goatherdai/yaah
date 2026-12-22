package commandgate

import "strings"

// gitGlobalValueFlags are the git options that consume the next argument, so
// the subcommand scan skips over their value instead of reading it as the
// subcommand.
var gitGlobalValueFlags = map[string]bool{
	"-C": true, "-c": true, "--git-dir": true, "--work-tree": true,
	"--namespace": true, "--exec-path": true,
}

// GitSubcommand returns a git invocation's subcommand and the arguments after
// it. Legacy classification and AST code-flag analysis share this scan so a
// global option value cannot be mistaken for the subcommand by only one side.
func GitSubcommand(args []string) (string, []string, bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if gitGlobalValueFlags[arg] {
			i++
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		return arg, args[i+1:], true
	}
	return "", nil, false
}

// gitGrepPagerValues extracts attached -O pager values from git grep args.
// Git parse-options bundles no-arg short flags and gives a value-taking option
// the rest of its bundle. Required-value options consume that remainder or the
// next word; bare -O has an optional value and does not consume the next word.
// The option terminator and required values are respected so pattern data is
// not mistaken for a pager.
func gitGrepPagerValues(args []string) []string {
	var values []string
	options := true
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !options {
			continue
		}
		if arg == "--" {
			options = false
			continue
		}
		if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
			continue
		}
	cluster:
		for j := 1; j < len(arg); j++ {
			c := arg[j]
			switch {
			case c == 'O':
				if j+1 < len(arg) {
					values = append(values, strings.TrimPrefix(arg[j+1:], "="))
				}
				break cluster
			case gitGrepShortValue(c):
				if j+1 == len(arg) {
					i++
				}
				break cluster
			case c >= '0' && c <= '9':
				// -NUM is the context shortcut; the rest is its value.
				break cluster
			case gitGrepShortNoValue(c):
				continue
			default:
				// An unknown option's arity cannot be guessed. Do not inspect
				// later letters in this bundle as though they were flags.
				break cluster
			}
		}
	}
	return values
}

func gitGrepShortNoValue(c byte) bool {
	switch c {
	case 'v', 'i', 'w', 'a', 'I', 'E', 'G', 'F', 'P', 'n', 'h', 'H',
		'l', 'L', 'z', 'o', 'c', 'p', 'W', 'q', 'r':
		return true
	}
	return false
}

func gitGrepShortValue(c byte) bool {
	switch c {
	case 'C', 'B', 'A', 'f', 'e', 'm':
		return true
	}
	return false
}
