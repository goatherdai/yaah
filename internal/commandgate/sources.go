package commandgate

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// LiteralCallSources returns the source text of every simple command in cmd
// when all of those calls can be decoded literally and none carries an
// assignment or redirection. Grouping and other statement structure are
// allowed; runtime expansions and non-literal words make ok false.
//
// The source slices retain their original quoting. A caller can therefore
// run a second, independent classifier over each call without flattening
// quoted data into shell syntax or mistaking a command substitution for a
// grouping operator.
func LiteralCallSources(cmd string) (sources []string, ok bool) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil || file == nil {
		return nil, false
	}
	valid := true
	syntax.Walk(file, func(node syntax.Node) bool {
		if !valid {
			return false
		}
		switch n := node.(type) {
		case *syntax.Stmt:
			if len(n.Redirs) != 0 {
				valid = false
				return false
			}
		case *syntax.CallExpr:
			if len(n.Assigns) != 0 {
				valid = false
				return false
			}
			if len(n.Args) == 0 {
				return true
			}
			words, literal := literalWords(n.Args)
			if !literal || len(words) == 0 {
				valid = false
				return false
			}
			sources = append(sources, sourceSlice(n, cmd))
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ProcSubst, *syntax.ArithmExp, *syntax.ExtGlob:
			valid = false
			return false
		case *syntax.SglQuoted:
			if n.Dollar {
				valid = false
				return false
			}
		case *syntax.DblQuoted:
			if n.Dollar {
				valid = false
				return false
			}
		}
		return true
	})
	if !valid || len(sources) == 0 {
		return nil, false
	}
	return sources, true
}
