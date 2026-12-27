package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/goatherdai/yaah/internal/acp/wire"
	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/joinwait"
	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// ProtocolVersion is the ACP major version this server speaks.
const ProtocolVersion = wire.ProtocolVersion

// ErrInvalidCursor is the sentinel the ListSessions callback returns
// (possibly wrapped) for a malformed pagination cursor. session/list
// surfaces it as invalid params: the spec says agents SHOULD error on an
// invalid cursor rather than silently restart the list.
var ErrInvalidCursor = errors.New("invalid cursor")

// ErrNoSession is the sentinel the DeleteSession callback returns for
// an unknown session id, and the one the SessionFactory returns
// (wrapped) when a resume names a persisted conversation the store
// never issued. session/delete succeeds silently for the former
// (deleting an already-deleted or never-created session is a no-op);
// session/load and session/resume map the latter to the spec's
// resource-not-found code with a clean message, never the raw store
// error text. Every other error is a real store failure and is
// reported.
var ErrNoSession = errors.New("unknown session")

// defaultPermissionTimeout bounds how long a session/request_permission
// or elicitation/create wait for the client when PermissionTimeout is
// not set (the same bound approval.go and elicitation.go apply). It is the
// shared control-plane answer timeout: an ACP approval and an ACP question
// wait exactly as long as one on the TUI or web surface instead of the three
// surfaces drifting to 30s, 5m and "forever".
const defaultPermissionTimeout = control.AnswerTimeout

// Session is the narrow capability the ACP server needs from an agent
// session. *agentSession in cmd/yaah satisfies this interface.
type Session interface {
	// RunPrompt runs one turn. The bool reports whether the answer was
	// streamed through the view.
	RunPrompt(ctx context.Context, prompt string) (string, bool, error)
	// TurnBudgetExhausted reports whether the last Run ended because a
	// request budget (soft tool-turn cap or hard iteration limit) ran
	// out rather than the model choosing to finish. session/prompt maps
	// it to stopReason max_turn_requests.
	TurnBudgetExhausted() bool
	// LastFinishReason reports the provider's canonical finish reason
	// for the last Run ("stop", "length", ...). session/prompt maps
	// "length" to stopReason max_tokens so a truncated turn is not
	// reported as a normal end.
	LastFinishReason() string
	SetView(agent.View)
	SetCtrlCh(chan<- control.Msg)
	// Start completes session construction after the server installed
	// the session-lifetime view and control channel: it rehydrates
	// background jobs and re-arms persisted watches, so those
	// notifications must find the surfaces already installed. The
	// server calls it once, last, in buildSession (the factory must
	// not).
	Start()
	// SetWakeTurnRequester installs the ACP wake policy. The server's
	// requester sends the yaah/wake extension notification (digest text
	// plus the compact fired-predicate summary) and returns false, so
	// the digest remains queued for the next session/prompt as well.
	SetWakeTurnRequester(func(text, summary string) bool)
	SetApproveCallFn(func(ctx context.Context, callID, name, args string) bool)
	// AgentSessionID returns the id of the underlying persisted
	// conversation (the memory-DB session id). The ACP server exposes
	// it as the ACP session id, so a later session/load in a fresh
	// process names the same conversation.
	AgentSessionID() string
	// History returns the session's conversation state (the
	// conversation the restored loop carries).
	History() []types.Message
	// DisplayHistory returns the session's conversation for replay on
	// session/load: the archived pre-compaction rows the store kept
	// plus the live conversation — the same projection the TUI resumes
	// with, so every consumer renders the same transcript.
	DisplayHistory() []types.Message
	// SetModel switches the provider and model subsequent turns use. The
	// contextWindow is what /models discovery reported for the pick (0 when
	// it reported none); the session carries it into window resolution.
	// An in-flight turn finishes on the model it started with. The bool
	// reports whether the switch landed; a provider the session cannot
	// construct leaves the routing untouched.
	SetModel(provider, model string, contextWindow int) bool
	// Mode reports the ACP mode vocabulary value ("build" or "plan")
	// the session's mode axis derives to.
	Mode() string
	// IsReadOnly reports the session's mode axis: whether this session
	// may mutate the workspace. Independent of the persona.
	IsReadOnly() bool
	// SetReadOnly switches the session's mode axis; effective at the
	// next loop build.
	SetReadOnly(readOnly bool)
	// ApprovalMode reports the session's approval axis
	// ("allow"/"ask"/"deny").
	ApprovalMode() string
	// SetApprovalMode switches the approval axis; an invalid value is
	// refused with an error.
	SetApprovalMode(mode string) error
	// ReasoningEffort reports the session's reasoning-effort selection
	// (""/low/medium/high); empty means the provider default.
	ReasoningEffort() string
	// SetReasoningEffort switches the reasoning-effort axis; an invalid
	// value is refused with an error.
	SetReasoningEffort(effort string) error
	// PersonaName reports the persona the session runs as. session/new
	// and session/load report it in _meta so a client can show which
	// persona the session actually is.
	PersonaName() string
	// SetPersona switches the persona of the ADDRESSED session; the
	// change is effective at the next loop build. An invalid name is
	// refused with an error naming the miss reason.
	SetPersona(name string) error
	// SetClientSystemPrompt records the client-supplied system prompt
	// fragment (session/new/load/resume systemPrompt, append mode).
	// The change is effective at the next loop build; live sessions
	// re-apply it immediately for subsequent prompts.
	SetClientSystemPrompt(text string)
	// ProviderName and ModelName report the current selection, which the
	// ACP server renders as the model picker's currentValue.
	ProviderName() string
	ModelName() string
	// WorldStatus reports the session's workspace/dispatch-world posture;
	// the zero value is omitted from session/new and session/load results.
	WorldStatus() worldinfo.Status
	Close()
	ToolReg() *tools.Registry
}

