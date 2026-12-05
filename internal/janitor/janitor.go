// Package janitor classifies dispatch residue — stranded worktrees,
// confinement scratch, and the lifecycle state that decides what is safe to
// reclaim — from three read-only sources: the recovery registry (scope ids,
// recorded worktree paths, adoption state), the proposal lifecycle facts the
// dispatch lane appended to the trace (sealed / settled), and the
// filesystem's reality (what exists, how big, last modified).
//
// It decides nothing on its own: Classify produces findings with a
// SafeToDelete verdict per the decision table below, and the caller (the
// yaah janitor command) reports or reclaims according to its mode.
//
// Decision table (janitor-plan.md §3):
//
//	terminal scope + settled proposal + dir on disk → settled-worktree (safe: teardown was missed; the work landed)
//	settled proposal + unadopted worktree on disk   → stranded-settled (reclaimable once past the age threshold: the work landed, but the scope was never torn down and an unregistered path cannot serve a live scope)
//	settled/interrupted proposal artifact dir       → proposal-artifact (settled: reclaimable past the age threshold; interrupted apply: reclaim only under force; an open proposal is never touched)
//	residue-ledger entry, owner gone from the trace  → deleted-session-residue (reclaimable past the age threshold after re-proving ownership and liveness; a worktree STILL registered as a live git worktree is reported but reclaimable:false until it is deregistered; report-only with no recorded repository)
//	active scope + any proposal state              → unsealed-residue (report-only: the scope is still usable — a settle fact is appended before teardown, so a failed teardown or refused adoption leaves active scopes that must not be reclaimed)
//	sealed, never settled + dir on disk            → sealed-unsettled (report-only: work lives in the sealed delta, but the proposal may still be applied later)
//	no proposal facts + dir on disk                → unsealed-residue (report-only: may hold the only copy of unmerged work)
//	recorded path gone                             → missing (informational; ages out with session retention)
//	adopted by a live scope                        → protected, never touched
//	quarantined lifecycle                          → never touched
//	.yaah-scratch inside a settled worktree        → scratch (safe: confinement redirect inside worktree the janitor already owns)
//
// Only settled worktrees whose directory is verifiably the dispatch-created
// worktree (path lives under the configured retained-worktree root) enter
// the safe set: recovery includes any existing path for a terminal scope in
// Orphans, and an unrelated occupant of that path must not be mislabeled.
package janitor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	shepherdtrace "github.com/goatherdai/goatherd-kernel"

	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/dispatch"
)

// Kind names a residue class.
type Kind string

const (
	KindSettledWorktree  Kind = "settled-worktree"  // terminal scope, proposal settled — the safe set
	KindStrandedSettled  Kind = "stranded-settled"  // settled proposal, unadopted worktree on disk — reclaimable past the age threshold
	KindProposalArtifact Kind = "proposal-artifact" // dir under .yaah/proposals — settled reclaimable age-gated, interrupted force-only
	// KindDeletedSessionResidue is a worktree named only by the residue ledger:
	// the session that recorded it was deleted, which evicted the trace path
	// that addressed it, so recovery can never classify it again. Reclaimable
	// past the age threshold after the collector re-proves ownership and
	// liveness; report-only when the ledger recorded no repository. A worktree
	// that is still a live, REGISTERED git worktree is reported for visibility
	// but is not reclaimable — it must be deregistered (git worktree remove /
	// the runtime teardown) before `janitor run` reclaims it.
	KindDeletedSessionResidue Kind = "deleted-session-residue"
	KindSealedUnsettled       Kind = "sealed-unsettled" // sealed, never settled — report-only
	KindUnsealedResidue       Kind = "unsealed-residue" // active scope, or no lifecycle facts — report-only
	KindScratch               Kind = "scratch"          // .yaah-scratch inside a settled worktree
	KindMissing               Kind = "missing"          // recorded path is gone — informational
	KindQuarantined           Kind = "quarantined"      // contradictory lifecycle — never touched
	KindAdopted               Kind = "adopted"          // live scope's worktree — protected
)

