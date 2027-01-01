package engine

// permission_reload.go gives the global permission ruleset the same
// hot-reload guarantee roles already have (W6's RoleWatcher): an edit to
// config.yaml's permissions stanza takes effect at the next run boundary
// of a long-lived session, without a restart. Before this the rules were
// frozen at construction — a deny added mid-session (uncovering a
// dangerous command, tightening a path) never reached a session that had
// already started, which is the exact staleness gap the RoleWatcher's
// doc comment records for roles ("kept serving stale roles for the rest
// of a long session").
//
// Scope mirrors the RoleWatcher precedent deliberately ("Refresh is
// registry-only"): the cache re-reads exactly ONE stanza —
// agents.default.permissions. Model routing, provider credentials,
// budgets, mode, and approval postures stay frozen at construction —
// live-swapping those would change what a running session already
// promised, and mid-session switches already exist for mode and
// approval through their own surfaces.
//
// Application point is the run boundary the loop builder already is:
// one hash check per RunPrompt, evaluated between turns (never inside
// a tool call — the loop's authorization derives once per session from
// config by design, and a mid-call rule swap would break the
// "decision is a value" property Authorize documents). A run that
// starts with the old config finishes with it; the next one sees the
// new rules. That is also how the /mode switch is specified to behave
// ("effective at next run") — permissions now follow the same contract.

import "github.com/goatherdai/yaah/internal/permissions"

// GlobalPermissionRules returns the global ruleset this run's loop
// should evaluate. A wired session consults the reload cache; a
// hand-built test session (no cache) keeps today's behavior exactly —
// the frozen construction-time value.
func (s *AgentSession) GlobalPermissionRules() permissions.Rules {
	if s.permRules == nil {
		return s.cfg.Agent.Default.Permissions
	}
	return s.permRules.Current()
}