// BuildOptions are the per-session inputs the ACP server passes to the
// session factory. Every session gets its own cwd (the protocol's
// working directory), its own client-declared MCP servers, and either a
// fresh conversation (empty ResumeID) or the persisted one named by
// ResumeID (unknown ids fail the build).
type BuildOptions struct {
	ResumeID   string
	Cwd        string
	MCPServers []McpServerRef
	// AdditionalDirectories are the client-declared extra workspace
	// roots, validated absolute and canonicalized on intake. yaah's file
	// tool surface is not cwd-confined, so an unconfined server needs no
	// extra plumbing: the session records them and access follows the
	// existing permission policy. A server with WorkspaceConfined set
	// never receives them — the parameter is unadvertised and rejected.
	AdditionalDirectories []string
	// SystemPrompt is the client-provided session instruction text
	// (systemPrompt append mode, text blocks joined), already validated:
	// empty means none was sent.
	SystemPrompt string
}

// SessionFactory builds one underlying agent session. It is invoked
// once per session/new or session/load; several sessions may coexist in
// one process, each with its own cwd.
type SessionFactory func(BuildOptions) (Session, error)

// Server is an ACP v1 agent speaking newline-delimited JSON-RPC 2.0
// over stdin/stdout. All diagnostics go to the logf sink so stdout
// stays clean for protocol JSON.
type Server struct {
	version    string
	logf       func(format string, args ...any)
	stdin      io.Reader
	stdout     io.Writer
	newSession SessionFactory

	// catalog, when non-nil, lists the models a client may switch
	// between. It backs the model picker: session/new and session/load
	// advertise its contents as configOptions, and
	// session/set_config_option validates the requested value against it
	// and echoes the recomputed set. Nil or empty means no picker is
	// advertised at all (configOptions is omitted) — session builds never
	// fail because discovery is unavailable. Options is called per
	// request, so a later provider switch is reflected without
	// restarting the server. Wired via NewServer; see ModelCatalog.
	catalog ModelCatalog

	// ListSessions, when non-nil, backs session/list
	// (sessionCapabilities.list). It receives the canonical absolute cwd
	// filter ("" matches any cwd) and the opaque cursor from the request,
	// applies the page size itself, and returns one page plus the
	// next-page cursor ("" = last page). A wrapped ErrInvalidCursor is
	// surfaced as invalid params; other errors as internal errors.
	ListSessions func(cwdFilter, cursor string) ([]SessionInfo, string, error)

	// DeleteSession, when non-nil, backs session/delete
	// (sessionCapabilities.delete). A wrapped ErrNoSession marks an
	// unknown id, which succeeds silently per spec; other errors are
	// internal errors and keep the session listed.
	DeleteSession func(id string) error

	// ListWorkflows, when non-nil, backs workflow/list
	// (workflowCapabilities.list): discovery of the runnable workflow
	// specs for a client's picker. It receives the canonical absolute cwd
	// and returns the specs (an empty page is an empty array).
	ListWorkflows func(cwd string) ([]WorkflowInfo, error)

	// SaveApproval, when non-nil, backs `allow-always`: the decision is
	// persisted project-scoped (cwd, tool, resource) so a later session in
	// the same workspace does not re-ask. A returned error is logged, never
	// fatal — the session-scoped remember covers the rest of this session.
	// Nil (tests, embedders) keeps always decisions session-scoped.
	SaveApproval func(cwd, tool, resource string) error

	// AvailableCommands, when non-nil, discovers the slash-command palette
	// for a session cwd. The server sends an available_commands_update after
	// session/new, session/load, and session/resume.
	AvailableCommands func(cwd string) []AvailableCommand

	// Logout, when non-nil, backs the ACP logout method and the
	// agentCapabilities.auth.logout advertisement. It removes yaah-side
	// stored OAuth credentials; nil leaves logout unadvertised.
	Logout func() error

	// AuthStatus, when non-nil, backs the auth/status method and the
	// agentCapabilities.auth.status advertisement: the connection's
	// credential posture — whether a session can start without a
	// sign-in, plus the configured accounts (display only). Nil leaves
	// the method unadvertised.
	AuthStatus func() AuthStatusResponse

	// SetTitle, when non-nil, backs session/set_title and the
	// sessionCapabilities.title advertisement: it stores a client-chosen
	// title for a persisted session (which need not be live on this
	// connection) and returns the stored, possibly normalized title.
	// An unknown session must answer the store's not-found error so the
	// handler maps it to the spec's resource-not-found code.
	SetTitle func(sessionID, title string) (string, error)

	// WorkspaceConfined marks a server started with a workspace root
	// (--workspace): file access is confined to that root, so
	// client-declared additionalDirectories would be denied by the path
	// validator rather than granted. A confined server does not
	// advertise sessionCapabilities.additionalDirectories and rejects
	// the parameter outright — accepting and ignoring it would promise
	// access the containment refuses (review round 1). An unconfined
	// server accepts the directories: its file tool surface is not
	// cwd-confined, so the declared roots are reachable by policy.
	WorkspaceConfined bool

	// AutoAnswerQuestions, when true, answers question-tool prompts
	// with the first option. Used as the fallback when the client did
	// not advertise elicitation.form or no connection is live (the
	// connected-client path routes the question modal back
	// interactively). Default true.
	AutoAnswerQuestions bool

	// AutoContinue, when true, answers control.Continue messages with
	// "continue" when max iterations are reached. Default true.
	AutoContinue bool

	// PermissionTimeout bounds how long session/request_permission
	// waits for the client's decision. Default 5 minutes.
	PermissionTimeout time.Duration

	// sendUpdate is the live session/update sender. Set once when Run
	// starts; used by client-workspace terminal embedding.
	sendUpdate updateSender

	// conn is the live connection the server is serving over. Set once
	// when Run starts; server-initiated requests
	// (session/request_permission, elicitation/create) flow through it.
	// Nil means no routing is possible (never started, or a direct
	// dispatch in tests without a connection).
	conn *connection

	// clientCaps is the capability set the client advertised during
	// initialize; nil until then. It gates the elicitation path.
	clientCaps *ClientCaps

	// mu guards session identity, run state, and the pending-request
	// map. The agent session itself has its own locking.
	mu sync.Mutex

	sessions   map[string]*sessionState
	pendingReq map[string]chan clientResponse
	nextReqID  int
}

