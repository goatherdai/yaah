// Package jsonobject owns "read the JSON payload out of model text" for yaah.
// The bounded 128-attempt scan used to be copied byte for byte into the
// workflow engine (exec's settle values, node verdicts and fan-out objects,
// ir's template walk) and the headless supervision decider; supervision must
// not import the workflow engine, so a leaf package is the one place the scan
// can live. A model that wraps its JSON in prose or a code fence is the common
// case the scan exists for, and text with no object at all is a refusal, not
// a payload — the caller owns that wording.
//
// Two readers live here because there are two questions. FirstObject answers
// "the first complete JSON object in this text", a primitive. Payload answers
// "which object is the payload the producer delivered", the question every
// engine consumer actually asks, and it is the one callers should reach for
// when the text came from a delegate (yaah-kjjq).
package jsonobject

import (
	"encoding/json"
	"strings"
)

// FirstObject returns the first complete JSON object in s, or false when there
// is none. The scan is bounded (first 128 '{' positions) so a large malformed
// text cannot make it quadratic.
//
// Empty objects count: `{}` is a complete JSON object and a Go composite
// literal `Theme{}` in a report's prose is therefore indistinguishable from one
// to this scan. That is why a caller reading a DELIVERED result wants Payload
// rather than this primitive.
func FirstObject(s string) (map[string]any, bool) {
	attempts := 0
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		if attempts++; attempts > 128 {
			return nil, false
		}
		dec := json.NewDecoder(strings.NewReader(s[i:]))
		var m map[string]any
		if err := dec.Decode(&m); err == nil {
			return m, true
		}
	}
	return nil, false
}

// Payload returns the JSON object a delivered result text carries: the object
// inside a ```json fence when the text has one, else the first decodable object
// anywhere in the text (FirstObject).
//
// A report is not one object. The first decodable object in a real report is
// usually not the payload: prose about Go holds brace pairs, and `Theme{}` is a
// complete, empty JSON object, so a reader that takes "the first object" out of
// the prose of a code review gets `{}` and a field read on it fails with "value
// has no field …" (yaah-kjjq: a report-lane reviewer's verdict was unreachable
// because the reviewer wrote `fmt.Errorf` beside a `Theme{}` literal). Nothing
// about the text marks which object matters, except the fence: the delivered
// payload is the block the producer tagged ```json.
//
// The rules, in order:
//
//   - a fence is ``` or ~~~ (CommonMark), indented at most three spaces, with
//     the info string `json` (case-insensitive, matched on the first
//     whitespace-delimited token so `json title=x` still counts);
//   - the first json-tagged block whose content holds a decodable, non-empty
//     object wins, so a report that shows a decodable schema example in a json
//     block before its payload reads the example, not the payload; an empty
//     `{}` example is skipped so it cannot shadow a later real payload;
//   - an unterminated fence runs to the end of the text, as CommonMark says;
//   - a block tagged anything else — ```escalation, ```diff, an untagged
//     ``` — is not a candidate. A fence with no info string names no language,
//     and a Go snippet in one is as decodable as `Theme{}` is;
//   - with no usable json block, the whole text is scanned as before, so
//     prose-wrapped payloads keep working exactly as they did.
//
// The scan is a declaration, not a heuristic about content: it never inspects
// the object's field names or values — only whether the object is non-empty —
// so it reads any structured payload (a verdict, a brief, a failure list) the
// same way.
func Payload(s string) (map[string]any, bool) {
	for _, block := range jsonBlocks(s) {
		if obj, ok := FirstObject(block); ok && len(obj) != 0 {
			return obj, true
		}
	}
	return FirstObject(s)
}

// jsonBlocks lists the content of every fenced code block tagged json, in
// document order. Fence lines are consumed as they are found, so a ```json
// inside another fence's content is content, not a new block.
func jsonBlocks(s string) []string {
	var out []string
	lines := strings.Split(s, "\n")
	for i := 0; i < len(lines); i++ {
		char, width, info, ok := fenceOpening(lines[i])
		if !ok {
			continue
		}
		// An unterminated fence runs to the end of the text (CommonMark), so a
		// report cut off mid-block still yields the payload it had written.
		end := len(lines)
		for j := i + 1; j < len(lines); j++ {
			if fenceClosing(lines[j], char, width) {
				end = j
				break
			}
		}
		if strings.EqualFold(info, "json") {
			out = append(out, strings.Join(lines[i+1:end], "\n"))
		}
		i = end
	}
	return out
}

// fenceOpening reports whether one line opens a fenced code block: at most
// three spaces of indent, then a run of at least three backticks or tildes,
// then an optional info string. A backtick fence's info string may not contain
// a backtick (CommonMark), which is what keeps ``` `x` ``` from reading as a
// fence.
func fenceOpening(line string) (char byte, width int, info string, ok bool) {
	body := strings.TrimLeft(line, " ")
	if len(line)-len(body) > 3 || len(body) < 3 {
		return 0, 0, "", false
	}
	if body[0] != '`' && body[0] != '~' {
		return 0, 0, "", false
	}
	c := body[0]
	n := 0
	for n < len(body) && body[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	info = strings.TrimSpace(body[n:])
	if c == '`' && strings.ContainsRune(info, '`') {
		return 0, 0, "", false
	}
	if fields := strings.Fields(info); len(fields) > 0 {
		info = fields[0]
	}
	return c, n, info, true
}

// fenceClosing reports whether one line closes a fence opened with char,width:
// at most three spaces of indent, then a run of the same fence character at
// least as long as the opening run and nothing else on the line. That is what
// stops a ```js snippet inside a ```` fence from closing it.
func fenceClosing(line string, char byte, width int) bool {
	body := strings.TrimRight(line, " \t\r")
	trimmed := strings.TrimLeft(body, " ")
	if len(body)-len(trimmed) > 3 {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == char {
		n++
	}
	return n >= width && n == len(trimmed)
}
