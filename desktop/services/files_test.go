package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestListFilesAndReadWorkspaceFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, content string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "hello")
	write("sub/b.go", "package b")
	write("node_modules/pkg/index.js", "ignored")
	write("binary.bin", "ab\x00cd")

	list, err := ListFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.txt", "binary.bin", "sub/b.go"}
	if strings.Join(list.Files, ",") != strings.Join(want, ",") {
		t.Fatalf("files = %v, want %v", list.Files, want)
	}
	if list.Truncated {
		t.Fatalf("list unexpectedly truncated: %+v", list)
	}

	content, err := ReadWorkspaceFile(dir, "sub/b.go")
	if err != nil {
		t.Fatal(err)
	}
	if content.Path != "sub/b.go" || content.Content != "package b" || content.Binary || content.Truncated {
		t.Fatalf("content = %+v", content)
	}

	if _, err := ReadWorkspaceFile(dir, "../outside.txt"); err == nil {
		t.Fatal("traversal read succeeded, want error")
	}
	if _, err := ReadWorkspaceFile(dir, "sub"); err == nil {
		t.Fatal("directory read succeeded, want error")
	}

	bin, err := ReadWorkspaceFile(dir, "binary.bin")
	if err != nil {
		t.Fatal(err)
	}
	if !bin.Binary {
		t.Fatalf("binary.bin not flagged binary: %+v", bin)
	}

	big := strings.Repeat("x", maxPreviewBytes+10)
	write("big.txt", big)
	truncated, err := ReadWorkspaceFile(dir, "big.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !truncated.Truncated || len(truncated.Content) != maxPreviewBytes {
		t.Fatalf("truncated = %d, want %d", len(truncated.Content), maxPreviewBytes)
	}
}

func TestReadWorkspaceFileRejectsSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	secret := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := ReadWorkspaceFile(dir, "link.txt"); err == nil {
		t.Fatal("symlink escape read succeeded, want error")
	}

	// A symlink that stays inside the workspace is still readable.
	if err := os.WriteFile(filepath.Join(dir, "real.txt"), []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "real.txt"), filepath.Join(dir, "inside-link.txt")); err != nil {
		t.Fatal(err)
	}
	got, err := ReadWorkspaceFile(dir, "inside-link.txt")
	if err != nil {
		t.Fatalf("in-workspace symlink read failed: %v", err)
	}
	if got.Content != "inside" {
		t.Fatalf("content = %q", got.Content)
	}
}

func TestReadWorkspaceFileRuneSafeTruncation(t *testing.T) {
	dir := t.TempDir()
	// Put a 2-byte rune straddling the maxPreviewBytes boundary.
	prefix := strings.Repeat("a", maxPreviewBytes-1)
	if err := os.WriteFile(filepath.Join(dir, "utf8.txt"), []byte(prefix+"é"+strings.Repeat("b", 20)), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadWorkspaceFile(dir, "utf8.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated {
		t.Fatal("expected truncation")
	}
	if !utf8.ValidString(got.Content) {
		t.Fatalf("truncated content is not valid UTF-8")
	}
	if len(got.Content) != maxPreviewBytes-1 {
		t.Fatalf("content length = %d, want %d", len(got.Content), maxPreviewBytes-1)
	}
}

func TestListFilesReportsTruncation(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list, err := listFilesLimit(dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Files) != 2 || !list.Truncated {
		t.Fatalf("list = %+v, want 2 files truncated", list)
	}
}
