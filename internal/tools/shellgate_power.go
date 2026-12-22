package tools

import (
	"path"
	"regexp"
	"strings"

	"github.com/goatherdai/yaah/internal/commandgate"
)

// powerArgumentWordRE finds a power verb as a complete word inside an
// argument. Dots and hyphens stay word characters so shutdown.log and
// reboot-history are filenames, not commands. Quoted command strings such as
// "shutdown -h now" still match.
var powerArgumentWordRE = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_.-])(shutdown|reboot|halt)(?:$|[^a-z0-9_.-])`)

// powerArgumentWrapperVerbs are frames whose arguments are another command.
// The AST analyzer records the normalized wrapped command separately, so the
// frame itself must not be judged as though its arguments were prose.
var powerArgumentWrapperVerbs = func() map[string]bool {
	out := map[string]bool{"command": true, "flock": true, "find": true}
	for verb := range codeVerbs {
		out[verb] = true
	}
	for verb := range wrapperVerbs {
		out[verb] = true
	}
	return out
}()

// powerArgumentDataVerbs are known programs whose power-shaped arguments are
// data rather than operating-system command positions. This is deliberately a
// positive list: an unknown executor fails to Ask instead of inheriting the
// prose exemption. Execution-carrying flags on sort and similar programs are
// separately walked by commandgate's recursive analyzer.
var powerArgumentDataVerbs = map[string]bool{
	"bleat": true, "bd": true, "go": true,
	"less": true, "more": true,
	"curl": true, "sort": true, "tree": true, "date": true,
}

// assessPowerArguments applies one power-verb rule to direct, grouped, and
// wrapper-recursed commands. Certain deny matches are handled by the caller
// before this uncertainty is consulted. Unknown argument-executing verbs ask a
// human; known data-only invocations keep the established prose behavior.
func assessPowerArguments(analysis commandgate.Analysis) *commandgate.Assessment {
	for _, command := range analysis.Commands {
		if len(command.Words) == 0 {
			continue
		}
		verb := strings.ToLower(path.Base(command.Words[0]))
		if powerArgumentWrapperVerbs[verb] {
			continue
		}
		args := command.Words[1:]
		if powerArgumentDataInvocation(verb, args) {
			continue
		}
		scanned := redactPowerMessageArgs(verb, args)
		if pattern, ok := powerVerbInArguments(scanned); ok {
			return &commandgate.Assessment{
				Verdict: commandgate.Ask,
				Denial: commandgate.Denial{
					Pattern: pattern,
					Rule:    "power verb in an argument that may execute",
					Verb:    command.Words[0],
					Segment: command.Segment,
				},
				HumanOnly: true,
			}
		}
	}
	return nil
}

func powerArgumentDataInvocation(verb string, args []string) bool {
	if classify, known := readOnlyInvocations[verb]; known && classify(args) {
		return true
	}
	if powerArgumentDataVerbs[verb] {
		return true
	}
	switch verb {
	case "git":
		return gitPowerData(args)
	case "sed":
		return sedPowerData(args)
	}
	return false
}

func powerVerbInArguments(args []string) (string, bool) {
	for _, arg := range args {
		match := powerArgumentWordRE.FindStringSubmatch(arg)
		if len(match) == 2 {
			return strings.ToLower(match[1]), true
		}
	}
	return "", false
}

// redactPowerMessageArgs is the word-slice form of redactMessageArgs. It keeps
// message prose exempt without requiring a synthetic source segment for an AST
// command that was normalized through a wrapper.
func redactPowerMessageArgs(verb string, args []string) []string {
	flags := messageArgs[verb]
	if len(flags) == 0 {
		return args
	}
	out := append([]string(nil), args...)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		for _, flag := range flags {
			switch {
			case arg == flag:
				if i+1 < len(args) {
					out[i+1] = ""
					i++
				}
			case strings.HasPrefix(arg, flag+"="):
				out[i] = ""
			case !strings.HasPrefix(flag, "--") && strings.HasPrefix(arg, flag) && len(arg) > len(flag):
				out[i] = ""
			case isShortFlagCluster(arg, flag):
				if i+1 < len(args) {
					out[i+1] = ""
					i++
				}
			}
		}
	}
	return out
}

// sedPowerData reports whether all literal sed scripts keep power-shaped text
// in data positions. In-place editing does not change that distinction; script
// files, unknown options, and scripts with write/read/execute commands remain
// unclassified.
func sedPowerData(args []string) bool {
	scripts, ok := literalSedScripts(args, true)
	if !ok {
		return false
	}
	for _, script := range scripts {
		if sedScriptRunsCode(script) {
			return false
		}
	}
	return true
}

// gitPowerDataSubcommands names subcommands whose power-shaped arguments are
// refs, paths, messages, or other data and do not select a transport, strategy,
// or explicit program. Network/remote-helper forms (clone, fetch, push, pull,
// archive, submodule), program-executing forms (bisect run, rebase --exec,
// submodule foreach), and strategy-selecting forms (merge, rebase, cherry-pick,
// revert) deliberately stay unclassified. Unknown aliases do too.
var gitPowerDataSubcommands = map[string]bool{
	"status": true, "diff": true, "log": true, "show": true,
	"rev-parse": true, "rev-list": true, "ls-files": true, "ls-tree": true,
	"describe": true, "blame": true, "annotate": true, "shortlog": true,
	"show-ref": true, "cat-file": true, "name-rev": true, "grep": true,
	"reflog": true, "whatchanged": true, "help": true, "version": true,
	"check-ignore": true, "check-attr": true,
	"count-objects": true, "verify-commit": true, "verify-tag": true,
	"merge-base": true, "for-each-ref": true,
	"add": true, "commit": true, "branch": true, "tag": true,
	"checkout": true, "switch": true, "restore": true, "reset": true,
	"clean": true, "rm": true, "mv": true, "init": true,
	"config": true, "remote": true, "stash": true, "worktree": true,
	"am": true, "apply": true, "bundle": true,
}

func gitPowerData(args []string) bool {
	sub, rest, ok := gitSubcommand(args)
	if !ok || hasAnyFlag(rest, gitRiskySubFlags) {
		return false
	}
	// Global configuration and helper-path flags can make even a reading
	// subcommand execute a program. The recursive analyzer checks literal code
	// values; this outer invocation remains unclassified as well.
	for _, arg := range args[:len(args)-len(rest)-1] {
		if strings.HasPrefix(arg, "-c") || arg == "--exec-path" || strings.HasPrefix(arg, "--exec-path=") {
			return false
		}
	}
	return gitPowerDataSubcommands[sub]
}
