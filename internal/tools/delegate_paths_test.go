package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/dispatch"
)

// testWorkspaceRoot is the session workspace root the table below rewrites out
// of prompts. It is a fixed string on purpose: the rules are lexical, so no
// fixture directory is involved.
const testWorkspaceRoot = "/home/dev/yaah"

// skipRewriteOnWindows skips a fixture whose expectation is a REWRITE of the
// prompt. The rewrite is documented passthrough on Windows (bead yaah-tqqp),
// for two independent reasons: the scanner's token set excludes ':' so a
// drive-letter root is never a token prefix, and filepath.Abs turns the
// unix-style root below into a drive path that no token in these prompts
// starts with. Neither is a defect to work around here —
// internal/prompts/tools/delegate.md states the limitation — so the fixture is
// skipped there and keeps running everywhere else. A fixture that asserts the
// PASSTHROUGH must not call this: passthrough is exactly what Windows does.
func skipRewriteOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the prompt rewrite is documented passthrough on Windows: the lexical scanner excludes ':' so a drive-letter root never matches (yaah-tqqp)")
	}
}

// TestRepoRelativePrompt pins the rewrite rules one at a time, so removing any
// rule fails here rather than surfacing as a wasted sub-agent turn.
func TestRepoRelativePrompt(t *testing.T) {
	cases := []struct {
		name   string
		prompt string
		want   string
		// rewrite marks a case whose expected output is a REWRITE. It is
		// skipped on Windows, where the rewrite is documented passthrough (see
		// skipRewriteOnWindows); the passthrough cases run on every platform
		// and assert exactly the behaviour Windows has.
		rewrite bool
	}{
		{
			name:    "host-absolute under root becomes repo-relative",
			prompt:  "read " + testWorkspaceRoot + "/internal/tools/delegate.go first",
			want:    "read internal/tools/delegate.go first",
			rewrite: true,
		},
		{
			name:    "every occurrence is rewritten",
			prompt:  "a " + testWorkspaceRoot + "/a.go b " + testWorkspaceRoot + "/internal/b.go c",
			want:    "a a.go b internal/b.go c",
			rewrite: true,
		},
		{
			name:   "absolute outside the root is untouched",
			prompt: "read /etc/hosts and /home/dev/other/x.go",
			want:   "read /etc/hosts and /home/dev/other/x.go",
		},
		{
			name:   "prefix collision is untouched",
			prompt: testWorkspaceRoot + "-old/x.go and " + testWorkspaceRoot + ".go",
			want:   testWorkspaceRoot + "-old/x.go and " + testWorkspaceRoot + ".go",
		},
		{
			name:   "root as a substring, not a prefix, is untouched",
			prompt: "/tmp" + testWorkspaceRoot + "/x.go",
			want:   "/tmp" + testWorkspaceRoot + "/x.go",
		},
		{
			name:   "bare root mention is untouched",
			prompt: "the workspace is " + testWorkspaceRoot,
			want:   "the workspace is " + testWorkspaceRoot,
		},
		{
			name:   "root with a trailing separator is untouched",
			prompt: "the workspace is " + testWorkspaceRoot + "/ ok",
			want:   "the workspace is " + testWorkspaceRoot + "/ ok",
		},
		{
			name:    "surrounding punctuation and quoting survive",
			prompt:  `see ("` + testWorkspaceRoot + `/a.go"), [` + "`" + testWorkspaceRoot + `/b.go` + "`" + `] and <` + testWorkspaceRoot + `/c.go>; done.`,
			want:    `see ("a.go"), [` + "`b.go`" + `] and <c.go>; done.`,
			rewrite: true,
		},
		{
			name:    "labels before a path are not glued on",
			prompt:  "path:" + testWorkspaceRoot + "/a.go:12 root=" + testWorkspaceRoot + "/b.go",
			want:    "path:a.go:12 root=b.go",
			rewrite: true,
		},
		{
			name:    "trailing punctuation stays with the path",
			prompt:  "see " + testWorkspaceRoot + "/a.go.",
			want:    "see a.go.",
			rewrite: true,
		},
		{
			// A path in a non-ASCII script is one token: every byte >= 0x80 is
			// a path byte, so a repository whose file and directory names are
			// not ASCII is rewritten exactly like an ASCII one.
			name:    "a path in a non-ASCII script is one token",
			prompt:  "read " + testWorkspaceRoot + "/文档/файл.go first",
			want:    "read 文档/файл.go first",
			rewrite: true,
		},
		{
			// The documented conservative direction, pinned so a future attempt
			// to segment UTF-8 prose from paths changes this case on purpose.
			// The scanner has no UTF-8 decoder, so prose touching a path is part
			// of the same token, the token no longer starts with the root, and
			// the rewrite MISSES: the brief passes through and the child refuses
			// as it did before.
			name:   "non-ASCII prose touching a path keeps the token",
			prompt: "编辑" + testWorkspaceRoot + "/a.go 完毕",
			want:   "编辑" + testWorkspaceRoot + "/a.go 完毕",
		},
		{
			// Documented lexical limitation: the scanner cannot tell a URI
			// scheme from a path label, so "file:" ends the token exactly like
			// "path:" does and only the part after the colon is rewritten.
			// Disambiguating schemes would be heuristic whitelist creep in a
			// lexical scanner, so the current behaviour is pinned instead.
			name:    "a scheme-prefixed reference is read as a label",
			prompt:  "file:" + testWorkspaceRoot + "/a.go",
			want:    "file:a.go",
			rewrite: true,
		},
		{
			name:   "a token merely ending in the root is not rewritten",
			prompt: testWorkspaceRoot + "x/a.go notes" + testWorkspaceRoot + "/a.go",
			want:   testWorkspaceRoot + "x/a.go notes" + testWorkspaceRoot + "/a.go",
		},
		{
			name:   "a remainder that is absolute again is untouched",
			prompt: "read " + testWorkspaceRoot + "//x.go ok",
			want:   "read " + testWorkspaceRoot + "//x.go ok",
		},
		{
			name:   "a remainder that climbs out of the world is untouched",
			prompt: "read " + testWorkspaceRoot + "/../etc/passwd ok",
			want:   "read " + testWorkspaceRoot + "/../etc/passwd ok",
		},
		{
			name:   "a remainder the child would home-expand is untouched",
			prompt: "read " + testWorkspaceRoot + "/~/x ok",
			want:   "read " + testWorkspaceRoot + "/~/x ok",
		},
		{
			name:   "a .. segment anywhere in the remainder is untouched",
			prompt: "read " + testWorkspaceRoot + "/a/../b ok",
			want:   "read " + testWorkspaceRoot + "/a/../b ok",
		},
		{
			name:   "relative paths are already repo-relative",
			prompt: "./internal/tools/delegate.go internal/tools/z.go",
			want:   "./internal/tools/delegate.go internal/tools/z.go",
		},
		{
			name:   "prompt with no paths is unchanged",
			prompt: "implement the fix and report back",
			want:   "implement the fix and report back",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.rewrite {
				skipRewriteOnWindows(t)
			}
			if got := repoRelativePrompt(tc.prompt, testWorkspaceRoot); got != tc.want {
				t.Fatalf("repoRelativePrompt(%q) = %q, want %q", tc.prompt, got, tc.want)
			}
		})
	}

	t.Run("trailing-slash root spelling still matches", func(t *testing.T) {
		skipRewriteOnWindows(t)
		prompt := "read " + testWorkspaceRoot + "/a.go"
		if got, want := repoRelativePrompt(prompt, testWorkspaceRoot+"/"), "read a.go"; got != want {
			t.Fatalf("repoRelativePrompt(%q, root with trailing slash) = %q, want %q", prompt, got, want)
		}
	})

	// A root holding a delimiter byte is not a token prefix at all, because the
	// scan stops the token at that byte. That is the accepted limitation of
	// this PR (fail-closed: the brief passes through and the child refuses as
	// it did before), pinned here so a future scanner fix flips this case on
	// purpose rather than by accident.
	t.Run("a root containing delimiter bytes rewrites nothing", func(t *testing.T) {
		spaced := "/home/dev/my repo"
		prompt := "read " + spaced + "/a.go and " + testWorkspaceRoot + "/b.go"
		if got := repoRelativePrompt(prompt, spaced); got != prompt {
			t.Fatalf("repoRelativePrompt(%q, root with a space) = %q, want it unchanged", prompt, got)
		}
	})

	t.Run("empty root passes the prompt through", func(t *testing.T) {
		// The process cwd is in the prompt deliberately: an empty root must
		// rewrite NOTHING, and an implementation that let filepath.Abs turn ""
		// into the cwd would rewrite this token.
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatalf("getwd: %v", err)
		}
		prompt := "read " + cwd + "/a.go and " + testWorkspaceRoot + "/b.go"
		if got := repoRelativePrompt(prompt, ""); got != prompt {
			t.Fatalf("repoRelativePrompt(%q, \"\") = %q, want it unchanged", prompt, got)
		}
	})
}

