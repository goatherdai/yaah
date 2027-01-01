// agent_session_provider_resolve.go holds the session's persona-routing swap:
// a persona switch re-points the session's provider and model at the route the
// persona declares, falling back to the config default.

package engine

import (
	"github.com/goatherdai/yaah/internal/agent/subagent"
)

// applyPersonaRouting swaps the session's provider/model to the persona's
// routing when it declares one. Caller holds s.mu. A persona without
// routing falls back to the config default — the persona defines the
// session's routing; a user model pick made before the switch is
// superseded and can be re-picked after (the ACP picker re-advertises
// post-switch state). An unusable declared provider keeps the config
// default (already warned by PersonaRouteFor).
func (s *AgentSession) applyPersonaRouting(persona subagent.Persona) {
	route := PersonaRouteFor(s.cfg, persona)
	prov := s.provider
	if route.Provider != nil {
		prov = route.Provider
	} else if p, ok := s.cfg.Providers[route.ProviderName]; ok {
		if dpv, usable := MakeProvider(route.ProviderName, p); usable {
			prov = dpv
		}
	}
	s.provider = prov
	s.providerName = route.ProviderName
	s.modelName = route.ModelName
	s.auxResolved = false
}
