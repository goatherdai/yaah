package config

import (
	"fmt"
	"path/filepath"
	"strings"
)

// DefaultWorkUnitsRoot is the parent directory for work-unit root worktrees.
// A relative value is resolved against the canonical repository at session
// wiring time, not against the process cwd.
const DefaultWorkUnitsRoot = ".yaah/work-units"

// WorkUnitsConfig configures isolated root worktrees for subagent dispatch.
// Enabling it binds every retained dispatch to a per-session root worktree
// instead of the process cwd's repository.
type WorkUnitsConfig struct {
	Enabled bool     `yaml:"enabled"`
	Root    string   `yaml:"root"`
	Units   []string `yaml:"units"`
}

func normalizeWorkUnits(w *WorkUnitsConfig) {
	if w.Root == "" {
		w.Root = DefaultWorkUnitsRoot
	}
	w.Root = expandHomeDir(w.Root)
}

func validateWorkUnits(w WorkUnitsConfig) []string {
	if w.Root == "" {
		// A hand-built or zero-value Config has no root yet; Load and
		// normalizeWorkUnits supply DefaultWorkUnitsRoot. There is nothing
		// contradictory to reject here.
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
	seen := make(map[string]bool, len(w.Units))
	for i, name := range w.Units {
		if name == "" {
			return []string{fmt.Sprintf("agents.default.work_units.units[%d] must not be empty", i)}
		}
		if seen[name] {
			return []string{fmt.Sprintf("agents.default.work_units.units has duplicate %q", name)}
		}
		seen[name] = true
	}
	return nil
}
