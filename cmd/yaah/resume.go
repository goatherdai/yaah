package yaah

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/types"
)

// restoredUsage is the persisted running token totals for a session being
// resumed. The type lives in internal/engine, where the session seeds its usage
// and flush baselines from it; this alias keeps the restore path's vocabulary.
type restoredUsage = engine.RestoredUsage

// restoredSession is what resume recovery yields for a session being attached:
// the transcript, the conversation id its rows are keyed by, the next message
// index, a possibly-replaced system prompt. One struct rather than a
// widening return list — the fields travel together and every caller wants
// all of them. The mode column is not read anywhere: the persona column is
// the only persisted axis (a pre-persona row resumes as the default build
// persona).
type restoredSession struct {
	Messages     []types.Message
	SessionID    string
	MsgIdx       int
	SystemPrompt string
	// PreviousSummary is the session's persisted anchored summary, when it
	// is one: the next compaction folds it into its prompt so the
	// summarizer updates the anchored summary instead of restarting from
	// nothing. The trim fallback's marker is not an anchored summary and
	// stays out (yaah-an55).
	PreviousSummary string
	// Usage is the persisted token accounting, so the resumed session shows
	// and continues the running totals instead of restarting them at zero.
	Usage restoredUsage
}

// sessionRestoreStore is the slice of the session store restore needs: the
// session row and its messages.
type sessionRestoreStore interface {
	GetSession(id string) (memory.Session, error)
	GetMessages(sessionID string) ([]memory.Message, error)
}

// restoreSession loads a prior session from the DB (resumeSessionID) or
// prepares a fresh one. The returned struct carries the transcript, the
// conversation id, the next message index, and a possibly-replaced system
// prompt. The legacy mode column is NOT read here: the persona restore path
// (engine.ResolveSessionPersonaFor → engine.StoredPersonaName) migrates a legacy plan-mode
// row onto the plan persona, and the persona column is the only persisted
// axis since part 2.
func restoreSession(db sessionRestoreStore, resumeSessionID, systemPrompt string) (restoredSession, error) {
	out := restoredSession{SystemPrompt: systemPrompt}

	if resumeSessionID == "" {
		return out, nil
	}
	if db == nil {
		return restoredSession{}, fmt.Errorf("cannot resume session: no database available (run 'yaah doctor')")
	}
	session, err := db.GetSession(resumeSessionID)
	if err != nil {
		return restoredSession{}, fmt.Errorf("cannot resume session %s: %w", resumeSessionID, err)
	}
	out.Usage = restoredUsage{
		TokensIn:             session.TokensIn,
		TokensOut:            session.TokensOut,
		TokensCached:         session.TokensCached,
		TokensReasoning:      session.TokensReasoning,
		SubTokensIn:          session.SubTokensIn,
		SubTokensOut:         session.SubTokensOut,
		TokensInInclusive:    session.TokensInInclusive,
		SubTokensInInclusive: session.SubTokensInInclusive,
		SubTokensCached:      session.SubTokensCached,
	}
	dbMsgs, err := db.GetMessages(resumeSessionID)
	if err != nil {
		return restoredSession{}, fmt.Errorf("cannot resume session %s: %w", resumeSessionID, err)
	}
	if len(dbMsgs) == 0 {
		// Wrapped with the store's not-found sentinel: a session row
		// with no messages cannot be resumed, so protocol surfaces
		// (ACP session/load) classify it exactly like an unknown id.
		return restoredSession{}, fmt.Errorf("cannot resume session %s: no persisted messages: %w", resumeSessionID, memory.ErrSessionNotFound)
	}
	messages := make([]types.Message, 0, len(dbMsgs)+1)
	if session.SystemPrompt != "" {
		out.SystemPrompt = session.SystemPrompt
	}
	messages = append(messages, engine.RestoreMessages(dbMsgs)...) // The persisted summary is the conversation's anchor (yaah-an55):
	// hydrate it into the next compaction's prompt, and re-install its
	// notice in the live transcript only when the transcript does not
	// already carry it. A normal compaction rebases persistence to the
	// baseline that includes the notice, so the usual resumed session has
	// it; a trim-marker rollover (and a session compacted before the
	// rebase existed) has the row but not the message. In both cases the
	// notice sits AFTER the system prompt — the head stays the identity
	// prompt, which is what the next compaction preserves.
	if summary := session.CompactedSummary; summary != "" {
		if !agentctx.IsFallbackMarker(summary) {
			out.PreviousSummary = summary
		}
		if !transcriptCarriesSummary(messages, summary) {
			notice := types.SystemMsg(agentctx.ContinuationNotice(summary))
			if len(messages) > 0 && messages[0].Role == "system" {
				messages = slices.Insert(messages, 1, notice)
			} else {
				messages = append([]types.Message{notice}, messages...)
			}
		}
	}
	if len(messages) > 0 {
		last := messages[len(messages)-1]
		if last.Role == "assistant" && len(last.ToolCalls) > 0 {
			messages = append(messages, types.SystemMsg(
				"Previous execution was interrupted. Please continue from where you left off."))
		}
	}
	out.Messages = messages
	out.SessionID = resumeSessionID
	out.MsgIdx = len(dbMsgs)
	return out, nil
}

// transcriptCarriesSummary reports whether the restored transcript already
// contains the persisted summary: a compaction rebase writes the
// continuation notice into the persisted baseline, so the normal resumed
// session needs no second copy injected. A trim-marker rollover and a
// pre-rebase session carry the row without the message and do get the
// notice.
func transcriptCarriesSummary(msgs []types.Message, summary string) bool {
	for _, m := range msgs {
		if m.Role == "system" && strings.Contains(m.Content, summary) {
			return true
		}
	}
	return false
}

// storedSessionModel reads a resumed session's persisted model pick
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
func storedSessionModel(db *memory.DB, sessionID string, cfg *config.Config) (provider, model string, ok bool) {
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

// wireModelValue renders a resolved provider/model pair in the
// "provider/model" wire form the sessions.model column stores (parity W4).
// An unset model renders "" — storedSessionModel reads an empty column as
// no pick — and an unset provider with a model keeps the bare name,
// matching the pre-W4 column contents rather than inventing a "/model"
// value nothing parses.
func wireModelValue(provider, model string) string {
	switch {
	case model == "":
		return ""
	case provider == "":
		return model
	default:
		return provider + "/" + model
	}
}
