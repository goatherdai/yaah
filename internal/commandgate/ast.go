package commandgate

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

const (
	maxWrapperDepth = 8
	maxWalkSteps    = 10000
)

type analyzer struct {
	analysis Analysis
	seen     map[string]bool
	steps    int
}

func (a *analyzer) parse(code string, depth int) {
	if depth > maxWrapperDepth {
		a.addUncertain(Denial{Rule: "wrapper recursion depth cap", Segment: clip(code)})
		return
	}
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(code), "")
	if err != nil {
		a.addUncertain(Denial{Rule: "shell parse error: " + err.Error(), Segment: clip(code)})
		return
	}
	if file == nil {
		return
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		a.steps++
		if a.steps > maxWalkSteps {
			a.addUncertain(Denial{Rule: "shell walk step cap", Segment: clip(code)})
			return false
		}
		switch n := node.(type) {
		case *syntax.CallExpr:
			a.analyzeCall(n, code, depth)
		case *syntax.FuncDecl:
			// The fork bomb is structural, not a word sequence. Require the
			// function declaration as well as the canonical text so prose in
			// an echo argument cannot inherit the match.
			if n.Name != nil && n.Name.Value == ":" && strings.Contains(strings.ToLower(code), ":(){ :|:& };:") {
				a.addMatch(Denial{Pattern: ":(){ :|:& };:", Verb: ":", Segment: clip(code)})
			}
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ProcSubst, *syntax.ArithmExp, *syntax.ExtGlob:
			a.addUncertain(Denial{Rule: "runtime expansion", Segment: clip(sourceSlice(n, code))})
		case *syntax.SglQuoted:
			if n.Dollar {
				a.addUncertain(Denial{Rule: "escape-expanded quote", Segment: clip(sourceSlice(n, code))})
			}
		case *syntax.DblQuoted:
			if n.Dollar {
				a.addUncertain(Denial{Rule: "locale-expanded quote", Segment: clip(sourceSlice(n, code))})
			}
		}
		return true
	})
}

func (a *analyzer) analyzeCall(call *syntax.CallExpr, code string, depth int) {
	words, ok := literalWords(call.Args)
	if !ok {
		a.addUncertain(Denial{Rule: "non-literal command word", Segment: clip(sourceSlice(call, code))})
		return
	}
	if len(words) == 0 {
		return // assignment-only statement: no program runs
	}
	a.analyzeWords(words, sourceSlice(call, code), depth)
}

func (a *analyzer) addMatch(d Denial) {
	d.Segment = clip(d.Segment)
	key := "match\x00" + d.Pattern + "\x00" + d.Rule + "\x00" + d.Verb + "\x00" + d.Segment
	if a.seen[key] {
		return
	}
	a.seen[key] = true
	a.analysis.Matches = append(a.analysis.Matches, d)
}

func (a *analyzer) addUncertain(d Denial) {
	d.Segment = clip(d.Segment)
	key := "uncertain\x00" + d.Rule + "\x00" + d.Segment
	if a.seen[key] {
		return
	}
	a.seen[key] = true
	a.analysis.Uncertain = append(a.analysis.Uncertain, d)
}

func (a *analyzer) addCommand(words []string, segment string) {
	segment = clip(segment)
	key := "command\x00" + strings.Join(words, "\x00") + "\x00" + segment
	if a.seen[key] {
		return
	}
	a.seen[key] = true
	a.analysis.Commands = append(a.analysis.Commands, Command{
		Words:   append([]string(nil), words...),
		Segment: segment,
	})
}

func sourceSlice(node syntax.Node, code string) string {
	lo, hi := int(node.Pos().Offset()), int(node.End().Offset())
	if lo < 0 {
		lo = 0
	}
	if hi < lo {
		hi = lo
	}
	if lo > len(code) {
		lo = len(code)
	}
	if hi > len(code) {
		hi = len(code)
	}
	return code[lo:hi]
}

// literalWord decodes only words whose runtime value is fixed by the syntax
// tree. Word.Lit is intentionally narrower: it rejects quoted literals, which
// are common in shell command lines and safe to decode here.
func literalWord(word *syntax.Word) (string, bool) {
	if word == nil || len(word.Parts) == 0 {
		return "", false
	}
	return literalParts(word.Parts)
}

func literalParts(parts []syntax.WordPart) (string, bool) {
	return literalPartsContext(parts, false)
}

func literalPartsContext(parts []syntax.WordPart, doubleQuoted bool) (string, bool) {
	var b strings.Builder
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(unescapeLit(p.Value, doubleQuoted))
		case *syntax.SglQuoted:
			if p.Dollar {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			if p.Dollar {
				return "", false
			}
			value, ok := literalPartsContext(p.Parts, true)
			if !ok {
				return "", false
			}
			b.WriteString(value)
		default:
			return "", false
		}
	}
	return b.String(), true
}

// unescapeLit resolves the backslash forms mvdan preserves in Lit.Value.
// Outside double quotes a backslash quotes any following character; inside
// them it is special only before $, a backtick, a double quote, a backslash,
// or a newline.
func unescapeLit(value string, doubleQuoted bool) string {
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] != '\\' || i+1 >= len(value) {
			b.WriteByte(value[i])
			continue
		}
		next := value[i+1]
		if next == '\n' {
			i++
			continue
		}
		if !doubleQuoted || next == '$' || next == '`' || next == '"' || next == '\\' {
			b.WriteByte(next)
			i++
			continue
		}
		b.WriteByte('\\')
	}
	return b.String()
}

func literalWords(words []*syntax.Word) ([]string, bool) {
	out := make([]string, 0, len(words))
	for _, word := range words {
		value, ok := literalWord(word)
		if !ok {
			return nil, false
		}
		out = append(out, value)
	}
	return out, true
}
