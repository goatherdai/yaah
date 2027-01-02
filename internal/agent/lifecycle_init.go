package agent

import (
	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/types"
)

// initMessages appends the user input to the conversation, persisting
// messages and emitting session-start hooks for new conversations. Parts
// (multimodal prompt members) attach to the user row when present; the
// text stays the transcript projection.
func (l *Loop) initMessages(userInput string, parts []types.ContentPart) {
	user := types.UserMsg(userInput)
	if len(parts) > 0 {
		user = types.UserMsgWithParts(userInput, parts)
	}
	if l.State.Messages != nil {
		l.State.Messages = append(l.State.Messages, user)
		l.Persister.Persist(l.State.Messages[len(l.State.Messages)-1])
	} else {
		l.State.Messages = []types.Message{
			types.SystemMsg(l.Config.SystemPrompt),
			user,
		}
		l.Hooks.Emit(HookEvent{
			Event: events.SessionStart,
			Model: l.ActiveModel(),
		})
		l.Persister.Persist(l.State.Messages[0])
		l.Persister.Persist(l.State.Messages[1])
	}
}

// ctxMgr returns the Loop's eagerly-assembled ContextManager. The constructor
// creates and configures it once at assembly; the old lazy fill was part of
// the per-Run reconciliation removed in yaah-82w6.
func (l *Loop) ctxMgr() *ContextManager {
	return l.CtxMgr
}

// canonicalMessages reports the loop's conversation history for the current
// turn. It is the request-transformation-free view: prepareRequestMessages
// prunes and repairs into a copy, and buildTurnRequest appends the transient
// wrap-up/budget notice there, so the request cannot say which user message is
// the operator's current ask (yaah-1109 review). A method value keeps the seam
// pointed at the live state across Runs.
func (l *Loop) canonicalMessages() []types.Message {
	return l.State.Messages
}
