package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditTool_singleReplace(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("hello world\nfoo bar\n"), 0o644)

	et := &EditTool{}
	args, _ := json.Marshal(map[string]any{
		"filePath":  path,
		"oldString": "hello",
		"newString": "goodbye",
	})
	_, err := et.Execute(context.Background(), string(args))
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	data, _ := os.ReadFile(path)
	if !contains(string(data), "goodbye") {
		t.Errorf("expected 'goodbye' in file, got %q", string(data))
	}
}

func TestEditTool_replaceAll(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("cat cat cat\n"), 0o644)

	et := &EditTool{}
	args, _ := json.Marshal(map[string]any{
		"filePath":   path,
		"oldString":  "cat",
		"newString":  "dog",
		"replaceAll": true,
	})
	_, err := et.Execute(context.Background(), string(args))
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	data, _ := os.ReadFile(path)
	if string(data) != "dog dog dog\n" {
		t.Errorf("expected 'dog dog dog\\n', got %q", string(data))
	}
}

func TestEditTool_errorsOnMultipleMatchesWithoutReplaceAll(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("cat cat cat\n"), 0o644)

	et := &EditTool{}
	args, _ := json.Marshal(map[string]any{
		"filePath":  path,
		"oldString": "cat",
		"newString": "dog",
	})
	_, err := et.Execute(context.Background(), string(args))
	if err == nil {
		t.Fatal("expected error for multiple matches without replaceAll")
	}
}

func TestEditTool_errorsWhenOldStringNotFound(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("hello world\n"), 0o644)

	et := &EditTool{}
	args, _ := json.Marshal(map[string]any{
		"filePath":  path,
		"oldString": "nonexistent",
		"newString": "replacement",
	})
	_, err := et.Execute(context.Background(), string(args))
	if err == nil {
		t.Fatal("expected error when oldString not found")
	}
}

func TestEditTool_multiEdit(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("alpha\nbeta\ngamma\n"), 0o644)

	et := &EditTool{}
	args, _ := json.Marshal(map[string]any{
		"filePath": path,
		"edits": []map[string]string{
			{"oldString": "alpha", "newString": "ALPHA"},
			{"oldString": "beta", "newString": "BETA"},
		},
	})
	_, err := et.Execute(context.Background(), string(args))
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	data, _ := os.ReadFile(path)
	if !contains(string(data), "ALPHA") || !contains(string(data), "BETA") {
		t.Errorf("expected ALPHA and BETA in file, got %q", string(data))
	}
}

func TestEditTool_singleEntryEditsArray(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("alpha\nbeta\n"), 0o644)

	et := &EditTool{}
	args, _ := json.Marshal(map[string]any{
		"filePath": path,
		"edits": []map[string]string{
			{"oldString": "alpha", "newString": "ALPHA"},
		},
	})
	if _, err := et.Execute(context.Background(), string(args)); err != nil {
		t.Fatalf("Execute() with a one-element edits[] error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !contains(string(data), "ALPHA") {
		t.Errorf("expected ALPHA in file, got %q", string(data))
	}
}

func TestEditTool_suppliedButEmptyEditsNamesTheProblem(t *testing.T) {
	et := &EditTool{}
	_, err := et.Execute(context.Background(), `{"filePath":"x.go","edits":[]}`)
	if err == nil {
		t.Fatal("expected an error for an empty edits[]")
	}
	if !strings.Contains(err.Error(), "decoded to zero edits") {
		t.Errorf("error = %q, want it to name the supplied-but-empty edits[]", err)
	}
}

func TestEditTool_singleEditObjectShape(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("alpha\nbeta\n"), 0o644)

	et := &EditTool{}
	args := `{"filePath":` + jsonString(path) + `,"edits":{"oldString":"alpha","newString":"ALPHA"}}`
	if _, err := et.Execute(context.Background(), args); err != nil {
		t.Fatalf("Execute() with a single edit object error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !contains(string(data), "ALPHA") {
		t.Errorf("expected ALPHA in file, got %q", string(data))
	}

	// Pretty-printed arguments put whitespace around the object value; the
	// normalizer must look past it, or the strict decoder rejects the shape.
	os.WriteFile(path, []byte("beta\ngamma\n"), 0o644)
	pretty := "{\n  \"filePath\": " + jsonString(path) + ",\n  \"edits\": \n    {\n      \"oldString\": \"beta\",\n      \"newString\": \"BETA\"\n    }\n}"
	if _, err := et.Execute(context.Background(), pretty); err != nil {
		t.Fatalf("Execute() with a whitespace-padded edit object error: %v", err)
	}
	data, _ = os.ReadFile(path)
	if !contains(string(data), "BETA") {
		t.Errorf("expected BETA in file, got %q", string(data))
	}
}

