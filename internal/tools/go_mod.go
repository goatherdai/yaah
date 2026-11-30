package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/toolcontract"
)

// GoModTool performs Go module operations (tidy, verify, list, graph, etc.).
type GoModTool struct {
	WS Workspace
}

var _ WorkspaceSetter = (*GoModTool)(nil)

func (t *GoModTool) SetWorkspace(ws Workspace) { t.WS = ws }

// runGo runs a `go` subcommand in the workspace and returns its stdout,
// stderr, and error separately. Routing every go_mod action through here means
// the module it operates on is the workspace's — a sub-agent's worktree, or a
// container — rather than whatever directory the yaah process happens to be in.
func (t *GoModTool) runGo(ctx context.Context, args ...string) (stdout, stderr string, err error) {
	res, err := workspaceOf(t.WS, nil).Exec(ctx, ExecRequest{
		Command:         "go",
		Args:            args,
		SeparateStreams: true,
	})
	return res.Stdout, res.Stderr, err
}

// recordGoResult stores a go command's output and, on failure, the real
// diagnostic. go writes errors to stderr, so a success flag without stderr is
// an unexplained failure. Output keeps the old combined-stream shape (stdout
// then stderr) so actions that parse it behave as before.
func recordGoResult(result *goModResult, stdout, stderr string, err error) {
	result.Success = err == nil
	result.Output = stdout
	if stderr != "" {
		if result.Output != "" && !strings.HasSuffix(result.Output, "\n") {
			result.Output += "\n"
		}
		result.Output += stderr
	}
	if err != nil {
		result.Stderr = strings.TrimSpace(stderr)
		if result.Stderr == "" {
			result.Stderr = strings.TrimSpace(stdout)
		}
		if result.Stderr == "" {
			result.Stderr = err.Error()
		}
	}
}

// recordTidyFailure flips success to false and records why a post-mutation tidy
// failed. The tidy command's own error text is the only cause available.
func recordTidyFailure(result *goModResult, label, stdout, stderr string, err error) {
	detail := strings.TrimSpace(stderr)
	if detail == "" {
		detail = strings.TrimSpace(stdout)
	}
	if detail == "" {
		detail = err.Error()
	}
	msg := fmt.Sprintf("%s failed: %s", label, detail)
	if result.Stderr != "" {
		msg = result.Stderr + "\n" + msg
	}
	result.Stderr = msg
	result.Success = false
}

func NewGoModTool() *GoModTool { return &GoModTool{} }

func (t *GoModTool) Name() string        { return "go_mod" }
func (t *GoModTool) Description() string { return prompts.ToolDescription("go_mod") }

