// Package tools implements the built-in tools yaah exposes to the
// model. Each tool implements the Tool interface so the agent loop
// can dispatch uniformly whether a tool is built-in or comes from an
// MCP server.
//
// # Adding a new tool
//
// A tool is a struct that implements the four-method Tool interface.
// Tools that need runtime wiring (database handles, process managers)
// are registered at startup in cmd/yaah/wiring.go; tools with no
// dependencies are registered here via the leafTools map.
//
// The canonical form for a simple leaf tool:
//
//	type MyTool struct{}
//
//	func (t *MyTool) Name() string        { return "mytool" }
//	func (t *MyTool) Description() string { return "Does something useful." }
//	func (t *MyTool) Schema() json.RawMessage {
//	    return json.RawMessage(`{"type":"object","properties":{"x":{"type":"string"}},"required":["x"]}`)
//	}
//	func (t *MyTool) Execute(ctx context.Context, args string) (string, error) {
//	    var params struct{ X string `json:"x"` }
//	    if err := json.Unmarshal([]byte(args), &params); err != nil {
//	        return "", fmt.Errorf("mytool: invalid arguments: %w", err)
//	    }
//	    // ... do work ...
//	    return result, nil
//	}
//
// To make a tool require user approval, implement DangerClassifier:
//
//	func (t *MyTool) IsDangerous(argsJSON string) bool { return true }
//
// For argument-level classification (e.g. read vs write actions):
//
//	func (t *MyTool) IsDangerous(argsJSON string) bool {
//	    var params struct{ Action string `json:"action"` }
//	    json.Unmarshal([]byte(argsJSON), &params)
//	    return params.Action == "write"
//	}
//
// Then add the tool to the leafTools map (for zero-dependency tools)
// or register it at runtime in cmd/yaah/wiring.go (for tools needing wiring).
//
// For a tool that needs runtime wiring (e.g. a database handle):
//
//	type MyWiredTool struct{ DB *sql.DB }
//
//	func (t *MyWiredTool) Name() string        { return "mywired" }
//	func (t *MyWiredTool) Description() string  { return "Does something with the database." }
//	func (t *MyWiredTool) Schema() json.RawMessage { ... }
//	func (t *MyWiredTool) Execute(ctx context.Context, args string) (string, error) { ... }
//
// Then in cmd/yaah/wiring.go, after creating the database:
//
//	toolReg.Register(&MyWiredTool{DB: db})
//
// No leafTools entry is needed — the runtime-wired instance replaces
// the default one. Existing examples: MemorySearchTool, BackgroundProcessTool,
// TodoWriteTool, SkillTool, DelegateTool.
//
// # Result honesty
//
// A nil error from Execute means the operation succeeded. Never report a
// failure as prose inside a successful result: a partially applied operation
// returns a non-nil error. Multi-step tools accumulate successes and failures
// with multiResult (result.go), which renders every failure first, never
// truncates failure detail, and returns a non-nil error when any step failed.
// Truncation caps live in result.go and nowhere else; the agent loop's outer
// cap may cut success detail, but error payloads are passed through intact.
package tools

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/toolcontract"
)

// ToolTimeoutError is returned when a tool's context deadline expires before
// the tool completes. Use errors.Is with a zero value to match:
//
//	errors.Is(err, ToolTimeoutError{})
type ToolTimeoutError struct {
	Tool    string
	Timeout string
	// MaxSeconds is the tool's upper bound for an explicit timeout. When it is
	// set, Error names the cap: below it the message offers the override, and
	// at it the message states the cap without inviting an impossible retry.
	MaxSeconds int
	// AtCap reports that the resolved timeout is at or above MaxSeconds, so there is no retry headroom.
	AtCap bool
}

func (e ToolTimeoutError) Error() string {
	msg := fmt.Sprintf("%s: timed out after %s", e.Tool, e.Timeout)
	switch {
	case e.MaxSeconds > 0 && e.AtCap:
		msg += fmt.Sprintf(" (max %d seconds)", e.MaxSeconds)
	case e.MaxSeconds > 0:
		msg += fmt.Sprintf("; retry with timeout=<seconds> to extend (max %d)", e.MaxSeconds)
	}
	return msg
}

