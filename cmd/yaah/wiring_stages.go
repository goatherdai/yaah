// This file holds the seven construction stages newAgentSessionWithOptions
// runs, in order: loadConfig, buildWorkspace, buildToolRegistry,
// buildContainment, buildMCPSkills, buildLoopInfra, assemble.
//
// The split is mechanical. Every statement, error message, warning, default and
// cleanup path was moved verbatim out of the single function body that used to
// hold them, so a session build behaves exactly as it did before. Each stage
// takes what it needs (opts, config, the stage results before it) and returns
// what it built.
//
// Ownership convention: a stage hands back the resources it acquired instead of
// cleaning them up itself, because the caller's startup guard has to release a
// partially-built session on every error path. A stage therefore returns its
// (possibly partial) result even when it also returns an error. Only the
// caller's defers release what a stage returned: the workspace stage hands back
// the sandbox and the cancel func for its startup bound, the registry stage
// hands back the memory store.
package yaah

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/goatherd-runtime/sandbox/confinement"
	"github.com/goatherdai/goatherd-runtime/sandbox/egress"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/agent/runner"
	"github.com/goatherdai/yaah/internal/budget"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/cwdpath"
	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/janitor"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/mcp"
	"github.com/goatherdai/yaah/internal/memory"
	processpkg "github.com/goatherdai/yaah/internal/process"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/providers"
	"github.com/goatherdai/yaah/internal/providers/catalog"
	"github.com/goatherdai/yaah/internal/recovery"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/todo"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/tracestore"
	"github.com/goatherdai/yaah/internal/types"
	"github.com/goatherdai/yaah/internal/wake"
	"github.com/goatherdai/yaah/internal/worldinfo"
	"github.com/goatherdai/yaah/internal/yaahhome"
)

// sessionConfig is what loadConfig produces: the validated configuration, the
// provider/model selection resolved from it, and the OTel exporters — whose
// shutdown belongs to the caller's startup guard, not to this stage.
type sessionConfig struct {
	cfg          *config.Config
	provider     agent.Provider
	modelName    string
	providerName string
	otelShutdown func(context.Context) error
	otelActive   bool

	// persona is the session's resolved orchestrator persona (yaah-21uk
	// D4), set right after buildWorkspace rebuilds the role registry.
	// buildMCPSkills binds Persona.Body into the orchestrator system
	// prompt (yaah-21uk.6).
	persona engine.SessionPersona

	// readOnly is the session mode axis's configured default
	// (agents.default.mode, decouple plan Phase 1): whether the new
	// session may mutate the workspace. Set alongside the persona; both
	// land on the agentSession in newSessionFromStages.
	readOnly bool
}