func (t *GoModTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {
				"type": "string",
				"enum": ["tidy", "verify", "graph", "why", "list", "add", "remove", "upgrade"],
				"description": "The module operation to perform"
			},
			"module": {
				"type": "string",
				"description": "Module path (required for add, remove, upgrade, why)"
			},
			"flags": {
				"type": "array",
				"items": {"type": "string"},
				"description": "Extra flags to pass to the go command"
			},
			"dry_run": {
				"type": "boolean",
				"description": "If true, preview without modifying go.mod (applies to add, remove, upgrade, tidy): add reports available versions, remove reports the current requirement, upgrade lists current versions, tidy prints the diff that would apply. The versions a real run resolves are decided by that run."
			}
		},
		"required": ["action"]
	}`)
}

type goModParams struct {
	Action string   `json:"action"`
	Module string   `json:"module"`
	Flags  []string `json:"flags"`
	DryRun bool     `json:"dry_run"`
}

type goModModule struct {
	Path      string `json:"path"`
	Version   string `json:"version"`
	Indirect  bool   `json:"indirect"`
	Main      bool   `json:"main"`
	Dir       string `json:"dir,omitempty"`
	GoVersion string `json:"go_version,omitempty"`
}

type goModResult struct {
	Action  string        `json:"action"`
	Success bool          `json:"success"`
	Output  string        `json:"output"`
	Stderr  string        `json:"stderr"`
	Modules []goModModule `json:"modules,omitempty"`
	Summary string        `json:"summary,omitempty"`
}

// IsDangerous reports whether the action rewrites go.mod/go.sum. tidy, add,
// remove and upgrade do; verify, graph, why and list only read.
func (t *GoModTool) IsDangerous(argsJSON string) bool {
	var params struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &params); err != nil {
		return true
	}
	// dry_run turns every action into a report: tidy prints the diff it would
	// apply, add/remove/upgrade report versions, and nothing is written.
	if toolcontract.DryRun(argsJSON) {
		return false
	}
	switch params.Action {
	case "verify", "graph", "why", "list":
		return false
	default:
		return true
	}
}

func (t *GoModTool) Execute(ctx context.Context, args string) (string, error) {
	var params goModParams
	if err := StrictToolArgs("go_mod", t.Schema(), args, &params); err != nil {
		return "", err
	}

	result := &goModResult{Action: params.Action}

	if err := rejectGoModFlags(params.Flags); err != nil {
		return "", err
	}

	switch params.Action {
	case "tidy":
		t.runTidy(ctx, params, result)
	case "verify":
		t.runVerify(ctx, params, result)
	case "graph":
		t.runGraph(ctx, params, result)
	case "why":
		t.runWhy(ctx, params, result)
	case "list":
		t.runList(ctx, params, result)
	case "add":
		t.runAdd(ctx, params, result)
	case "remove":
		t.runRemove(ctx, params, result)
	case "upgrade":
		t.runUpgrade(ctx, params, result)
	default:
		return "", fmt.Errorf("go_mod: unknown action %q", params.Action)
	}

	if params.DryRun {
		result.Summary = "dry_run: no changes were made to go.mod"
	}

	outBytes, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return "", fmt.Errorf("go_mod: encode result: %w", err)
	}
	if !result.Success {
		// A nil error means the operation succeeded, full stop (tools.go).
		// The error carries the diagnostic because the agent loop replaces a
		// failed tool result with the error text.
		detail := strings.TrimSpace(result.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(result.Output)
		}
		if detail == "" {
			detail = "command failed"
		}
		return string(outBytes), fmt.Errorf("go_mod: %s failed: %s", params.Action, detail)
	}
	return string(outBytes), nil
}

func (t *GoModTool) runTidy(ctx context.Context, params goModParams, result *goModResult) {
	cmdArgs := []string{"mod", "tidy", "-v"}
	if params.DryRun {
		cmdArgs = append(cmdArgs, "-diff")
	}
	cmdArgs = append(cmdArgs, params.Flags...)
	out, errOut, err := t.runGo(ctx, cmdArgs...)
	recordGoResult(result, out, errOut, err)
}

func (t *GoModTool) runVerify(ctx context.Context, params goModParams, result *goModResult) {
	cmdArgs := append([]string{"mod", "verify"}, params.Flags...)
	out, errOut, err := t.runGo(ctx, cmdArgs...)
	recordGoResult(result, out, errOut, err)

	// Parse: each line is "module-path version" (success) or "module-path version: error"
	if result.Success {
		for _, line := range strings.Split(result.Output, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "all modules verified") {
				continue
			}
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				m := goModModule{Path: parts[0], Version: strings.TrimSuffix(parts[1], ":")}
				result.Modules = append(result.Modules, m)
			}
		}
	}
}

func (t *GoModTool) runGraph(ctx context.Context, params goModParams, result *goModResult) {
	cmdArgs := append([]string{"mod", "graph"}, params.Flags...)
	out, errOut, err := t.runGo(ctx, cmdArgs...)
	recordGoResult(result, out, errOut, err)

	// Parse: "module@version dependency@version"
	if result.Success {
		for _, line := range strings.Split(result.Output, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			result.Modules = append(result.Modules, goModModule{Path: line})
		}
	}
}

func (t *GoModTool) runWhy(ctx context.Context, params goModParams, result *goModResult) {
	if params.Module == "" {
		result.Success = false
		result.Stderr = "module is required for 'why' action"
		return
	}
	cmdArgs := append([]string{"mod", "why", "-m", "--", params.Module}, params.Flags...)
	out, errOut, err := t.runGo(ctx, cmdArgs...)
	recordGoResult(result, out, errOut, err)
	result.Summary = result.Output
}

func (t *GoModTool) runList(ctx context.Context, params goModParams, result *goModResult) {
	cmdArgs := append([]string{"list", "-m", "-json", "all"}, params.Flags...)
	out, errOut, err := t.runGo(ctx, cmdArgs...)
	recordGoResult(result, out, errOut, err)

	// go list -json all outputs concatenated JSON objects, not an array.
	if !result.Success {
		return
	}
	raw := result.Output
	var modules []goModModule

	decoder := json.NewDecoder(strings.NewReader(raw))
	const maxModules = 200
	for decoder.More() && len(modules) < maxModules {
		var m goModModule
		if err := decoder.Decode(&m); err == nil {
			modules = append(modules, m)
		}
	}
	if len(modules) == maxModules && decoder.More() {
		result.Summary = fmt.Sprintf("showing first %d modules (truncated)", maxModules)
	}
	result.Modules = modules
}

func (t *GoModTool) runAdd(ctx context.Context, params goModParams, result *goModResult) {
	if params.Module == "" {
		result.Success = false
		result.Stderr = "module is required for 'add' action"
		return
	}
	if params.DryRun {
		// Preview: resolve what the real command picks, read-only. The
		// query strips any @ref (versions are what we are asking for) and
		// the rendered command mirrors the real run including flags. The
		// go.sum effects of a real run are not previewed.
		out, errOut, err := t.runGo(ctx, "list", "-m", "-versions", strings.SplitN(params.Module, "@", 2)[0])
		if err != nil {
			result.Success = false
			result.Stderr = fmt.Sprintf("go_mod: dry_run could not resolve %s: %v\n%s", params.Module, err, errOut)
			return
		}
		mod := params.Module
		if !strings.Contains(mod, "@") {
			mod += "@latest"
		}
		args := append([]string{"get", "--", mod}, params.Flags...)
		result.Output = fmt.Sprintf("would run: go %s\navailable versions of %s: %s", strings.Join(args, " "), params.Module, strings.TrimSpace(out))
		result.Success = true
		return
	}
	mod := params.Module
	if !strings.Contains(mod, "@") {
		mod = mod + "@latest"
	}
	cmdArgs := append([]string{"get", "--", mod}, params.Flags...)
	out, errOut, err := t.runGo(ctx, cmdArgs...)
	recordGoResult(result, out, errOut, err)
}

func (t *GoModTool) runRemove(ctx context.Context, params goModParams, result *goModResult) {
	if params.Module == "" {
		result.Success = false
		result.Stderr = "module is required for 'remove' action"
		return
	}
	if params.DryRun {
		// Preview: report the current requirement read-only. `go list -m
		// <mod>` fails locally when the module is not in the build list,
		// which is itself the useful answer — any other failure is an
		// execution error and must not be dressed up as "not required".
		query := strings.SplitN(params.Module, "@", 2)[0]
		out, errOut, err := t.runGo(ctx, "list", "-m", query)
		args := append([]string{"get", "--", params.Module + "@none"}, params.Flags...)
		if err != nil {
			if strings.Contains(errOut, "not a known dependency") {
				result.Output = fmt.Sprintf("would run: go %s && go mod tidy\n%s is not currently required", strings.Join(args, " "), params.Module)
				result.Success = true
				return
			}
			result.Success = false
			result.Stderr = fmt.Sprintf("go_mod: dry_run could not list module state: %v\n%s", err, errOut)
			return
		}
		result.Output = fmt.Sprintf("would run: go %s && go mod tidy\ncurrently required: %s", strings.Join(args, " "), strings.TrimSpace(out))
		result.Success = true
		return
	}
	cmdArgs := append([]string{"get", "--", params.Module + "@none"}, params.Flags...)
	out, errOut, err := t.runGo(ctx, cmdArgs...)
	recordGoResult(result, out, errOut, err)
	if err != nil {
		// The mutation did not happen; tidying would only obscure the cause.
		return
	}

	// Follow up with tidy. A tidy failure means the module state is not
	// actually clean, so the mutation cannot be reported as success.
	tidyArgs := []string{"mod", "tidy"}
	tidyOut, tidyErrOut, tidyErr := t.runGo(ctx, tidyArgs...)
	if tidyErr != nil {
		recordTidyFailure(result, "tidy after remove", tidyOut, tidyErrOut, tidyErr)
	}
}

