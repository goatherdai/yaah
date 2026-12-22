// Package services hosts the yaah desktop shell's Go services.
//
// Spike scope (yaah-gtka.1): only WorkspaceService, the per-workspace
// `yaah acp serve` sidecar lifecycle from ADR-001 sections 4 and 5. The
// Wails v3 window plumbing, read-only SQLite panels, and updater are
// follow-up stories under epic yaah-gtka.
package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goatherdai/yaah/internal/acp/wire"
	"github.com/goatherdai/yaah/internal/jsonrpc"
)

// Handshake, per-call, and shutdown budgets. The handshake must cover
// process startup plus one initialize round-trip; the shutdown budget
// covers a graceful stdin-EOF teardown before the caller falls back to a
// kill.
const (
	handshakeTimeout = 15 * time.Second
	defaultShutdown  = 10 * time.Second
)

// defaultSpawnArgs is the sidecar argument vector. Tests substitute a fake
// binary's flags via setSpawnArgs.
var defaultSpawnArgs = []string{"acp", "serve"}

// WorkspaceService keeps one `yaah acp serve` sidecar per workspace ID.
// Multiple desktop windows may share a service; each workspace's sidecar is
// spawned in that workspace's directory and stays independent (ADR-001
// section 4).
type WorkspaceService struct {
	mu                 sync.RWMutex
	sidecars           map[string]*workspaceSidecar
	nextID             atomic.Int64
	spawnArgs          []string
	shutdown           time.Duration
	resolveEnvironment func() (map[string]string, error)

	// onNotify, when set, receives every server notification (method
	// set, no ID) from any workspace's sidecar. The real shell forwards
	// these as scoped Wails events; the spike keeps the raw message.
	onNotify  func(workspaceID string, msg jsonrpc.Message)
	onRequest func(workspaceID string, msg jsonrpc.Message)
}

// NewWorkspaceService creates a service with an optional notification sink.
func NewWorkspaceService(onNotify func(workspaceID string, msg jsonrpc.Message)) *WorkspaceService {
	return &WorkspaceService{
		sidecars:  make(map[string]*workspaceSidecar),
		spawnArgs: defaultSpawnArgs,
		onNotify:  onNotify,
		shutdown:  defaultShutdown,
	}
}

// setSpawnArgs overrides the sidecar argument vector; tests use it to
// point a re-executed helper process at its own test filter.
func (s *WorkspaceService) setSpawnArgs(args []string) {
	s.spawnArgs = args
}

// setShutdown overrides the graceful-shutdown budget; tests shrink it so
// the kill-fallback path runs in bounded time.
func (s *WorkspaceService) setShutdown(d time.Duration) {
	s.shutdown = d
}

// SetEnvironmentResolver installs the per-spawn environment override source.
func (s *WorkspaceService) SetEnvironmentResolver(resolver func() (map[string]string, error)) {
	s.mu.Lock()
	s.resolveEnvironment = resolver
	s.mu.Unlock()
}

// workspaceSidecar is one live sidecar process.
type workspaceSidecar struct {
	id        string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	writer    *jsonrpc.NewlineWriter
	pendingMu sync.Mutex
	writeMu   sync.Mutex
	pending   map[string]chan jsonrpc.Message
	waitErr   error
	waitDone  chan struct{}
}

// Start spawns `bin` with the sidecar arguments in dir, performs the ACP
// initialize handshake, and registers the sidecar under workspaceID. The
// workspace ID must be free; conversations inside the sidecar are
// addressed by ACP session IDs, not by this ID.
func (s *WorkspaceService) Start(ctx context.Context, workspaceID, dir, bin string) error {
	s.mu.Lock()
	if existing := s.sidecars[workspaceID]; existing != nil {
		if !existing.exited() {
			s.mu.Unlock()
			return fmt.Errorf("workspace %q already has a sidecar", workspaceID)
		}
		// Dead entry: reap it so a crashed sidecar cannot wedge the
		// workspace. Its process is reaped (waitDone closed) and the
		// pipes were closed by cmd.Wait.
		delete(s.sidecars, workspaceID)
	}
	// Reserve the ID before spawning so a failed Start cannot race a
	// concurrent Start with the same ID.
	s.sidecars[workspaceID] = nil
	args := s.spawnArgs
	resolveEnvironment := s.resolveEnvironment
	s.mu.Unlock()

	var env map[string]string
	if resolveEnvironment != nil {
		var err error
		env, err = resolveEnvironment()
		if err != nil {
			s.mu.Lock()
			delete(s.sidecars, workspaceID)
			s.mu.Unlock()
			return fmt.Errorf("workspace %q: resolve sidecar environment: %w", workspaceID, err)
		}
	}
	sc, err := spawn(ctx, workspaceID, dir, bin, args, env)
	if err != nil {
		s.mu.Lock()
		delete(s.sidecars, workspaceID)
		s.mu.Unlock()
		return err
	}
	sc.id = workspaceID

	s.mu.Lock()
	s.sidecars[workspaceID] = sc
	s.mu.Unlock()

	if err := s.handshake(ctx, sc); err != nil {
		s.Stop(workspaceID)
		return err
	}
	return nil
}

