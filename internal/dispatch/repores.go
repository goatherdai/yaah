package dispatch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/cwdpath"
)

// WorkUnitDiscoveryDepth is the maximum depth below the launch directory
// scanned for candidate repositories.
const WorkUnitDiscoveryDepth = 3

// RepoSet is the set of repositories a work-unit session may target. Default
// is used when a unit does not name a repo; Named holds explicit and
// discovered repos by their short name.
type RepoSet struct {
	Default string
	Named   map[string]string
}

// CanonicalRepoRoot resolves a path to the root of the git worktree that
// contains it. Git's own answer is authoritative: a .git file can mark a
// linked worktree, while a bare .git directory check cannot.
func CanonicalRepoRoot(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("empty repository path")
	}
	cmd := exec.Command("git", "-C", path, "rev-parse", "--path-format=absolute", "--show-toplevel")
	out, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("%s is not inside a git worktree: %s", path, detail)
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", fmt.Errorf("git returned an empty worktree root for %s", path)
	}
	return cwdpath.Canonical(root)
}

// DiscoverRepos walks downward from root and returns the distinct git
// worktree roots found within maxDepth directories. Local harness state and
// nested dispatch worktrees are skipped so a repo-wide scan cannot pick up
// yaah's own scratch checkouts. Symlinked directories are followed safely via
// canonical paths and the visited set.
func DiscoverRepos(root string, maxDepth int) ([]string, error) {
	abs, err := cwdpath.Canonical(root)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	valid := make(map[string]bool)
	var visit func(string, int) error
	visit = func(dir string, depth int) error {
		canonical, err := cwdpath.Canonical(dir)
		if err != nil || seen[canonical] {
			return nil
		}
		seen[canonical] = true
		isRepo := false
		if _, err := os.Stat(filepath.Join(canonical, ".git")); err == nil {
			if repo, err := CanonicalRepoRoot(canonical); err == nil {
				isRepo = true
				seen[repo] = true
				valid[repo] = true
			}
		}
		// A repo root is a boundary: nested worktrees are not separate
		// targets for work units cut from it.
		if isRepo || depth >= maxDepth {
			return nil
		}
		entries, err := os.ReadDir(canonical)
		if err != nil {
			return nil // unreadable directory is not a discovery failure
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" {
				continue
			}
			// Known directories and symlinks need no stat. Type() is 0 both
			// for regular files and where d_type is unavailable, so Info()
			// lstats those entries to avoid skipping a real directory.
			if typ := entry.Type(); typ != 0 {
				if !typ.IsDir() && typ&os.ModeSymlink == 0 {
					continue
				}
			} else if info, err := entry.Info(); err == nil && !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				continue // regular files cannot be repository roots
			}
			if err := visit(filepath.Join(canonical, name), depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(abs, 0); err != nil {
		return nil, err
	}
	// Only roots that git confirmed are discoverable: a stray .git marker
	// must not become a repo a unit can target.
	out := make([]string, 0, len(valid))
	for path := range valid {
		out = append(out, path)
	}
	sort.Strings(out)
	return out, nil
}

// ResolveRepos builds the repo set for a session. Default precedence is the
// supplied repo, then the launch repo, then the first discovered repo when
// discovery is enabled, then the alphabetically first named repo. Explicit
// named repos are never overwritten by discovered entries; a name collision
// is an error.
func ResolveRepos(launchDir, defaultRepo string, cfg config.WorkUnitsConfig) (RepoSet, error) {
	set := RepoSet{Named: make(map[string]string)}
	// Named repo paths may be relative to the launch directory, and discovery
	// requires an absolute root. Normalize both bases once so they agree.
	if launchDir != "" {
		abs, err := filepath.Abs(launchDir)
		if err != nil {
			return set, fmt.Errorf("work unit launch path: %w", err)
		}
		launchDir = abs
	}
	if defaultRepo != "" {
		abs, err := filepath.Abs(defaultRepo)
		if err != nil {
			return set, fmt.Errorf("work unit default repo path: %w", err)
		}
		defaultRepo = abs
	}
	for name, raw := range cfg.Repos {
		path := raw
		if !filepath.IsAbs(path) {
			path = filepath.Join(launchDir, path)
		}
		repo, err := CanonicalRepoRoot(path)
		if err != nil {
			return set, fmt.Errorf("work unit repo %s: %w", name, err)
		}
		set.Named[name] = repo
	}

	for _, candidate := range []string{defaultRepo, launchDir} {
		if candidate == "" {
			continue
		}
		if repo, err := CanonicalRepoRoot(candidate); err == nil {
			set.Default = repo
			break
		}
	}

	var discovered []string
	if cfg.Discover {
		var err error
		discovered, err = DiscoverRepos(launchDir, WorkUnitDiscoveryDepth)
		if err != nil {
			return set, fmt.Errorf("discover work unit repos: %w", err)
		}
		for _, repo := range discovered {
			name := filepath.Base(repo)
			if existing, ok := set.Named[name]; ok && existing != repo {
				return set, fmt.Errorf("work unit repo name %q is ambiguous: %s and %s; rename or remove one", name, existing, repo)
			}
			set.Named[name] = repo
		}
		if set.Default == "" && len(discovered) > 0 {
			set.Default = discovered[0]
		}
	}

	if set.Default == "" {
		names := make([]string, 0, len(set.Named))
		for name := range set.Named {
			names = append(names, name)
		}
		sort.Strings(names)
		if len(names) > 0 {
			set.Default = set.Named[names[0]]
		}
	}
	if set.Default == "" {
		return set, fmt.Errorf("no repository for work units: set work_units.repos, enable work_units.discover, or launch from a git worktree")
	}
	return set, nil
}

// RepoForUnit resolves the repository a named unit targets.
func (s RepoSet) RepoForUnit(spec config.WorkUnitSpec) (string, error) {
	if spec.Repo == "" {
		if s.Default == "" {
			return "", fmt.Errorf("no repository available for work unit %q", spec.Name)
		}
		return s.Default, nil
	}
	if repo, ok := s.Named[spec.Repo]; ok {
		return repo, nil
	}
	return "", fmt.Errorf("unknown work unit repo %q", spec.Repo)
}