func (t *GoModTool) runUpgrade(ctx context.Context, params goModParams, result *goModResult) {
	if params.DryRun {
		// Preview: list the current versions read-only. Which versions a
		// real upgrade resolves is decided by that run's module graph, so
		// the preview says so instead of inventing a result. The query
		// strips any @ref; the rendered command mirrors the real run.
		query := params.Module
		if query != "" {
			query = strings.SplitN(query, "@", 2)[0]
		}
		listArgs := []string{"list", "-m", "all"}
		if query != "" {
			listArgs = []string{"list", "-m", query}
		}
		out, errOut, err := t.runGo(ctx, listArgs...)
		if err != nil {
			result.Success = false
			result.Stderr = fmt.Sprintf("go_mod: dry_run could not list module state: %v\n%s", err, errOut)
			return
		}
		var cmdArgs []string
		if params.Module != "" {
			cmdArgs = append([]string{"get", "-u", "--", params.Module}, params.Flags...)
		} else {
			cmdArgs = append([]string{"get", "-u", "./..."}, params.Flags...)
		}
		result.Output = fmt.Sprintf("would run: go %s && go mod tidy\ncurrent versions:\n%s\nresulting versions are resolved by the upgrade run itself", strings.Join(cmdArgs, " "), strings.TrimSpace(out))
		result.Success = true
		return
	}
	var cmdArgs []string
	if params.Module != "" {
		cmdArgs = append([]string{"get", "-u", "--", params.Module}, params.Flags...)
	} else {
		cmdArgs = append([]string{"get", "-u", "./..."}, params.Flags...)
	}
	out, errOut, err := t.runGo(ctx, cmdArgs...)
	recordGoResult(result, out, errOut, err)
	if err != nil {
		return
	}

	// Follow up with tidy. See runRemove: a failed tidy flips success.
	tidyArgs := []string{"mod", "tidy"}
	tidyOut, tidyErrOut, tidyErr := t.runGo(ctx, tidyArgs...)
	if tidyErr != nil {
		recordTidyFailure(result, "tidy after upgrade", tidyOut, tidyErrOut, tidyErr)
	}
}

// denyGoModFlags are the go flags that change which files or directory the
// command operates on outside the call's declared intent. -C moves the working
// directory; -modfile points the build at a different module file. Both turn a
// "mutate go.mod here" call into a write somewhere the caller did not name.
var denyGoModFlags = map[string]bool{"C": true, "modfile": true}

func rejectGoModFlags(flags []string) error {
	for _, flag := range flags {
		name := strings.TrimLeft(flag, "-")
		if i := strings.IndexAny(name, "="); i >= 0 {
			name = name[:i]
		}
		if denyGoModFlags[name] {
			return fmt.Errorf("go_mod: flag %q is refused — it changes the directory or module file the command operates on", flag)
		}
	}
	return nil
}
