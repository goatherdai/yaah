package agent

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// TestCoreLoopDoesNotTouchTerminal pins yaah-jft9 part 6: the engine core
// never references the terminal streams os.Stdin/os.Stdout/os.Stderr, so
// it never reads or writes the terminal. Headless drivers (ACP, sandboxed
// sub-agents) own stdin as a protocol stream, so a prompt read there
// swallows protocol bytes, and a prompt written from the loop corrupts
// TUI output; interactive prompts live in the composition root (cmd/yaah).
//
// The package still imports os for non-terminal use (os.Getwd in
// trace_context.go), so banning the import would be wrong. The guard
// matches the terminal selector expressions instead, and its reach stops
// there: aliased imports and implicit writers (fmt.Print*, log.Print*,
// println) would slip past it, though none exist in the package today.
// bufio is deliberately not banned: it proves nothing on its own — a
// buffered reader over a network connection is legitimate — the terminal
// surfaces are exactly os.Stdin, os.Stdout and os.Stderr. Test files are
// exempt: they swap os.Stdin/os.Stderr pipes to prove the no-terminal
// contract.
func TestCoreLoopDoesNotTouchTerminal(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("list package files: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no files matched *.go; the guard must run against the package directory")
	}

	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != "os" {
				return true
			}
			switch sel.Sel.Name {
			case "Stdin", "Stdout", "Stderr":
				t.Errorf("%s: os.%s — the engine core does not touch the terminal (yaah-jft9); return the denial and let cmd/yaah own the prompt", fset.Position(sel.Pos()), sel.Sel.Name)
			}
			return true
		})
	}
}