// spawn starts the process and returns the sidecar shell; the caller wires
// the reader loop. A nil reservation cleanup on error is Start's job.
func spawn(ctx context.Context, workspaceID, dir, bin string, args []string, env map[string]string) (*workspaceSidecar, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = mergeEnvironment(os.Environ(), env)
	hideWindow(cmd)
	// `yaah acp serve` sends all diagnostics to stderr; a nil Stderr
	// would route them to /dev/null and a failed startup would surface
	// only as a bare stream-EOF. The shell replaces this with its log
	// sink; the spike keeps the parent's stderr.
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("workspace %q: stdin pipe: %w", workspaceID, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("workspace %q: stdout pipe: %w", workspaceID, err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("workspace %q: start %s: %w", workspaceID, bin, err)
	}
	return &workspaceSidecar{
		cmd:      cmd,
		stdin:    stdin,
		stdout:   stdout,
		writer:   jsonrpc.NewNewlineWriter(stdin),
		pending:  make(map[string]chan jsonrpc.Message),
		waitDone: make(chan struct{}),
	}, nil
}

func mergeEnvironment(base []string, overrides map[string]string) []string {
	if len(overrides) == 0 {
		return base
	}
	canonical := func(name string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(name)
		}
		return name
	}
	overridden := make(map[string]string, len(overrides))
	for name, value := range overrides {
		overridden[canonical(name)] = value
	}
	env := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		name, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, replace := overridden[canonical(name)]; replace {
				continue
			}
		}
		env = append(env, entry)
	}
	names := make([]string, 0, len(overrides))
	for name := range overrides {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		env = append(env, name+"="+overrides[name])
	}
	return env
}

// handshake performs initialize and the initialized notification.
func (s *WorkspaceService) handshake(ctx context.Context, sc *workspaceSidecar) error {
	go s.readLoop(sc)
	params, err := json.Marshal(wire.InitializeParams{
		ProtocolVersion: wire.ProtocolVersion,
		ClientInfo: &wire.ImplementationInfo{
			Name:    "yaah-desktop",
			Version: "0.0.0-spike",
		},
		// elicitation.form is required: without it yaah auto-answers
		// question-tool prompts with the first option. session.compaction
		// enables structured compaction cards. fs/*, terminal/*, and
		// auth.terminal stay unadvertised until their panels and bridges
		// exist: advertising auth.terminal would offer a terminal-login
		// flow the app cannot drive — provider keys are managed by the
		// desktop's own credentials panel (yaah-4yx0, follow-on yaah-6l77).
		ClientCapabilities: &wire.ClientCaps{
			Elicitation: &wire.ElicitationCaps{Form: wire.FlexCap(true)},
			Session:     &wire.ClientSessionCaps{Compaction: wire.FlexCap(true)},
			// Plan enables plan/todo events (session/update plan_update and
			// plan_removed); the desktop surfaces them in the Tasks panel.
			Plan: wire.FlexCap(true),
		},
	})
	if err != nil {
		return fmt.Errorf("workspace %q: marshal initialize: %w", sc.id, err)
	}
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	resp, err := sc.call(ctx, jsonrpc.NewRequest(s.nextID.Add(1), "initialize", params))
	if err != nil {
		return err
	}
	var result wire.InitializeResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		return fmt.Errorf("workspace %q: decode initialize result: %w", sc.id, err)
	}
	if result.ProtocolVersion != wire.ProtocolVersion {
		return fmt.Errorf("workspace %q: protocol version mismatch: agent speaks %d, client speaks %d",
			sc.id, result.ProtocolVersion, wire.ProtocolVersion)
	}
	if result.AgentInfo.Name != "yaah" {
		return fmt.Errorf("workspace %q: unexpected agent %q", sc.id, result.AgentInfo.Name)
	}
	if err := sc.notify(jsonrpc.NewNotification("notifications/initialized", nil)); err != nil {
		return fmt.Errorf("workspace %q: send initialized: %w", sc.id, err)
	}
	return nil
}

