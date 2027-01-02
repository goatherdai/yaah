package dispatch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRetained_DefaultLaneLeavesUntrackedParentFileAlone pins yaah-3gxh for the
// worktree lane: a dispatch whose parent holds an untracked file must not
// delete that file on settle. The untracked file is never named by the
// proposal's own change list, so it must survive byte-for-byte.
func TestRetained_DefaultLaneLeavesUntrackedParentFileAlone(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)

	// The untracked parent file, present before dispatch.
	writeTestFile(t, repo, "parent-untracked.txt", "keep me\n")

	rt := RetainedRuntime{
		Runner: func(_ context.Context, _ SubAgentRun, _ string, params SubAgentParams) (SubAgentResult, error) {
			// The child writes only work.txt; it never touches the parent's
			// untracked file.
			writeTestFile(t, params.Workdir, "work.txt", "work\n")
			return SubAgentResult{Text: "done"}, nil
		},
		RepoPath:     repo,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		SessionID:    "sess-untracked-default",
		Proposals:    NewProposalRegistry(),
	}

	res, err := StartRetainedRun(context.Background(), rt, "go", SubAgentParams{Role: "developer"}, 10*time.Second, false)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	env := decodeProposalEnvelope(t, res)
	if env.Status != "proposal" {
		t.Fatalf("status = %q (%s)", env.Status, env.Error)
	}

	settled, err := rt.Proposals.settleRetainedProposal(context.Background(), env.ProposalID, "apply")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	senv := decodeProposalEnvelope(t, settled)
	if senv.Status != "settled" || senv.Action != "apply" {
		t.Fatalf("settle envelope = %+v, want settled/apply", senv)
	}

	// The untracked parent file must survive, byte-for-byte.
	if content, rerr := os.ReadFile(filepath.Join(repo, "parent-untracked.txt")); rerr != nil {
		t.Fatalf("the parent's untracked file was removed: %v", rerr)
	} else if string(content) != "keep me\n" {
		t.Fatalf("the parent's untracked file was modified: %q", content)
	}
	// The proposal's own file lands.
	if content, rerr := os.ReadFile(filepath.Join(repo, "work.txt")); rerr != nil || string(content) != "work\n" {
		t.Fatalf("work.txt = %q (err=%v), want the proposal's content", content, rerr)
	}
}

// TestGitDeltaSettle_ApplyStillDeletesCommittedFile pins that the untracked
// filter does not over-strip: a delete for a path that IS committed in the
// parent must still land.
func TestGitDeltaSettle_ApplyStillDeletesCommittedFile(t *testing.T) {
	f := newDeltaFixture(t)
	// The fixture seeds a committed README.md; the manifest deletes it.
	delta := &GitDelta{Changes: []DeltaChange{
		{Path: "README.md", Kind: deltaKindDelete, Mode: 0o644},
	}}
	p := f.add(t, "proposal:tracked-delete", delta)

	f.settle(t, p.id, "apply")

	if _, err := os.Stat(filepath.Join(f.repo, "README.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a committed file the proposal deleted must be removed (err=%v)", err)
	}
}

// TestCommittedInTree pins the classification helper directly: committed vs
// untracked, an unresolvable tree fails closed, and literal (non-glob) path
// matching.
func TestCommittedInTree(t *testing.T) {
	t.Run("committed and untracked", func(t *testing.T) {
		repo := newTestGitRepo(t) // commits README.md
		writeTestFile(t, repo, "uncommitted.txt", "x\n")
		set, err := committedInTree(context.Background(), repo, "HEAD", []string{"README.md", "uncommitted.txt"})
		if err != nil {
			t.Fatalf("committedInTree: %v", err)
		}
		if !set["README.md"] {
			t.Error("README.md should be committed")
		}
		if set["uncommitted.txt"] {
			t.Error("uncommitted.txt should not be committed")
		}
	})

	t.Run("unresolvable tree fails closed", func(t *testing.T) {
		dir := t.TempDir()
		mustRunGit(t, dir, "init")
		if _, err := committedInTree(context.Background(), dir, "HEAD", []string{"x.txt"}); err == nil {
			t.Fatal("an unborn HEAD must fail closed, not read as 'nothing committed'")
		}
	})

	t.Run("literal pathspec", func(t *testing.T) {
		repo := newTestGitRepo(t)
		writeTestFile(t, repo, "a[1].txt", "x\n")
		writeTestFile(t, repo, "a1.txt", "y\n")
		mustRunGit(t, repo, "add", "-A")
		mustRunGit(t, repo, "commit", "-m", "files")
		set, err := committedInTree(context.Background(), repo, "HEAD", []string{"a[1].txt"})
		if err != nil {
			t.Fatalf("committedInTree: %v", err)
		}
		if !set["a[1].txt"] {
			t.Error("literal path a[1].txt should be committed")
		}
		if set["a1.txt"] {
			t.Error("a1.txt must not match the literal path a[1].txt as a glob")
		}
	})
}

