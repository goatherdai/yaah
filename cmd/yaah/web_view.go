package yaah

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/compactiontext"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/todo"
	"github.com/goatherdai/yaah/internal/toolfmt"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// wireAgent is one persona in the palette payload.
type wireAgent struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type wireOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type wireMCPServer struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
	Connected bool   `json:"connected"`
	ToolCount int    `json:"toolCount"`
	Error     string `json:"error,omitempty"`
}

type wireHeaderMeta struct {
	Provider    string          `json:"provider"`
	Model       string          `json:"model"`
	SessionMode string          `json:"sessionMode,omitempty"`
	MCPServers  []wireMCPServer `json:"mcpServers"`

	// World posture, flat on the header frame so the Alpine client can read
	// it without a nested shape. Every field is omitted when the session
	// never derived a status (the zero value), which hides the badge.
	Workspace     string `json:"workspace,omitempty"`
	Isolated      bool   `json:"isolated"`
	WorkspaceRoot string `json:"workspaceRoot,omitempty"`
	Mode          string `json:"mode,omitempty"`
	Containment   string `json:"containment,omitempty"`
	Jail          bool   `json:"jail"`
	Network       string `json:"network,omitempty"`
	World         string `json:"world,omitempty"`
	WorldResolved string `json:"worldResolved,omitempty"`
	WorldReport   string `json:"worldReport,omitempty"`
	WorldDegraded bool   `json:"worldDegraded,omitempty"`
	WorldReason   string `json:"worldReason,omitempty"`
}

// wireWorldMeta is the world subset the view caches so a model switch
// (SetHeader) re-sends the posture unchanged. It flattens onto
// wireHeaderMeta when the frame is built.
type wireWorldMeta struct {
	Workspace     string
	Isolated      bool
	WorkspaceRoot string
	Mode          string
	Containment   string
	Jail          bool
	Network       string
	World         string
	WorldResolved string
	WorldReport   string
	WorldDegraded bool
	WorldReason   string
}

type wireTodo struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Status  string `json:"status"`
	// Priority is always serialized: the absence of a priority is meaningful
	// (the item simply has none) and omitempty made the field vanish from the
	// frame, so the client saw two different row shapes.
	Priority string `json:"priority"`
}

// wireTodoOf maps a todo-store item onto the SSE wire shape. ID is the item's
// stable identity: the client keys per-row state (expansion, animation,
// scroll anchoring) off it and only falls back to the array index when it is
// empty, so dropping it reattached that state to the wrong todo after a
// reorder (yaah-ljk).
func wireTodoOf(item todo.Item) wireTodo {
	return wireTodo{
		ID:       item.ID,
		Content:  item.Content,
		Status:   item.Status,
		Priority: item.Priority,
	}
}