func TestEditTool_errorsForSameOldAndNew(t *testing.T) {
	et := &EditTool{}
	_, err := et.Execute(context.Background(), `{"filePath":"x","oldString":"a","newString":"a"}`)
	if err == nil {
		t.Fatal("expected error when oldString == newString")
	}
}

func TestEditTool_isDangerous(t *testing.T) {
	et := &EditTool{}
	if !et.IsDangerous(`{}`) {
		t.Error("EditTool should be dangerous")
	}
}

func TestEditTool_fuzzyTabNormalized(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.go")

	// Write a Go source file with tab indentation (common in Go).
	fileContent := "package main\n\nfunc main() {\n\tfmt.Println(\"hello\")\n\tfmt.Println(\"world\")\n}\n"
	os.WriteFile(path, []byte(fileContent), 0o644)

	et := &EditTool{}

	// Model reads the file with Read tool (preserves tabs), but when it
	// constructs oldString in JSON, it might use spaces instead of tabs.
	// This is the common failure mode: oldString has 4-space indentation
	// but the file has tabs.
	args, _ := json.Marshal(map[string]any{
		"filePath":  path,
		"oldString": "    fmt.Println(\"hello\")",
		"newString": "    fmt.Println(\"HELLO\")",
	})
	_, err := et.Execute(context.Background(), string(args))
	if err != nil {
		t.Fatalf("tab-normalized fuzzy match failed: %v", err)
	}

	data, _ := os.ReadFile(path)
	if !contains(string(data), "HELLO") {
		t.Errorf("expected HELLO in file, got %q", string(data))
	}
}

func TestEditTool_fuzzyMultiLineTabNormalized(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.go")

	// Multi-line Go code block with tabs
	fileContent := "func foo() {\n\tx := 1\n\tif x > 0 {\n\t\tbar()\n\t}\n}\n"
	os.WriteFile(path, []byte(fileContent), 0o644)

	et := &EditTool{}

	// Model sends oldString with spaces instead of tabs for all lines
	args, _ := json.Marshal(map[string]any{
		"filePath":  path,
		"oldString": "    x := 1\n    if x > 0 {\n        bar()\n    }",
		"newString": "    x := 2\n    if x > 0 {\n        baz()\n    }",
	})
	_, err := et.Execute(context.Background(), string(args))
	if err != nil {
		t.Fatalf("multi-line tab-normalized fuzzy match failed: %v", err)
	}

	data, _ := os.ReadFile(path)
	if !contains(string(data), "baz()") {
		t.Errorf("expected baz() in file, got %q", string(data))
	}
}

// TestEditTool_fuzzyFailsWhenMappedMatchNotUnique verifies that when
// exact match finds multiple matches, it errors before trying fuzzy match.
func TestEditTool_fuzzyFailsWhenMappedMatchNotUnique(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")

	// File has two similar regions where exact match finds both
	fileContent := "func foo() {\n    x := 1\n}\n\nfunc bar() {\n    x := 1 \n}\n"
	os.WriteFile(path, []byte(fileContent), 0o644)

	et := &EditTool{}

	// oldString with no trailing space - matches both exactly
	args, _ := json.Marshal(map[string]any{
		"filePath":  path,
		"oldString": "    x := 1",
		"newString": "    x := 2",
	})
	_, err := et.Execute(context.Background(), string(args))
	if err == nil {
		t.Fatal("expected error when exact match finds multiple")
	}
	if !contains(err.Error(), "found 2 matches") {
		t.Errorf("expected multiple matches error, got %q", err.Error())
	}
}

