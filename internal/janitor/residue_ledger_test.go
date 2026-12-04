package janitor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/dispatch"
	"github.com/goatherdai/yaah/internal/residue"
)

// yaah-8esy PR-B: the residue ledger keeps a session-deleted worktree
// discoverable, and never claims one that is live or unprovable.

// TestScanDeletedSessionResidue covers the class rules: an entry whose owner
// is gone from the trace is residue, an entry with a recorded repository is
// reclaimable-in-principle, one without is report-only, an entry whose owner
// still has facts is not residue at all, and a vanished path is not reported.
func TestScanDeletedSessionResidue(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	repo := t.TempDir()

	proven := filepath.Join(repo, "wt-proven")
	unproven := filepath.Join(repo, "wt-unproven")
	live := filepath.Join(repo, "wt-live")
	gone := filepath.Join(repo, "wt-gone")
	for _, p := range []string{proven, unproven, live} {
		makeWorktree(t, p, 0)
	}
	// The live entry's owner still has facts: recovery speaks for it, so the
	// ledger must not.
	appendProposalFact(t, store, "sub-live", dispatch.SchemaProposalSealed, "proposal:9001:1")

	if err := residue.Append(repo, []residue.Entry{
		{Owner: "sub-proven", Path: proven, Repo: "/tmp/some-repo"},
		{Owner: "sub-unproven", Path: unproven},
		{Owner: "sub-live", Path: live, Repo: "/tmp/some-repo"},
		{Owner: "sub-gone", Path: gone, Repo: "/tmp/some-repo"}, // path absent
	}); err != nil {
		t.Fatalf("residue.Append: %v", err)
	}

	findings := ScanDeletedSessionResidue(ctx, store, repo)
	byPath := map[string]Finding{}
	for _, f := range findings {
		if f.Kind != KindDeletedSessionResidue {
			t.Errorf("kind = %q, want deleted-session-residue", f.Kind)
		}
		byPath[f.Path] = f
	}
	if f, ok := byPath[proven]; !ok || !f.SafeToDelete || f.Repo != "/tmp/some-repo" {
		t.Errorf("proven entry = %+v (present %v), want reclaimable-in-principle with its repo", f, ok)
	}
	if f, ok := byPath[unproven]; !ok || f.SafeToDelete {
		t.Errorf("unproven entry = %+v (present %v), want report-only", f, ok)
	}
	if _, ok := byPath[live]; ok {
		t.Error("a ledger entry whose owner still has trace facts was reported as residue")
	}
	if _, ok := byPath[gone]; ok {
		t.Error("a ledger entry whose path is gone was reported")
	}

	// Without a trace nothing about an owner is provable, so the class reports
	// nothing at all.
	if got := ScanDeletedSessionResidue(ctx, nil, repo); len(got) != 0 {
		t.Errorf("nil store findings = %#v, want none", got)
	}
}

// TestScanReconcilesResidueAgainstTargets pins the honesty rule: with worktree
// reclamation disabled (no age threshold), a proven residue entry is NOT
// reclaimable-now — the verdict follows the age-aware target set, not the
// classifier's raw provenance flag.
func TestScanReconcilesResidueAgainstTargets(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	repo := t.TempDir()
	wt := filepath.Join(repo, "wt-residue")
	makeWorktree(t, wt, 0)
	if err := residue.Append(repo, []residue.Entry{{Owner: "sub-gone", Path: wt, Repo: "/tmp/some-repo"}}); err != nil {
		t.Fatalf("residue.Append: %v", err)
	}

	report, err := Scan(ctx, ScanOptions{Store: store, RepoPath: repo, Sweep: SweepOptions{}})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	var found *Finding
	for i := range report.Findings {
		if report.Findings[i].Kind == KindDeletedSessionResidue {
			found = &report.Findings[i]
		}
	}
	if found == nil {
		t.Fatalf("findings = %#v, want the residue-ledger entry", report.Findings)
	}
	if found.SafeToDelete {
		t.Error("residue reported reclaimable with worktree reclamation disabled — the age gate was ignored")
	}
	if report.ReclaimableBytes != 0 {
		t.Errorf("ReclaimableBytes = %d, want 0", report.ReclaimableBytes)
	}
}

