package yaah

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/goatherdai/yaah/internal/tracestore"
)

func TestInitGoatherdInfrastructure(t *testing.T) {
	dir := t.TempDir()

	store, bus, mgr, err := initGoatherdInfrastructure(tracestore.Config{DSN: filepath.Join(dir, "trace.db")}, 0)
	if err != nil {
		t.Fatalf("initGoatherdInfrastructure: %v", err)
	}
	defer func() {
		_ = store.Close(context.Background())
		bus.Close()
	}()

	if store == nil || bus == nil || mgr == nil {
		t.Fatal("store, bus, and manager must all be non-nil")
	}

	// The scope manager creates scopes over the initialized store.
	scope, err := mgr.Create("init-test", nil)
	if err != nil {
		t.Fatalf("mgr.Create: %v", err)
	}
	if scope.OwnerID() != "init-test" {
		t.Errorf("scope owner = %q, want init-test", scope.OwnerID())
	}
}

func TestInitGoatherdInfrastructure_UnwritableDir(t *testing.T) {
	// A path that cannot be created (a regular file blocks the directory).
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker file: %v", err)
	}

	_, _, _, err := initGoatherdInfrastructure(tracestore.Config{DSN: filepath.Join(blocker, "traces")}, 0)
	if err == nil {
		t.Error("expected an error when the trace directory cannot be created")
	}
}

// TestInitGoatherdInfrastructure_SetsSQLitePermissions pins the file
// permissions the SQLite path applies: the trace directory 0700 and the
// store file 0600 — the trace carries prompts and tool-call details, so
// both must stay restricted to the session owner. It also pins the
// opposite for a directory the session did not create, which keeps its
// mode (the createdDir guard). POSIX-only: Windows uses ACLs and ignores
// POSIX modes (os.Chmod there only toggles the read-only bit).
func TestInitGoatherdInfrastructure_SetsSQLitePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the mkdir/chmod permissions are POSIX-only")
	}

	t.Run("creates dir", func(t *testing.T) {
		dir := t.TempDir()

		store, bus, _, err := initGoatherdInfrastructure(tracestore.Config{DSN: filepath.Join(dir, "traces", "t.db")}, 0)
		if err != nil {
			t.Fatalf("initGoatherdInfrastructure: %v", err)
		}
		defer func() {
			_ = store.Close(context.Background())
			bus.Close()
		}()

		traceDir, err := os.Stat(filepath.Join(dir, "traces"))
		if err != nil {
			t.Fatalf("stat trace dir: %v", err)
		}
		if got := traceDir.Mode().Perm(); got != 0o700 {
			t.Errorf("trace dir mode = %o, want 700", got)
		}
		storeFile, err := os.Stat(filepath.Join(dir, "traces", "t.db"))
		if err != nil {
			t.Fatalf("stat store file: %v", err)
		}
		if got := storeFile.Mode().Perm(); got != 0o600 {
			t.Errorf("store file mode = %o, want 600", got)
		}
	})

	// init only tightens a directory it created itself (the createdDir
	// guard in initGoatherdInfrastructure): a pre-existing trace dir keeps
	// its mode. The pre-create is followed by an explicit chmod because
	// os.Mkdir is umask-filtered: under a stricter umask (027, 077) it
	// would yield 0750 or 0700 and the equality below would fail for a
	// reason that has nothing to do with the guard under test.
	t.Run("leaves existing dir alone", func(t *testing.T) {
		dir := t.TempDir()
		traceDirPath := filepath.Join(dir, "traces")
		if err := os.Mkdir(traceDirPath, 0o755); err != nil {
			t.Fatalf("mkdir traces: %v", err)
		}
		if err := os.Chmod(traceDirPath, 0o755); err != nil {
			t.Fatalf("chmod traces: %v", err)
		}

		store, bus, _, err := initGoatherdInfrastructure(tracestore.Config{DSN: filepath.Join(dir, "traces", "t.db")}, 0)
		if err != nil {
			t.Fatalf("initGoatherdInfrastructure: %v", err)
		}
		defer func() {
			_ = store.Close(context.Background())
			bus.Close()
		}()

		traceDir, err := os.Stat(traceDirPath)
		if err != nil {
			t.Fatalf("stat trace dir: %v", err)
		}
		if got := traceDir.Mode().Perm(); got != 0o755 {
			t.Errorf("pre-existing trace dir mode = %o, want 755 (init must not tighten a directory it did not create)", got)
		}
		storeFile, err := os.Stat(filepath.Join(dir, "traces", "t.db"))
		if err != nil {
			t.Fatalf("stat store file: %v", err)
		}
		if got := storeFile.Mode().Perm(); got != 0o600 {
			t.Errorf("store file mode = %o, want 600", got)
		}
	})
}