// TestGitDeltaSettle_ApplyLeavesUntrackedParentFileAlone pins yaah-3gxh for the
// container lane, where the physical delete lives in yaah's own applyGitDelta.
// A manifest that carries a delete for a path the parent never committed must
// leave that path on disk and name it in the settle envelope.
func TestGitDeltaSettle_ApplyLeavesUntrackedParentFileAlone(t *testing.T) {
	f := newDeltaFixtureWith(t, func(repo string) {
		writeTestFile(t, repo, "parent-untracked.txt", "keep me\n")
	})
	delta := &GitDelta{Changes: []DeltaChange{
		{Path: "parent-untracked.txt", Kind: deltaKindDelete, Mode: 0o644},
		{Path: "out.txt", Kind: deltaKindAdd, Mode: 0o644, Content: []byte("work\n")},
	}}
	p := f.add(t, "proposal:untracked-delete", delta)

	env := f.settle(t, p.id, "apply")

	if content, rerr := os.ReadFile(filepath.Join(f.repo, "parent-untracked.txt")); rerr != nil {
		t.Fatalf("the parent's untracked file was removed: %v", rerr)
	} else if string(content) != "keep me\n" {
		t.Fatalf("the parent's untracked file was modified: %q", content)
	}
	if content, rerr := os.ReadFile(filepath.Join(f.repo, "out.txt")); rerr != nil || string(content) != "work\n" {
		t.Fatalf("out.txt = %q (err=%v), want the proposal's content", content, rerr)
	}
	// The skipped delete is named, never silent.
	if notes := env.Notes; !strings.Contains(notes, "parent-untracked.txt") {
		t.Fatalf("settle envelope notes = %q, want it to name the untracked path left in place", notes)
	}
}

// TestGitDeltaSettle_SelectLeavesUntrackedParentFileAlone pins the select verb
// against the same defect: a select over a manifest that deletes an untracked
// parent path must leave it in place and name it.
func TestGitDeltaSettle_SelectLeavesUntrackedParentFileAlone(t *testing.T) {
	f := newDeltaFixtureWith(t, func(repo string) {
		writeTestFile(t, repo, "parent-untracked.txt", "keep me\n")
	})
	delta := &GitDelta{Changes: []DeltaChange{
		{Path: "parent-untracked.txt", Kind: deltaKindDelete, Mode: 0o644},
		{Path: "out.txt", Kind: deltaKindAdd, Mode: 0o644, Content: []byte("work\n")},
	}}
	p := f.add(t, "proposal:untracked-delete-select", delta)

	env := f.settle(t, p.id, "select")

	if content, rerr := os.ReadFile(filepath.Join(f.repo, "parent-untracked.txt")); rerr != nil {
		t.Fatalf("the parent's untracked file was removed: %v", rerr)
	} else if string(content) != "keep me\n" {
		t.Fatalf("the parent's untracked file was modified: %q", content)
	}
	if content, rerr := os.ReadFile(filepath.Join(f.repo, "out.txt")); rerr != nil || string(content) != "work\n" {
		t.Fatalf("out.txt = %q (err=%v), want the proposal's content", content, rerr)
	}
	if notes := env.Notes; !strings.Contains(notes, "parent-untracked.txt") {
		t.Fatalf("settle envelope notes = %q, want it to name the untracked path left in place", notes)
	}
}

// TestGitDeltaSettle_ReleaseDoesNotClassifyUntrackedDeletes pins that release
// (which never applies the manifest) neither strips an untracked delete nor
// emits the removal note: the exported manifest is the original, unchanged.
func TestGitDeltaSettle_ReleaseDoesNotClassifyUntrackedDeletes(t *testing.T) {
	f := newDeltaFixtureWith(t, func(repo string) {
		writeTestFile(t, repo, "parent-untracked.txt", "keep me\n")
	})
	delta := &GitDelta{Changes: []DeltaChange{
		{Path: "parent-untracked.txt", Kind: deltaKindDelete, Mode: 0o644},
	}}
	p := f.add(t, "proposal:untracked-delete-release", delta)

	env := f.settle(t, p.id, "release")

	if strings.Contains(env.Notes, "untracked parent paths not removed") {
		t.Fatalf("release envelope notes = %q, want no removal note (release applies nothing)", env.Notes)
	}
	data, err := os.ReadFile(filepath.Join(env.Retained, "delta.json"))
	if err != nil {
		t.Fatalf("retained delta not readable: %v", err)
	}
	if !strings.Contains(string(data), "parent-untracked.txt") {
		t.Errorf("release must export the original manifest, delete included:\n%s", data)
	}
}
