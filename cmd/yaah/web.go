package yaah

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/cwdpath"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/sessions"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/spf13/cobra"
)

//go:embed web
var webFS embed.FS

var webAddr string
var webAddrAlias string
var webToken string

var webCmd = &cobra.Command{
	Use:   "web",
	Short: "Start a local web UI for yaah",
	Long: `web starts an HTTP server with a browser-based chat interface.
The agent session persists across prompts for the lifetime of the server.
Events stream to the browser via Server-Sent Events (SSE); commands are
sent via HTTP POST. Binds to loopback by default.

Every request must carry the auth token (X-Yaah-Token header, ?t= query
parameter, or yaah_token cookie). With --token empty a random token is
generated and printed at startup.`,
	SilenceErrors: true,
	SilenceUsage:  true,
	Args:          cobra.NoArgs,
	RunE:          runWeb,
}

func init() {
	webCmd.Flags().StringVar(&webAddr, "listen", "127.0.0.1:8080", "listen address for the web UI")
	webCmd.Flags().StringVar(&webAddrAlias, "addr", "127.0.0.1:8080", "deprecated: use --listen")
	_ = webCmd.Flags().MarkHidden("addr")
	webCmd.Flags().StringVar(&webToken, "token", "", "auth token for the web UI (randomly generated when empty)")
	rootCmd.AddCommand(webCmd)
}

// webTokenFromRequest extracts the presented auth token: X-Yaah-Token
// header first, then the ?t= query parameter (EventSource cannot set
// headers), then the yaah_token cookie.
func webTokenFromRequest(r *http.Request) string {
	if t := r.Header.Get("X-Yaah-Token"); t != "" {
		return t
	}
	if t := r.URL.Query().Get("t"); t != "" {
		return t
	}
	if c, err := r.Cookie("yaah_token"); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}

// tokenValid reports whether presented matches expected in constant
// time. Empty tokens never validate.
func tokenValid(expected, presented string) bool {
	if expected == "" || presented == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(presented)) == 1
}

// originAllowed is the CSRF guard for state-changing endpoints: when a
// browser sends an Origin header it must match the request's Host.
// Requests without an Origin header (curl, same-origin fetch in some
// modes) pass; the token check is the primary gate.
func originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Host == r.Host
}

// newWebToken generates a random 32-byte hex auth token.
func newWebToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// webSession is the session surface the browser driver depends on: the shared
// engine.Session port plus exactly the capabilities this surface exercises —
// manual compaction, mid-turn steering, the persona axis, the session's
// config (the login and logout actions read it) and its MCP servers (the SSE
// header renders them).
// The idle-wake pair stays local: it is the interactive-driver policy the
// session exposes, not part of the cross-driver core.
//
// A capability this surface does not use is deliberately absent, so the
// interface states what the web UI can do to a session and a test double only
// has to stub that.
type webSession interface {
	engine.Session
	engine.Steerable
	engine.Compactor
	engine.PersonaSwitcher
	engine.Configurer
	engine.MCPReporter
	// IdleWakeTurnsEnabled reports whether the configured policy allows a
	// watch to start a turn while the session is idle.
	IdleWakeTurnsEnabled() bool
	// StartWakeTurn is the session-backed requester the server installs for
	// idle watches: it claims the run gate and runs the wake prompt on its
	// own goroutine, reporting false when a turn already holds the gate.
	StartWakeTurn(text, summary string) bool
}

type webServer struct {
	sess            webSession
	view            *sseView
	am              *answerMap
	token           string
	idGen           atomic.Int64
	promptCtxCancel context.CancelFunc
	running         atomic.Bool
	sseDone         chan struct{}
	mu              sync.Mutex
	// ctrlCh belongs to the current stream; it is read and written under mu
	// together with view and sseDone, so a send always addresses the stream
	// whose teardown it checked.
	ctrlCh chan<- control.Msg

	// catalog is the shared model-catalog cache every picker reads (see
	// model_catalog.go); the web UI only renders its snapshot.
	catalog *modelCatalog

	// sessionList serves /api/sessions from the shared session store
	// (same rows ACP session/list and the CLI read). Wired in runWeb;
	// nil keeps the endpoint unavailable.
	sessionList func(cwdFilter, cursor string, limit int) ([]memory.SessionSummary, string, error)
}