// SetRequestHandler installs the handler for server-initiated ACP requests
// (session/request_permission, elicitation/create). The handler must not
// block: it registers the request and answers it later via Respond.
func (s *WorkspaceService) SetRequestHandler(handler func(workspaceID string, msg jsonrpc.Message)) {
	s.mu.Lock()
	s.onRequest = handler
	s.mu.Unlock()
}

// readLoop pumps stdout until EOF, correlating responses to pending calls
// and handing notifications or server requests to their sinks, then reaps
// the process.
func (s *WorkspaceService) readLoop(sc *workspaceSidecar) {
	reader := jsonrpc.NewNewlineReader(sc.stdout)
	for {
		msg, err := reader.ReadMessage()
		if err != nil {
			sc.failPending(fmt.Errorf("sidecar stream ended: %w", err))
			sc.waitErr = sc.cmd.Wait()
			close(sc.waitDone)
			return
		}
		if len(msg.ID) > 0 && msg.Method == "" {
			sc.deliver(msg)
			continue
		}
		if len(msg.ID) > 0 && msg.Method != "" {
			// A server-initiated request (permission, elicitation): route it
			// to the typed client, which owns the correlation until the UI
			// answers. Never block the read loop here.
			if s.onRequest != nil {
				s.onRequest(sc.id, msg)
			}
			continue
		}
		if s.onNotify != nil {
			s.onNotify(sc.id, msg)
		}
	}
}

// Call sends a JSON-RPC request to a workspace's sidecar and waits for the
// correlated response. It is the single path for session/prompt,
// session/new, session/load, and the rest of the ACP surface.
func (s *WorkspaceService) Call(ctx context.Context, workspaceID, method string, params json.RawMessage) (jsonrpc.Message, error) {
	s.mu.RLock()
	sc := s.sidecars[workspaceID]
	s.mu.RUnlock()
	if sc == nil {
		return jsonrpc.Message{}, fmt.Errorf("workspace %q has no sidecar", workspaceID)
	}
	return sc.call(ctx, jsonrpc.NewRequest(s.nextID.Add(1), method, params))
}

// Notify sends a notification (no ID, no response) to a workspace's sidecar.
func (s *WorkspaceService) Notify(workspaceID, method string, params json.RawMessage) error {
	s.mu.RLock()
	sc := s.sidecars[workspaceID]
	s.mu.RUnlock()
	if sc == nil {
		return fmt.Errorf("workspace %q has no sidecar", workspaceID)
	}
	return sc.notify(jsonrpc.NewNotification(method, params))
}

// Respond answers a server-initiated request, echoing its raw JSON-RPC id.
// The typed ACP client uses it for permission and elicitation answers.
func (s *WorkspaceService) Respond(workspaceID string, id json.RawMessage, result any, rpcErr *jsonrpc.Error) error {
	if len(id) == 0 {
		return fmt.Errorf("respond requires a request id")
	}
	s.mu.RLock()
	sc := s.sidecars[workspaceID]
	s.mu.RUnlock()
	if sc == nil {
		return fmt.Errorf("workspace %q has no sidecar", workspaceID)
	}
	msg := jsonrpc.Message{JSONRPC: jsonrpc.Version, ID: id, Error: rpcErr}
	if rpcErr == nil {
		raw, err := json.Marshal(result)
		if err != nil {
			return err
		}
		msg.Result = raw
	}
	return sc.write(msg)
}