type sseWireEvent struct {
	Type string `json:"type"`

	Text    string `json:"text,omitempty"`
	Content string `json:"content,omitempty"`

	Name   string `json:"name,omitempty"`
	Args   string `json:"args,omitempty"`
	Result string `json:"result,omitempty"`
	Ms     int64  `json:"ms,omitempty"`
	Error  string `json:"error,omitempty"`
	// Outcome is the call's structured result ("cancelled", "error", …).
	// A client renders a cancelled call as interrupted instead of deriving
	// failure from Error, which is non-empty for a queue-cancelled call
	// (yaah-77f1.3).
	Outcome string `json:"outcome,omitempty"`
	// ToolKey is the call's session-unique identity: a client correlates a
	// tool.end with its tool.start by it. ToolID is the run-scoped dispatch
	// ordinal (it restarts at 1 on every prompt), kept for older consumers.
	ToolKey string `json:"tool_key,omitempty"`
	ToolID  int64  `json:"tool_id,omitempty"`
	Summary string `json:"summary,omitempty"`

	Role   string `json:"role,omitempty"`
	Model  string `json:"model,omitempty"`
	Prompt string `json:"prompt,omitempty"`

	World         string `json:"world,omitempty"`
	WorldDegraded bool   `json:"world_degraded,omitempty"`
	WorldReason   string `json:"world_reason,omitempty"`

	Response      string `json:"response,omitempty"`
	ContextTokens int    `json:"context_tokens,omitempty"`
	ContextWindow int    `json:"context_window,omitempty"`
	// Interrupted marks a done frame whose run ended by a deliberate
	// stop: the response is the sealed partial, and there is no error.
	Interrupted bool `json:"interrupted,omitempty"`

	// Running appears only on the ctrl.state catch-up frame sent when a
	// client connects, so it is a pointer: absent everywhere else.
	Running *bool `json:"running,omitempty"`

	ID string `json:"id,omitempty"`
	// CallID is the provider's tool_call id on a ctrl.approval frame. ID is the
	// client's own answer id; CallID identifies the call the decision applies
	// to, so the client can correlate the dialog with the tool row.
	CallID   string       `json:"call_id,omitempty"`
	Header   string       `json:"header,omitempty"`
	Question string       `json:"question,omitempty"`
	Options  []wireOption `json:"options,omitempty"`
	Multi    bool         `json:"multi,omitempty"`

	Meta *wireHeaderMeta `json:"meta,omitempty"`

	Items   []wireTodo `json:"items,omitempty"`
	MaxIter int        `json:"max_iter,omitempty"`

	Tokens int `json:"tokens,omitempty"`
	Window int `json:"window,omitempty"`

	Models    []string          `json:"models,omitempty"`
	Providers map[string]string `json:"providers,omitempty"`

	// Agents is the persona picker payload: every primary-capable
	// persona with its description (the palette's agent group).
	Agents []wireAgent `json:"agents,omitempty"`
	// Current marks the persona the session runs as in the ctrl.agents
	// frame, so the palette can mark it instead of guessing from the
	// derived mode word (wrong for registry personas).
	Current string `json:"current,omitempty"`
}

func marshalWire(we sseWireEvent) []byte {
	data, _ := json.Marshal(we)
	return data
}

// SendConnect sends the header info and current todo state to a newly
// connected SSE client, catching it up to the current session state.
func (v *sseView) SendConnect() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.writeLocked(marshalWire(sseWireEvent{Type: "ctrl.header", Meta: v.headerLocked()}))
	if len(v.todos) > 0 {
		v.writeLocked(marshalWire(sseWireEvent{Type: "ctrl.todos", Items: v.todos}))
	}
}

// SetHeader updates the cached header meta and re-sends it to the
// connected client, e.g. after a model switch.
func (v *sseView) SetHeader(provider, model string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.provider = provider
	v.model = model
	v.writeLocked(marshalWire(sseWireEvent{Type: "ctrl.header", Meta: v.headerLocked()}))
}

// SetSessionMode updates the header's plan/build badge.
func (v *sseView) SetSessionMode(mode string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.sessionMode = mode
	v.writeLocked(marshalWire(sseWireEvent{Type: "ctrl.header", Meta: v.headerLocked()}))
}

type sseView struct {
	w  http.ResponseWriter
	rc *http.ResponseController
	mu sync.Mutex

	// stalled is set once a write has failed (deadline, broken pipe). Every
	// later write is then a no-op: retrying against a dead connection would
	// burn the write timeout per event for the rest of the run. stallCh is
	// closed at that same moment to release the /api/stream handler, which
	// owns this view's teardown. Both are nil-safe so bare struct literals
	// (tests) keep working.
	stalled atomic.Bool
	stallCh chan struct{}

	// writeTimeout bounds one write; zero means sseWriteTimeout. A field so
	// the stall test can use a short deadline on a real connection.
	writeTimeout time.Duration

	// header info set from the session on SSE connect
	provider    string
	model       string
	sessionMode string
	mcpServers  []wireMCPServer
	// world is the session posture, populated once when the view is built and
	// re-sent unchanged by SetHeader.
	world wireWorldMeta

	// current todo state — updated by forwardCtrl; sent on SSE connect
	todos []wireTodo

	// roleRegistry resolves delegate tool labels (yaah-nkdc); nil = role id.
	roleRegistry *subagent.RoleRegistry
}

// AcceptsEventsBetweenRuns reports that writes are mutex-guarded and can be
// delivered from the background-job goroutine outside a run.
func (v *sseView) AcceptsEventsBetweenRuns() bool { return true }

