package yaah

import (
	"log/slog"
	"os"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/memory"
)

// resolveApproval returns the effective approval mode.
// Order: CLI --approval flag → YAAH_APPROVAL env var → config file → "ask" default.
func resolveApproval(cfg *config.Config, opts SessionOptions) string {
	mode := cfg.Agent.Default.Approval
	if v := os.Getenv("YAAH_APPROVAL"); v != "" {
		mode = v
	}
	if opts.ApprovalOverride != "" {
		mode = opts.ApprovalOverride
	}
	switch mode {
	case "allow", "ask", "deny":
		return mode
	default:
		return "ask"
	}
}

// applyPersonaRouting swaps the session's provider/model to the persona's
// routing when it declares one. Caller holds s.mu. A persona without
// routing falls back to the config default — the persona defines the
// session's routing; a user model pick made before the switch is
// superseded and can be re-picked after (the ACP picker re-advertises
// post-switch state). An unusable declared provider keeps the config
// default (already warned by PersonaRouteFor).
func (s *agentSession) applyPersonaRouting(persona subagent.Persona) {
	route := engine.PersonaRouteFor(s.cfg, persona)
	prov := s.provider
	if route.Provider != nil {
		prov = route.Provider
	} else if p, ok := s.cfg.Providers[route.ProviderName]; ok {
		if dpv, usable := engine.MakeProvider(route.ProviderName, p); usable {
			prov = dpv
		}
	}
	s.provider = prov
	s.providerName = route.ProviderName
	s.modelName = route.ModelName
	s.auxResolved = false
}

// resolveDirectives merges CLI --directive flags (prepended) with config
// directives. CLI flags take positional priority.
func resolveDirectives(cfg *config.Config, opts SessionOptions) []string {
	if len(opts.DirectiveOverrides) == 0 {
		return cfg.Agent.Default.Directives
	}
	if len(cfg.Agent.Default.Directives) == 0 {
		return opts.DirectiveOverrides
	}
	out := make([]string, 0, len(opts.DirectiveOverrides)+len(cfg.Agent.Default.Directives))
	out = append(out, opts.DirectiveOverrides...)
	out = append(out, cfg.Agent.Default.Directives...)
	return out
}

// applyStoredModelPick applies a resumed session's persisted model pick
// (parity W4) over the re-derived persona route. The posture mirrors
// PersonaRouteFor so both resolution paths fail the same way:
//   - a pick naming the route's own provider pins the model on the route's
//     live instance;
//   - a pick naming another provider swaps the provider, model, and live
//     instance in, warning about prompt caching only when the pick moves
//     the session somewhere neither the route nor the config default
//     advertised (the route already warned for itself);
//   - a pick whose provider the config dropped or cannot construct warns
//     and keeps the route's names AND instance — never a nil main provider
//     under switched names, which would turn a warn-and-fallback into a
//     delayed panic at first turn;
//   - no pick (pre-W4 row, empty column) is a no-op.
func applyStoredModelPick(lc *sessionConfig, route engine.PersonaRoute, db *memory.DB, sessionID string) {
	pickProvider, pickModel, found := storedSessionModel(db, sessionID, lc.cfg)
	if !found {
		return
	}
	switch pickProvider {
	case route.ProviderName:
		// The re-derived route already holds this provider's live
		// instance (or the session's inherited one); pin the model.
		lc.modelName = pickModel
	default:
		p, defined := lc.cfg.Providers[pickProvider]
		var prov agent.Provider
		if defined {
			if pv, usable := engine.MakeProvider(pickProvider, p); usable {
				prov = pv
			}
		}
		if prov == nil {
			// Deliberately the route (not the config default the way an
			// unusable PERSONA provider falls back): the persona route is
			// this resume's own re-derived baseline — its unusable entries
			// already fell back one level in PersonaRouteFor, so the pick's
			// fallback lands on the route, not two levels down.
			slog.Warn("resume: stored model pick's provider is not usable; keeping the persona routing",
				"session", sessionID, "provider", pickProvider)
			return
		}
		lc.provider, lc.providerName, lc.modelName = prov, pickProvider, pickModel
		if pickProvider != engine.ResolveProviderName(lc.cfg) {
			engine.WarnPromptCachingNotOptedIn(lc.cfg, pickProvider, lc.provider)
		}
	}
}
