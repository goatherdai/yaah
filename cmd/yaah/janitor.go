package yaah

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	shepherdtrace "github.com/goatherdai/goatherd-kernel"

	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/janitor"
	"github.com/goatherdai/yaah/internal/tracestore"
)

// janitorCmd reports dispatch residue — stranded worktrees, confinement
// scratch, leaked containers — classified from the trace's proposal
// lifecycle facts (janitor-plan.md). Scan is read-only: `janitor run`
// (the reclamation mode) is a later phase; nothing deletes here.
var janitorCmd = &cobra.Command{
	Use:   "janitor",
	Short: "Scan dispatch residue: stranded worktrees, scratch, containers",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return fmt.Errorf("janitor: pick a mode — `yaah janitor scan`")
	},
}

var janitorScanCmd = &cobra.Command{
	Use:   "scan",
	Short: "Classify and report dispatch residue (read-only)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		report, cleanup, err := janitorScan(cmd.Context())
		if cleanup != nil {
			defer cleanup()
		}
		if err != nil {
			return err
		}
		printJanitorReport(cmd.OutOrStdout(), report)
		return nil
	},
}

var janitorRunCmd = &cobra.Command{
	Use:   "run",
	Short: "Reclaim the safe residue set: scratch always, worktrees and settled artifacts past the age threshold",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		force, _ := cmd.Flags().GetBool("force")
		return janitorRun(cmd.Context(), cmd.OutOrStdout(), dryRun, force)
	},
}

// janitorScan wires the three read-only sources: the trace store (proposal
// lifecycle facts), recovery's registry (scope ids and worktree paths), and
// the filesystem. The trace opens READ-ONLY: a scan creates no directory,
// writes no schema, and touches no journal state — a viewer pointed at a
// wrong path fails loudly instead of materializing a store, and a missing
// trace reports nothing to clean rather than conjuring one.
func janitorScan(ctx context.Context) (*janitor.Report, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("janitor: load config: %w", err)
	}
	repoPath := cfg.Agent.Default.RetainedRepoPath
	if repoPath == "" {
		repoPath, _ = os.Getwd()
	}
	traceCfg := cfg.Agent.Default.TraceStoreConfig()

	// A missing SQLite trace store only removes the trace-derived worktree
	// classification; proposal artifacts are filesystem-only residue and are
	// still scanned. A present store classifies both.
	cleanup := func() {}
	var report *janitor.Report
	var store *shepherdtrace.SQLiteTraceStore
	registry := &recovery.Report{}
	if traceCfg.IsSQLite() {
		if _, statErr := os.Stat(traceCfg.DSN); errors.Is(statErr, os.ErrNotExist) {
			report = &janitor.Report{GeneratedAt: time.Now()}
		}
	}
	if report == nil {
		store, err = tracestore.OpenReadOnly(traceCfg)
		if err != nil {
			return nil, nil, fmt.Errorf("janitor: trace store (%s): %w", traceCfg.Describe(), err)
		}
		cleanup = func() { store.Close(context.Background()) }
		_, registry, err = recovery.Recover(ctx, store, repoPath, true, nil)
		if err != nil {
			return nil, cleanup, fmt.Errorf("janitor: recovery: %w", err)
		}
		report, err = janitor.Classify(ctx, store, registry)
		if err != nil {
			return nil, cleanup, fmt.Errorf("janitor: classify: %w", err)
		}
		report.Findings = append(report.Findings, janitor.ScanScratch(report.Findings)...)
	}
	report.Findings = append(report.Findings, janitor.ScanProposalArtifacts(repoPath)...)
	sort.Slice(report.Findings, func(i, j int) bool {
		if report.Findings[i].Kind != report.Findings[j].Kind {
			return report.Findings[i].Kind < report.Findings[j].Kind
		}
		return report.Findings[i].Path < report.Findings[j].Path
	})

	// Totals. TotalBytes is all residue (what the listing shows).
	// ReclaimableBytes is what `janitor run` would actually reclaim non-force:
	// the age-aware safe set from the collector, NOT every SafeToDelete finding
	// — a settled artifact or worktree is listed residue but only reclaimable
	// once past the configured settled_worktree_age, and never when that gate
	// is disabled (yaah-8esy Robin r3). SafeToDelete is re-derived from that
	// same set so each finding's verdict and the reclaimable-now total agree.
	sweepOpts, err := janitorSweepOptions(cfg, false)
	if err != nil {
		return nil, cleanup, err
	}
	collector := janitor.NewCollector(store, registry, repoPath, sweepOpts)
	targets, terr := collector.Targets(ctx)
	if terr != nil {
		return nil, cleanup, fmt.Errorf("janitor: classify: %w", terr)
	}
	reclaimable := make(map[string]bool, len(targets))
	report.ReclaimableBytes, report.TotalBytes = 0, 0
	for _, t := range targets {
		reclaimable[t.Path] = true
		report.ReclaimableBytes += t.Bytes
	}
	// The worktree finding already owns the scratch bytes inside it, so
	// scratch findings are breakdown, not a second claim — skip them in the
	// totals entirely. Every other finding is total residue; its SafeToDelete
	// verdict follows run's age-aware safe set.
	for i := range report.Findings {
		f := &report.Findings[i]
		if f.Kind == janitor.KindScratch {
			continue
		}
		report.TotalBytes += f.Bytes
		f.SafeToDelete = reclaimable[f.Path]
	}
	return report, cleanup, nil
}

