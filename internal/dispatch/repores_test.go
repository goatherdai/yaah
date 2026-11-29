package dispatch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
)

// TestLocateRepoDistinguishesCheckoutsFromRepositories pins the two facts the
// delegate prompt gate compares: linked worktrees of one repository share
// CommonDir while their TopLevel differs, and two repositories share neither.
func TestLocateRepoDistinguishesCheckoutsFromRepositories(t *testing.T) {
	parent := t.TempDir()
	repo := gitRepoAt(t, filepath.Join(parent, "main"))
	other := gitRepoAt(t, filepath.Join(parent, "other"))
	linked := filepath.Join(parent, "linked")
	cmd := exec.Command("git", "worktree", "add", "-q", linked, "HEAD")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git worktree add: %v\n%s", err, out)
	}
	canonicalLinked, err := CanonicalRepoRoot(linked)
	if err != nil {
		t.Fatalf("CanonicalRepoRoot(linked): %v", err)
	}

	mainLoc, err := LocateRepo(repo)
	if err != nil {
		t.Fatalf("LocateRepo(repo): %v", err)
	}
	if mainLoc.TopLevel != repo {
		t.Errorf("TopLevel = %q, want %q", mainLoc.TopLevel, repo)
	}
	otherLoc, err := LocateRepo(other)
	if err != nil {
		t.Fatalf("LocateRepo(other): %v", err)
	}
	if otherLoc.CommonDir == mainLoc.CommonDir {
		t.Errorf("two repositories share CommonDir %q", mainLoc.CommonDir)
	}

	linkedLoc, err := LocateRepo(linked)
	if err != nil {
		t.Fatalf("LocateRepo(linked): %v", err)
	}
	if linkedLoc.TopLevel != canonicalLinked || linkedLoc.TopLevel == mainLoc.TopLevel {
		t.Errorf("linked TopLevel = %q, want %q (distinct from %q)", linkedLoc.TopLevel, canonicalLinked, mainLoc.TopLevel)
	}
	if linkedLoc.CommonDir != mainLoc.CommonDir {
		t.Errorf("linked CommonDir = %q, want the shared %q", linkedLoc.CommonDir, mainLoc.CommonDir)
	}

	// A subdirectory resolves to its repository, which is why a caller that
	// wants the TOP LEVEL must compare it against the path it was given.
	sub := filepath.Join(repo, "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}
	subLoc, err := LocateRepo(sub)
	if err != nil {
		t.Fatalf("LocateRepo(subdir): %v", err)
	}
	if subLoc != mainLoc {
		t.Errorf("subdirectory location = %#v, want %#v", subLoc, mainLoc)
	}

	if _, err := LocateRepo(t.TempDir()); err == nil {
		t.Error("a directory outside any worktree must not resolve to a repository")
	}
	if _, err := LocateRepo(""); err == nil {
		t.Error("an empty path must be an error")
	}
}

func gitRepoAt(t *testing.T, dir string) string {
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
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", "-q", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	root, err := CanonicalRepoRoot(dir)
	if err != nil {
		t.Fatalf("CanonicalRepoRoot: %v", err)
	}
	return root
}

