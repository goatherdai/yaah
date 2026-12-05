package janitor

// The shared read-only residue scan: the one core behind `yaah janitor scan`
// and the proposal tool's `residue` action. It wires the three read-only
// sources (the trace's lifecycle facts, recovery's registry, the filesystem),
// then reconciles every finding's verdict against the age-aware target set
// `janitor run` would act on — so nothing on this surface can overclaim what a
// run would reclaim.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	shepherdtrace "github.com/goatherdai/goatherd-kernel"

	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/reportpage"
	"github.com/goatherdai/yaah/internal/residue"
)

// ResiduePageDefault and ResiduePageMax bound one page of the `residue`
// action's listing. They are reportpage's own defaults, restated here because
// the action's payload names them to the caller: a page is a byte window of
// the findings array, and consecutive pages concatenate to the exact array.
const (
	ResiduePageDefault = reportpage.DefaultBytes
	ResiduePageMax     = reportpage.MaxBytes
)

// ScanOptions is the read-only scan's inputs.
type ScanOptions struct {
	// Store is the session trace store. Nil still scans the filesystem-only
	// classes (proposal artifacts), and nothing that needs the trace — the
	// worktree lifecycle classes and the residue ledger's owner check — is
	// reported, because without a trace none of it is provable.
	Store *shepherdtrace.SQLiteTraceStore
	// Registry is recovery's report for Store. Nil is an empty registry: the
	// trace-derived worktree pass then reports nothing, while the filesystem
	// classes still scan.
	Registry *recovery.Report
	// RepoPath is the repository whose residue is scanned: the artifact root
	// and the residue ledger both live under it.
	RepoPath string
	// Sweep is the age and force configuration `janitor run` would use, so a
	// scan's verdicts are judged by the same gate.
	Sweep SweepOptions
	// Owners, when non-nil, scopes the listing to the trace owners the CALLER
	// may see (its session id plus the sub-agent owners it spawned). It is
	// applied only by ResidueJSON (the model-facing `residue` action), never by
	// the repo-wide CLI scan (`yaah janitor scan` / `run`), which leaves it nil.
	//
	// The boundary it draws (yaah-8esy PR-B review MEDIUM, session isolation):
	// a live scope's worktree finding carries the owning scope's id in ScopeID,
	// so an unfiltered listing lets a model in one session read another LIVE
	// session's worktree paths, scope ids and proposal ids — bypassing the
	// per-session proposal registry (yaah-yox). With Owners set, a live-scope
	// finding is kept only when its owner is in Owners. Deleted-session residue
	// (owner gone from the trace, so no live session owns it) and repo-level
	// proposal-artifact directories (filesystem janitor residue, not a live
	// session's private state) are kept: they leak no other LIVE session's
	// state. Ownerless live findings (adopted/quarantined carry no ScopeID) are
	// dropped when scoped — the safe direction, since they cannot be attributed
	// to the caller.
	Owners map[string]bool
}

