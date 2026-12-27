package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/goatherdai/yaah/internal/acp/wire"
	"github.com/goatherdai/yaah/internal/jsonrpc"
)

// ACPClient is the typed client surface over WorkspaceService's generic
// Call/Notify transport. Its DTOs mirror the shapes yaah's ACP server emits;
// keeping them here (rather than importing internal/acp) preserves the thin
// client boundary and keeps the desktop module free of the engine graph.
type ACPClient struct {
	svc *WorkspaceService
}

func NewACPClient(svc *WorkspaceService) *ACPClient { return &ACPClient{svc: svc} }

// normalizeCommandPrompt lets a desktop running against an older yaah sidecar
// use TUI-style colon commands. Newer servers accept ':' directly, while older
// ones already route the ACP-standard slash spelling. Punctuation such as ":)"
// remains ordinary prompt text.
func normalizeCommandPrompt(prompt string) string {
	if !strings.HasPrefix(prompt, ":") {
		return prompt
	}
	body := strings.TrimPrefix(prompt, ":")
	name := body
	if i := strings.IndexAny(name, " \t\r\n"); i >= 0 {
		name = name[:i]
	}
	letter := false
	for _, r := range name {
		switch {
		case unicode.IsLetter(r):
			letter = true
		case unicode.IsDigit(r), r == '-', r == '_':
		default:
			return prompt
		}
	}
	if !letter {
		return prompt
	}
	return "/" + body
}

type ConfigSelectOption struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type ConfigOption struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Description  string               `json:"description,omitempty"`
	Category     string               `json:"category,omitempty"`
	Type         string               `json:"type"`
	CurrentValue string               `json:"currentValue,omitempty"`
	Options      []ConfigSelectOption `json:"options,omitempty"`
}

type SessionSummary struct {
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd,omitempty"`
	Title     string `json:"title,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	Meta      struct {
		MessageCount int `json:"messageCount,omitempty"`
	} `json:"_meta,omitempty"`
}

type SessionListResult struct {
	Sessions   []SessionSummary `json:"sessions"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

type SessionNewResult struct {
	SessionID     string         `json:"sessionId"`
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
}

type SessionLoadResult struct {
	ConfigOptions []ConfigOption `json:"configOptions,omitempty"`
}

type PromptResult struct {
	StopReason string `json:"stopReason"`
}

type QueuedResult struct {
	QueuedID string `json:"queuedId,omitempty"`
}

type MovedResult struct {
	Moved bool `json:"moved"`
}

type UnqueuedResult struct {
	Removed bool   `json:"removed"`
	Kind    string `json:"kind,omitempty"`
}

type WorkflowInfo struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type WorkflowListResult struct {
	Workflows []WorkflowInfo `json:"workflows"`
}

func (c *ACPClient) WorkflowList(ctx context.Context, workspaceID, cwd string) (WorkflowListResult, error) {
	var out WorkflowListResult
	params := struct {
		Cwd string `json:"cwd,omitempty"`
	}{Cwd: cwd}
	if err := c.call(ctx, workspaceID, "workflow/list", params, &out); err != nil {
		return out, err
	}
	if out.Workflows == nil {
		out.Workflows = []WorkflowInfo{}
	}
	return out, nil
}

type ToolCall struct {
	ToolCallID string          `json:"toolCallId"`
	Title      string          `json:"title,omitempty"`
	Kind       string          `json:"kind,omitempty"`
	Status     string          `json:"status,omitempty"`
	Content    json.RawMessage `json:"content,omitempty"`
	Locations  json.RawMessage `json:"locations,omitempty"`
}

type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

type PermissionRequest struct {
	SessionID string             `json:"sessionId"`
	ToolCall  ToolCall           `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

type ElicitationRequest struct {
	Message         string          `json:"message"`
	Mode            string          `json:"mode"`
	SessionID       string          `json:"sessionId"`
	RequestedSchema json.RawMessage `json:"requestedSchema"`
}

func (c *ACPClient) call(ctx context.Context, workspaceID, method string, params, out any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("%s: marshal params: %w", method, err)
	}
	resp, err := c.svc.Call(ctx, workspaceID, method, raw)
	if err != nil {
		return err
	}
	if out != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("%s: decode result: %w", method, err)
		}
	}
	return nil
}

func (c *ACPClient) SessionList(ctx context.Context, workspaceID, cwd, cursor string) (SessionListResult, error) {
	var out SessionListResult
	params := struct {
		Cwd    string `json:"cwd,omitempty"`
		Cursor string `json:"cursor,omitempty"`
	}{cwd, cursor}
	err := c.call(ctx, workspaceID, "session/list", params, &out)
	return out, err
}

func (c *ACPClient) SessionNew(ctx context.Context, workspaceID, cwd string, mcp []wire.McpServerRef) (SessionNewResult, error) {
	var out SessionNewResult
	err := c.call(ctx, workspaceID, "session/new", wire.SessionNewParams{Cwd: cwd, McpServers: mcp}, &out)
	return out, err
}

func (c *ACPClient) SessionLoad(ctx context.Context, workspaceID, sessionID, cwd string) (SessionLoadResult, error) {
	var out SessionLoadResult
	params := struct {
		SessionID  string              `json:"sessionId"`
		Cwd        string              `json:"cwd,omitempty"`
		McpServers []wire.McpServerRef `json:"mcpServers,omitempty"`
	}{SessionID: sessionID, Cwd: cwd}
	err := c.call(ctx, workspaceID, "session/load", params, &out)
	return out, err
}

func (c *ACPClient) SessionResume(ctx context.Context, workspaceID, sessionID, cwd string) (SessionLoadResult, error) {
	var out SessionLoadResult
	params := struct {
		SessionID  string              `json:"sessionId"`
		Cwd        string              `json:"cwd,omitempty"`
		McpServers []wire.McpServerRef `json:"mcpServers,omitempty"`
	}{SessionID: sessionID, Cwd: cwd}
	err := c.call(ctx, workspaceID, "session/resume", params, &out)
	return out, err
}

func (c *ACPClient) SessionPrompt(ctx context.Context, workspaceID, sessionID, text string) (PromptResult, error) {
	var out PromptResult
	params := struct {
		SessionID string `json:"sessionId"`
		Prompt    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"prompt"`
	}{SessionID: sessionID}
	params.Prompt = append(params.Prompt, struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{Type: "text", Text: normalizeCommandPrompt(text)})
	err := c.call(ctx, workspaceID, "session/prompt", params, &out)
	return out, err
}