// sessionState is one ACP session: the underlying agent session, the
// working directory it was created with, and the single prompt turn it
// may have in flight. The ACP session id is the underlying persisted
// conversation id, so session/load can re-attach in a fresh process.
type sessionState struct {
	id   string
	sess Session
	cwd  string
	run  *runningPrompt
	// commands is the slash-command palette advertised for this session.
	// Prompts beginning with a known command name are translated before
	// they reach the model.
	commands []AvailableCommand
	// ctrl is the control channel of the prompt currently running in
	// this session. The question-tool handler installed on sess reads
	// it so prompts never cross sessions.
	ctrl chan control.Msg
	// view is the prompt's event translator. It remembers which tool
	// calls were already announced by a permission request, so the
	// later execution update reuses the same toolCallId.
	view *ViewWithWrite

	// baseCtrl / baseView are the session-lifetime control channel and
	// event view, installed when the session is built (see
	// installSessionSurfaces) and restored after every prompt turn.
	// Idle-time producers (manual compaction, role reload) and
	// between-run events report through them; baseCancel stops the
	// forwarder at teardown.
	baseCtrl   chan control.Msg
	baseView   *ViewWithWrite
	baseCancel context.CancelFunc

	// compact tracks the in-flight manual compaction, if any (ACP-09):
	// session/compact and /compact start the pass asynchronously, and
	// teardown joins it bounded.
	compact *runningCompaction

	// manualCompact is the ctrl translator's state for the open
	// manual-compaction card, so the card closes with an honest
	// outcome (ACP-10). Guarded by the server lock.
	manualCompact *manualCompaction

	// lastUsed/lastSize are the last context-occupancy facts the ctrl
	// translator saw (control.ContextInfo), so a usage_update emitted
	// for its _meta extension alone (control.UsageInfo, ACP-17) still
	// restates honest used/size values instead of zeros. Guarded by
	// the server lock.
	lastUsed int
	lastSize int

	// prunCtx is the context of the prompt currently running in this
	// session (nil outside a turn). Server-initiated requests that must
	// abandon with the turn — elicitation for question prompts — join
	// on it the way the permission bridge does.
	prunCtx context.Context

	// permAllow / permDeny hold this session's allow_always /
	// reject_always permission decisions, keyed by tool name. Per
	// session, never persisted: a fresh session re-asks.
	permAllow map[string]bool
	permDeny  map[string]bool

	// compactionSeq fuels the agent-owned compaction ids (cmp-<n>)
	// handed to each prompt's view. It lives here — session lifetime,
	// like the per-session permission decisions — because a fresh View
	// is built for every prompt turn and the id namespace must not
	// reset (a repeated compactionId patches the earlier card).
	compactionSeq atomic.Int64
	// escalationSeq is session-scoped for the same reason: a fresh View per
	// turn must not reuse escalation-1 across turns.
	escalationSeq atomic.Int64
}