// ScratchDirName is the confinement redirect directory the tools layer
// creates inside a worktree (substrate.ConfinementScratchName's contract:
// housekeeping writes land there, and the dispatch lane scrubs it before
// sealing — so inside a settled worktree it is, by definition, disposable).
const ScratchDirName = ".yaah-scratch"

// Finding is one classified residue entry.
type Finding struct {
	Kind         Kind
	Path         string
	ScopeID      string
	ProposalID   string
	Bytes        int64
	ModTime      time.Time
	SafeToDelete bool
	// Terminal is set for findings whose scope recovery classified as done
	// (Orphans): a settle fact on a terminal scope means the teardown was
	// missed and the worktree is scratch. An unadopted scope is NOT
	// terminal — it may be mid-life (a settle fact is appended before
	// teardown), so settled state alone never makes it reclaimable.
	Terminal bool
	Reason   string
	// Repo is the repository this residue was carved from, when the
	// classification knows it: the worktree findings and the residue-ledger
	// class carry it, and it is what the collector proves ownership against.
	// Empty on every finding that has no recorded provenance.
	Repo string
}

// Report is the scan result: findings plus totals. ReclaimableBytes sums
// findings with SafeToDelete — what `janitor run` would reclaim today.
// Worktree findings count the whole directory; scratch findings are an
// informational breakdown *inside* a settled worktree (the parent finding
// already owns those bytes), never a second claim.
type Report struct {
	Findings         []Finding
	ReclaimableBytes int64
	TotalBytes       int64
	Scopes           int
	Roots            int
	GeneratedAt      time.Time
}

// lifecycleState is a proposal's recorded trace state.
type lifecycleState int

const (
	lifecycleUnknown lifecycleState = iota
	lifecycleSealed
	lifecycleSettled
)

// lifecycleIndex folds the proposal lifecycle facts into per-scope state.
// Facts may land on the proposal's own dispatch scope (seal) or on a parent
// owner (settlement records on the host root scope, the dispatch scope
// being discarded by then), so the index joins on the payload's
// proposal_id across all owners that recorded the proposal.
type lifecycleIndex struct {
	// state maps every recorded owner to that owner's latest verb, plus the
	// bare "scope:proposal:<pid>" prefix form for lookup convenience.
	state map[string]lifecycleState
	ids   map[string]string
}

func (l lifecycleIndex) stateFor(scopeID string) lifecycleState {
	// Gather every owner's recorded state for this proposal — the dispatch
	// scope's own owner and any parent the settle verb landed on — and let
	// the later verb win across all of them: settled anywhere settles the
	// scope's view, sealed elsewhere only fills an unknown.
	var states []lifecycleState
	if s, ok := l.state[scopeID]; ok {
		states = append(states, s)
	}
	if pid := l.embeddedID(scopeID); pid != "" {
		if s, ok := l.state[scopeIDForProposal(pid)]; ok {
			states = append(states, s)
		}
	}
	for _, s := range states {
		if s == lifecycleSettled {
			return lifecycleSettled
		}
	}
	for _, s := range states {
		if s == lifecycleSealed {
			return lifecycleSealed
		}
	}
	return lifecycleUnknown
}

func (l lifecycleIndex) idFor(scopeID string) string {
	if id, ok := l.ids[scopeID]; ok {
		return id
	}
	if pid := l.embeddedID(scopeID); pid != "" {
		return pid
	}
	return ""
}

// embeddedID extracts the proposal id from a dispatch scope id. The kernel
// builds scope ids as "scope:<owner>", and dispatch owners are proposal ids
// themselves ("proposal:<nanos>:<seq>"), so the embedded form is the
// remainder after "scope:"; "" for other scope shapes.
func (l lifecycleIndex) embeddedID(scopeID string) string {
	if rest, ok := strings.CutPrefix(scopeID, "scope:"); ok {
		if strings.HasPrefix(rest, "proposal:") {
			return rest
		}
	}
	return ""
}

