package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/atomicfile"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/cwdpath"
)

const (
	// WorkUnitStrategyGit is the only work-unit substrate in Phase 1.
	WorkUnitStrategyGit = "git"
	// WorkUnitStatusActive marks a root worktree available for dispatch.
	WorkUnitStatusActive = "active"
	// workUnitNestedRoot is the subagent-worktree root inside a work unit.
	workUnitNestedRoot = ".yaah/goatherd-worktrees"
	// workUnitInventoryName is the local inventory file inside the repo.
	workUnitInventoryName = "work-units.json"
)

var (
	// ErrWorkUnitNotFound means the named work unit is not in the inventory.
	ErrWorkUnitNotFound = errors.New("work unit not found")
	// ErrWorkUnitDirty means removal needs an explicit force: the root
	// worktree has uncommitted or untracked content that would be lost.
	ErrWorkUnitDirty = errors.New("work unit has uncommitted changes")
	// ErrWorkUnitHasNested means a work unit still owns proposal worktrees;
	// they must be settled or removed before the root can be destroyed.
	ErrWorkUnitHasNested = errors.New("work unit still has nested proposal worktrees")
)

// inventoryLocks serializes inventory mutations per canonical repository.
// A per-instance mutex is not enough: two LoadWorkUnitInventory calls in one
// process can otherwise pick the same name and one may destroy the other's
// live worktree in a stale-retry. Cross-process locking is Phase 2.
var inventoryLocks sync.Map // map[string]*sync.Mutex