func (e ToolTimeoutError) Is(target error) bool {
	_, ok := target.(ToolTimeoutError)
	return ok
}

// ToolNotFoundError is returned when a tool name is not registered. Use
// errors.Is with a zero value to match:
//
//	errors.Is(err, ToolNotFoundError{})
type ToolNotFoundError struct {
	Name string
}

func (e ToolNotFoundError) Error() string {
	return fmt.Sprintf("unknown tool: %s", e.Name)
}

func (e ToolNotFoundError) Is(target error) bool {
	_, ok := target.(ToolNotFoundError)
	return ok
}

// ToolNotMountedError is the instructive refusal for a direct call to a
// mountable family's member that this session has not mounted
// (yaah-6mi9.5). The stub block taught the model the name, so the
// unknown-tool refusal would waste that recognition: this error names
// the one-turn recovery instead. It still matches
// errors.Is(err, ToolNotFoundError{}) — the name is unregistered,
// and consumers that branch on the sentinel keep working; only the
// message changed, and it changed for the model reading it.
type ToolNotMountedError struct {
	Name   string
	Family string
}

func (e ToolNotMountedError) Error() string {
	return fmt.Sprintf("not mounted: %s is in the %s family — mount it with the toolbelt tool (action: mount, family: %s), or use toolbelt action: list for the family catalog", e.Name, e.Family, e.Family)
}

func (e ToolNotMountedError) Is(target error) bool {
	if _, ok := target.(ToolNotMountedError); ok {
		return true
	}
	_, ok := target.(ToolNotFoundError)
	return ok
}

// Tool is the interface that all tools (built-in and MCP) must satisfy.
// The contract lives in internal/toolcontract so the engine can name the
// same type without importing this package.
type Tool = toolcontract.Tool

// DangerClassifier is an optional interface that tools implement to provide
// argument-level danger classification. When a tool implements this,
// IsDangerous(argsJSON) is called to decide whether the specific action
// requires user approval. Tools that are never dangerous simply don't
// implement this interface.
type DangerClassifier = toolcontract.DangerClassifier

// CommandAssessor is the optional shell-command assessment contract shared
// with authorization. CommandAssessment is its neutral verdict type.
type CommandAssessor = toolcontract.CommandAssessor
type CommandAssessment = toolcontract.CommandAssessment
type CommandAssessmentProvider = toolcontract.CommandAssessmentProvider

// ResourceExtractor declares a call's permission-rule resource without making
// the leaf permissions package import the tool implementation.
type ResourceExtractor = toolcontract.ResourceExtractor
type ResourceExtractorProvider = toolcontract.ResourceExtractorProvider

// --- Tool Registry ---

// Registry holds all available tools and dispatches by name.
type Registry struct {
	tools map[string]Tool
	// generation increments on every Register so consumers (e.g. the agent
	// loop's tool-definition cache) can detect mutations cheaply without
	// re-reading the full tool set each turn.
	generation int

	// pathValidator is the workspace-containment gate shared by all
	// file-accessing tools.  Set via SetPathValidator before tool
	// execution begins.  When nil, tools fall back to legacy path
	// resolution (~ expansion + Clean) for backward compatibility.
	pathValidator *PathValidator

	// workspace is where tools read, write, and run commands. It is derived
	// from pathValidator when only that is set, so migrated tools behave exactly
	// as they did before workspaces existed. SetWorkspace overrides it with an
	// isolated substrate.
	workspace Workspace

	// belt is the session's tool belt: the registry refuses to install a
	// tool the belt does not admit. Nil means every tool is admitted.
	belt *Belt

	// mu guards the tools map and the generation counter. The registry
	// was born a construction-time object, but two facts made it a
	// shared one: the agent loop executes a batch's tool calls
	// concurrently, and the lazy toolbelt registers at runtime from
	// inside a tool call. A Register racing a concurrent Execute's Get
	// is a fatal (concurrent map write), not a data race. Lookup paths
	// take the read lock; registration paths take the write lock. The
	// workspace and validator fields are written only during wiring,
	// before any tool call can run. The PathValidator and Workspace
	// getters take the read lock; the setters write them under the write
	// lock, and inject reads them only while its caller holds the lock.
	mu sync.RWMutex
}

