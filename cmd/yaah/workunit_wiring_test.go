package yaah

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/dispatch"
)

func workUnitWiringRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repo := t.TempDir()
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
	return repo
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
	cfg.Agent.Default.WorkUnits.Units = []string{"alpha", "beta"}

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
	cfg.Agent.Default.WorkUnits.Units = []string{"alpha", "beta"}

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