// runningPrompt tracks the single in-flight turn. cancel aborts it;
// done joins the prompt goroutine — teardown joins (bounded by
// stopRunJoinTimeout) so close() cannot race a still-unwinding run,
// whose unwind touches state that teardown destroys.
type runningPrompt struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// runningCompaction tracks the in-flight manual compaction. There is no
// cancel: the engine bounds the pass by its own timeout, so teardown
// only joins done, bounded like a prompt run.
type runningCompaction struct {
	done chan struct{}
}

// manualCompaction is the ctrl translator's state for one manual
// compaction pass: the ACP compaction id of the open card, the summary
// if the pass produced one, and the last status note seen while the
// card was open — the no-op and skipped paths report by plain status,
// and the card must close with what actually happened.
type manualCompaction struct {
	id         string
	summary    string
	method     string
	lastNote   string
	summarized bool
}

// NewServer creates an ACP server. build constructs one underlying
// agent session per session/new or session/load. logf receives
// diagnostics (may be nil). catalog supplies the models the client may
// pick from; it may be nil, which leaves the model picker off.
func NewServer(build SessionFactory, version string, logf func(format string, args ...any), catalog ModelCatalog) *Server {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Server{
		version:             version,
		logf:                logf,
		catalog:             catalog,
		stdin:               os.Stdin,
		stdout:              os.Stdout,
		newSession:          build,
		AutoAnswerQuestions: true,
		AutoContinue:        true,
		PermissionTimeout:   control.AnswerTimeout,
		pendingReq:          make(map[string]chan clientResponse),
		sessions:            make(map[string]*sessionState),
	}
}

// connection serializes writes to stdout and issues server-initiated
// requests (session/request_permission).
type connection struct {
	mu   sync.Mutex
	w    io.Writer
	logf func(format string, args ...any)
}

func (c *connection) write(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		c.logf("marshal error: %v", err)
		return
	}
	c.mu.Lock()
	_, _ = fmt.Fprintln(c.w, string(data))
	c.mu.Unlock()
}

