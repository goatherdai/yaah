package memory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// The compaction archive: the message rows a conversation rollover DROPS,
// kept so a resumed view can show the scrollback the live session kept
// (yaah-mxly).
//
// The active conversation is a REBASED window, not a log: every rollover
// (compaction, emergency trim) deletes the session's rows and re-persists the
// kept tail (internal/agent/persist.go Rebase). That is the right shape for
// the model's context — it is what makes the stored transcript the next
// prompt — but it makes a resume lossy: a live session keeps its scrollback
// across the rollover, and a resumed one used to restart at the rollover
// card. These rows are the recovery of that history, in a table that is
// deliberately not the one the model reads:
//
//   - Display-only. Archive rows are never loaded into the prompt, never
//     embedded, never searched, so the model cannot be re-poisoned by history
//     that compaction was invoked to evict.
//   - Generation-keyed. `gen` numbers the rollovers of one session in order,
//     so the reader can reconstruct the original sequence (oldest generation
//     first, original idx inside it) and a prune can shed whole rollovers
//     without leaving a spliced half-history behind.
//   - Best-effort at the write site. Archiving is replay history, never
//     turn data: internal/agent treats a failure here as a warning and
//     proceeds with the rollover.

// ArchiveMessages appends one rollover's dropped rows as generation gen. The
// rows keep their ORIGINAL idx — the position they held in the active
// transcript — so ordering inside a generation is the order the user saw.
// The whole batch lands in one transaction: a half-written generation would
// render as a spliced transcript on the next resume, which is worse than no
// archived generation at all.
func (d *DB) ArchiveMessages(sessionID string, gen int, msgs []Message) error {
	if len(msgs) == 0 {
		return nil
	}
	tx, err := d.sql.BeginTx(context.Background(), nil)
	if err != nil {
		return fmt.Errorf("archive transcript: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(`
		INSERT INTO transcript_archive
			(session_id, gen, idx, role, content, reasoning_content, reasoning_signature, tool_name, tool_call_id, tool_calls, ts, id, trace_id, turn_id, outcome, duration_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(session_id, gen, idx) DO NOTHING`)
	if err != nil {
		return fmt.Errorf("archive transcript: prepare: %w", err)
	}
	defer stmt.Close()
	for _, m := range msgs {
		if _, err := stmt.Exec(sessionID, gen, m.Idx, m.Role, m.Content, m.ReasoningContent, m.ReasoningSignature, m.ToolName, m.ToolCallID, m.ToolCalls, m.Timestamp, m.ID, m.TraceID, m.TurnID, m.Outcome, m.DurationMs); err != nil {
			return fmt.Errorf("archive transcript gen %d idx %d: %w", gen, m.Idx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("archive transcript: commit: %w", err)
	}
	return nil
}

// GetTranscriptArchive returns every archived row of a session, oldest
// rollover first and, inside a rollover, in the order the rows held before
// they were dropped. The caller owns the slice.
func (d *DB) GetTranscriptArchive(sessionID string) ([]Message, error) {
	rows, err := d.sql.Query(`
		SELECT session_id, gen, idx, role, content, COALESCE(reasoning_content, ''), COALESCE(reasoning_signature, ''), COALESCE(tool_name, ''), COALESCE(tool_call_id, ''), COALESCE(tool_calls, ''), ts, COALESCE(id, ''), COALESCE(trace_id, ''), COALESCE(turn_id, ''), COALESCE(outcome, ''), COALESCE(duration_ms, 0)
		FROM transcript_archive
		WHERE session_id = ?
		ORDER BY gen, idx
	`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("read transcript archive: %w", err)
	}
	defer rows.Close()

	var results []Message
	for rows.Next() {
		var (
			m   Message
			gen int
		)
		if err := rows.Scan(&m.SessionID, &gen, &m.Idx, &m.Role, &m.Content, &m.ReasoningContent, &m.ReasoningSignature, &m.ToolName, &m.ToolCallID, &m.ToolCalls, &m.Timestamp, &m.ID, &m.TraceID, &m.TurnID, &m.Outcome, &m.DurationMs); err != nil {
			return nil, err
		}
		results = append(results, m)
	}
	return results, rows.Err()
}

// TranscriptArchiveGenerations reports the rollover generations this session
// has archived, oldest first. It is the grouped form of
// GetTranscriptArchive: a caller that needs to know where one rollover ends
// and the next begins reads the boundaries here rather than re-deriving them
// from row positions.
func (d *DB) TranscriptArchiveGenerations(sessionID string) ([]int, error) {
	rows, err := d.sql.Query(`
		SELECT gen FROM transcript_archive
		WHERE session_id = ?
		GROUP BY gen
		ORDER BY gen
	`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("read transcript archive generations: %w", err)
	}
	defer rows.Close()

	var gens []int
	for rows.Next() {
		var gen int
		if err := rows.Scan(&gen); err != nil {
			return nil, err
		}
		gens = append(gens, gen)
	}
	return gens, rows.Err()
}

// MaxTranscriptGen returns the highest archived generation of a session, or
// -1 when nothing is archived. The rollover writer numbers a new generation
// max+1, so an empty archive starts at 0 and a resumed process continues the
// session's numbering instead of restarting it.
func (d *DB) MaxTranscriptGen(sessionID string) (int, error) {
	var gen int
	err := d.sql.QueryRow(`SELECT gen FROM transcript_archive WHERE session_id = ? ORDER BY gen DESC LIMIT 1`, sessionID).Scan(&gen)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return -1, nil
		}
		return -1, fmt.Errorf("read transcript archive max gen: %w", err)
	}
	return gen, nil
}

// PruneTranscriptArchive bounds the archive at the newest maxRows rows,
// dropping OLD rollovers whole. Whole-generation granularity is deliberate: a
// partially pruned generation would render as a history with a hole punched
// in it, whereas dropping the oldest generation loses the oldest context
// contiguously — the same trade the live view makes when it trims retained
// scrollback. The newest generation is always kept, even when it alone
// exceeds maxRows (the rollover that just happened is the one a resume needs
// most), and maxRows <= 0 disables pruning rather than emptying the archive.
func (d *DB) PruneTranscriptArchive(sessionID string, maxRows int) error {
	if maxRows <= 0 {
		return nil
	}
	rows, err := d.sql.Query(`
		SELECT gen, COUNT(*) FROM transcript_archive
		WHERE session_id = ?
		GROUP BY gen
		ORDER BY gen DESC
	`, sessionID)
	if err != nil {
		return fmt.Errorf("prune transcript archive: count: %w", err)
	}
	defer rows.Close()

	kept := 0
	cutThrough := 0 // every generation <= cutThrough is dropped
	found := false
	for rows.Next() {
		var (
			gen   int
			count int
		)
		if err := rows.Scan(&gen, &count); err != nil {
			return err
		}
		if kept > 0 && kept+count > maxRows {
			cutThrough = gen
			found = true
			break
		}
		kept += count
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if !found {
		return nil
	}
	if _, err := d.sql.Exec(`DELETE FROM transcript_archive WHERE session_id = ? AND gen <= ?`, sessionID, cutThrough); err != nil {
		return fmt.Errorf("prune transcript archive: delete: %w", err)
	}
	return nil
}

// DeleteTranscriptArchive removes a session's archived history. Session
// deletion calls the same statement inside its own transaction; this method
// exists for the callers that drop the archive without dropping the session
// (and for tests that need a clean slate).
func (d *DB) DeleteTranscriptArchive(sessionID string) error {
	if _, err := d.sql.Exec(`DELETE FROM transcript_archive WHERE session_id = ?`, sessionID); err != nil {
		return fmt.Errorf("delete transcript archive: %w", err)
	}
	return nil
}