// headerLocked builds the header frame from cached state, assuming v.mu is
// held. Keeping one builder is what makes SetHeader preserve the world.
func (v *sseView) headerLocked() *wireHeaderMeta {
	h := &wireHeaderMeta{
		Provider:    v.provider,
		Model:       v.model,
		SessionMode: v.sessionMode,
		MCPServers:  v.mcpServers,
	}
	h.Workspace = v.world.Workspace
	h.Isolated = v.world.Isolated
	h.WorkspaceRoot = v.world.WorkspaceRoot
	h.Mode = v.world.Mode
	h.Containment = v.world.Containment
	h.Jail = v.world.Jail
	h.Network = v.world.Network
	h.World = v.world.World
	h.WorldResolved = v.world.WorldResolved
	h.WorldReport = v.world.WorldReport
	h.WorldDegraded = v.world.WorldDegraded
	h.WorldReason = v.world.WorldReason
	return h
}

// worldHeaderOf flattens a derived status onto the cached header shape. The
// zero status maps to the zero value, so the client's badge is hidden.
func worldHeaderOf(s worldinfo.Status) wireWorldMeta {
	if s.IsZero() {
		return wireWorldMeta{}
	}
	return wireWorldMeta{
		Workspace:     s.Backend,
		Isolated:      s.Isolated,
		WorkspaceRoot: s.Root,
		Mode:          s.Mode,
		Containment:   s.Containment,
		Jail:          s.JailOK,
		Network:       s.Network,
		World:         s.WorldReq,
		WorldResolved: s.ProposalWorld,
		WorldReport:   reportLane(s),
		WorldDegraded: s.Degraded,
		WorldReason:   s.Reason,
	}
}

// reportLane is the report-lane resolution when it differs from the proposal
// lane; empty otherwise, so the header stays flat and quiet by default.
func reportLane(s worldinfo.Status) string {
	if s.ReportWorld == s.ProposalWorld {
		return ""
	}
	return s.ReportWorld
}

