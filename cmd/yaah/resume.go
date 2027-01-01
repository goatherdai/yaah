package yaah

import "github.com/goatherdai/yaah/internal/engine"

// restoredUsage is the persisted running token totals for a session being
// resumed. The type lives in internal/engine, where the session seeds its usage
// and flush baselines from it; this alias keeps the restore path's vocabulary.
type restoredUsage = engine.RestoredUsage

// restoredSession is what resume recovery yields for a session being attached:
// the transcript, the conversation id its rows are keyed by, the next message
// index, a possibly-replaced system prompt. The type lives in internal/engine
// with the session restore seam; this alias keeps the wiring's vocabulary.
type restoredSession = engine.RestoredSession

// sessionRestoreStore is the slice of the session store restore needs: the
// session row and its messages. The interface lives in internal/engine with
// RestoreSession.
type sessionRestoreStore = engine.SessionRestoreStore

// restoreSession loads a prior session from the DB (resumeSessionID) or
// prepares a fresh one. It delegates to internal/engine, where the session
// restore seam lives; the wiring calls it through this name.
func restoreSession(db sessionRestoreStore, resumeSessionID, systemPrompt string) (restoredSession, error) {
	return engine.RestoreSession(db, resumeSessionID, systemPrompt)
}

// wireModelValue renders a resolved provider/model pair in the
// "provider/model" wire form the sessions.model column stores (parity W4).
// It delegates to internal/engine.
func wireModelValue(provider, model string) string {
	return engine.WireModelValue(provider, model)
}
