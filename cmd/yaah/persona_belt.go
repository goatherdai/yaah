package yaah

// persona_belt.go holds the tool-belt seam between the session persona
// and agents.default.tools (yaah-21uk.7). A persona's tools list
// narrows the orchestrator's tool surface through the same mechanism
// the configured belt uses — tools.NewBelt at buildToolRegistry — so
// there is one enforcement point (registry admission), one prompt
// delta (belt.Refused), and one unknown-name warning. Narrow-only by
// construction: an intersection can shrink the surface, never grow it.
//
// The policy lives in internal/engine (persona_belt.go for the belt and
// ruleset merges, tool_belt_warnings.go for the unknown-name warnings);
// this file is the composition root's seam over it.

import "github.com/goatherdai/yaah/internal/engine"

// unknownToolWarnings returns the startup warnings for allowlist names that
// matched no tool the session knows about. The policy lives in
// internal/engine (UnknownToolWarnings); this wrapper supplies the stage's
// belt, registry and resolved persona fields.
func unknownToolWarnings(tr *toolRegistryStage) []string {
	return engine.UnknownToolWarnings(tr.belt, tr.reg, tr.personaName, tr.personaTools)
}
