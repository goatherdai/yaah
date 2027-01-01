package parity

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestConfigInternalImportsAllowlisted complements the deny-list rules in
// import_boundary_test.go. Those rules block known-bad edges one at a time,
// so a brand-new config dependency would pass until somebody wrote a rule
// for it. This test states the opposite: the internal packages config may
// import, explicitly. Matching is by exact import path, so a subpackage such
// as internal/yaahhome/sub counts as a new dependency and is rejected.
// Anything else fails.
// This allow-list is config's primary guard; import_boundary_test.go's two
// older deny-list rules stay for reasoning; update all for new allowances.
// The map names every internal package config's non-test files import today,
// and the unused-entry check below keeps it honest: an edge that disappears
// must leave the map, as permissions did when the rule vocabulary moved to
// the leaf internal/permissionrules (yaah-mfl0).
// The glob covers only internal/config's top-level files, matching the
// existing boundary test's assumption; a config subpackage needs its own guard.
// The memory, observability and providers matrix rows live in layer_matrix_test.go.
//
// Test files are exempt — config's tests import agent/budget and tracestore
// on purpose.
func TestConfigInternalImportsAllowlisted(t *testing.T) {
	const prefix = "github.com/goatherdai/yaah/internal/"
	allowed := map[string]bool{
		"github.com/goatherdai/yaah/internal/atomicfile":      true,
		"github.com/goatherdai/yaah/internal/permissionrules": true,
		"github.com/goatherdai/yaah/internal/yaahhome":        true,
	}

	files, err := filepath.Glob("../../internal/config/*.go")
	if err != nil {
		t.Fatalf("list config files: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("no files matched ../../internal/config/*.go")
	}

	used := map[string]bool{}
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
			if !strings.HasPrefix(path, prefix) {
				continue
			}
			if !allowed[path] {
				t.Errorf("%s imports %s; config's internal dependencies are allow-listed, so a new one needs a deliberate decision and its own design", name, path)
				continue
			}
			used[path] = true
		}
	}
	for path := range allowed {
		if !used[path] {
			t.Errorf("allow-list entry %s is no longer imported by any non-test config file; remove it from the allow-list", path)
		}
	}
}
