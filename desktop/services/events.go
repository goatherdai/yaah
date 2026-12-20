package services

import (
	"encoding/json"

	"github.com/goatherdai/yaah/internal/jsonrpc"
)

// UIEvent is the structured payload emitted on yaah:stream:<workspaceID>.
// The renderer dispatches on Type; Update/Params stay raw ACP JSON so a new
// session/update variant does not require a Go change.
type UIEvent struct {
	Type        string          `json:"type"`
	WorkspaceID string          `json:"workspaceId,omitempty"`
	SessionID   string          `json:"sessionId,omitempty"`
	Update      json.RawMessage `json:"update,omitempty"`
	RequestID   json.RawMessage `json:"requestId,omitempty"`
	Params      json.RawMessage `json:"params,omitempty"`
	Method      string          `json:"method,omitempty"`
}

type sessionUpdateParams struct {
	SessionID string          `json:"sessionId"`
	Update    json.RawMessage `json:"update"`
}

// NormalizeNotification turns an id-less sidecar message into a UI event.
func NormalizeNotification(workspaceID string, msg jsonrpc.Message) UIEvent {
	ev := UIEvent{
		WorkspaceID: workspaceID,
		Method:      msg.Method,
		Params:      msg.Params,
	}
	switch msg.Method {
	case "session/update":
		ev.Type = "session_update"
		var params sessionUpdateParams
		if json.Unmarshal(msg.Params, &params) == nil {
			ev.SessionID = params.SessionID
			ev.Update = params.Update
			ev.Params = nil
		}
	case "yaah/wake":
		ev.Type = "wake"
		// The wake notification's params are the session id plus the
		// digest prompt. The stream layer drops events without a
		// routed session, so without this the firing is invisible.
		var params struct {
			SessionID string `json:"sessionId"`
			Prompt    string `json:"prompt"`
		}
		if json.Unmarshal(msg.Params, &params) == nil {
			ev.SessionID = params.SessionID
		}
	default:
		ev.Type = "notification"
	}
	return ev
}

// NormalizeRequest turns a server-initiated JSON-RPC request into a UI event.
// The request id is kept so the renderer's answer can be correlated back
// through ACPClient.RespondPermission / RespondElicitation.
func NormalizeRequest(workspaceID string, msg jsonrpc.Message) UIEvent {
	ev := UIEvent{
		WorkspaceID: workspaceID,
		Method:      msg.Method,
		RequestID:   msg.ID,
		Params:      msg.Params,
	}
	switch msg.Method {
	case "session/request_permission":
		ev.Type = "permission_request"
		if req, err := ParsePermissionRequest(msg); err == nil {
			ev.SessionID = req.SessionID
		}
	case "elicitation/create":
		ev.Type = "elicitation_request"
		if req, err := ParseElicitationRequest(msg); err == nil {
			ev.SessionID = req.SessionID
		}
	default:
		ev.Type = "request"
	}
	return ev
}
