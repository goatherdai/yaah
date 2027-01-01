package yaah

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/goatherdai/yaah/internal/acp"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/cwdpath"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/mcp"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/retention"
	"github.com/goatherdai/yaah/internal/sessions"
	"github.com/goatherdai/yaah/internal/skills"
	"github.com/goatherdai/yaah/internal/tracestore"
	"github.com/goatherdai/yaah/internal/workflow/discover"
	"github.com/spf13/cobra"
)

// === ACP serve command ===

// acpServeCmd is the original top-level spelling, kept working because editor
// ACP configs reference it by name (see docs/acp.md). The canonical spelling
// is 'yaah acp serve'.
var acpServeCmd = newACPServeCmd("acp-serve", true)

// acpCmd groups the ACP surface. Today it holds only 'serve', keeping the
// protocol name explicit instead of putting a verb inside the server name.
var acpCmd = &cobra.Command{
	Use:   "acp",
	Short: "Agent Client Protocol (ACP) integration",
}

func newACPServeCmd(use string, deprecated bool) *cobra.Command {
	cmd := &cobra.Command{
		Use:   use,
		Short: "Expose yaah as an Agent Client Protocol v1 (ACP) agent over stdio",
		Long: `Serve yaah as an Agent Client Protocol (ACP) v1 agent,
speaking the protocol used by editors such as Zed and VS Code
(https://agentclientprotocol.com).

The protocol uses newline-delimited JSON-RPC 2.0 on stdin/stdout. All
diagnostics go to stderr so stdout stays clean for protocol JSON.

Implemented:
  initialize                  Handshake (protocol version 1)
  authenticate                Validate a declared auth method (method id only;
                              no credential presence check, no network call)
  auth/status                 Read-only credential posture: authenticated when
                              the default provider resolves a usable credential
                              (advertised via agentCapabilities.auth.status)
  logout                      Remove stored OAuth credentials (advertised via
                              agentCapabilities.auth.logout)
  session/new                 Create a session (honors the client's cwd,
                              additionalDirectories, and append-mode
                              systemPrompt)
  session/load                Resume a session from ~/.yaah state.db in a
                              fresh process; replays the conversation as
                              session/update notifications before answering
  session/resume              Re-attach to a persisted session without
                              replaying history
  session/list                Page through persisted sessions (cwd filter)
  session/close               Cancel in-flight work and free a session
  session/delete              Remove a session from the store
  session/set_title           Store a client-chosen title on the persisted
                              conversation (advertised via
                              sessionCapabilities.title)
  session/prompt              Run a turn; responds with a stopReason
  session/cancel              Cancel the in-flight turn (notification)
  session/set_mode            Switch Plan/Build mode (backed by personas);
                              plan withholds mutating tools and emits
                              current_mode_update + config_option_update
  session/set_agent           Switch the session's persona; validates against
                              the persona registry and answers the effective
                              persona
  session/options             Preview the configOptions and modes a session
                              would start with, without creating one
  session/update              Streaming updates: message/thought chunks,
                              tool calls, plans, usage, compaction, mode
                              changes
  session/request_permission  Tool approvals delegated to the client
  session/set_config_option   Change a config option (mode/model picker) mid-session
  session/compact             Start context compaction asynchronously; updates
                              stream as session/update, overlaps are rejected
                              busy
  session/steer / followup     Inject guidance into, or queue a follow-up for,
                              the running turn
  session/mcp                  The session's MCP server status (name,
                              transport, connection state, tool count)
  notifications/initialized   Client readiness announcement (accepted; no-op)

Built-in slash commands (sent as session/prompt, executed server-side,
never reaching the model): /compact /stop /steer /followup /model
/agent /mode /roles /workflow. They route to the same operations as the
JSON-RPC methods above; discovered skills are also advertised as
commands and translate into skill loads.

Several conversations may coexist in one process; the persisted session
store (~/.yaah state.db) is shared, so list/resume/close/delete operate
on it the same way the yaah CLI does. A session/load or session/resume
naming an id the store never issued is rejected.

Authentication is by provider credential configured yaah-side
(~/.yaah/config.yaml, or an OAuth token obtained via the web UI login
action):
initialize advertises the accepted method ids as agent-typed authMethods,
and authenticate validates the chosen id without checking that a key is
present. The approval bridge, tool-kind classification, and sandbox
layers are yaah-side policy and are not surfaced through ACP. See
docs/acp.md for the full surface, persisted state, and client setup
details.`,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.NoArgs,
		RunE:          runACPServe,
	}
	if deprecated {
		cmd.Deprecated = "use 'yaah acp serve' instead"
	}
	return cmd
}