// janitorSweepOptions builds the sweep options from config, validating the
// configured age once so `scan` and `run` share the same gate: a scan's
// reclaimable-now total must equal what a non-force run would reclaim. A
// negative duration is a config error, not "reclaim immediately".
func janitorSweepOptions(cfg *config.Config, force bool) (janitor.SweepOptions, error) {
	var opts janitor.SweepOptions
	if cfg.Agent.Default.Janitor.SettledWorktreeAge != "" {
		d, derr := time.ParseDuration(cfg.Agent.Default.Janitor.SettledWorktreeAge)
		if derr != nil {
			return opts, fmt.Errorf("janitor: settled_worktree_age %q: %w", cfg.Agent.Default.Janitor.SettledWorktreeAge, derr)
		}
		// A negative duration is a config error, not "reclaim immediately":
		// refuse it loudly instead of silently disabling the review window.
		if d < 0 {
			return opts, fmt.Errorf("janitor: settled_worktree_age %q is negative; use 0 or omit to disable worktree reclamation", cfg.Agent.Default.Janitor.SettledWorktreeAge)
		}
		opts.SettledWorktreeAge = d
	}
	opts.Force = force
	return opts, nil
}

// janitorRun reclaims the safe set: scratch directories always; settled
// worktrees and settled proposal artifacts only past the configured age
// threshold (a settled worktree is a landed delta's shadow, and a settled
// artifact a landed host write whose removal was missed — the age gate is the
// human-review window). Interrupted proposal artifacts are reclaimed only
// under force, and only once their applying marker is stale (the liveness
// guard against racing a live settlement); force otherwise just lifts the age
// gate for deliberate same-day cleanup. Proposal artifacts need no trace
// store, so a missing store still reclaims them.
func janitorRun(ctx context.Context, w io.Writer, dryRun, force bool) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("janitor: load config: %w", err)
	}
	repoPath := cfg.Agent.Default.RetainedRepoPath
	if repoPath == "" {
		repoPath, _ = os.Getwd()
	}

	// Always validate the configured duration — force lifts the age
	// gate, it does not excuse a malformed or negative config value. The same
	// gate drives `scan`, so a scan's reclaimable-now total matches a non-force
	// run (janitorSweepOptions).
	opts, err := janitorSweepOptions(cfg, force)
	if err != nil {
		return err
	}

	// The trace store supplies the worktree lifecycle classification. When the
	// SQLite store is absent that part is unavailable, but proposal artifacts
	// are filesystem-only residue and are still reclaimed — the collector
	// skips the trace-derived worktree pass for a nil store and scans the
	// artifact directory directly.
	traceCfg := cfg.Agent.Default.TraceStoreConfig()
	var store *shepherdtrace.SQLiteTraceStore
	registry := &recovery.Report{}
	hasStore := true
	if traceCfg.IsSQLite() {
		if _, statErr := os.Stat(traceCfg.DSN); errors.Is(statErr, os.ErrNotExist) {
			hasStore = false
		}
	}
	if hasStore {
		store, err = tracestore.OpenReadOnly(traceCfg)
		if err != nil {
			return fmt.Errorf("janitor: trace store (%s): %w", traceCfg.Describe(), err)
		}
		defer store.Close(context.Background())
		_, registry, err = recovery.Recover(ctx, store, repoPath, true, nil)
		if err != nil {
			return fmt.Errorf("janitor: recovery: %w", err)
		}
	}

	collector := janitor.NewCollector(store, registry, repoPath, opts)

	targets, err := collector.Targets(ctx)
	if err != nil {
		return fmt.Errorf("janitor: classify: %w", err)
	}

	if dryRun {
		if len(targets) == 0 {
			fmt.Fprintln(w, "nothing to reclaim.")
			return nil
		}
		fmt.Fprintln(w, "dry-run: would reclaim:")
		var bytes int64
		for _, t := range targets {
			fmt.Fprintf(w, "  %-12s %10s  %s\n    %s\n", t.Kind, humanBytes(t.Bytes), t.Path, t.Reason)
			bytes += t.Bytes
		}
		fmt.Fprintf(w, "total: %s across %d target(s); nothing was deleted (dry-run).\n", humanBytes(bytes), len(targets))
		return nil
	}

	if len(targets) == 0 {
		fmt.Fprintln(w, "nothing to reclaim.")
		return nil
	}

	// Single-flight per backend: a second concurrent run defers to the
	// first, exactly like the retention sweep's guard.
	key := traceCfg.Backend + "|" + traceCfg.DSN
	claimed, done := janitorClaim(key)
	if !claimed {
		fmt.Fprintln(w, "another janitor run is in flight; this one defers.")
		return nil
	}
	defer done()

	res := collector.Execute(ctx, targets)
	janitor.LogResult(res)
	fmt.Fprintf(w, "reclaimed %s: %d worktree(s), %d scratch dir(s), %d artifact dir(s)",
		humanBytes(res.ReclaimedBytes), res.DeletedWorktrees, res.DeletedScratch, res.DeletedArtifacts)
	if len(res.Failed) > 0 {
		// Incomplete reclamation is a failure for automation: exit
		// non-zero so scripts and supervisors see it.
		fmt.Fprintf(w, "; %d failed (see logs, retried next run)", len(res.Failed))
		fmt.Fprintln(w)
		return fmt.Errorf("janitor: %d deletion(s) failed", len(res.Failed))
	}
	fmt.Fprintln(w)
	return nil
}

