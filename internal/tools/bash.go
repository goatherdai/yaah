package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/goatherdai/yaah/internal/commandgate"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/types"
)

// BashTool runs a shell command and returns its stdout.
//
// Execution goes through the workspace, so the same tool runs on the host during
// a normal session and inside an isolated substrate (a git worktree, or a
// container) when a supervised run asks for one. The workspace supplies the
// working directory and the shell; the tool supplies the command. Containment is
// NOT enforced for shell commands.
type BashTool struct {
	PV *PathValidator
	WS Workspace
}

var (
	_ PathValidatorSetter = (*BashTool)(nil)
	_ WorkspaceSetter     = (*BashTool)(nil)
)

func (t *BashTool) SetPathValidator(pv *PathValidator) { t.PV = pv }
func (t *BashTool) SetWorkspace(ws Workspace)          { t.WS = ws }

func (t *BashTool) Name() string        { return "bash" }
func (t *BashTool) Description() string { return prompts.ToolDescription("bash") }

func (t *BashTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"command": {"type": "string", "description": "The shell command to execute"},
			"timeout": {"type": "integer", "minimum": 1, "maximum": 600, "description": "Timeout in seconds (default 120; values above 600 are clamped)"}
		},
		"required": ["command"]
	}`)
}

func (t *BashTool) IsDangerous(argsJSON string) bool { return true }

// AssessCommand exposes the same combined AST/structural assessment to the
// authorization layer that Execute enforces at the tool boundary.
func (t *BashTool) AssessCommand(argsJSON string) toolcontract.CommandAssessment {
	var params struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &params); err != nil {
		return commandArgumentAsk("invalid bash arguments: " + err.Error())
	}
	if params.Command == "" {
		return commandArgumentAsk("bash command is required")
	}
	return assessShellCommand(params.Command)
}

func (t *BashTool) Execute(ctx context.Context, args string) (string, error) {
	var params struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}
	if err := StrictToolArgs("bash", t.Schema(), args, &params); err != nil {
		return "", err
	}
	if params.Command == "" {
		return "", fmt.Errorf("bash: command is required")
	}
	// Report a possible workspace mutation on the per-execution supervision
	// sink. The intent-loop reads it instead of guessing from the tool name,
	// so read-only shell turns stay non-progress (yaah-0sev).
	toolcontract.SetSupervisionMeta(ctx, types.SupervisionKeyShellMayMutate, shellMayMutate(args))

	// The tool boundary re-checks the exact command even after authorization.
	// Certain denies stay terminal; uncertainty needs the grant for this exact
	// raw call, so direct execution and sub-agents fail closed without one.
	assessment := assessShellCommand(params.Command)
	switch assessment.Verdict {
	case commandgate.Deny:
		return "", fmt.Errorf("bash: command matches a dangerous pattern (%s); refused (enable approval gating for real protection)", assessment.Denial)
	case commandgate.Ask:
		if !shellCommandGrantPresent(ctx, t.Name(), args) {
			return "", fmt.Errorf("bash: command needs human approval for this exact call (%s); refused", assessment.Denial)
		}
	}

	timeout := resolveShellTimeout(params.Timeout)

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// The workspace owns shell selection and the working directory; the tool
	// supplies only the command text.
	ws := workspaceOf(t.WS, t.PV)
	res, err := ws.Exec(ctx, shellCommand(ws, params.Command))
	if ctx.Err() == context.DeadlineExceeded {
		return "", shellTimeoutError("bash", timeout)
	}
	output := truncateOutput([]byte(res.Stdout))
	if err != nil {
		return "", fmt.Errorf("bash: %w\n%s", err, string(output))
	}
	return string(output), nil
}
