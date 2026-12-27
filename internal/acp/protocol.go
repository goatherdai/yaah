// Package acp implements an agent (server) for the Agent Client
// Protocol v1 (https://agentclientprotocol.com): newline-delimited
// JSON-RPC 2.0 over stdio, the agent-event-to-update view translator,
// the control-channel policy for a headless client, the
// session/request_permission bridge for tool approvals with the four
// permission option kinds (allow/reject × once/always, remembered per
// session), and the elicitation/create bridge for question-tool
// prompts.
//
// Supported surface: initialize, authenticate, session/new, session/load,
// session/prompt, session/cancel, session/set_mode, session/set_agent,
// session/set_config_option, session/update notifications with
// the agent_message_chunk, agent_thought_chunk, user_message_chunk
// (replay), tool_call, tool_call_update, plan, config_option_update, and
// usage_update variants. Session mode is a category=mode config option;
// file-modifying tool calls carry diff content blocks and locations.
package acp

import (
	"encoding/json"

	"github.com/goatherdai/yaah/internal/acp/wire"
)

// Wire types for the initialize/auth/session-new handshake live in
// internal/acp/wire so thin clients can import them without pulling in the
// agent loop. Aliases below keep the rest of this package unchanged.
type (
	InitializeParams                 = wire.InitializeParams
	ClientCaps                       = wire.ClientCaps
	ClientSessionCaps                = wire.ClientSessionCaps
	ElicitationCaps                  = wire.ElicitationCaps
	ClientAuthCaps                   = wire.ClientAuthCaps
	FSCaps                           = wire.FSCaps
	ImplementationInfo               = wire.ImplementationInfo
	InitializeResult                 = wire.InitializeResult
	AgentCaps                        = wire.AgentCaps
	PromptCaps                       = wire.PromptCaps
	MCPCaps                          = wire.MCPCaps
	AgentAuthCaps                    = wire.AgentAuthCaps
	LogoutCaps                       = wire.LogoutCaps
	AuthStatusCaps                   = wire.AuthStatusCaps
	AuthStatusResponse               = wire.AuthStatusResponse
	AuthAccount                      = wire.AuthAccount
	SessionCaps                      = wire.SessionCaps
	SessionListCaps                  = wire.SessionListCaps
	SessionResumeCaps                = wire.SessionResumeCaps
	SessionCloseCaps                 = wire.SessionCloseCaps
	SessionDeleteCaps                = wire.SessionDeleteCaps
	SessionOptionsCaps               = wire.SessionOptionsCaps
	SessionAdditionalDirectoriesCaps = wire.SessionAdditionalDirectoriesCaps
	SessionSystemPromptCaps          = wire.SessionSystemPromptCaps
	SessionTitleCaps                 = wire.SessionTitleCaps
	WorkflowCaps                     = wire.WorkflowCaps
	WorkflowListCaps                 = wire.WorkflowListCaps
	AuthMethod                       = wire.AuthMethod
	AuthenticateParams               = wire.AuthenticateParams
	SessionNewParams                 = wire.SessionNewParams
	McpServerRef                     = wire.McpServerRef
	EnvVariable                      = wire.EnvVariable
	HttpHeader                       = wire.HttpHeader
	SystemPrompt                     = wire.SystemPrompt
	SystemPromptBlock                = wire.SystemPromptBlock
)

// === JSON-RPC 2.0 wire types ===
//
// The wire types (Message, Error) and the reserved error codes live in
// internal/jsonrpc, shared with the MCP surface. ACP assigns two codes in
// the JSON-RPC server range: -32000 authentication required and -32002
// resource not found (an unknown session id). codeBusy is yaah's own
// server-defined code for the single-flight rule — no prompt turn (or
// compaction) may overlap on one session; retry after the in-flight one
// ends. It is documented in docs/acp.md; revisit if the spec or a common
// client adopts a convention for it.
const (
	codeBusy             = -32003
	codeResourceNotFound = -32002
)

// capsSupportsCompaction reports whether the client advertised the
// session.compaction capability ({} or true).
func capsSupportsCompaction(caps *ClientCaps) bool {
	return caps != nil && caps.Session != nil && bool(caps.Session.Compaction)
}

// capsSupportsNotices reports whether the client advertised the
// session.notices capability ({} or true): the live, fire-and-forget
// `notice` session update (RFD). Without it the prose notices keep their
// agent_message_chunk fallback.
func capsSupportsNotices(caps *ClientCaps) bool {
	return caps != nil && caps.Session != nil && bool(caps.Session.Notices)
}

