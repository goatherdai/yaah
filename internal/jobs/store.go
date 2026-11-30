package jobs

// StoredJob is the durable projection of a terminal background job. Only
// finished jobs are persisted: in-flight work is restart-scoped and is never
// resumed (yaah-1559). Result is the full pageable text, not the snapshot's
// bounded head, so subagent_jobs status keeps working after a restart.
type StoredJob struct {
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
	StartedAt        int64 // Unix milliseconds
	DurationMs       int64
	// Delivered records whose completion wake/follow-up reached the session.
	// An undelivered terminal row is re-woken on resume (yaah-1559 review).
	Delivered bool
}

// Store is the narrow persistence seam. The session owns the concrete store;
// internal/jobs stays free of SQLite and internal/memory stays free of jobs.
type Store interface {
	SaveFinished(sessionID string, job StoredJob) error
	ListFinished(sessionID string) ([]StoredJob, error)
	DeleteFinished(sessionID, id string) error
	// MarkDelivered flips only the delivery flag; avoid reading and rewriting
	// a retained result on every completion.
	MarkDelivered(sessionID, id string) error
}
