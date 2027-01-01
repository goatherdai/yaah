// persona_cmd.go carries the persona picker data the interactive surfaces
// render. The commands themselves (validation, the switch, the status sink)
// stay in the composition root, which owns the session they act on.

package engine

import "github.com/goatherdai/yaah/internal/agent/subagent"

// PersonaNames lists the persona identifiers in display order (built-ins
// first, then sorted registry personas) — the available set in error
// wording and picker data.
func PersonaNames() []string {
	names := make([]string, 0, 8)
	for _, p := range subagent.Personas() {
		names = append(names, p.Name)
	}
	return names
}

// PersonaDescriptions maps persona name to its one-line description,
// the secondary text the TUI/web pickers render.
func PersonaDescriptions() map[string]string {
	descs := make(map[string]string, 8)
	for _, p := range subagent.Personas() {
		descs[p.Name] = p.Description
	}
	return descs
}
