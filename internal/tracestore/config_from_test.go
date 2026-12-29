package tracestore

import "testing"

// TestConfigFrom_matchesFormerConfigResolution pins ConfigFrom's
// normalization now that config no longer imports this package: trimming and
// the empty-backend SQLite default must not silently change (yaah-jft9).
// The default trace path is resolved by config.Defaults.TraceStore before
// this function is called, so these rows pin that an empty DSN stays empty.
func TestConfigFrom_matchesFormerConfigResolution(t *testing.T) {
	cases := []struct {
		name        string
		backend     string
		dsn         string
		wantBackend string
		wantDSN     string
	}{
		{"whitespace-only backend means sqlite", "   ", "/tmp/custom.db", BackendSQLite, "/tmp/custom.db"},
		{"empty backend keeps a given DSN", "", "/tmp/custom.db", BackendSQLite, "/tmp/custom.db"},
		{"sqlite with empty DSN stays empty — the default path belongs to config.Defaults.TraceStore", BackendSQLite, "", BackendSQLite, ""},
		{"postgres with empty DSN stays empty — the error belongs to Open", BackendPostgres, "", BackendPostgres, ""},
		{"postgres with whitespace-only DSN trims to empty", BackendPostgres, "  \t ", BackendPostgres, ""},
		{"whitespace around backend and DSN is trimmed", "  sqlite  ", "  /tmp/spaced.db  ", BackendSQLite, "/tmp/spaced.db"},
		{"a non-sqlite backend with a DSN keeps both", BackendPostgres, "postgres://db.internal/traces", BackendPostgres, "postgres://db.internal/traces"},
		{"an unknown backend is passed through unvalidated", "boltdb", "/tmp/x.db", "boltdb", "/tmp/x.db"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ConfigFrom(tc.backend, tc.dsn)
			if got.Backend != tc.wantBackend {
				t.Errorf("Backend = %q, want %q", got.Backend, tc.wantBackend)
			}
			if got.DSN != tc.wantDSN {
				t.Errorf("DSN = %q, want %q", got.DSN, tc.wantDSN)
			}
		})
	}
}
