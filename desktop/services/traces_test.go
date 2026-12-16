package services

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestListTraceRecordsReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
CREATE TABLE append_intents (
  append_intent_id TEXT PRIMARY KEY,
  batch_digest TEXT NOT NULL,
  receipt_json TEXT NOT NULL,
  committed_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE records (
  record_id TEXT PRIMARY KEY,
  digest TEXT NOT NULL,
  schema_ref TEXT NOT NULL,
  mode TEXT NOT NULL,
  witness_ref TEXT NOT NULL,
  caused_by_json TEXT NOT NULL,
  body_json TEXT NOT NULL,
  append_intent_id TEXT NOT NULL
);
INSERT INTO append_intents (append_intent_id, batch_digest, receipt_json, committed_at)
VALUES ('intent-1', 'd1', '{}', '2026-12-16T10:00:00Z'),
       ('intent-2', 'd2', '{}', '2026-12-16T11:00:00Z');
INSERT INTO records (record_id, digest, schema_ref, mode, witness_ref, caused_by_json, body_json, append_intent_id)
VALUES ('rec-1', 'rec-1', 'yaah.tool.v1', 'capture', 'w', '{}', '{"tool":"bash"}', 'intent-1'),
       ('rec-2', 'rec-2', 'yaah.llm.v1', 'capture', 'w', '{}', '{"model":"m"}', 'intent-2');
`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	records, err := ListTraceRecords(path, 10)
	if err != nil {
		t.Fatalf("ListTraceRecords: %v", err)
	}
	if len(records) != 2 || records[0].RecordID != "rec-2" || records[1].RecordID != "rec-1" {
		t.Fatalf("records = %+v", records)
	}
	if records[0].SchemaRef != "yaah.llm.v1" || records[0].CommittedAt != "2026-12-16T11:00:00Z" || records[0].Body != `{"model":"m"}` {
		t.Fatalf("record fields = %+v", records[0])
	}

	limited, err := ListTraceRecords(path, 1)
	if err != nil || len(limited) != 1 || limited[0].RecordID != "rec-2" {
		t.Fatalf("limited = %+v, err=%v", limited, err)
	}

	missing, err := ListTraceRecords(filepath.Join(t.TempDir(), "missing.db"), 10)
	if err != nil || len(missing) != 0 {
		t.Fatalf("missing = %+v, err=%v", missing, err)
	}

	emptyPath := filepath.Join(t.TempDir(), "empty.db")
	emptyDB, err := sql.Open("sqlite", emptyPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = emptyDB.Exec(`CREATE TABLE other (x INTEGER)`)
	_ = emptyDB.Close()
	empty, err := ListTraceRecords(emptyPath, 10)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty = %+v, err=%v", empty, err)
	}
}

func TestListSupervisionRecordsFiltersSchemaRefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
CREATE TABLE append_intents (
  append_intent_id TEXT PRIMARY KEY,
  batch_digest TEXT NOT NULL,
  receipt_json TEXT NOT NULL,
  committed_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE records (
  record_id TEXT PRIMARY KEY,
  digest TEXT NOT NULL,
  schema_ref TEXT NOT NULL,
  mode TEXT NOT NULL,
  witness_ref TEXT NOT NULL,
  caused_by_json TEXT NOT NULL,
  body_json TEXT NOT NULL,
  append_intent_id TEXT NOT NULL
);
INSERT INTO append_intents (append_intent_id, batch_digest, receipt_json, committed_at)
VALUES ('i1', 'd1', '{}', '2026-12-16T10:00:00Z'),
       ('i2', 'd2', '{}', '2026-12-16T11:00:00Z'),
       ('i3', 'd3', '{}', '2026-12-16T12:00:00Z');
INSERT INTO records (record_id, digest, schema_ref, mode, witness_ref, caused_by_json, body_json, append_intent_id)
VALUES ('r-tool', 'r-tool', 'yaah.tool.bash.v1', 'capture', 'w', '{}', '{}', 'i1'),
       ('r-int', 'r-int', 'yaah.supervision.intervention.v1', 'capture', 'w', '{}', '{"rule":"high_error_rate"}', 'i2'),
       ('r-kernel', 'r-kernel', 'goatherd.supervisor.inject.v1', 'capture', 'w', '{}', '{"action":"inject"}', 'i3');
`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	records, err := ListSupervisionRecords(path, 10)
	if err != nil {
		t.Fatalf("ListSupervisionRecords: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("records = %+v, want 2", records)
	}
	if records[0].RecordID != "r-kernel" || records[1].RecordID != "r-int" {
		t.Fatalf("record ids = %q, %q", records[0].RecordID, records[1].RecordID)
	}

	missing, err := ListSupervisionRecords(filepath.Join(t.TempDir(), "missing.db"), 10)
	if err != nil || len(missing) != 0 {
		t.Fatalf("missing = %+v, err=%v", missing, err)
	}
}
