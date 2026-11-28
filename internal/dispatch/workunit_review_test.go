package dispatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
)

func TestWorkUnitCreateRejectsHostileNames(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	for _, name := range []string{".", "..", "../escape", "a/b", "CON", ""} {
		if name == "" {
			continue // empty means auto-name and is valid
		}
		if _, err := inv.Create(context.Background(), "", name, ""); err == nil {
			t.Errorf("Create(%q) unexpectedly succeeded", name)
		}
	}
	if len(inv.List()) != 0 {
		t.Errorf("hostile names created work units: %#v", inv.List())
	}
}

func TestWorkUnitCreateRejectsSymlinkEscape(t *testing.T) {
	repo := workUnitRepo(t)
	outside := t.TempDir()
	link := filepath.Join(repo, "outside-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	if _, err := inv.Create(context.Background(), "outside-link", "escape", ""); err == nil || !strings.Contains(err.Error(), "escapes repository") {
		t.Fatalf("symlinked root = %v, want escapes-repository error", err)
	}
}

func TestWorkUnitCreateExcludesNestedRootInW(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	u, err := inv.Create(context.Background(), "", "exclude-in-w", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	path, err := gitInfoExcludePath(context.Background(), u.RootWorktree)
	if err != nil {
		t.Fatalf("gitInfoExcludePath(W): %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read W exclude: %v", err)
	}
	if !strings.Contains(string(data), ".yaah/goatherd-worktrees/") {
		t.Errorf("W exclude %s missing nested root pattern:\n%s", path, data)
	}
}

func TestWorkUnitExplicitAutoNameIsLiteral(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	u, err := inv.Create(context.Background(), "", "auto", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if u.ID != "wu:auto" {
		t.Errorf("explicit auto name = %q, want wu:auto", u.ID)
	}
}

func TestEscapeGitignorePathQuotesGlobMetacharacters(t *testing.T) {
	got := escapeGitignorePath(`dir[1]/*.txt?`)
	for _, want := range []string{`\[`, `\*`, `\?`} {
		if !strings.Contains(got, want) {
			t.Errorf("escapeGitignorePath = %q, missing %q", got, want)
		}
	}
}

func TestWorkUnitCreateRejectsRepositoryRoot(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	if _, err := inv.Create(context.Background(), ".", "root-escape", ""); err == nil || !strings.Contains(err.Error(), "repository root") {
		t.Fatalf("root parent = %v, want repository-root error", err)
	}
	exclude, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if err != nil {
		t.Fatalf("read exclude: %v", err)
	}
	if strings.Contains(string(exclude), "./") {
		t.Errorf("repository-root escape wrote an exclude entry:\n%s", exclude)
	}
}

func TestRecordedRepoPath(t *testing.T) {
	dir := t.TempDir()
	got, err := recordedRepoPath(dir, "/fallback")
	if err != nil || got != dir {
		t.Fatalf("recordedRepoPath(existing) = %q, %v", got, err)
	}
	got, err = recordedRepoPath("", "/fallback")
	if err != nil || got != "/fallback" {
		t.Fatalf("recordedRepoPath(empty) = %q, %v", got, err)
	}
	if _, err := recordedRepoPath(filepath.Join(dir, "missing"), "/fallback"); err == nil {
		t.Error("a missing recorded repo must fail closed")
	}
}

func TestWorkUnitCreateFailsWhenExcludeCannotBeWritten(t *testing.T) {
	repo := workUnitRepo(t)
	// A directory at the exclude path makes os.OpenFile fail on all platforms.
	exclude := filepath.Join(repo, ".git", "info", "exclude")
	if err := os.Remove(exclude); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if err := os.Mkdir(exclude, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	if _, err := inv.Create(context.Background(), "", "blocked", ""); err == nil || !strings.Contains(err.Error(), "exclude") {
		t.Fatalf("Create with broken exclude = %v, want exclude error", err)
	}
	if len(inv.List()) != 0 {
		t.Error("failed exclude left a registered work unit")
	}
}

func TestWorkUnitRefreshFailsOnGitError(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	u, err := inv.Create(context.Background(), "", "keep", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := os.Rename(filepath.Join(repo, ".git"), filepath.Join(repo, ".git-moved")); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if _, err := inv.Refresh(context.Background()); err == nil {
		t.Error("Refresh with a missing git dir should fail, not prune the inventory")
	}
	if _, ok := inv.Get(u.ID); !ok {
		t.Error("failed Refresh dropped a live unit in memory")
	}
	reloaded, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if _, ok := reloaded.Get(u.ID); !ok {
		t.Error("failed Refresh dropped a live unit on disk")
	}
}

func TestWorkUnitRemoveRefusesNestedProposals(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	u, err := inv.Create(context.Background(), "", "parent", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	nested := filepath.Join(u.WorktreeRoot, "proposal-1")
	sb := goatherdgit.NewWorktreeSandbox(u.RootWorktree, nested)
	if err := sb.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create nested worktree: %v", err)
	}
	t.Cleanup(func() { _ = sb.Destroy(context.Background()) })

	if err := inv.Remove(context.Background(), u.ID, true); !errors.Is(err, ErrWorkUnitHasNested) {
		t.Fatalf("Remove with nested worktree = %v, want ErrWorkUnitHasNested", err)
	}
}

func TestWorkUnitDirtyCountsIgnoredUserFiles(t *testing.T) {
	repo := workUnitRepo(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	u, err := inv.Create(context.Background(), "", "ignored", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := os.WriteFile(filepath.Join(u.RootWorktree, ".gitignore"), []byte("cache.txt\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.WriteFile(filepath.Join(u.RootWorktree, "cache.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := inv.Remove(context.Background(), u.ID, false); !errors.Is(err, ErrWorkUnitDirty) {
		t.Fatalf("Remove with ignored user file = %v, want ErrWorkUnitDirty", err)
	}
}

func TestWorkUnitTwoInstancesDoNotCollide(t *testing.T) {
	repo := workUnitRepo(t)
	first, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	second, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	if _, err := first.Create(context.Background(), "", "shared", ""); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	got, err := second.Create(context.Background(), "", "shared", "")
	if err != nil {
		t.Fatalf("second Create: %v", err)
	}
	if got.ID != "wu:shared-2" {
		t.Errorf("second instance created %q, want wu:shared-2", got.ID)
	}
}
