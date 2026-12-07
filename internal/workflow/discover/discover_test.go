package discover

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// markGitRoot plants an empty .git regular file in dir: it pins discover's
// stat-only isGitRoot boundary (isGitRoot accepts a .git file or directory)
// and is deliberately NOT a resolvable repository — a real worktree gitfile
// contains "gitdir: <path>", and an empty file is the invalid gitfile git
// rejects (pinned by internal/dispatch/git_delta_test.go TestHostChangedPaths).
// The two test packages carry identical helpers, and the .git-directory
// fixtures in internal/workflow/discover are the only coverage of isGitRoot's
// IsDir mode.
func markGitRoot(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".git"), nil, 0o644); err != nil {
		t.Fatalf("write .git marker in %s: %v", dir, err)
	}
}

// hermeticCwd returns a fresh temp cwd that is its own project boundary. A
// bare t.TempDir() is not hermetic on a yaah dispatch: the sandbox redirects
// TMPDIR under the worktree (.yaah-scratch/tmp) by design, so projectRoot
// resolves the enclosing checkout and the repo's own workflows/ leak into
// every listing. The marker pins the boundary to the fixture. The
// .yaah-scratch/tmp name is illustrative, not a contract: it is defined in
// internal/tools/substrate/confinement_scrub.go, and
// internal/tools/confinement.go owns the TMPDIR redirect into it.
func hermeticCwd(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	markGitRoot(t, dir)
	return dir
}

func TestSearchDirsOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	cwd := hermeticCwd(t)
	extra1 := filepath.Join(t.TempDir(), "extra1")
	extra2 := filepath.Join(t.TempDir(), "extra2")
	got := SearchDirs(cwd, extra1, extra2)
	want := []string{extra1, extra2, filepath.Join(cwd, "workflows"), filepath.Join(home, "workflows")}
	if len(got) != len(want) {
		t.Fatalf("SearchDirs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("SearchDirs[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	cwd := hermeticCwd(t)

	// Workspace dir: foo.yaml wins any collision; nested dir and non-spec
	// files are skipped.
	write(t, filepath.Join(cwd, "workflows", "foo.yaml"), "kind: Workflow\n")
	write(t, filepath.Join(cwd, "workflows", "notes.txt"), "not a spec\n")
	if err := os.MkdirAll(filepath.Join(cwd, "workflows", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Global dir: bar.yml and a colliding foo.yaml (cwd must win).
	write(t, filepath.Join(home, "workflows", "bar.yml"), "kind: Workflow\n")
	write(t, filepath.Join(home, "workflows", "foo.yaml"), "kind: Workflow\n")

	got, err := List(cwd)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("List returned %d specs, want 2: %+v", len(got), got)
	}
	if got[0].Name != "bar" || got[1].Name != "foo" {
		t.Fatalf("names = %q, %q; want sorted [bar foo]", got[0].Name, got[1].Name)
	}
	if got[1].Path != filepath.Join(cwd, "workflows", "foo.yaml") {
		t.Errorf("foo resolved to %q, want the workspace copy (first dir wins)", got[1].Path)
	}
	if got[0].Path != filepath.Join(home, "workflows", "bar.yml") {
		t.Errorf("bar resolved to %q, want the global copy", got[0].Path)
	}
}

func TestListSkipsMissingDirs(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())
	cwd := hermeticCwd(t) // no workflows/ dir anywhere
	got, err := List(cwd)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("List returned %+v, want none", got)
	}
}

func TestResolve(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	cwd := hermeticCwd(t)
	write(t, filepath.Join(cwd, "workflows", "foo.yaml"), "kind: Workflow\n")
	write(t, filepath.Join(home, "workflows", "bar.yaml"), "kind: Workflow\n")
	write(t, filepath.Join(home, "workflows", "foo.yaml"), "kind: Workflow\n")

	absRef := filepath.Join(t.TempDir(), "abs", "foo.yaml")
	cases := []struct {
		name string
		ref  string
		want string
	}{
		{"bare name workspace wins", "foo", filepath.Join(cwd, "workflows", "foo.yaml")},
		{"bare name global", "bar", filepath.Join(home, "workflows", "bar.yaml")},
		{"relative path with ext", "sub/foo.yaml", filepath.Join(cwd, "sub", "foo.yaml")},
		{"absolute path", absRef, absRef},
		{"relative path with separator", "sub/foo", filepath.Join(cwd, "sub", "foo")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(cwd, tc.ref)
			if err != nil {
				t.Fatalf("Resolve(%q): %v", tc.ref, err)
			}
			if got != tc.want {
				t.Errorf("Resolve(%q) = %q, want %q", tc.ref, got, tc.want)
			}
		})
	}

	t.Run("not found", func(t *testing.T) {
		_, err := Resolve(cwd, "nope")
		if err == nil {
			t.Fatal("Resolve(nope) succeeded, want error")
		}
		var nf *NotFoundError
		if !errors.As(err, &nf) {
			t.Fatalf("Resolve(nope) error = %T, want *NotFoundError", err)
		}
		if !strings.Contains(err.Error(), "searched") {
			t.Errorf("error does not list search dirs: %v", err)
		}
	})
}