// loadConfig loads and validates the configuration, resolves the provider and
// model from it, and initialises OpenTelemetry.
func loadConfig(opts SessionOptions, skipOtel bool) (*sessionConfig, error) {
	// The bare --resume sentinel resolves only on interactive surfaces
	// (REPL, TUI, one-shot) which run maybeResolveResumePicker first.
	// Non-interactive readers (web, ACP) must name a session.
	if opts.ResumeSessionID == resumePickerSentinel {
		return nil, fmt.Errorf("--resume without a value opens the interactive picker, which is not available in this mode; pass --resume=<session-id>")
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if verr := config.Validate(cfg); verr != nil {
		return nil, fmt.Errorf("config: %w", verr)
	}

	// Provider instance and name from ONE resolution (yaah-1614): resolved
	// separately, a configured-but-unusable provider left the instance on the
	// first usable entry while the name kept naming the configured one, so
	// errors were attributed to an endpoint that never served the request.
	provider, providerName := engine.ResolveProviderAndName(cfg)
	out := &sessionConfig{
		cfg:          cfg,
		provider:     provider,
		modelName:    engine.ResolveModel(cfg),
		providerName: providerName,
	}

	// --- OpenTelemetry ---------------------------------------------------
	otelShutdown, otelActive, err := initOtel(cfg, skipOtel)
	if err != nil {
		return nil, err
	}
	out.otelShutdown = otelShutdown
	out.otelActive = otelActive
	return out, nil
}

// workspaceStage is what buildWorkspace and buildContainment produce: the
// session's working directory, the deny patterns, and the one containment
// substrate that applies to it (filled in by buildContainment).
type workspaceStage struct {
	cwd  string
	deny []string

	// roleRegistry is THIS SESSION's role registry (yaah-1000), built once
	// here from the session's own role search dirs plus the built-in role
	// files, and roleDirs is the search path it was built from. Both are
	// per-session: the cross-session union the old wiring accumulated here
	// leaked one project's roles into another session's dispatches.
	roleRegistry *subagent.RoleRegistry
	roleDirs     []string

	pathValidator  *tools.PathValidator
	sessionSandbox *tools.SessionSandbox
	// harness guards the harness's own configuration (role files, skills,
	// plans, yaah state) against agent writes. It is built before the tool
	// registry so direct writers (role, apply_out) can hold it, and its Ask
	// surface is attached later in wireSessionHooks.
	harness *tools.HarnessPaths

	// cancelStart releases the containerd backend's startup bound. It is a
	// no-op on the local path so the caller can always defer it.
	cancelStart context.CancelFunc

	// teardownHandled flips when the sandbox is either handed to the session
	// (success path — close() destroys it) or already destroyed by an error
	// branch further down; the caller's guard exists so no error return leaks
	// a container, and so one failure is never reported on two channels.
	teardownHandled bool
}

// buildWorkspace resolves the session's working directory, builds THIS
// session's own role registry over it (and installs that registry as the CLI's
// process-wide default, which only the view/format layers and persona
// resolution still read), and resolves the deny patterns the substrate
// consumes. It starts nothing: the containment substrate is built by
// buildContainment, after the tool registry and its gates have run.
func buildWorkspace(cfg *config.Config, opts SessionOptions) (*workspaceStage, error) {
	// cancelStart is set on every path, so the caller can defer it
	// unconditionally.
	st := &workspaceStage{cancelStart: func() {}}

	// A failed Getwd must not limp on as an empty cwd: the isolated
	// bootstrap reads "" as "no source requested" and would silently skip
	// the copy-in, starting the containerd session on an empty container
	// with no baseline.
	//
	// A caller-supplied cwd (ACP sessions) wins over the process cwd and
	// is never applied with os.Chdir: several sessions with different
	// workspaces must be able to share one process.
	st.cwd = opts.Cwd
	if st.cwd == "" {
		var gerr error
		st.cwd, gerr = os.Getwd()
		if gerr != nil {
			return st, fmt.Errorf("determine the working directory: %w", gerr)
		}
	}

	// Role registry (yaah-1000): this session's own registry, built-in
	// (embedded) definitions plus user-defined rolefiles from THIS session's
	// searched directories (project dirs walked up from cwd, then
	// ~/.agents/roles). The search path is derived ONCE here and carried on
	// the stage, so the registry build and every later reload scan the same
	// list. Both are threaded to the engine, the runner, the role tool and
	// the hot-reload watcher; nothing process-wide is accumulated, so a
	// second session in this process cannot see this one's roles.
	st.roleDirs = runner.RoleSearchPaths(st.cwd)
	st.roleRegistry = buildRoleRegistry(st.roleDirs)
	// CLI install point: the process-wide registry stays for the view/format
	// layers and persona resolution that have not been threaded a registry
	// yet (follow-up). No dispatch path reads it.
	subagent.SetDefaultRoleRegistry(st.roleRegistry)

	// Deny patterns: explicit config wins; unset falls back to the
	// built-in secret-file defaults; an explicit empty list disables. Both
	// substrates resolve the same list — the local validator gates tool
	// access, and the isolated bootstrap excludes matching files from the
	// copy-in so they never become agent-readable inside the container
	// either.
	st.deny = cfg.Agent.Default.WorkspaceDenyPatterns
	if st.deny == nil {
		st.deny = defaultWorkspaceDenyPatterns
	}

	// Harness-configuration guard: built here, before the tool registry, so
	// the role and apply_out tools can hold the same policy the path
	// validator uses. Both the session cwd and an explicit --workspace root
	// are protected; a session started in $HOME still cannot downgrade the
	// global rules, which are ordered first. The guard protects those $HOME
	// rules, so silently protecting "" would leave them unprotected.
	userHome, err := yaahhome.UserDir()
	if err != nil {
		return st, fmt.Errorf("resolve the user home for the harness guard: %w", err)
	}
	st.harness = tools.NewHarnessPaths(userHome, config.HomeDir(), st.cwd, opts.WorkspaceRoot)

	return st, nil
}

// buildContainment installs the session's workspace containment substrate and
// attaches it to the tool registry. It runs after buildToolRegistry rather than
// inside buildWorkspace because starting a containerd sandbox is the one
// expensive, externally visible side effect of a session build: doing it first
// meant a registry or tool-gate failure created a container only to destroy it
// again. Nothing earlier needs the substrate — the isolated/local split reads
// the config, not the sandbox.
//
// Exactly one substrate is installed. A sandbox started here stays the
// caller's to destroy: it is returned on the workspace stage, with the
// cancelStart bound that releases its startup timeout.
func buildContainment(cfg *config.Config, opts SessionOptions, ws *workspaceStage, tr *toolRegistryStage) error {
	// Workspace containment. Exactly one substrate may be installed:
	//
	//   - containerd backend: the session's sandbox is constructed, image-
	//     probed (D5), and created here, once per session. SetWorkspace
	//     (after every registration) hands the registry the sandbox
	//     workspace. The host path validator must NOT also run — it would
	//     install a local workspace over the registry's nil one, and the
	//     two substrates must not race for tools.
	//   - local backend with --workspace: the host validator gates paths.
	//   - neither: no validator; legacy ~-expansion behaviour.
	switch {
	case cfg.Workspace.Backend == config.BackendContainerd:
		// A wedged daemon must not hang session startup: the probe, the
		// Create, and the contract exec all run under one generous
		// bound (large enough for a first-run image pull).
		startCtx, cancelStart := context.WithTimeout(context.Background(), workspaceSandboxStartTimeout)
		ws.cancelStart = cancelStart
		sessionSandbox, serr := tools.StartSessionSandbox(
			startCtx, cfg.Workspace, tools.OpenContainerdWorkspaceSandbox, ws.cwd, ws.deny)
		if serr != nil {
			return serr
		}
		ws.sessionSandbox = sessionSandbox
		if opts.WorkspaceRoot != "" {
			slog.Warn("--workspace has no effect: the workspace.backend containerd session is isolated from the host", "workspace", opts.WorkspaceRoot)
		}
	case cfg.Workspace.Backend == config.BackendRemote:
		// Remote session substrate: a yate gate inside a Linux VM owns
		// containerd; the host holds no containerd socket. It plugs into the
		// same SessionSandbox, D1 bootstrap, image-contract probe and apply_out
		// accept seam as the local-container session, with approvals and
		// harness guards enforced on the host.
		startCtx, cancelStart := context.WithTimeout(context.Background(), workspaceSandboxStartTimeout)
		ws.cancelStart = cancelStart
		sessionSandbox, serr := tools.StartSessionSandbox(
			startCtx, cfg.Workspace, tools.OpenRemoteWorkspaceSandbox, ws.cwd, ws.deny)
		if serr != nil {
			return serr
		}
		ws.sessionSandbox = sessionSandbox
		if opts.WorkspaceRoot != "" {
			slog.Warn("--workspace has no effect: the workspace.backend remote session is isolated from the host", "workspace", opts.WorkspaceRoot)
		}
	default:
		// Every local session gets a validator so relative paths and
		// shell commands resolve against the session's own cwd rather
		// than the process cwd (ACP serves several sessions, each
		// with its own workspace, in one process). With no
		// --workspace there is no containment: keep the legacy
		// unrestricted behaviour, including ~ expansion and no deny
		// patterns.
		allowHome := opts.AllowHomeAccess
		var patterns []string
		if opts.WorkspaceRoot != "" {
			patterns = ws.deny
		} else {
			allowHome = true
		}
		ws.pathValidator = tools.NewPathValidator(opts.WorkspaceRoot, allowHome, patterns)
		ws.pathValidator.WorkDir = ws.cwd
		ws.pathValidator.Harness = ws.harness
		// The tool-result spill directory lives outside the workspace
		// (~/.yaah/truncated) and every truncation notice tells the model to
		// read the spilled output back, so a contained session has to be able
		// to reach it or the notice promises a read the tool refuses. The
		// grant is READ-ONLY: writes there stay refused, everything else
		// outside the workspace stays refused, and an isolated session disables host
		// spilling outright (build_loop.go), so this path only exists in the
		// local substrate branch above.
		ws.pathValidator.AddReadAllowRoot(engine.ToolSpillDir())
		// The local substrate's paths gate this registry directly. Exactly
		// one substrate: the isolated backend instead hands the registry
		// its workspace at the SetWorkspace gate, after every tool is
		// registered.
		tr.reg.SetPathValidator(ws.pathValidator)
	}

	// The accept seam (plan §2.3, D1): the single door changes leave the
	// container through, registered only in isolated mode — in local mode
	// the tools write the host directly and there is nothing to let out.
	//
	// The pointer is held because the effect sink cannot be attached here: the
	// trace store, effect bus and root scope are all created further down. The
	// registry holds the same pointer, so setting the field later reaches the
	// registered tool — and doing it during wiring, before any turn can
	// dispatch, means no call can observe the tool half-configured.
	if ws.sessionSandbox != nil {
		tr.applyOutTool = &tools.ApplyOutTool{Sandbox: ws.sessionSandbox, HostDir: ws.cwd, Harness: ws.harness}
		tr.reg.Register(tr.applyOutTool)
	} else {
		// Local mode has no accept seam, so nothing registers under the
		// name — and since the curated default belt admits apply_out
		// (yaah-6mi9.1), an unknown entry would read as a typo in the
		// config warning at startup. Name it on the belt for the same
		// reason the memory gates do (couldn't, not didn't): the tool
		// exists; this session shape just has no door for it.
		tr.belt.Know("apply_out")
		tr.omittedTools = append(tr.omittedTools, "apply_out")
	}
	return nil
}

// toolRegistryStage is what buildToolRegistry produces: the session's tool
// registry under its belt, the tool names the session deliberately leaves out,
// the accept seam's tool, and the memory store the db-backed tools read.
type toolRegistryStage struct {
	// roleRegistry is this session's own role registry (yaah-1000), the same
	// pointer the workspace stage built: the list_subagents tool reads its
	// roles from here, never from the process-wide default.
	roleRegistry *subagent.RoleRegistry

	reg              *tools.Registry
	belt             *tools.Belt
	omittedTools     []string
	applyOutTool     *tools.ApplyOutTool
	toolbeltTool     *tools.ToolbeltTool
	db               *memory.DB
	embedderAttached bool
	// todoStore is the session's todo store, built unpersisted here and
	// given its session-scoped persister in restoreTranscript once the
	// session id resolves (yaah-dax8). The loop's open-todo hook and the
	// control-plane attach publish read through it.
	todoStore *todo.Store

	// personaName/personaTools carry the resolved session persona into
	// the guidance-time unknown-name check (yaah-21uk.7). personaTools
	// is the normalized tools list — empty means no narrowing — and the
	// name keeps the warning truthful about where a bad name came from.
	personaName  string
	personaTools []string
}

// buildToolRegistry builds the session's tool registry and registers the tools
// whose dependencies are available this early (the leaf tools through the belt,
// the accept seam, the memory tools). The construction belt is config-only
// since the mid-session persona switch (yaah-21uk.12): the persona's tools
// list narrows the ADVERTISED set at loop build instead of the belt, so a
// switch re-narrows without registry surgery. The persona still rides this
// stage — its name and tools feed the unknown-name warning at guidance
// time. The session store arrives pre-opened (yaah-21uk.9). It has no
// failure of its own: an open failure was already reported warn-and-continue
// by the wiring.
func buildToolRegistry(cfg *config.Config, opts SessionOptions, ws *workspaceStage, persona subagent.Persona, db *memory.DB) (*toolRegistryStage, error) {
	st := &toolRegistryStage{db: db}

	// The tool registry (plan §3, Option A): local mode installs every
	// built-in; isolated mode curates the set — the host-only leaf tools
	// are left out here, the runtime-wired host-only tools at their
	// registration sites below — so Registry.SetWorkspace's gate finds
	// both diagnostic lists empty and the isolated session can actually
	// be selected. The model is told about the delta (plan §2.2) and the
	// record keeps it (decision D4).
	isolated := cfg.Workspace.Backend == config.BackendContainerd || cfg.Workspace.Backend == config.BackendRemote
	// Tool belt (yaah-w8x): the session's allowlist of tools. The belt
	// is enforced by the registry at registration — a tool it does not
	// admit is never installed, so a late registration is refused like
	// any other. An unset list resolves to the curated orchestrator
	// default (yaah-6mi9.1, orchestrator_belt.go); "*" alone restores
	// the full surface.
	//
	// Persona narrowing (yaah-21uk.7) rode this belt; since the
	// mid-session switch (yaah-21uk.12) it happens per loop build — the
	// advertised set intersects the session persona's tools list, so a
	// switch re-narrows without registry surgery. The belt is
	// config-only: agents.default.tools shapes what registers, and the
	// persona feeds the per-run seam instead. personaName/personaTools
	// are still carried for the unknown-name warning below. Ordering
	// with plan mode is unchanged: this shapes what is registered; the
	// read-only tools level (effectiveToolsLevel) still strips write
	// tools on top at loop build.
	pTools := engine.NormalizeToolNames(persona.Tools)
	st.personaName = persona.Name
	st.personaTools = pTools
	// The configured belt resolves through the curated default
	// (yaah-6mi9.1): empty config takes defaultOrchestratorBelt, an
	// explicit list wins verbatim, and "*" alone restores the full
	// surface. The persona narrows at loop build (narrowToPersonaTools,
	// also narrow-only), not here — personaTools does not feed this
	// call; the nil keeps the resolved list verbatim.
	belt := tools.NewBelt(engine.EffectiveBeltNames(orchestratorBeltNames(cfg.Agent.Default.Tools), nil))
	st.belt = belt
	if isolated {
		st.reg = tools.NewIsolatedRegistryWithBelt(belt)
		// Derived from the same hostOnly() marker the registry filter
		// and the SetWorkspace gate read, so the prompt delta and the
		// D4 record can never name a tool the session actually has, or
		// miss one it does not.
		st.omittedTools = append(st.omittedTools, tools.HostOnlyLeafTools()...)
	} else {
		st.reg = tools.NewRegistryWithBelt(belt)
	}

	// One-shot sessions are non-interactive: a blocking question has
	// no one to answer it, so the tool is left out of the belt and the
	// prompt guidance (below) says so.
	if opts.OneShot {
		st.reg.Unregister("question")
	}

	// Go toolchain tools in a workspace that is not a Go module: the
	// same rule the sub-agent path already applies (runner.go's
	// subAgentUnavailableTools, yaah-9n0). go_test/go_mod/go_outline/
	// go_refactor/staticcheck drive the Go toolchain against the
	// workspace, so outside a module they cannot succeed — the schema is
	// per-call cost that buys a failed call later.
	//
	// Resolved ONCE here, from the project root, and never re-checked:
	// the tools array is part of the cached prompt prefix, so a set that
	// flipped mid-session (the agent runs `go mod init`) would invalidate
	// the cache on every later call and cost far more than the schemas
	// save. In isolated mode the container holds a copy of this project,
	// so the host root is the right proxy — the same substitution
	// subAgentUnavailableTools documents.
	if !tools.GoToolAvailable(ws.cwd) {
		for _, name := range tools.GoToolchainLeafTools() {
			// The tool exists and this session merely cannot use it, so an
			// allowlist naming one is not a typo.
			belt.Know(name)
			// Only a tool this registry actually holds is dropped by it. In
			// isolated mode go_refactor is already absent as host-only and
			// already named in omittedTools; recording it a second time
			// would duplicate the entry in the prompt delta and in the
			// session's workspace_omitted_tools.
			if st.reg.Get(name) == nil {
				continue
			}
			st.reg.Unregister(name)
			st.omittedTools = append(st.omittedTools, name)
		}
	}

	// --- Embedding server ------------------------------------------------
	// The embedder is attached here (skillTool reads it below), but the
	// backfill goroutine launches only after the last fallible step
	// (the SetWorkspace gate, further down): the startup guard closes db
	// on every error return, and a backfill racing that close aborts
	// under a spurious warning.
	if db != nil {
		st.embedderAttached = attachEmbedder(db, cfg)
		// One probe per session (yaah-ka6): a configured-but-down embedder
		// warns once here rather than degrading recall to keyword matching
		// silently. It never refuses the session.
		if st.embedderAttached {
			checkEmbedderAtStartup(db.Embedder(), cfg)
			// Reconcile the vec0 vector index against the embedder's width so
			// a model swap recreates the table before the first search; the
			// write/reconcile paths retry lazily if this is still unreachable.
			ensureVectorIndexAtStartup(db)
		}
	}

	// Memory tools (yaah-zx18). The readers and the writers gate separately,
	// because the argument against each is different.
	//
	// Writers need a session that can act on what it records. A one-shot run
	// is a single non-interactive turn whose store is typically discarded
	// with its container, so "saving a finding" spends output tokens on a
	// note nobody will read — a bench run was measured doing exactly that.
	//
	// Readers are not covered by that argument. Recall is useful in one shot
	// whenever there is something to recall, and the prompt preloads only 50
	// entries (engine.MemoryLayer) with no query, so anything past that cap — or
	// needing semantic rather than recency matching — is reachable only
	// through memory_search. So the readers are gated on the store actually
	// holding something: a fresh YAAH_HOME (CI, benchmarks, a throwaway
	// container) still drops all six and keeps the measured floor, while a
	// real one-shot run against a populated store keeps recall.
	memoryReaderNames := []string{"memory_search", "memory_search_sessions"}
	memoryWriterNames := []string{"memory_add", "memory_update", "memory_delete", "memory_promote"}

	memoryWriters := db != nil && !opts.OneShot
	// Short-circuits, so the store probe only runs on the path that needs it.
	memoryReaders := db != nil && (memoryWriters || engine.StoreHasRecall(db))

	if memoryReaders {
		st.reg.Register(&tools.MemorySearchTool{DB: db})
		st.reg.Register(&tools.MemorySessionSearchTool{DB: db})
	}
	if memoryWriters {
		st.reg.Register(&tools.MemoryAddTool{DB: db})
		st.reg.Register(&tools.MemoryUpdateTool{DB: db})
		st.reg.Register(&tools.MemoryDeleteTool{DB: db})
		st.reg.Register(&tools.MemoryPromoteTool{DB: db})
	}
	// Name what THIS gate dropped, so an allowlist mentioning one is not
	// reported as a typo and the session record can say "couldn't" rather
	// than "didn't". Only the gate's own omissions: a tool the belt refused
	// is already in belt.Refused(), and recording it here as well would put
	// the name in workspace_omitted_tools twice.
	if !memoryReaders {
		belt.Know(memoryReaderNames...)
		st.omittedTools = append(st.omittedTools, memoryReaderNames...)
	}
	if !memoryWriters {
		belt.Know(memoryWriterNames...)
		st.omittedTools = append(st.omittedTools, memoryWriterNames...)
	}

	return st, nil
}

// mcpSkillsStage is what buildMCPSkills produces: the clean system prompt, the
// MCP servers this session started (and the tool names isolated mode left
// out), and the host process manager behind the background_process tool.
type mcpSkillsStage struct {
	systemPrompt string
	// identityEnd is the anchor BuildMarked returned for systemPrompt: the
	// byte offset just past the identity block, where directive and mode
	// injections anchor. It threads to the session so per-run injections
	// never re-locate the identity by substring search, which a non-default
	// identity would fail.
	identityEnd int
	// layers retains the construction-time persona-independent prompt
	// layers (yaah-21uk.12): the session keeps them so a mid-session
	// persona switch rebinds only the persona body and re-renders a
	// byte-exact-except-the-persona prompt. promptMemory is the guidance
	// the memory guidance block rendered from (resumes render none).
	layers       prompts.Layers
	promptMemory prompts.MemoryGuidance
	mcpClients   []mcp.MCPClient
	mcpInfos     []mcp.ServerInfo
	mcpToolNames map[string]bool
	omittedMCP   []string
	procMgr      *processpkg.Manager
}

// buildMCPSkills assembles the system prompt, starts the MCP servers, and
// registers the skill, plan, role, todo and background_process tools. Like
// buildToolRegistry it has no failure of its own: every one of these pieces
// degrades (a warning, a nil store) rather than failing the session. The
// system prompt carries the session's resolved persona (lc.persona, bound
// by engine.BuildSystemPromptMarked).
func buildMCPSkills(cfg *config.Config, opts SessionOptions, lc *sessionConfig, ws *workspaceStage, tr *toolRegistryStage, skipMCP bool) (*mcpSkillsStage, error) {
	st := &mcpSkillsStage{}

	// --- Prompt assembly -------------------------------------------------
	// Derived from the registry, NOT from the intent above: an
	// `agents.default.tools` allowlist can refuse a registration through the
	// belt, and gating on intent alone would leave the prompt advertising
	// tools that are not in the request. Each half is checked against every
	// tool its bullets name, so a partial allowlist cannot over-advertise.
	mem := prompts.MemoryGuidance{
		Recall: tr.reg.Get("memory_search") != nil && tr.reg.Get("memory_search_sessions") != nil,
		Writers: tr.reg.Get("memory_add") != nil && tr.reg.Get("memory_update") != nil &&
			tr.reg.Get("memory_delete") != nil && tr.reg.Get("memory_promote") != nil,
	}
	st.layers = engine.OrchestratorPromptLayers(cfg, ws.cwd, tr.db)
	st.promptMemory = mem
	st.systemPrompt, st.identityEnd = engine.BuildMarkedPrompt(st.layers, opts.ResumeSessionID, mem, lc.persona.Persona)

	// --- MCP servers ------------------------------------------------------
	// Isolated mode omits MCP tools by policy: they execute on the host
	// through stdio/HTTP clients no Workspace can intercept, so
	// registering them would open host mutation paths around the
	// apply-out boundary. The servers still start (the session owns
	// their lifecycle); their tool names are recorded so the prompt and
	// the D4 session row can name what was left out. mcpToolNames is
	// then cleared for the loop config — the approval gate would prompt
	// for calls to tools that cannot dispatch.
	st.mcpClients, st.mcpInfos, st.mcpToolNames = initMCP(cfg, tr.reg, skipMCP, ws.sessionSandbox == nil, opts.MCPManifests, ws.cwd)
	if ws.sessionSandbox != nil {
		for name := range st.mcpToolNames {
			st.omittedMCP = append(st.omittedMCP, name)
			// The MCP tools exist in this session's configuration even
			// though the workspace leaves them out: the belt must know
			// the names, or an allowlist that names them reads as a typo.
			tr.belt.Know(name)
		}
		slices.Sort(st.omittedMCP)
		if len(st.omittedMCP) > 0 {
			slog.Warn("isolated mode omits MCP tool(s) — they run on the host and the workspace cannot contain them",
				"count", len(st.omittedMCP), "tools", strings.Join(st.omittedMCP, ", "))
		}
		st.mcpToolNames = nil
	} else {
		// A persona tools list is exact-match, and the MCP names exist
		// only once the servers answered tools/list. A role file that
		// predates the server (or simply lists its local tools) loses
		// every remote tool with no other trace — say so at startup.
		engine.WarnPersonaMCPOmissions(lc.persona.Persona.Name, lc.persona.Persona.Tools, st.mcpToolNames)
	}

	// mcp reports the connected servers and their tool inventories from
	// inside the session (bead yaah-skzs): `yaah mcp list` sees only the
	// configured servers, and the tool surface otherwise gives the model
	// no way to ask what is actually connected. Read-only; the adapter
	// here is the only place both tools and mcp types are visible, so
	// internal/tools never imports internal/mcp. Works in isolated mode
	// too — the servers run there, only their tools stay unregistered.
	tr.reg.Register(&tools.MCPListTool{Lister: func() []tools.MCPServerStatus {
		// Roster from the startup infos, not the successful clients: a
		// server that failed to start stays visible with its error
		// (review finding 8). Tool names come from the live clients, but
		// only names the registry actually exposes are listed as
		// callable — a discovered name the session never registered
		// (isolated mode) or withdrew later is counted as unregistered
		// instead (findings 9, 12). Command carries the executable only:
		// resolved arguments routinely hold tokens (finding 3).
		byName := make(map[string]mcp.MCPClient, len(st.mcpClients))
		for _, cl := range st.mcpClients {
			byName[cl.Info().Name] = cl
		}
		out := make([]tools.MCPServerStatus, 0, len(st.mcpInfos))
		for _, info := range st.mcpInfos {
			entry := tools.MCPServerStatus{
				Name:      info.Name,
				Transport: info.Transport,
				Command:   info.Command,
				URL:       info.URL,
				Connected: info.Connected,
				Error:     info.Error,
				Tools:     []string{},
			}
			if cl, ok := byName[info.Name]; ok {
				for _, tl := range cl.Tools() {
					name := tl.Name
					if tl.ServerName != "" {
						name = tl.ServerName + "_" + tl.Name
					}
					if tr.reg.Get(name) != nil {
						entry.Tools = append(entry.Tools, name)
					} else {
						entry.UnregisteredToolCount++
					}
				}
			}
			out = append(out, entry)
		}
		return out
	}})

	skillDirs := skillSearchPaths()
	// Strict (the autonomous-write security scan) is opt-in and defaults off:
	// it is meant to guard unattended consolidation writes, not human-directed
	// skill editing. No caller enables it yet — the unattended write path lands
	// in P3/P4 (docs/compaction-as-sleep.md §8). When that lands, derive it
	// from an explicit "unattended" session mode, not the sandbox flag.
	skillTool := &tools.SkillTool{Dirs: skillDirs, ReadOnly: ws.sessionSandbox != nil}
	if tr.db != nil {
		skillTool.Embedder = tr.db.Embedder()
		// Skill lifecycle tracking (usage, provenance, mutation ledger).
		// Left nil when the session has no store: the tool then behaves
		// exactly as it did before P1.
		skillTool.Store = tr.db
	}
	tr.reg.Register(skillTool)

	// skill and plan stay available in isolated mode but read-only:
	// their mutating actions write host harness configuration (.agents/,
	// tracked in git), which must not be written around apply_out. The
	// prompt delta says so; the tools refuse the mutating actions
	// themselves.
	planDirs := planSearchPaths()
	tr.reg.Register(&tools.PlanTool{Dirs: planDirs, ReadOnly: ws.sessionSandbox != nil})

	tr.roleRegistry = ws.roleRegistry
	roleDirs := ws.roleDirs
	// role is host-only (plan §3, decision D3): role files are harness
	// configuration the host reads. The registry above still loads the
	// host's roles; only the management tool is left out of the isolated
	// session.
	if ws.sessionSandbox == nil {
		tr.reg.Register(&tools.RoleTool{
			Dirs:    roleDirs,
			Harness: ws.harness,
			// The resolver carries THIS session's registry (yaah-1000):
			// a role created, edited or deleted here reloads the session's
			// own registry in place, never a process-wide union of every
			// session's roles. Writes land in Dirs[0].
			BuiltinFiles: runner.BuiltinRoleFiles(),
			Resolver:     runner.SubAgentRoleResolver{Reg: ws.roleRegistry},
		})
	} else {
		tr.omittedTools = append(tr.omittedTools, "role")
		tr.belt.Know("role")
	}

	// The store is built without its persister: the session id does not
	// exist yet at registry-build time, and the persister — whose type is
	// the session scope — is attached in restoreTranscript once that id
	// resolves (yaah-dax8). Without a DB the list stays in-memory, as
	// before.
	todoStore := todo.NewStore()
	tr.todoStore = todoStore
	tr.reg.Register(&tools.TodoWriteTool{
		Store: todoStore,
		OnWrite: func() {
			if formatted := todoStore.Format(); formatted != "" {
				fmt.Fprintf(os.Stderr, "\n%s\n", formatted)
			}
		},
	})

	st.procMgr = processpkg.NewManager()
	// background_process is host-only: it drives this in-memory host
	// process manager. The manager itself stays — session teardown still
	// owns it — but the tool is not exposed in isolated mode.
	if ws.sessionSandbox == nil {
		tr.reg.Register(&tools.BackgroundProcessTool{Manager: st.procMgr})
	} else {
		tr.omittedTools = append(tr.omittedTools, "background_process")
		tr.belt.Know("background_process")
	}

	registerLazyToolbelt(lc, tr)

	return st, nil
}

// registerLazyToolbelt registers the toolbelt's loader (yaah-6mi9.5,
// docs/lazy-toolbelt-design.md). Belt admission of "toolbelt" is the
// opt-in, exactly the MCP precedent: the curated default names it, an
// explicit agents.default.tools list that omits it keeps the session
// exactly as configured, and one that names it sanctions the widening
// the loader exists for.
//
// Admits answers the mount-time nameAdmission check: the persona's
// tools list (tr.personaTools — the same normalization the per-loop
// seam narrows with; a persona allowlist cannot be widened by a
// mount, per the design's matrix) and the configured read-only
// default (the inspection set, agent.InspectionSetNames). The answers
// are for the mount's atomicity only — a family that could surface no
// member fails citing the refusing origin. The enforcement floors are
// unchanged and stay authoritative: advertise-time narrowing
// re-narrows every loop build (mid-session role switches and ACP
// mode flips outrank this snapshot), and per-call gates evaluate
// every mounted call as they would a startup-registered one.
func registerLazyToolbelt(lc *sessionConfig, tr *toolRegistryStage) {
	// Startup validation (yaah-6mi9.5 review): the family map is pinned
	// by tests against the curation and the leaf factory, but a name
	// that drifts should say so at startup rather than surface first
	// as a mount-time refusal with origin "unknown".
	for _, f := range tools.ToolFamilies() {
		for _, name := range f.Tools {
			if tools.NewLeafTool(name) == nil {
				slog.Warn("toolbelt family names a tool with no such leaf tool", "family", f.Name, "tool", name)
			}
		}
	}
	inspectSet := agent.InspectionSetNames()
	tr.toolbeltTool = &tools.ToolbeltTool{
		Reg: tr.reg,
		Admits: func(name string) (bool, string) {
			if len(tr.personaTools) > 0 && !slices.Contains(tr.personaTools, name) {
				return false, "persona"
			}
			if lc.readOnly && !slices.Contains(inspectSet, name) {
				return false, "mode_floor"
			}
			return true, ""
		},
	}
	tr.reg.Register(tr.toolbeltTool)
}

// bindToolbeltLiveAdmits re-points the toolbelt's mount-time admission
// answer at the session's live axes (yaah-6mi9.5 review: the startup
// closure consulted the construction-time snapshot, so a session that
// flipped read-only→full over ACP was falsely refused a mutating
// mount, and a mid-session role switch left the old persona's answer
// in place). Called from assemble() once the agentSession exists; the
// startup closure remains the pre-construction standby. Both accessors
// take the session lock briefly — the mount executes on the loop,
// where the session lock is not held, so there is no deadlock path.
// Advertise-time narrowing and the per-call gates remain the
// enforcement floors either way; this answers the mount's atomicity.
func bindToolbeltLiveAdmits(sess *agentSession, tr *toolRegistryStage) {
	if tr.toolbeltTool == nil {
		return
	}
	inspectSet := agent.InspectionSetNames()
	tr.toolbeltTool.Admits = func(name string) (bool, string) {
		if personaTools := engine.NormalizeToolNames(sess.PersonaTools()); len(personaTools) > 0 &&
			!slices.Contains(personaTools, name) {
			return false, "persona"
		}
		if sess.IsReadOnly() && !slices.Contains(inspectSet, name) {
			return false, "mode_floor"
		}
		return true, ""
	}
}

// transcriptResult is what restoreTranscript yields: the restored (or fresh)
// transcript, the session identity, and the prompts derived from it. It owns no
// resource the startup guard must release.
type transcriptResult struct {
	messages     []types.Message
	sessionID    string
	msgIdx       int
	usage        restoredUsage
	systemPrompt string
	mainPrompt   string
	// previousSummary is the resumed session's persisted anchored summary:
	// the next compaction folds it into its prompt (yaah-an55). Empty for a
	// fresh session and for a trim-marker rollover, which carries no
	// anchored summary to update.
	previousSummary string
	// identityEnd anchors after-identity injections (see mcpSkillsStage);
	// it stays valid across the tool-guidance appends, which only extend
	// the prompt's tail.
	identityEnd int
}

// loopRuntime is the loop's shared runtime handles: the conflict tracker, the
// background-job manager, the internal channels and their user-typed queues,
// and the wait/watch engine with its hook emitter. buildBackgroundLoop returns
// the first six, buildWakeEngine the engine pair, and buildLoopInfra merges
// them. The two queues' shared id allocator is a buildLoopInfra local handed to
// each queue constructor as a parameter. Nothing here is a startup resource the
// guard must release — the session owns it from the handoff on, closing the
// hook emitter and job manager in its own close.
type loopRuntime struct {
	tracker        *tools.ConflictTracker
	backgroundJobs *jobs.BackgroundJobs
	followupCh     chan string
	steerCh        chan string
	followUpQueue  *promptqueue.Queue
	steerQueue     *promptqueue.Queue
	wakeMgr        *wake.Manager
	wakeHooks      *events.HookEmitter
}

// wakeRuntime is what buildWakeEngine returns: the session's wait/watch engine
// and the hook emitter its observers write through. buildLoopInfra merges the
// pair into the loopRuntime.
type wakeRuntime struct {
	wakeMgr   *wake.Manager
	wakeHooks *events.HookEmitter
}

// workUnitResult is what attachWorkUnits returns: this session's work-unit
// binding. Non-empty ids mean subagent dispatches are cut from the isolated
// root worktree, not from the process cwd's repo.
type workUnitResult struct {
	// id names the default unit for the legacy single-unit surfaces; repoPath
	// is its root worktree, worktreeRoot the directory the unit's proposal
	// worktrees hang under, and rootScopeID the unit's root scope.
	id           string
	repoPath     string
	worktreeRoot string
	rootScopeID  string
	// rootScopeIDs names every unit's root scope, in provisioning order.
	rootScopeIDs []string
	// manager holds every work unit provisioned for this session.
	manager *dispatch.WorkUnitManager
	// err records why a REQUESTED work unit could not be provisioned;
	// buildLoopInfra turns it into a hard error. Nil otherwise.
	err error
}

// goatherdResult is what buildGoatherdInfra produces: the session's trace
// store, effect bus and scope manager, the recovered scope tree's root, and the
// work-unit binding cut from it. A work unit is durable by design (it may hold
// unsettled proposals), so the startup guard does not remove it on a
// later-stage failure; reclaim it with Refresh/Remove or the janitor once
// proposals are settled.
type goatherdResult struct {
	scopeMgr    *goatherd.ScopeManager
	traceStore  *kerneltrace.SQLiteTraceStore
	traceBus    *kerneltrace.EffectBus
	rootScopeID string

	workUnit workUnitResult
}

// supervisionResult is what the supervision half of the session wiring
// produces: the run registry and advisory-rules service buildGoatherdInfra
// builds on the scope tree, the startup resources the guard must release
// (reaper, egressBroker, roleWatcher), the scope-ID set recovery re-admitted,
// the session-level world status, the delegate tool, and the headless host.
type supervisionResult struct {
	runs          *supervision.Registry
	supervisorSvc *supervision.Service
	reaper        *supervision.Reaper
	egressBroker  *egress.Broker

	// resumedScopes is the scope-ID set startup recovery re-admitted from
	// the trace (yaah-95ri.7): nothing runs under them in this process, so
	// the dispatch cap skips them and the reaper retires them on its
	// startup pass. Nil when recovery adopted nothing.
	resumedScopes map[string]bool

	worldStatus worldinfo.Status
	taskTool    *tools.DelegateTool

	// headless is the session's host-side supervision loop (yaah-0nbb, design
	// §4.8), built only under supervisor.policy: headless and only when the
	// session can serve it. Nil under every other policy — and nil is also what
	// the runner's supervise-run hook sees, which is what keeps agent mode's
	// tool path byte-identical.
	headless *supervision.HeadlessHost

	// roleWatcher keeps the default role registry in sync with raw role
	// file edits the role tool did not make (W6): started with the
	// session, stopped in the session close and in the startup guard.
	roleWatcher *runner.RoleWatcher
}

// loopInfra is what buildLoopInfra produces: four immutable stage results, one
// per concern, assigned as each stage completes. Nothing writes these fields
// after buildLoopInfra returns — every later stage takes the result structs it
// needs as parameters.
type loopInfra struct {
	transcript  transcriptResult
	runtime     loopRuntime
	goatherd    goatherdResult
	supervision supervisionResult
}

// headlessSeam is the delegate tool's late-binding view of the session's
// headless supervision host. The host is built inside registerSubAgentTools
// (through registerHeadlessSupervisor), which must run AFTER buildDelegateTool
// because it reads sup.taskTool.Retained, so the tool cannot hold the host
// itself. The seam is stored once during the build, before the session is
// returned, and the tool reads it only at dispatch time; the atomic.Pointer is
// what makes that publication safe across goroutines (the build stores, the
// tool's dispatch goroutine loads). The host exists only under
// supervisor.policy: headless; a nil host is the answer for every other policy,
// so the tool path stays byte-identical.
type headlessSeam struct {
	host atomic.Pointer[supervision.HeadlessHost]
}

// load returns the host stored on the seam, or nil when none was stored (and
// on a nil seam, so a hand-built tool needs no guard).
func (s *headlessSeam) load() *supervision.HeadlessHost {
	if s == nil {
		return nil
	}
	return s.host.Load()
}

// store publishes the host to the delegate tool's supervise-run hook. Storing
// nil is a no-op: the hook's answer for every policy but headless is nil, which
// is what the zero seam already holds.
func (s *headlessSeam) store(host *supervision.HeadlessHost) {
	if s == nil || host == nil {
		return
	}
	s.host.Store(host)
}

// buildLoopInfra restores the transcript, builds the loop's shared
// infrastructure (background jobs, goatherd scope tree, egress posture), and
// registers the tools that depend on it: delegate, sub-agent jobs, scope_ops,
// proposal and list_sub_agents.
//
// It is the only assembler: every focused constructor below is a pure function
// returning its own result, and this function assigns those results into the
// four stage structs in the order a session needs them — loadProviderCatalog,
// restoreTranscript, buildBackgroundLoop, buildWakeEngine, buildGoatherdInfra,
// wireDispatchPosture, buildDelegateTool, startScopeReaper, wireLaneRouting,
// wireBackgroundJobs, registerWakeTools, registerSubAgentTools, startRoleWatcher.
//
// Each result is assigned to loop the moment it exists, so an error return
// still leaves every resource acquired so far visible to the caller's startup
// guard — the same ownership rule the stages themselves keep (see wiring.go):
// supervisorSvc, reaper, egressBroker and roleWatcher are on loop before any
// later error return can fire. Three values are returned rather than carried in
// a struct because they only feed a later stage: subAgentDefaults (to the
// delegate tool), retainCapable (to the dispatch posture) and the
// dispatchPosture (to the delegate tool).
func buildLoopInfra(cfg *config.Config, opts SessionOptions, lc *sessionConfig, ws *workspaceStage, tr *toolRegistryStage, mcps *mcpSkillsStage) (*loopInfra, error) {
	loop := &loopInfra{}
	// Both user queues share this session-lifetime id allocator. It is
	// initialized before the focused constructors so either can create its
	// queue beside the corresponding internal channel, independent of stage order.
	var queueSeq atomic.Int64
	nextQueueID := func() string { return fmt.Sprintf("q%d", queueSeq.Add(1)) }

	loadProviderCatalog()
	trans, err := restoreTranscript(cfg, opts, lc, ws, tr, mcps)
	if err != nil {
		return loop, err
	}
	loop.transcript = trans

	// The wait/watch engine is session-wide: a watch outlives the turn that
	// armed it, so it lives beside the background-job manager rather than
	// inside a tool call.
	rt, subs := buildBackgroundLoop(cfg, lc, tr, trans.sessionID, nextQueueID)
	wake := buildWakeEngine(cfg, ws, tr, mcps, trans.sessionID, rt.backgroundJobs)
	rt.wakeMgr, rt.wakeHooks = wake.wakeMgr, wake.wakeHooks
	loop.runtime = rt

	// retainCapable reports whether the session root can capture workspace
	// state, which decides the retained lane further down.
	gh, sup, retainCapable := buildGoatherdInfra(cfg, opts, ws, tr, trans.sessionID)
	loop.goatherd = gh
	loop.supervision = sup
	// A requested work unit that could not be provisioned is an error:
	// silently falling back to the cwd repo would be a lie about the
	// interface and about work_units.enabled.
	if workUnitsRequested(cfg, opts) && gh.workUnit.err != nil {
		return loop, fmt.Errorf("work unit requested but unavailable: %w", gh.workUnit.err)
	}

	// The egress broker is a startup resource the guard stops: it is on loop
	// before the error return, and the session stops it on close.
	posture, broker, world, err := wireDispatchPosture(cfg, opts, ws, retainCapable, gh.workUnit.manager)
	loop.supervision.egressBroker = broker
	if err != nil {
		return loop, err
	}
	loop.supervision.worldStatus = world

	// The delegate tool's supervise-run hook reads the headless host through
	// the seam: the host itself is built below, by registerSubAgentTools.
	seam := &headlessSeam{}
	taskTool := buildDelegateTool(cfg, lc, ws, tr, posture, subs, trans.sessionID, rt.tracker, gh, loop.supervision, seam)
	loop.supervision.taskTool = taskTool
	loop.supervision.reaper = startScopeReaper(gh, loop.supervision, taskTool)
	wireLaneRouting(taskTool, ws.roleRegistry)
	wireBackgroundJobs(tr, taskTool, rt)
	registerWakeTools(rt, tr, opts.OneShot)
	headless := registerSubAgentTools(cfg, tr, trans.sessionID, gh, loop.supervision)
	seam.store(headless)
	loop.supervision.headless = headless
	loop.supervision.roleWatcher = startRoleWatcher(ws)

	return loop, nil
}

// startRoleWatcher starts the polling watcher that reloads THIS SESSION's role
// registry when role files change outside the role tool (W6). It watches the
// session's own search path (ws.roleDirs) and reloads the session's own
// registry in place (ws.roleRegistry, yaah-1000), so a hand edit to a role file
// is picked up by this session's dispatches and by no other session's — the
// earlier wiring watched and rebuilt a cross-session union of every dir any
// session had contributed. A construction failure only disables hot reload —
// the registry keeps serving the definitions loaded at startup — and reports
// the reason on stderr, matching the store-open posture above. It returns the
// watcher it started, or nil when hot reload could not be enabled.
func startRoleWatcher(ws *workspaceStage) *runner.RoleWatcher {
	// The watcher watches THIS session's search path and reloads THIS
	// session's registry in place (yaah-1000): no union of other sessions'
	// directories, and a reload cannot evict or add another session's roles.
	w, err := runner.NewRoleWatcher(ws.roleDirs, runner.BuiltinRoleFiles(), runner.SubAgentRoleResolver{Reg: ws.roleRegistry})
	if err != nil {
		slog.Warn("role hot reload disabled", "err", err)
		return nil
	}
	w.Start()
	return w
}

// loadProviderCatalog forces the embedded models.dev snapshot's one-time decode
// during session startup, while os.Stderr still points at the real terminal.
//
// The catalog logs, once, the moment it finds data.json unusable — a build
// error that otherwise degrades silently to "every limit and reasoning answer
// is unknown". The TUI redirects os.Stderr to /dev/null before it enters the
// alternate screen (see runTUI), so a decode left until the first lookup would
// have its warning swallowed by exactly the surface that runs without a log
// file. Decoding here, in the composition root every surface shares, gets the
// warning out first.
//
// A broken snapshot still degrades instead of failing the build: the empty
// index answers "unknown" and callers fall back to their own tables, so a bad
// data.json never blocks startup — it is just no longer silent.
func loadProviderCatalog() {
	_ = catalog.DecodeErr()
}

// restoreTranscript restores the stored transcript for a resumed session (or
// starts a fresh one), persists the new session record, and derives the
// top-level prompt from the clean system prompt. It returns the transcript
// result it built; it owns no resource the startup guard must release.
func restoreTranscript(cfg *config.Config, opts SessionOptions, lc *sessionConfig, ws *workspaceStage, tr *toolRegistryStage, mcps *mcpSkillsStage) (transcriptResult, error) {
	var out transcriptResult
	var restoreStore sessionRestoreStore
	if tr.db != nil {
		restoreStore = tr.db
	}
	restored, err := restoreSession(restoreStore, opts.ResumeSessionID, mcps.systemPrompt)
	if err != nil {
		return transcriptResult{}, err
	}
	out.messages, out.sessionID, out.msgIdx, out.systemPrompt = restored.Messages, restored.SessionID, restored.MsgIdx, restored.SystemPrompt
	out.previousSummary = restored.PreviousSummary
	out.usage = restored.Usage
	if opts.ResumeSessionID == "" {
		out.sessionID = fmt.Sprintf("sess-%d", time.Now().UnixNano())
		if tr.db != nil {
			// The resolved persona rides the row (yaah-21uk.9): resume
			// reads the name back and re-resolves it against the registry
			// of that day, so budget and belt keep the session's own
			// selection after the config default moves on. The prompt
			// needs no such restore — its persona layer is already in
			// system_prompt's bytes.
			tr.db.CreateSession(memory.Session{
				ID:        out.sessionID,
				StartedAt: time.Now().Unix(),
				CWD:       canonicalStoredCwd(ws.cwd),
				// The resolved pick in the "provider/model" wire form
				// (parity W4): the pick rides the row so a resume
				// re-routes the session even when a persona switch or a
				// config change moved the default in between. An unset
				// model stores "" — engine.StoredSessionModel reads it
				// as no pick and the chain decides.
				Model:        wireModelValue(lc.providerName, lc.modelName),
				SystemPrompt: out.systemPrompt,
				Persona:      lc.persona.Persona.Name,
			})
		}
	}

	// The identity anchor is located in the session's OWN prompt, not
	// reused from today's fresh assembly: a resumed row's stored prompt can
	// represent a replaced identity whose role file has since changed (or an
	// anchor the fresh assembly computed at a different offset), and
	// InjectAfterIdentityAt trusts a supplied offset without being able to
	// relocate a non-embedded identity. engine.IdentityAnchorFor finds the
	// embedded identity or the stored replace body; -1 degrades the
	// directive injection to the prompt end rather than mid-identity.
	out.identityEnd = engine.IdentityAnchorFor(out.systemPrompt, lc.persona.Persona)

	// Derive the top-level agent prompt (with directives) from the clean
	// system prompt. systemPrompt stays clean so child sub-agent prompts
	// never inherit top-level directives.
	out.mainPrompt = engine.BuildMainPrompt(cfg, opts, out.systemPrompt, out.identityEnd)

	// The todo store's session scope resolves with the session id: the
	// persister's type carries the scope, so a fresh session (a new id)
	// loads nothing — the list starts empty — and a resume loads its own
	// list, never another session's (yaah-dax8). Without a DB the store
	// stays in-memory, exactly as a DB-less build always did. A failed
	// load also leaves the store unpersisted: continuing with the
	// persister attached would let the next todowrite persist an empty
	// list over the session's real one (Robin r1) — the session runs
	// in-memory only, and the stored list survives for a later resume.
	if tr.db != nil && tr.todoStore != nil {
		tr.todoStore.SetPersister(memory.NewSessionTodos(tr.db, out.sessionID))
		if err := tr.todoStore.LoadFromDB(); err != nil {
			tr.todoStore.SetPersister(nil)
			slog.Warn("could not load todos", "err", err)
		}
	}
	return out, nil
}

// subAgentDefaults is what buildBackgroundLoop resolves for the sub-agent lane
// before any dispatch: the model pair delegate runs sub-agents with, and the
// sub-agent context window (half the orchestrator's, floored).
type subAgentDefaults struct {
	provider      agent.Provider
	model         string
	contextWindow int
}

// buildBackgroundLoop builds the loop's shared channels and background job
// manager, and resolves the sub-agent model and window the delegate tool needs.
// It returns the loop runtime with the background half filled in (tracker,
// background-job manager, the internal follow-up and steer channels with their
// user-typed queues); buildLoopInfra merges the wake engine's pair into the
// same value. The queues' shared id allocator arrives as a parameter and is
// not stored on the runtime. It starts nothing: the job manager and the
// channels belong to the session, not to the startup guard.
func buildBackgroundLoop(cfg *config.Config, lc *sessionConfig, tr *toolRegistryStage, sessionID string, nextQueueID func() string) (loopRuntime, subAgentDefaults) {
	var rt loopRuntime
	var subs subAgentDefaults

	rt.tracker = &tools.ConflictTracker{}
	subs.provider, subs.model = engine.ResolveSubAgent(cfg)
	subs.contextWindow = providers.ResolveWindow(lc.modelName, cfg.Agent.Default.ContextWindow) / 2
	if subs.contextWindow < 32000 {
		subs.contextWindow = 32000
	}

	rt.followupCh = make(chan string, 32)
	// User-typed follow-ups use an addressable queue beside the internal
	// channel; wake and background producers keep using followupCh.
	rt.followUpQueue = promptqueue.New(32, nextQueueID)

	// The session's steering channel: the REPL's steer source and, from A2 on,
	// the supervisor's injection target for the root scope. Sized with the
	// registry's exported buffer so every channel the registry borrows has the
	// same capacity. User-typed steers are addressable — an addressable queue
	// sits beside the internal channel — while supervision keeps injecting
	// through steerCh.
	rt.steerCh = make(chan string, supervision.SteerBuffer)
	rt.steerQueue = promptqueue.New(supervision.SteerBuffer, nextQueueID)

	// Background sub-agents are managed session-wide: they derive
	// cancellation from a session root (not the per-call context), so
	// they survive the dispatching tool call and turn. Results are
	// delivered as follow-ups; usage is attributed to totalUsage.
	// A failed DB open is a deliberate warn-and-continue with a nil store in
	// wiring.go. Wrapping nil here would turn persistence-disabled mode into a
	// panic on Rehydrate/SaveFinished; skip the seam like buildWakeEngine does.
	var bgStore jobs.Store
	if tr.db != nil {
		bgStore = jobStore{db: tr.db}
	}
	rt.backgroundJobs = jobs.NewSessionBackgroundJobs(sessionID, bgStore)
	rt.backgroundJobs.MaxConcurrent = cfg.Agent.SubAgent.MaxConcurrency
	if rt.backgroundJobs.MaxConcurrent <= 0 {
		rt.backgroundJobs.MaxConcurrent = 4
	}

	return rt, subs
}

// buildWakeEngine creates the session's event-driven wait/watch engine. Its
// predicates observe the same workspace the tools act on (the sandbox in an
// isolated session, the host otherwise), and the process source is host-only
// to match background_process. The manager starts no watches here; Rehydrate
// runs once the session owns it.
func buildWakeEngine(cfg *config.Config, ws *workspaceStage, tr *toolRegistryStage, mcps *mcpSkillsStage, sessionID string, backgroundJobs *jobs.BackgroundJobs) wakeRuntime {
	var out wakeRuntime
	isolated := ws.sessionSandbox != nil
	wsx := tools.NewLocalWorkspace(ws.pathValidator)
	if isolated {
		wsx = ws.sessionSandbox.Workspace()
	}
	var store wake.Store
	if tr.db != nil {
		store = wakeStore{db: tr.db}
	}
	var procs *processpkg.Manager
	if !isolated && mcps != nil {
		procs = mcps.procMgr
	}
	// The wake engine is session-scoped and outlives a run, so it owns its
	// hook emitter; the session closes it during teardown.
	out.wakeHooks = events.NewHookEmitter(cfg.Hooks.Dir, sessionID)
	out.wakeMgr = wake.NewManager(wake.Options{
		SessionID: sessionID,
		Deps:      tools.NewWakeDeps(wsx, backgroundJobs, procs),
		Store:     store,
		Observer:  newWakeObserver(out.wakeHooks),
	})
	return out
}

// workUnitsRequested reports whether this session asked for work units by
// any of the three supported surfaces: -w, work_units.enabled, or an
// explicit work_units.units list.
func workUnitsRequested(cfg *config.Config, opts SessionOptions) bool {
	return opts.WorkUnitName != "" || cfg.Agent.Default.WorkUnits.Enabled || len(cfg.Agent.Default.WorkUnits.Units) > 0
}

// loadWorkUnitsForRecovery unions every configured repo's inventory so the
// recovery resolver can prove ownership of work units in any of them. A
// single-repo session still uses the canonical inventory.
func loadWorkUnitsForRecovery(cfg *config.Config, repoPath string) ([]dispatch.WorkUnit, error) {
	wu := cfg.Agent.Default.WorkUnits
	repos, err := dispatch.ResolveRepos(repoPath, cfg.Agent.Default.RetainedRepoPath, wu)
	if err != nil {
		return nil, err
	}
	paths := map[string]bool{}
	if repos.Default != "" {
		paths[repos.Default] = true
	}
	for _, repo := range repos.Named {
		paths[repo] = true
	}
	var all []dispatch.WorkUnit
	seen := map[string]string{}
	for repo := range paths {
		inv, err := dispatch.LoadWorkUnitInventory(repo)
		if err != nil {
			return nil, fmt.Errorf("work unit inventory in %s: %w", repo, err)
		}
		for _, unit := range inv.List() {
			// IDs are name-derived and inventories are per-repo, so the
			// same ID can exist in two repos. The resolver matches by ID;
			// dropping one would re-bind its scopes to the wrong repo.
			if prev, ok := seen[unit.ID]; ok && prev != repo {
				return nil, fmt.Errorf("work unit %s exists in both %s and %s", unit.ID, prev, repo)
			}
			if _, ok := seen[unit.ID]; !ok {
				seen[unit.ID] = repo
				all = append(all, unit)
			}
		}
	}
	return all, nil
}

// attachWorkUnit provisions the session's isolated root worktree and its own
// root scope, after the session root exists so both share one scope manager
// and trace store. It is a no-op unless -w was passed or work_units.enabled
// is set. A container session has no host worktree to cut from, so it fails
// closed rather than silently falling back to the process cwd's repo. It
// returns the work-unit binding it provisioned — zero on a failure, because
// every unit it created is removed again — and whether the roots can capture.
func attachWorkUnits(cfg *config.Config, opts SessionOptions, mgr *goatherd.ScopeManager, repoPath string, isolated bool, sessionID string) (workUnitResult, bool, error) {
	var out workUnitResult
	// Empty means "flag absent"; the sentinel is an explicit request for an
	// auto-named unit. Normalizing before this check made bare `-w` a no-op.
	requested := opts.WorkUnitName != ""
	name := opts.WorkUnitName
	if name == workUnitAutoName {
		name = ""
	}
	specs := append([]config.WorkUnitSpec(nil), cfg.Agent.Default.WorkUnits.Units...)
	if name != "" {
		specs = append([]config.WorkUnitSpec{{Name: name}}, specs...)
	} else if requested {
		// Bare -w is an explicit request for an auto-named unit even when
		// the config also lists named units.
		specs = append(specs, config.WorkUnitSpec{})
	}
	if len(specs) == 0 && !workUnitsRequested(cfg, opts) {
		return workUnitResult{}, false, nil
	}
	if len(specs) == 0 {
		specs = []config.WorkUnitSpec{{}} // enabled with no explicit names: auto-name one
	}
	if err := dispatch.ValidateWorkUnitSpecs(specs); err != nil {
		return workUnitResult{}, false, err
	}
	if !requested && opts.ResumeSessionID != "" {
		// A fresh auto-named worktree on every resumed session would hide
		// proposals sealed in the previous session's W. Refuse instead.
		return workUnitResult{}, false, fmt.Errorf("work-unit provisioning (work_units.enabled / work_units.units) cannot be combined with --resume: a new root worktree would strand sealed proposals")
	}
	if isolated {
		return workUnitResult{}, false, fmt.Errorf("work-unit root worktrees require a host session (no container worktree substrate)")
	}
	ctx := context.Background()
	repos, err := dispatch.ResolveRepos(repoPath, cfg.Agent.Default.RetainedRepoPath, cfg.Agent.Default.WorkUnits)
	if err != nil {
		return workUnitResult{}, false, err
	}
	// One inventory per source repository: a unit in repo A and a unit in
	// repo B must not share a registry or a name-collision namespace.
	inventories := make(map[string]*dispatch.WorkUnitInventory)
	getInventory := func(repo string) (*dispatch.WorkUnitInventory, error) {
		if inv, ok := inventories[repo]; ok {
			return inv, nil
		}
		inv, err := dispatch.LoadWorkUnitInventory(repo)
		if err != nil {
			return nil, fmt.Errorf("load work unit inventory for %s: %w", repo, err)
		}
		if _, err := inv.Refresh(ctx); err != nil {
			return nil, fmt.Errorf("refresh work unit inventory for %s: %w", repo, err)
		}
		inventories[repo] = inv
		return inv, nil
	}
	manager := dispatch.NewWorkUnitManager()
	var created []struct {
		unit dispatch.WorkUnit
		inv  *dispatch.WorkUnitInventory
	}
	capable := true
	cleanup := func() {
		for _, entry := range created {
			_ = entry.inv.Remove(ctx, entry.unit.ID, true)
		}
		// The kernel cannot Discard a root scope (it has no parent), so drop
		// the binding instead: no reaper or supervision component will
		// protect those scopes, and the worktrees are gone.
		out = workUnitResult{}
	}
	for _, spec := range specs {
		sourceRepo, err := repos.RepoForUnit(spec)
		if err != nil {
			cleanup()
			return workUnitResult{}, false, err
		}
		inv, err := getInventory(sourceRepo)
		if err != nil {
			cleanup()
			return workUnitResult{}, false, err
		}
		unit, err := inv.Create(ctx, cfg.Agent.Default.WorkUnits.Root, spec.Name, cfg.Agent.Default.RetainedWorktreeBootstrap)
		if err != nil {
			cleanup()
			return workUnitResult{}, false, fmt.Errorf("create work unit: %w", err)
		}
		created = append(created, struct {
			unit dispatch.WorkUnit
			inv  *dispatch.WorkUnitInventory
		}{unit, inv})
		root, err := runner.CreateWorkUnitRootScope(mgr, unit.ID, unit.RootWorktree)
		if err != nil {
			cleanup()
			return workUnitResult{}, false, fmt.Errorf("create work unit root scope: %w", err)
		}
		proposals, warnings := dispatch.LoadProposalRegistry(unit.RootWorktree, mgr, root.ID(), sessionID, unit.ID)
		for _, warning := range warnings {
			slog.Warn("proposal rehydration", "work_unit", unit.ID, "warning", warning)
		}
		if err := manager.Register(unit.ID, root.ID(), proposals, nil); err != nil {
			cleanup()
			return workUnitResult{}, false, fmt.Errorf("register work unit: %w", err)
		}
		if err := manager.SetUnitInfo(unit.ID, unit); err != nil {
			cleanup()
			return workUnitResult{}, false, fmt.Errorf("record work unit info: %w", err)
		}
		if root.Sandbox() == nil {
			capable = false
		}
		if out.id == "" {
			out.id = unit.ID
			out.repoPath = unit.RootWorktree
			out.worktreeRoot = unit.WorktreeRoot
			out.rootScopeID = root.ID()
		}
		out.rootScopeIDs = append(out.rootScopeIDs, root.ID())
	}
	out.manager = manager
	return out, capable, nil
}

// worktreeRepoResolver maps recovered scopes to the repository their
// worktree was cut from. A work unit's root worktree W owns both its root
// scope and every nested proposal worktree; everything else falls back to
// the canonical repo.
func worktreeRepoResolver(repoPath string, units []dispatch.WorkUnit) recovery.WorktreeRepoResolver {
	return func(scopeID, path string) string {
		for _, u := range units {
			// Fork records carry the owner form; root recovery passes the
			// full kernel scope ID. Accept both so a work-unit root is
			// re-adopted onto W, not onto the canonical repo.
			if scopeID == u.ID || scopeID == "scope:"+u.ID {
				return u.RootWorktree
			}
			if path != "" && strings.HasPrefix(path, u.WorktreeRoot+string(filepath.Separator)) {
				return u.RootWorktree
			}
		}
		return repoPath
	}
}

// buildGoatherdInfra brings up the session's supervision infrastructure: the
// trace store, the recovered scope tree, the supervision bridge, the root
// scope, the accept seam's effect sink, the work-unit binding and the
// advisory-rules service. It returns the goatherd result the trace and scope
// tree live in, the supervision bridge built on top of it (the run registry
// and the advisory-rules service), and retainCapable: whether the root scope
// can actually capture workspace state, and therefore whether the retained
// lane can be live.
//
// The two results are returned, not written into a shared stage: buildLoopInfra
// assigns both before any later error return, so the caller's startup guard can
// close what was opened. Tracing degrades rather than fails, so there is no
// error return: a session without supervision is a supported session.
func buildGoatherdInfra(cfg *config.Config, opts SessionOptions, ws *workspaceStage, tr *toolRegistryStage, sessionID string) (goatherdResult, supervisionResult, bool) {
	var gh goatherdResult
	var sup supervisionResult
	// Goatherd infrastructure: session-shared trace store, effect bus,
	// and scope manager. Initialized before the task tool is built — the
	// session's root scope (goatherd-adoption plan D1) must exist when
	// the runner closure is constructed, since every sub-agent scope
	// forks from it and the supervisor's tree should mirror the dispatch
	// tree. The orchestrator and sub-agent pipelines share this store, so
	// this is the single initialization point for the scope_ops tool
	// and both trace middlewares.
	// retainCapable reports whether the root scope can actually capture
	// workspace state. CreateRootScope demotes an uncapturable directory
	// (e.g. not a git repo) to pure-causal — it still returns a root with
	// an ID, but with a nil sandbox, and a retained dispatch would then
	// fail at CaptureWorkspace. The retained lane is only live when both
	// the root exists and it has a sandbox.
	retainCapable := false
	// Tracing is integral: the session store always initializes. A
	// store-open failure is the runtime safety net, not a config switch —
	// warn and continue without a root scope.
	{
		backend, dsn := cfg.Agent.Default.TraceStore()
		traceCfg := tracestore.ConfigFrom(backend, dsn)
		store, bus, mgr, serr := initGoatherdInfrastructure(traceCfg, 0)
		if serr != nil {
			// A work unit cannot be provisioned without the scope manager,
			// so record the failure; buildLoopInfra turns it into a hard
			// error when a work unit was requested or enabled.
			gh.workUnit.err = serr
			slog.Warn("goatherd trace store unavailable, continuing without a root scope", "err", serr)
			if workUnitsRequested(cfg, opts) {
				slog.Warn("a work unit was requested but tracing is unavailable, so no isolated root worktree was created")
			}
		}
		// Scope recovery (adoption plan R1, decision D5): the trace is
		// the registry — rebuild the scope tree, checkpoints, and
		// sealed outputs from the durable records so a restarted
		// process remembers its supervision state. The recovered
		// manager replaces the fresh one. A recovery failure fails
		// loudly (half-adopted sandboxes are worse than none) by
		// disabling the ENTIRE tracing block below — root scope,
		// bridge, and supervisor all stay down rather than
		// half-running against a closed store.
		tracingReady := serr == nil
		if tracingReady {
			repoPath := cfg.Agent.Default.RetainedRepoPath
			if repoPath == "" {
				repoPath, _ = os.Getwd()
			}
			// adoptRoots: an isolated session keeps roots causal (D2) —
			// recovery must not attach a host git sandbox where creation
			// refused one.
			// Plan 07 H5: the kernel's scan stats ride the recovery —
			// the scan is O(history), and the cost stays visible long
			// before it matters.
			// Work units make repository ownership per-scope: a proposal
			// worktree cut from a root worktree W belongs to W, not to the
			// canonical repo. The inventory supplies that ancestry without
			// deriving ownership from a squatter's own .git file.
			var worktreeResolver recovery.WorktreeRepoResolver
			if units, ierr := loadWorkUnitsForRecovery(cfg, repoPath); ierr == nil {
				worktreeResolver = worktreeRepoResolver(repoPath, units)
			} else if workUnitsRequested(cfg, opts) {
				// A corrupt or unreadable inventory must not silently
				// re-bind recovered work-unit scopes onto the canonical
				// repo. Record the failure; a requested work unit makes
				// it fatal in buildLoopInfra.
				gh.workUnit.err = fmt.Errorf("work unit inventory unavailable for recovery: %w", ierr)
				slog.Warn("recovered work-unit scopes cannot be proven and may be left unadopted", "err", gh.workUnit.err)
			}
			var stats goatherd.RecoveryStats
			recovered, report, rerr := recovery.Recover(context.Background(), store, repoPath, ws.sessionSandbox == nil, &stats, worktreeResolver)
			if rerr != nil {
				if workUnitsRequested(cfg, opts) {
					gh.workUnit.err = fmt.Errorf("scope recovery failed: %w", rerr)
				}
				slog.Warn("goatherd tracing disabled: scope recovery failed", "err", rerr)
				store.Close(context.Background())
				tracingReady = false
			} else {
				mgr = recovered
				// Resumed scopes (yaah-95ri.7): recovery runs before this
				// process forks anything, so every ACTIVE scope it handed
				// back was re-admitted from the trace and has no loop
				// behind it. The set rides the stage to the two consumers
				// that must not mistake "the trace says active" for
				// "something is running": the dispatch cap (a trace full of
				// crashed dispatches must not refuse every new dispatch)
				// and the scope reaper (they are past grace from the
				// start).
				sup.resumedScopes = recovery.ResumedIDs(report.Resumed)
				printRecoveryReport(report)
				printRecoveryStats(&stats)
			}
		}
		if tracingReady {
			gh.scopeMgr = mgr
			// Session-owned copies for the clean-exit close (plan 07,
			// H2): the session's close() closes the infrastructure the
			// wiring created — see agentSession.traceStore. The manager
			// and store reach the tools and the runner by injection
			// (plan 07, H4), never through package globals.
			gh.traceStore, gh.traceBus = store, bus

			// Supervision bridge (adoption plan A2): scope IDs mapped
			// to running loops' steering channels. Session-owned and
			// injected into the task runner, the scope_ops tool, and
			// the session teardown — never a process global. The
			// runner registers each sub-agent dispatch; the root
			// registers against the session's own steering channel,
			// so an inject into the root steers the session itself.
			sup.runs = supervision.NewRegistry()
			// The intervention record sink (yaah-vaxv, design §4.10): every
			// record the arbiter or the rules engine makes is appended as a
			// yaah.supervision.intervention.v1 fact on the recorded scope's own
			// trace path, where that scope's other facts live. Installed here,
			// once, and independent of whether the rules engine or the supervise
			// tool came up — the trace half is not a property of either caller.
			// The envelope half needs no wiring: the runner drains the same log
			// when the supervised run settles.
			sup.runs.SetRecordSink(supervision.ScopeRecordSink(mgr))

			// Root scope (adoption plan D1): local mode shares the
			// in-place git sandbox — never destroyed, the kernel's
			// materializer contract; an isolated session keeps the
			// root pure-causal (the container is the substrate;
			// host-git capture would lie about the tree, isolation
			// plan D2). A failure leaves sub-agent scopes on the
			// legacy flat path rather than bricking tracing.
			if root, rerr := runner.CreateRootScope(mgr, sessionID, cfg.Agent.Default.RetainedRepoPath, ws.sessionSandbox != nil); rerr != nil {
				if errors.Is(rerr, runner.ErrRootTerminal) {
					// The explicit degraded mode (R2 review): the
					// resumed session's root already ended, so its
					// scope-tree supervision is over — sub-agent
					// scopes run flat and unsupervised for this
					// session. Name it; do not bury it in the
					// generic no-root warning.
					slog.Warn("sub-agent scopes run unsupervised (flat) for this session", "err", rerr)
				} else {
					slog.Warn("no goatherd root scope — sub-agent scopes fall back to flat creation", "err", rerr)
				}
			} else {
				gh.rootScopeID = root.ID()
				retainCapable = root.Sandbox() != nil

				// Late-bind the accept seam's effect sink, now that the
				// scope it records against exists. The root scope is the
				// FactAppender (it carries AppendFact and OwnerID), so an
				// accept records its workspace effects on the session's own
				// owner path rather than on a synthetic one.
				//
				// Attached only when a root scope was created: without one
				// there is no owner path to append to, and the tool's nil
				// sink makes recording a silent no-op instead of an error
				// on every accept.
				if tr.applyOutTool != nil {
					tr.applyOutTool.SetEffects(&tools.EffectSink{
						Appender: root,
						Bus:      bus,
						OpID:     gh.rootScopeID,
					})
				}

				// Same late binding for the toolbelt's mount fact
				// (yaah-6mi9.5): a mount appends yaah.tool.mounted.v1
				// on the session's own owner path. Nil sink without a
				// root scope makes recording a silent no-op — the
				// per-turn session.context records still carry the
				// effective belt as the diff trail.
				if tr.toolbeltTool != nil {
					tr.toolbeltTool.SetSink(&tools.MountSink{
						Appender: root,
						OpID:     gh.rootScopeID,
					})
				}
			}

			// Advisory rules engine (adoption plan B1): the kernel
			// supervisor watches the effect bus the trace store
			// publishes to, and a service drains its interventions
			// into the A2 bridge above — a rule firing becomes a
			// delivered steering message, recorded in the trace.
			// Constructed after the root scope so rule firings
			// against it can be dropped: the parent's own calls
			// already passed the approval middleware, and the exit
			// criterion is explicit — the parent session stays
			// untouched. The bus is otherwise inert (its first
			// consumer, per the adoption audit); disabled by config
			// only, since tracing is already the opt-in.
			// Work-unit root worktree (Phase 1): provisioned BEFORE the
			// supervisor service starts so its root can be registered as a
			// protected anchor without racing the drain loop.
			wuRoots := workUnitRootScopes(gh)
			// Use the same source as the recovery call above: the work-unit
			// inventory lives in the repo recovery re-adopted onto, not
			// necessarily in the session's cwd.
			wuRepoPath := cfg.Agent.Default.RetainedRepoPath
			if wuRepoPath == "" {
				wuRepoPath, _ = os.Getwd()
			}
			// Keep the prior error (a recovery-inventory failure): a successful
			// fresh provisioning must not clear it.
			prevErr := gh.workUnit.err
			bind, wuCapable, werr := attachWorkUnits(cfg, opts, mgr, wuRepoPath, ws.sessionSandbox != nil, sessionID)
			if werr != nil {
				// attachWorkUnits removed every unit it created and returned no
				// binding; record why, so a REQUESTED work unit fails the build.
				gh.workUnit = workUnitResult{err: werr}
				slog.Warn("work unit unavailable", "err", werr)
			} else {
				// A recovery-inventory error outranks a successful fresh
				// provisioning, so a REQUESTED work unit stays fatal.
				bind.err = prevErr
				gh.workUnit = bind
				if len(bind.rootScopeIDs) > 0 {
					wuRoots = supervision.NewRootScopes(bind.rootScopeIDs...)
					retainCapable = wuCapable
				}
			}

			supervisorCfg := cfg.Agent.Default.Supervisor
			rules := supervision.AdvisoryRules{
				DestructiveTool:         supervisorCfg.DestructiveRuleEnabled(),
				HighErrorRate:           supervisorCfg.HighErrorRateEnabled(),
				ErrorRateThreshold:      supervisorCfg.ErrorRateThreshold(),
				ErrorRateWindow:         supervisorCfg.ErrorRateWindow(),
				StuckDetection:          supervisorCfg.StuckDetectionEnabled(),
				StuckRepeatThreshold:    supervisorCfg.StuckRepeatThreshold(),
				ShellGuardAllowCommands: supervisorCfg.DestructiveGuardAllow(),
			}
			// The blocking shell guard (adoption plan B2) rides the
			// same service: the engine gate covers it, and its check
			// is the synchronous pre-dispatch seam the sub-agent
			// pipeline consults.
			guardEnabled := supervisorCfg.DestructiveGuardEnabled()
			if supervisorCfg.EngineEnabled() && (rules.Any() || guardEnabled) {
				// haltRoot is the B3 gate: a rule-driven halt of the session root
				// (the ctrl-C equivalent) dispatches only under the
				// supervisor.halt_root opt-in.
				sup.supervisorSvc = supervision.NewServiceWithRoots(mgr, bus, sup.runs, rules, guardEnabled, cfg.Agent.Default.HaltRootEnabled(), gh.rootScopeID, wuRoots)
				sup.supervisorSvc.Start("yaah-supervisor-" + sessionID)
			}
		}
	}

	return gh, sup, retainCapable
}

// dispatchPosture is what wireDispatchPosture produces: the workspace and spill
// directory a sub-agent dispatch runs with, the confinement policy it carries,
// the per-dispatch container worlds, and whether the retained lane is live.
type dispatchPosture struct {
	workspace    tools.Workspace
	spillDir     string
	network      confinement.NetworkPolicy
	worlds       *dispatch.DispatchWorlds
	retainedLane bool
}

// wireDispatchPosture resolves the world a dispatch would actually get: the
// sub-agent workspace and spill directory, the sub-agent egress posture (which
// starts the session's broker), the per-dispatch container worlds, the retained
// lane, and the session-level world status every UI renders.
//
// It returns the posture, the egress broker it started and the world status it
// derived alongside it. The egress broker is a startup resource: buildLoopInfra
// assigns it to the supervision result before checking the error, so the guard
// stops it on a failed startup and the session stops it on close. The broker is
// nil on every error return (wireSubAgentNetwork stops it before failing).
// workUnits is the session's work-unit manager, or nil when none was
// provisioned: the world status names the repositories the units were cut from.
func wireDispatchPosture(cfg *config.Config, opts SessionOptions, ws *workspaceStage, retainCapable bool, workUnits *dispatch.WorkUnitManager) (dispatchPosture, *egress.Broker, worldinfo.Status, error) {
	var posture dispatchPosture

	// Isolated session (plan §1.3, decision D2): sub-agents inherit the
	// session's one sandbox, so the DelegateTool gets the same sandbox
	// workspace the main registry runs on — a sub-agent's file tools and
	// shell dispatch inside the container, never on the host. Nil in
	// local mode, where the path validator route below applies instead.
	// Sub-agents also get no host spill dir: a truncation hint pointing
	// at a host file is unreadable through their sandboxed read tool,
	// so the loop falls back to the bare truncation marker instead.
	if ws.sessionSandbox == nil {
		posture.spillDir = engine.ToolSpillDir()
	} else {
		posture.workspace = ws.sessionSandbox.Workspace()
	}

	// Egress (Plan 7 Phase 3): agents.subagent.network selects the confined
	// dispatch's posture. "broker" needs a live broker, so one is started for the
	// session and its port pinned — the same object the guard above stops on a
	// failed startup and the session stops on close.
	network, broker, nerr := wireSubAgentNetwork(cfg.Agent.SubAgent)
	if nerr != nil {
		return posture, nil, worldinfo.Status{}, nerr
	}
	posture.network = network

	// Per-dispatch container worlds (yaah-ihfh.3, yaah-a7ks): a Linux host with
	// a container image can give a REPORT dispatch its own sibling container.
	// In a host session the sibling copies the host repository in; in a
	// container session it is seeded from the session container's captured
	// state. In a container session both report and proposal lanes use a
	// sibling; a host session keeps the host-settled GitDelta path.
	if runtime.GOOS == "linux" && cfg.Workspace.Containerd.Image != "" {
		posture.worlds = &dispatch.DispatchWorlds{
			Config: cfg.Workspace,
			Opener: tools.OpenContainerdWorkspaceSandbox,
			Deny:   ws.deny,
		}
		if ws.sessionSandbox != nil {
			posture.worlds.SessionSandbox = ws.sessionSandbox
		}
	}
	containerSession := posture.worlds != nil && posture.worlds.SessionSandbox != nil
	posture.retainedLane = retainedLaneActive(cfg.Agent.SubAgent.Mode, retainCapable, containerSession)

	// Session-level posture for every UI (TUI info pane, REPL banner, web
	// header, ACP _meta). One derivation shared with doctor, computed after
	// the containment switch so the sandbox flag is final: the surfaces must
	// describe the world a dispatch would actually get.
	var workUnitRepos []string
	if workUnits != nil {
		seenRepos := make(map[string]bool)
		for _, unit := range workUnits.List() {
			if unit.Unit.SourceRepo != "" && !seenRepos[unit.Unit.SourceRepo] {
				seenRepos[unit.Unit.SourceRepo] = true
				workUnitRepos = append(workUnitRepos, unit.Unit.SourceRepo)
			}
		}
		slices.Sort(workUnitRepos)
	}
	world := worldinfo.Derive(cfg, opts.WorkspaceRoot, ws.sessionSandbox != nil, workUnitRepos...)

	return posture, broker, world, nil
}

// sessionPathRoot is the prefix the delegate tool strips out of a dispatch
// brief: the session's own workspace root — the containment root when one is
// configured, the session cwd otherwise — returned ONLY when it is the top
// level of its own git repository.
//
// Two exclusions, both fail-closed, both returning "": the brief then passes
// through unchanged, which is the pre-rewrite behaviour and costs a dispatch at
// worst the refusal it always got.
//
//   - The root is not the repository top level. A child's file tools resolve
//     relative paths at its dispatch world root, which is that top level, so
//     stripping a root that is a repo SUBDIRECTORY would leave a path relative
//     to the wrong anchor — silently a different file in the child, which is
//     worse than a refusal.
//   - The session is isolated. It carries no host path validator —
//     buildContainment installs exactly one substrate, and the containerd lane
//     is the sandbox one — and the parent prints /workspace paths there, so a
//     host directory prefixes nothing in the brief.
func sessionPathRoot(ws *workspaceStage) string {
	if ws == nil || ws.pathValidator == nil {
		return ""
	}
	root := ws.pathValidator.WorkspaceRoot
	if root == "" {
		root = ws.cwd
	}
	if root == "" {
		return ""
	}
	top, err := dispatch.CanonicalRepoRoot(root)
	if err != nil {
		// Not a git worktree: the child's root is not this directory, so
		// there is nothing safe to strip.
		return ""
	}
	if canonical, err := cwdpath.Canonical(root); err != nil || canonical != top {
		return ""
	}
	return root
}

// buildDelegateTool constructs the delegate tool with the session's provider,
// supervision handles, workspace posture and sub-agent lane. It is not
// fallible: a store that would not open or a root scope that could not be
// created already disabled the pieces this tool would have carried. It returns
// the tool; the values it wires are read from the stage results it is given,
// and seam carries the late-bound headless host built after this tool.
func buildDelegateTool(cfg *config.Config, lc *sessionConfig, ws *workspaceStage, tr *toolRegistryStage, posture dispatchPosture, subs subAgentDefaults, sessionID string, tracker *tools.ConflictTracker, gh goatherdResult, sup supervisionResult, seam *headlessSeam) *tools.DelegateTool {
	// Diagnose the one supervisor posture that reads as a demand and enforces
	// nothing before the tool is built (yaah-ugtl review M3): require_reversible
	// set without an explicit enabled: true. Warned here because the two keys'
	// precedence lives in this file (supervisedDispatches); a warning, not an
	// error — see warnOnInertRequireReversible.
	warnOnInertRequireReversible(cfg)

	delegateOpts := runner.DelegateToolOpts{
		Provider:         lc.provider,
		ProviderName:     lc.providerName,
		Breaker:          engine.ProviderBreaker(),
		SystemPrompt:     engine.BuildSubAgentBasePrompt(ws.cwd, tr.db),
		ModelName:        lc.modelName,
		DB:               tr.db,
		SessionID:        sessionID,
		SubAgentProvider: subs.provider,
		SubAgentModel:    subs.model,
		SubCfg:           cfg.Agent.SubAgent,
		RoleNames:        ws.roleRegistry.Names(),
		OtelEnabled:      cfg.Observability.Otel.Enabled,
		OtelVerbose:      cfg.Observability.Otel.Verbose,
		Tracker:          tracker,
		EstimateFactor:   cfg.Agent.Default.EstimateFactor,
		SubContextWindow: subs.contextWindow,
		OutputLimit:      cfg.Agent.SubAgent.OutputLimit,
		ProviderMap:      cfg.Providers,
		Defaults:         cfg.Agent.Default,
		ToolSpillDir:     posture.spillDir,
		PathValidator:    ws.pathValidator,
		Workspace:        posture.workspace,
		WorkspaceRoot:    sessionPathRoot(ws),
		RootScopeID:      gh.rootScopeID,
		Runs:             sup.runs,
		ScopeManager:     gh.scopeMgr,
		ResumedScopes:    sup.resumedScopes,
		TraceStore:       pipeline.TraceSinkOf(gh.traceStore),
		// The read half of the same store (yaah-szyp): continue_from reseeds a
		// timed-out report dispatch's conversation, and the sink above can only
		// append. NewTraceTranscriptSource returns nil for a nil store, which
		// leaves continue_from refused rather than panicking.
		Transcripts: dispatch.NewTraceTranscriptSource(gh.traceStore),
		TraceProfile: func(ctx context.Context, sessionID string) string {
			return subagentTraceProfile(ctx, gh.traceStore, sessionID)
		},
		GuardCheck:            supervisorSvcGuardCheck(sup.supervisorSvc),
		ShellGuardDenyRec:     supervisorSvcShellAllowlistRec(sup.supervisorSvc),
		CaptureLost:           supervisorSvcCaptureLost(sup.supervisorSvc),
		ResolveProviderByName: engine.ResolveProviderByName,
		ResolveTaskRunner:     buildACPTaskRunnerResolver(cfg),

		// Retained lane (Plan 7 Phase 2): default on in local mode, where a
		// sub-agent's work comes back as a proposal. A container session builds
		// the runtime too, for report-lane sibling worlds; its proposal lane is
		// routed shared below because there is no host worktree to settle into.
		// agents.subagent.mode: shared remains the opt-out.
		SubNetwork: posture.network,
		Retain:     posture.retainedLane,

		// Supervised dispatch path (design §4.2, yaah-ugtl): with
		// supervision on, a lane routing would send to the shared workspace
		// is upgraded to the isolated report lane, a failed pre-run capture
		// fails the dispatch at start, and require_reversible refuses a
		// scope that cannot roll back.
		Supervised:           supervisedDispatches(cfg),
		RequireReversible:    requireReversibleDispatches(cfg),
		RetainedRepoPath:     cfg.Agent.Default.RetainedRepoPath,
		RetainedWorktreeRoot: cfg.Agent.Default.RetainedWorktreeRoot,
		RetainedBootstrap:    cfg.Agent.Default.RetainedWorktreeBootstrap,
		WorkUnitID:           gh.workUnit.id,
		WorkUnitRepoPath:     gh.workUnit.repoPath,
		WorkUnitWorktreeRoot: gh.workUnit.worktreeRoot,
		WorkUnitRootScopeID:  gh.workUnit.rootScopeID,
		WorkUnits:            gh.workUnit.manager,
		DispatchWorlds:       posture.worlds,

		// Host-side supervision (yaah-0nbb, design §4.8): a LATE-BINDING hook,
		// not the host itself — the host is built inside registerSubAgentTools,
		// which must run after this tool because it reads this tool's Retained
		// lane. A nil host on the seam is the answer for every policy but
		// headless, so the hook costs one nil check per dispatch and changes
		// nothing else.
		SuperviseRun: func(ctx context.Context, scopeID string) func() {
			host := seam.load()
			if host == nil {
				return nil
			}
			return host.RunHook(ctx, scopeID)
		},
	}
	// RoleRegistry is the session's own role registry (yaah-1000): the
	// delegate tool advertises, dispatches and describes the roles THIS
	// session can see from it, and its runner resolves role profiles from it.
	delegateOpts.RoleRegistry = ws.roleRegistry
	taskTool := runner.NewDelegateTool(delegateOpts)

	// RoleResolver provides a live role-name lookup so the delegate
	// tool sees roles created via the role tool without a restart.
	taskTool.RoleResolver = func() []string { return ws.roleRegistry.Names() }
	return taskTool
}

// startScopeReaper starts the session's scope reaper, the defense-in-depth
// sweep behind the fork-site teardowns and the dispatch cap. The reaper is a
// startup resource the guard closes: it is returned started, so buildLoopInfra
// assigns it to the supervision result the moment this returns.
func startScopeReaper(gh goatherdResult, sup supervisionResult, taskTool *tools.DelegateTool) *supervision.Reaper {
	// Scope reaper (yaah-95ri.4): sweeps active dispatch scopes that no
	// longer have a bridged run or a pending retained proposal past the
	// grace period. Defense in depth behind the fork-site teardowns and
	// the dispatch cap; started with the session, stopped in the session
	// close.
	reaper := supervision.NewReaper(gh.scopeMgr, sup.runs, gh.rootScopeID, 0)
	if len(gh.workUnit.rootScopeIDs) > 0 {
		reaper.ProtectRootScopes(gh.workUnit.rootScopeIDs...)
	}
	reaper.SetPendingSource(taskTool.LiveDispatchScopeIDs)
	// Resumed scopes (yaah-95ri.7): recovery re-admitted them from the
	// trace, nothing in this process runs under them, and their unbridged
	// clock predates the process — so the reaper's startup pass retires
	// them instead of granting a grace window that would leave the
	// dispatch cap holding dead work. Two exemptions survive the resumed
	// entry: a scope the pending source reports live (a rehydrated
	// proposal awaiting settlement), and a scope that carries a
	// re-adopted sandbox (yaah-dbik) — Discard destroys an owned sandbox,
	// and a worktree recovery just re-adopted is live work, not dead
	// weight.
	if len(sup.resumedScopes) > 0 {
		ids := make([]string, 0, len(sup.resumedScopes))
		for id := range sup.resumedScopes {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		reaper.SetResumed(ids)
	}
	reaper.Start()
	return reaper
}

// wireLaneRouting installs the live role-contract lane lookup on the delegate
// tool, so every dispatch is routed by the role's declared output contract and
// a role created mid-session routes immediately. Both lookups read the
// SESSION's own role registry (yaah-1000) — the process-wide default holds
// only the last-built session's roles, so reading it would misroute an earlier
// session's dispatches (a `output: report` role would take the proposal lane,
// and a mutating supervised dispatch would skip the isolated-world upgrade).
func wireLaneRouting(taskTool *tools.DelegateTool, roles *subagent.RoleRegistry) {
	// LaneForRole routes each dispatch by the role's declared output
	// contract (yaah-7yf): report roles get their text back with the
	// worktree torn down (or run shared when they cannot mutate), proposal
	// roles keep the sealed-delta flow. The registry lookup is live, so
	// roles created via the role tool route immediately too.
	taskTool.LaneForRole = func(role string) tools.DelegateLane {
		switch roles.DispatchLaneFor(subagent.SubAgentRole(role)) {
		case subagent.LaneRetainedReport:
			return tools.LaneReport
		case subagent.LaneShared:
			return tools.LaneShared
		default:
			return tools.LaneProposal
		}
	}
	// RoleMutatesWorkspace carries the same live-role fact the routing above
	// decides on. The supervised lane upgrade (design §4.2, yaah-ugtl) reads
	// it because a fork is only worth buying where a revert has something to
	// undo: a read-only supervised dispatch keeps the shared lane, and the
	// fresh reads that lane exists for.
	taskTool.RoleMutatesWorkspace = func(role string) bool {
		return roles.RoleMutatesWorkspace(subagent.SubAgentRole(role))
	}
}

// supervisedDispatches reports whether this session's dispatches run
// supervised. A thin hop over config's own resolution — the D5 precedence and
// its rationale live on SupervisorConfig.DispatchSupervised next to the other
// supervisor resolutions (EngineEnabled and friends), so the wiring cannot
// drift from them (review M-r5).
func supervisedDispatches(cfg *config.Config) bool {
	return cfg.Agent.Default.Supervisor.DispatchSupervised()
}

// requireReversibleDispatches reports whether supervisor.require_reversible
// is on for this session. Extracted from buildDelegateTool so the config hop
// itself is pinned by a test: the key gates two enforcement sites (the
// delegate tool's refuse logic and the runner start gate), and a wiring
// refactor that drops it must fail a test, not a measurement run.
func requireReversibleDispatches(cfg *config.Config) bool {
	return cfg.Agent.Default.Supervisor.RequireReversible
}

// requireReversibleWithoutSupervision reports the one combination that reads
// as an operator demand but enforces nothing (yaah-ugtl review M3):
// require_reversible is carried to the delegate tool and the runner
// unconditionally, but every reader of it is behind supervisedDispatch — the
// key only ever NARROWS a supervised dispatch, so with supervision disarmed it
// refuses nothing.
func requireReversibleWithoutSupervision(cfg *config.Config) bool {
	return requireReversibleDispatches(cfg) && !supervisedDispatches(cfg)
}

// warnOnInertRequireReversible diagnoses that combination at session start.
// A warning, not a refusal: a hard error would break existing configs over a
// key that is harmless, and the fix is one line the operator can make at
// leisure. It runs once per session build, which is once per session (a
// multi-session process warns per session, as every other startup advisory
// does).
func warnOnInertRequireReversible(cfg *config.Config) {
	if !requireReversibleWithoutSupervision(cfg) {
		return
	}
	slog.Warn("supervisor.require_reversible has no effect without an explicit supervisor.enabled: true",
		"key", "agents.default.supervisor.require_reversible",
		"reason", "the key only narrows a SUPERVISED dispatch, and supervised dispatch is armed only by an explicit supervisor.enabled: true (the advisory rules engine's default-on does not arm it)",
		"fix", "set agents.default.supervisor.enabled: true, or remove agents.default.supervisor.require_reversible")
}

// wireBackgroundJobs hands the job manager to the delegate tool, delivers
// completed background results as follow-up messages, and registers the
// delegate and sub-agent-job tools.
func wireBackgroundJobs(tr *toolRegistryStage, taskTool *tools.DelegateTool, rt loopRuntime) {
	// Hand the manager to the task tool so background:true dispatches go
	// through it instead of the broken inline goroutine.
	taskTool.BackgroundJobs = rt.backgroundJobs

	// Deliver completed background results as follow-up messages. This
	// is a BLOCKING send (guarded by the manager's Done channel) so
	// results are never dropped: a job whose result cannot be queued yet
	// blocks in its own goroutine until the next turn drains the channel
	// or the session closes.
	bgDone := rt.backgroundJobs.Done()
	rt.backgroundJobs.Deliver = func(job jobs.BackgroundJobStatus, result string, err error) {
		// A background dispatch's attempt is recorded when its job ends, not
		// when the accept is returned (yaah-dgkh): the accept is not an
		// attempt, and the foreground retry loop never sees this one. The fact
		// lands on the session's retained root scope, from the same completion
		// envelope the orchestrator receives.
		taskTool.Retained.RecordBackgroundAttempt(context.Background(), job, result, err)
		// One completion shape for every lane (yaah-was9.1): the background
		// result is delivered as the same envelope the foreground lanes
		// return, so the orchestrator never has to parse a prefixed-prose
		// follow-up out of model output.
		data, mErr := json.Marshal(dispatch.BackgroundCompletionEnvelope(job, result, err))
		if mErr != nil {
			data = []byte(fmt.Sprintf(`{"status":"error","dispatch_id":%q,"error":%q}`, job.ID, mErr.Error()))
		}
		// A session wake hook renders the same envelope and queues it through
		// deliverWake; sending it here too would deliver the completion twice.
		if rt.backgroundJobs.WakeHook() != nil {
			return
		}
		select {
		case rt.followupCh <- string(data):
		case <-bgDone:
		}
	}

	tr.reg.Register(taskTool)

	tr.reg.Register(&tools.SubAgentJobsTool{Jobs: rt.backgroundJobs})

	// workflow_run (workflow-in-session Scope B): the workflow executor on the
	// orchestrator's belt. Admitted at registration rather than named in the
	// func() Tool table — the tool lives in this package because
	// internal/workflow/host imports internal/tools, so a tool there that
	// reached the host would close an import cycle. It is registered
	// unconditionally: unlike the gated lanes it needs no store, sandbox or
	// scope tree, and a run it cannot complete reports why. It takes the
	// session's background job registry so background: true can start the run
	// as a job there (bead yaah-w0bd) — the same registry delegate's background
	// dispatches land in, so subagent_jobs manages both.
	tr.reg.Admit(toolcontract.ToolWorkflowRun)
	tr.reg.Register(&WorkflowRunTool{Jobs: rt.backgroundJobs})

	// workflow_list (workflow default-location feature): the discovery
	// companion to workflow_run. Same layering and registration shape — it
	// lives in this package beside workflow_run and reaches only the discover
	// leaf, so the agent can list specs before running one.
	tr.reg.Admit(toolcontract.ToolWorkflowList)
	tr.reg.Register(&WorkflowListTool{})
}

// registerWakeTools gates the wake pair to sessions that can service a
// wake (yaah-6mi9.2). A one-shot run is a single non-interactive turn:
// a watch armed in it has no later turn in this process to wake, and
// the recorded bench history shows zero wake calls — so the two
// schemas (~1.5K tokens of floor) bought a failed call at best. The
// gate is the memory-tool seams' pattern: refused-by-shape tools are
// named on the belt (an allowlist naming one is not a typo) and
// recorded in omittedTools (the prompt delta says "couldn't", not
// "didn't"). Long-lived sessions — REPL, TUI, web, ACP — keep full
// function: ACP has no idle turn of its own, but its Start re-arms durable
// watches and delivers fires as follow-ups and client notifications, so a
// wake there is serviceable.
func registerWakeTools(rt loopRuntime, tr *toolRegistryStage, oneShot bool) {
	if oneShot {
		tr.belt.Know("wait_for", "watch")
		tr.omittedTools = append(tr.omittedTools, "wait_for", "watch")
		return
	}
	// Event-driven waiting: wait_for blocks inside the turn; watch arms a
	// predicate that outlives it and delivers a wake follow-up on fire.
	tr.reg.Register(&tools.WaitForTool{Manager: rt.wakeMgr})
	tr.reg.Register(&tools.WatchTool{Manager: rt.wakeMgr})
}

// proposalResidueScan builds the proposal tool's READ-ONLY `residue` action.
// The listing MUST scan the same repository the residue ledger is written
// under — retained_repo_path, resolved here through retainedRepoPath exactly as
// `yaah janitor scan`, `yaah janitor run`, and session deletion (the ledger
// writer) resolve it — NOT the tool's runtime.RepoPath. In a work-unit session
// runtime.RepoPath is the FIRST work unit's root worktree (runner.NewDelegateTool
// overrides RetainedRepoPath with WorkUnitRepoPath), so scanning it would miss
// the deleted-session entries the ledger records under retained_repo_path and
// report only one unit's artifacts while describing the listing as the session
// repository. The repoPath argument the tool passes is therefore deliberately
// ignored: writer and reader agree on the configured repo (yaah-8esy PR-B
// review MEDIUM).
//
// The listing is ALSO scoped to the calling session's trace owners (yaah-8esy
// PR-B review MEDIUM, session isolation): in a shared-trace multi-session
// backend a model must not read another LIVE session's worktree paths, scope
// ids or proposal ids. Deleted-session residue and repo-level proposal
// artifacts are not another live session's private state and stay reported;
// see janitor.ScanOptions.Owners for the exact boundary.
func proposalResidueScan(cfg *config.Config, store *kerneltrace.SQLiteTraceStore, sweep janitor.SweepOptions, sessionID string, db *memory.DB) func(ctx context.Context, repoPath string, offset, limit int) (json.RawMessage, error) {
	repoPath := retainedRepoPath(cfg)
	// The owners set is resolved lazily at call time: sub-agent owners are
	// recorded as dispatches run, so a set computed once at wiring would miss
	// the children spawned later in the session.
	return func(ctx context.Context, _ string, offset, limit int) (json.RawMessage, error) {
		owners := sessionOwnerSet(sessionID, db)
		return janitor.ResidueJSON(ctx, janitor.ScanOptions{
			Store: store, RepoPath: repoPath, Sweep: sweep, Owners: owners,
		}, offset, limit)
	}
}

// sessionOwnerSet returns the trace owners a calling session may see residue
// for: the session id itself (the main agent's trace owner) plus every
// sub-agent owner recorded for it. A nil db or empty session id yields an
// empty-but-non-nil set, so the listing is scoped to nothing the caller cannot
// prove it owns rather than falling back to the repo-wide view.
func sessionOwnerSet(sessionID string, db *memory.DB) map[string]bool {
	owners := map[string]bool{}
	if sessionID != "" {
		owners[sessionID] = true
	}
	if db != nil && sessionID != "" {
		if subs, err := db.TraceOwnersForSession(sessionID); err == nil {
			for _, o := range subs {
				owners[o] = true
			}
		}
	}
	return owners
}

// registerSubAgentTools registers the tools that ride the infrastructure above:
// the scope_ops and proposal tools when supervision came up, and
// list_sub_agents. A tool whose infrastructure stayed down is named on the belt
// instead, so an allowlist mentioning it is not reported as a typo. It returns
// the headless supervision host it built (nil under every other policy), which
// buildLoopInfra publishes to the delegate tool's late-binding seam.
func registerSubAgentTools(cfg *config.Config, tr *toolRegistryStage, sessionID string, gh goatherdResult, sup supervisionResult) *supervision.HeadlessHost {
	// Goatherd-dependent tool surface: the scope_ops and proposal tools
	// register only when the infrastructure above came up. The snapshot source
	// is hoisted OUT of the guard because the headless registration below runs
	// in both branches: a degraded session under policy: headless must reach
	// registerHeadlessSupervisor's own loud warning rather than silently get
	// no loop (PR #417 review finding 6).
	var snapSrc *supervision.Snapshotter
	if gh.scopeMgr != nil {
		// Effect-stream snapshot (yaah-1050.1.1): a read-only join of this
		// session's run registry with the tool facts each agent already
		// wrote. The reader is the session's OWN open store — the handle
		// the runner appends through — so a poll opens no second handle
		// and cannot conjure a store at the default path. Left nil when
		// either half is missing: the tool then reports the snapshot as
		// unavailable instead of inventing agents.
		if sup.runs != nil && gh.traceStore != nil {
			snapSrc = &supervision.Snapshotter{Runs: sup.runs, Store: gh.traceStore}
		}

		// ScopeOps tool for sub-agent supervision (list_scopes/inject/halt/redirect/status/snapshot).
		tr.reg.Register(&tools.ScopeOpsTool{
			TraceDir:    cfg.Agent.Default.TracePath(),
			RootScopeID: gh.rootScopeID,
			// Work-unit roots are anchors too: halt/redirect/revert must
			// refuse them exactly as they refuse the session root.
			RootScopeIDs: workUnitRootScopes(gh).IDs(),
			ScopeManager: gh.scopeMgr,
			Runs:         sup.runs,
			Snapshot:     snapSrc,
			// Svc carries the session's advisory rules service so
			// status can list rule firings (adoption plan B4); nil
			// when the supervisor stanza is not live.
			Svc: sup.supervisorSvc,
			// supervisor.halt_root (adoption plan A3): root halt maps to
			// cancelling the session's current run — a big hammer that
			// needs the explicit opt-in, off by default. HaltRootEnabled
			// resolves the stanza over the legacy flat key.
			HaltRoot: cfg.Agent.Default.HaltRootEnabled(),
		})

		// supervise (yaah-fy28, design §4.7): agent mode's tick surface —
		// registered and belt-admitted only under supervisor.policy: agent,
		// so an unconfigured session's tool surface is unchanged.
		registerSuperviseTool(gh, sup, cfg, tr, snapSrc)

		// Proposal tool (Plan 7 Phase 2): settles the sealed proposals the
		// retained lane produces. Registered only when that lane is live — a
		// shared lane or an isolated session produces none. The root-scope
		// check is a runtime guard, not a config gate: the store can fail to
		// open and the root scope can fail to be created independently of
		// the lane, and startRetainedRun refuses without a root scope.
		// taskTool.Retained is the single source of truth for "the retained
		// lane is live": it is non-nil only when the lane is enabled, the
		// scope manager initialized, and the root scope can capture. Gating
		// both the tool and the prompt on it keeps the advertised settlement
		// flow exactly in step with the registered capability.
		if sup.taskTool.Retained != nil || gh.workUnit.manager != nil {
			// The orchestrator is the gate: it reads the proposal's diff and
			// settles it. There is no reviewer dispatch — the judgement lives on
			// this side of the boundary, as it does in goatherd's `gate(task,
			// predicate)`, so no verdict protocol or review round exists.
			//
			// One registry per session (yaah-yox): runner.NewDelegateTool
			// creates it with the retained runtime, and the dispatch records
			// a sealed proposal into it while the proposal tool settles it
			// back out. Passing that same registry here keeps the two halves
			// on one session, so under `web`/`acp-serve` a session can
			// neither see nor settle another session's proposals.
			// Pass the runtime too: continue/fork re-run a proposal through
			// the same session runner the dispatch used.
			var defaultProposals *dispatch.ProposalRegistry
			if sup.taskTool.Retained != nil {
				defaultProposals = sup.taskTool.Retained.Proposals
			}
			// The read-only `residue` action runs the same classifier `yaah
			// janitor scan` runs, with the same age-aware reconciliation, so
			// what it calls reclaimable-now is exactly what `yaah janitor run`
			// would act on. A malformed age config leaves it unwired: the
			// action then refuses with its own message and `yaah janitor`
			// reports the config error loudly (yaah-8esy PR-B).
			var residueScan func(ctx context.Context, repoPath string, offset, limit int) (json.RawMessage, error)
			if sweep, serr := janitorSweepOptions(cfg, false); serr != nil {
				slog.Warn("proposal residue action unavailable: janitor sweep options invalid", "err", serr)
			} else {
				residueScan = proposalResidueScan(cfg, gh.traceStore, sweep, sessionID, tr.db)
			}
			tr.reg.Register(&dispatch.ProposalTool{
				Proposals:   defaultProposals,
				Runtime:     sup.taskTool.Retained,
				WorkUnits:   gh.workUnit.manager,
				ResidueScan: residueScan,
			})
			// The review panel as a single in-session tool (yaah-waxn.9):
			// a configurable number of independent passes (3 or 5, from
			// review.passes_per_round) over a sealed proposal, folded through
			// the meta-reviewer, review_clear applied before anything
			// returns. Report-only: it settles nothing.
			//
			// Diff resolution is nil-safe and work-unit aware (Robin r1 on
			// #684): the session registry is consulted first, then every
			// work unit via FindProposal, so unit-sealed proposals are
			// reviewable too and a retained-less session never dereferences
			// a nil runtime here.
			// Admit widens the session's belt at the registration site (the
			// supervise pattern, yaah-vmaz): the retained lane is itself the
			// opt-in, and the tool reviews exactly the proposals this lane
			// seals. Without the Admit the registration was invisible — the
			// curated default does not name review_panel, so default-config
			// retained sessions never saw the schema. Adding it to
			// defaultOrchestratorBelt instead would raise the per-call floor
			// for every orchestrator session, including ones that seal no
			// proposals; the gate already bounds it to the lane.
			tr.reg.Admit("review_panel")
			tr.reg.Register(&tools.ReviewPanelTool{
				Runner:         sup.taskTool.Runner,
				MaxConcurrent:  cfg.Agent.SubAgent.MaxConcurrency,
				PassesPerRound: cfg.Review.PassesPerRound,
				Diff: func(id string) (string, []string, error) {
					if sup.taskTool.Retained != nil && sup.taskTool.Retained.Proposals.Has(id) {
						return sup.taskTool.Retained.Proposals.ReviewDiff(id)
					}
					if gh.workUnit.manager != nil {
						if unit, err := gh.workUnit.manager.FindProposal(id); err == nil {
							return unit.Proposals.ReviewDiff(id)
						}
					}
					if sup.taskTool.Retained != nil {
						return sup.taskTool.Retained.Proposals.ReviewDiff(id)
					}
					return "", nil, fmt.Errorf("review_panel: no proposal registry is configured for this session")
				},
			})
		} else {
			tr.belt.Know("proposal", "review_panel")
		}
	} else {
		tr.belt.Know("scope_ops", "supervise")

	}

	// headless (yaah-0nbb, design §4.8): the host-driven measurement loop. It
	// registers NO tool (the two modes are exclusive by the policy key), and
	// the delegate hook installed above picks it up through the seam
	// buildLoopInfra publishes this return value to.
	// Called in BOTH branches of the guard: the function's own nil-input
	// warning is the only signal a degraded session under policy: headless
	// gets, and a call gated behind gh.scopeMgr would never reach it — a
	// configured measurement loop that silently never runs is the exact
	// failure the warning exists to prevent (PR #417 review finding 6).
	headless := registerHeadlessSupervisor(cfg, snapSrc, gh, sup)

	tr.reg.Register(&tools.ListSubAgentsTool{
		Delegatable: tr.roleRegistry.DelegatableRole,
		Lister: func() []tools.SubAgentInfo {
			r := tr.roleRegistry
			if r == nil {
				return nil
			}
			defs := r.List()
			infos := make([]tools.SubAgentInfo, 0, len(defs))
			for name, def := range defs {
				desc := def.Description
				if desc == "" {
					desc = def.Body
					if idx := strings.IndexByte(desc, '\n'); idx >= 0 {
						desc = desc[:idx]
					}
				}

				// Effective budget for a dispatch without per-call
				// overrides — resolved exactly like makeTaskRunner
				// resolves it, so the orchestrator sees real budgets
				// instead of guessing (subagent-turn-budget-floors §4.7).
				rc := cfg.Agent.SubAgent.Roles[string(name)]
				res := budget.Resolve(budget.Spec{
					RoleMaxIterations: def.MaxLoopCycles,
					RoleMinIterations: def.MinLoopCycles,
					RoleMaxTurns:      def.MaxToolTurns,
					RoleMinTurns:      def.MinToolTurns,
					CfgMaxIterations:  rc.MaxLoopCycles,
					CfgMinIterations:  rc.MinLoopCycles,
					CfgMaxTurns:       rc.MaxToolTurns,
					CfgMinTurns:       rc.MinToolTurns,
					DefaultTurns:      cfg.Agent.SubAgent.DefaultMaxToolTurns,
					DefaultMinTurns:   cfg.Agent.SubAgent.DefaultMinToolTurns,
					HardCeiling:       budget.SchemaMaxIterations,
				})

				infos = append(infos, tools.SubAgentInfo{
					Role:        string(name),
					DisplayName: def.DisplayName,
					Specialty:   def.Specialty,
					Contract: tools.SubAgentContract{
						Heading: def.Contract.Heading,
						Fields:  runner.ConvertContractFields(def.Contract.Fields),
					},
					Description: desc,
					Tools:       def.Tools,

					Iterations:    res.Iterations,
					Turns:         res.Turns,
					MinIterations: budget.FirstPositive(rc.MinLoopCycles, def.MinLoopCycles),
					MinTurns:      budget.FirstPositive(rc.MinToolTurns, def.MinToolTurns, cfg.Agent.SubAgent.DefaultMinToolTurns),
				})
			}
			return infos
		},
	})
	return headless
}

// assemble seals the registry against the workspace, finishes the prompts,
// records the session, and builds the agentSession. It owns the last fallible
// step of a session build — the SetWorkspace gate — so every error it can
// return is a startup failure the caller's guards must release. It sequences
// the concern split (yaah-mp04) rather than performing it: isolated-workspace
// enforcement, prompt assembly, the D4 session-record write, the embedding
// backfill launch, session construction, and hook wiring (wiring_assemble.go).
// The ordering is a contract — the D4 write must follow the SetWorkspace gate,
// and the backfill must launch only after the last fallible step — so it stays
// visible here rather than hidden inside any one concern.
func assemble(lc *sessionConfig, opts SessionOptions, ws *workspaceStage, tr *toolRegistryStage, mcps *mcpSkillsStage, loop *loopInfra) (*agentSession, error) {
	if err := enforceIsolatedWorkspace(ws, tr); err != nil {
		return nil, err
	}
	// The belt's refusal log is complete now: every tool the session was
	// configured to have but does not. It feeds both the prompt (the model
	// is told which are missing) and the session record (D4).
	beltRemoved := tr.belt.Refused()
	bare := loop.transcript.mainPrompt
	mainPrompt := appendToolGuidance(opts, ws, tr, mcps, loop, beltRemoved)
	// Retain everything appendToolGuidance appended so a mid-session
	// persona switch can rebind the prompt body without losing the
	// tool-guidance blocks (delegate/retained/belt/isolated/one-shot).
	guidance := ""
	if len(mainPrompt) > len(bare) {
		guidance = mainPrompt[len(bare):]
	}
	// A session that STARTS under a narrowed persona needs the note a switch
	// appends (engine.PersonaBeltNote): the guidance names only the configured
	// belt's removals, while the persona's allowlist is applied at the
	// per-run seam, so without it the construction-time prompt would keep
	// advertising the tools that seam withholds. It sits BEFORE the guidance
	// — the order rebuildPromptsLocked uses — so the retained suffix stays a
	// faithful tail of the prompt.
	if note := engine.PersonaBeltNote(lc.persona.Persona); note != "" {
		mainPrompt = bare + note + guidance
	}
	recordSessionWorkspace(lc, tr, mcps, loop.transcript.sessionID, beltRemoved)
	launchEmbeddingBackfill(tr)
	sess := newSessionFromStages(lc, opts, ws, tr, mcps, loop, mainPrompt, guidance)
	bindToolbeltLiveAdmits(sess, tr)
	wireSessionHooks(lc, opts, ws, loop, sess)
	return sess, nil
}
