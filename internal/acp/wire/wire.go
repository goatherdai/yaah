// Package wire holds the ACP v1 wire types needed by both the server and
// thin clients such as the desktop module. It deliberately imports nothing
// from the agent loop, so importing it does not drag in the engine graph.
package wire

import "strings"

// ProtocolVersion is the ACP major version yaah speaks.
const ProtocolVersion = 1

// === initialize ===

// InitializeParams are the params of the client's initialize request.
type InitializeParams struct {
	ProtocolVersion    int                 `json:"protocolVersion"`
	ClientCapabilities *ClientCaps         `json:"clientCapabilities,omitempty"`
	ClientInfo         *ImplementationInfo `json:"clientInfo,omitempty"`
}

// ClientCaps are the capabilities the client advertised.
type ClientCaps struct {
	Fs          *FSCaps            `json:"fs,omitempty"`
	Terminal    bool               `json:"terminal,omitempty"`
	Session     *ClientSessionCaps `json:"session,omitempty"`
	Elicitation *ElicitationCaps   `json:"elicitation,omitempty"`
	Auth        *ClientAuthCaps    `json:"auth,omitempty"`
	// Plan advertises the ID-addressed plan_update/plan_removed session
	// updates (unstable).
	Plan FlexCap `json:"plan,omitempty"`
}

// ClientSessionCaps mirrors the client's session capabilities object.
type ClientSessionCaps struct {
	Compaction FlexCap `json:"compaction,omitempty"`
	// Notices advertises the live `notice` session update (RFD).
	Notices FlexCap `json:"notices,omitempty"`
}

// ElicitationCaps is the client's elicitation capability set.
type ElicitationCaps struct {
	Form FlexCap `json:"form,omitempty"`
	URL  FlexCap `json:"url,omitempty"`
}

// FlexCap is an optional capability field that the spec defines as an object
// but some clients send as a boolean. true or any object means advertised;
// false, null and anything else count as not advertised.
type FlexCap bool

func (c *FlexCap) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	*c = s == "true" || (len(s) >= 2 && s[0] == '{' && s[len(s)-1] == '}')
	return nil
}

// ClientAuthCaps is the client's auth-method capability set.
type ClientAuthCaps struct {
	Terminal bool `json:"terminal,omitempty"`
}

// FSCaps is the client's file-system capability set.
type FSCaps struct {
	ReadTextFile  bool `json:"readTextFile,omitempty"`
	WriteTextFile bool `json:"writeTextFile,omitempty"`
}

// ImplementationInfo names one side of the connection.
type ImplementationInfo struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version,omitempty"`
}

// InitializeResult is the result of the initialize handshake.
type InitializeResult struct {
	ProtocolVersion   int                `json:"protocolVersion"`
	AgentCapabilities AgentCaps          `json:"agentCapabilities"`
	AgentInfo         ImplementationInfo `json:"agentInfo"`
	AuthMethods       []AuthMethod       `json:"authMethods"`
}

// AgentCaps advertises what the server supports.
type AgentCaps struct {
	LoadSession        bool           `json:"loadSession,omitempty"`
	PromptCapabilities *PromptCaps    `json:"promptCapabilities,omitempty"`
	MCPCapabilities    *MCPCaps       `json:"mcpCapabilities,omitempty"`
	Auth               *AgentAuthCaps `json:"auth,omitempty"`
	Session            *SessionCaps   `json:"sessionCapabilities,omitempty"`
	Workflow           *WorkflowCaps  `json:"workflowCapabilities,omitempty"`
	Meta               map[string]any `json:"_meta,omitempty"`
}

// PromptCaps advertise richer session/prompt content.
type PromptCaps struct {
	Image           bool `json:"image,omitempty"`
	Audio           bool `json:"audio,omitempty"`
	EmbeddedContext bool `json:"embeddedContext,omitempty"`
}

// MCPCaps advertise optional MCP transports beyond stdio.
type MCPCaps struct {
	HTTP bool `json:"http,omitempty"`
	SSE  bool `json:"sse,omitempty"`
}

// AgentAuthCaps advertise protocol-driven auth features.
type AgentAuthCaps struct {
	Logout *LogoutCaps     `json:"logout,omitempty"`
	Status *AuthStatusCaps `json:"status,omitempty"`
}