// Scan classifies a repository's dispatch residue and reconciles every
// finding against the age-aware reclamation set.
//
// TotalBytes is all residue (what the listing shows); ReclaimableBytes is what
// a non-force `janitor run` would actually reclaim today, taken from
// Collector.Targets rather than from each finding's own verdict — a settled
// artifact or worktree is listed residue but only reclaimable once past the
// configured settled_worktree_age, and never when that gate is disabled.
// SafeToDelete is re-derived from the same set so a finding's verdict and the
// reclaimable-now total cannot disagree. Scratch findings are breakdown, not a
// second claim: the worktree finding already owns those bytes.
func Scan(ctx context.Context, opts ScanOptions) (*Report, error) {
	registry := opts.Registry
	if registry == nil {
		registry = &recovery.Report{}
	}

	var report *Report
	if opts.Store != nil {
		var err error
		report, err = Classify(ctx, opts.Store, registry)
		if err != nil {
			return nil, err
		}
		report.Findings = append(report.Findings, ScanScratch(report.Findings)...)
	} else {
		report = &Report{
			Scopes:      registry.Scopes,
			Roots:       registry.Roots,
			GeneratedAt: time.Now(),
		}
	}
	report.Findings = append(report.Findings, ScanProposalArtifacts(opts.RepoPath)...)
	// Resolve the deleted-session residue ledger entries ONCE: the findings
	// pass and the collector's target pass both consume them, so a scan pays
	// the ledger read and the per-entry owner check once, not twice
	// (yaah-8esy PR-B review LOW). A non-nil empty slice tells the collector
	// "already resolved" without re-reading the ledger.
	residueEntries := orphanedResidue(ctx, opts.Store, opts.RepoPath)
	report.Findings = append(report.Findings, deletedSessionResidueFindings(residueEntries)...)
	sortFindings(report.Findings)

	collector := NewCollector(opts.Store, registry, opts.RepoPath, opts.Sweep)
	if residueEntries == nil {
		residueEntries = []residue.Entry{}
	}
	targets, err := collector.TargetsWithResidue(ctx, residueEntries)
	if err != nil {
		return nil, fmt.Errorf("classify: %w", err)
	}
	reclaimable := make(map[string]bool, len(targets))
	targetBytes := make(map[string]int64, len(targets))
	report.ReclaimableBytes, report.TotalBytes = 0, 0
	for _, t := range targets {
		reclaimable[t.Path] = true
		targetBytes[t.Path] = t.Bytes
		report.ReclaimableBytes += t.Bytes
	}
	for i := range report.Findings {
		f := &report.Findings[i]
		if f.Kind == KindScratch {
			continue
		}
		// A deleted-session-residue finding is reported without walking the
		// directory (yaah-8esy PR-B review LOW: the scan phase must not
		// dirSize every ledger entry, live ones included). Its size is only
		// known when the collector selected it after the age/provenance/
		// liveness gates, so take that lazily-measured value and leave a
		// report-only (live/unproven) row at 0 rather than walking it here.
		if f.Kind == KindDeletedSessionResidue {
			f.Bytes = targetBytes[f.Path]
		}
		report.TotalBytes += f.Bytes
		f.SafeToDelete = reclaimable[f.Path]
	}
	return report, nil
}

// ResidueJSON is the `residue` action's payload: one BOUNDED page of a
// repository's classified residue.
//
// It runs the same core as `yaah janitor scan` (Recover + Classify + the
// filesystem classes + Collector.Targets), so every entry's reclaimable flag
// already reflects the age gate and, when the owner is gone from the trace,
// the provenance the residue ledger recorded. The verb is READ-ONLY: nothing
// here deletes, and the payload offers no reclaim action — reclamation stays
// `yaah janitor run`.
//
// The listing is the findings array encoded as JSON and paged by BYTES with
// reportpage, exactly like a sealed report or diff: a page carries no marker
// of its own, so consecutive pages concatenate to the exact array, and a
// truncated page names the route that reads the rest (yaah-8esy PR-B).
func ResidueJSON(ctx context.Context, opts ScanOptions, offset, limit int) (json.RawMessage, error) {
	if opts.RepoPath == "" {
		return nil, fmt.Errorf("residue: no repository to scan")
	}
	if opts.Registry == nil && opts.Store != nil {
		// The action is a convenience surface, so it recovers the registry
		// itself rather than making the caller hold one. adoptRoots is false:
		// this read wants the worktree buckets, and re-attaching the in-place
		// repository's git sandbox is a side effect a listing has no use for.
		_, registry, err := recovery.Recover(ctx, opts.Store, opts.RepoPath, false, nil)
		if err != nil {
			return nil, fmt.Errorf("residue: recover scopes: %w", err)
		}
		opts.Registry = registry
	}
	report, err := Scan(ctx, opts)
	if err != nil {
		return nil, err
	}
	// Scope the model-facing listing to the caller's own trace owners so a
	// session cannot read another LIVE session's residue (yaah-8esy PR-B
	// review MEDIUM). The CLI scan leaves opts.Owners nil and stays repo-wide.
	if opts.Owners != nil {
		report.Findings = filterFindingsToOwners(report.Findings, opts.Owners)
		report.TotalBytes, report.ReclaimableBytes = 0, 0
		for i := range report.Findings {
			f := &report.Findings[i]
			if f.Kind == KindScratch {
				continue
			}
			report.TotalBytes += f.Bytes
			if f.SafeToDelete {
				report.ReclaimableBytes += f.Bytes
			}
		}
	}
	entries := make([]residueEntry, 0, len(report.Findings))
	for _, f := range report.Findings {
		entries = append(entries, residueEntry{
			Kind:        string(f.Kind),
			Path:        f.Path,
			ScopeID:     f.ScopeID,
			ProposalID:  f.ProposalID,
			Bytes:       f.Bytes,
			Reclaimable: f.SafeToDelete,
			Reason:      f.Reason,
		})
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return nil, fmt.Errorf("residue: encode listing: %w", err)
	}
	page := reportpage.At(string(data), offset, limit)
	payload := residuePayload{
		Status:             "residue",
		Repo:               opts.RepoPath,
		ReadOnly:           true,
		Findings:           page.Text,
		FindingsTotalBytes: page.Total,
		FindingsOffset:     page.Offset,
		FindingsLimit:      page.Limit,
		FindingCount:       len(entries),
		TotalBytes:         report.TotalBytes,
		ReclaimableBytes:   report.ReclaimableBytes,
	}
	if page.Truncated() {
		payload.FindingsNextOffset = page.Next()
		payload.Note = reportpage.MarkerNamed(page, "residue listing",
			fmt.Sprintf("read the rest with proposal {\"action\":\"residue\",\"residue_offset\":%d}; pages carry no marker, so consecutive pages concatenate to the full array",
				page.Next()))
	} else if report.ReclaimableBytes > 0 {
		payload.Note = "reclaimable_bytes counts only what `yaah janitor run` would act on today (past the age threshold); this action is read-only and reclaims nothing"
	}
	return json.Marshal(payload)
}

