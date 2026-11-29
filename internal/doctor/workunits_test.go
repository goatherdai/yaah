package doctor

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
)

func doctorRepo(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "test"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func TestCheckWorkUnitReposConfigError(t *testing.T) {
	c := CheckWorkUnitRepos(nil, errors.New("boom"))
	if c.Status != "WARN" {
		t.Errorf("status = %q, want WARN", c.Status)
	}
	if c := CheckWorkUnitRepos(nil, nil); c.Status != "WARN" {
		t.Errorf("nil config status = %q, want WARN", c.Status)
	}
}

func TestCheckWorkUnitReposNoConfig(t *testing.T) {
	c := CheckWorkUnitRepos(&config.Config{}, nil)
	if c.Status != "OK" || !strings.Contains(c.Detail, "no work units") {
		t.Errorf("check = %+v, want OK/no work units", c)
	}
}

func TestCheckWorkUnitReposRelativePathBase(t *testing.T) {
	base := t.TempDir()
	doctorRepo(t, filepath.Join(base, "backend"))
	cfg := &config.Config{}
	cfg.Agent.Default.RetainedRepoPath = base
	cfg.Agent.Default.WorkUnits.Root = config.DefaultWorkUnitsRoot
	cfg.Agent.Default.WorkUnits.Enabled = true
	cfg.Agent.Default.WorkUnits.Repos = map[string]string{"backend": "backend"}
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{{Name: "api", Repo: "backend"}}

	c := CheckWorkUnitRepos(cfg, nil)
	if c.Status != "OK" {
		t.Fatalf("check = %+v, want OK for a relative path resolved against retained_repo_path", c)
	}
	// ResolveRepos canonicalizes through cwdpath.Canonical; on macOS a temp
	// dir under /var resolves to /private/var.
	real, err := filepath.EvalSymlinks(filepath.Join(base, "backend"))
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	if !strings.Contains(c.Detail, "default "+real) {
		t.Errorf("detail = %q, want resolved default %q", c.Detail, real)
	}
}

func TestCheckWorkUnitReposInvalidUnitName(t *testing.T) {
	base := doctorRepo(t, t.TempDir())
	cfg := &config.Config{}
	cfg.Agent.Default.RetainedRepoPath = base
	cfg.Agent.Default.WorkUnits.Root = config.DefaultWorkUnitsRoot
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{{Name: "foo/bar"}}

	c := CheckWorkUnitRepos(cfg, nil)
	if c.Status != "FAIL" || !strings.Contains(c.Detail, "invalid work unit name") {
		t.Fatalf("check = %+v, want invalid-name FAIL", c)
	}
}

func TestCheckWorkUnitReposSanitizedNameCollision(t *testing.T) {
	base := doctorRepo(t, t.TempDir())
	cfg := &config.Config{}
	cfg.Agent.Default.RetainedRepoPath = base
	cfg.Agent.Default.WorkUnits.Root = config.DefaultWorkUnitsRoot
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{{Name: "Alpha"}, {Name: "alpha"}}

	c := CheckWorkUnitRepos(cfg, nil)
	if c.Status != "FAIL" || !strings.Contains(c.Detail, "duplicate work unit name") {
		t.Fatalf("check = %+v, want sanitized-name collision FAIL", c)
	}
}

func TestCheckWorkUnitReposCountsDefaultRepo(t *testing.T) {
	base := doctorRepo(t, t.TempDir())
	cfg := &config.Config{}
	cfg.Agent.Default.RetainedRepoPath = base
	cfg.Agent.Default.WorkUnits.Root = config.DefaultWorkUnitsRoot
	cfg.Agent.Default.WorkUnits.Enabled = true

	c := CheckWorkUnitRepos(cfg, nil)
	if c.Status != "OK" {
		t.Fatalf("check = %+v, want OK", c)
	}
	if !strings.HasPrefix(c.Detail, "1 repo(s) available, default ") {
		t.Errorf("detail = %q, want the default repo counted", c.Detail)
	}
}

func TestCheckWorkUnitReposInvalidRepo(t *testing.T) {
	cfg := &config.Config{}
	cfg.Agent.Default.RetainedRepoPath = t.TempDir()
	cfg.Agent.Default.WorkUnits.Root = config.DefaultWorkUnitsRoot
	cfg.Agent.Default.WorkUnits.Enabled = true
	cfg.Agent.Default.WorkUnits.Repos = map[string]string{"backend": filepath.Join(t.TempDir(), "missing")}

	c := CheckWorkUnitRepos(cfg, nil)
	if c.Status != "FAIL" {
		t.Fatalf("check = %+v, want FAIL for a non-git repo path", c)
	}
}

func TestCheckWorkUnitReposRequestedWithoutRepo(t *testing.T) {
	cfg := &config.Config{}
	cfg.Agent.Default.RetainedRepoPath = t.TempDir() // non-git launch dir
	cfg.Agent.Default.WorkUnits.Root = config.DefaultWorkUnitsRoot
	cfg.Agent.Default.WorkUnits.Enabled = true

	c := CheckWorkUnitRepos(cfg, nil)
	if c.Status != "FAIL" {
		t.Fatalf("check = %+v, want FAIL for requested work units with no repo", c)
	}
}

func TestCheckWorkUnitReposDiscovery(t *testing.T) {
	base := t.TempDir()
	doctorRepo(t, filepath.Join(base, "backend"))
	cfg := &config.Config{}
	cfg.Agent.Default.RetainedRepoPath = base
	cfg.Agent.Default.WorkUnits.Root = config.DefaultWorkUnitsRoot
	cfg.Agent.Default.WorkUnits.Discover = true
	cfg.Agent.Default.WorkUnits.Units = []config.WorkUnitSpec{{Name: "api", Repo: "backend"}}

	c := CheckWorkUnitRepos(cfg, nil)
	if c.Status != "OK" {
		t.Fatalf("check = %+v, want OK for a discovered repo reference", c)
	}
	if !strings.Contains(c.Detail, "discovery enabled") {
		t.Errorf("detail = %q, want discovery enabled", c.Detail)
	}
}
