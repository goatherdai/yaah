package memory

import (
	"context"
	"database/sql"
	"fmt"
)

// SessionBackgroundJob is the persisted form of a terminal background
// dispatch (internal/jobs), keyed by (session_id, id) so a resumed session
// never answers status for another session's job. Result holds the full
// pageable text, not the bounded head shown in a snapshot.
type SessionBackgroundJob struct {
	ID               string
	Role             string
	Description      string
	Model            string
	Status           string
	World            string
	Error            string
	Result           string
	ResultAvailable  bool
	ResultTotalBytes int
	StartedAt        int64
	DurationMs       int64
	Delivered        bool
}

// SaveSessionBackgroundJob inserts or replaces one finished job row.
func (d *DB) SaveSessionBackgroundJob(sessionID string, job SessionBackgroundJob) error {
	if sessionID == "" {
		return fmt.Errorf("save background job: session id is required")
	}
	_, err := d.sql.Exec(`
		INSERT INTO session_background_jobs
			(session_id, id, role, description, model, status, world, error, result,
			 result_available, result_total_bytes, started_at, duration_ms, delivered)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(session_id, id) DO UPDATE SET
			role = excluded.role,
			description = excluded.description,
			model = excluded.model,
			status = excluded.status,
			world = excluded.world,
			error = excluded.error,
			result = excluded.result,
			result_available = excluded.result_available,
			result_total_bytes = excluded.result_total_bytes,
			started_at = excluded.started_at,
			duration_ms = excluded.duration_ms,
			delivered = excluded.delivered`,
		sessionID, job.ID, job.Role, job.Description, job.Model, job.Status,
		job.World, job.Error, job.Result, job.ResultAvailable, job.ResultTotalBytes,
		job.StartedAt, job.DurationMs, job.Delivered)
	if err != nil {
		return fmt.Errorf("save background job: %w", err)
	}
	return nil
}

// ListSessionBackgroundJobs returns every terminal job for the session.
func (d *DB) ListSessionBackgroundJobs(sessionID string) ([]SessionBackgroundJob, error) {
	rows, err := d.sql.QueryContext(context.Background(), `
		SELECT id, role, description, model, status, world, error, result,
		       result_available, result_total_bytes, started_at, duration_ms, delivered
		FROM session_background_jobs WHERE session_id = ? ORDER BY started_at DESC`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("list background jobs: %w", err)
	}
	defer rows.Close()

	var out []SessionBackgroundJob
	for rows.Next() {
		var job SessionBackgroundJob
		if err := rows.Scan(&job.ID, &job.Role, &job.Description, &job.Model, &job.Status,
			&job.World, &job.Error, &job.Result, &job.ResultAvailable, &job.ResultTotalBytes,
			&job.StartedAt, &job.DurationMs, &job.Delivered); err != nil {
			return nil, fmt.Errorf("scan background job: %w", err)
		}
		out = append(out, job)
	}
	if err := rows.Err(); err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("list background jobs: %w", err)
	}
	return out, nil
}

// MarkSessionBackgroundJobDelivered flips only the delivery flag on a stored
// terminal job; the retained result is never read or rewritten.
func (d *DB) MarkSessionBackgroundJobDelivered(sessionID, id string) error {
	_, err := d.sql.Exec(`UPDATE session_background_jobs SET delivered = 1 WHERE session_id = ? AND id = ?`, sessionID, id)
	if err != nil {
		return fmt.Errorf("mark background job delivered: %w", err)
	}
	return nil
}

// DeleteSessionBackgroundJob removes one finished job row.
func (d *DB) DeleteSessionBackgroundJob(sessionID, id string) error {
	_, err := d.sql.Exec(`DELETE FROM session_background_jobs WHERE session_id = ? AND id = ?`, sessionID, id)
	if err != nil {
		return fmt.Errorf("delete background job: %w", err)
	}
	return nil
}