// TestRepoRelativePromptSymlinkedRoot pins that both the resolved and the
// symlinked spelling of the root are rewritten: a session can be started under
// a link while its tool results print the real path.
func TestRepoRelativePromptSymlinkedRoot(t *testing.T) {
	skipRewriteOnWindows(t)
	// Resolve the target before building the prompt. sessionRootPrefixes holds
	// the link spelling plus the link's RESOLVED target, which the two-token
	// contract below tests. On a host where the temp directory is itself a
	// symlink (macOS /var -> /private/var) an unresolved target is a THIRD
	// spelling the helper never promised, so the fixture must not carry it. The
	// rewrite itself is passthrough on Windows, hence the skip above.
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve temp dir: %v", err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	prompt := "edit " + filepath.Join(link, "a.go") + " and " + filepath.Join(real, "b/c.go")
	if got, want := repoRelativePrompt(prompt, link), "edit a.go and b/c.go"; got != want {
		t.Fatalf("repoRelativePrompt via a symlinked root = %q, want %q", got, want)
	}
}

// TestExecute_RewritesWorkspacePathsInForwardedPrompt is the composition-seam
// regression: the runner receives the rewritten prompt, and a path outside the
// session root still reaches it verbatim so the child's own validator keeps
// refusing it.
//
// The root is a real repository here because the rewrite is gated on the
// dispatch's world being cut from the SAME repository as the root
// (TestExecute_RewriteIsGatedOnTheDispatchWorldRepo pins the other side).
func TestExecute_RewritesWorkspacePathsInForwardedPrompt(t *testing.T) {
	skipRewriteOnWindows(t)
	root := newTestGitRepo(t)
	var got string
	tt := &DelegateTool{
		RoleNames:     []string{"developer"},
		WorkspaceRoot: root,
		Runner: func(ctx context.Context, run SubAgentRun, prompt string, params SubAgentParams) (SubAgentResult, error) {
			got = prompt
			return SubAgentResult{Text: "ok"}, nil
		},
	}
	// Marshal the arguments instead of interpolating the path into a JSON
	// literal: on Windows the separator is a backslash and "\U" is not a valid
	// JSON escape, so a concatenated body is rejected before the tool runs.
	args, err := json.Marshal(map[string]any{
		"description": "d",
		"role":        "developer",
		"prompt":      "fix " + root + "/internal/tools/delegate.go (not /etc/hosts)",
	})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	if _, err := tt.Execute(context.Background(), string(args)); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if want := "fix internal/tools/delegate.go (not /etc/hosts)"; got != want {
		t.Fatalf("forwarded prompt = %q, want %q", got, want)
	}

	t.Run("no workspace root forwards the prompt unchanged", func(t *testing.T) {
		got = ""
		bare := &DelegateTool{
			RoleNames: []string{"developer"},
			Runner: func(ctx context.Context, run SubAgentRun, prompt string, params SubAgentParams) (SubAgentResult, error) {
				got = prompt
				return SubAgentResult{Text: "ok"}, nil
			},
		}
		if _, err := bare.Execute(context.Background(), string(args)); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if want := root + "/internal/tools/delegate.go"; !strings.Contains(got, want) {
			t.Fatalf("forwarded prompt = %q, want the absolute path %q preserved", got, want)
		}
	})
}

