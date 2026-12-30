// Goatherd trace-infrastructure setup and teardown live here, in the
// composition root, not in the engine: opening the trace store is
// infrastructure setup, so the pipeline neither opens stores nor imports
// internal/tracestore (yaah-jft9).

package yaah

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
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

// closeGoatherdInfrastructure closes the session-wide goatherd trace store
// and its effect bus on a clean session end (plan 07, H2): the store first
// — no more publishes reach the bus — then the bus, whose Close stops its
// subscriber goroutines. Both are idempotent (the store's database Close
// and the bus's closed guard), so a close that already happened — the
// wiring's recovery-failure path closes the store it never hands over —
// is a no-op, not a fabricated failure. Failures warn rather than
// propagate: the clean-exit path reports its teardown failures the same
// way the workspace sandbox destroy does, and its callers have no error
// contract to join into.
func closeGoatherdInfrastructure(store pipeline.TraceSink, bus *kerneltrace.EffectBus) {
	if !pipeline.SinkIsNil(store) {
		if err := store.Close(context.Background()); err != nil {
			slog.Warn("goatherd trace store close failed", "err", err)
		}
	}
	if bus != nil {
		bus.Close()
	}
}
