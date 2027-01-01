package parity

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// familyRule is one row of the layer matrix: a family's allow-list of the
// internal imports its top-level files may make.
type familyRule struct {
	family string            // path under internal/, e.g. "memory" or "providers/catalog"
	glob   string            // top-level files only; a subpackage's own imports need their own rule
	allow  map[string]string // exact internal import path -> reason (empty = matrix target)
}

// TestLayerMatrixAllowedImports turns the parts of the target dependency
// matrix (section 7 of docs/architecture-review-2026-12-28.md) that the code
// already satisfies into per-family allow-lists of internal imports. The
// config row of that matrix is deliberately not repeated here:
// TestConfigInternalImportsAllowlisted already holds it, with the same
// parsing approach, the same exact-path matching — a subpackage of an
// allowed path counts as a new dependency — and its own stale-entry check.
//
// Only part of the matrix is enforced here: the memory, observability,
// providers and providers/catalog rows below, the config row in
// config_imports_test.go, and the leaf packages in
// TestLeafPackagesImportNoInternal. The matrix's other rows — agent/**,
// tools/**, workflow/**, the view packages (web, tui, acp,
// repl) and cmd/yaah — are not held, because the code does not satisfy
// them yet; the tools row alone makes about 22 internal imports the
// matrix does not list.
//
// The engine row is unheld by decision, not for lack of compliance:
// internal/engine is the application-service root — yaah-q5ve moved
// AgentSession into it — so it imports broadly by design, and that surface
// is not a layering inversion to guard. The section-7 engine row is the
// aspirational end state; see docs/architecture-review-2026-12-28.md for
// the target and the convergence plan.
//
// An empty reason marks a path the matrix names as a target for the family.
// A short reason marks either a leaf-utility addition — textclip, todo and
// their kind are permitted in any row, because a package that itself
// imports no internal package (out-degree zero in the internal graph)
// cannot pull anything further into the family that names it, and that
// out-degree is only checked for packages held in
// TestLeafPackagesImportNoInternal's leaf table — or a named exception. A
// family also always may import its own package and subpackages without an
// entry (the same-family rule below).
//
// Reasons beginning "KNOWN EXCEPTION" record inversions the matrix forbids
// that the code still makes: recording one means the edge can no longer
// widen silently, and the stale-entry check makes the entry leave the
// table — closing the exception — the moment no non-test file needs it.
// No row in this table holds such an entry today, and no exception remains
// open anywhere in the matrix guards: the config -> permissions edge closed
// once the rule vocabulary moved into the leaf internal/permissionrules
// (yaah-mfl0), which config_imports_test.go now allows instead. The
// four rows together make six internal imports the matrix rows do not
// list: five leaf-utility edges, allowed above, and memory -> embedding,
// which is not a matrix target — the embedding-model clients were split
// out of memory into a family of their own (yaah-1100).
//
// Entries may only name imports the code makes today: a new internal import
// fails this test until it gets a deliberate entry, and an entry whose
// import disappears fails the stale-entry check. Like the config test, the
// glob covers only the family's top-level files, and test files are exempt.
func TestLayerMatrixAllowedImports(t *testing.T) {
	const prefix = "github.com/goatherdai/yaah/internal/"
	rules := []familyRule{
		{
			// Matrix targets: types, atomicfile, yaahhome. types and
			// atomicfile are not imported yet, so they have no entries.
			// embedding is not a matrix target: the embedding-model
			// clients were split out of memory into their own family
			// (yaah-1100) and memory's aliases re-export them, so the
			// edge is recorded here deliberately.
			family: "memory",
			glob:   "../../internal/memory/*.go",
			allow: map[string]string{
				"github.com/goatherdai/yaah/internal/yaahhome":  "",
				"github.com/goatherdai/yaah/internal/embedding": "embedding-model clients moved out of memory (yaah-1100); the aliases re-export them",
				"github.com/goatherdai/yaah/internal/textclip":  "leaf utility: bounded UTF-8 string clipping",
				"github.com/goatherdai/yaah/internal/todo":      "leaf-utility addition: the store persists todo items (todo.Persister)",
			},
		},
		{
			// embedding is the split-out embedding-model family (yaah-1100).
			// It imports only yaahhome, for resolving the GGUF model/lib
			// location under the yaah home.
			family: "embedding",
			glob:   "../../internal/embedding/*.go",
			allow: map[string]string{
				"github.com/goatherdai/yaah/internal/yaahhome": "leaf utility: home resolution for the GGUF model/lib location",
			},
		},
		{
			family: "observability",
			glob:   "../../internal/observability/*.go",
			allow: map[string]string{
				"github.com/goatherdai/yaah/internal/types":    "",
				"github.com/goatherdai/yaah/internal/textclip": "leaf utility: bounded span-attribute clipping",
			},
		},
		{
			family: "providers",
			glob:   "../../internal/providers/*.go",
			allow: map[string]string{
				"github.com/goatherdai/yaah/internal/types":             "",
				"github.com/goatherdai/yaah/internal/providerhealth":    "",
				"github.com/goatherdai/yaah/internal/providers/catalog": "",
				"github.com/goatherdai/yaah/internal/textclip":          "leaf utility: bounded clipping of provider error bodies",
			},
		},
		{
			// catalog is providers' one subpackage; it imports no internal package
			// today. Its own imports need their own rule — the providers row above
			// governs only what the top-level files may import.
			family: "providers/catalog",
			glob:   "../../internal/providers/catalog/*.go",
			allow:  map[string]string{},
		},
	}
	for _, rule := range rules {
		files, err := filepath.Glob(rule.glob)
		if err != nil {
			t.Fatalf("list %s files: %v", rule.family, err)
		}
		if len(files) == 0 {
			t.Fatalf("no files matched %s", rule.glob)
		}
		familyBase := prefix + rule.family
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
				if _, ok := rule.allow[path]; ok {
					used[path] = true
					continue
				}
				// The family's own package and subpackages need no entry:
				// they are the family, not a new dependency. Such an import
				// deliberately does not mark an explicit entry as used, so
				// an entry that stops being imported still goes stale.
				if path == familyBase || strings.HasPrefix(path, familyBase+"/") {
					continue
				}
				t.Errorf("%s imports %s; family %q's internal dependencies are allow-listed by the layer matrix, so a new one needs a deliberate decision and an entry in this table", name, path, rule.family)
			}
		}
		for path, reason := range rule.allow {
			if used[path] {
				continue
			}
			if strings.HasPrefix(reason, "KNOWN EXCEPTION") {
				t.Errorf("allow-list entry %s is no longer imported by any non-test %s file; remove it from the table, and close the exception it recorded", path, rule.family)
				continue
			}
			t.Errorf("allow-list entry %s is no longer imported by any non-test %s file; remove it from the table", path, rule.family)
		}
	}
}

