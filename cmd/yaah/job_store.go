package yaah

import (
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/memory"
)

// jobStore adapts the session state DB to jobs.Store. The seam keeps
// internal/jobs free of SQLite and internal/memory free of job lifecycle
// concerns, the same shape wakeStore uses for watches.
type jobStore struct {
	db *memory.DB
}

var _ jobs.Store = jobStore{}

func (s jobStore) SaveFinished(sessionID string, job jobs.StoredJob) error {
	return s.db.SaveSessionBackgroundJob(sessionID, memory.SessionBackgroundJob{
		ID:               job.ID,
		Role:             job.Role,
		Description:      job.Description,
		Model:            job.Model,
		Status:           job.Status,
		World:            job.World,
		Error:            job.Error,
		Result:           job.Result,
		ResultAvailable:  job.ResultAvailable,
		ResultTotalBytes: job.ResultTotalBytes,
		StartedAt:        job.StartedAt,
		DurationMs:       job.DurationMs,
		Delivered:        job.Delivered,
	})
}

func (s jobStore) ListFinished(sessionID string) ([]jobs.StoredJob, error) {
	rows, err := s.db.ListSessionBackgroundJobs(sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]jobs.StoredJob, 0, len(rows))
	for _, row := range rows {
		out = append(out, jobs.StoredJob{
			ID:               row.ID,
			Role:             row.Role,
			Description:      row.Description,
			Model:            row.Model,
			Status:           row.Status,
			World:            row.World,
			Error:            row.Error,
			Result:           row.Result,
			ResultAvailable:  row.ResultAvailable,
			ResultTotalBytes: row.ResultTotalBytes,
			StartedAt:        row.StartedAt,
			DurationMs:       row.DurationMs,
			Delivered:        row.Delivered,
		})
	}
	return out, nil
}

func (s jobStore) MarkDelivered(sessionID, id string) error {
	return s.db.MarkSessionBackgroundJobDelivered(sessionID, id)
}

func (s jobStore) DeleteFinished(sessionID, id string) error {
	return s.db.DeleteSessionBackgroundJob(sessionID, id)
}