func (v *sseView) HandleEvent(evt agent.Event) {
	var we sseWireEvent
	switch e := evt.(type) {
	case *agent.TokenDeltaEvent:
		we = sseWireEvent{Type: "token", Text: e.Text}
	case *agent.ThinkingEvent:
		we = sseWireEvent{Type: "thinking", Text: e.Text}
	case *agent.FlushEvent:
		we = sseWireEvent{Type: "flush", Content: e.Content}
	case *agent.ToolStartEvent:
		we = sseWireEvent{
			Type: "tool.start", ToolID: e.ID, ToolKey: e.Key,
			Name: e.Name, Args: e.Args,
			Summary: toolStartSummary(v.roleRegistry, e.Name, e.Args),
		}
	case *agent.ToolEndEvent:
		we = sseWireEvent{
			Type: "tool.end", ToolID: e.ID, ToolKey: e.Key,
			Name: e.Name, Args: e.Args,
			Result: e.Result, Ms: e.Duration.Milliseconds(), Error: e.Error,
			Outcome: string(e.Outcome),
			Summary: toolfmt.Summary(v.roleRegistry, e.Name, e.Args, e.Result),
		}
	case *agent.SubAgentStartEvent:
		we = sseWireEvent{
			Type: "subagent.start", Role: e.Role, Model: e.Model, Prompt: e.Prompt,
			World: e.World, WorldDegraded: e.WorldDegraded, WorldReason: e.WorldReason,
		}
	case *agent.SubAgentModelEvent:
		// Intentionally ignored: the browser's start frame already carries
		// the model when the caller knows it; the late correction is only
		// needed by views that keep a live per-dispatch row.
	case *agent.SubAgentEndEvent:
		// The end frame deliberately carries no world: the browser can only
		// correlate a sub-agent to a tool row heuristically, and the start
		// frame already owns that label. Sending it here let an end frame
		// stamp a concurrent dispatch's world onto a different row.
		we = sseWireEvent{Type: "subagent.end", Role: e.Role, Model: e.Model,
			Prompt: e.Prompt, Ms: e.Duration.Milliseconds(), Error: e.Error}
	case *agent.EscalationEvent:
		we = sseWireEvent{Type: "ctrl.status",
			Text: fmt.Sprintf("ESCALATION [%s] %s: %s", e.Severity, e.SubAgentRole, e.Summary)}
	case *agent.SteerIngestedEvent:
		// Intentionally ignored: the browser composes its own input echo, so
		// this session never rendered a pending row to settle (yaah-1616.7).
	case *agent.FollowUpIngestedEvent:
		// Intentionally ignored: same as SteerIngestedEvent.
	case *agent.DoneEvent:
		// Prefer the real provider-reported token count over the
		// char/4 estimate (which inflates with reasoning content).
		ct := e.ContextTokens
		if e.LastPromptTokensInclusive > 0 {
			ct = e.LastPromptTokensInclusive
		} else if e.LastPromptTokens > 0 {
			ct = e.LastPromptTokens
		}
		we = sseWireEvent{Type: "done", Response: e.Response, Error: e.Error,
			Interrupted:   e.Interrupted,
			ContextTokens: ct, ContextWindow: e.ContextWindow}
	case *agent.CompactionStartedEvent:
		// One plain busy status: compaction is running. No before/after
		// token arithmetic — the target numbers described a pre-pass
		// estimate, not an outcome (yaah-auc6, yaah-28md).
		we = sseWireEvent{Type: "ctrl.status", Text: control.CompactingNotice}
	case *agent.CompactionDoneEvent:
		if e.OldMsgCount == 0 {
			// Skipped/no-op pass: history unchanged upstream — one honest
			// line, no compaction claim (yaah-i19k). The shared event
			// ladder owns the wording (yaah-2q0c).
			we = sseWireEvent{Type: "ctrl.status", Text: e.HonestDoneLine()}
		} else {
			// The automatic path uses the same honest card the manual
			// :compact path below sends: which path ran (the shared event
			// ladder, yaah-2q0c), then the compacted context as normal
			// output. No percentages, no savings/elapsed detail line
			// (yaah-28md).
			block := e.HonestDoneLine()
			if body := compactiontext.After(e.Summary, e.IneffectiveNote); body != "" {
				// The summary rides the card, with the pass's own caveat
				// note (e.g. a cooldown notice) after it rather than
				// dropped (yaah-2q0c). A note without a summary already
				// IS the line — appending it again would double it.
				block += "\n\n" + body
			} else if e.IneffectiveNote == "" {
				// A summarizing pass produced neither summary nor note:
				// the honest card suffix.
				block += control.NoSummaryNote
			}
			we = sseWireEvent{Type: "ctrl.compaction", Text: block}
		}
	case *agent.TitleSetEvent:
		// Intentionally ignored: the web UI has no session-title display
		// yet; the /api/sessions endpoint serves titles from the store.
		return
	case *agent.AgentChangedEvent:
		// One-line persona marker in the status line, alongside the
		// compaction notices — session start and mid-session switches
		// (including the deprecated mode aliases). Only non-build personas
		// announce at start (yaah-21uk.10); the header's mode badge is
		// updated separately by SetSessionMode.
		we = sseWireEvent{Type: "ctrl.status", Text: e.Notice()}
	case *agent.ModeChangedEvent:
		// One-line mode marker in the status line: a mid-session regime
		// switch (the :mode picker) is announced in-band like a persona
		// switch; the header badge is updated by the driver's SetSessionMode.
		we = sseWireEvent{Type: "ctrl.status", Text: e.Notice()}
	case *agent.WakeEvent:
		// A watch fired between turns. The status line carries the digest's
		// first line; the model receives the full evidence in the injected
		// prompt, which the next turn streams as a normal assistant reply.
		we = sseWireEvent{Type: "ctrl.status", Text: "watch fired: " + firstLine(e.Text)}
	default:
		// Deliberately unmatched events emit no wire frame — the
		// previous fallthrough wrote an empty {"type":""} SSE event
		// for anything new (review B12).
		return
	}
	v.write(marshalWire(we))
}

