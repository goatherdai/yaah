package acpclient

import (
	"context"
	"strings"
	"sync"

	acp "github.com/coder/acp-go-sdk"
	"github.com/goatherdai/yaah/internal/jobs"
)

// toolCallFact is one external tool call the collector observed, patched
// by tool_call_update as the run streams. Title and status feed the run
// facts; content holds the call's textual output so a dispatch can be
// audited from yaah instead of the agent's own log directory (yaah-qmvi).
type toolCallFact struct {
	id      string
	title   string
	kind    string
	status  string
	content strings.Builder
}

// toolCallFactSnapshot is the immutable copy of a toolCallFact taken under
// the collector lock. The live fact stays mutable: a nonconforming or late
// agent may stream tool_call_update patches after the prompt response, and
// the runner reads the harvest outside the lock, so handing out the live
// pointers (and their strings.Builders) would be a data race (review
// round 1).
type toolCallFactSnapshot struct {
	id      string
	title   string
	kind    string
	status  string
	content string
}

// harvest is the run's collected state: the final answer plus everything
// the dispatching agent needs to judge the external run.
type harvest struct {
	text            string
	thinking        string
	messageChunks   int
	toolFacts       []toolCallFactSnapshot
	toolCalls       int
	permissions     int
	updates         int
	usage           acp.SessionUsageUpdate
	denials         []jobs.SubAgentDenial
	permissionKinds []string
	planLines       []string
}

// collector is the client side of an ACP connection. It turns the agent's
// streamed updates into one final text result and answers permission
// requests per the runner's posture: deny — a reject option plus a recorded
// denial — unless autoApprove opted the agent in or the session approval
// bridge (installed on the dispatch context) approved the request, in which
// case allow_once (or allow_always when the runner also set
// PermitAllowAlways).
type collector struct {
	mu                sync.Mutex
	text              strings.Builder
	thinking          strings.Builder
	updates           int
	messageChunks     int
	toolCalls         int
	permissions       int
	lastUsage         acp.SessionUsageUpdate
	autoApprove       bool
	permitAllowAlways bool
	// approve is the session approval bridge from the dispatch context, nil
	// when the session runs without one. approveCtx is the Run context to
	// consult it with: the SDK invokes inbound handlers on a
	// background-derived context, so an aborted or timed-out dispatch must
	// reach the bridge through the captured run context instead.
	approve         jobs.SubAgentApproveFn
	approveCtx      context.Context
	denials         []jobs.SubAgentDenial
	permissionKinds []string
	// toolFacts tracks tool calls by id (tool_call creates, tool_call_update
	// patches); toolOrder keeps first-seen order for the facts appendix.
	toolFacts map[string]*toolCallFact
	toolOrder []string
	lastPlan  []string
}

var _ acp.Client = (*collector)(nil)

