package acp

import (
	"encoding/json"

	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/goatherdai/yaah/internal/mcp"
)

// mcpStatusSession is the optional seam the session/mcp extension reads:
// the session's configured MCP servers, the same facts the TUI's info
// pane shows from MCPInfos(). *agentSession satisfies it.
type mcpStatusSession interface {
	MCPInfos() []mcp.ServerInfo
}

// MCPServerStatus is one server row of the session/mcp result.
type MCPServerStatus struct {
	Name      string `json:"name"`
	Transport string `json:"transport,omitempty"`
	Command   string `json:"command,omitempty"`
	URL       string `json:"url,omitempty"`
	Connected bool   `json:"connected"`
	ToolCount int    `json:"toolCount"`
	Error     string `json:"error,omitempty"`
}

// MCPStatusResult is the result of the yaah session/mcp extension. An
// empty page is an empty array, never null.
type MCPStatusResult struct {
	Servers []MCPServerStatus `json:"servers"`
}

// handleSessionMCP implements the yaah session/mcp extension (ACP-20): the
// per-session MCP server status — name, transport, connection state, tool
// count, and the init error when one failed — so a client can render the
// same status surface the TUI does without a prompt round-trip. The method
// is advertised under _meta.yaah.extensions.
func (s *Server) handleSessionMCP(
	msg jsonrpc.Message,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	var p SessionTargetParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "session/mcp: invalid params: "+err.Error())
			return
		}
	}
	if p.SessionID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "sessionId is required")
		return
	}
	s.mu.Lock()
	st := s.sessions[p.SessionID]
	s.mu.Unlock()
	if st == nil {
		respErr(msg.ID, codeResourceNotFound, "unknown session id")
		return
	}
	sess, ok := st.sess.(mcpStatusSession)
	if !ok {
		respErr(msg.ID, jsonrpc.CodeMethodNotFound, "session/mcp is not supported by this session")
		return
	}
	infos := sess.MCPInfos()
	servers := make([]MCPServerStatus, 0, len(infos))
	for _, info := range infos {
		servers = append(servers, MCPServerStatus{
			Name:      info.Name,
			Transport: info.Transport,
			Command:   info.Command,
			URL:       info.URL,
			Connected: info.Connected,
			ToolCount: info.ToolCount,
			Error:     info.Error,
		})
	}
	respOK(msg.ID, MCPStatusResult{Servers: servers})
}