func init() {
	rootCmd.AddCommand(acpServeCmd)
	rootCmd.AddCommand(acpCmd)
	acpCmd.AddCommand(newACPServeCmd("serve", false))
}

// newACPAgentSession builds one agent session for the ACP server. An
// empty ResumeID starts a fresh conversation; otherwise the persisted
// session of that id is restored from the SQLite session store
// (~/.yaah state.db via internal/memory) — that restore is how
// session/load rejects foreign ids and supplies the replay history.
// The ACP client owns the session lifecycle, so --resume from the
// command line is ignored: each session is built from the request that
// created or loaded it. The bare picker form has nothing interactive to
// pick with and is rejected rather than silently ignored.
func newACPAgentSession(build acp.BuildOptions) (acp.Session, error) {
	if resumeSessionID == resumePickerSentinel {
		return nil, fmt.Errorf("--resume without a value opens the interactive picker, which is not available in ACP mode; omit the flag — sessions are named by the client's session/new and session/load requests")
	}
	opts := sessionOptionsFromFlags()
	opts.ResumeSessionID = build.ResumeID
	opts.Cwd = build.Cwd
	opts.MCPManifests = mcpManifestsFromACP(build.MCPServers)
	opts.ClientSystemPrompt = build.SystemPrompt
	sess, err := newAgentSessionWithOptions(opts, false, false)
	if err != nil {
		// An id the store never issued (or one with no persisted
		// messages) is the ACP unknown-session sentinel, so
		// session/load and session/resume answer with the spec's
		// resource-not-found code and a clean message instead of the
		// raw store error text.
		if errors.Is(err, memory.ErrSessionNotFound) {
			return nil, fmt.Errorf("%w: %w", acp.ErrNoSession, err)
		}
		return nil, fmt.Errorf("session: %w", err)
	}
	// ACP has no client-initiated prompt for a harness wake, so no idle
	// requester is installed: rehydration arms durable watches and any fire
	// queues as a follow-up for the next session/prompt.
	//
	// Start() is deliberately NOT called here: the ACP server calls it
	// after installing the session-lifetime view, control channel and
	// wake handler, so the startup notifications those rehydrations
	// produce find their surfaces already in place.
	return sess, nil
}

// mcpManifestsFromACP converts ACP's MCP server entries — stdio command
// refs and HTTP url refs — to the manifest form the MCP client starts.
func mcpManifestsFromACP(refs []acp.McpServerRef) map[string]mcp.Manifest {
	if len(refs) == 0 {
		return nil
	}
	out := make(map[string]mcp.Manifest, len(refs))
	for _, ref := range refs {
		if ref.Type == "http" {
			headers := make(map[string]string, len(ref.Headers))
			for _, h := range ref.Headers {
				if h.Name != "" {
					headers[h.Name] = h.Value
				}
			}
			out[ref.Name] = mcp.Manifest{
				URL:       ref.URL,
				Headers:   headers,
				Transport: "http",
			}
			continue
		}
		env := make(map[string]string, len(ref.Env))
		for _, e := range ref.Env {
			if e.Name != "" {
				env[e.Name] = e.Value
			}
		}
		out[ref.Name] = mcp.Manifest{
			Command:   ref.Command,
			Args:      ref.Args,
			Env:       env,
			Transport: "stdio",
		}
	}
	return out
}