// call writes a request and waits for the correlated response.
func (sc *workspaceSidecar) call(ctx context.Context, req jsonrpc.Message) (jsonrpc.Message, error) {
	if req.ID == nil {
		return jsonrpc.Message{}, fmt.Errorf("call requires an id")
	}
	ch := make(chan jsonrpc.Message, 1)
	key := string(req.ID)
	sc.pendingMu.Lock()
	if _, dup := sc.pending[key]; dup {
		sc.pendingMu.Unlock()
		return jsonrpc.Message{}, fmt.Errorf("duplicate call id %s", key)
	}
	sc.pending[key] = ch
	sc.pendingMu.Unlock()
	defer func() {
		sc.pendingMu.Lock()
		delete(sc.pending, key)
		sc.pendingMu.Unlock()
	}()
	if err := sc.write(req); err != nil {
		return jsonrpc.Message{}, err
	}
	select {
	case msg := <-ch:
		if msg.Error != nil {
			return msg, fmt.Errorf("%s: rpc error %d: %s", req.Method, msg.Error.Code, msg.Error.Message)
		}
		return msg, nil
	case <-ctx.Done():
		return jsonrpc.Message{}, fmt.Errorf("call %s: %w", req.Method, ctx.Err())
	}
}

// notify writes a notification; no response is expected.
func (sc *workspaceSidecar) notify(msg jsonrpc.Message) error {
	if msg.ID != nil {
		return fmt.Errorf("notify must not carry an id")
	}
	return sc.write(msg)
}

func (sc *workspaceSidecar) write(msg jsonrpc.Message) error {
	sc.writeMu.Lock()
	defer sc.writeMu.Unlock()
	if err := sc.writer.WriteMessage(msg); err != nil {
		return fmt.Errorf("write %s: %w", msg.Method, err)
	}
	return nil
}

// deliver routes one response to its pending call.
func (sc *workspaceSidecar) deliver(msg jsonrpc.Message) {
	sc.pendingMu.Lock()
	ch := sc.pending[string(msg.ID)]
	sc.pendingMu.Unlock()
	if ch != nil {
		ch <- msg
	}
}

// failPending errors out every waiting call, e.g. when the stream dies.
func (sc *workspaceSidecar) failPending(err error) {
	sc.pendingMu.Lock()
	defer sc.pendingMu.Unlock()
	for key, ch := range sc.pending {
		// Non-blocking: a response may already sit in the buffered
		// channel (delivered just before EOF), and blocking here
		// while holding pendingMu deadlocks the pending call's own
		// deferred delete — and through it, readLoop's cmd.Wait, so
		// Stop would never see waitDone close.
		select {
		case ch <- jsonrpc.Message{Error: &jsonrpc.Error{Code: jsonrpc.CodeInternal, Message: err.Error()}}:
		default:
		}
		delete(sc.pending, key)
	}
}

// Stop tears the sidecar down: closing stdin is the deterministic shutdown
// signal (yaah treats stdin EOF as SIGTERM's cross-platform equivalent, so
// active sessions are cancelled and the process exits, ADR-001 section 5).
// If the process does not exit within shutdownTimeout it is killed.
func (s *WorkspaceService) Stop(workspaceID string) error {
	s.mu.Lock()
	sc := s.sidecars[workspaceID]
	if sc != nil {
		delete(s.sidecars, workspaceID)
	}
	s.mu.Unlock()
	if sc == nil {
		return fmt.Errorf("workspace %q has no sidecar", workspaceID)
	}
	// Closing stdin is the graceful path; a closed pipe also fails any
	// later writes with a clear error instead of a silent drop.
	_ = sc.stdin.Close()
	select {
	case <-sc.waitDone:
		return sc.waitErr
	case <-time.After(s.shutdown):
		_ = sc.cmd.Process.Kill()
		<-sc.waitDone
		return fmt.Errorf("workspace %q: sidecar did not exit within %s; killed", workspaceID, s.shutdown)
	}
}

// StopAll stops every registered sidecar, the app-quit path.
func (s *WorkspaceService) StopAll() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.sidecars))
	for id := range s.sidecars {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		_ = s.Stop(id)
	}
}

// Running reports whether a live sidecar is registered for workspaceID:
// both registered and not yet exited (a dead process leaves its entry
// behind until Stop or a restart reaps it).
func (s *WorkspaceService) Running(workspaceID string) bool {
	s.mu.RLock()
	sc := s.sidecars[workspaceID]
	s.mu.RUnlock()
	return sc != nil && !sc.exited()
}

// exited reports whether the sidecar process has been reaped (waitDone
// closed). After it returns true the map entry is stale: reaped by Stop
// or by the next Start under the same workspace ID.
func (sc *workspaceSidecar) exited() bool {
	select {
	case <-sc.waitDone:
		return true
	default:
		return false
	}
}