func (c *ACPClient) SessionCancel(ctx context.Context, workspaceID, sessionID string) error {
	params := struct {
		SessionID string `json:"sessionId"`
	}{sessionID}
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.svc.Notify(workspaceID, "session/cancel", raw)
}

func (c *ACPClient) SessionCompact(ctx context.Context, workspaceID, sessionID string) error {
	return c.call(ctx, workspaceID, "session/compact", struct {
		SessionID string `json:"sessionId"`
	}{sessionID}, nil)
}

func (c *ACPClient) SessionSteer(ctx context.Context, workspaceID, sessionID, text string) (QueuedResult, error) {
	var out QueuedResult
	params := struct {
		SessionID string `json:"sessionId"`
		Text      string `json:"text"`
	}{sessionID, text}
	err := c.call(ctx, workspaceID, "session/steer", params, &out)
	return out, err
}

func (c *ACPClient) SessionFollowUp(ctx context.Context, workspaceID, sessionID, text string) (QueuedResult, error) {
	var out QueuedResult
	params := struct {
		SessionID string `json:"sessionId"`
		Text      string `json:"text"`
	}{sessionID, text}
	err := c.call(ctx, workspaceID, "session/followup", params, &out)
	return out, err
}

func (c *ACPClient) SessionMoveQueued(ctx context.Context, workspaceID, sessionID, queuedID, kind string) (MovedResult, error) {
	var out MovedResult
	var method string
	switch kind {
	case "steer":
		method = "session/steer"
	case "followup":
		method = "session/followup"
	default:
		return out, fmt.Errorf("invalid queued message kind %q", kind)
	}
	params := struct {
		SessionID string `json:"sessionId"`
		QueuedID  string `json:"queuedId"`
	}{sessionID, queuedID}
	err := c.call(ctx, workspaceID, method, params, &out)
	return out, err
}

func (c *ACPClient) SessionUnqueue(ctx context.Context, workspaceID, sessionID, queuedID string) (UnqueuedResult, error) {
	var out UnqueuedResult
	params := struct {
		SessionID string `json:"sessionId"`
		QueuedID  string `json:"queuedId"`
	}{sessionID, queuedID}
	err := c.call(ctx, workspaceID, "session/unqueue", params, &out)
	return out, err
}

func (c *ACPClient) SessionClose(ctx context.Context, workspaceID, sessionID string) error {
	return c.call(ctx, workspaceID, "session/close", struct {
		SessionID string `json:"sessionId"`
	}{sessionID}, nil)
}

func (c *ACPClient) SessionDelete(ctx context.Context, workspaceID, sessionID string) error {
	return c.call(ctx, workspaceID, "session/delete", struct {
		SessionID string `json:"sessionId"`
	}{sessionID}, nil)
}

func (c *ACPClient) SetConfigOption(ctx context.Context, workspaceID, sessionID, configID, value string) ([]ConfigOption, error) {
	params := struct {
		SessionID string `json:"sessionId"`
		ConfigID  string `json:"configId"`
		Value     string `json:"value"`
	}{sessionID, configID, value}
	var out struct {
		ConfigOptions []ConfigOption `json:"configOptions"`
	}
	err := c.call(ctx, workspaceID, "session/set_config_option", params, &out)
	return out.ConfigOptions, err
}

// RespondPermission answers a session/request_permission request.
func (c *ACPClient) RespondPermission(workspaceID string, id json.RawMessage, optionID string) error {
	result := struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId,omitempty"`
		} `json:"outcome"`
	}{}
	result.Outcome.Outcome = "selected"
	result.Outcome.OptionID = optionID
	return c.svc.Respond(workspaceID, id, result, nil)
}

// RespondElicitation answers an elicitation/create request (form mode).
func (c *ACPClient) RespondElicitation(workspaceID string, id json.RawMessage, action string, content json.RawMessage) error {
	result := struct {
		Action  string          `json:"action"`
		Content json.RawMessage `json:"content,omitempty"`
	}{Action: action, Content: content}
	return c.svc.Respond(workspaceID, id, result, nil)
}

func ParsePermissionRequest(msg jsonrpc.Message) (PermissionRequest, error) {
	var req PermissionRequest
	err := json.Unmarshal(msg.Params, &req)
	return req, err
}

func ParseElicitationRequest(msg jsonrpc.Message) (ElicitationRequest, error) {
	var req ElicitationRequest
	err := json.Unmarshal(msg.Params, &req)
	return req, err
}