// capsSupportsPlanUpdates reports whether the client advertised the plan
// capability: the ID-addressed plan_update/plan_removed session updates
// (unstable). Without it the v1 `plan` full-replace update keeps covering
// the todo list.
func capsSupportsPlanUpdates(caps *ClientCaps) bool {
	return caps != nil && bool(caps.Plan)
}

// SessionNewResult is the result of session/new. configOptions carries the
// session's configuration selectors: the mode selector is always present; the
// model selector is added when a model catalog is wired.
type SessionNewResult struct {
	SessionID     string                `json:"sessionId"`
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
	// Modes is the spec's SessionModeState (the Plan/Build vocabulary);
	// Zed's mode pill keys off it. Always present: yaah always has the
	// read-only/full mode axis. The mode config option remains the
	// generic picker for clients that ignore it.
	Modes *SessionModeState `json:"modes,omitempty"`
	// Meta carries yaah's `_meta` extensions, including the session's
	// workspace/dispatch-world posture. Spec clients ignore it.
	Meta *SessionMeta `json:"_meta,omitempty"`
}

// SessionMode is one selectable ACP session mode.
type SessionMode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// SessionModeState is the spec's mode state block: the mode the session
// is in plus the modes it can switch to. Returned by session/new,
// session/load, session/resume, and session/options; currentModeId
// always names one of availableModes' ids.
type SessionModeState struct {
	CurrentModeID  string        `json:"currentModeId"`
	AvailableModes []SessionMode `json:"availableModes"`
}

// === session/load ===

// SessionLoadParams are the params of session/load. The client sends
// the ID of a conversation yaah previously created (the persisted
// memory-DB session id), optionally with a cwd and mcpServers: the cwd
// is applied to the process exactly as in session/new (first cwd
// wins), and stdio mcpServers are started and merged the same way.
// Unknown
// session IDs — ones yaah never created in its session store — are
// rejected with invalid params.
type SessionLoadParams struct {
	SessionID             string         `json:"sessionId"`
	Cwd                   string         `json:"cwd,omitempty"`
	McpServers            []McpServerRef `json:"mcpServers,omitempty"`
	AdditionalDirectories []string       `json:"additionalDirectories,omitempty"`
	SystemPrompt          *SystemPrompt  `json:"systemPrompt,omitempty"`
}

// SessionLoadResult is the result of session/load. Attaching to a
// persisted conversation re-advertises its configOptions exactly like
// session/new, so a client restored into an existing conversation shows
// the same model picker without a separate request.
type SessionLoadResult struct {
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
	// Modes mirrors SessionNewResult.Modes for the restored session.
	Modes *SessionModeState `json:"modes,omitempty"`
	// Meta mirrors SessionNewResult.Meta: the restored session's posture.
	Meta *SessionMeta `json:"_meta,omitempty"`
}

// === session/list ===

// SessionInfo is one entry of a session/list result: enough metadata for
// a client to show a session picker. cwd is the canonical absolute path
// the session was created with; updatedAt is the ISO 8601 timestamp of
// the last persisted activity; _meta carries yaah's extensions.
type SessionInfo struct {
	SessionID string       `json:"sessionId"`
	Cwd       string       `json:"cwd,omitempty"`
	Title     string       `json:"title,omitempty"`
	UpdatedAt string       `json:"updatedAt,omitempty"`
	Meta      *SessionMeta `json:"_meta,omitempty"`
}

// SessionMeta is the `_meta` extension object of a SessionInfo entry. ACP
// reserves `_meta` for implementation-defined extras; yaah puts the
// picker's message count there so a client can show session size without
// loading anything. The object is omitted entirely when empty, and
// messageCount is omitted when zero (a session with no persisted
// messages).
type SessionMeta struct {
	MessageCount int `json:"messageCount,omitempty"`
	// Persona is the persona the session runs as (yaah-21uk.10), fixed
	// at its construction. Reported on session/new and session/load so
	// a client can show which persona the session actually is; absent
	// for sessions with no persona (hand-built test doubles).
	Persona string `json:"persona,omitempty"`
	// World is the session's workspace/dispatch-world posture on
	// session/new and session/load. Absent when the session never derived
	// one, so older flows and spec-only clients are unaffected. It never
	// carries the containerd socket, deny patterns, or credentials.
	World *WorldMeta `json:"world,omitempty"`
}