func (c *collector) SessionUpdate(_ context.Context, p acp.SessionNotification) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updates++
	u := p.Update
	switch {
	case u.AgentMessageChunk != nil:
		c.messageChunks++
		if block := u.AgentMessageChunk.Content.Text; block != nil {
			c.text.WriteString(block.Text)
		}
	case u.AgentThoughtChunk != nil:
		if block := u.AgentThoughtChunk.Content.Text; block != nil {
			c.thinking.WriteString(block.Text)
		}
	case u.ToolCall != nil:
		c.toolCalls++
		c.patchToolFact(string(u.ToolCall.ToolCallId), func(f *toolCallFact) {
			if u.ToolCall.Title != "" {
				f.title = u.ToolCall.Title
			}
			if u.ToolCall.Kind != "" {
				f.kind = string(u.ToolCall.Kind)
			}
			if u.ToolCall.Status != "" {
				f.status = string(u.ToolCall.Status)
			}
			f.content.WriteString(toolCallContentText(u.ToolCall.Content))
		})
	case u.ToolCallUpdate != nil:
		c.patchToolFact(string(u.ToolCallUpdate.ToolCallId), func(f *toolCallFact) {
			if v, ok := u.ToolCallUpdate.Title.Value(); ok && v != "" {
				f.title = v
			}
			if v, ok := u.ToolCallUpdate.Kind.Value(); ok && v != "" {
				f.kind = string(v)
			}
			if v, ok := u.ToolCallUpdate.Status.Value(); ok && v != "" {
				f.status = string(v)
			}
			if blocks, ok := u.ToolCallUpdate.Content.Value(); ok {
				f.content.Reset()
				f.content.WriteString(toolCallContentText(blocks))
			}
		})
	case u.Plan != nil:
		c.lastPlan = c.lastPlan[:0]
		for _, entry := range u.Plan.Entries {
			line := entry.Content
			if entry.Status != "" {
				line += " [" + string(entry.Status) + "]"
			}
			c.lastPlan = append(c.lastPlan, line)
		}
	case u.PlanUpdate != nil:
		// ID-addressed plan upsert (the client advertised the plan
		// capability): the items variant replaces the snapshot; a
		// markdown plan renders by reference.
		switch {
		case u.PlanUpdate.Plan.Items != nil:
			c.lastPlan = c.lastPlan[:0]
			for _, entry := range u.PlanUpdate.Plan.Items.Entries {
				line := entry.Content
				if entry.Status != "" {
					line += " [" + string(entry.Status) + "]"
				}
				c.lastPlan = append(c.lastPlan, line)
			}
		case u.PlanUpdate.Plan.Markdown != nil:
			c.lastPlan = []string{"[markdown plan: " + u.PlanUpdate.Plan.Markdown.Content + "]"}
		}
	case u.PlanRemoved != nil:
		c.lastPlan = nil
	case u.UsageUpdate != nil:
		c.lastUsage = *u.UsageUpdate
	}
	return nil
}

// patchToolFact upserts the observed tool call by id: the first sighting
// fixes its order slot; later patches fill or replace fields.
func (c *collector) patchToolFact(id string, patch func(*toolCallFact)) {
	if id == "" {
		return
	}
	if c.toolFacts == nil {
		c.toolFacts = make(map[string]*toolCallFact)
	}
	f, ok := c.toolFacts[id]
	if !ok {
		f = &toolCallFact{id: id}
		c.toolFacts[id] = f
		c.toolOrder = append(c.toolOrder, id)
	}
	patch(f)
}

// toolCallContentText flattens a tool call's content blocks into bounded
// text: nested text blocks verbatim, other blocks by reference.
func toolCallContentText(blocks []acp.ToolCallContent) string {
	var out strings.Builder
	for _, block := range blocks {
		switch {
		case block.Content != nil && block.Content.Content.Text != nil:
			out.WriteString(block.Content.Content.Text.Text)
		case block.Diff != nil:
			out.WriteString("[diff: " + block.Diff.Path + "]")
		case block.Terminal != nil:
			out.WriteString("[terminal output]")
		case block.Session != nil:
			out.WriteString("[session]")
		}
	}
	return out.String()
}