// leafTools is the single source of truth for the names and
// constructors of built-in leaf tools (those that need no runtime
// wiring). NewRegistry installs all of them; NewLeafTool hands out
// individual instances by name so sub-agent role profiles build
// curated registries from the same map and cannot silently diverge.
var leafTools = map[string]func() Tool{
	"read":        func() Tool { return &ReadTool{} },
	"write":       func() Tool { return &WriteTool{} },
	"append":      func() Tool { return &AppendTool{} },
	"tail":        func() Tool { return &TailTool{} },
	"edit":        func() Tool { return &EditTool{} },
	"patch":       func() Tool { return &PatchTool{} },
	"delete":      func() Tool { return &DeleteTool{} },
	"mkdir":       func() Tool { return &MkdirTool{} },
	"rmdir":       func() Tool { return &RmdirTool{} },
	"move":        func() Tool { return &MoveTool{} },
	"move_tree":   func() Tool { return &MoveTreeTool{} },
	"copy":        func() Tool { return &CopyTool{} },
	"copy_tree":   func() Tool { return &CopyTreeTool{} },
	"replace":     func() Tool { return &ReplaceTool{} },
	"json_query":  func() Tool { return &JSONQueryTool{} },
	"grep":        func() Tool { return &GrepTool{} },
	"glob":        func() Tool { return &GlobTool{} },
	"find":        func() Tool { return &FindTool{} },
	"bulk_files":  func() Tool { return &BulkFilesTool{} },
	"ls":          func() Tool { return &LsTool{} },
	"bash":        func() Tool { return &BashTool{} },
	"powershell":  func() Tool { return &PowerShellTool{} },
	"question":    func() Tool { return &QuestionTool{} },
	"webfetch":    func() Tool { return &WebFetchTool{} },
	"git":         func() Tool { return &GitTool{} },
	"http":        func() Tool { return &HTTPTool{} },
	"go_outline":  func() Tool { return &GoOutlineTool{} },
	"go_refactor": func() Tool { return &GoRefactorTool{} },
	"calculate":   func() Tool { return &CalculateTool{} },
	"file_info":   func() Tool { return &FileInfoTool{} },
	"checksum":    func() Tool { return &ChecksumTool{} },
	"go_test":     func() Tool { return NewGoTestTool() },
	"diff":        func() Tool { return NewDiffTool() },
	"staticcheck": func() Tool { return NewStaticcheckTool() },
	"go_mod":      func() Tool { return NewGoModTool() },
	"bisect":      func() Tool { return NewBisectTool() },
}

// NewRegistry creates a tool registry with yaah's built-in tools.
// Only the platform-appropriate shell tool is registered: powershell
// on Windows, bash elsewhere. Both implementations remain available
// via NewLeafTool for explicit registration.
func NewRegistry() *Registry {
	return newRegistry(func(Tool) bool { return true }, nil)
}

// NewRegistryWithBelt creates a tool registry that installs only the
// tools the belt admits. The belt is enforced at registration, so a
// runtime-wired tool registered later is refused like a leaf tool.
func NewRegistryWithBelt(belt *Belt) *Registry {
	return newRegistry(func(Tool) bool { return true }, belt)
}

