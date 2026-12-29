package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/goatherdai/yaah/internal/commandgate"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/wake"
)

// wakeCommandCall is the portion of a watch/wait_for call that can execute a
// shell command. Handle is resolved before classification so a resume cannot
// hide a command predicate behind an opaque token.
type wakeCommandCall struct {
	Action string `json:"action"`
	On     string `json:"on"`
	Handle string `json:"handle"`
}

// resolveWakeCommand returns the exact target evalCommand executes. The
// boolean reports a command source; err means the call cannot be classified
// safely and must fail closed. Non-command predicates return ("", false, nil)
// after their source has been validated.
func resolveWakeCommand(call wakeCommandCall) (string, bool, error) {
	on := call.On
	if call.Handle != "" {
		spec, err := wake.HandleSpec(call.Handle)
		if err != nil {
			return "", false, err
		}
		if on != "" && on != spec.On {
			return "", false, fmt.Errorf("handle names %q, not %q", spec.On, on)
		}
		on = spec.On
	}
	src, target, err := wake.ParseOn(on)
	if err != nil {
		return "", false, err
	}
	if src != wake.SourceCommand {
		return "", false, nil
	}
	return target, true, nil
}

func assessWakeCommand(call wakeCommandCall) toolcontract.CommandAssessment {
	command, isCommand, err := resolveWakeCommand(call)
	if err != nil {
		return commandArgumentAsk("invalid wake predicate: " + err.Error())
	}
	if !isCommand {
		return toolcontract.CommandAssessment{Verdict: commandgate.Allow}
	}
	return assessShellCommand(command)
}

// permissionResource returns the command a rule should match. Non-command
// predicates deliberately retain name-only matching.
func wakePermissionResource(argsJSON string) (string, bool) {
	var call wakeCommandCall
	if err := json.Unmarshal([]byte(argsJSON), &call); err != nil {
		return "", false
	}
	command, isCommand, err := resolveWakeCommand(call)
	if err != nil || !isCommand {
		return "", false
	}
	return command, true
}

func (t *WatchTool) AssessCommand(argsJSON string) toolcontract.CommandAssessment {
	var call wakeCommandCall
	if err := json.Unmarshal([]byte(argsJSON), &call); err != nil {
		return commandArgumentAsk("invalid watch arguments: " + err.Error())
	}
	switch call.Action {
	case "list", "cancel":
		return toolcontract.CommandAssessment{Verdict: commandgate.Allow}
	case "arm":
		return assessWakeCommand(call)
	default:
		return commandArgumentAsk("unknown watch action")
	}
}

func (t *WatchTool) PermissionResource(argsJSON string) (string, bool) {
	var call wakeCommandCall
	if err := json.Unmarshal([]byte(argsJSON), &call); err != nil || call.Action != "arm" {
		return "", false
	}
	return wakePermissionResource(argsJSON)
}

func (t *WaitForTool) AssessCommand(argsJSON string) toolcontract.CommandAssessment {
	var call wakeCommandCall
	if err := json.Unmarshal([]byte(argsJSON), &call); err != nil {
		return commandArgumentAsk("invalid wait_for arguments: " + err.Error())
	}
	if call.On == "" && call.Handle == "" {
		return commandArgumentAsk("wait_for predicate is required")
	}
	return assessWakeCommand(call)
}

func (t *WaitForTool) PermissionResource(argsJSON string) (string, bool) {
	return wakePermissionResource(argsJSON)
}

// enforceWakeCommandCall is the tool-boundary check shared with bash and
// background_process. A certain deny is terminal even with a grant; an
// uncertain command needs this exact raw call's human approval.
func enforceWakeCommandCall(ctx context.Context, toolName, args string, assessment toolcontract.CommandAssessment) (approved bool, err error) {
	switch assessment.Verdict {
	case commandgate.Deny:
		return false, fmt.Errorf("%s: command matches a dangerous pattern (%s); refused", toolName, assessment.Denial.String())
	case commandgate.Ask:
		if !shellCommandGrantPresent(ctx, toolName, args) {
			return false, fmt.Errorf("%s: command needs human approval for this exact call (%s); refused", toolName, assessment.Denial.String())
		}
		return true, nil
	default:
		return false, nil
	}
}

// wakeExecCallIdentity carries the raw call identity into the predicate poll
// path. Manager.Wait derives its polling context from the tool-call context;
// persistent watches instead carry a command-bound durable approval.
type wakeExecCallIdentity struct {
	callID string
	name   string
	args   string
}

type wakeExecCallKey struct{}

func withWakeExecCall(ctx context.Context, callID, name, args string) context.Context {
	if callID == "" {
		return ctx
	}
	return context.WithValue(ctx, wakeExecCallKey{}, wakeExecCallIdentity{callID: callID, name: name, args: args})
}

func wakeExecCallFromContext(ctx context.Context) (wakeExecCallIdentity, bool) {
	id, ok := ctx.Value(wakeExecCallKey{}).(wakeExecCallIdentity)
	return id, ok
}

// authorizeWakeExec re-assesses immediately before every command evaluation.
// This catches pre-fix persisted watches, classifier drift, and any caller
// that reaches the dependency without going through a tool's Execute method.
func authorizeWakeExec(ctx context.Context, command string) error {
	assessment := assessShellCommand(command)
	switch assessment.Verdict {
	case commandgate.Deny:
		return fmt.Errorf("wake command matches a dangerous pattern (%s); refused", assessment.Denial.String())
	case commandgate.Ask:
		if digest := wake.WatchCommandApproval(ctx); digest != "" && digest == wake.CommandDigest(command) {
			return nil
		}
		if id, ok := wakeExecCallFromContext(ctx); ok && shellCommandGrantPresent(ctx, id.name, id.args) {
			// ApprovedCallMatches also checks the call id attached to ctx;
			// withWakeExecCall only installs non-empty dispatch identities.
			if toolcontract.ApprovedCallMatches(ctx, id.callID, id.name, id.args) {
				return nil
			}
		}
		return fmt.Errorf("wake command needs human approval (%s); refused", assessment.Denial.String())
	default:
		return nil
	}
}
