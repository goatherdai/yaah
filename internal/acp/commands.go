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

// handleSessionCompact triggers the session's context compaction (the
// JSON-RPC counterpart of the /compact command). The operation starts
// asynchronously: the response reports that compaction began, and the
// dispatch goroutine is free to keep serving this and other sessions
// while the compaction provider runs (up to the engine's five-minute
// bound). Progress and the summary arrive as session/update; overlaps
// are refused with the busy code.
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
		respErr(msg.ID, codeResourceNotFound, "unknown session id")
		return
	}
	s.startCompaction(msg, st, struct{}{}, respOK, respErr)
}

// startCompaction launches the manual compaction on st, refusing the
// overlaps the session's run gate forbids: a prompt turn in flight, or a
// compaction already running. result is the success payload to answer
// with — session/compact's empty object, or a PromptResult when the
// compaction was started by the /compact command (whose request is a
// session/prompt and must answer with the prompt result schema). The
// compaction goroutine is joined by bounded session teardown
// (retireSession, stopRun).
func (s *Server) startCompaction(msg jsonrpc.Message, st *sessionState, result any, respOK func(id json.RawMessage, result any), respErr func(id json.RawMessage, code int, message string)) {
	compact, ok := st.sess.(compactableSession)
	if !ok {
		respErr(msg.ID, jsonrpc.CodeMethodNotFound, "compaction is not supported by this session")
		return
	}
	s.mu.Lock()
	if st.run != nil && st.run.cancel != nil {
		s.mu.Unlock()
		respErr(msg.ID, codeBusy, "cannot compact while a turn is running")
		return
	}
	if st.compact != nil {
		s.mu.Unlock()
		respErr(msg.ID, codeBusy, "a compaction is already running for this session")
		return
	}
	done := make(chan struct{})
	st.compact = &runningCompaction{done: done}
	s.mu.Unlock()
	s.logf("manual compaction started: %s", st.id)
	go func() {
		defer close(done)
		// Compact reports a refusal (a turn holding the run gate) as
		// false; the session surfaces the reason as a control
		// message, so nothing is silently dropped.
		compact.Compact()
		s.mu.Lock()
		st.compact = nil
		s.mu.Unlock()
	}()
	respOK(msg.ID, result)
}

// cancelTurn cancels the in-flight prompt turn of the given session, if
// any. Idempotent: an unknown session or an idle one is a no-op (the
// shared body of session/cancel and the /stop command).
func (s *Server) cancelTurn(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.sessions[sessionID]
	if !ok {
		s.logf("cancel ignored: unknown session %q", sessionID)
		return
	}
	if st.run == nil || st.run.cancel == nil {
		s.logf("cancel ignored: no prompt in flight for %s", sessionID)
		return
	}
	s.logf("cancelling prompt turn: %s", sessionID)
	st.run.cancel()
}

func (s *Server) handleSessionSteer(msg jsonrpc.Message, respOK func(id json.RawMessage, result any), respErr func(id json.RawMessage, code int, message string)) {
	p, st, ok := s.sessionTextRequest(msg, "session/steer", respErr)
	if !ok {
		return
	}
	if code, message := s.opSteer(st, p.Text); code != 0 {
		respErr(msg.ID, code, message)
		return
	}
	respOK(msg.ID, struct{}{})
}

// opSteer delivers steering text to the running turn. A non-zero code
// is the error to answer with; the wording matches the TUI command
// rules (steer targets the running turn, an idle session refuses).
func (s *Server) opSteer(st *sessionState, text string) (int, string) {
	steer, supported := st.sess.(steerableSession)
	if !supported {
		return jsonrpc.CodeMethodNotFound, "steering is not supported by this session"
	}
	s.mu.Lock()
	running := st.run != nil && st.run.cancel != nil
	s.mu.Unlock()
	if !running {
		return codeBusy, "no turn is running"
	}
	if !steer.Steer(text) {
		return codeBusy, "steer queue full"
	}
	return 0, ""
}

func (s *Server) handleSessionFollowup(msg jsonrpc.Message, respOK func(id json.RawMessage, result any), respErr func(id json.RawMessage, code int, message string)) {
	p, st, ok := s.sessionTextRequest(msg, "session/followup", respErr)
	if !ok {
		return
	}
	if code, message := s.opFollowUp(st, p.Text); code != 0 {
		respErr(msg.ID, code, message)
		return
	}
	respOK(msg.ID, struct{}{})
}

// opFollowUp queues follow-up text for the running turn. A non-zero
// code is the error to answer with.
func (s *Server) opFollowUp(st *sessionState, text string) (int, string) {
	followUp, supported := st.sess.(followUpSession)
	if !supported {
		return jsonrpc.CodeMethodNotFound, "follow-ups are not supported by this session"
	}
	s.mu.Lock()
	running := st.run != nil && st.run.cancel != nil
	s.mu.Unlock()
	if !running {
		return codeBusy, "no turn is running"
	}
	if !followUp.FollowUp(text) {
		return codeBusy, "follow-up queue full"
	}
	return 0, ""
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
		respErr(msg.ID, codeResourceNotFound, "unknown session id")
		return p, nil, false
	}
	if !running {
		respErr(msg.ID, codeBusy, "no turn is running")
		return p, nil, false
	}
	return p, st, true
}