// NewIsolatedRegistry creates a tool registry with the built-in leaf tools
// that can run inside an isolated workspace (plan §3, Option A): the same
// platform shell rule as NewRegistry, minus the host-only leaf tools. The
// runtime-wired host-only tools (role, background_process)
// are the wiring's to omit — SetWorkspace refuses a registry that still
// holds any host-only tool, so the curated set is what makes an isolated
// session selectable at all.
func NewIsolatedRegistry() *Registry {
	return newRegistry(func(t Tool) bool { return !isHostOnlyTool(t) }, nil)
}

// NewIsolatedRegistryWithBelt creates the isolated registry under a
// session's tool belt: the host-only leaf tools are left out, and the
// belt decides the rest.
func NewIsolatedRegistryWithBelt(belt *Belt) *Registry {
	return newRegistry(func(t Tool) bool { return !isHostOnlyTool(t) }, belt)
}

// newRegistry installs the leaf tools the keep predicate admits, with
// NewRegistry's platform shell rule applied first. A belt is consulted
// before anything is installed: a tool it does not admit is never
// created, and the belt records the refusal so the session can tell the
// model what is missing.
func newRegistry(keep func(Tool) bool, belt *Belt) *Registry {
	r := NewEmptyRegistry()
	r.belt = belt
	for name, factory := range leafTools {
		if belt != nil && !belt.Allows(name) {
			belt.Refuse(name)
			continue
		}
		if name == "bash" && runtime.GOOS == "windows" {
			// The platform has no bash: the belt records the absence
			// so the session prompt can name it.
			if belt != nil {
				belt.Refuse(name)
			}
			continue
		}
		if name == "powershell" && runtime.GOOS != "windows" {
			if belt != nil {
				belt.Refuse(name)
			}
			continue
		}
		t := factory()
		if !keep(t) {
			// The tool exists but this registry does not carry it (an
			// isolated session leaves the host-only leaf tools out). The
			// belt must know the name, or an allowlist that names it
			// reads as a typo.
			if belt != nil {
				belt.Know(name)
			}
			continue
		}
		r.Register(t)
	}
	return r
}

// isHostOnlyTool reports whether the tool is host-only by design —
// filesystem_tools.go's hostOnly() marker, read through the same interface
// SetWorkspace's diagnostics use, so the curated-registry filter and the
// enforcement gate can never classify a tool differently.
func isHostOnlyTool(t Tool) bool {
	_, ok := t.(interface{ hostOnly() })
	return ok
}

// LeafToolIsHostOnly reports whether the named built-in leaf tool is
// host-only by design — the per-name form of the filter
// NewIsolatedRegistry applies, for callers that curate registries tool
// by tool (the sub-agent role profiles, plan §1.3/D2). Read through the
// same hostOnly() marker the SetWorkspace gate uses, so it can never
// classify a tool differently. Unknown names are not host-only; they are
// simply never registered.
func LeafToolIsHostOnly(name string) bool {
	t := NewLeafTool(name)
	return t != nil && isHostOnlyTool(t)
}

// The built-in leaf tools whose purpose is an outbound network request from
// THIS process rather than from a sandboxed child — the http client and
// webfetch — are the table's HostNetwork entries; a dispatch's egress filter
// governs the processes it starts, so a restrictive posture cannot cover
// these; they are omitted instead of pretending otherwise.
//
// LeafToolUsesHostNetwork reports whether the named built-in tool is one of
// those host-network leaves. Distinct from LeafToolIsHostOnly: these tools are
// perfectly usable on the host, and omitting them is a property of a *confined
// and restrictive* dispatch, not of the tool. Membership is derived from the
// capability table's HostNetwork flag (toolcontract.Policy), not a second list.
func LeafToolUsesHostNetwork(name string) bool {
	p, ok := toolcontract.PolicyFor(name)
	return ok && p.HostNetwork
}