// TestLeafPackagesImportNoInternal holds the fourteen packages guarded as
// leaves: the ten the target matrix declares leaves (section 7 of
// docs/architecture-review-2026-12-28.md, a pre-yaah-1098 snapshot), plus todo, which that section's
// leaf line does not name and which is held here because the memory row
// relies on its having no internal imports, plus permissionrules, the
// permission-rule vocabulary leaf config and permissions share (yaah-mfl0),
// plus budget and errorclassify, promoted out of internal/agent — neither
// imports an internal package.
// Leaves are what keep every other family's allow-list small: a package
// nothing may reach downward from cannot close a cycle, so each family only
// has to justify the handful of helpers it names. A leaf gaining an internal
// import is therefore a layering change, not a local convenience — it must
// come back to the matrix, which means editing this table.
//
// internal/yaahhome already has its own deny rule in import_boundary_test.go,
// naming the package specifically. Keeping it here too is harmless — that
// rule records yaahhome's own stdlib-only contract, this one keeps all
// fourteen leaves consistent — and a future leaf needs only a row in this table, not
// a new deny rule.
func TestLeafPackagesImportNoInternal(t *testing.T) {
	const prefix = "github.com/goatherdai/yaah/internal/"
	leaves := []string{
		"types", "supervisionapi", "conflictapi", "textclip", "jsonobject",
		"cwdpath", "atomicfile", "yaahhome", "effectpolicy", "commandgate", "todo",
		"permissionrules", "budget", "errorclassify",
	}
	for _, leaf := range leaves {
		glob := "../../internal/" + leaf + "/*.go"
		files, err := filepath.Glob(glob)
		if err != nil {
			t.Fatalf("list %s files: %v", leaf, err)
		}
		if len(files) == 0 {
			t.Fatalf("no files matched %s", glob)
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
				if strings.HasPrefix(path, prefix) {
					t.Errorf("%s imports %s; %s is guarded as a leaf here, so it must not import any internal package", name, path, leaf)
				}
			}
		}
	}
}
