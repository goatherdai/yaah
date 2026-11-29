package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/goatherdai/yaah/internal/prompts"
)

// editEntry is a single edit operation within a multi-edit call.
type editEntry struct {
	OldString string `json:"oldString"`
	NewString string `json:"newString"`
}

// errEditDecided is the sentinel the edit closures hand back to withFileWrite
// once the edit logic has reached its own verdict — new content, or a refusal
// stashed in the captured decision variable. The guard then performs no write
// and wraps this sentinel with the display path; the caller discards that
// wrap and returns the stashed verdict verbatim, so every tool-authored
// message keeps its exact pre-guard wording (the "edit: " prefixes, the
// multi-edit failure lines).
var errEditDecided = errors.New("edit decided")

// currentEditBytes turns the write guard's snapshot into the bytes the edit
// logic reads. cur is nil only when the path did not exist at the guard's
// Lstat; a missing file must keep failing exactly the way the tool's own
// read failed it — "edit: " around the workspace read error, fs.ErrNotExist
// intact — rather than as a misleading "oldString not found", so the error
// is re-read through the workspace. A file that appeared in between simply
// reads as it now is; the guard's compare-and-swap still refuses to write
// against it.
func currentEditBytes(ctx context.Context, ws Workspace, filePath string, cur []byte) ([]byte, error) {
	if cur != nil {
		return cur, nil
	}
	data, err := ws.ReadFile(ctx, filePath)
	if err != nil {
		return nil, fmt.Errorf("edit: %w", err)
	}
	return data, nil
}

// EditTool performs exact string replacements in a file, with fuzzy fallback
// when exact match fails. Supports multi-edit via an edits[] array.
type EditTool struct {
	PV *PathValidator
	WS Workspace
}

// selfGuardsPath marks edit as taking the per-path write guard inside its own
// Execute (fileguard.go), so the RecordingTool wrapper does not hold the same
// non-reentrant lock across it.
func (*EditTool) selfGuardsPath() {}

var (
	_ PathValidatorSetter = (*EditTool)(nil)
	_ WorkspaceSetter     = (*EditTool)(nil)
)

func (t *EditTool) SetPathValidator(pv *PathValidator) { t.PV = pv }
func (t *EditTool) SetWorkspace(ws Workspace)          { t.WS = ws }

func (t *EditTool) Name() string        { return "edit" }
func (t *EditTool) Description() string { return prompts.ToolDescription("edit") }