// WorldMeta is the ACP view of a derived world posture. Fields are omitted
// when unset; a client should treat a missing block as "no information".
type WorldMeta struct {
	Backend     string `json:"backend,omitempty"`
	Isolated    bool   `json:"isolated,omitempty"`
	Mode        string `json:"mode,omitempty"`
	Containment string `json:"containment,omitempty"`
	Network     string `json:"network,omitempty"`
	// World is the requested world; Resolved is the proposal-lane
	// resolution the session's default dispatch gets.
	World    string `json:"world,omitempty"`
	Resolved string `json:"resolved,omitempty"`
	// Report is the report-lane resolution when it differs, e.g. a
	// container session routes proposals shared but resolves reports to
	// sibling containers.
	Report   string `json:"report,omitempty"`
	Degraded bool   `json:"degraded,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// ListSessionsResult is the result of session/list. nextCursor, when
// non-empty, is the opaque token for the following page; omitting it
// (empty here) marks the end of the pages.
type ListSessionsResult struct {
	Sessions   []SessionInfo `json:"sessions"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

// === workflow (list) ===

// WorkflowInfo is one discovered workflow spec: the bare name (the run
// handle) and its absolute path.
type WorkflowInfo struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// WorkflowListResult is the result of workflow/list. An empty page is an
// empty array, never null.
type WorkflowListResult struct {
	Workflows []WorkflowInfo `json:"workflows"`
}

// === session lifecycle (resume / close / delete) ===

// SessionResumeParams are the params of session/resume: re-attach to a
// persisted conversation without replaying its history. They mirror the
// session/load params (sessionId required; cwd and mcpServers optional).
type SessionResumeParams struct {
	SessionID             string         `json:"sessionId"`
	Cwd                   string         `json:"cwd,omitempty"`
	McpServers            []McpServerRef `json:"mcpServers,omitempty"`
	AdditionalDirectories []string       `json:"additionalDirectories,omitempty"`
	SystemPrompt          *SystemPrompt  `json:"systemPrompt,omitempty"`
}

// SessionResumeResult re-advertises the session's config options and
// reports the persona the restored session runs as (yaah-21uk.10)
// without replaying history.
type SessionResumeResult struct {
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
	Modes         *SessionModeState     `json:"modes,omitempty"`
	Persona       string                `json:"persona,omitempty"`
}

// SessionOptionsParams are the params of session/options
// (sessionCapabilities.options): the config a session-to-be would start
// with, without creating one. cwd is required exactly like session/new
// (and validated the same way); sessionId, when set, previews restoring
// that persisted conversation instead of a fresh session. yaah does not
// model additionalDirectories yet: a non-empty list is invalid params
// until Phase 5 of the ACP consolidation plan wires it.
type SessionOptionsParams struct {
	Cwd                   string   `json:"cwd"`
	AdditionalDirectories []string `json:"additionalDirectories,omitempty"`
	SessionID             string   `json:"sessionId,omitempty"`
}

// SessionOptionsResult is the result of session/options: the
// configOptions and modes the addressed (or to-be-created) session
// advertises, matching what session/new or session/load would return
// for the same session.
type SessionOptionsResult struct {
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
	Modes         *SessionModeState     `json:"modes,omitempty"`
}

// SessionTargetParams are the params of session/close and session/delete:
// the only input is the ACP session id.
type SessionTargetParams struct {
	SessionID string `json:"sessionId"`
}

// SessionSetTitleParams are the params of session/set_title: the ACP
// session id and the client-chosen title. The session need not be live —
// the title is stored against the persisted conversation.
type SessionSetTitleParams struct {
	SessionID string `json:"sessionId"`
	Title     string `json:"title"`
}

// SessionSetTitleResult is the result of session/set_title: the title
// actually stored (the server may normalize it).
type SessionSetTitleResult struct {
	Title string `json:"title"`
}

// SessionTextParams are the params of session/steer and session/followup.
// Exactly one of Text and QueuedID is required: Text enqueues new input;
// QueuedID moves an existing entry into the method's queue.
type SessionTextParams struct {
	SessionID string  `json:"sessionId"`
	Text      *string `json:"text,omitempty"`
	QueuedID  *string `json:"queuedId,omitempty"`
}

// SessionQueuedIDParams are the params of session/unqueue.
type SessionQueuedIDParams struct {
	SessionID string `json:"sessionId"`
	QueuedID  string `json:"queuedId"`
}

// ListSessionsParams are the params of session/list. cwd (optional)
// filters by exact working directory; cursor pages through the result.
type ListSessionsParams struct {
	Cwd    string `json:"cwd,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

// === session/prompt ===

// PromptParams are the params of session/prompt.
type PromptParams struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
	// Meta is the request's _meta object. yaah reads the W3C
	// traceparent a client sends and links the prompt's OTel root span
	// to the client's trace; every other key is ignored per the
	// spec's extensibility rule.
	Meta *PromptMeta `json:"_meta,omitempty"`
}

// PromptMeta is the _meta extension object of session/prompt.
type PromptMeta struct {
	TraceParent string `json:"traceparent,omitempty"`
}

// ContentBlock is one block of user prompt content. text, resource, and
// resource_link are accepted; image/audio are rejected because yaah's
// provider-neutral message model has no multimodal content parts.
type ContentBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	URI      string          `json:"uri,omitempty"`      // resource_link
	Name     string          `json:"name,omitempty"`     // resource_link
	Resource *ResourceBundle `json:"resource,omitempty"` // embedded resource
	// Data and MimeType carry the base64 payload of image and audio
	// blocks (both required by the schema when the block is present).
	Data     string          `json:"data,omitempty"`
	MimeType string          `json:"mimeType,omitempty"`
	Raw      json.RawMessage `json:"-"`
}

// ResourceBundle is the inner resource of an embedded context block.
type ResourceBundle struct {
	URI      string `json:"uri,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
}

// === fs/* (agent -> client) ===

// ReadTextFileParams are the params of fs/read_text_file.
type ReadTextFileParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Line      int    `json:"line,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

// ReadTextFileResult carries the client's (possibly unsaved) file content.
type ReadTextFileResult struct {
	Content string `json:"content"`
}

// WriteTextFileParams are the params of fs/write_text_file.
type WriteTextFileParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Content   string `json:"content"`
}

// === terminal/* (agent -> client) ===

// TerminalCreateParams are the params of terminal/create.
type TerminalCreateParams struct {
	SessionID       string        `json:"sessionId"`
	Command         string        `json:"command"`
	Args            []string      `json:"args,omitempty"`
	Env             []EnvVariable `json:"env,omitempty"`
	Cwd             string        `json:"cwd,omitempty"`
	OutputByteLimit int           `json:"outputByteLimit,omitempty"`
}

// TerminalCreateResult returns the client's terminal handle.
type TerminalCreateResult struct {
	TerminalID string `json:"terminalId"`
}

// TerminalIDParams identify one terminal for output/wait/kill/release.
type TerminalIDParams struct {
	SessionID  string `json:"sessionId"`
	TerminalID string `json:"terminalId"`
}

// TerminalExitStatus is present once the command has exited.
type TerminalExitStatus struct {
	ExitCode *int    `json:"exitCode"`
	Signal   *string `json:"signal"`
}

// TerminalOutputResult is the current output plus optional exit status.
type TerminalOutputResult struct {
	Output     string              `json:"output"`
	Truncated  bool                `json:"truncated"`
	ExitStatus *TerminalExitStatus `json:"exitStatus,omitempty"`
}

// TerminalWaitResult is returned by terminal/wait_for_exit.
type TerminalWaitResult struct {
	ExitCode *int    `json:"exitCode"`
	Signal   *string `json:"signal"`
}

// PromptResult is the result of session/prompt — sent ONLY when the
// turn is over. StopReason values are defined below.
type PromptResult struct {
	StopReason string `json:"stopReason"`
}

// Stop reasons a turn can end with.
const (
	StopEndTurn   = "end_turn"
	StopCancelled = "cancelled"
	StopRefusal   = "refusal"
	// StopMaxTurnRequests reports that the turn ended because the agent
	// exhausted its request budget (the soft tool-turn cap or the hard
	// iteration limit) rather than choosing to finish. Clients use it to
	// offer a continuation instead of treating the turn as complete.
	StopMaxTurnRequests = "max_turn_requests"
	// StopMaxTokens reports that the turn ended because the provider cut
	// the response at its output-token budget (finish reason "length")
	// rather than the agent choosing to finish. Clients use it to offer a
	// retry with a higher budget.
	StopMaxTokens = "max_tokens"
)

// === session/update notifications ===

// Update variants (snake_case values on a camelCase discriminator).
const (
	UpdateAgentMessageChunk = "agent_message_chunk"
	UpdateAgentThoughtChunk = "agent_thought_chunk"
	UpdateUserMessageChunk  = "user_message_chunk"
	UpdateToolCall          = "tool_call"
	UpdateToolCallUpdate    = "tool_call_update"
	UpdatePlan              = "plan"
	UpdateUsageUpdate       = "usage_update"
	UpdateSessionInfo       = "session_info_update"
	UpdateAvailableCommands = "available_commands_update"
	UpdateConfigOption      = "config_option_update"
	UpdateCurrentMode       = "current_mode_update"

	UpdateCompaction             = "compaction_update"
	UpdateCompactionSummaryChunk = "compaction_summary_chunk"

	// Newer (unstable) variants, each gated on a client capability:
	// notice on session.notices, plan_update/plan_removed on plan.
	UpdateNotice      = "notice"
	UpdatePlanUpdate  = "plan_update"
	UpdatePlanRemoved = "plan_removed"
)

// Tool call statuses.
const (
	StatusPending    = "pending"
	StatusInProgress = "in_progress"
	StatusCompleted  = "completed"
	StatusFailed     = "failed"
	// StatusCancelled is an extension to the ACP tool-call status enum: the
	// protocol defines only pending | in_progress | completed | failed, and
	// none of them is true of a call the engine cancelled before it ran. The
	// view sends this rather than claim failure or completion, and keeps the
	// engine's explanation in the content so a client that does not know the
	// value still shows what happened (yaah-77f1.3).
	StatusCancelled = "cancelled"
	// Compaction lifecycle statuses (CompactionUpdate.Status).
	CompactionInProgress = "in_progress"
	CompactionCompleted  = "completed"
)

// Tool kinds (session/update tool_call.kind).
const (
	KindRead    = "read"
	KindEdit    = "edit"
	KindDelete  = "delete"
	KindMove    = "move"
	KindSearch  = "search"
	KindExecute = "execute"
	KindThink   = "think"
	KindFetch   = "fetch"
	KindOther   = "other"
)

// Plan entry priorities and statuses.
const (
	PriorityHigh   = "high"
	PriorityMedium = "medium"
	PriorityLow    = "low"

	PlanPending    = "pending"
	PlanInProgress = "in_progress"
	PlanCompleted  = "completed"
)

// ChunkUpdate is the payload for agent_message_chunk,
// agent_thought_chunk, and the user_message_chunk replay sent when a
// resumed conversation is streamed on session/load.
type ChunkUpdate struct {
	SessionUpdate string       `json:"sessionUpdate"`
	Content       ContentBlock `json:"content"`
}

// QueuedMessageUpdate echoes one user-typed entry when the loop ingests it.
// It is deliberately separate from ChunkUpdate: ordinary agent chunks do not
// carry the queued-message reconciliation metadata.
type QueuedMessageUpdate struct {
	SessionUpdate string         `json:"sessionUpdate"`
	Content       ContentBlock   `json:"content"`
	Meta          map[string]any `json:"_meta"`
}

// UpdateContent is one block of tool-call content. Two variants exist:
// Type "content" wraps a standard content block (the result text), and
// Type "diff" describes a file modification. The diff fields are
// flattened next to the discriminator exactly like the schema's
// allOf-merged Diff definition: {"type":"diff","path":…,"oldText":
// …,"newText":…} — never a nested "diff" object.
type UpdateContent struct {
	Type    string        `json:"type"`
	Content *ContentBlock `json:"content,omitempty"`

	// Diff variant (Type == "diff"): Path is the modified file's
	// absolute path, OldText the content before (omitted for a newly
	// created file, per the schema's nullable field), NewText the
	// content after. Both are pointers so empty strings survive:
	// newText is a required string on the wire, and a deleted block or
	// an empty new file must still transmit it.
	Path    string  `json:"path,omitempty"`
	OldText *string `json:"oldText,omitempty"`
	NewText *string `json:"newText,omitempty"`

	// Terminal variant (Type == "terminal"): the client's terminal handle.
	TerminalID string `json:"terminalId,omitempty"`
}

// CompactionUpdate is the ID-addressed compaction upsert (the spec's
// compaction_update session-update variant). The first notification
// for a compactionId fixes the card's timeline position; later updates
// with the same id patch it in place. Yaah patches by omission only:
// every field it wants to change is sent with a concrete value, and
// the explicit-null "clear" form the spec allows is never produced.
// Agents MUST only send this when the client advertised
// clientCapabilities.session.compaction; otherwise compaction surfaces
// as ordinary text message chunks.
type CompactionUpdate struct {
	SessionUpdate string         `json:"sessionUpdate"`
	CompactionID  string         `json:"compactionId"`
	Status        string         `json:"status"`
	Error         string         `json:"error,omitempty"`
	Summary       []ContentBlock `json:"summary,omitempty"`
	Meta          map[string]any `json:"_meta,omitempty"`
}

// CompactionSummaryChunk appends one content block to a compaction's
// summary. A first-seen compactionId creates an in-progress compaction;
// chunks render in receive order. Also gated on the compaction
// capability, exactly like CompactionUpdate. Because the content block IS
// the summary, yaah sends the pass's real summary text here; a pass that
// produced no summary sends the honest failure note instead — never a
// stats line (yaah-eb3l, yaah-28md). The structured tally rides _meta on
// the completed CompactionUpdate.
type CompactionSummaryChunk struct {
	SessionUpdate string         `json:"sessionUpdate"`
	CompactionID  string         `json:"compactionId"`
	Content       ContentBlock   `json:"content"`
	Meta          map[string]any `json:"_meta,omitempty"`
}

// ToolCallLocation points the client at a file touched by the tool
// call, so it can offer jump-to-file navigation. Line is 1-based and
// optional (0 means the location is the whole file).
type ToolCallLocation struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
}

// ToolCallUpdate is the payload for tool_call and tool_call_update.
// toolCallId is always set; on the initial tool_call report title and
// status are also set, and the toolCallId correlates later updates.
// locations replaces the client's jump-to-file list for the call;
// content replaces the call's displayed content.
type ToolCallUpdate struct {
	SessionUpdate string             `json:"sessionUpdate"`
	ToolCallID    string             `json:"toolCallId"`
	Title         string             `json:"title,omitempty"`
	Name          string             `json:"name,omitempty"`
	Kind          string             `json:"kind,omitempty"`
	Status        string             `json:"status,omitempty"`
	Content       []UpdateContent    `json:"content,omitempty"`
	Locations     []ToolCallLocation `json:"locations,omitempty"`
	RawInput      json.RawMessage    `json:"rawInput,omitempty"`
}

// PlanEntry is one entry of a plan update.
type PlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority,omitempty"`
	Status   string `json:"status,omitempty"`
}

