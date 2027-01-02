// persona_cmd.go carries the persona picker data the interactive surfaces
// render. The commands themselves (validation, the switch, the status sink)
// stay in the composition root, which owns the session they act on.

package engine

// PersonaNames lists the persona identifiers in display order (built-ins
// first, then sorted registry personas) — the available set in error
// wording and picker data. Resolved from THIS session's own role registry.
func (s *AgentSession) PersonaNames() []string {
	names := make([]string, 0, 8)
	for _, p := range s.roleRegistry.Personas() {
		names = append(names, p.Name)
	}
	return names
}

// PersonaDescriptions maps persona name to its one-line description,
// the secondary text the TUI/web pickers render. Resolved from THIS
// session's own role registry.
func (s *AgentSession) PersonaDescriptions() map[string]string {
	descs := make(map[string]string, 8)
	for _, p := range s.roleRegistry.Personas() {
		descs[p.Name] = p.Description
	}
	return descs
}
