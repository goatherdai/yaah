// Package commandgate classifies shell command lines with a real shell AST.
// It is a leaf package: the tool surface and the agent authorization layer can
// share it without importing one another.
package commandgate

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Verdict is the command gate's three-way decision. Ask means the line could
// not be classified confidently; it must never silently become an allow.
type Verdict uint8

const (
	Allow Verdict = iota
	Ask
	Deny
)

// Denial explains a deny match or an uncertainty. Pattern is set for a
// deny-list match, Rule for a structural rule or an uncertain construct, Verb
// for the executing word when known, and Segment for bounded display text.
type Denial struct {
	Pattern string
	Rule    string
	Verb    string
	Segment string
}

// String renders the diagnostic shared by the tool and authorization layers.
func (d Denial) String() string {
	var b strings.Builder
	if d.Pattern != "" {
		fmt.Fprintf(&b, "pattern %q", d.Pattern)
	}
	if d.Rule != "" {
		if b.Len() > 0 {
			b.WriteString(", ")
		}
		b.WriteString(d.Rule)
	}
	if b.Len() == 0 {
		b.WriteString("deny-list match")
	}
	if d.Verb != "" {
		fmt.Fprintf(&b, " on verb %q", d.Verb)
	}
	if d.Segment != "" {
		fmt.Fprintf(&b, " in segment %q", d.Segment)
	}
	return b.String()
}

// Command is one literal command word sequence visited by the analyzer. Wrapper
// frames and the normalized commands they recurse into are separate entries, so
// a caller can apply verb-specific data rules to the command that actually runs.
type Command struct {
	Words   []string
	Segment string
}

// Analysis is the AST-only result. Matches are confident deny-list matches;
// Uncertain lists constructs whose runtime meaning cannot be proven from the
// literal syntax tree. Commands records the literal word sequences for shared
// verb-specific assessment. Deny matches win over uncertainty when a caller
// folds the two into a verdict.
type Analysis struct {
	Matches   []Denial
	Uncertain []Denial
	Commands  []Command
}

// Verdict folds the analysis into the fail-safe three-way decision.
func (a Analysis) Verdict() Verdict {
	if len(a.Matches) > 0 {
		return Deny
	}
	if len(a.Uncertain) > 0 {
		return Ask
	}
	return Allow
}

// PreferredMatch returns the most specific match, so an overlapping general
// pattern cannot hide a narrower rule such as chmod -r 777 / behind chmod 777 /.
func (a Analysis) PreferredMatch() (Denial, bool) {
	if len(a.Matches) == 0 {
		return Denial{}, false
	}
	best := 0
	bestScore := len(strings.Fields(a.Matches[0].Pattern))*1000 + len(a.Matches[0].Pattern)
	for i := 1; i < len(a.Matches); i++ {
		score := len(strings.Fields(a.Matches[i].Pattern))*1000 + len(a.Matches[i].Pattern)
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	return a.Matches[best], true
}

// Assessment is the decision consumed by tools and authorization. HumanOnly
// is set for every ask produced by this package: uncertainty means a deny rule
// may match, so saved allows and future auto-approval modes must not bypass the
// human prompt. Tools also set it when consent must include state absent from
// the raw call, such as a background process's stored restart command.
type Assessment struct {
	Verdict   Verdict
	Denial    Denial
	HumanOnly bool
	// ConsentArgs is an optional display-only payload for an approval prompt.
	// It is used when the raw call arguments do not contain the command that
	// will execute (background_process restart). It is never grant identity:
	// grants always cover the original raw tool arguments.
	ConsentArgs string
}

// DenyPatterns returns the coarse deny-list in a copy owned by the caller.
// Matching is case-insensitive; entries therefore remain lower case.
func DenyPatterns() []string {
	return append([]string(nil), dangerousPatterns...)
}

// PowerVerb reports whether pattern names a powered-down system rather than a
// multi-word destructive form.
func PowerVerb(pattern string) bool { return powerVerbs[pattern] }

var dangerousPatterns = []string{
	"rm -rf /", "rm -rf ~", "rm -rf .",
	"shutdown", "reboot", "halt",
	"mkfs", "mkswap",
	"dd if=", ":(){ :|:& };:",
	"chmod 777 /", "chmod -r 777 /", "chown -r",
	"remove-item -recurse -force c:\\",
	"format-volume", "stop-computer", "restart-computer",
	"clear-disk", "initialize-disk",
}

var powerVerbs = map[string]bool{"shutdown": true, "reboot": true, "halt": true}

// Analyze parses cmd as Bash and walks every simple command, including nested
// substitutions and literal wrapper code. Parse success alone is not treated
// as confidence: runtime expansions, opaque interpreters, and recursion caps
// are reported as uncertainty.
func Analyze(cmd string) Analysis {
	a := analyzer{seen: make(map[string]bool)}
	a.parse(cmd, 0)
	return a.analysis
}

func clip(segment string) string {
	segment = strings.TrimSpace(segment)
	if utf8.RuneCountInString(segment) <= 80 {
		return segment
	}
	runes := []rune(segment)
	return string(runes[:77]) + "..."
}