// PlanUpdate is the payload for the plan variant.
type PlanUpdate struct {
	SessionUpdate string      `json:"sessionUpdate"`
	Entries       []PlanEntry `json:"entries"`
}

// UsageUpdate is the payload for the usage_update variant: context
// occupancy (used/size) plus, when the turn's tally is known, the
// cumulative session cost and a _meta bag carrying the engine's token
// counts, the finish reason, and the response model.
type UsageUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Used          int             `json:"used"`
	Size          int             `json:"size"`
	Cost          *UsageCost      `json:"cost,omitempty"`
	Meta          json.RawMessage `json:"_meta,omitempty"`
}

// UsageCost is the cumulative session cost block of usage_update.
// Amount is a decimal in the given ISO 4217 currency.
type UsageCost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// AvailableCommand is one entry in the client's command palette. Commands are
// ordinary prompt text on the wire; Name has no leading slash.
type AvailableCommand struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Input       *AvailableCommandInput `json:"input,omitempty"`
}

// AvailableCommandInput describes unstructured arguments a command accepts.
type AvailableCommandInput struct {
	Hint string `json:"hint"`
}

// AvailableCommandsUpdate is the session/update payload advertising the
// current command palette.
type AvailableCommandsUpdate struct {
	SessionUpdate     string             `json:"sessionUpdate"`
	AvailableCommands []AvailableCommand `json:"availableCommands"`
}

