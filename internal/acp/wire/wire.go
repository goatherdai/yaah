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
}

// ClientSessionCaps mirrors the client's session capabilities object.
type ClientSessionCaps struct {
	Compaction FlexCap `json:"compaction,omitempty"`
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
	Logout *LogoutCaps `json:"logout,omitempty"`
}

// LogoutCaps is the empty capability object advertising logout.
type LogoutCaps struct{}

// SessionCaps are the optional session-method capabilities.
type SessionCaps struct {
	List    *SessionListCaps    `json:"list,omitempty"`
	Resume  *SessionResumeCaps  `json:"resume,omitempty"`
	Close   *SessionCloseCaps   `json:"close,omitempty"`
	Delete  *SessionDeleteCaps  `json:"delete,omitempty"`
	Options *SessionOptionsCaps `json:"options,omitempty"`
}

type SessionListCaps struct{}
type SessionResumeCaps struct{}
type SessionCloseCaps struct{}
type SessionDeleteCaps struct{}

// SessionOptionsCaps is the empty capability object advertising
// session/options (pre-session config preview).
type SessionOptionsCaps struct{}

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
	Cwd        string         `json:"cwd,omitempty"`
	McpServers []McpServerRef `json:"mcpServers,omitempty"`
}

// McpServerRef is one client-declared MCP server (stdio only).
type McpServerRef struct {
	Type    string        `json:"type,omitempty"`
	Name    string        `json:"name,omitempty"`
	Command string        `json:"command,omitempty"`
	Args    []string      `json:"args,omitempty"`
	Env     []EnvVariable `json:"env,omitempty"`
}

// EnvVariable is one environment variable for an MCP server process.
type EnvVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