// notify writes a server->client JSON-RPC notification (no id, no response).
func (c *connection) notify(method string, params any) {
	data, err := json.Marshal(params)
	if err != nil {
		c.logf("marshal params: %v", err)
		return
	}
	c.write(jsonrpc.Message{JSONRPC: "2.0", Method: method, Params: data})
}

// sendUpdate writes one session/update notification. It is the single
// implementation behind both Server.sendUpdate (installed in Run) and the
// permission bridge, which may target a connection argument other than the
// server's current one.
func (c *connection) sendUpdate(sessionID string, update any) {
	raw, err := json.Marshal(update)
	if err != nil {
		c.logf("marshal update: %v", err)
		return
	}
	c.write(jsonrpc.Message{
		JSONRPC: "2.0",
		Method:  "session/update",
		Params:  rawOf(updateEnvelope{SessionID: sessionID, Update: raw}),
	})
}

// sendRequest writes a JSON-RPC request with the given numeric ID.
func (c *connection) sendRequest(id int, method string, params any) {
	data, err := json.Marshal(params)
	if err != nil {
		c.logf("marshal params: %v", err)
		return
	}
	c.write(jsonrpc.Message{
		JSONRPC: "2.0",
		ID:      json.RawMessage(fmt.Sprintf("%d", id)),
		Method:  method,
		Params:  data,
	})
}

func (s *Server) close() {
	s.mu.Lock()
	sessions := make([]*sessionState, 0, len(s.sessions))
	for _, st := range s.sessions {
		sessions = append(sessions, st)
	}
	s.sessions = make(map[string]*sessionState)
	// No connection is live after teardown; a wake notification from a
	// session that outlives Run must be a no-op, not a write to a dead pipe.
	s.conn = nil
	s.mu.Unlock()
	for _, st := range sessions {
		st.sess.Close()
	}
}

// Run starts the dispatch loop and blocks until ctx is cancelled or
// stdin reaches EOF.
func (s *Server) Run(ctx context.Context) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	c := &connection{w: s.stdout, logf: s.logf}
	s.mu.Lock()
	s.conn = c
	s.mu.Unlock()

	sendUpdate := c.sendUpdate
	s.mu.Lock()
	s.sendUpdate = sendUpdate
	s.mu.Unlock()

	respErr := func(id json.RawMessage, code int, message string) {
		c.write(jsonrpc.Message{
			JSONRPC: "2.0",
			ID:      id,
			Error:   &jsonrpc.Error{Code: code, Message: message},
		})
	}
	respOK := func(id json.RawMessage, result any) {
		if result == nil {
			result = json.RawMessage("{}")
		}
		c.write(jsonrpc.Message{
			JSONRPC: "2.0",
			ID:      id,
			Result:  rawOf(result),
		})
	}

	reader := bufio.NewReaderSize(s.stdin, 1<<20)

	// done closes when the reader loop exits (EOF).
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.dispatch(ctx, reader, c, sendUpdate, respOK, respErr)
	}()

	select {
	case <-ctx.Done():
		// Signal or external cancel: join the run, tear down the
		// session, and return. The reader goroutine exits with EOF when
		// the client side closes.
		s.logf("context cancelled")
		s.stopRun()
		s.close()
		return nil
	case <-done:
		return nil
	}
}

// stopRunJoinTimeout bounds how long shutdown waits for the prompt
// goroutine. A client that stops draining stdout can wedge the last
// update writes (the run goroutine blocks joining forwardCtrl, which
// is blocked in a write); when the bound expires, teardown proceeds
// anyway — matching the pre-join behavior of cancelling and exiting
// instead of hanging the process on SIGTERM.
const stopRunJoinTimeout = 2 * time.Second

