package dispatch

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/config"
)

func TestValidateWorkUnitSpecs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		specs   []config.WorkUnitSpec
		wantErr string
	}{
		{"valid", []config.WorkUnitSpec{{Name: "alpha"}, {Name: "beta"}}, ""},
		{"auto name", []config.WorkUnitSpec{{}}, ""},
		{"case collision", []config.WorkUnitSpec{{Name: "Alpha"}, {Name: "alpha"}}, "duplicate work unit name"},
		{"path is invalid", []config.WorkUnitSpec{{Name: "foo/bar"}}, "invalid work unit name"},
		{"reserved is invalid", []config.WorkUnitSpec{{Name: "CON"}}, "invalid work unit name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateWorkUnitSpecs(tc.specs)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateWorkUnitSpecs = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("ValidateWorkUnitSpecs = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func workUnitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repo := t.TempDir()
	runGit(t, repo, "init", "-q")
	runGit(t, repo, "config", "user.email", "t@example.com")
	runGit(t, repo, "config", "user.name", "test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-q", "-m", "init")
	return repo
}

func TestWorkUnitCreateAndPersist(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}

	u, err := inv.Create(context.Background(), "", "alpha", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if u.ID != "wu:alpha" || u.Name != "alpha" {
		t.Errorf("identity = %q/%q, want wu:alpha/alpha", u.ID, u.Name)
	}
	canonicalRepo := mustCanonicalDir(t, repo)
	if u.SourceRepo != canonicalRepo {
		t.Errorf("SourceRepo = %q, want %q", u.SourceRepo, canonicalRepo)
	}
	if _, err := os.Stat(filepath.Join(u.RootWorktree, ".git")); err != nil {
		t.Errorf("root worktree missing .git marker: %v", err)
	}
	wantRoot := filepath.Join(u.RootWorktree, ".yaah", "goatherd-worktrees")
	if u.WorktreeRoot != wantRoot {
		t.Errorf("WorktreeRoot = %q, want %q", u.WorktreeRoot, wantRoot)
	}
	if u.Strategy != WorkUnitStrategyGit || u.Status != WorkUnitStatusActive {
		t.Errorf("strategy/status = %q/%q", u.Strategy, u.Status)
	}
	if !recovery.IsRegisteredWorktree(context.Background(), repo, u.RootWorktree) {
		t.Error("root worktree is not registered with the source repo")
	}

	exclude, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if err != nil {
		t.Fatalf("read info/exclude: %v", err)
	}
	for _, pattern := range []string{".yaah/work-units/", ".yaah/goatherd-worktrees/", ".yaah/work-units.json"} {
		if !strings.Contains(string(exclude), pattern) {
			t.Errorf("info/exclude missing %q:\n%s", pattern, exclude)
		}
	}

	reloaded, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("reload inventory: %v", err)
	}
	got, ok := reloaded.Get(u.ID)
	if !ok || got.RootWorktree != u.RootWorktree {
		t.Errorf("reloaded unit = %#v, ok=%v", got, ok)
	}
}

func TestWorkUnitNameCollisionAndAutoName(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	first, err := inv.Create(context.Background(), "", "alpha", "")
	if err != nil {
		t.Fatalf("first Create: %v", err)
	}
	second, err := inv.Create(context.Background(), "", "alpha", "")
	if err != nil {
		t.Fatalf("second Create: %v", err)
	}
	if first.ID == second.ID || first.RootWorktree == second.RootWorktree {
		t.Errorf("collision reused identity: %#v vs %#v", first, second)
	}
	if second.ID != "wu:alpha-2" {
		t.Errorf("second ID = %q, want wu:alpha-2", second.ID)
	}
	auto, err := inv.Create(context.Background(), "", "", "")
	if err != nil {
		t.Fatalf("auto Create: %v", err)
	}
	if !strings.HasPrefix(auto.ID, "wu:wu-") {
		t.Errorf("auto ID = %q, want wu:wu-*", auto.ID)
	}
	if got := len(inv.List()); got != 3 {
		t.Errorf("List length = %d, want 3", got)
	}
}