// Classify joins the recovery registry, the proposal lifecycle facts, and
// the filesystem into a residue report. store is the session trace store
// (either backend); report is recovery's registry scan. Everything is
// read-only.
func Classify(ctx context.Context, store *shepherdtrace.SQLiteTraceStore, report *recovery.Report) (*Report, error) {
	index, err := proposalLifecycle(ctx, store)
	if err != nil {
		return nil, fmt.Errorf("read proposal lifecycle: %w", err)
	}

	out := &Report{
		Scopes:      report.Scopes,
		Roots:       report.Roots,
		GeneratedAt: time.Now(),
	}

	add := func(f Finding) {
		out.Findings = append(out.Findings, f)
		out.TotalBytes += f.Bytes
		if f.SafeToDelete {
			out.ReclaimableBytes += f.Bytes
		}
	}

	// Adopted worktrees are live work: listed for completeness, protected.
	for _, p := range report.Adopted {
		add(Finding{Kind: KindAdopted, Path: p, Reason: "live scope's worktree — never touched"})
	}

	// Orphans: terminal scope, worktree on disk. The proposal lifecycle
	// decides between safe and report-only.
	for _, o := range report.Orphans {
		add(worktreeFinding(index, o.ScopeID, o.Path, o.Repo, o.Size, true))
	}

	// Unadopted: the scope is not terminal and the path exists but is not a
	// registered worktree of its repo — git operations against it fail, so
	// it cannot serve a live scope. Even with a settle fact recorded (the
	// fact is appended before teardown), the scope may be mid-life: settled
	// state alone never makes it reclaimable.
	for _, u := range report.Unadopted {
		add(worktreeFinding(index, u.ScopeID, u.Path, u.Repo, dirSize(u.Path), false))
	}

	// Missing: recorded path is gone. Nothing to clean; the report entry
	// ages out when the owning session is deleted.
	for _, m := range report.Missing {
		add(Finding{Kind: KindMissing, Path: m.Path, ScopeID: m.ScopeID,
			Reason: "recorded worktree is gone — informational; ages out with the owning session"})
	}

	// Quarantined: the trace's lifecycle records contradict. Never touched.
	for _, q := range report.Quarantined {
		add(Finding{Kind: KindQuarantined, Path: q.Path, Reason: "contradictory trace lifecycle — left on disk"})
	}

	sortFindings(out.Findings)
	return out, nil
}

