package memory

import "github.com/goatherdai/yaah/internal/todo"

// SessionRepository manages conversation sessions.
type SessionRepository interface {
	CreateSession(s Session) error
	GetSession(id string) (Session, error)
	ListSessions(limit int) ([]Session, error)
	EndSession(id string, endedAt int64, tokensIn int, tokensOut int, tokensCached, tokensReasoning, subTokensIn, subTokensOut, tokensInInclusive, subTokensInInclusive, subTokensCached int) error
	UpdateSessionUsage(id string, tokensIn int, tokensOut int, tokensCached, tokensReasoning, subTokensIn, subTokensOut, tokensInInclusive, subTokensInInclusive, subTokensCached int) error
	UpdateSessionSummary(id string, summary string) error
	GetCompactionCooldown(sessionID string) (cooldownUntil int64, ineffective int, err error)
	SetCompactionCooldown(sessionID string, cooldownUntil int64, ineffective int) error
	// Session mode persists the build/plan selection across processes so
	// a resumed session is not silently widened back to build.
	SetSessionMode(id, mode string) error
	SessionMode(id string) (string, error)
	// Persona and system-prompt selection state a mid-session persona
	// switch persists on the switch (yaah-21uk.12), so a resume restores
	// both the persona name and the prompt bytes the session ran with.
	SetSessionPersona(id, persona string) error
	SetSessionSystemPrompt(id, prompt string) error
	// Model pick (parity W4): a mid-session model switch persists on the
	// switch as the "provider/model" wire form, so a resume re-routes the
	// session the same way.
	SetSessionModel(id, provider, model string) error
	// Session-lifecycle surface for pickers and multi-session hosts
	// (ACP session/list, resume, delete; `yaah sessions`).
	DeleteSession(id string) error
	ListSessionsPage(filter SessionListFilter) ([]SessionSummary, string, error)
	TouchSession(sessionID string, updatedAt int64, titleCandidate string) error
}

// MessageRepository manages the message history within sessions.
type MessageRepository interface {
	AddMessage(m Message) error
	GetMessages(sessionID string) ([]Message, error)
	SearchMessages(query string, limit int) ([]Message, error)
}

// MemoryRepository manages long-term memory entries.
type MemoryRepository interface {
	AddMemory(e Entry) error
	AddMemoryDedup(e Entry) (string, error)
	SearchMemory(query string, limit int, tag ...string) ([]Entry, error)
	GetMemory(id string) (Entry, error)
	// DeleteMemory removes an entry; a delete matching no rows returns
	// an error wrapping ErrMemoryNotFound (never a silent no-op).
	DeleteMemory(id string) error
	// UpdateMemory updates an entry's text; an ID matching no rows
	// returns an error wrapping ErrMemoryNotFound.
	UpdateMemory(id string, text string) error
	ListMemory(limit int) ([]Entry, error)
}

// TodoRepository manages persistent todo items.
type TodoRepository interface {
	todo.Persister
}

// Ensure DB satisfies all repository interfaces at compile time.
var (
	_ SessionRepository = (*DB)(nil)
	_ MessageRepository = (*DB)(nil)
	_ MemoryRepository  = (*DB)(nil)
)
