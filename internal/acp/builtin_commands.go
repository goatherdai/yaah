package acp

// builtin_commands.go owns the server-side built-in command catalog and its
// prompt routing. Built-ins are defined here — not in the TUI's
// tview-dependent command package — so every ACP client gets the same
// typeahead entries, and the JSON-RPC methods (session/compact, session/cancel,
// session/steer, session/followup, session/set_config_option) stay the
// canonical API: the commands are typed aliases over the same operations.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/jsonrpc"
)

// builtinCommand is one reserved slash command. Input describes the
// argument shape for a client's palette (nil = no arguments).
type builtinCommand struct {
	name        string
	description string
	input       *AvailableCommandInput
	hidden      bool // executable compatibility alias, omitted from client typeaheads
}

// builtinCommands is the reserved catalog, in advertisement order. A
// skill discovered under one of these names is skipped in the advertised
// palette (refreshAvailableCommands), so a skill cannot change a
// built-in's behavior.
var builtinCommands = []builtinCommand{
	{
		name:        "compact",
		description: "Compact the session's conversation context",
	},
	{
		name:        "stop",
		description: "Cancel the in-flight turn",
		hidden:      true, // clients expose session/cancel through their Stop button
	},
	{
		name:        "steer",
		description: "Redirect the running turn",
		input:       &AvailableCommandInput{Hint: "steering guidance for the running turn"},
	},
	{
		name:        "followup",
		description: "Queue a follow-up prompt for after the running turn",
		input:       &AvailableCommandInput{Hint: "prompt to run after the current turn"},
	},
	{
		name:        "model",
		description: "Show or switch the model",
		input:       &AvailableCommandInput{Hint: "<provider>/<model>"},
	},
	{
		name:        "agent",
		description: "Show or switch the agent persona",
		input:       &AvailableCommandInput{Hint: "persona name"},
	},
	{
		name:        "mode",
		description: "Show or switch the mode (build or plan)",
		input:       &AvailableCommandInput{Hint: "build or plan"},
	},
	{
		name:        "roles",
		description: "Reload the role registry",
	},
	{
		name:        "workflow",
		description: "List runnable workflows, or start one (list | run <name>)",
		input:       &AvailableCommandInput{Hint: "list | run <name>"},
	},
}

// builtinCommandNames is the reserved-name set used to keep skills from
// shadowing a built-in.
var builtinCommandNames = func() map[string]bool {
	out := make(map[string]bool, len(builtinCommands))
	for _, c := range builtinCommands {
		out[c.name] = true
	}
	return out
}()

// builtinCommandsFor renders the reserved catalog for the palette. The
// /workflow command is advertised only when the session carries the
// workflowLauncher seam, so the palette never promises an operation the
// session cannot execute.
func builtinCommandsFor(sess Session) []AvailableCommand {
	_, canWorkflow := sess.(workflowLauncher)
	out := make([]AvailableCommand, 0, len(builtinCommands))
	for _, c := range builtinCommands {
		if c.hidden || (c.name == workflowCommandName && !canWorkflow) {
			continue
		}
		out = append(out, AvailableCommand{
			Name:        c.name,
			Description: c.description,
			Input:       c.input,
		})
	}
	return out
}

// splitCommandPrompt splits a prompt into its command name and remaining
// argument text. Both the ACP-standard /name spelling and the TUI-style :name
// alias are accepted; ok requires a non-empty name.
func splitCommandPrompt(prompt string) (name, args string, ok bool) {
	if len(prompt) < 2 || (prompt[0] != '/' && prompt[0] != ':') {
		return "", "", false
	}
	trimmed := prompt[1:]
	name, args = trimmed, ""
	if i := strings.IndexAny(trimmed, " \t\r\n"); i >= 0 {
		name, args = trimmed[:i], strings.TrimSpace(trimmed[i:])
	}
	if name == "" {
		return "", "", false
	}
	return name, args, true
}

// roleReloader is the optional session capability behind /roles: reload
// the role registry from the session's search paths. *agentSession in
// cmd/yaah satisfies it.
type roleReloader interface {
	ReloadRoles()
}

// workflowCommandName is the reserved name of the workflow command pair.
const workflowCommandName = "workflow"

// workflowLauncher is the optional session capability behind /workflow
// (ACP-16): discovery of the runnable documents and the guarded
// asynchronous launch of one run — the shared driver in cmd/yaah
// (workflow_launch.go) that the TUI's :workflow pair also drives, so
// resolution, the mode floor, and the single-flight gate behave
// identically on both surfaces. Progress and the run report reach the
// control channel, so they translate through the Phase 3 paths
// (yaah/workflow_progress notification, readable report chunk).
type workflowLauncher interface {
	WorkflowSpecs() ([]control.WorkflowListEntry, error)
	LaunchWorkflow(spec string) (string, error)
}

