package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"

	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/types"
)

// PowerShellTool runs a PowerShell command and returns its stdout.
// It tries pwsh (PowerShell 7+, cross-platform) first, then falls back
// to powershell (Windows PowerShell 5.1).
//
// Execution goes through the workspace, so the command runs in the session's
// working directory. PowerShell is a host facility, so this tool refuses an
// isolated workspace rather than running the command elsewhere.
type PowerShellTool struct {
	PV *PathValidator
	WS Workspace
}

var (
	_ PathValidatorSetter = (*PowerShellTool)(nil)
	_ WorkspaceSetter     = (*PowerShellTool)(nil)
)

func (t *PowerShellTool) SetPathValidator(pv *PathValidator) { t.PV = pv }
func (t *PowerShellTool) SetWorkspace(ws Workspace)          { t.WS = ws }

func (t *PowerShellTool) Name() string { return "powershell" }
func (t *PowerShellTool) Description() string {
	return prompts.ToolDescription("powershell")
}

func (t *PowerShellTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"command": {"type": "string", "description": "The PowerShell command to execute"},
			"timeout": {"type": "integer", "minimum": 1, "maximum": 600, "description": "Timeout in seconds (default 120; values above 600 are clamped)"}
		},
		"required": ["command"]
	}`)
}

func (t *PowerShellTool) IsDangerous(argsJSON string) bool { return true }

// psExecutable returns the best available PowerShell executable, or "" if
// neither pwsh nor powershell is on PATH.
func psExecutable() string {
	if _, err := exec.LookPath("pwsh"); err == nil {
		return "pwsh"
	}
	if _, err := exec.LookPath("powershell"); err == nil {
		return "powershell"
	}
	return ""
}

func (t *PowerShellTool) Execute(ctx context.Context, args string) (string, error) {
	var params struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}
	if err := StrictToolArgs("powershell", t.Schema(), args, &params); err != nil {
		return "", err
	}
	if params.Command == "" {
		return "", fmt.Errorf("powershell: command is required")
	}
	toolcontract.SetSupervisionMeta(ctx, types.SupervisionKeyShellMayMutate, powershellMayMutate(params.Command))

	if isDangerous(params.Command) {
		return "", fmt.Errorf("powershell: command matches a dangerous pattern; refused")
	}

	timeout := resolveShellTimeout(params.Timeout)

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ws := workspaceOf(t.WS, t.PV)
	// PowerShell is a host facility; there is no PowerShell inside a Linux
	// sandbox, so fail clearly rather than running the command somewhere else.
	if err := requireLocal(ws, "powershell"); err != nil {
		return "", err
	}

	exe := psExecutable()
	if exe == "" {
		return "", fmt.Errorf("powershell: not installed (no pwsh or powershell on PATH)")
	}

	res, err := ws.Exec(ctx, ExecRequest{
		Command: exe,
		Args:    []string{"-NoProfile", "-NonInteractive", "-Command", params.Command},
	})
	if ctx.Err() == context.DeadlineExceeded {
		return "", shellTimeoutError("powershell", timeout)
	}
	output := truncateOutput([]byte(res.Stdout))
	if err != nil {
		return "", fmt.Errorf("powershell: %w\n%s", err, string(output))
	}
	return string(output), nil
}
