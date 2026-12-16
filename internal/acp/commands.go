package acp

import (
	"encoding/json"

	"github.com/goatherdai/yaah/internal/jsonrpc"
)

type compactableSession interface {
	Compact() bool
}

type steerableSession interface {
	Steer(string) bool
}

type followUpSession interface {
	FollowUp(string) bool
}

// handleSessionCompact triggers the session's context compaction (the ACP
// counterpart of the TUI :compact command).
func (s *Server) handleSessionCompact(msg jsonrpc.Message, respOK func(id json.RawMessage, result any), respErr func(id json.RawMessage, code int, message string)) {
	var p SessionTargetParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "session/compact: invalid params: "+err.Error())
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
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "unknown session: "+p.SessionID)
		return
	}
	compact, ok := st.sess.(compactableSession)
	if !ok {
		respErr(msg.ID, jsonrpc.CodeMethodNotFound, "compaction is not supported by this session")
		return
	}
	if !compact.Compact() {
		respErr(msg.ID, codeBusy, "cannot compact while a turn is running")
		return
	}
	respOK(msg.ID, struct{}{})
}

func (s *Server) handleSessionSteer(msg jsonrpc.Message, respOK func(id json.RawMessage, result any), respErr func(id json.RawMessage, code int, message string)) {
	p, st, ok := s.sessionTextRequest(msg, "session/steer", respErr)
	if !ok {
		return
	}
	steer, supported := st.sess.(steerableSession)
	if !supported {
		respErr(msg.ID, jsonrpc.CodeMethodNotFound, "steering is not supported by this session")
		return
	}
	if !steer.Steer(p.Text) {
		respErr(msg.ID, codeBusy, "steer queue full")
		return
	}
	respOK(msg.ID, struct{}{})
}

func (s *Server) handleSessionFollowup(msg jsonrpc.Message, respOK func(id json.RawMessage, result any), respErr func(id json.RawMessage, code int, message string)) {
	p, st, ok := s.sessionTextRequest(msg, "session/followup", respErr)
	if !ok {
		return
	}
	followUp, supported := st.sess.(followUpSession)
	if !supported {
		respErr(msg.ID, jsonrpc.CodeMethodNotFound, "follow-ups are not supported by this session")
		return
	}
	if !followUp.FollowUp(p.Text) {
		respErr(msg.ID, codeBusy, "follow-up queue full")
		return
	}
	respOK(msg.ID, struct{}{})
}

// sessionTextRequest validates params and requires an in-flight turn (steer
// and follow-up target the running turn, mirroring the TUI command rules).
func (s *Server) sessionTextRequest(msg jsonrpc.Message, method string, respErr func(id json.RawMessage, code int, message string)) (SessionTextParams, *sessionState, bool) {
	var p SessionTextParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, method+": invalid params: "+err.Error())
			return p, nil, false
		}
	}
	if p.SessionID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "sessionId is required")
		return p, nil, false
	}
	if p.Text == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "text is required")
		return p, nil, false
	}
	s.mu.Lock()
	st := s.sessions[p.SessionID]
	running := st != nil && st.run != nil && st.run.cancel != nil
	s.mu.Unlock()
	if st == nil {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "unknown session: "+p.SessionID)
		return p, nil, false
	}
	if !running {
		respErr(msg.ID, codeBusy, "no turn is running")
		return p, nil, false
	}
	return p, st, true
}