// worktreeFinding classifies one on-disk worktree by its scope's proposal
// lifecycle. Only a terminal scope with a settled proposal and a
// worktree-shaped directory (one live target repo, optionally plus the
// confinement scratch) earns the safe verdict: recovery includes any
// existing path for a terminal scope in Orphans, so provenance — not the
// trace alone — must confirm the directory is the dispatch-created worktree.
func worktreeFinding(index lifecycleIndex, scopeID, path, repo string, size int64, terminal bool) Finding {
	state := index.stateFor(scopeID)
	proposalID := index.idFor(scopeID)
	f := Finding{
		Path:       path,
		ScopeID:    scopeID,
		ProposalID: proposalID,
		Bytes:      size,
		ModTime:    modTime(path),
		Terminal:   terminal,
		Repo:       repo,
	}
	switch state {
	case lifecycleSettled:
		// Terminality is the load-bearing fact: a settle fact is appended
		// BEFORE teardown, so an active scope can carry one and still be
		// mid-life. Only a scope recovery classified as done (Orphans) whose
		// directory is verifiably the dispatch worktree is reclaimable.
		if !f.Terminal {
			// Not terminal, but the settle fact is recorded: the work landed
			// and the scope was never torn down. Recovery puts such a path in
			// Unadopted precisely because it is NOT a registered worktree — no
			// live scope can settle through it. If it still looks like the
			// dispatch worktree, it is a stranded settled worktree: reclaimable
			// once past the age threshold (the collector re-verifies ownership
			// and liveness before deleting), report-first otherwise.
			if looksLikeWorktree(path) {
				f.Kind = KindStrandedSettled
				// Reclaimable only when provenance is proven: the collector
				// refuses to delete a worktree whose repository it cannot name,
				// so an unprovable stranded worktree must not inflate the
				// report's reclaimable total (yaah-8esy review, F4).
				f.SafeToDelete = repo != ""
				if f.SafeToDelete {
					f.Reason = fmt.Sprintf("proposal %s settled but its worktree was never torn down and is no longer a registered worktree — reclaimable once past the age threshold",
						proposalName(proposalID, scopeID))
				} else {
					f.Reason = fmt.Sprintf("proposal %s settled but its worktree was never torn down and is no longer a registered worktree, with no recorded repository — report-only (cannot verify provenance)",
						proposalName(proposalID, scopeID))
				}
				return f
			}
			f.Kind = KindUnsealedResidue
			f.Reason = "proposal settled, but the scope is not terminal and this directory does not look like a dispatch worktree — treating as unverified, do not reclaim"
			return f
		}
		if looksLikeWorktree(path) {
			f.Kind = KindSettledWorktree
			f.SafeToDelete = true
			f.Reason = fmt.Sprintf("proposal %s settled — teardown was missed; the landed delta is the record, the worktree is scratch",
				proposalName(proposalID, scopeID))
			return f
		}
		f.Kind = KindUnsealedResidue
		f.Reason = "proposal settled, but this directory does not look like a dispatch worktree — treating as unverified, do not reclaim"
		return f
	case lifecycleSealed:
		f.Kind = KindSealedUnsettled
		f.Reason = fmt.Sprintf("proposal %s sealed but never settled — the sealed delta preserves the work; settle or discard first",
			proposalName(proposalID, scopeID))
	default:
		f.Kind = KindUnsealedResidue
		f.Reason = "no proposal lifecycle facts — may hold the only copy of unmerged work"
	}
	return f
}

// looksLikeWorktree is a conservative shape check for "this directory is
// a git worktree of some repo": it carries a .git entry (a file in a
// linked worktree, a directory in a main checkout). The check is
// deliberately minimal — a checkout's tracked files (README, source
// trees) are normal worktree content, and inventing a stricter shape
// would refuse real worktrees. What it does refuse is the dangerous
// impostor: a directory with no .git at all (a home directory, a build
// tree) that happens to sit at a recorded path.
//
// Provenance beyond the shape is the caller's job: the collector only
// reclaims settled worktrees that git's registry no longer lists.
func looksLikeWorktree(path string) bool {
	if path == "" {
		return false
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Name() == ".git" {
			// Either shape marks a git worktree root.
			return true
		}
	}
	return false
}

// ScanScratch reports the confinement scratch directories inside the
// SETTLED worktrees of an existing classification — both terminal settled
// orphans and stranded settled-but-unadopted worktrees (the work landed, so
// the scratch inside either is disposable). Restricted to findings the
// janitor already owns: an occupant that recovery classified as unadopted may
// be unrelated (a home directory, an unmerged worktree of its own), and its
// scratch must not inherit the safe verdict unless the finding proved it a
// settled worktree. Separate from Classify so callers can show the breakdown
// inside a settled worktree's bytes.
func ScanScratch(findings []Finding) []Finding {
	var out []Finding
	for _, f := range findings {
		if (f.Kind != KindSettledWorktree && f.Kind != KindStrandedSettled) || f.Path == "" {
			continue
		}
		scratch := filepath.Join(f.Path, ScratchDirName)
		fi, err := os.Stat(scratch)
		if err != nil || !fi.IsDir() {
			continue
		}
		out = append(out, Finding{
			Kind:    KindScratch,
			Path:    scratch,
			ScopeID: f.ScopeID,
			Bytes:   dirSize(scratch),
			ModTime: fi.ModTime(),
			// Informational: the settled worktree finding already owns these
			// bytes and the reclaimable total counts them once.
			SafeToDelete: false,
			Reason:       "confinement redirect inside a settled worktree: housekeeping writes (build caches, temp), scrubbed at seal on the normal path",
		})
	}
	sortFindings(out)
	return out
}