func TestWorkUnitBootstrap(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	command := `printf '%s|%s' "$YAAH_WORKUNIT_BASE" "$YAAH_WORKUNIT_PATH" > boot.txt`
	if runtime.GOOS == "windows" {
		command = `$env:YAAH_WORKUNIT_BASE + '|' + $env:YAAH_WORKUNIT_PATH | Set-Content boot.txt`
	}
	u, err := inv.Create(context.Background(), "", "boot", command)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(u.RootWorktree, "boot.txt"))
	if err != nil {
		t.Fatalf("read bootstrap output: %v", err)
	}
	if !strings.Contains(string(data), u.RootWorktree) || !strings.Contains(string(data), u.SourceRepo) {
		t.Errorf("bootstrap env missing paths: %s", data)
	}

	if _, err := inv.Create(context.Background(), "", "broken", "exit 7"); err == nil {
		t.Error("failing bootstrap should fail creation")
	}
	if _, ok := inv.Get("wu:broken"); ok {
		t.Error("failed bootstrap left a registered work unit")
	}
	if _, err := os.Stat(filepath.Join(mustCanonicalDir(t, repo), ".yaah", "work-units", "broken")); !os.IsNotExist(err) {
		t.Errorf("failed bootstrap left a worktree behind: %v", err)
	}
}

func TestWorkUnitRefreshPrunesMissing(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	u, err := inv.Create(context.Background(), "", "stale", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := os.RemoveAll(u.RootWorktree); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	runGit(t, repo, "worktree", "prune")

	units, err := inv.Refresh(context.Background())
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if len(units) != 0 {
		t.Errorf("Refresh kept stale units: %#v", units)
	}
	reloaded, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(reloaded.List()) != 0 {
		t.Error("stale units persisted after Refresh")
	}
}

func TestWorkUnitRemoveRequiresForceWhenDirty(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	u, err := inv.Create(context.Background(), "", "dirty", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := os.WriteFile(filepath.Join(u.RootWorktree, "change.txt"), []byte("work\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := inv.Remove(context.Background(), u.ID, false); !errors.Is(err, ErrWorkUnitDirty) {
		t.Fatalf("Remove(dirty, false) = %v, want ErrWorkUnitDirty", err)
	}
	if err := inv.Remove(context.Background(), u.ID, true); err != nil {
		t.Fatalf("Remove(dirty, true): %v", err)
	}
	if _, err := os.Stat(u.RootWorktree); !os.IsNotExist(err) {
		t.Errorf("worktree still on disk after force remove: %v", err)
	}
	if len(inv.List()) != 0 {
		t.Error("removed unit still in inventory")
	}
	if err := inv.Remove(context.Background(), u.ID, true); !errors.Is(err, ErrWorkUnitNotFound) {
		t.Errorf("second Remove = %v, want ErrWorkUnitNotFound", err)
	}
}

func TestWorkUnitDirtyIgnoresNestedWorktreeRoot(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	u, err := inv.Create(context.Background(), "", "nested", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	nested := filepath.Join(u.RootWorktree, ".yaah", "goatherd-worktrees", "demo")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(nested, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	dirty, err := workUnitDirty(context.Background(), u.RootWorktree)
	if err != nil {
		t.Fatalf("workUnitDirty: %v", err)
	}
	if dirty {
		t.Error("nested worktree root should be excluded from the dirty check")
	}
}

func TestWorkUnitCreateRequiresGitRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	inv, err := LoadWorkUnitInventory(t.TempDir())
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	if _, err := inv.Create(context.Background(), "", "no-repo", ""); err == nil || !strings.Contains(err.Error(), "git repository") {
		t.Fatalf("Create on non-repo = %v, want git-repository error", err)
	}
}

func mustCanonicalDir(t *testing.T, path string) string {
	t.Helper()
	got, err := canonicalPath(path)
	if err != nil {
		t.Fatalf("canonicalDir: %v", err)
	}
	return got
}
