package acp

import (
	"encoding/json"

	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/goatherdai/yaah/internal/promptqueue"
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

// queuedSession is the optional addressable-input capability. Sessions that
// do not implement it retain the legacy bool-returning steer/follow-up path;
// moves and unqueue are unavailable rather than pretending an id was assigned.
type queuedSession interface {
	EnqueueSteer(text string) (id string, ok bool)
	EnqueueFollowUp(text string) (id string, ok bool)
	Unqueue(id string) (promptqueue.Entry, bool)
	// MoveQueued reports whether the entry moved and, when it did not, whether
	// it is still queued: a full target leaves it in place, which is a busy
	// answer rather than the "already ingested" a moved:false result means.
	MoveQueued(id, kind string) (entry promptqueue.Entry, moved, queued bool)
}

// queuedUnqueuer supplies the source kind with an unqueue result. The real
// session implements it so removal and kind reporting share one critical
// section; the narrow queuedSession contract remains sufficient for moves.
type queuedUnqueuer interface {
	UnqueueKind(id string) (promptqueue.Entry, string, bool)
}

// QueuedResult is the result of enqueueing through session/steer or
// session/followup. MovedQueuedResult is the queuedId move form.
type QueuedResult struct {
	QueuedID string `json:"queuedId"`
}

type MovedQueuedResult struct {
	QueuedID string `json:"queuedId"`
	Moved    bool   `json:"moved"`
}

// UnqueuedResult is the result of session/unqueue.
type UnqueuedResult struct {
	Removed bool    `json:"removed"`
	Kind    string  `json:"kind,omitempty"`
	Text    *string `json:"text,omitempty"`
}

func newUnqueuedResult(entry promptqueue.Entry, kind string, removed bool) UnqueuedResult {
	result := UnqueuedResult{Removed: removed}
	if !removed {
		return result
	}
	result.Kind = kind
	// A present pointer keeps text:"" on the wire for an empty user message;
	// removed:false omits both kind and text.
	result.Text = &entry.Text
	return result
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
	s.handleQueuedMessage(msg, "steer", respOK, respErr)
}

func (s *Server) handleSessionFollowup(msg jsonrpc.Message, respOK func(id json.RawMessage, result any), respErr func(id json.RawMessage, code int, message string)) {
	s.handleQueuedMessage(msg, "followup", respOK, respErr)
}

// handleQueuedMessage is the shared session/steer and session/followup body.
// Exactly one of text and queuedId selects enqueue or move; both operations
// require an in-flight turn, just as the legacy operations did.
func (s *Server) handleQueuedMessage(msg jsonrpc.Message, kind string, respOK func(id json.RawMessage, result any), respErr func(id json.RawMessage, code int, message string)) {
	method := "session/" + kind
	p, st, ok := s.queuedMessageRequest(msg, method, respErr)
	if !ok {
		return
	}
	queued, addressable := st.sess.(queuedSession)
	if p.QueuedID != nil {
		if !addressable {
			respErr(msg.ID, jsonrpc.CodeMethodNotFound, "queued messages are not supported by this session")
			return
		}
		queuedID := *p.QueuedID
		_, moved, stillQueued := queued.MoveQueued(queuedID, kind)
		if !moved && stillQueued {
			// The entry is intact but the target queue is full. That is a busy
			// answer, not moved:false: a client reads moved:false as "already
			// ingested" and would drop a row that is still queued.
			respErr(msg.ID, codeBusy, queueFullMessage(kind))
			return
		}
		respOK(msg.ID, MovedQueuedResult{QueuedID: queuedID, Moved: moved})
		return
	}
	if addressable {
		id, enqueued := enqueueQueued(queued, kind, *p.Text)
		if !enqueued {
			respErr(msg.ID, codeBusy, queueFullMessage(kind))
			return
		}
		respOK(msg.ID, QueuedResult{QueuedID: id})
		return
	}
	if code, message := s.opQueuedLegacy(st, kind, *p.Text); code != 0 {
		respErr(msg.ID, code, message)
		return
	}
	// A legacy session cannot allocate an id; omitting it is intentional.
	respOK(msg.ID, struct{}{})
}

func queueFullMessage(kind string) string {
	if kind == "steer" {
		return "steer queue full"
	}
	return "follow-up queue full"
}

// opQueuedLegacy is the pre-addressable-session fallback, shared with the
// prompt-routed commands. A non-zero code is the error to answer with.
func (s *Server) opQueuedLegacy(st *sessionState, kind, text string) (int, string) {
	if kind == "steer" {
		return s.opSteer(st, text)
	}
	return s.opFollowUp(st, text)
}

// opQueuedText routes user text through the addressable queue when available,
// and otherwise through the existing bool-returning session capability. The
// slash commands use this same helper but keep their PromptResult response.
func (s *Server) opQueuedText(st *sessionState, kind, text string) (int, string) {
	if queued, ok := st.sess.(queuedSession); ok {
		if code, message := s.requireRunningTurn(st); code != 0 {
			return code, message
		}
		if _, enqueued := enqueueQueued(queued, kind, text); !enqueued {
			return codeBusy, queueFullMessage(kind)
		}
		return 0, ""
	}
	return s.opQueuedLegacy(st, kind, text)
}

func enqueueQueued(queued queuedSession, kind, text string) (string, bool) {
	if kind == "steer" {
		return queued.EnqueueSteer(text)
	}
	return queued.EnqueueFollowUp(text)
}

// opSteer delivers steering text to the running turn. A non-zero code
// is the error to answer with; the wording matches the TUI command
// rules (steer targets the running turn, an idle session refuses).
func (s *Server) opSteer(st *sessionState, text string) (int, string) {
	steer, supported := st.sess.(steerableSession)
	if !supported {
		return jsonrpc.CodeMethodNotFound, "steering is not supported by this session"
	}
	if code, message := s.requireRunningTurn(st); code != 0 {
		return code, message
	}
	if !steer.Steer(text) {
		return codeBusy, "steer queue full"
	}
	return 0, ""
}

// opFollowUp queues follow-up text for the running turn. A non-zero
// code is the error to answer with.
func (s *Server) opFollowUp(st *sessionState, text string) (int, string) {
	followUp, supported := st.sess.(followUpSession)
	if !supported {
		return jsonrpc.CodeMethodNotFound, "follow-ups are not supported by this session"
	}
	if code, message := s.requireRunningTurn(st); code != 0 {
		return code, message
	}
	if !followUp.FollowUp(text) {
		return codeBusy, "follow-up queue full"
	}
	return 0, ""
}

func (s *Server) requireRunningTurn(st *sessionState) (int, string) {
	s.mu.Lock()
	running := st.run != nil && st.run.cancel != nil
	s.mu.Unlock()
	if !running {
		return codeBusy, "no turn is running"
	}
	return 0, ""
}

// queuedMessageRequest validates the params shared by steer and followup and
// requires an in-flight turn, preserving the legacy methods' error ordering.
func (s *Server) queuedMessageRequest(msg jsonrpc.Message, method string, respErr func(id json.RawMessage, code int, message string)) (SessionTextParams, *sessionState, bool) {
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
	if (p.Text == nil) == (p.QueuedID == nil) {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "exactly one of text and queuedId is required")
		return p, nil, false
	}
	if p.Text != nil && *p.Text == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "text must not be empty")
		return p, nil, false
	}
	if p.QueuedID != nil && *p.QueuedID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "queuedId must not be empty")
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
	if p.QueuedID != nil {
		if _, supported := st.sess.(queuedSession); !supported {
			respErr(msg.ID, jsonrpc.CodeMethodNotFound, "queued messages are not supported by this session")
			return p, nil, false
		}
	}
	if !running {
		respErr(msg.ID, codeBusy, "no turn is running")
		return p, nil, false
	}
	return p, st, true
}

