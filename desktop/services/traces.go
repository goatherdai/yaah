package services

import (
	"os"
	"path/filepath"
	"strings"
)

type TraceRecord struct {
	RecordID    string `json:"recordId"`
	SchemaRef   string `json:"schemaRef"`
	Mode        string `json:"mode"`
	CommittedAt string `json:"committedAt"`
	Body        string `json:"body"`
}

// DefaultTraceDBPath resolves yaah's trace store: $YAAH_HOME/trace.db when
// set, otherwise ~/.yaah/trace.db.
func DefaultTraceDBPath() (string, error) {
	if home := os.Getenv("YAAH_HOME"); home != "" {
		return filepath.Join(home, "trace.db"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".yaah", "trace.db"), nil
}

// ListTraceRecords reads recent trace records from trace.db read-only. A
// missing database or an uninitialized database (no records table yet)
// yields an empty list rather than an error.
func ListTraceRecords(dbPath string, limit int) ([]TraceRecord, error) {
	return queryTraceRecords(dbPath, limit, "")
}

// ListSupervisionRecords reads recent supervision-related trace records:
// yaah's intervention/deny facts and the kernel's supervisor firings.
func ListSupervisionRecords(dbPath string, limit int) ([]TraceRecord, error) {
	return queryTraceRecords(dbPath, limit, `WHERE r.schema_ref LIKE 'yaah.supervision.%'
		OR r.schema_ref LIKE 'yaah.supervisor.%'
		OR r.schema_ref LIKE 'goatherd.supervisor.%'`)
}

func queryTraceRecords(dbPath string, limit int, where string) ([]TraceRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	db, err := openStateDBReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	if db == nil {
		return []TraceRecord{}, nil
	}
	defer db.Close()
	rows, err := db.Query(`SELECT r.record_id, r.schema_ref, r.mode, COALESCE(ai.committed_at, ''), r.body_json
		FROM records r LEFT JOIN append_intents ai ON ai.append_intent_id = r.append_intent_id `+where+`
		ORDER BY ai.committed_at DESC LIMIT ?`, limit)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return []TraceRecord{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []TraceRecord{}
	for rows.Next() {
		var rec TraceRecord
		if err := rows.Scan(&rec.RecordID, &rec.SchemaRef, &rec.Mode, &rec.CommittedAt, &rec.Body); err != nil {
			return nil, err
		}
		if len(rec.Body) > 8000 {
			rec.Body = rec.Body[:8000] + "\n…(truncated)"
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