// acpListSessions adapts the engine-level session registry to the
// session/list callback: registry rows become ACP SessionInfo entries, whose
// updatedAt is the ISO 8601 timestamp of the last persisted activity and whose
// _meta carries the picker's message count. Exactly one registry page is
// served — the callback contract is one page plus its cursor — so this uses
// Page, not List. A malformed cursor is re-flagged as the ACP sentinel so the
// surface errors with invalid params instead of an internal error.
//
// The cwdFilter arrives already canonical (internal/acp canonicalizes it on
// intake); the registry canonicalizes again, which is idempotent and safe.
func acpListSessions(reg *sessions.Registry) func(cwdFilter, cursor string) ([]acp.SessionInfo, string, error) {
	return func(cwdFilter, cursor string) ([]acp.SessionInfo, string, error) {
		rows, next, err := reg.Page(sessions.Filter{CWD: cwdFilter, Cursor: cursor})
		if err != nil {
			if errors.Is(err, sessions.ErrInvalidCursor) {
				return nil, "", fmt.Errorf("%w: %v", acp.ErrInvalidCursor, err)
			}
			return nil, "", err
		}
		out := make([]acp.SessionInfo, 0, len(rows))
		for _, row := range rows {
			out = append(out, acp.SessionInfo{
				SessionID: row.ID,
				Cwd:       row.CWD,
				Title:     row.Title,
				// Store timestamps are Unix seconds (time.Unix origin).
				UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC().Format(time.RFC3339),
				Meta:      sessionMeta(row.MessageCount),
			})
		}
		return out, next, nil
	}
}

// sessionMeta builds the ACP `_meta` payload for one session/list entry.
// A session with no persisted messages reports no messageCount at all
// rather than a zero, so a client can tell "empty" from "unknown".
func sessionMeta(messageCount int) *acp.SessionMeta {
	if messageCount <= 0 {
		return nil
	}
	return &acp.SessionMeta{MessageCount: messageCount}
}

// acpDeleteSession adapts the session registry to the session/delete
// callback. An unknown id maps to the ACP sentinel: deleting a
// deleted-or-never-created session succeeds silently per spec.
func acpDeleteSession(reg *sessions.Registry) func(id string) error {
	return func(id string) error {
		if err := reg.Delete(id); err != nil {
			if errors.Is(err, sessions.ErrNotFound) {
				return fmt.Errorf("%w: %s", acp.ErrNoSession, id)
			}
			return err
		}
		return nil
	}
}

