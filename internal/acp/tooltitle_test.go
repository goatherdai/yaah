package acp

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestToolTitle pins the deterministic per-tool label derivation: raw
// args JSON never leaks into the title, recognised scalar args shape a
// short label, and anything unrecognised degrades to the bare name.
func TestToolTitle(t *testing.T) {
	tests := []struct {
		name string
		args string
		want string
	}{
		// read
		{"read", `{"filePath":"/a/b.go"}`, "read /a/b.go"},
		{"read", `{"file_path":"/a/b.go"}`, "read /a/b.go"},
		{"read", `{"path":"/a/b.go"}`, "read /a/b.go"},
		{"read", `{"filePath":"/a/b.go","offset":12}`, "read /a/b.go (from line 12)"},
		{"read", `{"filePath":"/a/b.go","limit":5}`, "read /a/b.go (lines 1–5)"},
		{"read", `{"filePath":"/a/b.go","offset":12,"limit":5}`, "read /a/b.go (from line 12) (lines 12–16)"},
		{"read", `{"filePath":"/a/b.go","offset":0,"limit":0}`, "read /a/b.go"},
		{"read", `{}`, "read"},
		// file-modifying tools
		{"write", `{"filePath":"/a/b.go","content":"package a"}`, "write /a/b.go"},
		{"edit", `{"filePath":"/a/b.go","oldString":"x","newString":"y"}`, "edit /a/b.go"},
		{"append", `{"file_path":"/a/b.go","content":"x"}`, "append /a/b.go"},
		{"patch", `{"path":"/a/b.go"}`, "patch /a/b.go"},
		{"replace", `{"filePath":"/a/b.go"}`, "replace /a/b.go"},
		{"delete", `{"filePath":"/a/b.go"}`, "delete /a/b.go"},
		{"rmdir", `{"path":"/a/b"}`, "rmdir /a/b"},
		{"apply_out", `{"filePath":"/a/b.go"}`, "apply_out /a/b.go"},
		{"write", `{"content":"no path here"}`, "write"},
		// shell-family tools: first line, whitespace collapsed
		{"bash", `{"command":"ls"}`, "bash ls"},
		{"bash", `{"command":"go test ./...\n\ngo vet ./..."}`, "bash go test ./..."},
		{"bash", `{"command":"  echo   one\n two\tthree  "}`, "bash echo one"},
		{"shell", `{"command":"make build"}`, "shell make build"},
		{"powershell", `{"command":"Get-ChildItem"}`, "powershell Get-ChildItem"},
		{"terminal", `{"command":"top"}`, "terminal top"},
		{"bash", `{}`, "bash"},
		// grep / glob
		{"grep", `{"pattern":"foo"}`, "grep foo"},
		{"grep", `{"pattern":"foo","path":"/a"}`, "grep foo in /a"},
		{"grep", `{"pattern":"foo","filePath":"/a/b.go"}`, "grep foo in /a/b.go"},
		{"grep", `{"path":"/a"}`, "grep"},
		{"glob", `{"pattern":"**/*.go"}`, "glob **/*.go"},
		{"glob", `{}`, "glob"},
		// ls / find / file_info
		{"ls", `{}`, "ls ."},
		{"ls", `{"path":"/a/b"}`, "ls /a/b"},
		{"find", `{"path":"/a","name":"*.go"}`, "find /a"},
		{"find", `{}`, "find ."},
		{"file_info", `{"filePath":"/a/b.go"}`, "file_info /a/b.go"},
		{"file_info", `{}`, "file_info ."},
		// webfetch / http
		{"webfetch", `{"url":"https://example.com/x"}`, "webfetch https://example.com/x"},
		{"http", `{"url":"https://example.com","method":"GET"}`, "http https://example.com"},
		{"webfetch", `{}`, "webfetch"},
		// delegate
		{"delegate", `{"role":"developer"}`, "delegate developer"},
		{"delegate", `{"role":"developer","description":"fix the flaky test"}`, "delegate developer: fix the flaky test"},
		{"delegate", `{"description":"fix the flaky test"}`, "delegate"},
		{"delegate", `{}`, "delegate"},
		// skill
		{"skill", `{"name":"yaah-dev-loop"}`, "skill yaah-dev-loop"},
		{"skill", `{}`, "skill"},
		// mcp
		{"mcp", `{"server":"github","tool":"list_issues"}`, "mcp github:list_issues"},
		{"mcp", `{"server":"github"}`, "mcp"},
		{"mcp", `{}`, "mcp"},
		// default rule
		{"memory", `{"query":"postgres pool"}`, "memory postgres pool"},
		{"memory", `{"action":"remember","content":"x"}`, "memory remember"},
		{"unknown", `{"count":3}`, "unknown"},
		{"unknown", `{"nested":{"a":1}}`, "unknown"},
		{"unknown", `{}`, "unknown"},
		// fallbacks: not JSON / no args / non-object JSON
		{"read", `not json at all`, "read"},
		{"bash", `{"command":`, "bash"},
		{"read", ``, "read"},
		{"unknown", ``, "unknown"},
		{"unknown", `["a","b"]`, "unknown"},
		{"unknown", `"just a string"`, "unknown"},
	}
	for _, tc := range tests {
		t.Run(tc.name+" "+tc.args, func(t *testing.T) {
			got := toolTitle(tc.name, tc.args)
			if got != tc.want {
				t.Errorf("toolTitle(%q, %s) = %q, want %q", tc.name, tc.args, got, tc.want)
			}
			if strings.ContainsAny(got, "{}") {
				t.Errorf("toolTitle(%q, %s) = %q contains raw JSON braces", tc.name, tc.args, got)
			}
			if strings.ContainsAny(got, "\r\n\t") {
				t.Errorf("toolTitle(%q, %s) = %q is not a single-line label", tc.name, tc.args, got)
			}
			if utf8.RuneCountInString(got) > toolTitleMax {
				t.Errorf("toolTitle(%q, %s) = %q exceeds %d runes", tc.name, tc.args, got, toolTitleMax)
			}
		})
	}
}

// TestToolTitle_TruncatesLongLabels checks the short-label cap and that
// braces inside scalar values never survive into the title.
func TestToolTitle_TruncatesLongLabels(t *testing.T) {
	long := strings.Repeat("x", 200)
	got := toolTitle("read", `{"filePath":"`+long+`"}`)
	if utf8.RuneCountInString(got) > toolTitleMax {
		t.Errorf("long title = %d runes, want <= %d", utf8.RuneCountInString(got), toolTitleMax)
	}
	if !strings.HasSuffix(got, "...") {
		t.Errorf("long title = %q, want ellipsis marker", got)
	}
	if got := toolTitle("bash", `{"command":"echo {a,b} ${HOME}"}`); strings.ContainsAny(got, "{}") {
		t.Errorf("brace-carrying command leaked braces: %q", got)
	}
}
