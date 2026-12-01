package host

// workspace_root_test.go pins the run's recorded workspace root (yaah-vzsw).
// A durable run persists the tree it works in, so a resume repairs the run's
// artifacts THERE rather than in whatever directory the resuming process was
// started from; an explicit caller root still wins, and a record that carries
// none keeps the old process-cwd fallback.
//
// The resume tests below kill the run on its FIRST checkpoint, before the emit
// node has done anything: the resuming process therefore performs the emit
// itself, and the artifact path it chooses is decided entirely by the root that
// travels with the record. The tests run in the package directory, so a
// recorded-root regression would put the artifact under the repo checkout
// instead of the temp tree — the assertion is exact about which tree won.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/goatherdai/yaah/internal/workflow/ir"
)

const rootRecordHead = `  steps:
    - id: note
      kind: emit
      value: recorded
      path: out/note.md
`

// killedStore stores every checkpoint and then reports ONE save as failed: a
// killed process sees exactly this state — the record it had committed, and
// nothing after it.
type killedStore struct {
	*memStore
	killOn int
	saves  int
}

func newKilledStore(killOn int) *killedStore {
	return &killedStore{memStore: newMemStore(), killOn: killOn}
}

func (s *killedStore) SaveCheckpoint(ctx context.Context, cp exec.Checkpoint) error {
	s.saves++
	if err := s.memStore.SaveCheckpoint(ctx, cp); err != nil {
		return err
	}
	if s.saves == s.killOn {
		return errors.New("simulated process kill")
	}
	return nil
}

// rootRecordGraph is the one-emit document the resume tests re-run.
func rootRecordGraph(t *testing.T) *ir.Graph {
	t.Helper()
	return graphFromYAML(t, strings.Replace(specHead, "%s", "root-record", 1)+rootRecordHead)
}

// killedRootRun starts a durable run over tree and stops it on its killOn-th
// checkpoint, returning the store holding the unfinished record. killOn=1 leaves
// the run with nothing done, which is what the resume tests want: the resuming
// process performs the emit and so chooses the artifact path itself.
func killedRootRun(t *testing.T, tree string, killOn int) *killedStore {
	t.Helper()
	st := newKilledStore(killOn)
	if _, err := Execute(context.Background(), Options{
		Graph:         rootRecordGraph(t),
		RunID:         "run-root",
		Runner:        (&recorder{}).run,
		WorkspaceRoot: tree,
		Store:         st,
	}); err == nil {
		t.Fatalf("the staged kill on save %d did not stop the run", killOn)
	}
	return st
}

// TestExecuteRecordsTheWorkspaceRoot pins the first half: the resolved tree is
// persisted with the run, absolute, so a later process can find it.
func TestExecuteRecordsTheWorkspaceRoot(t *testing.T) {
	tree := t.TempDir()
	st := killedRootRun(t, tree, 1)
	cp, err := st.LoadCheckpoint(context.Background(), "run-root")
	if err != nil {
		t.Fatalf("LoadCheckpoint: %v", err)
	}
	if cp.WorkspaceRoot != tree {
		t.Errorf("recorded workspace root = %q, want the run's tree %q", cp.WorkspaceRoot, tree)
	}
}

// TestResumeRepairsArtifactsInTheRecordedRoot is the bead's acceptance: the
// resume names NO root, so without the record it would write under the resuming
// process's directory (this package's); with it, the artifact lands in the tree
// the original run worked in.
func TestResumeRepairsArtifactsInTheRecordedRoot(t *testing.T) {
	tree := t.TempDir()
	st := killedRootRun(t, tree, 1)
	res, err := Resume(context.Background(), Options{
		Graph:  rootRecordGraph(t),
		Runner: (&recorder{}).run,
		Store:  st,
	}, "run-root")
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if res.Run.Status != exec.RunSucceeded {
		t.Fatalf("resumed status = %s (%s), want succeeded", res.Run.Status, res.Run.Reason)
	}
	want := filepath.Join(tree, ".yaah", "workflow-artifacts", "run-root", "out", "note.md")
	if len(res.Artifacts) != 1 || res.Artifacts[0].Path != want {
		t.Fatalf("artifacts = %+v, want the one write at the recorded root %q", res.Artifacts, want)
	}
	data, rerr := os.ReadFile(want)
	if rerr != nil {
		t.Fatalf("reading the artifact: %v", rerr)
	}
	if string(data) != "recorded" {
		t.Errorf("artifact content = %q, want the rendered emit value", data)
	}
}

// TestResumeExplicitWorkspaceRootWins pins the override: a caller that names a
// tree gets that tree, recorded root or not.
func TestResumeExplicitWorkspaceRootWins(t *testing.T) {
	st := killedRootRun(t, t.TempDir(), 1)
	override := t.TempDir()
	res, err := Resume(context.Background(), Options{
		Graph:         rootRecordGraph(t),
		Runner:        (&recorder{}).run,
		Store:         st,
		WorkspaceRoot: override,
	}, "run-root")
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	want := filepath.Join(override, ".yaah", "workflow-artifacts", "run-root", "out", "note.md")
	if len(res.Artifacts) != 1 || res.Artifacts[0].Path != want {
		t.Fatalf("artifacts = %+v, want the override root %q to win", res.Artifacts, want)
	}
}

// TestResolvedWorkspaceRootPrecedence pins the three-way resolution: the
// caller's root, then the run's recorded root, then the process working
// directory — the fallback a pre-field checkpoint still gets.
func TestResolvedWorkspaceRootPrecedence(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	abs := t.TempDir()
	// A platform-valid absolute recorded root: a hard-coded Unix path like
	// "/recorded/tree" would be normalized by filepath.Abs to a Windows rooted
	// path on the windows CI leg and fail the equality (Robin round 1, yaah-vzsw).
	recorded := filepath.Join(abs, "recorded-tree")
	cases := []struct {
		name      string
		requested string
		recorded  string
		want      string
	}{
		{"caller wins over the record", abs, recorded, abs},
		{"the record is used when the caller names none", "", recorded, recorded},
		{"no root anywhere falls back to the process directory", "", "", cwd},
		{"a relative caller root is made absolute", "sub", recorded, filepath.Join(cwd, "sub")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolvedWorkspaceRoot(tc.requested, tc.recorded); got != tc.want {
				t.Errorf("resolvedWorkspaceRoot(%q, %q) = %q, want %q", tc.requested, tc.recorded, got, tc.want)
			}
		})
	}
}
