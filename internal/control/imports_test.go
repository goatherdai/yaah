package control

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestControlDoesNotImportTools pins the layering boundary (yaah-jft9): the
// control plane names the question input shape through internal/toolcontract,
// so no non-test file here may import the built-in tool surface. Test files
// are exempt — they may build entries through the tools-side aliases.
func TestControlDoesNotImportTools(t *testing.T) {
	const banned = "github.com/goatherdai/yaah/internal/tools"
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("list package files: %v", err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, imp := range f.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("unquote import in %s: %v", name, err)
			}
			if path == banned || strings.HasPrefix(path, banned+"/") {
				t.Errorf("%s imports %s; the control plane must not import the tool surface", name, path)
			}
		}
	}
}
