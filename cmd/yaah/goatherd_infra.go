// Goatherd trace-infrastructure setup lives here, in the composition root,
// not in the engine: opening the trace store is infrastructure setup, so the
// pipeline neither opens stores nor imports internal/tracestore (yaah-jft9).
// The teardown seam lives in internal/engine (CloseGoatherdInfrastructure).

package yaah

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"

	"github.com/goatherdai/yaah/internal/tracestore"
)

// defaultBusBuffer is the per-subscriber effect bus buffer size used when
// the caller passes zero or a negative value. Moved here from the pipeline
// with initGoatherdInfrastructure, its only user.
const defaultBusBuffer = 64

// initGoatherdInfrastructure creates the session-wide Goatherd trace store,
// effect bus, and scope manager. Called once from wiring — tracing is
// integral, so this always runs — and both the orchestrator and sub-agent
// pipelines host goatherd_trace through this shared store. cfg names the
// backend and its data source (file path for SQLite, connection URL for
// PostgreSQL); file-only side effects (mkdir, chmod) are skipped for
// server backends.
func initGoatherdInfrastructure(cfg tracestore.Config, busBuffer int) (*kerneltrace.SQLiteTraceStore, *kerneltrace.EffectBus, *goatherd.ScopeManager, error) {
	if cfg.IsSQLite() {
		traceDir := filepath.Dir(cfg.DSN)
		// Only tighten the directory we create. The DSN may be relative,
		// in which case traceDir is "." — chmod'ing an existing cwd to
		// 0700 would lock the user out of their own directory.
		_, statErr := os.Stat(traceDir)
		createdDir := os.IsNotExist(statErr)
		if err := os.MkdirAll(traceDir, 0o700); err != nil {
			return nil, nil, nil, fmt.Errorf("goatherd: mkdir %s: %w", traceDir, err)
		}
		// Trace data carries prompts and tool-call details. Restrict access to
		// the session owner on POSIX platforms (Windows uses ACLs and ignores
		// POSIX modes; os.Chmod there only toggles the read-only bit).
		if runtime.GOOS != "windows" && createdDir {
			if err := os.Chmod(traceDir, 0o700); err != nil {
				return nil, nil, nil, fmt.Errorf("goatherd: chmod dir %s: %w", traceDir, err)
			}
		}
	}
	store, err := tracestore.Open(cfg)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("goatherd: open store (%s): %w", cfg.Describe(), err)
	}
	// Tighten the store file itself (SQLite only) the same way: the trace
	// carries prompts and tool-call details, so restrict it to the session
	// owner, POSIX modes only.
	if cfg.IsSQLite() && runtime.GOOS != "windows" {
		if err := os.Chmod(cfg.DSN, 0o600); err != nil {
			return nil, nil, nil, fmt.Errorf("goatherd: chmod store %s: %w", cfg.DSN, err)
		}
	}
	if busBuffer <= 0 {
		busBuffer = defaultBusBuffer
	}
	bus := kerneltrace.NewEffectBus(busBuffer)
	store.WithBus(bus)
	mgr := goatherd.NewScopeManager(store)
	return store, bus, mgr, nil
}
