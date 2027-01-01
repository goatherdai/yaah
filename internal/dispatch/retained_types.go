package dispatch

import (
	"context"

	"github.com/goatherdai/yaah/internal/tools/substrate"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/subagent"
)

// RetainedRuntime carries the wiring a retained dispatch needs. It is injected
// by the composition root.
type RetainedRuntime struct {
	// Runner is the sub-agent execution closure (the same one delegate
	// uses). Required.
	Runner jobs.TaskRunner
	// RepoPath is the git repository the worktree is cut from. With a work
	// unit bound, this is the unit's root worktree, not the process cwd.
	RepoPath string
	// WorkUnitID, when non-empty, identifies the work-unit root this runtime
	// is bound to. It is consumed by world resolution to refuse container
	// worlds, which cannot seed from a linked worktree.
	WorkUnitID string
	// ScopeManager is the session's scope registry. Required: a retained run
	// forks an isolated scope through it.
	ScopeManager *goatherd.ScopeManager
	// RootScopeID is the session's root scope — the fork parent, and the merge
	// target a settlement applies to. Required.
	RootScopeID string
	// SessionID is the durable session identity. Container proposals persist
	// it so a resumed session can rehydrate its own artifacts without another
	// session in the same repository claiming them.
	SessionID string
	// WorktreeRoot is the parent directory for retained worktrees. Empty
	// defaults to ".yaah/goatherd-worktrees" inside the repository working
	// tree (project-local).
	WorktreeRoot string
	// WorktreeBootstrap runs inside each worktree after creation, for repos
	// whose build needs gitignored artifacts.
	WorktreeBootstrap string
	// Proposals is the session's registry of open proposals: the dispatch
	// records a sealed proposal here and the proposal tool settles it from
	// here. Required when the retained lane is live: runner.NewDelegateTool
	// creates one per session at construction (yaah-yox), so isolation is a
	// property of building the runtime rather than of a later wiring step.
	Proposals *ProposalRegistry

	// Transcripts reads a durable attempt transcript back by fact id, which is
	// what a continue_from dispatch reseeds from (yaah-szyp). The kernel's
	// ScopeManager can WRITE one and exposes no reader, so the host supplies the
	// store-level reader; nil refuses continue_from with its own message rather
	// than falling back to a sidecar.
	Transcripts TranscriptSource

	// RoleRegistry is the SESSION's role registry (yaah-1000): the dispatch
	// path resolves a role's own properties (today the continue_from output
	// contract) from it instead of the process-wide default registry, so a
	// role defined in one project can never leak into another session's
	// dispatch. Nil resolves the zero profile, which refuses continue_from.
	RoleRegistry *subagent.RoleRegistry

	// MaxDispatchScopes caps concurrently ACTIVE dispatch scopes (0 =
	// jobs.DefaultMaxDispatchScopes). A container or worktree fork refused
	// at the cap fails fast with jobs.ErrScopeExhausted instead of
	// provisioning into a saturated scope tree (yaah-95ri.4).
	MaxDispatchScopes int

	// ResumedScopes is the scope-ID set startup recovery re-admitted from
	// the trace (yaah-95ri.7). Those scopes hold no loop and provision no
	// world in this process, so the dispatch cap must not count them —
	// dead work from a crashed run must never refuse a live dispatch. Nil
	// means none.
	ResumedScopes map[string]bool

	// inFlight tracks container/worktree dispatch scopes between fork and
	// teardown/seal. The scope reaper's live-set includes them: an
	// in-flight dispatch may legitimately run longer than the reaper's
	// grace period, and its scope is never bridged in the Registry
	// (yaah-95ri.6). It lives behind a pointer because RetainedRuntime is
	// passed by value throughout the dispatch paths — every copy must
	// share the same live set, and a mutex field would both break that
	// convention and trip go vet's lock copying. Entries are keyed in
	// kernel ID form ("scope:<id>") — the form scope.ID() reports and the
	// form the reaper compares against — so Begin and End always meet.
	inFlight *inFlightScopes

	// World is the configured dispatch world (agents.subagent.world:
	// auto | worktree | container). Empty means auto. WorldForRole supplies a
	// per-role override; nil means no override.
	World        string
	WorldForRole func(role string) string

	// Containment and Network are the configured authority axes for a
	// confined dispatch. They participate in world resolution because a
	// fallback is legal only when it can still enforce them. NetworkHosts is
	// the broker allowlist and matters only with Network "broker".
	Containment  string
	Network      string
	NetworkHosts []string

	// Grants is the configured dispatch grant set; GrantsForRole supplies a
	// per-role override. They participate in world resolution because an
	// advisory world cannot enforce a restrictive set.
	Grants        []config.GrantConfig
	GrantsForRole func(role string) []config.GrantConfig

	// Retry is the configured dispatch-boundary retry policy (yaah-dgkh); the
	// zero value is one attempt, i.e. no retry. RetryForRole supplies a per-role
	// override — ok reports that the role declares one, because an override is
	// the whole policy for that role rather than a field-by-field merge.
	Retry        config.RetryConfig
	RetryForRole func(role string) (config.RetryConfig, bool)

	// ContainerWorlds reports whether this session can attempt a per-dispatch
	// container world (yaah-ihfh.3). It is true only in a host session whose
	// config names a container image; a session that offers no container world
	// degrades silently to the worktree, while an explicitly requested
	// container fails closed.
	ContainerWorlds bool

	// DispatchWorlds is the setup a per-dispatch container needs: the same
	// workspace.containerd stanza the session container uses, the backend
	// opener, and the resolved copy-in deny list. Nil when this session cannot
	// offer one, in which case a report dispatch runs in the worktree world.
	DispatchWorlds *DispatchWorlds

	// sealOutput overrides the seal call in tests. Production leaves it nil
	// and seals through ScopeManager.Seal.
	sealOutput func(ctx context.Context, scopeID string, opts ...goatherd.SealOptions) (*goatherd.RetainedOutput, error)
}

// DispatchWorlds carries what a per-dispatch container world needs. The
// composition root builds it from the session's workspace config, so the
// dispatch container and the session container share one image contract and one
// set of connection settings rather than drifting apart.
type DispatchWorlds struct {
	// Config is the workspace stanza (image, namespace, address, snapshotter,
	// fifo_dir, root).
	Config config.WorkspaceConfig
	// Opener constructs the sandbox. Wiring passes
	// OpenContainerdWorkspaceSandbox; tests pass a fake, so no test needs a
	// containerd daemon.
	Opener substrate.SandboxOpener
	// Deny is agents.default.workspace_deny_patterns with its defaults
	// already resolved. It is passed through rather than recomputed: the two
	// substrates must copy the same files in, or a secret readable in one
	// world would be absent from the other.
	Deny []string
	// SessionSandbox is the container session's own sandbox when this dispatch
	// setup belongs to a container session. Its current state seeds each
	// sibling container; a nil value means the host tree is the source (the
	// local-session lane).
	SessionSandbox *substrate.SessionSandbox
}