// stopRun cancels every in-flight prompt and joins its goroutine, so
// shutdown never tears a session down while its run is still
// unwinding — RunPrompt persists state that close() destroys. Manual
// compactions have no cancel and are only joined; the session-lifetime
// control forwarders are cancelled. Each join is bounded: a wedged
// stdout write must not hang shutdown.
func (s *Server) stopRun() {
	s.mu.Lock()
	runs := make([]*runningPrompt, 0, len(s.sessions))
	compactions := make([]*runningCompaction, 0, len(s.sessions))
	baseCancels := make([]context.CancelFunc, 0, len(s.sessions))
	for _, st := range s.sessions {
		if st.run != nil {
			runs = append(runs, st.run)
		}
		if st.compact != nil {
			compactions = append(compactions, st.compact)
		}
		if st.baseCancel != nil {
			baseCancels = append(baseCancels, st.baseCancel)
		}
	}
	s.mu.Unlock()
	for _, r := range runs {
		if r.cancel != nil {
			r.cancel()
		}
	}
	for _, r := range runs {
		// Bounded per run, matching the two-phase structure: every cancel
		// fires before the first join waits, so one wedged run cannot
		// delay another run's cancellation.
		joinwait.JoinBounded(nil, r.done, stopRunJoinTimeout, s.logf)
	}
	for _, c := range compactions {
		joinwait.JoinBounded(nil, c.done, stopRunJoinTimeout, s.logf)
	}
	for _, cancel := range baseCancels {
		cancel()
	}
}

// batchUnsupportedMessage is the wire-visible reason this server gives for
// rejecting a JSON-RPC batch. The response-building logic is shared:
// jsonrpc.BatchUnsupportedResponses.
const batchUnsupportedMessage = "JSON-RPC batches are not supported by this ACP server"