// routeBuiltinCommand executes a built-in command arriving as a
// session/prompt. It runs BEFORE the single-flight rejection so
// turn-targeting commands (stop, steer, followup) are not refused as
// busy. handled reports whether the prompt was consumed as a command;
// when false, prompt is the text to run as an ordinary prompt (the
// follow-up-while-idle rewrite). A command response keeps the
// session/prompt result schema: PromptResult with stopReason end_turn,
// and errors carry the operation's own code.
func (s *Server) routeBuiltinCommand(
	ctx context.Context,
	msg jsonrpc.Message,
	prompt string,
	sendUpdate updateSender,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) (handled bool, runPrompt string) {
	name, args, isCommand := splitCommandPrompt(prompt)
	if !isCommand || !builtinCommandNames[name] {
		return false, prompt
	}
	sessionID := sessionIDOfPrompt(msg)
	if sessionID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "sessionId is required")
		return true, ""
	}
	s.mu.Lock()
	st, live := s.sessions[sessionID]
	s.mu.Unlock()
	if !live {
		respErr(msg.ID, codeResourceNotFound, "unknown session id (call session/new first)")
		return true, ""
	}
	switch name {
	case "compact":
		// Same operation as session/compact: asynchronous start, busy
		// when a turn or another compaction holds the session. The
		// response keeps this request's schema (a prompt result).
		s.startCompaction(msg, st, PromptResult{StopReason: StopEndTurn}, respOK, respErr)
	case "stop":
		// Same operation as session/cancel: idempotent — a stop with
		// nothing in flight succeeds without side effects.
		s.cancelTurn(sessionID)
		respOK(msg.ID, PromptResult{StopReason: StopEndTurn})
	case "steer":
		// Same operation as session/steer: the running turn is the
		// target, so an idle session is refused (TUI parity).
		if args == "" {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "text is required")
			return true, ""
		}
		if code, message := s.opQueuedText(st, "steer", args); code != 0 {
			respErr(msg.ID, code, message)
			return true, ""
		}
		respOK(msg.ID, PromptResult{StopReason: StopEndTurn})
	case "followup":
		if args == "" {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "text is required")
			return true, ""
		}
		// TUI parity: while a turn runs, queue like session/followup;
		// while idle, a follow-up is just the next prompt.
		s.mu.Lock()
		running := st.run != nil && st.run.cancel != nil
		s.mu.Unlock()
		if !running {
			return false, args
		}
		if code, message := s.opQueuedText(st, "followup", args); code != 0 {
			respErr(msg.ID, code, message)
			return true, ""
		}
		respOK(msg.ID, PromptResult{StopReason: StopEndTurn})
	case "model", "agent", "mode":
		// Typed aliases over session/set_config_option. With an
		// argument they switch; bare, they re-emit the selector set
		// (the picker interface) without changing anything.
		configID := map[string]string{
			"model": ConfigOptionModelID,
			"agent": ConfigOptionAgentID,
			"mode":  ConfigOptionModeID,
		}[name]
		if args == "" {
			s.sendConfigOptionUpdate(ctx, st, sendUpdate)
			respOK(msg.ID, PromptResult{StopReason: StopEndTurn})
			return true, ""
		}
		if _, code, message := s.applyConfigOption(ctx, st, configID, args, sendUpdate); code != 0 {
			respErr(msg.ID, code, message)
			return true, ""
		}
		respOK(msg.ID, PromptResult{StopReason: StopEndTurn})
	case "roles":
		reloader, supported := st.sess.(roleReloader)
		if !supported {
			respErr(msg.ID, jsonrpc.CodeMethodNotFound, "role reload is not supported by this session")
			return true, ""
		}
		reloader.ReloadRoles()
		respOK(msg.ID, PromptResult{StopReason: StopEndTurn})
	case workflowCommandName:
		// Deterministic, model-free workflow operations over the shared
		// driver: list renders the discovered specs as one readable
		// chunk before the response, run starts the run asynchronously
		// (progress and the report arrive as session/update, so the
		// response returns as soon as the run is armed).
		launcher, supported := st.sess.(workflowLauncher)
		if !supported {
			respErr(msg.ID, jsonrpc.CodeMethodNotFound, "workflow commands are not supported by this session")
			return true, ""
		}
		sub, rest, _ := strings.Cut(args, " ")
		switch sub {
		case "list":
			specs, err := launcher.WorkflowSpecs()
			if err != nil {
				respErr(msg.ID, jsonrpc.CodeInternal, "workflow list: "+err.Error())
				return true, ""
			}
			sendUpdate(st.id, ChunkUpdate{
				SessionUpdate: UpdateAgentMessageChunk,
				Content:       textContent(workflowListText(specs)),
			})
			respOK(msg.ID, PromptResult{StopReason: StopEndTurn})
		case "run":
			if rest == "" {
				respErr(msg.ID, jsonrpc.CodeInvalidParams, "workflow name or path is required: /workflow run <name>")
				return true, ""
			}
			resolved, err := launcher.LaunchWorkflow(rest)
			if err != nil {
				respErr(msg.ID, jsonrpc.CodeInvalidParams, err.Error())
				return true, ""
			}
			sendUpdate(st.id, ChunkUpdate{
				SessionUpdate: UpdateAgentMessageChunk,
				Content:       textContent(text("workflow run started: %s", resolved)),
			})
			respOK(msg.ID, PromptResult{StopReason: StopEndTurn})
		default:
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "usage: /workflow list | /workflow run <name>")
		}
	default:
		// builtinCommandNames admitted a name with no case: unreachable
		// unless the table and this switch drift. Refuse rather than
		// run it as an ordinary prompt.
		respErr(msg.ID, jsonrpc.CodeInvalidParams, fmt.Sprintf("unknown built-in command %q", name))
	}
	return true, ""
}

// sessionIDOfPrompt extracts sessionId from a session/prompt request's
// raw params without a full unmarshal (the caller already rendered the
// prompt blocks).
func sessionIDOfPrompt(msg jsonrpc.Message) string {
	var p struct {
		SessionID string `json:"sessionId"`
	}
	if len(msg.Params) > 0 {
		_ = json.Unmarshal(msg.Params, &p)
	}
	return p.SessionID
}