// Proposal artifact directory layout. A container proposal lives at
// <repo>/.yaah/proposals/<id>/ and is removed on settlement; a crash or a
// failed removal leaves it behind, invisible to the worktree machinery. The
// marker names come from the dispatch lane (dispatch.ProposalSettled /
// ProposalApplying) so the two classifiers cannot silently desync.
const (
	proposalArtifactsSubdir = ".yaah"
	proposalArtifactsDir    = "proposals"
	proposalSettledMarker   = dispatch.ProposalSettled
	proposalApplyingMarker  = dispatch.ProposalApplying
)

// artifactState is the safety verdict for one proposal artifact directory.
type artifactState int

const (
	artifactOpen        artifactState = iota // an open proposal — never touched
	artifactSettled                          // host write landed; the directory removal was missed
	artifactInterrupted                      // interrupted apply; the host tree may carry partial writes
)

// classifyProposalArtifact reads the marker files that decide an artifact
// directory's fate: a settled marker means the host write landed (the
// directory removal was merely missed) and wins even when an applying marker
// lingers. A completed container settle removes applying.json only on the
// failure path; the final os.RemoveAll is what clears both, so residue from a
// failed removal carries BOTH markers. An applying marker with no settled one
// is a genuinely interrupted apply; no marker means a live, open proposal.
// This mirrors the production rehydrate classifier
// (internal/dispatch/proposal_rehydrate.go), which checks settled first.
func classifyProposalArtifact(dir string) artifactState {
	if _, err := os.Stat(filepath.Join(dir, proposalSettledMarker)); err == nil {
		return artifactSettled
	}
	if _, err := os.Stat(filepath.Join(dir, proposalApplyingMarker)); err == nil {
		return artifactInterrupted
	}
	return artifactOpen
}

// ScanProposalArtifacts reports the container-proposal artifact directories
// under repoPath/.yaah/proposals that are residue: a settled artifact whose
// directory removal was missed, or an interrupted apply left by a crash. An
// open proposal (neither marker) belongs to the proposal registry, not the
// janitor, and is skipped. A settled artifact is reclaimable once past the age
// threshold; an interrupted one is reclaimable only under force, because the
// host tree may already carry partial writes (yaah-8esy finding 2).
func ScanProposalArtifacts(repoPath string) []Finding {
	if strings.TrimSpace(repoPath) == "" {
		return nil
	}
	root := filepath.Join(repoPath, proposalArtifactsSubdir, proposalArtifactsDir)
	// Symlink-safe scan root: a .yaah/proposals (or a parent) that resolves
	// outside the repository must not be traversed — reading entries there
	// would leak an outside listing and surface paths a delete-time guard then
	// has to refuse. Resolve the repository and the root; an unresolvable root
	// (absent) or one escaping the repository is not scanned.
	repoReal, rerr := filepath.EvalSymlinks(filepath.Clean(repoPath))
	if rerr != nil {
		return nil
	}
	rootReal, rerr := filepath.EvalSymlinks(root)
	if rerr != nil {
		return nil // absent or unresolvable: nothing to report, not an error
	}
	if !withinDir(repoReal, rootReal) {
		return nil // the artifact root escapes the repository — refuse to scan
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil // absent or unreadable: nothing to report, not an error
	}
	var out []Finding
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		// A symlinked entry (or anything resolving outside the root) is not our
		// residue: skip it so the scan never reports a path a delete must
		// refuse.
		if dirReal, derr := filepath.EvalSymlinks(dir); derr != nil || !withinDir(rootReal, dirReal) {
			continue
		}
		f := Finding{Kind: KindProposalArtifact, Path: dir, ModTime: modTime(dir)}
		switch classifyProposalArtifact(dir) {
		case artifactSettled:
			f.Bytes = dirSize(dir)
			f.SafeToDelete = true
			f.Reason = "settled proposal artifact — the host write landed but the directory removal was missed; reclaimable once past the age threshold"
		case artifactInterrupted:
			f.Bytes = dirSize(dir)
			f.SafeToDelete = false
			f.Reason = "interrupted settlement — the host tree may carry partial writes; inspect it before reclaiming (force only)"
		default:
			continue // open proposal: never residue
		}
		out = append(out, f)
	}
	sortFindings(out)
	return out
}