// TestExecute_PromptCapAppliesBeforeTheRewrite pins the validation order: the
// 64 KiB cap bounds what the model sent, so a brief that would only fit once
// its workspace paths are stripped is still refused.
func TestExecute_PromptCapAppliesBeforeTheRewrite(t *testing.T) {
	// The fixture needs the cap to hold BEFORE a rewrite that shrinks the
	// prompt, and the rewrite is documented passthrough on Windows (see
	// skipRewriteOnWindows), so the ordering is only observable here.
	skipRewriteOnWindows(t)
	tt := &DelegateTool{
		RoleNames:     []string{"developer"},
		WorkspaceRoot: testWorkspaceRoot,
		Runner: func(ctx context.Context, run SubAgentRun, prompt string, params SubAgentParams) (SubAgentResult, error) {
			t.Fatalf("the runner must not be reached for an over-cap prompt")
			return SubAgentResult{}, nil
		},
	}
	// Each token is just over 50 bytes as sent and 40 once rewritten, so the
	// joined prompt exceeds the cap before the rewrite and fits after it.
	token := testWorkspaceRoot + "/" + strings.Repeat("a", 40)
	long := strings.TrimSpace(strings.Repeat(token+" ", maxDelegatePromptBytes/len(token)+1))
	if len(long) <= maxDelegatePromptBytes || len(repoRelativePrompt(long, testWorkspaceRoot)) >= maxDelegatePromptBytes {
		t.Fatalf("fixture is wrong: sent %d bytes, rewritten %d bytes, cap %d",
			len(long), len(repoRelativePrompt(long, testWorkspaceRoot)), maxDelegatePromptBytes)
	}
	args, err := json.Marshal(map[string]any{"description": "d", "role": "developer", "prompt": long})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	if _, err := tt.Execute(context.Background(), string(args)); err == nil || !strings.Contains(err.Error(), "maximum is") {
		t.Fatalf("expected the prompt cap to refuse before the rewrite, got %v", err)
	}
}