// sseWriteTimeout bounds one SSE write. A client that stops reading fills
// the kernel buffers and would otherwise park fmt.Fprintf — and with it the
// BrokerView forwarder goroutine — indefinitely, hanging Run teardown on a
// dead tab. The handler's select on stallCh then releases the stream so the
// browser's EventSource reconnect gets a fresh lane.
const sseWriteTimeout = 5 * time.Second

func (v *sseView) write(data []byte) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.writeLocked(data)
}

// writeLocked writes SSE data assuming v.mu is already held.
func (v *sseView) writeLocked(data []byte) {
	if v.stalled.Load() {
		return
	}
	if v.rc != nil {
		// Deadline, not a server WriteTimeout: the stream is long-lived and
		// idle between events, so only the write itself must be bounded. On
		// writers without deadline support (httptest.ResponseRecorder) the
		// call is a no-op error and the write proceeds unbounded, as before.
		timeout := v.writeTimeout
		if timeout <= 0 {
			timeout = sseWriteTimeout
		}
		_ = v.rc.SetWriteDeadline(time.Now().Add(timeout))
	}
	if _, err := fmt.Fprintf(v.w, "data: %s\n\n", data); err != nil {
		v.stall()
		return
	}
	// The flush is where a small frame actually reaches the network, so a
	// failed flush must stall the view too. http.Flusher.Flush cannot
	// report the error; the ResponseController's Flush can, and it is the
	// same deadline-bounded write path. Bare test writers (rc nil) keep
	// the Flusher fallback.
	if v.rc != nil {
		if err := v.rc.Flush(); err != nil {
			v.stall()
			return
		}
	} else if f, ok := v.w.(http.Flusher); ok {
		f.Flush()
	}
}

// stall marks the stream dead after a failed write and releases the
// /api/stream handler exactly once. Nil-safe for bare struct literals.
func (v *sseView) stall() {
	if v.stalled.Swap(true) {
		return
	}
	if v.stallCh != nil {
		close(v.stallCh)
	}
}

type answerMap struct {
	mu      sync.Mutex
	pending map[string]chan<- string
}

func newAnswerMap() *answerMap {
	return &answerMap{pending: make(map[string]chan<- string)}
}

func (am *answerMap) register(id string, ch chan<- string) {
	am.mu.Lock()
	defer am.mu.Unlock()
	am.pending[id] = ch
}

func (am *answerMap) deliver(id, value string) bool {
	am.mu.Lock()
	defer am.mu.Unlock()
	ch, ok := am.pending[id]
	if !ok {
		return false
	}
	ch <- value
	delete(am.pending, id)
	return true
}

func (am *answerMap) cancel(id string) {
	am.mu.Lock()
	defer am.mu.Unlock()
	delete(am.pending, id)
}

// awaitModalDone blocks until the browser answers the outstanding prompt, the
// asker stops waiting, or the stream is torn down, and always releases the
// answer slot. Registering an id without releasing it leaked one map entry per
// question/approval/continue for the lifetime of the server (yaah-fcg); every
// exit path — answered, expired, superseded stream — releases it here.
//
// The done argument is the asker's stopped-waiting signal (yaah-i8a8): when it
// closes — decision timeout, cancelled run — the wait ends and the caller tells
// the browser to dismiss the dialog, which otherwise stays on screen looking
// answerable after the tool gave up.
func awaitModalDone(ctx context.Context, am *answerMap, id string, ansCh <-chan string, done <-chan struct{}) (string, bool) {
	defer am.cancel(id)
	select {
	case ans := <-ansCh:
		return ans, true
	case <-done:
		// select chooses uniformly among ready cases: a browser answer that
		// landed at the expiry instant can still be buffered. Drain it so the
		// waiter reports "answered" rather than "expired" — the user answered,
		// the client dialog already settled on that answer, so no expiry frame
		// is needed (Robin round 6, yaah-i8a8).
		//
		// This is NOT control.awaitAnswer's honor-the-answer drain: Done closes
		// only AFTER the asker stopped waiting (askSurfaceWithin/ApproveWithin
		// close it post-awaitAnswer), so the answer this returns is delivered to
		// a buffered channel the asker may no longer read — a late decision is
		// never acted on. The drain's job is solely to suppress a redundant
		// expiry frame for a dialog the user already answered (Robin round 7,
		// yaah-2qoy). The send cannot block: the answer channel is cap 1.
		select {
		case ans := <-ansCh:
			return ans, true
		default:
		}
		return "", false
	case <-ctx.Done():
		// Stream teardown must NOT honor a late answer: the run behind the
		// prompt is gone (same policy as control.awaitAnswer's ctx case).
		return "", false
	}
}

