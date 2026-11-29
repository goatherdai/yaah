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
	if _, err := attachWorkUnit(st, cfg, SessionOptions{WorkUnitName: "alpha"}, mgr, repo, false); err == nil {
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
	if _, err := attachWorkUnit(st, cfg, SessionOptions{WorkUnitName: "alpha"}, mgr, repo, false); err != nil {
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
	if _, err := attachWorkUnit(second, cfg, SessionOptions{WorkUnitName: "alpha"}, mgr, repo, false); err != nil {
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
	if _, err := attachWorkUnit(st, cfg, SessionOptions{ResumeSessionID: "sess-1"}, mgr, repo, false); err == nil {
		t.Error("work_units.enabled with --resume should be refused")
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
	capable, err := attachWorkUnit(st, cfg, SessionOptions{WorkUnitName: workUnitAutoName}, mgr, repo, false)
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
	if _, err := attachWorkUnit(st, cfg, SessionOptions{}, mgr, repo, false); err != nil {
		t.Fatalf("no-op attach: %v", err)
	}
	if st.workUnitID != "" {
		t.Errorf("no-op attach set work unit %q", st.workUnitID)
	}
	if _, err := attachWorkUnit(st, cfg, SessionOptions{WorkUnitName: "alpha"}, mgr, repo, true); err == nil {
		t.Error("a container session must refuse a work-unit root worktree")
	}
}
