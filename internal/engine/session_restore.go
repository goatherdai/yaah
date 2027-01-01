// session_restore.go holds the resume-side projection from a persisted
// session row back into the in-memory session shape: the transcript restore,
// the anchored-summary notice re-installation, and the persisted token
// accounting. The session is its consumer, so the seam lives here; the
// composition root's wiring only calls it.

package engine

import (
	"fmt"
	"slices"
	"strings"

	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/types"
)

// RestoredSession is what resume recovery yields for a session being
// attached: the transcript, the conversation id its rows are keyed by, the
// next message index, a possibly-replaced system prompt. One struct rather
// than a widening return list — the fields travel together and every caller
// wants all of them. The mode column is not read anywhere: the persona
// column is the only persisted axis (a pre-persona row resumes as the
// default build persona).
type RestoredSession struct {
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
	Usage RestoredUsage
}

// SessionRestoreStore is the slice of the session store restore needs: the
// session row and its messages.
type SessionRestoreStore interface {
	GetSession(id string) (memory.Session, error)
	GetMessages(sessionID string) ([]memory.Message, error)
}

// RestoreSession loads a prior session from the DB (resumeSessionID) or
// prepares a fresh one. The returned struct carries the transcript, the
// conversation id, the next message index, and a possibly-replaced system
// prompt. The legacy mode column is NOT read here: the persona restore path
// (ResolveSessionPersonaFor → StoredPersonaName) migrates a legacy plan-mode
// row onto the plan persona, and the persona column is the only persisted
// axis since part 2.
func RestoreSession(db SessionRestoreStore, resumeSessionID, systemPrompt string) (RestoredSession, error) {
	out := RestoredSession{SystemPrompt: systemPrompt}

	if resumeSessionID == "" {
		return out, nil
	}
	if db == nil {
		return RestoredSession{}, fmt.Errorf("cannot resume session: no database available (run 'yaah doctor')")
	}
	session, err := db.GetSession(resumeSessionID)
	if err != nil {
		return RestoredSession{}, fmt.Errorf("cannot resume session %s: %w", resumeSessionID, err)
	}
	out.Usage = RestoredUsage{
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
		return RestoredSession{}, fmt.Errorf("cannot resume session %s: %w", resumeSessionID, err)
	}
	if len(dbMsgs) == 0 {
		// Wrapped with the store's not-found sentinel: a session row
		// with no messages cannot be resumed, so protocol surfaces
		// (ACP session/load) classify it exactly like an unknown id.
		return RestoredSession{}, fmt.Errorf("cannot resume session %s: no persisted messages: %w", resumeSessionID, memory.ErrSessionNotFound)
	}
	messages := make([]types.Message, 0, len(dbMsgs)+1)
	if session.SystemPrompt != "" {
		out.SystemPrompt = session.SystemPrompt
	}
	messages = append(messages, RestoreMessages(dbMsgs)...) // The persisted summary is the conversation's anchor (yaah-an55):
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