func lockInventory(repo string) func() {
	mu, _ := inventoryLocks.LoadOrStore(repo, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

// WorkUnit is a registered root worktree that subagent proposals are cut
// from. It is a first-class object rather than an ambient repo path: the
// orchestrator's cwd and the work unit's repo are deliberately not 1:1.
type WorkUnit struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	SourceRepo   string    `json:"source_repo"`
	RootWorktree string    `json:"root_worktree"`
	WorktreeRoot string    `json:"worktree_root"`
	Bootstrap    string    `json:"bootstrap,omitempty"`
	Strategy     string    `json:"strategy"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
}

// WorkUnitInventory is the persistent work-unit list for one canonical
// repository. List is a pure in-memory read; Refresh is the only reconciler
// against git's worktree registry.
type WorkUnitInventory struct {
	mu       sync.Mutex
	repoPath string
	path     string
	units    map[string]WorkUnit
}

// LoadWorkUnitInventory reads <repo>/.yaah/work-units.json. A missing file
// is an empty inventory; a corrupt one is an error, so a broken inventory
// never silently turns into "no work units".
func LoadWorkUnitInventory(repoPath string) (*WorkUnitInventory, error) {
	repo, err := canonicalPath(repoPath)
	if err != nil {
		return nil, fmt.Errorf("work unit repo path: %w", err)
	}
	inv := &WorkUnitInventory{
		repoPath: repo,
		path:     filepath.Join(repo, ".yaah", workUnitInventoryName),
		units:    make(map[string]WorkUnit),
	}
	if err := inv.reloadLocked(); err != nil {
		return nil, err
	}
	return inv, nil
}

// reloadLocked reads the on-disk inventory into memory. The caller holds
// both the per-repo lock and the instance mutex.
func (inv *WorkUnitInventory) reloadLocked() error {
	data, err := os.ReadFile(inv.path)
	if os.IsNotExist(err) {
		inv.units = make(map[string]WorkUnit)
		return nil
	}
	if err != nil {
		return fmt.Errorf("read work unit inventory: %w", err)
	}
	var units []WorkUnit
	if err := json.Unmarshal(data, &units); err != nil {
		return fmt.Errorf("parse work unit inventory %s: %w", inv.path, err)
	}
	if units == nil && strings.TrimSpace(string(data)) != "null" {
		return fmt.Errorf("parse work unit inventory %s: empty document", inv.path)
	}
	next := make(map[string]WorkUnit, len(units))
	for _, u := range units {
		if u.ID == "" || u.RootWorktree == "" {
			return fmt.Errorf("parse work unit inventory %s: unit with no identity or worktree", inv.path)
		}
		next[u.ID] = u
	}
	inv.units = next
	return nil
}

// Create provisions a root worktree for a work unit and registers it. The
// worktree is created before any proposal can be cut from it, so ancestry
// tracking and cleanup always have a registered parent to point at.
func (inv *WorkUnitInventory) Create(ctx context.Context, rootParent, name, bootstrap string) (WorkUnit, error) {
	unlock := lockInventory(inv.repoPath)
	defer unlock()
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if err := inv.reloadLocked(); err != nil {
		return WorkUnit{}, err
	}

	gitCtx := context.WithoutCancel(ctx)
	if _, err := recovery.RegisteredWorktreePaths(gitCtx, inv.repoPath); err != nil {
		return WorkUnit{}, fmt.Errorf("work unit requires a git repository: %w", err)
	}
	parent, err := resolveWorkUnitParent(inv.repoPath, rootParent)
	if err != nil {
		return WorkUnit{}, fmt.Errorf("work unit root parent: %w", err)
	}
	base := sanitizeWorkUnitName(name)
	if name != "" && base == "" {
		return WorkUnit{}, fmt.Errorf("invalid work unit name %q", name)
	}
	if base == "" {
		base = fmt.Sprintf("wu-%s", time.Now().UTC().Format("20060102-150405"))
	}
	chosen := base
	var wt string
	found := false
	for attempt := 1; attempt <= 10; attempt++ {
		candidate := base
		if attempt > 1 {
			candidate = fmt.Sprintf("%s-%d", base, attempt)
		}
		wt = filepath.Join(parent, candidate)
		if filepath.Dir(wt) != parent {
			return WorkUnit{}, fmt.Errorf("invalid work unit name %q", candidate)
		}
		_, statErr := os.Lstat(wt)
		if os.IsNotExist(statErr) && !inv.hasNameLocked("wu:"+candidate) {
			chosen, found = candidate, true
			break
		}
	}
	if !found {
		return WorkUnit{}, fmt.Errorf("work unit name %q is taken (tried 10 suffixes)", base)
	}

	// Both exclude entries must be installed before the worktree exists.
	// A failure here is fatal: an unhidden nested worktree can be evacuated
	// by CleanPreserveUntracked on the next capture. Use WithoutCancel for
	// git's own subprocess, matching the kernel sandbox's provisioning.
	if rel, relErr := filepath.Rel(inv.repoPath, parent); relErr == nil && !escapesRepo(rel) {
		if err := appendGitInfoExclude(gitCtx, inv.repoPath, escapeGitignorePath(rel)); err != nil {
			return WorkUnit{}, fmt.Errorf("exclude work unit root: %w", err)
		}
	}
	if err := appendGitInfoExclude(gitCtx, inv.repoPath, workUnitNestedRoot); err != nil {
		return WorkUnit{}, fmt.Errorf("exclude nested worktree root: %w", err)
	}
	// The inventory is local runtime state. Repos that do not ignore .yaah
	// would otherwise see work-units.json as untracked and could sweep it
	// into a commit or a capture.
	if rel, relErr := filepath.Rel(inv.repoPath, inv.path); relErr == nil && !escapesRepo(rel) {
		if err := appendGitInfoExcludeLiteral(gitCtx, inv.repoPath, escapeGitignorePath(rel)); err != nil {
			return WorkUnit{}, fmt.Errorf("exclude work unit inventory: %w", err)
		}
	}

	sb := goatherdgit.NewWorktreeSandbox(inv.repoPath, wt)
	if err := sb.Create(ctx, goatherdsandbox.SandboxSpec{}); err != nil {
		// Never destroy a path here: git's registry cannot tell a stale
		// admin entry from another process's live worktree, and --force
		// would delete the other owner's work. git worktree prune inside
		// Create already handles genuinely stale registrations.
		return WorkUnit{}, fmt.Errorf("create work unit worktree %s: %w", wt, err)
	}

	// A linked worktree can have its own per-worktree info/exclude. The
	// pattern installed on the canonical repo is not enough to guarantee
	// W hides its own nested proposal worktrees, so install it on W too.
	// When git resolves both calls to the same common file this is a no-op.
	if err := appendGitInfoExclude(gitCtx, wt, workUnitNestedRoot); err != nil {
		_ = sb.Destroy(context.WithoutCancel(ctx))
		return WorkUnit{}, fmt.Errorf("exclude nested worktree root in W: %w", err)
	}

	if bootstrap != "" {
		if err := runWorkUnitBootstrap(ctx, inv.repoPath, wt, bootstrap); err != nil {
			_ = sb.Destroy(context.WithoutCancel(ctx))
			return WorkUnit{}, fmt.Errorf("work unit bootstrap: %w", err)
		}
	}

	root, err := cwdpath.Canonical(wt)
	if err != nil {
		_ = sb.Destroy(context.WithoutCancel(ctx))
		return WorkUnit{}, fmt.Errorf("resolve work unit worktree: %w", err)
	}
	unit := WorkUnit{
		ID:           "wu:" + chosen,
		Name:         chosen,
		SourceRepo:   inv.repoPath,
		RootWorktree: root,
		WorktreeRoot: filepath.Join(root, filepath.FromSlash(workUnitNestedRoot)),
		Bootstrap:    bootstrap,
		Strategy:     WorkUnitStrategyGit,
		Status:       WorkUnitStatusActive,
		CreatedAt:    time.Now().UTC(),
	}
	inv.units[unit.ID] = unit
	if err := inv.persistLocked(); err != nil {
		delete(inv.units, unit.ID)
		_ = sb.Destroy(context.WithoutCancel(ctx))
		return WorkUnit{}, err
	}
	return unit, nil
}

// Get returns a work unit by ID.
func (inv *WorkUnitInventory) Get(id string) (WorkUnit, bool) {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	u, ok := inv.units[id]
	return u, ok
}

// List returns all work units, sorted by ID for stable display and tests.
func (inv *WorkUnitInventory) List() []WorkUnit {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	return inv.listLocked()
}

func (inv *WorkUnitInventory) listLocked() []WorkUnit {
	out := make([]WorkUnit, 0, len(inv.units))
	for _, u := range inv.units {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Refresh prunes units whose root worktree disappeared or is no longer
// registered with the source repo. A git failure is an error: it must never
// be mistaken for "all worktrees are gone".
func (inv *WorkUnitInventory) Refresh(ctx context.Context) ([]WorkUnit, error) {
	unlock := lockInventory(inv.repoPath)
	defer unlock()
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if err := inv.reloadLocked(); err != nil {
		return nil, err
	}
	registered, err := recovery.RegisteredWorktreePaths(ctx, inv.repoPath)
	if err != nil {
		return nil, fmt.Errorf("refresh work units: %w", err)
	}
	set := make(map[string]bool, len(registered))
	for _, path := range registered {
		if canonical, err := cwdpath.Canonical(path); err == nil {
			set[canonical] = true
		}
	}
	before := inv.listLocked()
	changed := false
	for id, u := range inv.units {
		if _, err := os.Lstat(u.RootWorktree); os.IsNotExist(err) || !set[u.RootWorktree] {
			delete(inv.units, id)
			changed = true
		}
	}
	if !changed {
		return inv.listLocked(), nil
	}
	if err := inv.persistLocked(); err != nil {
		inv.units = make(map[string]WorkUnit, len(before))
		for _, u := range before {
			inv.units[u.ID] = u
		}
		return nil, err
	}
	return inv.listLocked(), nil
}

// Remove destroys a work unit's root worktree and drops it from the
// inventory. A dirty worktree requires force; nested proposal worktrees must
// be settled first and are never removed implicitly.
func (inv *WorkUnitInventory) Remove(ctx context.Context, id string, force bool) error {
	unlock := lockInventory(inv.repoPath)
	defer unlock()
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if err := inv.reloadLocked(); err != nil {
		return err
	}
	u, ok := inv.units[id]
	if !ok {
		return ErrWorkUnitNotFound
	}
	registered, err := recovery.RegisteredWorktreePaths(ctx, u.SourceRepo)
	if err != nil {
		return fmt.Errorf("remove work unit: %w", err)
	}
	inRegistry := false
	for _, path := range registered {
		canonical, cerr := cwdpath.Canonical(path)
		if cerr != nil {
			continue
		}
		if canonical == u.RootWorktree {
			inRegistry = true
			continue
		}
		if strings.HasPrefix(canonical, u.WorktreeRoot+string(filepath.Separator)) {
			return ErrWorkUnitHasNested
		}
	}
	if !inRegistry {
		return fmt.Errorf("work unit %s is not a registered worktree of %s", id, u.SourceRepo)
	}
	if !force {
		dirty, err := workUnitDirty(ctx, u.RootWorktree)
		if err != nil {
			return err
		}
		if dirty {
			return ErrWorkUnitDirty
		}
	}

	sb := goatherdgit.NewWorktreeSandbox(u.SourceRepo, u.RootWorktree)
	if err := sb.Destroy(context.WithoutCancel(ctx)); err != nil {
		// Keep the inventory entry: the worktree is still registered and
		// Refresh only prunes missing/unregistered paths. Dropping the
		// entry first would orphan a live worktree outside every reconciler.
		return fmt.Errorf("destroy work unit %s: %w", id, err)
	}
	before := inv.listLocked()
	delete(inv.units, id)
	if err := inv.persistLocked(); err != nil {
		inv.units = make(map[string]WorkUnit, len(before))
		for _, unit := range before {
			inv.units[unit.ID] = unit
		}
		// The worktree is gone, so the next Refresh prunes the stale entry.
		return err
	}
	return nil
}

func (inv *WorkUnitInventory) hasNameLocked(id string) bool {
	_, ok := inv.units[id]
	return ok
}

func (inv *WorkUnitInventory) persistLocked() error {
	data, err := json.MarshalIndent(inv.listLocked(), "", "  ")
	if err != nil {
		return fmt.Errorf("encode work unit inventory: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(inv.path), 0o755); err != nil {
		return fmt.Errorf("create work unit inventory dir: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(inv.path), ".work-units-*.tmp")
	if err != nil {
		return fmt.Errorf("create work unit inventory temp: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write work unit inventory: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("close work unit inventory: %w", err)
	}
	if err := atomicfile.Replace(tmp.Name(), inv.path); err != nil {
		// ReplaceError deliberately leaves the temp file as the only copy
		// of the new bytes; its message names it so the operator can recover.
		return fmt.Errorf("replace work unit inventory: %w", err)
	}
	return nil
}

// canonicalPath canonicalizes an absolute path with cwdpath, which resolves
// symlinks so containment checks and git registry comparisons agree.
func canonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return cwdpath.Canonical(abs)
}

// resolveWorkUnitParent resolves rootParent against the canonical repo and
// then resolves symlinks on the deepest existing ancestor. A symlinked
// config root that points outside the repo must be rejected, not silently
// provisioned outside the source tree.
func resolveWorkUnitParent(repo, rootParent string) (string, error) {
	parent := rootParent
	if parent == "" {
		parent = config.DefaultWorkUnitsRoot
	}
	if !filepath.IsAbs(parent) {
		parent = filepath.Join(repo, parent)
	}
	parent, err := filepath.Abs(parent)
	if err != nil {
		return "", err
	}
	deepest := parent
	var tail []string
	for {
		if _, err := os.Lstat(deepest); err == nil {
			break
		}
		base := filepath.Base(deepest)
		next := filepath.Dir(deepest)
		if next == deepest {
			break
		}
		tail = append([]string{base}, tail...)
		deepest = next
	}
	if resolved, err := filepath.EvalSymlinks(deepest); err == nil {
		deepest = resolved
	}
	resolved := deepest
	for _, part := range tail {
		resolved = filepath.Join(resolved, part)
	}
	if rel, err := filepath.Rel(repo, resolved); err != nil || escapesRepo(rel) {
		return "", fmt.Errorf("work unit root %s escapes repository %s", parent, repo)
	}
	if filepath.Clean(resolved) == filepath.Clean(repo) {
		// Excluding "." would hide the whole repository from git status,
		// making its tracked content look evacuable to CleanPreserveUntracked.
		return "", fmt.Errorf("work unit root %s must not be the repository root", parent)
	}
	return filepath.Clean(resolved), nil
}

func escapesRepo(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// escapeGitignorePath escapes gitignore metacharacters in each path
// component so a configured directory is treated as a literal path rather
// than a comment, negation, or glob.
func escapeGitignorePath(rel string) string {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, part := range parts {
		parts[i] = strings.NewReplacer(
			"\\", "\\\\", "#", "\\#", "!", "\\!", "[", "\\[", "]", "\\]", "*", "\\*", "?", "\\?",
		).Replace(part)
	}
	return strings.Join(parts, "/")
}

// WorkUnitIDForName returns the canonical ID provisioning derives from a
// configured name, or "" when the name cannot form a work unit. Wiring uses
// it to reject name collisions before worktrees are created.
func WorkUnitIDForName(name string) string {
	if base := sanitizeWorkUnitName(name); base != "" {
		return "wu:" + base
	}
	return ""
}

// ValidateWorkUnitSpecs rejects names that provision to the same canonical
// work-unit ID. Both session wiring and doctor use it so a config cannot
// pass preflight and then fail at session start.
func ValidateWorkUnitSpecs(specs []config.WorkUnitSpec) error {
	seen := map[string]bool{}
	for _, spec := range specs {
		if spec.Name == "" {
			continue // auto-generated name
		}
		key := WorkUnitIDForName(spec.Name)
		if key == "" {
			return fmt.Errorf("invalid work unit name %q", spec.Name)
		}
		if seen[key] {
			return fmt.Errorf("duplicate work unit name %q after sanitization", spec.Name)
		}
		seen[key] = true
	}
	return nil
}

// sanitizeWorkUnitName returns a single safe path component or "".
func sanitizeWorkUnitName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return ""
	}
	if strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
		return ""
	}
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r), r == ':', r == '<', r == '>', r == '"', r == '|', r == '?', r == '*':
			return '-'
		default:
			return r
		}
	}, name)
	name = strings.Trim(name, "-")
	if name == "" || isWindowsReservedName(name) {
		return ""
	}
	return strings.ToLower(name)
}

func isWindowsReservedName(name string) bool {
	base := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	switch base {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

// runWorkUnitBootstrap mirrors retained worktrees' bootstrap contract, with
// the work-unit paths exposed as env vars so a setup script can find both
// the canonical source and its isolated root.
func runWorkUnitBootstrap(ctx context.Context, repo, wt, command string) error {
	shell, shellArg := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, shellArg = "pwsh", "-Command"
		if _, err := exec.LookPath("pwsh"); err != nil {
			shell, shellArg = "powershell", "-Command"
		}
	}
	cmd := exec.CommandContext(ctx, shell, shellArg, command)
	cmd.Dir = wt
	cmd.Env = append(os.Environ(),
		"YAAH_WORKUNIT_BASE="+repo,
		"YAAH_WORKUNIT_PATH="+wt,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// workUnitDirty reports user-visible changes in W. Ignored user files count
// as dirty; the nested proposal root is excluded on purpose and is filtered
// out here (it is handled by ErrWorkUnitHasNested in Remove).
func workUnitDirty(ctx context.Context, wt string) (bool, error) {
	cmd := exec.CommandContext(ctx, "git", "status", "--porcelain", "--untracked-files=all", "--ignored=matching")
	cmd.Dir = wt
	out, err := cmd.Output()
	if err != nil {
		return false, fmt.Errorf("work unit status %s: %w", wt, err)
	}
	nested := filepath.ToSlash(workUnitNestedRoot) + "/"
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 4 {
			continue
		}
		entry := strings.TrimPrefix(line[3:], `"`)
		if strings.HasPrefix(filepath.ToSlash(entry), nested) {
			continue
		}
		return true, nil
	}
	return false, nil
}