// acpLogout removes stored OAuth credentials for every configured OAuth
// provider. ACP logout has no provider argument, so "log out" means all
// yaah-managed OAuth tokens.
func acpLogout() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	var errs []error
	for _, name := range oauthProviderNames(cfg) {
		if err := logoutOAuth(cfg, name, func(string) {}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// acpAuthStatus reports whether the agent can start a session without a
// sign-in (auth/status): authenticated when the DEFAULT provider — the one
// a fresh session would actually run on — resolves a usable credential
// (a real API key, a keyless local endpoint, or a stored OAuth token).
// Accounts list every provider that can authenticate; the default one is
// marked active. Display only: labels are provider names, never keys.
func acpAuthStatus(cfg *config.Config) acp.AuthStatusResponse {
	defaultProvider := engine.ResolveProviderName(cfg)
	names := make([]string, 0, len(cfg.Providers))
	for name := range cfg.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	var accounts []acp.AuthAccount
	defaultUsable := false
	for _, name := range names {
		p := cfg.Providers[name]
		usable := false
		if p.Auth == "oauth" {
			if token, err := oauthTokenStore().Load(name); err == nil && token != nil {
				usable = true
			}
		} else {
			usable = p.HasCredential()
		}
		if !usable {
			continue
		}
		accounts = append(accounts, acp.AuthAccount{Label: name, Active: name == defaultProvider})
		if name == defaultProvider {
			defaultUsable = true
		}
	}
	state := "unauthenticated"
	if defaultUsable {
		state = "authenticated"
	}
	return acp.AuthStatusResponse{State: state, Accounts: accounts}
}

// acpAvailableCommands exposes discovered skills as ACP slash commands. A
// selected command is sent back as ordinary prompt text; the server translates
// it into a skill-tool load instruction (see translateCommandPrompt).
func acpAvailableCommands(cwd string) []acp.AvailableCommand {
	found := skills.Discover(skillSearchPathsFor(cwd))
	out := make([]acp.AvailableCommand, 0, len(found))
	for _, skill := range found {
		out = append(out, acp.AvailableCommand{
			Name:        skill.Name,
			Description: skill.Description,
			Input:       &acp.AvailableCommandInput{Hint: "arguments for " + skill.Name},
		})
	}
	return out
}

// acpListWorkflows adapts the discover package to the workflow/list
// callback: the discovered specs, in search order, for a client's picker.
func acpListWorkflows() func(cwd string) ([]acp.WorkflowInfo, error) {
	return func(cwd string) ([]acp.WorkflowInfo, error) {
		specs, err := discover.List(cwd)
		if err != nil {
			return nil, err
		}
		out := make([]acp.WorkflowInfo, 0, len(specs))
		for _, sp := range specs {
			out = append(out, acp.WorkflowInfo{Name: sp.Name, Path: sp.Path})
		}
		return out, nil
	}
}

func runACPServe(cmd *cobra.Command, args []string) error {
	logf := func(format string, args ...any) {
		fmt.Fprintf(os.Stderr, DimErr("yaah acp-serve:")+" "+format+"\n", args...)
	}
	fmt.Fprintf(os.Stderr, "%s starting ACP server (stdio)...\n", DimErr("yaah acp-serve:"))

	// The engine-level session registry is the lifecycle seam: the
	// session/list and session/delete callbacks below share it with the
	// yaah sessions CLI, the web session picker, and the interactive
	// resume picker. Per-conversation agent sessions open their own store
	// handles inside the factory, so this one is used read-and-delete only.
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	reg, err := sessions.OpenDefault()
	if err != nil {
		return fmt.Errorf("open session store: %w", err)
	}
	defer reg.Close()
	// Kernel-first deletion: session/delete evicts the session's trace
	// paths before the state cascade (docs/retention-gc.md §5), copying the
	// recorded worktree addresses into the repository's residue ledger first
	// so `yaah janitor run` can still reclaim them (yaah-8esy PR-B).
	backend, dsn := cfg.Agent.Default.TraceStore()
	traceCfg := tracestore.ConfigFrom(backend, dsn)
	reg.WithEvictor(retention.NewEvictor(traceCfg).WithResidueRepo(retainedRepoPath(cfg)))

	srv := acp.NewServer(
		newACPAgentSession,
		version,
		logf,
		newACPModelCatalog(logf),
	)
	srv.ListSessions = acpListSessions(reg)
	srv.DeleteSession = acpDeleteSession(reg)
	// A --workspace root confines file access, so client-declared
	// additionalDirectories cannot be honored: the server leaves the
	// capability unadvertised and rejects the parameter (review
	// round 1).
	srv.WorkspaceConfined = sessionOptionsFromFlags().WorkspaceRoot != ""
	srv.AvailableCommands = acpAvailableCommands
	srv.Logout = acpLogout
	srv.AuthStatus = func() acp.AuthStatusResponse { return acpAuthStatus(cfg) }
	srv.ListWorkflows = acpListWorkflows()

	// Saved approvals (yaah-x6vi.6): allow-always answers persist
	// project-scoped so a later session in the workspace does not re-ask.
	// The store refines the belt, it never gates it — an open failure
	// degrades to session-only memory and the server logs every one.
	if db, err := memory.OpenDefault(); err == nil {
		defer db.Close()
		// session/set_title (sessionCapabilities.title): the title lands
		// on the persisted conversation row, so it survives close and a
		// later session/load. An id the store never issued maps to the
		// ACP unknown-session sentinel for the spec's resource-not-found
		// answer.
		srv.SetTitle = func(sessionID, title string) (string, error) {
			stored, err := db.SetSessionTitle(sessionID, title)
			if err != nil {
				if errors.Is(err, memory.ErrSessionNotFound) {
					return "", fmt.Errorf("%w: %s", acp.ErrNoSession, err)
				}
				return "", err
			}
			return stored, nil
		}
		srv.SaveApproval = func(cwd, tool, resource string) error {
			// The durable carve-out (yaah-x6vi.7): a persisted "always" for
			// a credential-shaped target is refused at the save seam.
			//
			// This is defence in depth, not the live path: approval.go
			// decides the carve-out on the call before ever reaching here,
			// logs it, and leaves the ask asking. The seam exists so a
			// future writer of SaveApproval cannot reintroduce a persisted
			// always for one of these targets, so its error names the
			// resource the caller offered.
			if permissions.SensitiveResource(tool, resource) {
				return fmt.Errorf("not saving always-allow for sensitive resource %q: it stays ask (grant it explicitly with a permissions rule instead)", resource)
			}
			return db.SaveSavedPermission(memory.SavedPermission{
				ProjectID: cwdpath.CanonicalStored(cwd),
				Action:    tool,
				Resource:  resource,
			})
		}
	} else {
		logf("warning: saved approvals unavailable (store open failed): %v", err)
	}
	return srv.Run(cmd.Context())
}
