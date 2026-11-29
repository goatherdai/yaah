package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestGrepTool_findsMatches(t *testing.T) {
	tmp := t.TempDir()
	os.WriteFile(filepath.Join(tmp, "test.txt"), []byte("hello world\nfoo bar\nhello again\n"), 0o644)

	gt := &GrepTool{}
	args, _ := json.Marshal(map[string]any{"pattern": "hello", "path": tmp})
	result, err := gt.Execute(context.Background(), string(args))
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !contains(result, "hello") {
		t.Errorf("expected matches containing 'hello', got %q", result)
	}
}

func TestGrepTool_noMatches(t *testing.T) {
	tmp := t.TempDir()
	os.WriteFile(filepath.Join(tmp, "test.txt"), []byte("hello world\n"), 0o644)

	gt := &GrepTool{}
	args, _ := json.Marshal(map[string]any{"pattern": "zzznotfound", "path": tmp})
	result, err := gt.Execute(context.Background(), string(args))
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if result != "No matches found." {
		t.Errorf("expected 'No matches found.', got %q", result)
	}
}

// TestGrepTool_braceGlobInclude pins yaah-waxn.5: the native walker's brace
// expansion used to anchor each alternative, so *.{go,html,js} matched nothing
// at all — a false-negative search with no error.
func TestGrepTool_braceGlobInclude(t *testing.T) {
	tmp := t.TempDir()
	for name, content := range map[string]string{
		"a.go":   "worldBannerLines\n",
		"b.html": "worldBannerLines\n",
		"c.txt":  "worldBannerLines\n",
	} {
		if err := os.WriteFile(filepath.Join(tmp, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	gt := &GrepTool{}
	got, err := gt.grepNative(context.Background(), "worldBannerLines", tmp, "*.{go,html,js}")
	if err != nil {
		t.Fatalf("grepNative() error: %v", err)
	}
	for _, want := range []string{"a.go", "b.html"} {
		if !contains(got, want) {
			t.Errorf("brace-glob result missing %s: %q", want, got)
		}
	}
	if contains(got, "c.txt") {
		t.Errorf("brace-glob result included c.txt: %q", got)
	}
}

func TestGlobToRegex_braceAlternatives(t *testing.T) {
	re := regexp.MustCompile(globToRegex("*.{go,html,js}"))
	for _, name := range []string{"a.go", "b.html", "c.js"} {
		if !re.MatchString(name) {
			t.Errorf("globToRegex(*.{go,html,js}) did not match %q", name)
		}
	}
	for _, name := range []string{"a.txt", "a.golang", "sub/a.go"} {
		if re.MatchString(name) {
			t.Errorf("globToRegex(*.{go,html,js}) unexpectedly matched %q", name)
		}
	}
}

func TestGrepTool_returnsErrorForEmptyPattern(t *testing.T) {
	gt := &GrepTool{}
	_, err := gt.Execute(context.Background(), `{"path":"."}`)
	if err == nil {
		t.Fatal("expected error for empty pattern")
	}
}