// LogoutCaps is the empty capability object advertising logout.
type LogoutCaps struct{}

// AuthStatusCaps is the empty capability object advertising the
// auth/status method (and the agent's right to send auth/status_update).
type AuthStatusCaps struct{}

// AuthStatusResponse is the response to auth/status: whether the agent
// can start a session without the user signing in, plus the accounts it
// has configured (display only — no secrets, no stable identifiers).
type AuthStatusResponse struct {
	State    string        `json:"state"`
	Accounts []AuthAccount `json:"accounts,omitempty"`
}

// AuthAccount is one configured account or credential, for display only.
type AuthAccount struct {
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Active      bool   `json:"active,omitempty"`
}

// SessionCaps are the optional session-method capabilities.
type SessionCaps struct {
	List                  *SessionListCaps                  `json:"list,omitempty"`
	Resume                *SessionResumeCaps                `json:"resume,omitempty"`
	Close                 *SessionCloseCaps                 `json:"close,omitempty"`
	Delete                *SessionDeleteCaps                `json:"delete,omitempty"`
	Options               *SessionOptionsCaps               `json:"options,omitempty"`
	AdditionalDirectories *SessionAdditionalDirectoriesCaps `json:"additionalDirectories,omitempty"`
	SystemPrompt          *SessionSystemPromptCaps          `json:"systemPrompt,omitempty"`
	Title                 *SessionTitleCaps                 `json:"title,omitempty"`
}

type SessionListCaps struct{}
type SessionResumeCaps struct{}
type SessionCloseCaps struct{}
type SessionDeleteCaps struct{}

// SessionOptionsCaps is the empty capability object advertising
// session/options (pre-session config preview).
type SessionOptionsCaps struct{}

// SessionAdditionalDirectoriesCaps is the empty capability object
// advertising additionalDirectories on the session lifecycle requests.
type SessionAdditionalDirectoriesCaps struct{}

// SessionSystemPromptCaps is the empty capability object advertising
// systemPrompt on the session lifecycle requests (append mode).
type SessionSystemPromptCaps struct{}

// SessionTitleCaps is the empty capability object advertising
// session/set_title.
type SessionTitleCaps struct{}

// WorkflowCaps advertise the read-only workflow/list surface.
type WorkflowCaps struct {
	List *WorkflowListCaps `json:"list,omitempty"`
}

type WorkflowListCaps struct{}

// AuthMethod is one entry of the initialize response's authMethods catalog.
type AuthMethod struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Type        string            `json:"type,omitempty"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
}

// AuthenticateParams are the params of the authenticate request.
type AuthenticateParams struct {
	MethodID string `json:"methodId"`
}

// === session/new ===

// SessionNewParams are the params of session/new.
type SessionNewParams struct {
	Cwd                   string         `json:"cwd,omitempty"`
	McpServers            []McpServerRef `json:"mcpServers,omitempty"`
	AdditionalDirectories []string       `json:"additionalDirectories,omitempty"`
	SystemPrompt          *SystemPrompt  `json:"systemPrompt,omitempty"`
}

// SystemPrompt is the client-provided system-level instructions for a
// session. yaah implements the append mode; every other mode (and any
// non-text content block) is refused so the capability is honest.
type SystemPrompt struct {
	Mode    string              `json:"mode"`
	Content []SystemPromptBlock `json:"content"`
}

// SystemPromptBlock is one block of systemPrompt content. Only text
// blocks are accepted; a block of any other type keeps its type so the
// refusal can name it.
type SystemPromptBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// McpServerRef is one client-declared MCP server (stdio or HTTP).
type McpServerRef struct {
	Type    string        `json:"type,omitempty"`
	Name    string        `json:"name,omitempty"`
	Command string        `json:"command,omitempty"`
	Args    []string      `json:"args,omitempty"`
	Env     []EnvVariable `json:"env,omitempty"`
	URL     string        `json:"url,omitempty"`
	Headers []HttpHeader  `json:"headers,omitempty"`
}

// HttpHeader is one header an HTTP MCP server's requests carry.
type HttpHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// EnvVariable is one environment variable for an MCP server process.
type EnvVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
