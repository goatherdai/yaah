package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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

	files, err := ListFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.txt", "binary.bin", "sub/b.go"}
	if strings.Join(files, ",") != strings.Join(want, ",") {
		t.Fatalf("files = %v, want %v", files, want)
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