func TestResolveReposNamedAndDiscovery(t *testing.T) {
	parent := t.TempDir() // not a git repo
	one := gitRepoAt(t, filepath.Join(parent, "one"))
	two := gitRepoAt(t, filepath.Join(parent, "two"))

	set, err := ResolveRepos(parent, "", config.WorkUnitsConfig{
		Repos:    map[string]string{"one": one, "two": two},
		Discover: true,
	})
	if err != nil {
		t.Fatalf("ResolveRepos: %v", err)
	}
	if set.Named["one"] != one || set.Named["two"] != two {
		t.Fatalf("set = %#v", set)
	}
	if set.Default != one { // "one" sorts before "two"
		t.Fatalf("Default = %q, want %q", set.Default, one)
	}
	repo, err := set.RepoForUnit(config.WorkUnitSpec{Name: "x", Repo: "two"})
	if err != nil || repo != two {
		t.Fatalf("RepoForUnit(named) = %q, %v", repo, err)
	}
	repo, err = set.RepoForUnit(config.WorkUnitSpec{Name: "x"})
	if err != nil || repo != set.Default {
		t.Fatalf("RepoForUnit(default) = %q, %v", repo, err)
	}
	if _, err := set.RepoForUnit(config.WorkUnitSpec{Name: "x", Repo: "missing"}); err == nil {
		t.Error("unknown repo should fail")
	}

	found, err := DiscoverRepos(parent, 2)
	if err != nil {
		t.Fatalf("DiscoverRepos: %v", err)
	}
	seen := map[string]bool{}
	for _, repo := range found {
		seen[repo] = true
	}
	if !seen[one] || !seen[two] {
		t.Errorf("discovered = %v, want both repos", found)
	}
}

func TestResolveReposDefaultPrecedence(t *testing.T) {
	parent := t.TempDir()
	launch := gitRepoAt(t, filepath.Join(parent, "zapp"))
	aaa := gitRepoAt(t, filepath.Join(parent, "aaa"))
	cfg := config.WorkUnitsConfig{Repos: map[string]string{"aaa": aaa}}

	// The supplied repo wins, even when a named repo sorts earlier.
	set, err := ResolveRepos(launch, aaa, cfg)
	if err != nil {
		t.Fatalf("ResolveRepos(supplied): %v", err)
	}
	if set.Default != aaa {
		t.Errorf("supplied default = %q, want %q", set.Default, aaa)
	}

	// Without a supplied repo the launch worktree wins over named repos.
	set, err = ResolveRepos(launch, "", cfg)
	if err != nil {
		t.Fatalf("ResolveRepos(launch): %v", err)
	}
	if set.Default != launch {
		t.Errorf("launch default = %q, want %q", set.Default, launch)
	}

	// An invalid supplied repo falls through to the launch worktree.
	set, err = ResolveRepos(launch, filepath.Join(parent, "nope"), cfg)
	if err != nil {
		t.Fatalf("ResolveRepos(fallback): %v", err)
	}
	if set.Default != launch {
		t.Errorf("fallback default = %q, want %q", set.Default, launch)
	}
}

func TestResolveReposDiscoveryDisabled(t *testing.T) {
	parent := t.TempDir()
	child := gitRepoAt(t, filepath.Join(parent, "child"))
	set, err := ResolveRepos(parent, "", config.WorkUnitsConfig{Repos: map[string]string{"named": child}})
	if err != nil {
		t.Fatalf("ResolveRepos: %v", err)
	}
	if _, err := set.RepoForUnit(config.WorkUnitSpec{Name: "x", Repo: "child"}); err == nil {
		t.Error("discovered name must not be registered when discovery is disabled")
	}
	if _, err := ResolveRepos(parent, "", config.WorkUnitsConfig{}); err == nil {
		t.Error("non-git launch dir with discovery disabled and no repos must fail")
	}
}

func TestResolveReposExplicitNameCollisionFails(t *testing.T) {
	parent := t.TempDir()
	trusted := gitRepoAt(t, filepath.Join(parent, "trusted"))
	gitRepoAt(t, filepath.Join(parent, "backend")) // discovered under the explicit name
	_, err := ResolveRepos(parent, "", config.WorkUnitsConfig{
		Repos:    map[string]string{"backend": trusted},
		Discover: true,
	})
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ResolveRepos = %v, want ambiguous repo name error rather than a silent redirect", err)
	}

	// With discovery off, the explicit mapping is all that exists.
	set, err := ResolveRepos(parent, "", config.WorkUnitsConfig{
		Repos: map[string]string{"backend": trusted},
	})
	if err != nil {
		t.Fatalf("ResolveRepos(discover off): %v", err)
	}
	if set.Named["backend"] != trusted {
		t.Fatalf("explicit repo was overwritten: %q, want %q", set.Named["backend"], trusted)
	}
}