func (t *EditTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"filePath": {"type": "string", "description": "The absolute path to the file to edit"},
			"oldString": {"type": "string", "description": "The text to replace"},
			"newString": {"type": "string", "description": "The text to replace with (must differ from oldString)"},
			"replaceAll": {"type": "boolean", "description": "Replace all occurrences (default false)"},
			"edits": {"type": "array", "description": "Array of {oldString, newString} for batch edits", "items": {"type": "object", "properties": {"oldString": {"type": "string"}, "newString": {"type": "string"}}, "required": ["oldString", "newString"]}}
		},
		"required": ["filePath"]
	}`)
}

func (t *EditTool) IsDangerous(argsJSON string) bool { return true }

// normalizeEditArgs wraps a single edit object supplied as edits into the
// documented one-element edits[] array. A one-edit batch is the natural shape
// for a model to emit, and the tool already accepts that batch; rejecting only
// the missing brackets turns a harmless shape difference into a wasted turn.
// Every other value is left for StrictToolArgs to validate as usual.
func normalizeEditArgs(args string) string {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(args), &raw); err != nil {
		return args
	}
	edits, ok := raw["edits"]
	if !ok {
		return args
	}
	edits = json.RawMessage(strings.TrimSpace(string(edits)))
	if len(edits) == 0 || edits[0] != '{' {
		return args
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(edits, &probe); err != nil {
		return args
	}
	raw["edits"] = json.RawMessage("[" + string(edits) + "]")
	out, err := json.Marshal(raw)
	if err != nil {
		return args
	}
	return string(out)
}

func (t *EditTool) Execute(ctx context.Context, args string) (string, error) {
	args = normalizeEditArgs(args)
	var params struct {
		FilePath   string      `json:"filePath"`
		OldString  string      `json:"oldString"`
		NewString  string      `json:"newString"`
		ReplaceAll bool        `json:"replaceAll"`
		Edits      []editEntry `json:"edits"`
	}
	if err := StrictToolArgs("edit", t.Schema(), args, &params); err != nil {
		return "", err
	}
	// Presence matters, not the value: oldString:"" alongside edits[] is
	// still an ambiguous call, and letting edits[] win silently is exactly
	// what this guard exists to stop. Keep the raw keys around so a supplied
	// but undecodable edits[] can name its own problem instead of claiming
	// nothing was supplied at all.
	var present map[string]json.RawMessage
	_ = json.Unmarshal([]byte(args), &present)
	if len(params.Edits) > 0 {
		if _, ok := present["oldString"]; ok {
			return "", fmt.Errorf("edit: provide either oldString/newString or edits[], not both — edits[] wins silently otherwise")
		}
	}
	if params.FilePath == "" {
		return "", fmt.Errorf("edit: filePath is required")
	}
	ws := workspaceOf(t.WS, t.PV)
	resolved, err := ws.ResolveWritePath(params.FilePath)
	if err != nil {
		return "", err
	}
	params.FilePath = resolved

	if len(params.Edits) > 0 {
		return t.executeMultiEdit(ctx, ws, params.FilePath, params.Edits)
	}

	if params.OldString == "" {
		if _, ok := present["edits"]; ok {
			return "", fmt.Errorf("edit: edits was supplied but decoded to zero edits; expected a JSON array of {oldString, newString} objects (a one-element array is fine), or use top-level oldString/newString")
		}
		return "", fmt.Errorf("edit: oldString or edits[] is required")
	}
	if params.OldString == params.NewString {
		return "", fmt.Errorf("edit: oldString and newString must differ")
	}

	return t.executeSingleEdit(ctx, ws, params.FilePath, params.OldString, params.NewString, params.ReplaceAll)
}

func (t *EditTool) executeSingleEdit(ctx context.Context, ws Workspace, filePath, oldStr, newStr string, replaceAll bool) (string, error) {
	// The whole read → match → replace → write sequence runs inside the
	// per-path write guard: the guard's snapshot is the read the tool used to
	// perform itself, and the guard performs the write, so two edits racing
	// in one tool batch can no longer interleave read-modify-write cycles
	// and silently discard the loser's result.
	var result string
	var decision error
	receipt, err := withFileWrite(ctx, ws, filePath, func(cur []byte, _ fs.FileMode) ([]byte, error) {
		data, rerr := currentEditBytes(ctx, ws, filePath, cur)
		if rerr != nil {
			decision = rerr
			return nil, errEditDecided
		}

		crlf := strings.Contains(string(data), "\r\n")
		content := strings.ReplaceAll(string(data), "\r\n", "\n")
		oldStr = strings.ReplaceAll(oldStr, "\r\n", "\n")
		newStr = strings.ReplaceAll(newStr, "\r\n", "\n")

		origLines := countLines(content)

		matched, count, usedFuzzy, decoded := matchEdit(content, oldStr)
		if count == 0 {
			hint := ""
			if d, ok := decodeLiteralEscapes(oldStr); ok && d != oldStr {
				hint = " (also tried decoding literal escape sequences in oldString)"
			}
			decision = fmt.Errorf("edit: oldString not found in %s%s", filePath, hint)
			return nil, errEditDecided
		}

		// newString is never decoded. When oldString had to be decoded, the model
		// may well have double-escaped the replacement too — but it may equally
		// have sent a literal backslash that is meant to survive (a Windows path, a
		// regex, source containing "\n"), and decoding would silently corrupt it.
		// Write it verbatim and say so, so the caller can re-issue if needed.
		newHasEscapes := false
		if decoded {
			if _, ok := decodeLiteralEscapes(newStr); ok {
				newHasEscapes = true
			}
		}

		// Fuzzy matching picks a candidate by similarity; the mapped-back
		// string is what would actually be replaced. When several candidates
		// exist, tryFuzzyMatch returns the original oldStr as a sentinel even
		// though it may never occur verbatim — the count refresh below turns
		// that into the zero case, and the generic uniqueness check
		// (count > 1) is the real guard against editing the wrong spot.
		if usedFuzzy {
			count = strings.Count(content, matched)
			if count == 0 {
				decision = fmt.Errorf("edit: fuzzy match found normalized candidates but none match the file verbatim; provide more context or exact text (oldString: %q)", oldStr)
				return nil, errEditDecided
			}
		}

		if !replaceAll {
			if count > 1 {
				decision = fmt.Errorf("edit: found %d matches for oldString in %s; use replaceAll or provide more context", count, filePath)
				return nil, errEditDecided
			}
			content = strings.Replace(content, matched, newStr, 1)
		} else {
			content = strings.ReplaceAll(content, matched, newStr)
		}

		if crlf {
			content = strings.ReplaceAll(content, "\n", "\r\n")
		}

		replaced := count
		if !replaceAll {
			replaced = 1
		}
		newLines := countLines(content)
		msg := formatEditResult(filePath, replaced, origLines, newLines)
		msg += decodeNote(decoded, newHasEscapes)
		result = msg
		return []byte(content), nil
	})
	if decision != nil {
		return "", decision
	}
	if err != nil {
		return "", fmt.Errorf("edit: %w", err)
	}
	return appendEditReceipt(result, receipt), nil
}

func (t *EditTool) executeMultiEdit(ctx context.Context, ws Workspace, filePath string, edits []editEntry) (string, error) {
	// Same guard shape as executeSingleEdit: one critical section around the
	// whole read → apply → write sequence, so a single edit and a multi-edit
	// racing on the same file in one batch serialize instead of clobbering.
	var result string
	var decision error
	receipt, err := withFileWrite(ctx, ws, filePath, func(cur []byte, _ fs.FileMode) ([]byte, error) {
		data, rerr := currentEditBytes(ctx, ws, filePath, cur)
		if rerr != nil {
			decision = rerr
			return nil, errEditDecided
		}

		crlf := strings.Contains(string(data), "\r\n")
		content := strings.ReplaceAll(string(data), "\r\n", "\n")
		for i := range edits {
			edits[i].OldString = strings.ReplaceAll(edits[i].OldString, "\r\n", "\n")
			edits[i].NewString = strings.ReplaceAll(edits[i].NewString, "\r\n", "\n")
		}

		origLines := countLines(content)
		totalReplaced := 0
		decodedAny := false
		newHasEscapes := false
		var failures []string

		for i, e := range edits {
			if e.OldString == e.NewString {
				failures = append(failures, fmt.Sprintf("edit #%d: oldString and newString must differ", i))
				continue
			}

			matched, count, usedFuzzy, decoded := matchEdit(content, e.OldString)
			if count == 0 {
				failures = append(failures, fmt.Sprintf("edit #%d: oldString not found", i))
				continue
			}
			// If fuzzy matching was used, verify the mapped-back match actually
			// exists in the original content the expected number of times.
			if usedFuzzy {
				actualCount := strings.Count(content, matched)
				if actualCount == 0 {
					failures = append(failures, fmt.Sprintf("edit #%d: fuzzy match found candidate but it does not exist in original file", i))
					continue
				}
				if actualCount > 1 {
					failures = append(failures, fmt.Sprintf("edit #%d: fuzzy match produced %d matches — use more context for disambiguation", i, actualCount))
					continue
				}
				count = actualCount
			}

			if count > 1 {
				failures = append(failures, fmt.Sprintf("edit #%d: found %d matches — use more context for disambiguation", i, count))
				continue
			}

			content = strings.Replace(content, matched, e.NewString, 1)
			totalReplaced++
			if decoded {
				// Only an applied edit whose match needed decoding is worth noting;
				// an entry that failed verification never reaches this point.
				decodedAny = true
				if _, ok := decodeLiteralEscapes(e.NewString); ok {
					newHasEscapes = true
				}
			}
		}

		if totalReplaced == 0 && len(failures) > 0 {
			decision = fmt.Errorf("edit: all %d edits failed:\n%s", len(edits), strings.Join(failures, "\n"))
			return nil, errEditDecided
		}

		if crlf {
			content = strings.ReplaceAll(content, "\n", "\r\n")
		}

		newLines := countLines(content)
		msg := formatEditResult(filePath, totalReplaced, origLines, newLines)
		msg += decodeNote(decodedAny, newHasEscapes)
		if len(failures) > 0 {
			msg += fmt.Sprintf("\n%d edit(s) failed:\n%s", len(failures), strings.Join(failures, "\n"))
		}
		result = msg
		return []byte(content), nil
	})
	if decision != nil {
		return "", decision
	}
	if err != nil {
		return "", fmt.Errorf("edit: %w", err)
	}
	return appendEditReceipt(result, receipt), nil
}

// appendEditReceipt closes a successful edit result with the write guard's
// receipt as its final line: the path, the byte delta, and the post-write
// digest. That line is what makes a lost update legible in the result
// itself — "375 -> 383" immediately after "375 -> 396" is visibly
// impossible, where a bare "edited" is not. Trailing newlines on the
// message are collapsed so the receipt is always the last line, separated
// by exactly one newline: never glued to the message, never floated by a
// blank line, never duplicated.
func appendEditReceipt(msg string, r FileWriteReceipt) string {
	return strings.TrimRight(msg, "\n") + "\n" + r.String()
}

// matchEdit locates oldStr in content, preferring an exact match, then the
// fuzzy fallbacks, and finally an interpretation where literal escape
// sequences (\u00e9, \n, \t) are decoded into the characters they stand for.
//
// The last step exists because a model sometimes double-escapes a tool
// argument: it sends "\\u00e9" meaning "é", and the JSON layer faithfully
// delivers the six literal characters. Decoding only runs when nothing else
// matched, and callers report it in the result, so it cannot silently rewrite a
// file that already contains the literal escape text.
func matchEdit(content, oldStr string) (matched string, count int, usedFuzzy, decoded bool) {
	if c := strings.Count(content, oldStr); c > 0 {
		return oldStr, c, false, false
	}
	if m, c := tryFuzzyMatch(content, oldStr); c > 0 {
		return m, c, true, false
	}
	if d, ok := decodeLiteralEscapes(oldStr); ok {
		// The file content was normalized to LF before matching; a decoded
		// "\r\n" must be normalized the same way or it can never match a CRLF
		// file (and would reinstate CR into an LF buffer if it did).
		d = strings.ReplaceAll(d, "\r\n", "\n")
		if c := strings.Count(content, d); c > 0 {
			return d, c, false, true
		}
		if m, c := tryFuzzyMatch(content, d); c > 0 {
			return m, c, true, true
		}
	}
	return oldStr, 0, false, false
}

// decodeNote describes any escape interpretation applied to an edit. It is
// appended to the success message so a model that double-escaped its arguments
// can see what happened without re-reading the file.
func decodeNote(decodedOld, escapedNew bool) string {
	var b strings.Builder
	if decodedOld {
		b.WriteString("\nnote: oldString contained literal escape sequences (e.g. \\u00e9); they were decoded to match the file")
	}
	if escapedNew {
		b.WriteString("\nnote: newString contains literal escape sequences and was written verbatim")
	}
	return b.String()
}

// decodeLiteralEscapes interprets JSON-style backslash escapes the way a JSON
// string decoder would, returning the decoded text and whether anything
// changed. Unknown or malformed escapes are preserved verbatim. Surrogate
// pairs are combined; an unpaired surrogate is left alone rather than turned
// into U+FFFD, because that would corrupt the text instead of matching it.
func decodeLiteralEscapes(s string) (string, bool) {
	if !strings.Contains(s, `\`) {
		return s, false
	}
	var b strings.Builder
	b.Grow(len(s))
	changed := false

	for i := 0; i < len(s); {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			i++
			continue
		}
		switch s[i+1] {
		case 'n':
			b.WriteByte('\n')
			i += 2
			changed = true
		case 't':
			b.WriteByte('\t')
			i += 2
			changed = true
		case 'r':
			b.WriteByte('\r')
			i += 2
			changed = true
		case 'b':
			b.WriteByte('\b')
			i += 2
			changed = true
		case 'f':
			b.WriteByte('\f')
			i += 2
			changed = true
		case '"':
			b.WriteByte('"')
			i += 2
			changed = true
		case '/':
			b.WriteByte('/')
			i += 2
			changed = true
		case '\\':
			b.WriteByte('\\')
			i += 2
			changed = true
		case 'u', 'U':
			n := 4
			if s[i+1] == 'U' {
				n = 8
			}
			v, ok := parseHexEscape(s, i+2, n)
			if !ok || v > utf8.MaxRune {
				// Malformed, or a code point Unicode cannot encode. Preserve the
				// escape verbatim: WriteRune would emit U+FFFD and corrupt the
				// text instead of leaving the source visible.
				b.WriteByte(s[i])
				i++
				continue
			}
			r := rune(v)
			if utf16.IsSurrogate(r) {
				// A high surrogate followed by a \uXXXX low surrogate is one
				// code point. Anything else is left as literal text rather than
				// written as U+FFFD.
				lowPos := i + 2 + n
				var low uint64
				ok := false
				if lowPos+1 < len(s) && s[lowPos] == '\\' && s[lowPos+1] == 'u' {
					low, ok = parseHexEscape(s, lowPos+2, 4)
				}
				if !ok || r < 0xD800 || r > 0xDBFF || rune(low) < 0xDC00 || rune(low) > 0xDFFF {
					b.WriteByte(s[i])
					i++
					continue
				}
				b.WriteRune(utf16.DecodeRune(r, rune(low)))
				i = lowPos + 6
				changed = true
				continue
			}
			b.WriteRune(r)
			i += 2 + n
			changed = true
		default:
			b.WriteByte(s[i]) // unknown escape: keep it as written
			i++
		}
	}
	if !changed {
		return s, false
	}
	return b.String(), true
}

// parseHexEscape parses n hex digits at s[pos:], reporting whether they are
// present and valid.
func parseHexEscape(s string, pos, n int) (uint64, bool) {
	if pos < 0 || pos+n > len(s) {
		return 0, false
	}
	v, err := strconv.ParseUint(s[pos:pos+n], 16, 32)
	if err != nil {
		return 0, false
	}
	return v, true
}

// tryFuzzyMatch attempts progressively looser matching strategies when exact
// match fails. Returns the matched string and count.
func tryFuzzyMatch(content, oldStr string) (string, int) {
	strategies := []struct {
		name string
		fn   func(string) string
	}{
		{"trailing-ws-stripped", func(s string) string {
			lines := strings.Split(s, "\n")
			for i, l := range lines {
				lines[i] = strings.TrimRight(l, " \t")
			}
			return strings.Join(lines, "\n")
		}},
		{"smart-quote-normalized", func(s string) string {
			r := strings.NewReplacer(
				"\u201c", `"`, "\u201d", `"`,
				"\u2018", "'", "\u2019", "'",
				"\u00ab", `"`, "\u00bb", `"`,
				"\u201e", `"`, "\u201a", "'",
				"\u2039", "'", "\u203a", "'",
			)
			return r.Replace(s)
		}},
		{"dash-normalized", func(s string) string {
			r := strings.NewReplacer(
				"\u2013", "-", "\u2014", "--",
				"\u2015", "--", "\u2212", "-",
				"\u2010", "-", "\u2011", "-",
				"\u2012", "-",
			)
			return r.Replace(s)
		}},
		{"whitespace-collapsed", func(s string) string {
			lines := strings.Split(s, "\n")
			for i, l := range lines {
				var collapsed strings.Builder
				inSpace := false
				for _, r := range l {
					if r == ' ' || r == '\t' {
						if !inSpace {
							collapsed.WriteByte(' ')
							inSpace = true
						}
					} else {
						collapsed.WriteRune(r)
						inSpace = false
					}
				}
				lines[i] = strings.TrimSpace(collapsed.String())
			}
			return strings.Join(lines, "\n")
		}},
		{"leading-whitespace-normalized", func(s string) string {
			lines := strings.Split(s, "\n")
			for i, l := range lines {
				lines[i] = normalizeLeadingWS(l)
			}
			return strings.Join(lines, "\n")
		}},
	}

	for _, st := range strategies {
		normalizedContent := st.fn(content)
		normalizedOld := st.fn(oldStr)
		pos := strings.Index(normalizedContent, normalizedOld)
		if pos < 0 {
			continue
		}
		count := strings.Count(normalizedContent, normalizedOld)
		if count > 1 {
			return oldStr, count
		}

		start := contentBytePos(content, st.fn, pos)
		end := start
		for end <= len(content) {
			if st.fn(content[start:end]) == normalizedOld {
				return content[start:end], 1
			}
			end++
			if end-start > len(oldStr)*3 {
				break
			}
		}
	}
	return oldStr, 0
}

