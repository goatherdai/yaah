package runner

import (
	"fmt"

	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/tools"
)

// SubAgentRoleResolver adapts ONE session's subagent.RoleRegistry to the
// tools.RoleResolver interface. This is the bridge that lets the tools
// package access role metadata without importing subagent, breaking the
// design-level import cycle (tools → subagent → ...).
//
// Reg is the SESSION's registry — built by the composition root from that
// session's own role search directories plus the built-in files — never the
// process-wide default: a reload driven by one session's role tool or
// hot-reload watcher must touch only that session's roles (yaah-1000,
// yaah-nkdc).
type SubAgentRoleResolver struct {
	// Reg is the registry every method here reads and reloads. Nil — a
	// resolver built with no session behind it — answers "no roles" rather
	// than reaching for the process-wide registry.
	Reg *subagent.RoleRegistry
}

// Compile-time check: SubAgentRoleResolver satisfies tools.RoleResolver.
var _ tools.RoleResolver = SubAgentRoleResolver{}

// RoleNames returns all registered role names from this resolver's registry.
func (r SubAgentRoleResolver) RoleNames() []string {
	if r.Reg == nil {
		return nil
	}
	return r.Reg.Names()
}

// ConvertContractFields translates subagent.ContractField values to the
// tools-package-local ContractField type. This is the single conversion
// site — both the ListSubAgentsTool wiring (cmd/yaah) and the
// SubAgentRoleResolver use this function to avoid drift.
func ConvertContractFields(fields []subagent.ContractField) []tools.ContractField {
	out := make([]tools.ContractField, len(fields))
	for i, f := range fields {
		out[i] = tools.ContractField{Name: f.Name, Kind: f.Kind}
	}
	return out
}

// ListRoles converts all registered role definitions from the subagent
// package format to the tools-package-local RoleEntry format.
func (r SubAgentRoleResolver) ListRoles() []tools.RoleEntry {
	if r.Reg == nil {
		return nil
	}
	entries := r.Reg.List()
	out := make([]tools.RoleEntry, 0, len(entries))
	for role, def := range entries {
		out = append(out, tools.RoleEntry{
			Name:        string(role),
			DisplayName: def.DisplayName,
			Specialty:   def.Specialty,
			Description: def.Description,
			Contract: tools.RoleContract{
				Heading: def.Contract.Heading,
				Fields:  ConvertContractFields(def.Contract.Fields),
			},
			Tools: def.Tools,
			Mode:  def.Mode,
		})
	}
	return out
}

// ReloadRoles rebuilds THIS resolver's registry in place from the given
// built-in files and on-disk directories. The registry pointer stays the
// same, so every holder of the session's registry — the dispatch path, the
// role tool, the hot-reload watcher — picks up the change without re-reading
// it, and no other session is affected.
func (r SubAgentRoleResolver) ReloadRoles(builtinFiles map[string][]byte, searchDirs []string) error {
	if r.Reg == nil {
		return fmt.Errorf("role reload: the resolver carries no role registry")
	}
	return r.Reg.Reload(builtinFiles, searchDirs)
}

// roleProfileFrom returns the runtime profile for role from the given
// session registry. The GLOBAL role registry is deliberately never consulted:
// a dispatch resolves its roles against its own session's registry
// (yaah-1000). A nil registry resolves the zero profile — ProfileFor is
// nil-receiver safe — so a hand-built dispatch still behaves.
func roleProfileFrom(reg *subagent.RoleRegistry, role subagent.SubAgentRole) subagent.RoleProfile {
	return reg.ProfileFor(role)
}

// roleGuidanceFrom returns the role-specific prompt body for role from the
// given session registry ("" for an unknown role, or a nil registry).
func roleGuidanceFrom(reg *subagent.RoleRegistry, role subagent.SubAgentRole) string {
	return reg.Guidance(role)
}