// SessionInfoUpdate is a partial session-metadata update (schema: all
// fields optional, null clears). yaah never clears; it sends the title
// when the persisted session title transitions from empty, with
// updatedAt as the RFC3339 UTC timestamp of the message that produced
// it (session/list emits the same values from the store).
type SessionInfoUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	Title         string `json:"title,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

// NoticeUpdate is the live, fire-and-forget notice (RFD, gated on the
// client's session.notices capability). Notices are not session history:
// they never replay, and the agent must not rely on them being seen. The
// plain-message fallback covers clients without the capability.
type NoticeUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	Severity      string `json:"severity"`
	Title         string `json:"title"`
	Description   string `json:"description,omitempty"`
}

// Notice severities (schema NoticeSeverity).
const (
	NoticeInfo    = "info"
	NoticeWarning = "warning"
	NoticeError   = "error"
)

// todoPlanID is the stable planId of the session's single todo list.
// yaah carries one plan per session, so a fixed id keeps plan_update
// upserts and plan_removed correlated for clients.
const todoPlanID = "todo"

// PlanItemsUpdate is the ID-addressed plan upsert (unstable, gated on
// the client's plan capability): one items-typed plan content carrying
// the full entry list, which the client replaces wholesale.
type PlanItemsUpdate struct {
	SessionUpdate string       `json:"sessionUpdate"`
	Plan          PlanItemsBag `json:"plan"`
}

// PlanItemsBag is the `plan` member of a plan_update: the content
// discriminator plus the items payload.
type PlanItemsBag struct {
	Type    string      `json:"type"`
	PlanID  string      `json:"planId"`
	Entries []PlanEntry `json:"entries"`
}

// PlanRemovedUpdate removes the session's plan by id (unstable, gated on
// the client's plan capability). Clients ignore a removal for an
// unknown id.
type PlanRemovedUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	PlanID        string `json:"planId"`
}

// updateEnvelope is the session/update notification params shape.
type updateEnvelope struct {
	SessionID string          `json:"sessionId"`
	Update    json.RawMessage `json:"update"`
}

// updateSender delivers one update for the given session. Implementations
// must be safe for concurrent use.
type updateSender func(sessionID string, update any)

// === session/request_permission (client method) ===

// PermissionOption is one choice offered to the client's user.
type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // allow_once | allow_always | reject_once | reject_always
}

// Permission option kinds.
const (
	PermAllowOnce    = "allow_once"
	PermAllowAlways  = "allow_always"
	PermRejectOnce   = "reject_once"
	PermRejectAlways = "reject_always"
)

// RequestPermissionParams are the params of session/request_permission.
// ToolCall carries the pending call's identifying details.
type RequestPermissionParams struct {
	SessionID string             `json:"sessionId"`
	ToolCall  ToolCallUpdate     `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