// janitorClaim implements the process-wide single-flight guard: the first
// caller for a store key claims it, later callers defer.
func janitorClaim(key string) (claimed bool, done func()) {
	janitorMu.Lock()
	defer janitorMu.Unlock()
	if janitorRunning[key] {
		return false, func() {}
	}
	janitorRunning[key] = true
	return true, func() {
		janitorMu.Lock()
		janitorRunning[key] = false
		janitorMu.Unlock()
	}
}

var (
	janitorMu      sync.Mutex
	janitorRunning = map[string]bool{}
)

// printJanitorReport renders the classification, safe set first, with a
// one-line reason per finding — the evidence, not just the verdict.
func printJanitorReport(w io.Writer, report *janitor.Report) {
	fmt.Fprintf(w, "janitor scanned %d scope(s) (%d root(s)) at %s\n",
		report.Scopes, report.Roots, report.GeneratedAt.Format("2006-01-02 15:04:05"))
	if len(report.Findings) == 0 {
		fmt.Fprintln(w, "no dispatch residue found.")
		return
	}

	order := map[janitor.Kind]int{
		janitor.KindScratch:          0,
		janitor.KindSettledWorktree:  1,
		janitor.KindStrandedSettled:  2,
		janitor.KindProposalArtifact: 3,
		janitor.KindSealedUnsettled:  4,
		janitor.KindUnsealedResidue:  5,
		janitor.KindAdopted:          6,
		janitor.KindMissing:          7,
		janitor.KindQuarantined:      8,
	}
	sorted := make([]janitor.Finding, len(report.Findings))
	copy(sorted, report.Findings)
	sort.Slice(sorted, func(i, j int) bool {
		if order[sorted[i].Kind] != order[sorted[j].Kind] {
			return order[sorted[i].Kind] < order[sorted[j].Kind]
		}
		return sorted[i].Bytes > sorted[j].Bytes
	})

	for _, f := range sorted {
		verdict := "report"
		if f.SafeToDelete {
			verdict = "reclaimable"
		}
		fmt.Fprintf(w, "  %-12s [%s] %10s  %s\n    scope %s — %s\n",
			f.Kind, verdict, humanBytes(f.Bytes), f.Path, scopeOrDash(f.ScopeID), f.Reason)
	}
	fmt.Fprintf(w, "\ntotal residue: %s — reclaimable now: %s (scratch; worktrees and settled artifacts past the age threshold)\n",
		humanBytes(report.TotalBytes), humanBytes(report.ReclaimableBytes))
	fmt.Fprintln(w, "scan is read-only; nothing was deleted. Use `yaah janitor run` to reclaim the safe set.")
}

func scopeOrDash(scopeID string) string {
	if strings.TrimSpace(scopeID) == "" {
		return "-"
	}
	return scopeID
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