func (c *collector) RequestPermission(_ context.Context, p acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	tool, _ := p.ToolCall.Name.Value()
	if tool == "" {
		tool = "acp-tool"
	}
	rawInput, hasInput := p.ToolCall.RawInput.Value()
	args := ""
	if hasInput {
		args = string(rawInput)
	}

	// Resolve the posture for this request. The per-agent auto-approve
	// opt-in allows without asking; otherwise the session approval bridge,
	// when one is attached, surfaces the request to the user through the
	// control-plane path (yaah-mow8). No bridge denies — the fail-safe
	// direction for tool calls yaah's own layer never sees.
	allow := c.autoApprove
	denyReason := "acpclient permission policy is deny"
	if !allow && c.approve != nil {
		if c.approve(c.approveCtx, tool, args) {
			allow = true
		} else {
			denyReason = "denied by the session approval policy"
		}
	}
	c.mu.Lock()
	c.permissions++
	c.mu.Unlock()

	// Select an option by kind, never by label: the agent chooses both the
	// id and the polarity, so a label cannot be trusted to mean "allow".
	selectByKind := func(kinds ...acp.PermissionOptionKind) (acp.PermissionOptionId, acp.PermissionOptionKind, bool) {
		for _, option := range p.Options {
			for _, kind := range kinds {
				if option.Kind == kind {
					return option.OptionId, kind, true
				}
			}
		}
		return "", "", false
	}
	selected := func(id acp.PermissionOptionId, kind acp.PermissionOptionKind) acp.RequestPermissionResponse {
		c.mu.Lock()
		c.permissionKinds = append(c.permissionKinds, string(kind))
		c.mu.Unlock()
		return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(id)}
	}

	// A sub-agent's grants are per-request: a bridge approval answers the
	// one request the user saw, and only an explicit PermitAllowAlways
	// opt-in may widen a grant to allow_always.
	allowKinds := []acp.PermissionOptionKind{acp.PermissionOptionKindAllowOnce}
	if c.permitAllowAlways {
		allowKinds = append(allowKinds, acp.PermissionOptionKindAllowAlways)
	}
	rejectKinds := []acp.PermissionOptionKind{acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways}

	if allow {
		if id, kind, ok := selectByKind(allowKinds...); ok {
			return selected(id, kind), nil
		}
		if id, kind, ok := selectByKind(rejectKinds...); ok {
			c.recordDenial(tool, "permission request offered no allow option")
			return selected(id, kind), nil
		}
	} else if id, kind, ok := selectByKind(rejectKinds...); ok {
		c.recordDenial(tool, denyReason)
		return selected(id, kind), nil
	}
	return acp.RequestPermissionResponse{}, acp.NewInvalidParams(map[string]any{
		"error": "acpclient: permission request offered no selectable option",
	})
}

func (c *collector) recordDenial(tool, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.denials = append(c.denials, jobs.SubAgentDenial{Tool: tool, Reason: reason})
}

// result returns a snapshot of everything collected during the turn:
// the final answer, the streamed thinking, the observed tool calls (with
// titles and content), the last plan, and the permission/usage facts.
func (c *collector) result() harvest {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := harvest{
		text:            c.text.String(),
		thinking:        c.thinking.String(),
		messageChunks:   c.messageChunks,
		toolCalls:       c.toolCalls,
		permissions:     c.permissions,
		updates:         c.updates,
		usage:           c.lastUsage,
		denials:         append([]jobs.SubAgentDenial(nil), c.denials...),
		permissionKinds: append([]string(nil), c.permissionKinds...),
		planLines:       append([]string(nil), c.lastPlan...),
	}
	for _, id := range c.toolOrder {
		if f, ok := c.toolFacts[id]; ok {
			h.toolFacts = append(h.toolFacts, toolCallFactSnapshot{
				id:      f.id,
				title:   f.title,
				kind:    f.kind,
				status:  f.status,
				content: f.content.String(),
			})
		}
	}
	return h
}

func notFound(method string) *acp.RequestError { return acp.NewMethodNotFound(method) }

// The remaining Client methods are capabilities yaah does not offer to an
// external agent in this phase. Returning method-not-found keeps them out of
// ClientCapabilities, so a conformant agent never calls them.
func (c *collector) CompleteElicitation(context.Context, acp.CompleteElicitationNotification) error {
	return notFound("elicitation/complete")
}
func (c *collector) CreateElicitation(context.Context, acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	return acp.CreateElicitationResponse{}, notFound("elicitation/create")
}
func (c *collector) ReadTextFile(context.Context, acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, notFound("fs/read_text_file")
}
func (c *collector) WriteTextFile(context.Context, acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, notFound("fs/write_text_file")
}
func (c *collector) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, notFound("terminal/create")
}
func (c *collector) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, notFound("terminal/kill")
}
func (c *collector) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, notFound("terminal/output")
}
func (c *collector) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, notFound("terminal/release")
}
func (c *collector) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, notFound("terminal/wait_for_exit")
}