func forwardCtrl(ctx context.Context, ch <-chan control.Msg, v *sseView, am *answerMap, idGen *atomic.Int64) {
	// This loop must never park on a pending answer. Every frame is delivered
	// straight through and each prompt waits for its answer in its own
	// goroutine: blocking here would stall later control frames and, once the
	// channel filled, the producers feeding it — turning an unanswered dialog
	// into a stalled agent.
	//
	// The cost is that two prompts arriving together both emit, and the
	// browser's single dialog shows the later one. That is a pre-existing
	// limitation of the client, not something this loop can fix; queueing
	// modals client-side is the follow-up. What this loop does guarantee is
	// that no answer id outlives its prompt (see awaitModalDone).
	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				return
			}
			switch m := msg.(type) {
			case *control.Status:
				v.write(marshalWire(sseWireEvent{Type: "ctrl.status", Text: m.Text}))
			case *control.CompactionSummary:
				block := m.Header()
				if m.Summary != "" {
					block += "\n\n" + m.Summary
				} else {
					block += control.NoSummaryNote
				}
				v.write(marshalWire(sseWireEvent{Type: "ctrl.compaction", Text: block}))
			case *control.CompactionActivity:
				// TUI busy-gauge signal (yaah-uite). The web stream already
				// carries the manual path's persistent "compacting…" status
				// line and its summary card; there is no spinner to drive.
			case *control.Error:
				v.write(marshalWire(sseWireEvent{Type: "ctrl.error", Error: m.Err.Error()}))
			case *control.Question:
				id := fmt.Sprintf("q%d", idGen.Add(1))
				ansCh := make(chan string, 1)
				am.register(id, ansCh)
				opts := make([]wireOption, len(m.Options))
				for i, o := range m.Options {
					opts[i] = wireOption{Label: o.Label, Description: o.Description}
				}
				v.write(marshalWire(sseWireEvent{
					Type: "ctrl.question", ID: id,
					Header: m.Header, Question: m.Question,
					Options: opts, Multi: m.Multiple,
				}))
				// Detached so the loop keeps draining: holding it here
				// would stall delivery of every later control frame (and
				// the producers feeding the channel) until this prompt was
				// answered. awaitModalDone still releases the id on every exit
				// path, so the map cannot grow without bound.
				answerCh := m.AnswerCh
				done := m.Done
				go func() {
					if ans, ok := awaitModalDone(ctx, am, id, ansCh, done); ok {
						answerCh <- ans
					} else {
						// The asker stopped waiting (or the stream died):
						// dismiss the browser dialog so it cannot be answered
						// into a channel nobody reads (yaah-i8a8).
						v.write(marshalWire(sseWireEvent{Type: "ctrl.question_expired", ID: id}))
					}
				}()
			case *control.Approval:
				id := fmt.Sprintf("q%d", idGen.Add(1))
				ansCh := make(chan string, 1)
				am.register(id, ansCh)
				v.write(marshalWire(sseWireEvent{
					Type: "ctrl.approval", ID: id,
					CallID: m.CallID, Name: m.Name, Args: m.Args,
				}))
				approveCh := m.ApproveCh
				done := m.Done
				go func() {
					if ans, ok := awaitModalDone(ctx, am, id, ansCh, done); ok {
						approveCh <- (ans == "true")
					} else {
						v.write(marshalWire(sseWireEvent{Type: "ctrl.approval_expired", ID: id}))
					}
				}()
			case *control.Continue:
				id := fmt.Sprintf("q%d", idGen.Add(1))
				ansCh := make(chan string, 1)
				am.register(id, ansCh)
				v.write(marshalWire(sseWireEvent{
					Type:    "ctrl.continue",
					ID:      id,
					MaxIter: m.MaxIter,
				}))
				contCh := m.AnswerCh
				done := m.Done
				go func() {
					ans, ok := awaitModalDone(ctx, am, id, ansCh, done)
					if !ok {
						// The asker stopped waiting (Done closed) or the
						// stream was torn down: dismiss the browser dialog so
						// it cannot be answered into a channel nobody reads
						// (yaah-3p8y).
						v.write(marshalWire(sseWireEvent{Type: "ctrl.continue_expired", ID: id}))
						// Still deliver the stop: a stream that tears down
						// while the asker is waiting would otherwise park it
						// for the full answer timeout. Non-blocking, like the
						// ACP path's equivalent send: control.AskContinue
						// buffers the channel (cap 1) so this normally lands,
						// but the guard keeps a future unbuffered producer
						// from parking this goroutine forever after the asker
						// exited (Robin, yaah-3p8y).
						select {
						case contCh <- false:
						default:
						}
						return
					}
					contCh <- (ans == "yes")
				}()
			case *control.Todos:
				items := make([]wireTodo, len(m.Items))
				for i, item := range m.Items {
					items[i] = wireTodoOf(item)
				}
				v.mu.Lock()
				v.todos = items
				v.mu.Unlock()
				v.write(marshalWire(sseWireEvent{Type: "ctrl.todos", Items: items}))
			case *control.ContextInfo:
				ct := m.Tokens
				if m.LastPromptTokensInclusive > 0 {
					ct = m.LastPromptTokensInclusive
				} else if m.LastPromptTokens > 0 {
					ct = m.LastPromptTokens
				}
				v.write(marshalWire(sseWireEvent{Type: "ctrl.context", Tokens: ct, Window: m.Window}))
			case *control.ModelList:
				v.write(marshalWire(sseWireEvent{Type: "ctrl.models", Models: m.Models, Providers: m.ProviderNames}))
			case *control.Done:
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// --- tool summary helpers (shared helpers in internal/toolfmt) ---

var (
	urlFieldRe    = regexp.MustCompile(`"url"\s*:\s*"([^"]*)"`)
	urlsFieldRe   = regexp.MustCompile(`"urls"\s*:\s*\["([^"]*)"`)
	actionFieldRe = regexp.MustCompile(`"action"\s*:\s*"([^"]*)"`)
)

// toolStartSummary returns a brief description of what a tool does,
// based only on its name and arguments (before execution).
func toolStartSummary(reg *subagent.RoleRegistry, name, args string) string {
	switch name {
	case "bash":
		return args
	case "read":
		return toolfmt.FilePath(args)
	case "write":
		return "→ " + toolfmt.FilePath(args)
	case "edit":
		return toolfmt.FilePath(args)
	case "delete":
		return toolfmt.FilePath(args)
	case "grep":
		return shortPattern(args)
	case "glob":
		return shortPattern(args)
	case "http", "webfetch":
		if u := extractURL(args); u != "" {
			return u
		}
	case "git":
		if a := extractAction(args); a != "" {
			return a
		}
	case "delegate":
		role := toolfmt.MatchJSONField(args, "role")
		desc := toolfmt.MatchJSONField(args, "description")
		return toolfmt.SubagentLabel(reg, role, desc)
	}
	return ""
}

func shortPattern(args string) string {
	if p := toolfmt.MatchJSONField(args, "pattern"); p != "" {
		return p
	}
	if p := toolfmt.MatchJSONField(args, "path"); p != "" {
		return p
	}
	return ""
}

func extractURL(args string) string {
	if m := urlFieldRe.FindStringSubmatch(args); len(m) > 1 && m[1] != "" {
		return m[1]
	}
	if m := urlsFieldRe.FindStringSubmatch(args); len(m) > 1 && m[1] != "" {
		return m[1]
	}
	return ""
}

func extractAction(args string) string {
	if m := actionFieldRe.FindStringSubmatch(args); len(m) > 1 && m[1] != "" {
		return m[1]
	}
	return ""
}

var _ agent.View = (*sseView)(nil)
