package config

import (
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultWorkUnitsRoot is the parent directory for work-unit root worktrees.
// A relative value is resolved against the canonical repository at session
// wiring time, not against the process cwd.
const DefaultWorkUnitsRoot = ".yaah/work-units"

// WorkUnitSpec names a work unit to provision and, optionally, the named
// repo it should be cut from. A plain YAML string is shorthand for a spec
// with only Name set.
type WorkUnitSpec struct {
	Name string `yaml:"name"`
	Repo string `yaml:"repo,omitempty"`
}

func (s *WorkUnitSpec) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		s.Name = node.Value
		return nil
	}
	var raw struct {
		Name string `yaml:"name"`
		Repo string `yaml:"repo"`
	}
	if err := node.Decode(&raw); err != nil {
		return err
	}
	// A typo such as `rp:` would otherwise be silently ignored and send the
	// unit to the default repo. Reject unknown keys in the map form.
	var keys map[string]any
	if err := node.Decode(&keys); err == nil {
		for key := range keys {
			if key != "name" && key != "repo" {
				return fmt.Errorf("unknown work unit field %q", key)
			}
		}
	}
	s.Name, s.Repo = raw.Name, raw.Repo
	return nil
}

// WorkUnitsConfig configures isolated root worktrees for subagent dispatch.
// Repos maps a name to a git repository path; Units may name one of those
// repos. Discover finds repos below a non-git launch directory and merges
// them with Repos; discovered names must not collide with explicit ones.
type WorkUnitsConfig struct {
	Enabled  bool              `yaml:"enabled"`
	Root     string            `yaml:"root"`
	Units    []WorkUnitSpec    `yaml:"units"`
	Repos    map[string]string `yaml:"repos"`
	Discover bool              `yaml:"discover"`
}

func normalizeWorkUnits(w *WorkUnitsConfig) {
	if w.Root == "" {
		w.Root = DefaultWorkUnitsRoot
	}
	w.Root = expandHomeDir(w.Root)
	for name, path := range w.Repos {
		w.Repos[name] = expandHomeDir(path)
	}
}

func validateWorkUnits(w WorkUnitsConfig) []string {
	if w.Root == "" {
		// A hand-built or zero-value Config has no root yet; Load and
		// normalizeWorkUnits supply DefaultWorkUnitsRoot.
		return nil
	}
	if w.Root == string(filepath.Separator) {
		return []string{"agents.default.work_units.root must not be the filesystem root"}
	}
	if !filepath.IsAbs(w.Root) {
		cleaned := filepath.Clean(w.Root)
		if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
			return []string{"agents.default.work_units.root must stay inside the repository or be absolute"}
		}
	}
	for name, path := range w.Repos {
		if name == "" || path == "" {
			return []string{"agents.default.work_units.repos keys and paths must not be empty"}
		}
	}
	// A unit may reference a discovered repo whose name is unknowable until
	// session wiring; RepoForUnit rejects genuinely unknown names there.
	seen := make(map[string]bool, len(w.Units))
	for i, unit := range w.Units {
		if unit.Name == "" {
			return []string{fmt.Sprintf("agents.default.work_units.units[%d] must not be empty", i)}
		}
		if seen[unit.Name] {
			return []string{fmt.Sprintf("agents.default.work_units.units has duplicate %q", unit.Name)}
		}
		seen[unit.Name] = true
	}
	return nil
}