func TestResolveReposDuplicateDiscoveredNamesFail(t *testing.T) {
	parent := t.TempDir()
	gitRepoAt(t, filepath.Join(parent, "a", "backend"))
	gitRepoAt(t, filepath.Join(parent, "b", "backend"))
	_, err := ResolveRepos(parent, "", config.WorkUnitsConfig{Discover: true})
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ResolveRepos = %v, want ambiguous repo name error", err)
	}
}

func TestResolveReposRelativeNamedPath(t *testing.T) {
	parent := t.TempDir()
	child := gitRepoAt(t, filepath.Join(parent, "child"))
	set, err := ResolveRepos(parent, "", config.WorkUnitsConfig{
		Repos: map[string]string{"child": "child"},
	})
	if err != nil {
		t.Fatalf("ResolveRepos: %v", err)
	}
	if set.Named["child"] != child {
		t.Errorf("relative repo = %q, want %q", set.Named["child"], child)
	}
}

func TestDiscoverReposDepthAndSymlink(t *testing.T) {
	parent := t.TempDir()
	shallow := gitRepoAt(t, filepath.Join(parent, "shallow"))
	deep := gitRepoAt(t, filepath.Join(parent, "a", "b", "c", "deep"))

	found, err := DiscoverRepos(parent, 3)
	if err != nil {
		t.Fatalf("DiscoverRepos: %v", err)
	}
	seen := map[string]bool{}
	for _, repo := range found {
		seen[repo] = true
	}
	if !seen[shallow] {
		t.Errorf("shallow repo missing from %v", found)
	}
	if seen[deep] {
		t.Errorf("repo below depth limit found: %v", found)
	}

	link := filepath.Join(parent, "linked-"+filepath.Base(shallow))
	if err := os.Symlink(shallow, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	found, err = DiscoverRepos(parent, 1)
	if err != nil {
		t.Fatalf("DiscoverRepos(symlink): %v", err)
	}
	for _, repo := range found {
		if repo == shallow {
			return // symlinked repo resolved to its canonical path
		}
	}
	t.Errorf("symlinked repo not discovered: %v", found)
}

func TestDiscoverReposSkipsInvalidGitMarkers(t *testing.T) {
	parent := t.TempDir()
	good := gitRepoAt(t, filepath.Join(parent, "good"))
	corrupt := filepath.Join(parent, "corrupt")
	if err := os.MkdirAll(filepath.Join(corrupt, ".git"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(corrupt, ".git", "HEAD"), []byte("garbage"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	found, err := DiscoverRepos(parent, WorkUnitDiscoveryDepth)
	if err != nil {
		t.Fatalf("DiscoverRepos: %v", err)
	}
	if len(found) != 1 || found[0] != good {
		t.Fatalf("discovered = %v, want only the valid repo %q", found, good)
	}
}

func TestResolveReposRelativeLaunchDirWithDiscovery(t *testing.T) {
	parent := t.TempDir()
	gitRepoAt(t, filepath.Join(parent, "child"))
	// A relative base can span drives on Windows, so use "." from inside it
	// instead of deriving a relative path from the package directory.
	t.Chdir(parent)
	set, err := ResolveRepos(".", "", config.WorkUnitsConfig{Discover: true})
	if err != nil {
		t.Fatalf("ResolveRepos(relative launch dir): %v", err)
	}
	if _, err := set.RepoForUnit(config.WorkUnitSpec{Name: "x", Repo: "child"}); err != nil {
		t.Errorf("discovered repo not addressable: %v", err)
	}
}

func TestResolveReposNoRepoFails(t *testing.T) {
	if _, err := ResolveRepos(t.TempDir(), "", config.WorkUnitsConfig{}); err == nil {
		t.Error("non-git launch dir with no repos should fail")
	}
}
