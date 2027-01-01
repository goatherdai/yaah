// session.go holds the session-store seams and usage arithmetic the
// composition root's teardown and restart paths share: the narrow store and
// rules-service interfaces (with the typed-nil adapter the rules-service one
// needs), the terminal-row write, and the cache-inclusive prompt-token
// helpers that decide how an unknown legacy row is read back.

package engine

import (
	"fmt"
	"os"

	"github.com/goatherdai/yaah/internal/agent/supervision"
	"github.com/goatherdai/yaah/internal/types"
)

// SessionEnder is the slice of the session store close() needs to make a
// session's end durable. *memory.DB is the production implementation; the
// interface is what lets a test drive the seam without a live store.
type SessionEnder interface {
	EndSession(id string, endedAt int64, tokensIn int, tokensOut int, tokensCached, tokensReasoning, subTokensIn, subTokensOut, tokensInInclusive, subTokensInInclusive, subTokensCached int) error
}

// RulesService is the slice of the session's advisory rules service that
// teardown needs: Close stops its drain goroutine and joins it.
//
// It is an interface for the same reason SessionEnder is one: the ORDER of
// teardown steps relative to the rules service's Close is load-bearing (the
// supervise tool must release the engine's routing back to direct delivery
// first, or the drain's remaining firings queue into a batch nothing ticks),
// and that ordering is only observable through a closer a test can watch.
// *supervision.Service is the production implementation.
type RulesService interface {
	Close()
}

// RulesServiceOf adapts the composition root's *supervision.Service to the
// teardown's narrow interface, mapping the typed nil a disabled engine produces
// to a nil interface. The mapping is load-bearing: a nil pointer stored in the
// interface is a NON-nil interface, so the teardown's `!= nil` guard would pass
// and Close would nil-panic on the way out of every tracing-off session.
func RulesServiceOf(svc *supervision.Service) RulesService {
	if svc == nil {
		return nil
	}
	return svc
}

// EndSessionRow durably records the session's terminal row: ended_at plus the
// final prompt/completion, cache-hit, reasoning, and sub-agent attribution.
//
// It is a function of its own because the seam that failed is process exit,
// which no test can shell out to: this is the one write a session makes on its
// way out, so a test calls it twice and inspects the row. A failure is
// returned rather than logged here so the caller decides how loud to be
// (close warns on stderr).
func EndSessionRow(db SessionEnder, id string, endedAt int64, total, sub types.Usage) error {
	if db == nil {
		return nil
	}
	err := db.EndSession(id, endedAt, total.PromptTokens, total.CompletionTokens,
		total.CachedPromptTokens, total.ReasoningTokens(), sub.PromptTokens, sub.CompletionTokens,
		PersistedInclusivePromptTokens(total), PersistedInclusivePromptTokens(sub), sub.CachedPromptTokens)
	if err != nil {
		return fmt.Errorf("end session %q: %w", id, err)
	}
	return nil
}

// SumInclusivePromptTokens sums the cache-inclusive prompt totals, reporting
// the unknown sentinel if any entry's total is unknown.
func SumInclusivePromptTokens(usages ...types.Usage) int {
	total := 0
	for _, u := range usages {
		if u.CacheInclusivePromptTokens < 0 {
			return types.UnknownPromptTokensInclusive
		}
		total += u.InclusivePromptTokens()
	}
	return total
}

// PersistedInclusivePromptTokens returns the cache-inclusive prompt total to
// persist for a usage snapshot, carrying the unknown sentinel through.
func PersistedInclusivePromptTokens(u types.Usage) int {
	if u.CacheInclusivePromptTokens < 0 {
		return types.UnknownPromptTokensInclusive
	}
	return u.InclusivePromptTokens()
}

// RestoredInclusivePromptTokens resolves the cache-inclusive prompt total for
// a restored session row. A persisted total (>= 0) is authoritative. A legacy
// row (persisted -1) with no cache reads has an exact inclusive total in its
// prompt tokens under both provider shapes, so it is recovered rather than
// left unknown; a legacy row WITH cache reads could be either shape and is
// not guessed.
func RestoredInclusivePromptTokens(promptTokens, cachedTokens, persisted int) int {
	if persisted >= 0 {
		return persisted
	}
	if cachedTokens == 0 {
		return promptTokens
	}
	return types.UnknownPromptTokensInclusive
}

// StdinIsInteractive reports whether stdin is a character device, i.e. a
// terminal a person can answer on. Pipes, files and closed stdin are not:
// a headless run must not be offered a prompt, so its approval falls back
// to the loop's own no-surface denial (yaah-jft9).
func StdinIsInteractive() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