// dispatch reads and executes protocol messages until EOF.
func (s *Server) dispatch(
	dispatchCtx context.Context,
	reader *bufio.Reader,
	c *connection,
	sendUpdate updateSender,
	respOK func(id json.RawMessage, result any),
	respErr func(id json.RawMessage, code int, message string),
) {
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err != io.EOF {
				s.logf("read error: %v", err)
			}
			s.logf("client closed stdin")
			// Join the run before teardown so close() cannot race the
			// prompt goroutine's unwind (which persists state that
			// close() destroys).
			s.stopRun()
			s.close()
			return
		}

		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			// Batches are not supported. Answer each request entry with
			// its own invalid-request error (never a bare id:null), skip
			// notification-only entries, and answer an empty batch once.
			if responses := jsonrpc.BatchUnsupportedResponses([]byte(line), batchUnsupportedMessage); len(responses) > 0 {
				c.write(responses)
			}
			continue
		}

		var msg jsonrpc.Message
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			s.logf("invalid JSON line: %v", err)
			// JSON-RPC 2.0: a parse error is answered with id null.
			respErr(json.RawMessage("null"), jsonrpc.CodeParseError, "parse error")
			continue
		}
		if msg.JSONRPC != "2.0" {
			s.logf("invalid request: jsonrpc = %q", msg.JSONRPC)
			id := msg.ID
			if len(id) == 0 {
				id = json.RawMessage("null")
			}
			respErr(id, jsonrpc.CodeInvalidRequest, "invalid request: jsonrpc must be \"2.0\"")
			continue
		}

		// Method empty: a response to one of our requests (routed to the
		// permission bridge) or a stray message to be dropped.
		if msg.Method == "" {
			if len(msg.ID) > 0 && (len(msg.Result) > 0 || msg.Error != nil) {
				// A response to one of our requests.
				s.resolvePending(msg)
			} else {
				id := msg.ID
				if len(id) == 0 {
					id = json.RawMessage("null")
				}
				respErr(id, jsonrpc.CodeInvalidRequest, "invalid request: method is required")
			}
			continue
		}

		// ID empty: notification. Initialized and cancel are handled;
		// the unknown ones are dropped per spec.
		if len(msg.ID) == 0 {
			switch msg.Method {
			case "notifications/initialized":
			case "session/cancel":
				s.handleCancel(msg)
			default:
				s.logf("dropped notification %s", msg.Method)
			}
			continue
		}

		switch msg.Method {
		case "initialize":
			var params InitializeParams
			if len(msg.Params) > 0 {
				_ = json.Unmarshal(msg.Params, &params)
			}
			// Capability-driven behavior is resolved from the stored set:
			// elicitation.form routes question prompts to elicitation/
			// create; nothing else gates yet.
			s.mu.Lock()
			s.clientCaps = params.ClientCapabilities
			s.mu.Unlock()
			// clientInfo is optional in ACP v1: a minimal client sends
			// only protocolVersion, so never dereference it unguarded.
			if params.ClientInfo != nil {
				s.logf("initialize: client %q requested protocol %d", params.ClientInfo.Name, params.ProtocolVersion)
			} else {
				s.logf("initialize: anonymous client requested protocol %d", params.ProtocolVersion)
			}
			respOK(msg.ID, InitializeResult{
				ProtocolVersion:   ProtocolVersion,
				AgentCapabilities: s.capabilities(),
				AgentInfo: ImplementationInfo{
					Name:    "yaah",
					Version: s.version,
				},
				AuthMethods: authMethodsFor(params.ClientCapabilities),
			})

		case "authenticate":
			// Validate the method name against the advertised catalog.
			// Deliberately no credential check and no network call: the
			// client is only declaring which advertised method it uses,
			// and may do so before provisioning a key.
			var params AuthenticateParams
			if len(msg.Params) > 0 {
				if err := json.Unmarshal(msg.Params, &params); err != nil {
					respErr(msg.ID, jsonrpc.CodeInvalidParams, "authenticate: invalid params: "+err.Error())
					continue
				}
			}
			if !validAuthMethod(params.MethodID) {
				respErr(msg.ID, jsonrpc.CodeInvalidParams, "authenticate: unknown auth method: "+params.MethodID)
				continue
			}
			// AuthenticateResponse carries only an optional _meta.
			respOK(msg.ID, struct{}{})

		case "auth/status":
			if s.AuthStatus == nil {
				respErr(msg.ID, jsonrpc.CodeMethodNotFound, "auth/status is not supported")
				continue
			}
			respOK(msg.ID, s.AuthStatus())

		case "session/set_title":
			s.handleSessionSetTitle(msg, respOK, respErr)

		case "logout":
			if s.Logout == nil {
				respErr(msg.ID, jsonrpc.CodeMethodNotFound, "logout is not supported")
				continue
			}
			if err := s.Logout(); err != nil {
				respErr(msg.ID, jsonrpc.CodeInternal, "logout: "+err.Error())
				continue
			}
			respOK(msg.ID, struct{}{})

		case "session/new":
			s.handleSessionNew(dispatchCtx, msg, sendUpdate, respOK, respErr)

		case "session/prompt":
			s.handlePrompt(msg, dispatchCtx, c, sendUpdate, respOK, respErr)

		case "session/load":
			s.handleSessionLoad(dispatchCtx, msg, sendUpdate, respOK, respErr)

		case "session/resume":
			s.handleSessionResume(dispatchCtx, msg, sendUpdate, respOK, respErr)

		case "session/list":
			s.handleSessionList(msg, respOK, respErr)

		case "session/close":
			s.handleSessionClose(msg, respOK, respErr)

		case "session/delete":
			s.handleSessionDelete(msg, respOK, respErr)

		case "session/set_mode":
			s.handleSetMode(dispatchCtx, msg, sendUpdate, respOK, respErr)

		case "session/set_agent":
			s.handleSetAgent(dispatchCtx, msg, sendUpdate, respOK, respErr)

		case "session/set_config_option":
			s.handleSetConfigOption(dispatchCtx, msg, sendUpdate, respOK, respErr)

		case "session/options":
			s.handleSessionOptions(dispatchCtx, msg, respOK, respErr)

		case "workflow/list":
			s.handleWorkflowList(msg, respOK, respErr)

		case "session/compact":
			s.handleSessionCompact(msg, respOK, respErr)

		case "session/steer":
			s.handleSessionSteer(msg, respOK, respErr)

		case "session/followup":
			s.handleSessionFollowup(msg, respOK, respErr)

		case "session/unqueue":
			s.handleSessionUnqueue(msg, respOK, respErr)

		case "session/mcp":
			s.handleSessionMCP(msg, respOK, respErr)

		default:
			respErr(msg.ID, jsonrpc.CodeMethodNotFound, "method not found: "+msg.Method)
		}
	}
}

// canonicalID canonicalizes a JSON-RPC id (number or string) into a
// stable map key for pending-request routing.
func (s *Server) canonicalID(id json.RawMessage) string {
	if len(id) == 0 {
		return ""
	}
	var v any
	if err := json.Unmarshal(id, &v); err != nil {
		return string(id)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return string(id)
	}
	return string(b)
}