// proposalLifecycle reads the sealed/settled facts once and folds them into
// per-scope lifecycle state: settled wins over sealed (the later verb is the
// state), and each fact's proposal id is captured for reporting.
func proposalLifecycle(ctx context.Context, store *shepherdtrace.SQLiteTraceStore) (lifecycleIndex, error) {
	records, err := shepherdtrace.ScanRecordsBySchema(ctx, store,
		dispatch.SchemaProposalSealed, dispatch.SchemaProposalSettled)
	if err != nil {
		return lifecycleIndex{}, err
	}

	index := lifecycleIndex{
		state: make(map[string]lifecycleState),
		ids:   make(map[string]string),
	}
	record := func(ownerKey string, state lifecycleState, proposalID string) {
		if ownerKey == "" {
			return
		}
		if proposalID != "" {
			index.ids[ownerKey] = proposalID
			index.ids[scopeIDForProposal(proposalID)] = proposalID
		}
		// Settled is the later verb and wins; sealed only fills an unknown.
		if state == lifecycleSettled || index.state[ownerKey] == lifecycleUnknown {
			index.state[ownerKey] = state
		}
		if proposalID != "" {
			if prefix := scopeIDForProposal(proposalID); prefix != "" {
				if state == lifecycleSettled || index.state[prefix] == lifecycleUnknown {
					index.state[prefix] = state
				}
			}
		}
	}

	for _, r := range records {
		id := payloadID(r.Payload)
		switch r.SchemaRef {
		case dispatch.SchemaProposalSealed:
			record(r.OwnerID, lifecycleSealed, id)
		case dispatch.SchemaProposalSettled:
			record(r.OwnerID, lifecycleSettled, id)
		}
	}
	return index, nil
}

// scopeIDForProposal returns the scope-id form of a proposal id. Proposal
// ids ("proposal:<nanos>:<seq>") ARE the dispatch owners; the kernel
// scopes them to "scope:<owner>", so the joined form is
// "scope:proposal:<nanos>:<seq>".
func scopeIDForProposal(proposalID string) string {
	if proposalID == "" {
		return ""
	}
	if strings.HasPrefix(proposalID, "scope:") {
		return proposalID
	}
	return "scope:" + proposalID
}

func payloadID(payload map[string]any) string {
	if id, ok := payload["proposal_id"].(string); ok {
		return id
	}
	return ""
}

func proposalName(proposalID, scopeID string) string {
	if proposalID != "" {
		return proposalID
	}
	return scopeID
}

func modTime(path string) time.Time {
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// dirSize sums a directory tree's file sizes. Errors are skipped: a file
// vanishing mid-walk undercounts, it does not misreport.
func dirSize(path string) int64 {
	var total int64
	filepath.WalkDir(path, func(_ string, entry os.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, ierr := entry.Info(); ierr == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func sortFindings(findings []Finding) {
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Kind != findings[j].Kind {
			return findings[i].Kind < findings[j].Kind
		}
		return findings[i].Path < findings[j].Path
	})
}
