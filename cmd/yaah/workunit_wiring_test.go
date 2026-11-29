package yaah

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/dispatch"
)

func workUnitWiringRepo(t *testing.T) string {
	t.Helper()
	return workUnitWiringRepoInside(t, t.TempDir())
}

func workUnitWiringRepoInside(t *testing.T, repo string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "test"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", "-q", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	root, err := dispatch.CanonicalRepoRoot(repo)
	if err != nil {
		t.Fatalf("CanonicalRepoRoot: %v", err)
	}
	return root
}

func TestAttachWorkUnitCorruptInventoryFailsClosed(t *testing.T) {
	repo := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	if err := os.MkdirAll(filepath.Join(repo, ".yaah"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".yaah", "work-units.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	st := &loopInfraStage{}
	if _, err := attachWorkUnits(st, cfg, SessionOptions{WorkUnitName: "alpha"}, mgr, repo, false); err == nil {
		t.Error("a corrupt inventory must fail closed instead of silently provisioning")
	}
}

func TestWorktreeRepoResolver(t *testing.T) {
	repo := filepath.Join(string(filepath.Separator), "canonical", "repo")
	root := filepath.Join(repo, ".yaah", "work-units", "alpha")
	nested := filepath.Join(root, ".yaah", "goatherd-worktrees", "proposal-1")
	units := []dispatch.WorkUnit{{
		ID:           "wu:alpha",
		RootWorktree: root,
		WorktreeRoot: filepath.Join(root, ".yaah", "goatherd-worktrees"),
	}}
	resolve := worktreeRepoResolver(repo, units)
	if got := resolve("wu:alpha", ""); got != root {
		t.Errorf("root scope owner repo = %q, want %q", got, root)
	}
	if got := resolve("scope:wu:alpha", ""); got != root {
		t.Errorf("root scope ID repo = %q, want %q", got, root)
	}
	if got := resolve("scope:child", nested); got != root {
		t.Errorf("proposal repo = %q, want %q", got, root)
	}
	if got := resolve("scope:other", filepath.Join(string(filepath.Separator), "somewhere", "else")); got != repo {
		t.Errorf("unrelated scope repo = %q, want %q", got, repo)
	}
}

func TestAttachWorkUnit(t *testing.T) {
	repo := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)

	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	st := &loopInfraStage{}
	if _, err := attachWorkUnits(st, cfg, SessionOptions{WorkUnitName: "alpha"}, mgr, repo, false); err != nil {
		t.Fatalf("attachWorkUnit: %v", err)
	}
	if st.workUnitID != "wu:alpha" || st.workUnitRootScopeID != "scope:wu:alpha" {
		t.Errorf("binding = %q / %q", st.workUnitID, st.workUnitRootScopeID)
	}
	if _, err := os.Stat(filepath.Join(st.workUnitRepoPath, ".git")); err != nil {
		t.Errorf("root worktree missing .git marker: %v", err)
	}
	if _, ok := mgr.Get(st.workUnitRootScopeID); !ok {
		t.Error("work unit root scope is not registered with the manager")
	}

	// A second work unit in the same process gets its own root and scope.
	second := &loopInfraStage{}
	if _, err := attachWorkUnits(second, cfg, SessionOptions{WorkUnitName: "alpha"}, mgr, repo, false); err != nil {
		t.Fatalf("second attachWorkUnit: %v", err)
	}
	if second.workUnitID == st.workUnitID || second.workUnitRootScopeID == st.workUnitRootScopeID {
		t.Error("two work units shared an identity or root scope")
	}
}

func TestAttachWorkUnitRejectsEnabledWithResume(t *testing.T) {
	repo := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Enabled = true
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	st := &loopInfraStage{}
	if _, err := attachWorkUnits(st, cfg, SessionOptions{ResumeSessionID: "sess-1"}, mgr, repo, false); err == nil {
		t.Error("work_units.enabled with --resume should be refused")
	}
}

func TestAttachWorkUnitsMultiple(t *testing.T) {
	repo := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Enabled = true
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{{Name: "alpha"}, {Name: "beta"}}

	st := &loopInfraStage{}
	if _, err := attachWorkUnits(st, cfg, SessionOptions{}, mgr, repo, false); err != nil {
		t.Fatalf("attachWorkUnits: %v", err)
	}
	if st.workUnits == nil {
		t.Fatal("no work unit manager was installed")
	}
	units := st.workUnits.List()
	if len(units) != 2 || len(st.workUnitRootScopeIDs) != 2 {
		t.Fatalf("got %d units and %d root scopes, want 2 and 2", len(units), len(st.workUnitRootScopeIDs))
	}
	if st.workUnitID != "wu:alpha" || st.workUnitRootScopeID != "scope:wu:alpha" {
		t.Errorf("default unit = %q / %q", st.workUnitID, st.workUnitRootScopeID)
	}
	for _, unit := range units {
		if unit.Unit.RootWorktree == "" || unit.Unit.WorktreeRoot == "" {
			t.Errorf("unit %s has no path info: %#v", unit.UnitID, unit.Unit)
		}
		if _, ok := mgr.Get(unit.RootScopeID); !ok {
			t.Errorf("root scope %s not registered", unit.RootScopeID)
		}
	}
	if _, err := st.workUnits.Lookup("wu:beta"); err != nil {
		t.Fatalf("lookup beta: %v", err)
	}
}

func TestAttachWorkUnitsPerRepoTargets(t *testing.T) {
	repoA := workUnitWiringRepo(t)
	repoB := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Enabled = true
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	cfg.Agent.Default.WorkUnits.Repos = map[string]string{"a": repoA, "b": repoB}
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{
		{Name: "alpha", Repo: "a"},
		{Name: "beta", Repo: "b"},
	}

	st := &loopInfraStage{}
	if _, err := attachWorkUnits(st, cfg, SessionOptions{}, mgr, repoA, false); err != nil {
		t.Fatalf("attachWorkUnits: %v", err)
	}
	byID := map[string]dispatch.WorkUnit{}
	for _, unit := range st.workUnits.List() {
		byID[unit.UnitID] = unit.Unit
	}
	expect := map[string]string{"wu:alpha": repoA, "wu:beta": repoB}
	for id, wantRepo := range expect {
		unit, ok := byID[id]
		if !ok {
			t.Fatalf("missing unit %s", id)
		}
		if unit.SourceRepo != wantRepo {
			t.Errorf("%s SourceRepo = %q, want %q", id, unit.SourceRepo, wantRepo)
		}
	}
}

func TestAttachWorkUnitsBareFlagAddsToConfiguredList(t *testing.T) {
	repo := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{{Name: "alpha"}, {Name: "beta"}}

	st := &loopInfraStage{}
	if _, err := attachWorkUnits(st, cfg, SessionOptions{WorkUnitName: workUnitAutoName}, mgr, repo, false); err != nil {
		t.Fatalf("attachWorkUnits: %v", err)
	}
	if got := len(st.workUnits.List()); got != 3 {
		t.Fatalf("got %d units, want 2 configured plus bare -w", got)
	}
}

func TestAttachWorkUnitBareFlagSentinel(t *testing.T) {
	repo := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"

	st := &loopInfraStage{}
	capable, err := attachWorkUnits(st, cfg, SessionOptions{WorkUnitName: workUnitAutoName}, mgr, repo, false)
	if err != nil {
		t.Fatalf("bare -w attach: %v", err)
	}
	if !capable || st.workUnitID == "" || st.workUnitRootScopeID == "" {
		t.Errorf("bare -w did not create a capable work unit: %#v", st)
	}
}

func TestAttachWorkUnitNoopAndContainerRefusal(t *testing.T) {
	repo := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"

	st := &loopInfraStage{}
	if _, err := attachWorkUnits(st, cfg, SessionOptions{}, mgr, repo, false); err != nil {
		t.Fatalf("no-op attach: %v", err)
	}
	if st.workUnitID != "" {
		t.Errorf("no-op attach set work unit %q", st.workUnitID)
	}
	if _, err := attachWorkUnits(st, cfg, SessionOptions{WorkUnitName: "alpha"}, mgr, repo, true); err == nil {
		t.Error("a container session must refuse a work-unit root worktree")
	}
}

func TestAttachWorkUnitsDuplicateNameAcrossFlagAndConfig(t *testing.T) {
	repo := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{{Name: "alpha"}}
	st := &loopInfraStage{}
	_, err = attachWorkUnits(st, cfg, SessionOptions{WorkUnitName: "alpha"}, mgr, repo, false)
	if err == nil || !strings.Contains(err.Error(), "duplicate work unit name") {
		t.Fatalf("attachWorkUnits = %v, want duplicate name error", err)
	}
	if st.workUnits != nil {
		t.Fatal("failed attach must not leave a work-unit manager")
	}
}

func TestAttachWorkUnitsRejectsSanitizedNameCollision(t *testing.T) {
	repo := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{{Name: "Alpha"}, {Name: "alpha"}}
	st := &loopInfraStage{}
	_, err = attachWorkUnits(st, cfg, SessionOptions{}, mgr, repo, false)
	if err == nil || !strings.Contains(err.Error(), "duplicate work unit name") {
		t.Fatalf("attachWorkUnits = %v, want duplicate sanitized name error", err)
	}
	if st.workUnits != nil {
		t.Fatal("failed attach must not leave a work-unit manager")
	}
}

func TestAttachWorkUnitsUnknownRepoCleansUpEarlierUnits(t *testing.T) {
	repoA := workUnitWiringRepo(t)
	repoB := workUnitWiringRepo(t)
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	cfg.Agent.Default.WorkUnits.Repos = map[string]string{"a": repoA, "b": repoB}
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{
		{Name: "alpha", Repo: "a"},
		{Name: "beta", Repo: "not-configured"},
	}
	st := &loopInfraStage{}
	_, err = attachWorkUnits(st, cfg, SessionOptions{}, mgr, repoA, false)
	if err == nil || !strings.Contains(err.Error(), "unknown work unit repo") {
		t.Fatalf("attachWorkUnits = %v, want unknown repo error", err)
	}
	if st.workUnits != nil || st.workUnitID != "" || len(st.workUnitRootScopeIDs) != 0 {
		t.Fatalf("failed attach left state behind: %#v", st)
	}
	inv, err := dispatch.LoadWorkUnitInventory(repoA)
	if err != nil {
		t.Fatalf("load repo A inventory: %v", err)
	}
	if len(inv.List()) != 0 {
		t.Fatalf("repo A inventory leaked %d units after cleanup", len(inv.List()))
	}
	entries, err := os.ReadDir(filepath.Join(repoA, ".yaah", "work-units"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read work-unit roots: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("work-unit roots leaked after cleanup: %v", entries)
	}
}

func TestAttachWorkUnitsFromNonGitParent(t *testing.T) {
	parent := t.TempDir() // deliberately not a git worktree
	parentReal, err := filepath.EvalSymlinks(parent)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	repoA := workUnitWiringRepoInside(t, filepath.Join(parent, "backend"))
	repoB := workUnitWiringRepoInside(t, filepath.Join(parent, "frontend"))
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	cfg.Agent.Default.WorkUnits.Repos = map[string]string{"backend": "backend", "frontend": "frontend"}
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{
		{Name: "api", Repo: "backend"},
		{Name: "ui", Repo: "frontend"},
	}

	st := &loopInfraStage{}
	if _, err := attachWorkUnits(st, cfg, SessionOptions{}, mgr, parent, false); err != nil {
		t.Fatalf("attachWorkUnits from non-git parent: %v", err)
	}
	byID := map[string]dispatch.WorkUnit{}
	for _, unit := range st.workUnits.List() {
		byID[unit.UnitID] = unit.Unit
	}
	for id, want := range map[string]struct{ repo, dir string }{
		"wu:api": {repoA, "backend"},
		"wu:ui":  {repoB, "frontend"},
	} {
		unit, ok := byID[id]
		if !ok {
			t.Fatalf("missing unit %s", id)
		}
		if unit.SourceRepo != want.repo {
			t.Errorf("%s SourceRepo = %q, want %q", id, unit.SourceRepo, want.repo)
		}
		if !strings.HasPrefix(unit.RootWorktree, filepath.Join(parentReal, want.dir, ".yaah", "work-units")+string(filepath.Separator)) {
			t.Errorf("%s root worktree %q is not under %s", id, unit.RootWorktree, want.dir)
		}
	}
	for _, repo := range []string{repoA, repoB} {
		inv, err := dispatch.LoadWorkUnitInventory(repo)
		if err != nil {
			t.Fatalf("inventory in %s: %v", repo, err)
		}
		if len(inv.List()) != 1 {
			t.Errorf("repo %s has %d units, want 1", repo, len(inv.List()))
		}
	}
}

func TestAttachWorkUnitsDiscoveredRepoFromNonGitParent(t *testing.T) {
	parent := t.TempDir()
	child := workUnitWiringRepoInside(t, filepath.Join(parent, "child"))
	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	mgr := goatherd.NewScopeManager(store)
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Root = ".yaah/work-units"
	cfg.Agent.Default.WorkUnits.Discover = true
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{{Name: "api", Repo: "child"}}

	st := &loopInfraStage{}
	if _, err := attachWorkUnits(st, cfg, SessionOptions{}, mgr, parent, false); err != nil {
		t.Fatalf("attachWorkUnits with discovered repo: %v", err)
	}
	unit, err := st.workUnits.Lookup("wu:api")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if unit.Unit.SourceRepo != child {
		t.Errorf("SourceRepo = %q, want discovered %q", unit.Unit.SourceRepo, child)
	}
}

func TestLoadWorkUnitsForRecoveryRejectsCrossRepoIDCollision(t *testing.T) {
	repoA := workUnitWiringRepo(t)
	repoB := workUnitWiringRepo(t)
	ctx := context.Background()
	for _, repo := range []string{repoA, repoB} {
		inv, err := dispatch.LoadWorkUnitInventory(repo)
		if err != nil {
			t.Fatalf("load inventory: %v", err)
		}
		unit, err := inv.Create(ctx, ".yaah/work-units", "shared", "")
		if err != nil {
			t.Fatalf("create work unit: %v", err)
		}
		t.Cleanup(func() { _ = inv.Remove(ctx, unit.ID, true) })
	}
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Repos = map[string]string{"a": repoA, "b": repoB}
	if _, err := loadWorkUnitsForRecovery(cfg, repoA); err == nil || !strings.Contains(err.Error(), "exists in both") {
		t.Fatalf("loadWorkUnitsForRecovery = %v, want cross-repo ID collision error", err)
	}
}

func TestLoadWorkUnitsForRecoveryUnionsRepos(t *testing.T) {
	repoA := workUnitWiringRepo(t)
	repoB := workUnitWiringRepo(t)
	for _, repo := range []string{repoA, repoB} {
		inv, err := dispatch.LoadWorkUnitInventory(repo)
		if err != nil {
			t.Fatalf("load inventory: %v", err)
		}
		ctx := context.Background()
		unit, err := inv.Create(ctx, ".yaah/work-units", "unit-"+filepath.Base(repo), "")
		if err != nil {
			t.Fatalf("create work unit: %v", err)
		}
		t.Cleanup(func() { _ = inv.Remove(ctx, unit.ID, true) })
	}
	cfg := &config.Config{}
	cfg.Agent.Default.WorkUnits.Repos = map[string]string{"a": repoA, "b": repoB}
	units, err := loadWorkUnitsForRecovery(cfg, repoA)
	if err != nil {
		t.Fatalf("loadWorkUnitsForRecovery: %v", err)
	}
	if len(units) != 2 {
		t.Fatalf("got %d units, want 2 across both repos: %+v", len(units), units)
	}
	seen := map[string]bool{}
	for _, unit := range units {
		seen[unit.SourceRepo] = true
	}
	if !seen[repoA] || !seen[repoB] {
		t.Errorf("recovery resolver repos = %v, want both", seen)
	}
}