// TestEditTool_fuzzyFailsWhenMappedMatchNotFound verifies that fuzzy
// matching fails when the mapped-back candidate doesn't actually exist
// in the original content (contentBytePos returned wrong location).
func TestEditTool_fuzzyFailsWhenMappedMatchNotFound(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")

	// File content where normalization creates a false positive match
	// that doesn't map back to a real occurrence
	fileContent := "alpha\nbeta\ngamma\n"
	os.WriteFile(path, []byte(fileContent), 0o644)

	et := &EditTool{}

	// oldString that's close but not exact - normalization might find
	// a match but the byte position mapping fails
	args, _ := json.Marshal(map[string]any{
		"filePath":  path,
		"oldString": "alp ha", // close to "alpha" but not exact
		"newString": "ALPHA",
	})
	_, err := et.Execute(context.Background(), string(args))
	if err == nil {
		t.Fatal("expected error when fuzzy match maps to non-existent location")
	}
	if !contains(err.Error(), "oldString not found") {
		t.Errorf("expected oldString not found error, got %q", err.Error())
	}
}

// TestEditTool_decodesDoubleEscapedArguments: a model sometimes escapes a tool
// argument twice, so the JSON layer delivers the literal six characters
// `\u00e9` instead of `é`. The exact and fuzzy matches both miss; the edit now
// decodes and says so instead of failing on text that is visibly present.
func TestEditTool_decodesDoubleEscapedArguments(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("x caf\u00e9 y\n"), 0o644)

	// oldString is double-escaped (literal `caf\u00e9`); newString is a normal
	// JSON escape, which the JSON layer already turns into THÉ.
	raw := `{"filePath":` + jsonString(path) + `,"oldString":"caf\\u00e9","newString":"TH\u00c9"}`
	msg, err := (&EditTool{}).Execute(context.Background(), raw)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "x TH\u00c9 y\n" {
		t.Errorf("content = %q, want the replacement", string(data))
	}
	if !strings.Contains(msg, "decoded") {
		t.Errorf("result must report the interpretation, got %q", msg)
	}
}

// TestEditTool_newStringIsNeverDecoded: when oldString needed decoding, a
// correctly escaped newString with a literal backslash must survive verbatim.
// Decoding it would turn C:\Users into C: + U+0008 + sers — silent corruption.
func TestEditTool_newStringIsNeverDecoded(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("x caf\u00e9 y\n"), 0o644)

	raw := `{"filePath":` + jsonString(path) + `,"oldString":"caf\\u00e9","newString":"C:\\Users\\bob"}`
	msg, err := (&EditTool{}).Execute(context.Background(), raw)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := `x C:\Users\bob y` + "\n"; string(data) != want {
		t.Errorf("content = %q, want %q (newString must be written verbatim)", string(data), want)
	}
	if !strings.Contains(msg, "newString") {
		t.Errorf("result must say newString was not decoded, got %q", msg)
	}
}

func TestEditTool_decodesDoubleEscapedNewline(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("line1\nline2\n"), 0o644)

	raw := `{"filePath":` + jsonString(path) + `,"oldString":"line1\\nline2","newString":"joined"}`
	if _, err := (&EditTool{}).Execute(context.Background(), raw); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "joined\n" {
		t.Errorf("content = %q, want %q", string(data), "joined\n")
	}
}

func TestEditTool_decodesSurrogatePair(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("emoji \U0001F600 here\n"), 0o644)

	raw := `{"filePath":` + jsonString(path) + `,"oldString":"emoji \\ud83d\\ude00 here","newString":"emoji :-) here"}`
	if _, err := (&EditTool{}).Execute(context.Background(), raw); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "emoji :-) here\n" {
		t.Errorf("content = %q", string(data))
	}
}

// TestEditTool_exactMatchWinsOverEscapeDecoding: a file that really contains
// the literal escape text must be edited as written, never decoded.
func TestEditTool_exactMatchWinsOverEscapeDecoding(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.go")
	os.WriteFile(path, []byte("const s = \"caf\\u00e9\"\n"), 0o644)

	raw := `{"filePath":` + jsonString(path) + `,"oldString":"caf\\u00e9","newString":"cafX"}`
	msg, err := (&EditTool{}).Execute(context.Background(), raw)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "const s = \"cafX\"\n" {
		t.Errorf("content = %q; the literal escape must match literally", string(data))
	}
	if strings.Contains(msg, "decoded") {
		t.Errorf("an exact literal match must not be reported as decoded, got %q", msg)
	}
}

