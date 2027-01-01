// session_model_pick.go holds the resume-side model-pick policy (parity W4):
// reading the persisted "provider/model" column, rendering it back, and
// applying it over the re-derived persona route. The session is its consumer;
// the composition root only calls the wrappers.

package engine

import (
	"database/sql"
	"errors"
	"log/slog"
	"strings"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/memory"
)

// StoredSessionModel reads a resumed session's persisted model pick
// (parity W4) and validates it against today's config before handing it
// back: the column carries the "provider/model" wire form, and the pick
// is only reapplied when it splits into a provider this config still
// defines and a non-empty model. Everything else warns and reports
// not-ok so the resume keeps the routing chain:
//   - "" (or a read failure): nothing was stored pre-W4 — no pick to
//     reapply, no noise beyond a store failure;
//   - a bare model name without a "/" prefix: a legacy row from before
//     the column carried the wire form — it names no provider, so the
//     pick cannot be reapplied safely (a model served by a provider
//     whose pick we cannot reconstruct would silently cross to the
//     wrong endpoint);
//   - a provider the current config dropped: same fallback, the
//     persona-file routing and config default decide as they always did.
//
// Known edge, documented and accepted: a legacy bare name that itself
// contains "/" (HF-style ids are common on local OpenAI-compatible
// servers) whose prefix names a configured provider applies as a pick
// instead of warning — the column carries no marker separating pre-W4
// rows from wire-form picks, and the misread re-applies exactly the
// provider/model pair the session last ran under (the same fail-open
// the pre-W4 row already shipped). A non-matching prefix — the common
// case — takes the warning path.
func StoredSessionModel(db *memory.DB, sessionID string, cfg *config.Config) (provider, model string, ok bool) {
	if db == nil || sessionID == "" {
		return "", "", false
	}
	stored, err := db.SessionModel(sessionID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.Warn("resume: reading the stored model pick failed; falling back to the routing chain",
				"session", sessionID, "err", err)
		}
		return "", "", false
	}
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return "", "", false
	}
	parts := strings.SplitN(stored, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		slog.Warn("resume: sessions.model holds a pre-W4 value without a provider; ignoring",
			"session", sessionID, "stored", stored)
		return "", "", false
	}
	if _, defined := cfg.Providers[parts[0]]; !defined {
		slog.Warn("resume: stored model pick's provider is no longer configured; falling back to the routing chain",
			"session", sessionID, "provider", parts[0])
		return "", "", false
	}
	return parts[0], parts[1], true
}

// WireModelValue renders a resolved provider/model pair in the
// "provider/model" wire form the sessions.model column stores (parity W4).
// An unset model renders "" — StoredSessionModel reads an empty column as
// no pick — and an unset provider with a model keeps the bare name,
// matching the pre-W4 column contents rather than inventing a "/model"
// value nothing parses.
func WireModelValue(provider, model string) string {
	switch {
	case model == "":
		return ""
	case provider == "":
		return model
	default:
		return provider + "/" + model
	}
}

// ModelPickTarget is the routing state ApplyStoredModelPick updates: the
// resolved config plus the session's current provider instance and routing
// names. It is a plain struct rather than a session pointer so the pick
// policy can be exercised (and reused) without reaching into the session's
// unexported fields.
//
// INVARIANT: ProviderName must name the same provider as the route the pick
// is applied over (PersonaRoute.ProviderName), and Provider must be that
// provider's live instance. ApplyStoredModelPick switches on the ROUTE's
// name to decide between pinning a model and swapping a provider, but writes
// this struct, so a target whose ProviderName has drifted from the route
// would take the pinning branch and pin a model onto the wrong provider.
// Keeping the two in step is the caller's job — the composition root's
// applyStoredModelPick wrapper is the one that maintains it.
type ModelPickTarget struct {
	Cfg          *config.Config
	Provider     agent.Provider
	ProviderName string
	ModelName    string
}

// ApplyStoredModelPick applies a resumed session's persisted model pick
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
//
// It requires target.ProviderName to equal route.ProviderName (see
// ModelPickTarget): the switch is made on the ROUTE's name, while the writes
// land on the target, so the two naming the same provider is what makes the
// same-provider branch pin the model on the provider the pick was validated
// against. The caller's target construction maintains that; this function
// does not re-check it.
func ApplyStoredModelPick(target *ModelPickTarget, route PersonaRoute, db *memory.DB, sessionID string) {
	pickProvider, pickModel, found := StoredSessionModel(db, sessionID, target.Cfg)
	if !found {
		return
	}
	switch pickProvider {
	case route.ProviderName:
		// The re-derived route already holds this provider's live
		// instance (or the session's inherited one); pin the model.
		target.ModelName = pickModel
	default:
		p, defined := target.Cfg.Providers[pickProvider]
		var prov agent.Provider
		if defined {
			if pv, usable := MakeProvider(pickProvider, p); usable {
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
		target.Provider, target.ProviderName, target.ModelName = prov, pickProvider, pickModel
		if pickProvider != ResolveProviderName(target.Cfg) {
			WarnPromptCachingNotOptedIn(target.Cfg, pickProvider, target.Provider)
		}
	}
}
