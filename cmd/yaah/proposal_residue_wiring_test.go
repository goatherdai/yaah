package yaah

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	kerneltrace "github.com/goatherdai/goatherd-kernel"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/janitor"
	"github.com/goatherdai/yaah/internal/residue"
)

// TestProposalResidueScanReadsRetainedRepo pins yaah-8esy PR-B review MEDIUM:
// the proposal tool's read-only `residue` action must scan the SAME repository
// the residue ledger is written under — retained_repo_path, which session
// deletion and `yaah janitor scan`/`run` all resolve through retainedRepoPath —
// NOT the runtime.RepoPath the tool passes. In a work-unit session
// runtime.RepoPath is the FIRST work unit's root worktree, so scanning it would
// miss the deleted-session entries the ledger records under retained_repo_path
// and report only one unit's artifacts while describing the listing as the
// session repository.
//
// The test writes a deleted-session residue entry under the configured retained
// repo, then calls the wiring's scan with a DIFFERENT repoPath argument (the
// work-unit root worktree the tool would pass) and proves the listing still
// names the retained repo and reports the ledger entry — it does not miss it.
func TestProposalResidueScanReadsRetainedRepo(t *testing.T) {
	ctx := context.Background()
	repo := workUnitWiringRepo(t)

	cfg := &config.Config{}
	cfg.Agent.Default.RetainedRepoPath = repo

	// A worktree the ledger records under the retained repo, whose owning
	// session is gone from the trace (sub-gone has no facts), so it classifies
	// as deleted-session residue rather than being invisible.
	orphan := filepath.Join(repo, ".yaah", "goatherd-worktrees", "proposal-orphan")
	if err := os.MkdirAll(orphan, 0o755); err != nil {
		t.Fatalf("MkdirAll orphan: %v", err)
	}
	if err := residue.Append(repo, []residue.Entry{{Owner: "sub-gone", Path: orphan, Repo: repo}}); err != nil {
		t.Fatalf("residue.Append: %v", err)
	}

	store, err := kerneltrace.NewSQLiteTraceStore(":memory:")
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { store.Close(ctx) })

	// Empty session id + nil db scopes to nothing-but-deleted-residue: the
	// deleted-session entry survives the owner filter, which is what this test
	// proves (the retained-repo resolution, not the session scoping).
	scan := proposalResidueScan(cfg, store, janitor.SweepOptions{}, "", nil)

	// The tool passes runtime.RepoPath — here a work-unit root worktree, which
	// in a real work-unit session is NOT the retained repo. The scan must read
	// the retained repo regardless.
	workUnitRoot := filepath.Join(repo, ".yaah", "work-units", "alpha")
	raw, err := scan(ctx, workUnitRoot, 0, 0)
	if err != nil {
		t.Fatalf("residue scan: %v", err)
	}
	var payload struct {
		Repo     string `json:"repo"`
		Findings string `json:"findings"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode payload: %v\n%s", err, raw)
	}
	if payload.Repo != repo {
		t.Errorf("residue repo = %q, want the retained repo %q (not the work-unit root %q)",
			payload.Repo, repo, workUnitRoot)
	}

	var entries []struct {
		Path string `json:"path"`
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal([]byte(payload.Findings), &entries); err != nil {
		t.Fatalf("decode findings: %v\n%s", err, payload.Findings)
	}
	var found bool
	for _, e := range entries {
		if e.Path == orphan {
			found = true
			if e.Kind != "deleted-session-residue" {
				t.Errorf("orphan kind = %q, want deleted-session-residue", e.Kind)
			}
		}
	}
	if !found {
		t.Errorf("residue listing missed the ledger worktree %q recorded under the retained repo; findings=%s",
			orphan, payload.Findings)
	}
}