// linkedWorktree cuts a linked worktree of repo at path and returns it. It is
// what a work unit bound to repo's own source is: a different top level holding
// the same repository's files.
func linkedWorktree(t *testing.T, repo, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir worktree path: %v", err)
	}
	mustRunGit(t, repo, "worktree", "add", "-q", path, "HEAD")
	return path
}

// TestSameDispatchRepo pins the gate on its own: which pair of paths counts as
// one repository, so lifting it or narrowing it fails here rather than as a
// wrong file in a sub-agent's world.
func TestSameDispatchRepo(t *testing.T) {
	repo := newTestGitRepo(t)
	other := newTestGitRepo(t)
	linked := linkedWorktree(t, repo, filepath.Join(t.TempDir(), "linked"))
	subdir := filepath.Join(repo, "pkg")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}

	cases := []struct {
		name string
		root string
		repo string
		want bool
	}{
		{"the same repository", repo, repo, true},
		{"a linked worktree of it", repo, linked, true},
		{"and back the other way", linked, repo, true},
		{"another repository", repo, other, false},
		{"a session root that is a repo subdirectory", subdir, repo, false},
		{"an empty root", "", repo, false},
		{"an empty dispatch repository", repo, "", false},
		{"a repository path outside any worktree", repo, filepath.Join(t.TempDir(), "plain"), false},
		{"a root outside any worktree", filepath.Join(t.TempDir(), "plain"), repo, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameDispatchRepo(tc.root, tc.repo); got != tc.want {
				t.Fatalf("sameDispatchRepo(%q, %q) = %v, want %v", tc.root, tc.repo, got, tc.want)
			}
		})
	}
}

// TestPromptRoot pins the per-dispatch gate: which repository the rewrite reads
// its answer from, and that a shared dispatch ignores it. A tool that always
// rewrote from the session root would fail every case whose world is cut from
// another repository.
func TestPromptRoot(t *testing.T) {
	repo := newTestGitRepo(t)
	other := newTestGitRepo(t)
	linked := linkedWorktree(t, repo, filepath.Join(t.TempDir(), "linked"))
	tool := func(root string) *DelegateTool { return &DelegateTool{WorkspaceRoot: root} }

	cases := []struct {
		name     string
		root     string
		lane     DelegateLane
		retained *RetainedRuntime
		want     string
	}{
		{
			name: "a shared dispatch runs on the session's own tree",
			root: repo, lane: LaneShared,
			retained: &RetainedRuntime{RepoPath: other},
			want:     repo,
		},
		{
			name: "no retained runtime means the session's own tree",
			root: repo, lane: LaneProposal,
			want: repo,
		},
		{
			name: "a world cut from the session's repository",
			root: repo, lane: LaneProposal,
			retained: &RetainedRuntime{RepoPath: repo},
			want:     repo,
		},
		{
			name: "a world cut as a linked worktree of it",
			root: repo, lane: LaneReport,
			retained: &RetainedRuntime{RepoPath: linked},
			want:     repo,
		},
		{
			name: "a world cut from another repository",
			root: repo, lane: LaneProposal,
			retained: &RetainedRuntime{RepoPath: other},
			want:     "",
		},
		{
			// startRetainedRun's fallback: an empty RepoPath means the process
			// working directory, which is not this test's session repository.
			name: "an empty repo path falls back to the process cwd",
			root: repo, lane: LaneProposal,
			retained: &RetainedRuntime{},
			want:     "",
		},
		{
			name: "an empty session root rewrites nothing",
			root: "", lane: LaneProposal,
			retained: &RetainedRuntime{RepoPath: repo},
			want:     "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tool(tc.root).promptRoot(tc.lane, tc.retained); got != tc.want {
				t.Fatalf("promptRoot with root %q = %q, want %q", tc.root, got, tc.want)
			}
		})
	}
}