// RequestPermissionResult is the client's decision.
type RequestPermissionResult struct {
	Outcome struct {
		Outcome  string `json:"outcome,omitempty"` // selected | cancelled
		OptionID string `json:"optionId,omitempty"`
	} `json:"outcome"`
}

// === session/set_mode and session/cancel ===

// SetModeParams are the params of session/set_mode. The id is the spec's
// mode vocabulary (build/plan); it sets the session's mode axis
// (read-only vs full), independent of the persona.
type SetModeParams struct {
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
}

// ConfigOptionUpdate pushes the complete configuration state after an
// agent-side change (for example a mode switch).
type ConfigOptionUpdate struct {
	SessionUpdate string                `json:"sessionUpdate"`
	ConfigOptions []SessionConfigOption `json:"configOptions"`
}

// CurrentModeUpdate is the spec's current_mode_update session-update
// variant: the session's mode changed (session/set_mode or the mode
// config option). Emitted alongside config_option_update whenever the
// mode axis moves, so mode-aware clients (Zed's Plan/Build pill) and
// picker clients stay in sync from the same switch.
type CurrentModeUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	CurrentModeID string `json:"currentModeId"`
}

// ACP session mode ids. Build is the default; plan narrows the tool surface.
const (
	SessionModeBuild = "build"
	SessionModePlan  = "plan"
)