// TestResidueJSONIsBoundedAndReadOnly pins the agent-facing action's payload:
// it is bounded and pageable (a truncated page names the omitted bytes and the
// route, and pages concatenate), it states read_only, and it advertises no
// reclaim verb.
func TestResidueJSONIsBoundedAndReadOnly(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	repo := t.TempDir()
	entries := make([]residue.Entry, 0, 6)
	for i := 0; i < 6; i++ {
		p := filepath.Join(repo, "wt-"+string(rune('a'+i)))
		makeWorktree(t, p, 0)
		entries = append(entries, residue.Entry{Owner: "sub-gone", Path: p, Repo: "/tmp/some-repo"})
	}
	if err := residue.Append(repo, entries); err != nil {
		t.Fatalf("residue.Append: %v", err)
	}
	opts := ScanOptions{Store: store, RepoPath: repo}

	raw, err := ResidueJSON(ctx, opts, 0, 40)
	if err != nil {
		t.Fatalf("ResidueJSON: %v", err)
	}
	var page struct {
		Status             string `json:"status"`
		ReadOnly           bool   `json:"read_only"`
		Findings           string `json:"findings"`
		FindingsTotalBytes int    `json:"findings_total_bytes"`
		FindingsNextOffset int    `json:"findings_next_offset"`
		FindingCount       int    `json:"finding_count"`
		Note               string `json:"note"`
		Next               any    `json:"next"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode payload: %v\n%s", err, raw)
	}
	if page.Status != "residue" || !page.ReadOnly {
		t.Errorf("status/read_only = %q/%v, want residue/true", page.Status, page.ReadOnly)
	}
	if len(page.Findings) > 40 {
		t.Errorf("page carried %d bytes, want at most 40", len(page.Findings))
	}
	if page.FindingsNextOffset == 0 || page.Note == "" {
		t.Errorf("truncated page = %+v, want a next offset and a marker", page)
	}
	if page.FindingCount == 0 || page.FindingsTotalBytes == 0 {
		t.Errorf("page = %+v, want the true totals", page)
	}
	if page.Next != nil {
		t.Errorf("payload advertises next verbs %v; the verb is read-only", page.Next)
	}

	// Pages concatenate to the exact listing.
	var all string
	offset := 0
	for {
		chunk, err := ResidueJSON(ctx, opts, offset, 40)
		if err != nil {
			t.Fatalf("ResidueJSON at %d: %v", offset, err)
		}
		var p struct {
			Findings  string `json:"findings"`
			Next      int    `json:"findings_next_offset"`
			TotalSize int    `json:"findings_total_bytes"`
		}
		if err := json.Unmarshal(chunk, &p); err != nil {
			t.Fatalf("decode page: %v", err)
		}
		all += p.Findings
		if p.Next == 0 {
			if len(all) != p.TotalSize {
				t.Errorf("concatenated pages = %d bytes, want %d", len(all), p.TotalSize)
			}
			break
		}
		offset = p.Next
	}
	var parsed []residueEntry
	if err := json.Unmarshal([]byte(all), &parsed); err != nil {
		t.Fatalf("pages do not concatenate to the JSON array: %v", err)
	}
	if len(parsed) != 6 {
		t.Errorf("reassembled %d entries, want 6", len(parsed))
	}
	for _, e := range parsed {
		if e.Kind != string(KindDeletedSessionResidue) {
			t.Errorf("entry kind = %q, want deleted-session-residue", e.Kind)
		}
	}
}

// TestRegisteredDeletedSessionWorktreeReportedNotReclaimable pins the
// visibility-vs-reclamation split for the residue class (yaah-8esy PR-B review
// MEDIUM): a deleted-session worktree that is STILL a registered git worktree
// is REPORTED as a finding — that is the visibility win, the whole point of the
// ledger — but its verdict is reclaimable:false, because the collector's
// liveness gate refuses a worktree that is still owned AND registered. Only
// after it is deregistered (git worktree remove / the runtime teardown) does
// `janitor run` select it. This is deliberately NOT auto-deleting registered
// worktrees — that would risk live work.
func TestRegisteredDeletedSessionWorktreeReportedNotReclaimable(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	gitRepo(t, repo)
	wt := filepath.Join(dir, "wt-residue")
	makeRealWorktree(t, repo, wt) // stays registered: still a live worktree
	ageWorktree(t, wt, 72*time.Hour)

	if err := residue.Append(repo, []residue.Entry{{Owner: "sub-gone", Path: wt, Repo: repo}}); err != nil {
		t.Fatalf("residue.Append: %v", err)
	}
	opts := ScanOptions{Store: store, RepoPath: repo, Sweep: SweepOptions{Now: time.Now, SettledWorktreeAge: 24 * time.Hour}}

	findResidue := func(report *Report) *Finding {
		for i := range report.Findings {
			if report.Findings[i].Kind == KindDeletedSessionResidue {
				return &report.Findings[i]
			}
		}
		return nil
	}

	// Registered: still reported, but not reclaimable.
	report, err := Scan(ctx, opts)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	found := findResidue(report)
	if found == nil {
		t.Fatalf("findings = %#v, want the registered residue worktree REPORTED", report.Findings)
	}
	if found.SafeToDelete {
		t.Error("a still-registered deleted-session worktree was reported reclaimable — reclaim requires a deregistered worktree")
	}
	if report.ReclaimableBytes != 0 {
		t.Errorf("ReclaimableBytes = %d, want 0 while the worktree is still registered", report.ReclaimableBytes)
	}

	// Deregistered (teardown ran): the same entry becomes reclaimable.
	deregisterWorktree(t, repo, wt)
	report, err = Scan(ctx, opts)
	if err != nil {
		t.Fatalf("Scan after deregister: %v", err)
	}
	found = findResidue(report)
	if found == nil {
		t.Fatalf("findings after deregister = %#v, want the residue entry", report.Findings)
	}
	if !found.SafeToDelete {
		t.Error("a deregistered deleted-session worktree past the age threshold is not reclaimable")
	}
}

// TestResidueSquatterNotSelectedReclaimable pins scan/run agreement for the
// deleted-session residue class (yaah-8esy PR-B review MEDIUM): a ledger path
// whose current occupant is NOT the recorded repo's worktree — a plain
// directory, or a clone-shaped dir whose .git is a DIRECTORY rather than a
// worktree gitdir link — must NOT be reported reclaimable-now. removeWorktree
// refuses such an occupant (WorktreeOwnedBy false), so selecting it would make
// scan promise a deletion run will never perform. It stays REPORTED (the
// visibility the ledger exists for); only its verdict is false.
func TestResidueSquatterNotSelectedReclaimable(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	gitRepo(t, repo)

	plain := filepath.Join(dir, "wt-plain")
	if err := os.MkdirAll(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(dir, "wt-clone")
	makeWorktree(t, clone, 0) // .git is a directory: not this repo's worktree
	for _, p := range []string{plain, clone} {
		ageWorktree(t, p, 72*time.Hour)
	}

	if err := residue.Append(repo, []residue.Entry{
		{Owner: "sub-gone", Path: plain, Repo: repo},
		{Owner: "sub-gone", Path: clone, Repo: repo},
	}); err != nil {
		t.Fatalf("residue.Append: %v", err)
	}
	opts := ScanOptions{Store: store, RepoPath: repo, Sweep: SweepOptions{Now: time.Now, SettledWorktreeAge: 24 * time.Hour}}

	report, err := Scan(ctx, opts)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	n := 0
	for i := range report.Findings {
		f := &report.Findings[i]
		if f.Kind != KindDeletedSessionResidue {
			continue
		}
		n++
		if f.SafeToDelete {
			t.Errorf("squatted residue %s reported reclaimable — run would refuse it (scan/run disagree)", f.Path)
		}
	}
	if n != 2 {
		t.Fatalf("reported %d residue findings, want both squatted paths still reported", n)
	}
	if report.ReclaimableBytes != 0 {
		t.Errorf("ReclaimableBytes = %d, want 0 (no owned occupant to reclaim)", report.ReclaimableBytes)
	}
}