// TestListMatchesResolveExtensionOrder pins the parity between listing and
// running: when a directory holds both foo.json and foo.yaml, List must show
// the same file Resolve runs (extension order .yaml > .yml > .json), not the
// lexically first entry.
func TestListMatchesResolveExtensionOrder(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())
	cwd := hermeticCwd(t)
	write(t, filepath.Join(cwd, "workflows", "foo.json"), "kind: Workflow\n")
	write(t, filepath.Join(cwd, "workflows", "foo.yaml"), "kind: Workflow\n")

	got, err := List(cwd)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 1 || got[0].Name != "foo" {
		t.Fatalf("List = %+v, want one foo", got)
	}
	if got[0].Path != filepath.Join(cwd, "workflows", "foo.yaml") {
		t.Errorf("List path = %q, want foo.yaml (Resolve's pick)", got[0].Path)
	}
	resolved, err := Resolve(cwd, "foo")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got[0].Path != resolved {
		t.Errorf("List path %q != Resolve path %q", got[0].Path, resolved)
	}
}

// TestListSkipsSymlinkToDir pins the symlink parity between listing and
// running: an extension-bearing symlink whose target is a directory is not a
// runnable spec, and both List and Resolve must reject it.
func TestListSkipsSymlinkToDir(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())
	cwd := hermeticCwd(t)
	if err := os.MkdirAll(filepath.Join(cwd, "workflows", "target"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(cwd, "workflows", "target"), filepath.Join(cwd, "workflows", "foo.yaml")); err != nil {
		t.Skipf("symlinks unavailable on this platform: %v", err)
	}

	got, err := List(cwd)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("List returned %+v, want none (symlink to a directory)", got)
	}
	if _, err := Resolve(cwd, "foo"); err == nil {
		t.Fatal("Resolve(foo) succeeded for a symlink-to-directory, want not-found")
	}
}

// TestListAbsolutesRelativeExtraDir pins the relative --workflow-dir fix:
// a caller-supplied relative directory must be made absolute so listed specs
// carry paths that open from any cwd.
func TestListAbsolutesRelativeExtraDir(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())
	base := hermeticCwd(t)
	write(t, filepath.Join(base, "workflow-specs", "rel.yaml"), "kind: Workflow\n")

	// A relative extra dir resolves against the process cwd; chdir there so
	// "workflow-specs" is unambiguous.
	t.Chdir(base)
	got, err := List(base, "workflow-specs")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 1 || got[0].Name != "rel" {
		t.Fatalf("List = %+v, want one rel", got)
	}
	if want := filepath.Join(base, "workflow-specs", "rel.yaml"); got[0].Path != want {
		t.Errorf("listed path = %q, want %q", got[0].Path, want)
	}
	if !filepath.IsAbs(got[0].Path) {
		t.Errorf("listed path not absolute: %q", got[0].Path)
	}
}

// TestListWalksUpToProjectWorkflows pins the walk-up search: a bare name
// resolves against a project's workflows/ dir even when the cwd is a nested
// subdirectory of that project, not its root. The git root is the boundary.
func TestListWalksUpToProjectWorkflows(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	const name = "walkup-unique"
	write(t, filepath.Join(project, "workflows", name+".yaml"), "kind: Workflow\n")
	nested := filepath.Join(project, "pkg", "sub", "deep")

	specs, err := List(nested)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	wantPath := filepath.Join(project, "workflows", name+".yaml")
	found := false
	for _, s := range specs {
		if s.Name == name && s.Path == wantPath {
			found = true
		}
	}
	if !found {
		t.Errorf("List(%q) = %+v; want a spec %q at %q", nested, specs, name, wantPath)
	}
	if got, err := Resolve(nested, name); err != nil || got != wantPath {
		t.Errorf("Resolve(nested, %q) = %q, %v; want %q", name, got, err, wantPath)
	}
}