func TestEditTool_unmatchedEscapesMentionDecoding(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("hello\n"), 0o644)

	raw := `{"filePath":` + jsonString(path) + `,"oldString":"x\\u00e9y","newString":"z"}`
	_, err := (&EditTool{}).Execute(context.Background(), raw)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "decoding literal escape sequences") {
		t.Errorf("error should mention the attempted interpretation, got %q", err)
	}
}

func TestEditTool_multiEditDecodesEscapes(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("caf\u00e9\nna\u00efve\n"), 0o644)

	raw := `{"filePath":` + jsonString(path) + `,"edits":[` +
		`{"oldString":"caf\\u00e9","newString":"cafe"},` +
		`{"oldString":"na\\u00efve","newString":"naive"}]}`
	msg, err := (&EditTool{}).Execute(context.Background(), raw)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "cafe\nnaive\n" {
		t.Errorf("content = %q", string(data))
	}
	if !strings.Contains(msg, "decoded") {
		t.Errorf("result must report the interpretation, got %q", msg)
	}
}

// TestEditTool_decodedCRLFIsNormalized: file content is matched after CRLF is
// folded to LF, so a decoded "\r\n" must be folded too — otherwise it cannot
// match a CRLF file, and if it did the final restoration would write \r\r\n.
func TestEditTool_decodedCRLFIsNormalized(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("line1\r\nline2\r\n"), 0o644)

	raw := `{"filePath":` + jsonString(path) + `,"oldString":"line1\\r\\nline2","newString":"joined"}`
	if _, err := (&EditTool{}).Execute(context.Background(), raw); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := "joined\r\n"; string(data) != want {
		t.Errorf("content = %q, want %q (no doubled carriage return)", string(data), want)
	}
}

// TestDecodeLiteralEscapes_RejectsOutOfRangeCodePoints: an escape above
// U+10FFFF parses as an integer but cannot be written; it must be preserved
// literally, not turned into U+FFFD.
func TestDecodeLiteralEscapes_RejectsOutOfRangeCodePoints(t *testing.T) {
	for _, in := range []string{`\U00110000`, `\UFFFFFFFF`} {
		got, ok := decodeLiteralEscapes(in)
		if ok || got != in {
			t.Errorf("decodeLiteralEscapes(%q) = (%q, %v), want the literal escape preserved", in, got, ok)
		}
	}
}

// TestEditTool_multiEditWritesNewStringVerbatim covers the multi-edit path for
// the same rule: only oldString is decoded, so a replacement containing a
// literal backslash is written as given.
func TestEditTool_multiEditWritesNewStringVerbatim(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	os.WriteFile(path, []byte("caf\u00e9\n"), 0o644)

	raw := `{"filePath":` + jsonString(path) + `,"edits":[` +
		`{"oldString":"caf\\u00e9","newString":"C:\\Users\\bob"}]}`
	msg, err := (&EditTool{}).Execute(context.Background(), raw)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := `C:\Users\bob` + "\n"; string(data) != want {
		t.Errorf("content = %q, want %q", string(data), want)
	}
	if !strings.Contains(msg, "verbatim") {
		t.Errorf("result must say newString was written verbatim, got %q", msg)
	}
}

// TestEditTool_fuzzyMultiMatchWithoutVerbatimTextIsRefused pins the guard
// tryFuzzyMatch's multi-match path needs: when several normalized candidates
// exist it returns the original oldStr as a sentinel even though it never
// occurs verbatim. The edit must fail loudly, not silently write the file
// back unchanged and report success.
func TestEditTool_fuzzyMultiMatchWithoutVerbatimTextIsRefused(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "file.txt")
	content := "a\nx  y\nb\nx  y\nc\n" // two double-spaced candidates; "x y" occurs verbatim zero times
	os.WriteFile(path, []byte(content), 0o644)

	et := &EditTool{}
	args, _ := json.Marshal(map[string]any{
		"filePath":  path,
		"oldString": "x y", // single-spaced: whitespace-collapsed strategy finds two
		"newString": "z",
	})
	_, err := et.Execute(context.Background(), string(args))
	if err == nil {
		t.Fatal("a fuzzy multi-match with no verbatim occurrence must be refused")
	}
	if !strings.Contains(err.Error(), "none match the file verbatim") {
		t.Errorf("error does not explain the refusal: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != content {
		t.Errorf("a refused edit must not touch the file; got %q", data)
	}
}