// requireAuth rejects requests that do not carry a valid token. A valid
// ?t= query token is additionally persisted as a yaah_token cookie so
// subsequent requests that cannot carry the query param (relative
// stylesheet/script assets, fetch, EventSource) authenticate; the
// navigational GET that carried it is redirected to the clean URL so
// the token does not linger in the address bar and history.
func (ws *webServer) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		presented := webTokenFromRequest(r)
		if !tokenValid(ws.token, presented) {
			http.Error(w, "unauthorized: token missing or invalid", http.StatusUnauthorized)
			return
		}
		if q := r.URL.Query().Get("t"); q != "" && q == presented {
			// Secure is set only when the request itself arrived over TLS. yaah
			// binds to loopback and is normally used over plain
			// http://127.0.0.1, where a Secure cookie is never sent back, so
			// marking it unconditionally would silently break auth after the
			// first redirect. Note r.TLS is nil behind a TLS-terminating
			// proxy unless the server is configured to trust its forwarding
			// headers, so in that setup the cookie stays non-Secure.
			http.SetCookie(w, &http.Cookie{
				Name:     "yaah_token",
				Value:    presented,
				Path:     "/",
				HttpOnly: true,
				Secure:   r.TLS != nil,
				SameSite: http.SameSiteLaxMode,
			})
			if r.Method == http.MethodGet && r.URL.Path == "/" {
				w.Header().Set("Cache-Control", "no-store")
				http.Redirect(w, r, "/", http.StatusFound)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// webCSP is the Content-Security-Policy for the embedded UI. index.html is a
// single self-contained page: its <script> and <style> are inline, it loads
// alpine/marked/purify/pico from this same origin, and it consumes the agent
// stream through an EventSource on /api/stream. 'unsafe-inline' is therefore
// required for script-src and style-src, default-src stays 'self', and
// connect-src 'self' keeps the same-origin SSE connection working. Nothing on
// the page rewrites its base URL and the composer's <form> is handled
// entirely in JS (preventDefault, no action), so base-uri and form-action
// stay 'none'.
// 'unsafe-eval' is required by Alpine: x-show/x-if/x-on expressions are
// evaluated with new Function(), which a policy without it blocks — the page
// then renders but nothing is reactive. 'unsafe-inline' covers the single
// inline <script>/<style> the page is built from. Both are the honest cost of
// shipping a self-contained page; removing them means adopting Alpine's
// CSP build plus a nonce, which is a larger change than this one.
const webCSP = "default-src 'self'; " +
	"script-src 'self' 'unsafe-inline' 'unsafe-eval'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; " +
	"connect-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// withSecurityHeaders hardens every response. It is defence in depth for a
// loopback-only tool: the browser holding the token is the only intended
// client, and a stray asset must not be able to frame the UI, have its markup
// sniffed as script, or leak the URL — which carries ?t= on first load —
// through a Referer. Applied to the whole mux, so a route added later cannot
// ship without them.
func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", webCSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// routes builds the HTTP surface: static assets under /, the SSE stream, the
// action endpoint, and the session-registry projection. Every route sits
// behind the token check and the whole mux behind withSecurityHeaders.
//
// There is deliberately no /api/commands endpoint (yaah-dvp). Nothing ever
// fetched it: the browser's slash-command list lives in index.html and every
// one of those commands is either executed client-side or posted to
// /api/action, and the server copy had already drifted from what the client
// can actually run. A second hand-maintained copy of a purely client-side list
// only manufactures drift, so the route and its handler were deleted rather
// than kept as a pretend source of truth.
func (ws *webServer) routes() (http.Handler, error) {
	subFS, err := fs.Sub(webFS, "web")
	if err != nil {
		return nil, fmt.Errorf("embed: %w", err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", ws.requireAuth(http.FileServer(http.FS(subFS))))
	mux.Handle("/api/stream", ws.requireAuth(http.HandlerFunc(ws.handleStream)))
	mux.Handle("/api/action", ws.requireAuth(http.HandlerFunc(ws.handleAction)))
	mux.Handle("/api/sessions", ws.requireAuth(http.HandlerFunc(ws.handleSessions)))
	return withSecurityHeaders(mux), nil
}

type actionRequest struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	ID       string `json:"id"`
	Value    string `json:"value"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Agent    string `json:"agent"`
}

func runWeb(cmd *cobra.Command, args []string) error {
	addr, err := resolveListenAddr(cmd, "listen", "addr", webAddr, webAddrAlias)
	if err != nil {
		return err
	}
	webAddr = addr

	sess, err := newAgentSession()
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	defer sess.Close()
	// Rehydrate durable watches before the first client connects; a wake
	// with no view attached is queued as a follow-up, not lost. The
	// idle-wake requester is installed per connection, once a view exists.
	sess.Start()

	token := webToken
	if token == "" {
		token, err = newWebToken()
		if err != nil {
			return fmt.Errorf("generate auth token: %w", err)
		}
	}

	ws := &webServer{
		sess:  sess,
		am:    newAnswerMap(),
		token: token,
	}
	if sess.DB() != nil {
		// The registry is the single session seam: serve the same rows ACP
		// session/list and the CLI surface. The store is borrowed — the
		// agent session owns the handle and closes it.
		reg := sessions.New(sess.DB())
		ws.sessionList = func(cwdFilter, cursor string, limit int) ([]memory.SessionSummary, string, error) {
			return reg.Page(sessions.Filter{CWD: cwdFilter, Cursor: cursor, Limit: limit})
		}
	}

	// Warm the shared model catalog in the background so the command palette
	// can offer model switching without blocking startup, and push it to a
	// client that connected before discovery settled.
	ws.catalog = newModelCatalog(sess.Cfg(), nil)
	go warmModelList(ws.catalog, func(snap modelSnapshot) {
		ws.mu.Lock()
		v := ws.view
		ws.mu.Unlock()
		if v != nil {
			v.write(marshalWire(sseWireEvent{Type: "ctrl.models", Models: snap.IDs, Providers: snap.ProviderNames}))
		}
	})

	// One shared bridge for questions and approvals (internal/control);
	// forwardCtrl in web_view.go turns the messages into SSE dialogs and routes
	// the answers back through the answer map.
	installControlBridges(sess, sseSurface{ws: ws})

	handler, err := ws.routes()
	if err != nil {
		return err
	}

	srv := &http.Server{Addr: webAddr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()

	fmt.Fprintf(os.Stderr, "%s listening on %s%s\n",
		BoldErr("yaah web"), "http://"+webAddr, DimErr(" (Ctrl-C to stop)"))
	fmt.Fprintf(os.Stderr, "%s http://%s/?t=%s\n", DimErr("open:"), webAddr, token)

	select {
	case <-ctx.Done():
		fmt.Fprintf(os.Stderr, "\n%s\n", DimErr("shutting down..."))
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			return err
		}
	}
	return nil
}

func (ws *webServer) handleStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	// Require Accept: text/event-stream to prevent browsers from hanging
	// when navigating directly to /api/stream.
	if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		http.Error(w, "use EventSource to connect — this endpoint requires Accept: text/event-stream", http.StatusNotAcceptable)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()

	v := &sseView{
		w:            w,
		rc:           http.NewResponseController(w),
		stallCh:      make(chan struct{}),
		roleRegistry: ws.sess.RoleRegistry(),
	}
	v.provider = ws.sess.ProviderName()
	v.model = ws.sess.ModelName()
	v.sessionMode = ws.sess.Mode()
	v.world = worldHeaderOf(ws.sess.WorldStatus())
	infos := ws.sess.MCPInfos()
	v.mcpServers = make([]wireMCPServer, len(infos))
	for i, info := range infos {
		v.mcpServers[i] = wireMCPServer{
			Name:      info.Name,
			Transport: info.Transport,
			Connected: info.Connected,
			ToolCount: info.ToolCount,
			Error:     info.Error,
		}
	}
	ctrlCh := make(chan control.Msg, 64)
	done := make(chan struct{})

	// Install the session view inside the same critical section the teardown
	// re-checks below. Done separately, a reload could slip between an
	// ownership check and the clear, leaving the session detached from the
	// live connection.
	ws.mu.Lock()
	ws.view = v
	ws.sseDone = done
	ws.ctrlCh = ctrlCh
	ws.sess.SetView(v)
	ws.sess.SetCtrlCh(ctrlCh)
	ws.mu.Unlock()
	// A watch that fires while no prompt is running starts its own turn and
	// streams to this client. Installed only once a view exists: an idle
	// wake with no connected client would run unheard.
	if ws.sess.IdleWakeTurnsEnabled() {
		ws.sess.SetWakeTurnRequester(ws.sess.StartWakeTurn)
	}

	// Send meta and current todo state to the newly-connected client.
	v.SendConnect()

	// Catch-up frame. A reload or an EventSource auto-reconnect has no idea
	// whether a run is still in flight, so the client reconciles its live
	// flag from this instead of guessing. Without it, a run that finished
	// while the tab was disconnected left the composer permanently busy.
	running := ws.running.Load()
	v.write(marshalWire(sseWireEvent{Type: "ctrl.state", Running: &running}))

	// The persona picker payload: one entry per primary-capable persona,
	// plus the one this session runs as (the palette's current marker).
	v.write(marshalWire(sseWireEvent{Type: "ctrl.agents", Agents: personaWireList(ws.sess.RoleRegistry()), Current: ws.sess.PersonaName()}))

	// If the shared catalog is already warm, deliver it immediately; otherwise
	// the startup warm goroutine sends it when discovery settles.
	if snap := ws.modelSnapshot(r.Context()); len(snap.IDs) > 0 {
		v.write(marshalWire(sseWireEvent{Type: "ctrl.models", Models: snap.IDs, Providers: snap.ProviderNames}))
	}

	streamCtx, streamCancel := context.WithCancel(r.Context())
	defer streamCancel()

	go forwardCtrl(streamCtx, ctrlCh, v, ws.am, &ws.idGen)

	// The stream ends with the request, or earlier when a write has stalled:
	// a client that stopped reading trips the per-write deadline and stall()
	// closes v.stallCh, so this handler runs the same ownership-conditional
	// teardown instead of parking on a dead connection forever.
	select {
	case <-r.Context().Done():
	case <-v.stallCh:
	}

	// Ownership-conditional teardown. On reload the browser opens the new
	// stream (installing its view and ctrlCh) before this handler's context
	// is cancelled, so an unconditional teardown here wiped state that now
	// belongs to the newer connection: the live client was left with a nil
	// view and a nil ctrlCh, so approvals and tool events never arrived and
	// the composer stayed wedged.
	owned := ws.releaseStream(v)
	close(done)
	if !owned {
		return
	}

	// Re-check under ws.mu before detaching the session. releaseStream having
	// returned true only says no newer view existed at that instant; a reload
	// may have installed one since, and that connection must keep its view.
	ws.mu.Lock()
	if ws.ctrlCh == ctrlCh {
		ws.ctrlCh = nil
	}
	if ws.view == nil {
		ws.sess.SetView(agent.NoopView{})
		ws.sess.SetCtrlCh(nil)
		// No client can see a wake turn now. Leave the digest on the
		// follow-up channel instead of running a turn against NoopView.
		ws.sess.SetWakeTurnRequester(nil)
	}
	ws.mu.Unlock()
}

// releaseStream uninstalls v as the active SSE view and reports whether it was
// still the active one. A superseded handler — one whose request was cancelled
// after a reload or an EventSource reconnect installed a newer view — must not
// clear state that belongs to its successor, or the live client is left with a
// nil view/ctrlCh and never sees another approval prompt.
func (ws *webServer) releaseStream(v *sseView) (owned bool) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.view != v {
		return false
	}
	ws.view = nil
	ws.sseDone = nil
	return true
}

// personaWireList renders the palette payload from the persona view
// (built-ins first, then sorted registry personas).
func personaWireList(reg *subagent.RoleRegistry) []wireAgent {
	ps := reg.Personas()
	list := make([]wireAgent, 0, len(ps))
	for _, p := range ps {
		list = append(list, wireAgent{Name: p.Name, Description: p.Description})
	}
	return list
}

// modelSnapshot returns the shared model catalog's snapshot, or the empty one
// when no catalog is wired (a server built without one offers no picker).
func (ws *webServer) modelSnapshot(ctx context.Context) modelSnapshot {
	if ws.catalog == nil {
		return modelSnapshot{}
	}
	return ws.catalog.Current(ctx)
}

// stream reports the live stream's control channel and its done channel, or
// nil/nil when no client is connected.
func (ws *webServer) stream() (chan<- control.Msg, <-chan struct{}) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return ws.ctrlCh, ws.sseDone
}

// sseSurface adapts the live SSE stream to control.Surface — the web's
// transport half of the shared question/approval bridge. The control channel
// and the done channel belong to whichever /api/stream connection is current,
// so both are read under ws.mu when a prompt is sent, and the pair that was
// read is the pair the caller waits on.
type sseSurface struct{ ws *webServer }

// Send implements control.Surface. The returned channel is the teardown of the
// stream this prompt actually went to: a reload afterwards installs a new
// stream that never saw the prompt, so its channel must not be used to wait.
func (s sseSurface) Send(msg control.Msg) (<-chan struct{}, bool) {
	ch, done := s.ws.stream()
	if ch == nil {
		// No client: there is nothing to render the prompt in.
		return nil, false
	}
	if !sendCtrlMsg(ch, done, msg, control.SendTimeout) {
		return nil, false
	}
	return done, true
}

func (ws *webServer) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// CSRF hardening: reject cross-origin requests (a browser always
	// sends Origin on cross-origin POSTs) and non-JSON content types
	// (text/plain posts skip the CORS preflight).
	if !originAllowed(r) {
		http.Error(w, "cross-origin request rejected", http.StatusForbidden)
		return
	}
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return
	}

	var req actionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	switch req.Type {
	case "prompt":
		if ws.running.Swap(true) {
			http.Error(w, "prompt already running", http.StatusConflict)
			return
		}
		go ws.runPrompt(req.Text)
		w.WriteHeader(http.StatusAccepted)

	case "abort":
		ws.mu.Lock()
		cancel := ws.promptCtxCancel
		ws.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		w.WriteHeader(http.StatusOK)

	case "answer":
		if !ws.am.deliver(req.ID, req.Value) {
			http.Error(w, "no pending answer for id", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)

	case "compact":
		if !ws.sess.Compact() {
			http.Error(w, "a turn is running", http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusOK)

	case "model":
		// A refused switch (provider not defined or unusable) must not
		// be confirmed: SetModel keeps the old routing, so the header
		// keeps showing it too.
		modelWindow := 0
		if ws.catalog != nil {
			modelWindow = ws.catalog.contextWindow(req.Provider + "/" + req.Model)
		}
		if !ws.sess.SetModel(req.Provider, req.Model, modelWindow) {
			http.Error(w, fmt.Sprintf("cannot switch to %s/%s: provider not usable by this session", req.Provider, req.Model), http.StatusBadRequest)
			return
		}
		ws.mu.Lock()
		v := ws.view
		ws.mu.Unlock()
		if v != nil {
			v.SetHeader(req.Provider, req.Model)
		}
		w.WriteHeader(http.StatusOK)

	case "agent":
		if err := ws.sess.SetPersona(req.Agent); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ws.mu.Lock()
		v := ws.view
		ws.mu.Unlock()
		if v != nil {
			v.SetSessionMode(ws.sess.Mode())
			// A routing persona re-points the session's provider/model
			// (parity W1): the header must show the model the next run
			// uses, not the model the previous persona left behind.
			v.SetHeader(ws.sess.ProviderName(), ws.sess.ModelName())
			v.write(marshalWire(sseWireEvent{Type: "ctrl.status",
				Text: "session persona switched: " + ws.sess.PersonaName() + " — the new prompt, budgets and tools take effect on the next run"}))
		}
		w.WriteHeader(http.StatusOK)

	case "login":
		go webLogin(ws)
		w.WriteHeader(http.StatusAccepted)

	case "logout":
		go webLogout(ws)
		w.WriteHeader(http.StatusAccepted)

	case "steer":
		if req.Text == "" {
			http.Error(w, "text is required", http.StatusBadRequest)
			return
		}
		// The session reports whether the message was enqueued: a full queue
		// drops it, and a 200 would tell the browser the running turn took
		// guidance it never saw. The queue drains as the turn takes its
		// steers, so the status is a retryable one.
		if !ws.sess.Steer(req.Text) {
			http.Error(w, "steer queue full — retry once the running turn has drained its queue", http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusOK)

	default:
		http.Error(w, "unknown action type", http.StatusBadRequest)
	}
}

func (ws *webServer) runPrompt(text string) {
	ctx, cancel := context.WithCancel(context.Background())
	ws.mu.Lock()
	ws.promptCtxCancel = cancel
	ws.mu.Unlock()

	_, _, _ = ws.sess.RunPrompt(ctx, text)

	ws.mu.Lock()
	ws.promptCtxCancel = nil
	ws.mu.Unlock()
	ws.running.Store(false)
}

// maxSessionsLimit caps /api/sessions page sizes: the endpoint backs a
// picker/recent list, not a bulk export.
const maxSessionsLimit = 200

// handleSessions serves the engine-level session registry's picker
// projection — the same rows ACP session/list and the CLI surface. Optional
// query parameters mirror the CLI: cwd (exact-match, canonicalized like
// session/list), limit (1..200, default 50), cursor (keyset page).
func (ws *webServer) handleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if ws.sessionList == nil {
		http.Error(w, "session store unavailable", http.StatusServiceUnavailable)
		return
	}
	q := r.URL.Query()
	cwdFilter := q.Get("cwd")
	if cwdFilter != "" {
		var err error
		if cwdFilter, err = cwdpath.Canonical(cwdFilter); err != nil {
			http.Error(w, fmt.Sprintf("cwd: %v", err), http.StatusBadRequest)
			return
		}
	}
	limit := 50
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 || n > maxSessionsLimit {
			http.Error(w, fmt.Sprintf("limit: 1..%d", maxSessionsLimit), http.StatusBadRequest)
			return
		}
		limit = n
	}
	rows, next, err := ws.sessionList(cwdFilter, q.Get("cursor"), limit)
	if err != nil {
		if errors.Is(err, sessions.ErrInvalidCursor) {
			http.Error(w, "invalid cursor", http.StatusBadRequest)
			return
		}
		// Never echo internal error text to the client.
		http.Error(w, "session store error", http.StatusInternalServerError)
		return
	}
	if rows == nil {
		rows = []memory.SessionSummary{} // empty pages serialize as []
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(struct {
		Sessions   []memory.SessionSummary `json:"sessions"`
		NextCursor string                  `json:"nextCursor"`
	}{Sessions: rows, NextCursor: next})
}

func webLogin(ws *webServer) {
	send := func(text string) {
		ws.mu.Lock()
		v := ws.view
		ws.mu.Unlock()
		if v != nil {
			v.write(marshalWire(sseWireEvent{Type: "ctrl.status", Text: text}))
		}
	}

	cfg := ws.sess.Cfg()
	names := oauthProviderNames(cfg)
	if len(names) == 0 {
		send("No OAuth providers configured. Add auth: oauth to a provider in config.yaml.")
		return
	}
	providerName := names[0]

	if err := loginOAuth(cfg, providerName, send); err != nil {
		send(fmt.Sprintf("Login failed: %v", err))
	}
}

func webLogout(ws *webServer) {
	send := func(text string) {
		ws.mu.Lock()
		v := ws.view
		ws.mu.Unlock()
		if v != nil {
			v.write(marshalWire(sseWireEvent{Type: "ctrl.status", Text: text}))
		}
	}

	cfg := ws.sess.Cfg()
	names := oauthProviderNames(cfg)
	if len(names) == 0 {
		send("No OAuth providers configured.")
		return
	}
	providerName := names[0]

	if err := logoutOAuth(cfg, providerName, send); err != nil {
		send(fmt.Sprintf("Logout failed: %v", err))
	}
}