// TestSearchDirsFromProjectRoot pins yaah-1558.3: when cwd is itself the git
// root, projectDirs must return <root>/workflows without walking above it.
// The goroutine bound turns a regression into a failure instead of a hung
// suite — before the fix the loop never returned.
func TestSearchDirsFromProjectRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	done := make(chan []string, 1)
	go func() { done <- projectDirs(root) }()
	select {
	case got := <-done:
		want := filepath.Join(root, "workflows")
		if len(got) != 1 || got[0] != want {
			t.Fatalf("projectDirs(root) = %v, want [%s]", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("projectDirs(root) did not return: repo-root walk regressed (yaah-1558.3)")
	}

	// SearchDirs appends the global tier after the project dirs.
	got := SearchDirs(root)
	want := []string{filepath.Join(root, "workflows"), filepath.Join(home, "workflows")}
	if len(got) != len(want) {
		t.Fatalf("SearchDirs(root) = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("SearchDirs(root)[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestProjectRootOutsideAnyGitRepo covers the no-boundary branch hermetically:
// projectRoot returns "" and projectDirs searches no ancestor when the cwd is
// outside any git repository. The genuine pin is projectRoot's "" return; the
// projectDirs assertion is a shape/length guard — no ancestor workflows/
// directory exists here to observe the root=="" early return. The cwd is a
// fabricated path with no filesystem footprint: under a redirected dispatch
// TMPDIR every creatable path sits inside the enclosing worktree, so a
// genuinely git-free directory is not constructible there. filepath.Abs
// absolutizes it once (on Windows the separator-joined literal is rooted but
// volume-less, and Abs resolves the missing volume against the test's drive)
// so both assertions derive from the same string; on Unix it is a no-op
// Clean. projectRoot stats .git along the ancestor chain and nothing exists
// at any level of this path, so every stat misses and the walk terminates at
// the filesystem root.
func TestProjectRootOutsideAnyGitRepo(t *testing.T) {
	cwd, err := filepath.Abs(filepath.Join(string(os.PathSeparator), "yaah-no-git-root-here", "a", "b"))
	if err != nil {
		t.Fatal(err)
	}
	if root := projectRoot(cwd); root != "" {
		t.Fatalf("projectRoot(%q) = %q, want %q", cwd, root, "")
	}
	want := filepath.Join(cwd, "workflows")
	if got := projectDirs(cwd); len(got) != 1 || got[0] != want {
		t.Fatalf("projectDirs(%q) = %v, want [%s]: no boundary, no ancestor walk", cwd, got, want)
	}
}

// TestListStopsAtProjectRoot pins the boundary: an ancestor above the git
// root (an attacker-writable /tmp/workflows, say) must not be searched, and a
// cwd whose own .git marker is the boundary does not walk up. A genuinely
// git-free cwd is not constructible under a redirected dispatch TMPDIR — the
// fixture always lands inside the enclosing worktree — so the markedNonRepo
// fixture below carries its own marker and pins that precondition; the
// unmarked case is covered hermetically by TestProjectRootOutsideAnyGitRepo
// above.
func TestListStopsAtProjectRoot(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())
	base := t.TempDir()
	// An ancestor spec outside the project, which the walk-up must not reach.
	write(t, filepath.Join(base, "workflows", "hijack.yaml"), "kind: Workflow\n")
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(project, "workflows", "own.yaml"), "kind: Workflow\n")

	specs, err := List(filepath.Join(project, "src"))
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, s := range specs {
		if s.Name == "hijack" {
			t.Fatalf("List searched above the git root: %+v", specs)
		}
	}
	if got, err := Resolve(filepath.Join(project, "src"), "hijack"); err == nil {
		t.Fatalf("Resolve(hijack) = %q, want not-found (outside the project boundary)", got)
	}

	// A fixture whose project boundary is itself must not walk up into the
	// base. The marker is what makes this constructible in a dispatch
	// sandbox, where TMPDIR always sits inside the host worktree: an
	// unmarked fixture here resolves the worktree as its project root and
	// legitimately walks the ancestors in between (yaah-18m6).
	markedNonRepo := filepath.Join(base, "marked-nonrepo")
	if err := os.MkdirAll(markedNonRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	markGitRoot(t, markedNonRepo)
	if got, err := Resolve(markedNonRepo, "hijack"); err == nil {
		t.Fatalf("Resolve(hijack) from the marked cwd = %q, want not-found", got)
	}
}

// TestListHermeticInsideEnclosingRepo pins the dispatch-world property: a
// fixture nested INSIDE another git repository — the shape every yaah
// dispatch sandbox constructs by redirecting TMPDIR under the worktree —
// sees only its own specs. The fixture's own .git marker is the boundary;
// without it projectRoot resolves the enclosing repo and its workflows/
// leak into the listing. The hardcoded .yaah-scratch/tmp/fixture path is
// illustrative, not a contract: the scratch name is defined in
// internal/tools/substrate/confinement_scrub.go, and
// internal/tools/confinement.go owns the TMPDIR redirect into it.
func TestListHermeticInsideEnclosingRepo(t *testing.T) {
	t.Setenv("YAAH_HOME", t.TempDir())
	repo := t.TempDir()
	markGitRoot(t, repo)
	write(t, filepath.Join(repo, "workflows", "encroaching.yaml"), "kind: Workflow\n")

	fixture := filepath.Join(repo, ".yaah-scratch", "tmp", "fixture")
	write(t, filepath.Join(fixture, "workflows", "own.yaml"), "kind: Workflow\n")
	markGitRoot(t, fixture)

	specs, err := List(fixture)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(specs) != 1 || specs[0].Name != "own" {
		t.Fatalf("List = %+v, want only the fixture's own spec", specs)
	}
	if want := filepath.Join(fixture, "workflows", "own.yaml"); specs[0].Path != want {
		t.Errorf("listed path = %q, want %q", specs[0].Path, want)
	}
	if got, err := Resolve(fixture, "encroaching"); err == nil {
		t.Fatalf("Resolve(encroaching) = %q, want not-found (above the fixture boundary)", got)
	}
}