// TestExecute_RewriteIsGatedOnTheDispatchWorldRepo is the Execute seam for the
// gate: the brief reaches the sub-agent rewritten only when the dispatch's world
// is cut from the session's own repository, and byte for byte otherwise. It
// runs real dispatches through the retained lane, because the repository the
// world is cut from is resolved there rather than in this tool.
func TestExecute_RewriteIsGatedOnTheDispatchWorldRepo(t *testing.T) {
	// brief names an absolute path under root; the child's world is a worktree
	// of some repository. The arguments are marshalled rather than
	// interpolated, so a Windows root (C:\...) reaches Execute as valid JSON
	// instead of "invalid character 'U' in string escape code".
	brief := func(t *testing.T, root string, extra map[string]any) string {
		t.Helper()
		args := map[string]any{
			"description": "d",
			"prompt":      "fix " + root + "/internal/tools/delegate.go",
			"role":        "developer",
		}
		for k, v := range extra {
			args[k] = v
		}
		body, err := json.Marshal(args)
		if err != nil {
			t.Fatalf("marshal args: %v", err)
		}
		return string(body)
	}

	t.Run("a world cut from the session's repository rewrites", func(t *testing.T) {
		skipRewriteOnWindows(t)
		runner := &sessionRunner{}
		rt := newRetainedTestEnv(t, runner)
		tt := &DelegateTool{RoleNames: []string{"developer"}, Runner: runner.run(), Retained: &rt, WorkspaceRoot: rt.RepoPath}

		if _, err := tt.Execute(context.Background(), brief(t, rt.RepoPath, nil)); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if len(runner.prompts) != 1 {
			t.Fatalf("dispatches = %d, want 1", len(runner.prompts))
		}
		if want := "fix internal/tools/delegate.go"; runner.prompts[0] != want {
			t.Fatalf("forwarded prompt = %q, want %q", runner.prompts[0], want)
		}
	})

	t.Run("a world cut from another repository passes the brief through", func(t *testing.T) {
		// agents.default.retained_repo_path pointing elsewhere: the session's
		// file tools resolve in sessionRoot, the dispatch world is a worktree of
		// the retained repository.
		sessionRoot := newTestGitRepo(t)
		runner := &sessionRunner{}
		rt := newRetainedTestEnv(t, runner)
		tt := &DelegateTool{RoleNames: []string{"developer"}, Runner: runner.run(), Retained: &rt, WorkspaceRoot: sessionRoot}

		if _, err := tt.Execute(context.Background(), brief(t, sessionRoot, nil)); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if len(runner.prompts) != 1 {
			t.Fatalf("dispatches = %d, want 1", len(runner.prompts))
		}
		if want := "fix " + sessionRoot + "/internal/tools/delegate.go"; runner.prompts[0] != want {
			t.Fatalf("forwarded prompt = %q, want the brief unchanged (%q)", runner.prompts[0], want)
		}
	})

	t.Run("a work unit bound to another repository passes the brief through", func(t *testing.T) {
		sessionRoot := newTestGitRepo(t)

		sessRunner := &sessionRunner{}
		sessionRT := newRetainedTestEnv(t, sessRunner)

		unitRunner := &sessionRunner{}
		unitRT := newRetainedTestEnv(t, unitRunner)
		manager := dispatch.NewWorkUnitManager()
		if err := manager.Register("wu:beta", unitRT.RootScopeID, unitRT.Proposals, &unitRT); err != nil {
			t.Fatalf("register work unit: %v", err)
		}

		tt := &DelegateTool{
			RoleNames:     []string{"developer"},
			Runner:        sessRunner.run(),
			Retained:      &sessionRT,
			WorkUnits:     manager,
			WorkspaceRoot: sessionRoot,
		}
		if _, err := tt.Execute(context.Background(), brief(t, sessionRoot, map[string]any{"work_unit": "wu:beta"})); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if len(sessRunner.prompts) != 0 {
			t.Fatalf("the session runtime got %d dispatches, want 0", len(sessRunner.prompts))
		}
		if len(unitRunner.prompts) != 1 {
			t.Fatalf("work unit dispatches = %d, want 1", len(unitRunner.prompts))
		}
		if want := "fix " + sessionRoot + "/internal/tools/delegate.go"; unitRunner.prompts[0] != want {
			t.Fatalf("forwarded prompt = %q, want the brief unchanged (%q)", unitRunner.prompts[0], want)
		}
	})
}