func availableSessionModes() []SessionMode {
	// Display names follow the axis vocabulary (D1: "Read-only"/"Full");
	// the wire ids stay build/plan for ACP spec conformance.
	return []SessionMode{
		{ID: SessionModeBuild, Name: "Full", Description: "Full access: the session may mutate the workspace."},
		{ID: SessionModePlan, Name: "Read-only", Description: "Read-only mode: mutating tools are withheld."},
	}
}

func validSessionMode(mode string) bool {
	return mode == SessionModeBuild || mode == SessionModePlan
}

// === session/set_agent ===

// SetAgentParams are the params of session/set_agent.
type SetAgentParams struct {
	SessionID string `json:"sessionId"`
	// Agent is the persona name to switch the ADDRESSED session to. It
	// must resolve primary-capable (the built-ins plus registry roles
	// with mode primary/all); a miss is invalid params.
	Agent string `json:"agent"`
}

// SetAgentResult reports the addressed session's effective persona and
// whether that persona is read-only. The switch takes effect at the
// next loop build; an in-flight turn keeps the persona it started
// with.
type SetAgentResult struct {
	Persona  string `json:"persona"`
	ReadOnly bool   `json:"readOnly"`
}

// CancelParams are the params of the session/cancel notification.
type CancelParams struct {
	SessionID string `json:"sessionId"`
}