// HostOnlyLeafTools returns the sorted names of the built-in leaf tools
// that are host-only by design — exactly the set NewIsolatedRegistry
// omits, derived from the same marker the SetWorkspace gate reads. The
// wiring uses this to name the omitted tools in the prompt delta and the
// session record, so those lists cannot drift from the registry the
// session actually got.
func HostOnlyLeafTools() []string {
	var names []string
	for name, factory := range leafTools {
		if isHostOnlyTool(factory()) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// NewEmptyRegistry returns a Registry with no tools pre-registered, so
// callers that want a curated tool set (e.g. sub-agent role profiles)
// can build it up via Register without inheriting every built-in tool.
func NewEmptyRegistry() *Registry {
	return &Registry{tools: make(map[string]Tool)}
}

// NewLeafTool returns a fresh instance of the named built-in leaf tool,
// or nil if the name is unknown. It is backed by the same map as
// NewRegistry, so the two cannot drift.
func NewLeafTool(name string) Tool {
	if factory, ok := leafTools[name]; ok {
		return factory()
	}
	return nil
}

// Register installs a tool, injecting the registry's workspace and path
// validator if the tool wants them. A tool the session's belt does not admit
// is refused at the door: it is never added, and the belt records the name
// so the session can tell the model (and the transcript) what is missing.
func (r *Registry) Register(t Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.belt != nil && !r.belt.Allows(t.Name()) {
		r.belt.Refuse(t.Name())
		return
	}
	if r.belt != nil {
		r.belt.Know(t.Name())
	}
	r.tools[t.Name()] = t
	r.generation++
	r.inject(t)
}

// Admit widens the session's belt to a tool name about to register, so
// a registration the belt would otherwise refuse can proceed
// (substrate.Belt.Admit). Its uses are the MCP seam — a configured
// server's tools were not in the belt when it was built, and the
// configuration itself is the opt-in — and the lazy toolbelt's mount
// (yaah-6mi9.5), the model's runtime ask for the same widening. Callers
// must call it before Register — a belt refusal that already happened
// is retracted, but the honest order is admit-then-register.
func (r *Registry) Admit(name string) {
	if r.belt != nil {
		r.belt.Admit(name)
	}
}

// Withdraw re-refuses a name an Admit widened, without touching any
// registration under it (a registered name stays callable; the belt is
// a registration gate, not a removal pass). The lazy toolbelt
// (yaah-6mi9.5) uses it to revert an atomic mount failure: a family
// whose every member was refused must leave the belt's refusal set
// exactly as it found it — the folded startup state — so a failed
// mount widens nothing.
func (r *Registry) Withdraw(name string) {
	if r.belt != nil {
		r.belt.Refuse(name)
	}
}

// Unregister removes a tool from the belt. Used for mode-driven
// omissions (e.g. the question tool in a non-interactive one-shot
// session, where a blocking question has no one to answer it and
// dead-ends the run). Unregistering a name that is not registered is
// a no-op.
func (r *Registry) Unregister(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tools[name]; ok {
		delete(r.tools, name)
		r.generation++
	}
}

// inject hands the registry's context to one tool.
//
// The caller must hold r.mu (Register and the setters both do). Both are
// applied: tools not yet migrated to Workspace still need the validator, while
// migrated tools use the workspace. That overlap is the migration mechanism and
// lets the two coexist without every call site changing twice.
func (r *Registry) inject(t Tool) {
	if r.pathValidator != nil {
		if setter, ok := t.(PathValidatorSetter); ok {
			setter.SetPathValidator(r.pathValidator)
		}
	}
	if r.workspace != nil {
		if setter, ok := t.(WorkspaceSetter); ok {
			setter.SetWorkspace(r.workspace)
		}
	}
}

// SetPathValidator sets the workspace-containment gate and backfills any
// already-registered tools that implement PathValidatorSetter.
//
// It also derives a local workspace from the validator when none is set yet, so
// migrated tools work without every caller having to set both. A later
// SetWorkspace overrides it.
func (r *Registry) SetPathValidator(pv *PathValidator) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pathValidator = pv
	if r.workspace == nil {
		r.workspace = newLocalWorkspace(pv)
	}
	for _, t := range r.tools {
		r.inject(t)
	}
}

// PathValidator returns the workspace-containment gate, or nil when none was
// set.
func (r *Registry) PathValidator() *PathValidator {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.pathValidator
}

// FilesystemTool marks a tool that reads or writes files, or runs a process.
//
// It exists to track migration to the Workspace interface. The isolation gate in
// SetWorkspace IS derived from these markers — via classifyLocked, which also
// backs UnmigratedFilesystemTools and HostOnlyFilesystemTools — so a filesystem
// tool that forgets the marker (and implements no WorkspaceSetter) is invisible
// to the gate and silently weakens isolation. Keep the markers current; they are
// the gate's eyes.
type FilesystemTool interface {
	filesystemTool()
}

// HostOnlyTool marks a tool that legitimately belongs to the host machine and
// cannot be isolated. The membership of this set is declared by hostOnly() in
// filesystem_tools.go; that marker is authoritative, and this comment only
// explains the reasons so the two cannot drift apart:
//
//   - role manages sub-agent role files, which are harness configuration the
//     host reads, not workspace content;
//   - background_process drives the in-memory host process manager, and a
//     container would need its own;
//   - go_refactor reaches the host for its dependency view only — import
//     resolution and gc export data — while project files come from the
//     injected Workspace.
//
// These are not migration debt. Registering one in a registry whose workspace is
// isolated is a wiring error, so the gate reports it separately from the
// not-yet-migrated list.
type HostOnlyTool interface {
	hostOnly()
}

// unwrapRecording resolves a RecordingTool (and any nesting of them) to the
// tool it wraps. Classification must judge the wrapped tool: the wrapper only
// delegates, so testing it would report tools registered through the
// conflict-tracking wrapper as migrated and host-bound when they are neither.
func unwrapRecording(t Tool) Tool {
	for {
		rt, ok := t.(*RecordingTool)
		if !ok {
			return t
		}
		t = rt.inner
	}
}

// UnmigratedFilesystemTools returns the sorted names of registered tools that
// touch the filesystem but do not yet route that through a Workspace, excluding
// the host-only tools that never will. This is the real remaining work.
func (r *Registry) UnmigratedFilesystemTools() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	unmigrated, _ := r.classifyLocked()
	sort.Strings(unmigrated)
	return unmigrated
}