// handleSessionUnqueue removes an addressable entry whether or not a turn is
// running. An id the loop already took is a successful removed:false result.
func (s *Server) handleSessionUnqueue(msg jsonrpc.Message, respOK func(id json.RawMessage, result any), respErr func(id json.RawMessage, code int, message string)) {
	var p SessionQueuedIDParams
	if len(msg.Params) > 0 {
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			respErr(msg.ID, jsonrpc.CodeInvalidParams, "session/unqueue: invalid params: "+err.Error())
			return
		}
	}
	if p.SessionID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "sessionId is required")
		return
	}
	if p.QueuedID == "" {
		respErr(msg.ID, jsonrpc.CodeInvalidParams, "queuedId is required")
		return
	}
	s.mu.Lock()
	st := s.sessions[p.SessionID]
	s.mu.Unlock()
	if st == nil {
		respErr(msg.ID, codeResourceNotFound, "unknown session id")
		return
	}
	queued, ok := st.sess.(queuedSession)
	if !ok {
		respErr(msg.ID, jsonrpc.CodeMethodNotFound, "queued messages are not supported by this session")
		return
	}
	if unqueuer, ok := st.sess.(queuedUnqueuer); ok {
		entry, kind, removed := unqueuer.UnqueueKind(p.QueuedID)
		respOK(msg.ID, newUnqueuedResult(entry, kind, removed))
		return
	}
	entry, removed := queued.Unqueue(p.QueuedID)
	respOK(msg.ID, newUnqueuedResult(entry, "", removed))
}
