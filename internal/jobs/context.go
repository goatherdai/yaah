// context.go holds the context-key helpers shared by the sub-agent entry
// points: the dispatch identity and the full-result writer the background
// manager installs. The per-run collaborators live on jobs.SubAgentRun
// (subagent_run.go).
package jobs

import "context"

// contextKey is the package-local context key type for string keys.
type contextKey string

// fullResultWriterKey carries the writeback a background runner uses to
// retain the FULL report when its returned string is a bounded envelope
// (yaah-qqx9). The manager installs the writer before calling the runner;
// runners that return raw text need not use it.
type fullResultWriterKey struct{}

// WriteFullResult retains text as the job's full, pageable result when the
// runner's return value is a rendered envelope whose own result is bounded.
// It is a no-op outside a background job or when the runner does not call it.
func WriteFullResult(ctx context.Context, text string) {
	if write, ok := ctx.Value(fullResultWriterKey{}).(func(string)); ok && write != nil {
		write(text)
	}
}

func withFullResultWriter(ctx context.Context, write func(string)) context.Context {
	return context.WithValue(ctx, fullResultWriterKey{}, write)
}

// dispatchIDKey stores the per-dispatch identifier minted by the conflict
// tracker (label#n) so the result envelope names the same dispatch the conflict
// evidence does.
const dispatchIDKey contextKey = "yaah-dispatch-id"

// WithDispatchID records the per-dispatch identity on ctx. It lives in this
// package rather than with the conflict tracker because the background job
// manager must read it back when it builds a completion delivery, and jobs
// cannot import its callers.
func WithDispatchID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, dispatchIDKey, id)
}

// DispatchIDFrom returns the dispatch identity recorded by WithDispatchID, or
// "" when none was.
func DispatchIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(dispatchIDKey).(string); ok {
		return v
	}
	return ""
}
