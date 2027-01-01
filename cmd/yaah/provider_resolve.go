package yaah

import (
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/memory"
)

// applyStoredModelPick applies a resumed session's persisted model pick
// (parity W4) over the re-derived persona route. The policy lives in
// internal/engine (ApplyStoredModelPick); this wrapper hands the session
// stage's routing fields across and writes the result back.
func applyStoredModelPick(lc *sessionConfig, route engine.PersonaRoute, db *memory.DB, sessionID string) {
	target := engine.ModelPickTarget{
		Cfg:          lc.cfg,
		Provider:     lc.provider,
		ProviderName: lc.providerName,
		ModelName:    lc.modelName,
	}
	engine.ApplyStoredModelPick(&target, route, db, sessionID)
	lc.provider, lc.providerName, lc.modelName = target.Provider, target.ProviderName, target.ModelName
}