// HostOnlyFilesystemTools returns the sorted names of registered host-only
// tools. They are fine on a local workspace and disqualifying on an isolated one.
func (r *Registry) HostOnlyFilesystemTools() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, hostOnly := r.classifyLocked()
	sort.Strings(hostOnly)
	return hostOnly
}

// classifyLocked is the one copy of the isolation-gate classification:
// the names that disqualify a registry from an isolated workspace —
// tools that touch the filesystem but are not yet migrated to Workspace
// (excluding host-only tools, which are counted separately), and every
// host-only tool. Both public diagnostics and the SetWorkspace
// enforcement gate derive from it, so a diagnostic can never classify a
// tool differently than the gate that refuses it. Caller holds r.mu.
func (r *Registry) classifyLocked() (unmigrated, hostOnly []string) {
	for name, t := range r.tools {
		inner := unwrapRecording(t)
		if _, isFS := inner.(FilesystemTool); isFS {
			if _, ok := inner.(WorkspaceSetter); !ok {
				if _, ok := inner.(HostOnlyTool); !ok {
					unmigrated = append(unmigrated, name)
				}
			}
		}
		if _, ok := inner.(HostOnlyTool); ok {
			hostOnly = append(hostOnly, name)
		}
	}
	return unmigrated, hostOnly
}

