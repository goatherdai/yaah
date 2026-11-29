package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testWorkspaceRoot is the session workspace root the table below rewrites out
// of prompts. It is a fixed string on purpose: the rules are lexical, so no
// fixture directory is involved.
const testWorkspaceRoot = "/home/dev/yaah"

// TestRepoRelativePrompt pins the rewrite rules one at a time, so removing any
// rule fails here rather than surfacing as a wasted sub-agent turn.
func TestRepoRelativePrompt(t *testing.T) {
	cases := []struct {
		name   string
		prompt string
		want   string
	}{
		{
			name:   "host-absolute under root becomes repo-relative",
			prompt: "read " + testWorkspaceRoot + "/internal/tools/delegate.go first",
			want:   "read internal/tools/delegate.go first",
		},
		{
			name:   "every occurrence is rewritten",
			prompt: "a " + testWorkspaceRoot + "/a.go b " + testWorkspaceRoot + "/internal/b.go c",
			want:   "a a.go b internal/b.go c",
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
			name:   "surrounding punctuation and quoting survive",
			prompt: `see ("` + testWorkspaceRoot + `/a.go"), [` + "`" + testWorkspaceRoot + `/b.go` + "`" + `] and <` + testWorkspaceRoot + `/c.go>; done.`,
			want:   `see ("a.go"), [` + "`b.go`" + `] and <c.go>; done.`,
		},
		{
			name:   "labels before a path are not glued on",
			prompt: "path:" + testWorkspaceRoot + "/a.go:12 root=" + testWorkspaceRoot + "/b.go",
			want:   "path:a.go:12 root=b.go",
		},
		{
			name:   "trailing punctuation stays with the path",
			prompt: "see " + testWorkspaceRoot + "/a.go.",
			want:   "see a.go.",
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
			if got := repoRelativePrompt(tc.prompt, testWorkspaceRoot); got != tc.want {
				t.Fatalf("repoRelativePrompt(%q) = %q, want %q", tc.prompt, got, tc.want)
			}
		})
	}

	t.Run("trailing-slash root spelling still matches", func(t *testing.T) {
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
	real := t.TempDir()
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
func TestExecute_RewritesWorkspacePathsInForwardedPrompt(t *testing.T) {
	var got string
	tt := &DelegateTool{
		RoleNames:     []string{"developer"},
		WorkspaceRoot: testWorkspaceRoot,
		Runner: func(ctx context.Context, prompt string, params SubAgentParams) (string, error) {
			got = prompt
			return "ok", nil
		},
	}
	body := `{"description":"d","role":"developer","prompt":"fix ` + testWorkspaceRoot + `/internal/tools/delegate.go (not /etc/hosts)"}`
	if _, err := tt.Execute(context.Background(), body); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if want := "fix internal/tools/delegate.go (not /etc/hosts)"; got != want {
		t.Fatalf("forwarded prompt = %q, want %q", got, want)
	}

	t.Run("no workspace root forwards the prompt unchanged", func(t *testing.T) {
		got = ""
		bare := &DelegateTool{
			RoleNames: []string{"developer"},
			Runner: func(ctx context.Context, prompt string, params SubAgentParams) (string, error) {
				got = prompt
				return "ok", nil
			},
		}
		if _, err := bare.Execute(context.Background(), body); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if want := testWorkspaceRoot + "/internal/tools/delegate.go"; !strings.Contains(got, want) {
			t.Fatalf("forwarded prompt = %q, want the absolute path %q preserved", got, want)
		}
	})
}

// TestExecute_PromptCapAppliesBeforeTheRewrite pins the validation order: the
// 64 KiB cap bounds what the model sent, so a brief that would only fit once
// its workspace paths are stripped is still refused.
func TestExecute_PromptCapAppliesBeforeTheRewrite(t *testing.T) {
	tt := &DelegateTool{
		RoleNames:     []string{"developer"},
		WorkspaceRoot: testWorkspaceRoot,
		Runner: func(ctx context.Context, prompt string, params SubAgentParams) (string, error) {
			t.Fatalf("the runner must not be reached for an over-cap prompt")
			return "", nil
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
