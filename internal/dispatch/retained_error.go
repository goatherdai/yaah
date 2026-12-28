package dispatch

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/tools/substrate"

	goatherd "github.com/goatherdai/goatherd-runtime"
)

// retainedNote appends a caveat to a result instead of replacing it: the
// deliverable stays readable and the caveat travels in the channel the
// orchestrator actually reads (yaah-atn).
func retainedNote(result, note string) string {
	note = strings.TrimSpace(note)
	if note == "" {
		return result
	}
	if strings.TrimSpace(result) == "" {
		return "note: " + note
	}
	return result + "\n\nnote: " + note
}

// RetainedRunError is a report-lane body failure carrying the lane's caveat
// out of band. The caveat used to be appended to the result and parsed back out
// with a "note: " search, but the result is model output: a report that
// legitimately contains (or opens with) a "note: " line was cut there and the
// remainder re-labelled as the caveat. An error wrapper keeps the two apart.
//
// Error renders body failure plus caveat so a caller that only sees the error
// (the background lane delivers result and error separately) still keeps the
// caveat; Unwrap exposes the cause for errors.Is/As classification.
type RetainedRunError struct {
	cause error
	note  string
}

func (e *RetainedRunError) Error() string {
	if e.note == "" {
		return e.cause.Error()
	}
	return e.cause.Error() + "\n\nnote: " + e.note
}

func (e *RetainedRunError) Unwrap() error { return e.cause }

// Note budgets for the report lane: a provisioning error is head-capped at
// its call site (its reason is at the front), and a caveat folded into a
// delegate error is tail-capped by foldRetainedPartial (a teardown note ends
// with the worktree path it reports).
const noteBudget = 4096

// NoteBudget is the exported face of noteBudget for the tools layer.
const NoteBudget = noteBudget

// remainingAllowance shortens a phase's allowance to what is left of the
// caller's own deadline, so provisioning and the body share one absolute budget
// instead of each getting a fresh copy of it (yaah-dgkh review). A caller with
// no deadline keeps the allowance unchanged, and a spent budget yields a tiny
// positive allowance so the body fails as a deadline rather than running
// unbounded — a non-positive timeout means "no timeout" everywhere else here.
func remainingAllowance(ctx context.Context, allowance time.Duration) time.Duration {
	if allowance <= 0 {
		return allowance
	}
	dl, ok := ctx.Deadline()
	if !ok {
		return allowance
	}
	left := time.Until(dl)
	if left >= allowance {
		return allowance
	}
	if left <= 0 {
		return time.Nanosecond
	}
	return left
}

// foldRetainedPartial projects a failed operation's partial result into an
// error text. Both halves are bounded, because the loop delivers error text
// verbatim: the body keeps its head (the part that orients), the caveat
// keeps its tail (teardown notes end with the worktree path they report).
func foldRetainedPartial(body, note string) string {
	// TruncateAtDropped, not TruncateAt: the folded body's remainder is
	// discarded with no spool behind it, so the marker must say "dropped and
	// not stored" — the plain TruncationMarker means "bounded view, full text
	// still on disk" since yaah-vw1v and would promise a read that cannot
	// serve it.
	return retainedNote(substrate.TruncateAtDropped(body, substrate.ToolResultMaxBytes), keepTail(note, noteBudget))
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

type retainedFailureSource int

const (
	// retainedFailureProvider is a provider or body error while the dispatch
	// context was still live (for example a provider's own request timeout).
	retainedFailureProvider retainedFailureSource = iota
	// retainedFailureBudget is the role/global wall-clock budget expiring.
	retainedFailureBudget
	// retainedFailureParent is the parent context deadline expiring first.
	retainedFailureParent
)

// classifyRetainedBodyFailure identifies which deadline actually stopped the
// run. A body error that is a deadline while both contexts remain live is a
// provider-internal timeout, not budget exhaustion.
func classifyRetainedBodyFailure(err error, timeout time.Duration, runErr, parentErr error, budgetGoverns bool) retainedFailureSource {
	if !errors.Is(err, context.DeadlineExceeded) {
		return retainedFailureProvider
	}
	if budgetGoverns && runErr == context.DeadlineExceeded {
		return retainedFailureBudget
	}
	if parentErr == context.DeadlineExceeded {
		return retainedFailureParent
	}
	if timeout > 0 && runErr == context.DeadlineExceeded {
		// The run context expired, but the parent deadline was earlier.
		return retainedFailureParent
	}
	return retainedFailureProvider
}

// retainedBodyFailure describes why a retained run stopped. Budget and parent
// deadlines must not be reported as provider rejections: name the role and the
// budget to raise, or the parent deadline that actually fired, so the
// orchestrator does not chase the service that was merely in flight.
func retainedBodyFailure(err error, role string, timeout time.Duration, source retainedFailureSource) string {
	if !errors.Is(err, context.DeadlineExceeded) {
		return errorString(err)
	}
	switch source {
	case retainedFailureBudget:
		if timeout <= 0 {
			break
		}
		msg := "sub-agent timed out after " + timeout.String()
		if role != "" {
			msg += " (role " + role + ")"
		}
		return msg + "; raise the role timeout or agents.subagent.default_timeout for long reasoning runs"
	case retainedFailureParent:
		msg := "sub-agent run ended because the parent context deadline expired"
		if role != "" {
			msg += " (role " + role + ")"
		}
		if timeout > 0 {
			msg += " before its " + timeout.String() + " dispatch budget"
		}
		return msg
	}
	// Provider-internal deadline while the dispatch was live (or an
	// unclassified deadline): preserve the original error.
	return errorString(err)
}

// changesPaths projects a sealed output's frozen changes as the changed file
// list the envelopes carry.
func changesPaths(changes []goatherd.ProposedChange) []string {
	if len(changes) == 0 {
		return nil
	}
	paths := make([]string, 0, len(changes))
	for _, c := range changes {
		paths = append(paths, c.Path)
	}
	return paths
}

// trimResult normalizes a failure note or caveat for an envelope: trims
// whitespace and caps length.
//
// It is NOT the report path. A report goes through setReport (see report.go),
// which names the total byte count and the route that pages the rest; a report
// cut by this function is the loss yaah-okcl removed, because the note this
// returns carries no way back to what it dropped. Error and notes are
// generated here — one line, no retrieval handle — so the plain cap is honest
// for them.
func trimResult(s string) string {
	const maxResult = 4000
	return substrate.TruncateAtDropped(strings.TrimRight(s, " \t\r\n"), maxResult)
}

// Cause returns the underlying failure a retained note rides with. The tools
// layer reads it through this accessor because the fields stay unexported.
func (e *RetainedRunError) Cause() error { return e.cause }

// Note returns the caveat (a stranded worktree, a provisioning problem) the
// retained failure carries out of band.
func (e *RetainedRunError) Note() string { return e.note }

// NewRetainedRunError builds a retained failure with its caveat. The tools
// layer (and its tests) construct failures through this because the fields
// stay unexported.
func NewRetainedRunError(cause error, note string) *RetainedRunError {
	return &RetainedRunError{cause: cause, note: note}
}
