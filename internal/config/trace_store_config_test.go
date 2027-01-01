package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goatherdai/yaah/internal/tracestore"
)

func writeTraceConfig(t *testing.T, yaml string) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)
	if err := os.WriteFile(filepath.Join(tmp, "config.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatalf("WriteFile() error: %v", err)
	}
}

// The goatherd_trace stanza resolves traces' backend and DSN; the
// deprecated flat goatherd_trace_path remains the SQLite fallback. Both
// must keep working: existing configurations never change meaning.
func TestLoad_goatherdTraceStanza(t *testing.T) {
	writeTraceConfig(t, `
agents:
  default:
    goatherd_trace:
      backend: postgres
      dsn: postgres://u:p@db.internal:5432/traces
`)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	backend, dsn := cfg.Agent.Default.TraceStore()
	if backend != "postgres" {
		t.Errorf("backend = %q, want postgres", backend)
	}
	if dsn != "postgres://u:p@db.internal:5432/traces" {
		t.Errorf("dsn = %q", dsn)
	}
}

func TestLoad_goatherdTraceStanzaDSNTildeExpanded(t *testing.T) {
	writeTraceConfig(t, `
agents:
  default:
    goatherd_trace:
      dsn: ~/traces/trace.db
`)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	backend, dsn := cfg.Agent.Default.TraceStore()
	if backend != "sqlite" {
		t.Errorf("backend = %q, want the sqlite default", backend)
	}
	home, _ := os.UserHomeDir()
	if want := filepath.Join(home, "traces", "trace.db"); dsn != want {
		t.Errorf("dsn = %q, want %q (tilde expanded)", dsn, want)
	}
}

func TestLoad_goatherdTraceStanzaOverridesLegacyPath(t *testing.T) {
	// The stanza's DSN wins over the legacy flat key: new configuration
	// must not be silently shadowed by a leftover goatherd_trace_path.
	writeTraceConfig(t, `
agents:
  default:
    goatherd_trace_path: /tmp/legacy/trace.db
    goatherd_trace:
      dsn: /tmp/new/trace.db
`)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	backend, dsn := cfg.Agent.Default.TraceStore()
	if dsn != "/tmp/new/trace.db" {
		t.Errorf("dsn = %q, want the stanza's DSN to win", dsn)
	}
	if backend != "sqlite" {
		t.Errorf("backend = %q, want the sqlite default", backend)
	}
}

func TestTraceStore_defaultsToSQLiteTracePath(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("YAAH_HOME", tmp)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	// Nothing configured: the sqlite backend against the default yaah-home
	// trace file — the pre-stanza behavior, byte for byte.
	backend, dsn := cfg.Agent.Default.TraceStore()
	if backend != "sqlite" {
		t.Errorf("backend = %q, want sqlite", backend)
	}
	if want := filepath.Join(tmp, "trace.db"); dsn != want {
		t.Errorf("dsn = %q, want %q", dsn, want)
	}
}

func TestTraceStore_legacyPathStillResolves(t *testing.T) {
	// The deprecated flat key, no stanza: existing configurations keep
	// working — the path is the sqlite DSN.
	d := Defaults{GoatherdTracePath: "/tmp/legacy/trace.db"}
	backend, dsn := d.TraceStore()
	if backend != "sqlite" || dsn != "/tmp/legacy/trace.db" {
		t.Errorf("legacy path resolution = %q/%q, want sqlite /tmp/legacy/trace.db", backend, dsn)
	}
}

// TestTraceBackendLiteralsMatchStore pins config's copy of the backend
// literals to the store's constants. Config must not import the trace store
// (it still imports the permission-rule vocabulary internal/permissionrules, so it is not a leaf), so Defaults.TraceStore
// compares against the literals "sqlite"/"postgres"; this test is what keeps
// the two equal. A test file may import tracestore: only non-test files are
// held to the boundary rule. If either side changes without the other, a
// configured backend would silently stop matching the store's.
func TestTraceBackendLiteralsMatchStore(t *testing.T) {
	if string(tracestore.BackendSQLite) != "sqlite" {
		t.Fatalf("tracestore.BackendSQLite = %q, but Defaults.TraceStore compares against the literal %q; the literal in Defaults.TraceStore and these constants must change together",
			tracestore.BackendSQLite, "sqlite")
	}
	if string(tracestore.BackendPostgres) != "postgres" {
		t.Fatalf("tracestore.BackendPostgres = %q, but Defaults.TraceStore compares against the literal %q; the literal in Defaults.TraceStore and these constants must change together",
			tracestore.BackendPostgres, "postgres")
	}
}