// normalizeLeadingWS converts leading whitespace on each line to a canonical
// space-based form. Tabs are replaced with spaces at tabstop=4 and trailing
// whitespace within the leading prefix is trimmed. This allows fuzzy matching
// when the model provides indentation in spaces but the file uses tabs
// (or vice versa).
func normalizeLeadingWS(line string) string {
	if line == "" {
		return line
	}
	bodyStart := 0
	for bodyStart < len(line) && (line[bodyStart] == ' ' || line[bodyStart] == '\t') {
		bodyStart++
	}
	if bodyStart == 0 {
		return line
	}
	leading := line[:bodyStart]
	rest := line[bodyStart:]

	// Convert tabs to 4-space equivalent, strip trailing spaces from prefix.
	normalized := strings.ReplaceAll(leading, "\t", "    ")
	normalized = strings.TrimRight(normalized, " ")
	if normalized == "" {
		return rest
	}
	return normalized + rest
}

// contentBytePos returns the byte position in the original content
// corresponding to the given normalized position, using the provided
// normalizing function. Uses binary search since len(fn(content[:i]))
// is monotonically non-decreasing.
func contentBytePos(content string, fn func(string) string, normPos int) int {
	lo, hi := 0, len(content)
	for lo < hi {
		mid := (lo + hi) / 2
		if len(fn(content[:mid])) >= normPos {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo
}

// countLines returns the number of lines in a string.
func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// formatEditResult formats the result of an edit operation with diff info.
func formatEditResult(filePath string, replaced int, origLines, newLines int) string {
	if origLines != newLines {
		delta := newLines - origLines
		verb := "added"
		if delta < 0 {
			verb = "removed"
			delta = -delta
		}
		return fmt.Sprintf("Replaced %d occurrence(s) in %s (%d → %d lines, %s %d)",
			replaced, filePath, origLines, newLines, verb, delta)
	}
	return fmt.Sprintf("Replaced %d occurrence(s) in %s (%d lines)",
		replaced, filePath, origLines)
}