// filterFindingsToOwners keeps only the findings a calling session may see:
// live-scope findings whose owning trace owner is in owners, plus the classes
// that are not another live session's private state — deleted-session residue
// (its owner is gone from the trace, so no live session owns it) and
// repo-level proposal-artifact directories (filesystem janitor residue). A
// live finding with no attributable owner (adopted/quarantined carry no
// ScopeID) is dropped: it cannot be proven to be the caller's, and leaking it
// is the failure this filter exists to prevent.
func filterFindingsToOwners(findings []Finding, owners map[string]bool) []Finding {
	kept := make([]Finding, 0, len(findings))
	for _, f := range findings {
		switch f.Kind {
		case KindDeletedSessionResidue, KindProposalArtifact:
			kept = append(kept, f)
			continue
		}
		owner := strings.TrimPrefix(f.ScopeID, "scope:")
		if owner == "" || !owners[owner] {
			continue
		}
		kept = append(kept, f)
	}
	return kept
}

// residueEntry is one finding as the `residue` action reports it. Fields
// mirror Finding, with Reclaimable standing in for SafeToDelete because the
// action's vocabulary is the caller's: it asks what a run would reclaim.
type residueEntry struct {
	Kind        string `json:"kind"`
	Path        string `json:"path"`
	ScopeID     string `json:"scope_id,omitempty"`
	ProposalID  string `json:"proposal_id,omitempty"`
	Bytes       int64  `json:"bytes"`
	Reclaimable bool   `json:"reclaimable"`
	Reason      string `json:"reason"`
}

// residuePayload is the `residue` action's envelope. `findings` is a byte
// page of the JSON array, so the fields beside it (total bytes, offset, limit,
// next offset) let a caller reassemble the whole listing.
type residuePayload struct {
	Status             string `json:"status"`
	Repo               string `json:"repo"`
	ReadOnly           bool   `json:"read_only"`
	Findings           string `json:"findings"`
	FindingsTotalBytes int    `json:"findings_total_bytes"`
	FindingsOffset     int    `json:"findings_offset"`
	FindingsLimit      int    `json:"findings_limit"`
	FindingsNextOffset int    `json:"findings_next_offset,omitempty"`
	FindingCount       int    `json:"finding_count"`
	TotalBytes         int64  `json:"total_bytes"`
	ReclaimableBytes   int64  `json:"reclaimable_bytes"`
	Note               string `json:"note,omitempty"`
}

// pruneResidueLedger drops the residue-ledger entries of reclamation targets
// that have just been removed, so the ledger does not keep naming a path that
// is gone.
func pruneResidueLedger(repoPath string, paths []string) {
	if err := residue.Prune(repoPath, paths); err != nil {
		// Best-effort: a stale entry re-reports a vanished path (which the scan
		// skips anyway), never a wrong deletion.
		slog.Warn("janitor: residue ledger prune failed; a reclaimed worktree may be reported once more", "repo", repoPath, "err", err)
	}
}