// === elicitation/create (client method) ===

// ElicitationParams are the params of elicitation/create: the agent's
// request for structured user input. Only the form mode is produced
// (question-tool prompts); url mode needs OAuth flows and is reserved.
// The session binding is required here, matching the spec's
// Session alternative.
type ElicitationParams struct {
	Message         string          `json:"message"`
	Mode            string          `json:"mode"` // form only; url is reserved
	SessionID       string          `json:"sessionId"`
	RequestedSchema json.RawMessage `json:"requestedSchema"`
}

// Elicitation mode.
const ElicitationModeForm = "form"

// ElicitationResult is the client's answer to an elicitation request.
// Action is accept | decline | cancel; content, when present, matches
// the requested schema (parsed leniently as raw JSON).
type ElicitationResult struct {
	Action  string          `json:"action"`
	Content json.RawMessage `json:"content,omitempty"`
}

// Elicitation response actions.
const (
	ElicitationAccept  = "accept"
	ElicitationDecline = "decline"
	ElicitationCancel  = "cancel"
)

// === session/set_config_option ===

// SetConfigOptionParams are the params of session/set_config_option:
// configId names one of the session's configOptions, and value is one
// of that option's values. yaah advertises the mode selector and, when a
// catalog is wired, the model picker ("<provider>/<model>").
//
// value is a string, not the spec's string|boolean union: yaah
// advertises select options only, so a boolean value is a client error
// and fails decoding as invalid params.
type SetConfigOptionParams struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Value     string `json:"value"`
}

// SetConfigOptionResult is the result of session/set_config_option: the
// session's whole configOptions set with currentValue updated, so the
// client re-renders every picker from one response.
type SetConfigOptionResult struct {
	ConfigOptions []SessionConfigOption `json:"configOptions"`
}

// SessionConfigOption is one session configuration option: a `select`
// of a single current value, keyed by id. yaah advertises the mode
// selector always and the model picker when a model catalog is wired.
//
// The wire shape flattens the kind into the option, per the spec: id,
// name, description and category alongside type="select",
// currentValue and options.
type SessionConfigOption struct {
	ID           string                      `json:"id"`
	Name         string                      `json:"name"`
	Description  string                      `json:"description,omitempty"`
	Category     string                      `json:"category,omitempty"`
	Type         string                      `json:"type"`
	CurrentValue string                      `json:"currentValue"`
	Options      []SessionConfigSelectOption `json:"options"`
}

// SessionConfigSelectOption is one selectable value of a select-style
// config option. value is what session/set_config_option must echo
// back; name is the human label.
type SessionConfigSelectOption struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Config option types, categories, and the id of the model picker.
const (
	// ConfigOptionTypeSelect is the only type yaah emits. The spec's
	// "boolean" type requires the client to advertise
	// session.configOptions.boolean, which yaah never emits.
	ConfigOptionTypeSelect = "select"

	// ConfigOptionCategoryModel is the spec's reserved category for a
	// model selector; clients use it for placement and shortcuts.
	ConfigOptionCategoryModel = "model"
	// ConfigOptionCategoryMode is the spec's reserved category for a
	// session-mode selector.
	ConfigOptionCategoryMode = "mode"

	// ConfigOptionModelID is the id of the model picker.
	ConfigOptionModelID = "model"
	// ConfigOptionModeID is the id of the Plan/Build selector.
	ConfigOptionModeID = "mode"

	// ConfigOptionCategoryAgent and ConfigOptionAgentID are yaah's
	// extension for the agent axis (decouple-persona-mode-approval):
	// which persona the session runs as, selectable mid-session. Not a
	// spec category; clients that do not know it render a plain select.
	ConfigOptionCategoryAgent = "agent"
	ConfigOptionAgentID       = "agent"

	// ConfigOptionCategoryApproval and ConfigOptionApprovalID are yaah's
	// extension for the approval axis: the posture ("allow"/"ask"/"deny")
	// dangerous tool calls meet. Not a spec category.
	ConfigOptionCategoryApproval = "approval"
	ConfigOptionApprovalID       = "approval"

	// ConfigOptionCategoryReasoning and ConfigOptionReasoningID are
	// yaah's extension for the reasoning-effort axis: how much thinking a
	// request buys (""/low/medium/high), lowered onto the wire as
	// reasoning_effort on OpenAI-compatible providers. Not a spec
	// category.
	ConfigOptionCategoryReasoning = "reasoning"
	ConfigOptionReasoningID       = "reasoning"
)