// SetWorkspace sets the execution substrate for already-registered tools.
//
// An isolated (non-local) workspace is currently refused. Two things disqualify a
// registry from isolation: a tool that still reads and writes the host
// filesystem, and a host-only tool that cannot work anywhere else. Isolating only
// some tools would be worse than not isolating at all, because the caller would
// believe the whole run was contained. The refusal is unconditional rather than
// annotation-derived where it counts, so a missing marker cannot silently weaken
// it; the markers only produce the diagnostic lists — and both come from
// classifyLocked, so the gate and the diagnostics cannot drift.
func (r *Registry) SetWorkspace(ws Workspace) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ws != nil && !ws.Local() {
		unmigrated, hostOnly := r.classifyLocked()
		if len(unmigrated) > 0 || len(hostOnly) > 0 {
			var why []string
			if len(unmigrated) > 0 {
				sort.Strings(unmigrated)
				why = append(why, fmt.Sprintf("%d tool(s) not yet migrated to Workspace [%s]",
					len(unmigrated), strings.Join(unmigrated, ", ")))
			}
			if len(hostOnly) > 0 {
				sort.Strings(hostOnly)
				why = append(why, fmt.Sprintf("%d host-only tool(s) that cannot be isolated [%s]",
					len(hostOnly), strings.Join(hostOnly, ", ")))
			}
			return fmt.Errorf("cannot select an isolated workspace: %s", strings.Join(why, "; "))
		}
	}
	r.workspace = ws
	for _, t := range r.tools {
		if setter, ok := t.(WorkspaceSetter); ok {
			setter.SetWorkspace(ws)
		}
	}
	return nil
}

// Workspace returns the execution substrate, or nil when none was set.
func (r *Registry) Workspace() Workspace {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.workspace
}

// Generation returns a monotonically increasing counter that changes whenever
// the registry is mutated via Register. Consumers cache derived data (e.g.
// OpenAI tool definitions) keyed on this value to avoid rebuilding it every
// turn when the tool set is unchanged.
func (r *Registry) Generation() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.generation
}

// Get returns the tool with the given name, or nil if not found.
func (r *Registry) Get(name string) Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.tools[name]
}

// Execute dispatches a tool call by name and returns the result.
func (r *Registry) Execute(ctx context.Context, name, args string) (string, error) {
	ctx = WithToolName(ctx, name)
	r.mu.RLock()
	t := r.tools[name]
	hasLoader := r.tools["toolbelt"] != nil
	r.mu.RUnlock()
	if t == nil {
		// A mountable family member the session can still load
		// answers instructively — the stub block taught the model
		// the name, so "unknown tool" would strand it. Only when
		// this session carries the mount tool at all: without one
		// the name really is not a tool this harness speaks of.
		if family, ok := FamilyOf(name); ok && hasLoader {
			return "", ToolNotMountedError{Name: name, Family: family}
		}
		return "", ToolNotFoundError{Name: name}
	}
	// The tool runs outside the lock: a batch's calls execute
	// concurrently, and a mount registering while this call runs must
	// not wait on it (nor must a long bash call hold the registry).
	return t.Execute(ctx, args)
}

// RunScopedTool is the optional interface a tool implements when it consumes the
// caller's explicit sub-agent run contract (the delegate path). Registry's
// ExecuteWithRun prefers ExecuteRun for such a tool and falls back to Execute
// for every other tool, so the dispatch boundary has one seam.
type RunScopedTool interface {
	Tool
	ExecuteRun(ctx context.Context, run jobs.SubAgentRun, args string) (string, error)
}

// ExecuteWithRun dispatches a tool call by name like Execute, handing a
// run-scoped tool the caller's SubAgentRun through ExecuteRun. A tool that
// does not implement RunScopedTool runs through Execute with the same context.
func (r *Registry) ExecuteWithRun(ctx context.Context, name, args string, run jobs.SubAgentRun) (string, error) {
	r.mu.RLock()
	t := r.tools[name]
	r.mu.RUnlock()
	if rs, ok := t.(RunScopedTool); ok {
		return rs.ExecuteRun(WithToolName(ctx, name), run, args)
	}
	return r.Execute(ctx, name, args)
}

// List returns all registered tool names.
// List returns every registered tool name in sorted order. The order is
// part of the wire contract: the tool-def array rides the request prefix
// that providers cache, so map-iteration randomness here would break
// sibling dispatches' prompt-cache hits (yaah-o02).
func (r *Registry) List() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
