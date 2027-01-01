package runner

import (
	"path/filepath"

	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/yaahhome"
)

// RoleDescriptionsFor maps each role name to a one-line description (or
// specialty fallback) drawn from reg, the session's own role registry
// (yaah-1000). Used to populate the role parameter description of the
// delegate schema so the orchestrator can choose a role without calling
// list_subagents. Primary-only roles are excluded (yaah-21uk.4): the delegate
// surface never mentions them.
func RoleDescriptionsFor(reg *subagent.RoleRegistry, roleNames []string) map[string]string {
	descs := make(map[string]string, len(roleNames))
	for _, name := range reg.DelegatableRoles(roleNames) {
		p := reg.ProfileFor(subagent.SubAgentRole(name))
		if p.Description != "" {
			descs[name] = p.Description
		} else if p.Specialty != "" {
			descs[name] = p.Specialty
		}
	}
	return descs
}

// BuiltinRoleFiles reads the embedded roles/*.md files shipped in the
// binary and returns them keyed by file name (e.g. "worker.md").
func BuiltinRoleFiles() map[string][]byte {
	entries, err := prompts.BuiltinRolesFS.ReadDir("roles")
	if err != nil {
		return nil
	}
	files := make(map[string][]byte, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, _ := prompts.BuiltinRolesFS.ReadFile("roles/" + e.Name())
		files[e.Name()] = data
	}
	return files
}

// RoleSearchPaths returns directories to scan for user-defined role
// definitions. Mirrors the skill search hierarchy: project-level
// (walked up from cwd) then user-level (~/.agents/roles/ in the real
// home dir — the cross-tool convention, not ~/.yaah).
func RoleSearchPaths(cwd string) []string {
	var dirs []string
	for dir := cwd; ; dir = filepath.Dir(dir) {
		dirs = append(dirs, filepath.Join(dir, ".agents", "roles"))
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	// The user tier is optional: an unresolvable real home skips it rather
	// than adding a roles path relative to the working directory.
	userHome, err := yaahhome.UserDir()
	if err == nil {
		dirs = append(dirs, filepath.Join(userHome, ".agents", "roles"))
	}
	return dirs
}
