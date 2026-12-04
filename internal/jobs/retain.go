package jobs

// retain.go owns the jobs registry's SECOND entry point: a result that was not
// dispatched through this manager but still has to stay pageable after it is
// returned (yaah-tv32).
//
// A foreground report or shared dispatch tears its world down when it returns,
// so before this existed the only copy of its report was the bounded head the
// envelope carried — a truncation with no retrieval route. Retaining the text
// on a terminal job record puts it on the SAME paging surface a background job
// uses (`subagent_jobs status` with result_offset/result_limit), which is
// already durable whenever the session has a store.
//
// Reusing the registry instead of inventing a second durable store has two
// consequences worth stating plainly, because they are the price:
//   - a retained foreground dispatch appears in `subagent_jobs list`, and can
//     be asked about with `status`/`wait` like any other job (the listability
//     the dispatch family wants anyway, yaah-2aba);
//   - a retained record is stored DELIVERED. The caller already holds the
//     result inline, so a resumed session must not wake it as an unnoticed
//     completion the way it re-announces an undelivered background job.

import (
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// ResultRecord is one finished dispatch result to keep pageable. It carries
// only what a job record needs to answer `status`, because the retention route
// is read long after the dispatch that produced it is gone.
type ResultRecord struct {
	// Role and Description identify the work, exactly as they do on a job.
	Role        string
	Description string
	// Model and World are the runner facts the envelope reported; both are
	// recorded as observed and never re-derived here.
	Model string
	World string
	// Status is the job-status vocabulary for the record: BGStatusCompleted
	// for a result that arrived, so `status` never reads as still-running.
	Status string
	// Result is the FULL text to retain. The snapshot a `status` call returns
	// is bounded and marked; ResultPage serves this text verbatim.
	Result string
	// Duration is the dispatch's wall clock, reported back on `status`.
	Duration time.Duration
}

// RetainResult records a finished, already-delivered result and returns the job
// id its paging route names. The record joins the manager's ordinary job set,
// so ResultPage and `subagent_jobs status` serve it with no special case.
//
// A persistence failure is not a retention failure: the in-memory record keeps
// serving this session's pages, so the route the envelope named still works.
// Only a restart loses it, and that is logged rather than hidden.
func (m *BackgroundJobs) RetainResult(rec ResultRecord) (string, error) {
	if m == nil {
		return "", errors.New("jobs: no background job manager configured")
	}
	if rec.Status == "" {
		rec.Status = BGStatusCompleted
	}
	id := m.mintID()
	// dispatch stays false: this record never ran a body here, so it owns none
	// of the dispatch-only bookkeeping (usage attribution, sub-agent lifecycle
	// events, completion delivery) that a rehydrated terminal row also skips.
	job := &backgroundJob{
		id:          id,
		role:        rec.Role,
		description: rec.Description,
		startedAt:   time.Now(),
		model:       rec.Model,
		world:       SubAgentWorld{Resolved: rec.World},
		finished:    true,
		status:      rec.Status,
		duration:    rec.Duration,
		result:      rec.Result,
	}
	m.publish(job)
	if m.store != nil && m.sessionID != "" {
		stored := StoredJob{
			ID:               id,
			Role:             rec.Role,
			Description:      rec.Description,
			Model:            rec.Model,
			Status:           rec.Status,
			World:            rec.World,
			StartedAt:        job.startedAt.UnixMilli(),
			DurationMs:       rec.Duration.Milliseconds(),
			Result:           rec.Result,
			ResultAvailable:  rec.Result != "",
			ResultTotalBytes: len(rec.Result),
			Delivered:        true,
		}
		if err := m.store.SaveFinished(m.sessionID, stored); err != nil {
			slog.Warn("background job: could not persist retained result", "id", id, "err", err)
		} else {
			m.pruneStored()
		}
	}
	m.reapFinished()
	return id, nil
}

// mintID mints the next id in the shared job id space. It deliberately skips
// the MaxConcurrent gate reserveJobID applies: a retained result describes work
// that has already finished, so it must never be refused because the session's
// background slots are all in use. reserveJobID keeps its own mint inline
// because its id and its concurrency check must be decided under one lock.
func (m *BackgroundJobs) mintID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	return fmt.Sprintf("bg-%d", m.nextID)
}
