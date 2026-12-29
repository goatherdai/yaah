package doctor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	shepherdtrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/janitor"
	"github.com/goatherdai/yaah/internal/tracestore"
)

// CheckGoatherd reports the goatherd-tracing health (adoption plan
// R2): the store must open and a recovery must rebuild — and the
// recovery counts are the check's substance: scopes, roots, re-adopted
// worktrees, and the warn-only buckets (orphans, missing, unadopted)
// that surface leftover or lost work. Tracing is integral, so the
// resolved store path is always reported.
func CheckGoatherd(cfg *config.Config, cfgErr error) Check {
	const label = "Goatherd tracing"
	if cfgErr != nil || cfg == nil {
		return Check{Label: label, Status: "WARN", Detail: "config unavailable"}
	}
	backend, dsn := cfg.Agent.Default.TraceStore()
	traceCfg := tracestore.ConfigFrom(backend, dsn)
	// Runtime creates the SQLite store's parent directory before opening
	// the store; the diagnostic must not fail a state the next session
	// start would auto-heal (R2 review). Server backends have no directory
	// to create.
	if traceCfg.IsSQLite() {
		traceDir := filepath.Dir(traceCfg.DSN)
		if err := os.MkdirAll(traceDir, 0o700); err != nil {
			return Check{Label: label, Status: "FAIL", Detail: "trace dir " + traceDir + ": " + err.Error()}
		}
	}
	store, err := tracestore.Open(traceCfg)
	if err != nil {
		return Check{Label: label, Status: "FAIL", Detail: "trace store " + traceCfg.Describe() + ": " + err.Error()}
	}
	defer store.Close(context.Background())
	repoPath := cfg.Agent.Default.RetainedRepoPath
	if repoPath == "" {
		repoPath, _ = os.Getwd()
	}
	if repoPath == "" {
		// The same condition runtime downgrades to a warning — the
		// row says the recovery was skipped, not that tracing broke.
		return Check{Label: label, Status: "WARN", Detail: "no repository resolved — recovery skipped"}
	}
	// adoptRoots: the doctor has no session, so the local-mode rule
	// applies; the throwaway registry is discarded either way and the
	// root counts do not depend on it.
	_, report, err := recovery.Recover(context.Background(), store, repoPath, true, nil)
	if err != nil {
		return Check{Label: label, Status: "FAIL", Detail: "recovery: " + err.Error()}
	}
	detail := fmt.Sprintf("recovery rebuilt %d scope(s) (%d root(s)), %d worktree(s) re-adopted",
		report.Scopes, report.Roots, len(report.Adopted))
	status := "OK"
	var warns []string
	if n := len(report.Orphans); n > 0 {
		warns = append(warns, fmt.Sprintf("%d orphaned worktree(s): %s", n, joinPaths(report.Orphans[0].Path, n)))
	}
	if n := len(report.Missing); n > 0 {
		warns = append(warns, fmt.Sprintf("%d missing worktree(s): %s", n, joinPaths(report.Missing[0].Path, n)))
	}
	if n := len(report.Unadopted); n > 0 {
		warns = append(warns, fmt.Sprintf("%d unadopted worktree(s): %s", n, joinPaths(report.Unadopted[0].Path, n)))
	}
	if n := len(report.Quarantined); n > 0 {
		q := report.Quarantined[0]
		loc := q.Owner
		if q.Path != "" {
			loc = q.Path
		}
		warns = append(warns, fmt.Sprintf("%d quarantined scope(s): %s — contradictory trace records; not recovered", n, joinPaths(loc, n)))
	}
	// The janitor classifies the same recovery report into reclaimable
	// residue (settled worktrees past teardown, scratch). It is
	// informational: the doctor never deletes, it just tells the operator
	// the sweep exists and what it would take. The configured age
	// threshold must match `janitor run`'s — the doctor and the command
	// must agree on what is reclaimable.
	age := time.Duration(0)
	if d := strings.TrimSpace(cfg.Agent.Default.Janitor.SettledWorktreeAge); d != "" {
		if parsed, perr := time.ParseDuration(d); perr == nil && parsed > 0 {
			age = parsed
		}
	}
	if n, totalBytes := janitorReclaimable(context.Background(), store, report, repoPath, age); n > 0 {
		warns = append(warns, fmt.Sprintf("%d reclaimable residue target(s) (%s): run `yaah janitor scan`", n, humanBytesDoctor(totalBytes)))
	}
	if len(warns) > 0 {
		status = "WARN"
		detail = detail + " — " + strings.Join(warns, "; ")
	}
	return Check{Label: label, Status: status, Detail: detail}
}

// janitorReclaimable classifies the recovery report into reclaimable
// residue (settled worktrees past teardown + their scratch, and settled
// proposal artifact directories). The doctor never deletes: it reports the
// count and bytes so the operator knows the sweep is pending. Classification
// failure is non-fatal — the doctor's tracing row is about the store, not the
// janitor.
func janitorReclaimable(ctx context.Context, store *shepherdtrace.SQLiteTraceStore, report *recovery.Report, repoPath string, age time.Duration) (targets int, totalBytes int64) {
	defer func() {
		if r := recover(); r != nil {
			targets, totalBytes = 0, 0 // classification must never crash the doctor
		}
	}()
	// repoPath is the collector's target repository, needed for both the
	// registry liveness checks and the proposal-artifact scan. The caller
	// passes the resolved retained repo path so the scan runs even with an
	// empty Orphans bucket — a repo with only stranded settled worktrees or
	// proposal-artifact residue still has reclaimable residue the doctor must
	// surface. Fall back to a recorded repo from the report when the caller has
	// none.
	if repoPath == "" {
		for _, o := range report.Orphans {
			if o.Repo != "" {
				repoPath = o.Repo
				break
			}
		}
	}
	if repoPath == "" {
		for _, u := range report.Unadopted {
			if u.Repo != "" {
				repoPath = u.Repo
				break
			}
		}
	}
	if repoPath == "" {
		return 0, 0
	}
	collector := janitor.NewCollector(store, report, repoPath, janitor.SweepOptions{SettledWorktreeAge: age})
	found, err := collector.Targets(ctx)
	if err != nil {
		return 0, 0
	}
	var sum int64
	for _, t := range found {
		sum += t.Bytes
	}
	return len(found), sum
}
