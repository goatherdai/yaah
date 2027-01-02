package subagent

import (
	"time"

	"github.com/goatherdai/yaah/internal/permissions"
)

// SubAgentRole identifies the profile a sub-agent runs under. The role
// determines which tools the sub-agent has access to, its iteration
// budget, its default timeout, and how deeply it may nest further
// sub-agents. Every sub-agent runs under an explicit registered role;
// there is no default role.
type SubAgentRole string

// RoleProfile describes the capabilities and limits of a sub-agent
// role. Profiles are derived from parsed RoleDef entries in a
// RoleRegistry.
type RoleProfile struct {
	DisplayName string
	Specialty   string
	Description string
	Contract    ContractDef
	Tools       []string
	// Output is the dispatch output contract: "report" or "proposal".
	// Empty means proposal (lane routing, see lane.go).
	Output string
	// Mode is the agent capability (yaah-21uk D1): "primary" is
	// orchestrator-eligible, "subagent" delegate-only, "all" both.
	// Always populated — roleDefFrom normalizes a missing key to "all"
	// (parity W3) and an unknown value, fail-closed, to "subagent".
	Mode string
	// SystemReplace mirrors the role file's `system: replace` (parity
	// W2): a session running this role as its persona binds the body as
	// the identity layer. Normalized on load — see roleDefFrom.
	SystemReplace bool
	// Provider/Model/Temperature/TopP are the role's routing and
	// sampling (parity W1): dispatch resolves provider/model as
	// per-call > config role entry > these fields > parent session
	// model > config default; sampling passes through to the request.
	Provider      string
	Model         string
	Temperature   *float64
	TopP          *float64
	MaxLoopCycles int
	MinLoopCycles int // per-call overrides may not go below; 0 = none
	MaxToolTurns  int
	MinToolTurns  int // per-call overrides may not go below; 0 = none
	JSONMode      bool
	Timeout       time.Duration

	// Permissions is the role file's `permissions:` ruleset (parity W5),
	// consumed on the dispatch path: the role's own rules apply to its
	// sub-agent loop, with the parent's inherited ceiling appended after
	// so an inherited deny can never be widened by the role file.
	Permissions []permissions.Rule

	// AllowCommands is the role file's `allow_commands:` list: the shell
	// commands this role may run through the blocking sub-agent guard.
	// Nil inherits the global default
	// (supervisor.rules.destructive_guard.allow_commands); an explicit
	// empty list is deny-all.
	AllowCommands []string
}

// RoleDisplayName returns the human-facing name for a role, as THIS registry
// resolves it. Falls back to the role identifier when the role is unknown or
// carries no display name; a nil registry resolves the zero profile, so the
// fallback still names the role.
func (r *RoleRegistry) RoleDisplayName(role SubAgentRole) string {
	if p := r.ProfileFor(role); p.DisplayName != "" {
		return p.DisplayName
	}
	return string(role)
}

// RoleSpecialty returns the specialty label for a role (e.g. "developer"), as
// THIS registry resolves it. Returns "" when the role is unknown or carries no
// specialty; a nil registry resolves the zero profile.
func (r *RoleRegistry) RoleSpecialty(role SubAgentRole) string {
	return r.ProfileFor(role).Specialty
}
