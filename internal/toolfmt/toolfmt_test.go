package toolfmt

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// ---------- Num ----------

func TestNum(t *testing.T) {
	tests := []struct {
		name  string
		input int
		want  string
	}{
		{"zero", 0, "0"},
		{"one", 1, "1"},
		{"single_digit", 5, "5"},
		{"hundreds", 123, "123"},
		{"thousands", 1234, "1,234"},
		{"ten_thousands", 12345, "12,345"},
		{"hundred_thousands", 123456, "123,456"},
		{"millions", 1234567, "1,234,567"},
		{"ten_millions", 12345678, "12,345,678"},
		{"negative_one", -1, "-1"},
		{"negative_thousands", -1234, "-1,234"},
		{"edge_999", 999, "999"},
		{"edge_1000", 1000, "1,000"},
		{"edge_1000000", 1000000, "1,000,000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Num(tt.input)
			if got != tt.want {
				t.Errorf("Num(%d) = %q; want %q", tt.input, got, tt.want)
			}
		})
	}
}

// ---------- FilePath ----------

func TestFilePath(t *testing.T) {
	tests := []struct {
		name string
		args string
		want string
	}{
		{"absolute_path", `{"filePath": "/absolute/path/to/file.txt"}`, "file.txt"},
		{"relative_path", `{"filePath": "relative/path/file.txt"}`, "file.txt"},
		{"path_field", `{"path": "/some/path/thing.go"}`, "thing.go"},
		{"just_filename", `{"filePath": "justfile.txt"}`, "justfile.txt"},
		{"no_match", `{"other": "value"}`, ""},
		{"empty_json", "", ""},
		{"empty_filepath", `{"filePath": ""}`, ""},
		{"deep_path", `{"filePath": "/a/b/c/d.go"}`, "d.go"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FilePath(tt.args)
			if got != tt.want {
				t.Errorf("FilePath(%q) = %q; want %q", tt.args, got, tt.want)
			}
		})
	}
}

// ---------- MatchJSONField ----------

func TestMatchJSONField(t *testing.T) {
	tests := []struct {
		name    string
		jsonStr string
		field   string
		want    string
	}{
		{"simple_match", `{"name": "hello"}`, "name", "hello"},
		{"second_field", `{"a": "1", "b": "2"}`, "b", "2"},
		{"not_present", `{"x": "y"}`, "z", ""},
		{"empty_json", "", "anything", ""},
		{"numeric_value", `{"age": 42}`, "age", ""},
		{"field_with_special_chars", `{"my.field": "val"}`, "my.field", "val"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MatchJSONField(tt.jsonStr, tt.field)
			if got != tt.want {
				t.Errorf("MatchJSONField(%q, %q) = %q; want %q", tt.jsonStr, tt.field, got, tt.want)
			}
		})
	}
}

// ---------- GrepSummary ----------

func TestGrepSummary(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"empty", "", "0 matches"},
		{"single_match", "1: match line", "1 matches in 1 files"},
		{"two_matches", "1: line one\n2: line two", "2 matches in 1 files"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GrepSummary(tt.content)
			if got != tt.want {
				t.Errorf("GrepSummary(%q) = %q; want %q", tt.content, got, tt.want)
			}
		})
	}
}

// ---------- GlobSummary ----------

func TestGlobSummary(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"empty", "", "0 files"},
		{"one_file", "file1.go", "1 files"},
		{"three_files", "file1.go\nfile2.go\nfile3.go", "3 files"},
		{"trailing_newline", "a.go\nb.go\n", "2 files"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GlobSummary(tt.content)
			if got != tt.want {
				t.Errorf("GlobSummary(%q) = %q; want %q", tt.content, got, tt.want)
			}
		})
	}
}

// ---------- LsSummary ----------

func TestLsSummary(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"empty", "", "0 entries"},
		{"one_entry", "entry1", "1 entries"},
		{"three_entries", "entry1\nentry2\nentry3", "3 entries"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := LsSummary(tt.content)
			if got != tt.want {
				t.Errorf("LsSummary(%q) = %q; want %q", tt.content, got, tt.want)
			}
		})
	}
}

// ---------- BashSummary ----------

func TestBashSummary(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"empty", "", ""},
		{"whitespace_only", "   \t\n  ", ""},
		{"short_line", "hello", "hello"},
		{"multi_line_first_short", "line1\nline2\nline3", "line1"},
		{"first_line_long", "this is a very long first line that exceeds sixty characters total", "this is a very long first line that exceeds sixty charact..."},
		{"exactly_60", "123456789012345678901234567890123456789012345678901234567890", "123456789012345678901234567890123456789012345678901234567890"},
		{"61_chars", "1234567890123456789012345678901234567890123456789012345678901", "123456789012345678901234567890123456789012345678901234567..."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BashSummary(tt.content)
			if got != tt.want {
				t.Errorf("BashSummary(%q) = %q; want %q", tt.content, got, tt.want)
			}
		})
	}
}

// ---------- SubagentLabel ----------

func TestSubagentLabel(t *testing.T) {
	tests := []struct {
		name string
		role string
		desc string
		want string
	}{
		{"both_role_and_desc", "developer", "my task", "sub-agent: developer \u00b7 my task"},
		{"role_only", "analyst", "", "sub-agent: analyst"},
		{"desc_only", "", "my task", "sub-agent \u00b7 my task"},
		{"both_empty", "", "", "sub-agent"},
		{"tester_role", "tester", "run tests", "sub-agent: tester \u00b7 run tests"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SubagentLabel(nil, tt.role, tt.desc)
			if got != tt.want {
				t.Errorf("SubagentLabel(%q, %q) = %q; want %q", tt.role, tt.desc, got, tt.want)
			}
		})
	}
}

// ---------- Summary ----------

func TestSummary(t *testing.T) {
	t.Run("grep", func(t *testing.T) {
		got := Summary(nil, "grep", `{"pattern":"foo"}`, "1: match line")
		want := "1 matches in 1 files"
		if got != want {
			t.Errorf("Summary(grep) = %q; want %q", got, want)
		}
	})

	t.Run("glob", func(t *testing.T) {
		got := Summary(nil, "glob", `{"pattern":"*.go"}`, "a.go\nb.go")
		want := "2 files"
		if got != want {
			t.Errorf("Summary(glob) = %q; want %q", got, want)
		}
	})

	t.Run("ls", func(t *testing.T) {
		got := Summary(nil, "ls", `{"path":"."}`, "dir1\ndir2\nfile1")
		want := "3 entries"
		if got != want {
			t.Errorf("Summary(ls) = %q; want %q", got, want)
		}
	})

	t.Run("bash", func(t *testing.T) {
		got := Summary(nil, "bash", `{"command":"echo hi"}`, "hi")
		want := "hi"
		if got != want {
			t.Errorf("Summary(bash) = %q; want %q", got, want)
		}
	})

	t.Run("read", func(t *testing.T) {
		got := Summary(nil, "read", `{"filePath":"/path/to/foo.go"}`, "package foo\n")
		want := "read foo.go (12 chars)"
		if got != want {
			t.Errorf("Summary(read) = %q; want %q", got, want)
		}
	})

	t.Run("write", func(t *testing.T) {
		got := Summary(nil, "write", `{"filePath":"/path/to/bar.go"}`, "package bar\n\nfunc main() {}")
		want := "wrote bar.go (27 chars)"
		if got != want {
			t.Errorf("Summary(write) = %q; want %q", got, want)
		}
	})

	t.Run("edit", func(t *testing.T) {
		got := Summary(nil, "edit", `{"filePath":"/path/to/file.go"}`, "...")
		want := "edited file.go"
		if got != want {
			t.Errorf("Summary(edit) = %q; want %q", got, want)
		}
	})

	t.Run("delete", func(t *testing.T) {
		got := Summary(nil, "delete", `{"filePath":"/path/to/old.go"}`, "deleted")
		want := "deleted old.go"
		if got != want {
			t.Errorf("Summary(delete) = %q; want %q", got, want)
		}
	})

	t.Run("http", func(t *testing.T) {
		got := Summary(nil, "http", `{"url":"https://example.com/api"}`, "response body")
		want := "https://example.com/api"
		if got != want {
			t.Errorf("Summary(http) = %q; want %q", got, want)
		}
	})

	t.Run("webfetch", func(t *testing.T) {
		got := Summary(nil, "webfetch", `{"url":"https://docs.example.com"}`, "markdown content")
		want := "https://docs.example.com"
		if got != want {
			t.Errorf("Summary(webfetch) = %q; want %q", got, want)
		}
	})

	t.Run("replace", func(t *testing.T) {
		got := Summary(nil, "replace", `{"filePath":"/src/foo.go"}`, "done")
		want := "replaced in foo.go"
		if got != want {
			t.Errorf("Summary(replace) = %q; want %q", got, want)
		}
	})

	t.Run("delegate", func(t *testing.T) {
		got := Summary(nil, "delegate", `{"role":"developer","description":"fix bug"}`, "")
		want := "sub-agent: developer \u00b7 fix bug"
		if got != want {
			t.Errorf("Summary(delegate) = %q; want %q", got, want)
		}
	})

	t.Run("git", func(t *testing.T) {
		got := Summary(nil, "git", `{"action":"commit"}`, "done")
		want := "commit"
		if got != want {
			t.Errorf("Summary(git) = %q; want %q", got, want)
		}
	})

	t.Run("unknown_tool_short", func(t *testing.T) {
		got := Summary(nil, "mystery_tool", `{}`, "first line\nsecond line")
		want := "first line"
		if got != want {
			t.Errorf("Summary(unknown) = %q; want %q", got, want)
		}
	})

	t.Run("unknown_tool_long_first_line", func(t *testing.T) {
		long := "this first line is over eighty characters long and should be truncated properly by the code"
		got := Summary(nil, "mystery", `{}`, long+"\nsecond")
		want := long[:77] + "..."
		if got != want {
			t.Errorf("Summary(unknown long) = %q; want %q", got, want)
		}
	})

	t.Run("unknown_tool_multibyte_first_line_clips_on_rune_boundary", func(t *testing.T) {
		// 100 two-byte runes: a byte-based cut at 77 would split a rune
		// and emit invalid UTF-8 (Robin #659 r2).
		long := strings.Repeat("é", 100)
		got := Summary(nil, "mystery", `{}`, long)
		want := strings.Repeat("é", 77) + "..."
		if got != want {
			t.Errorf("Summary(unknown multibyte) = %q; want %q", got, want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("Summary(unknown multibyte) clipped a rune: %q", got)
		}
	})
}

func TestSubagentWorldLabel(t *testing.T) {
	t.Run("empty world renders nothing", func(t *testing.T) {
		if got := SubagentWorldLabel("", false, ""); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})
	t.Run("plain world", func(t *testing.T) {
		if got := SubagentWorldLabel("worktree", false, ""); got != "worktree" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("shared lane", func(t *testing.T) {
		if got := SubagentWorldLabel("shared", false, ""); got != "shared" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("degraded with reason", func(t *testing.T) {
		got := SubagentWorldLabel("worktree", true, "container world unavailable: no image")
		if got != "worktree (degraded: container world unavailable: no image)" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("degraded without reason", func(t *testing.T) {
		if got := SubagentWorldLabel("worktree", true, ""); got != "worktree (degraded)" {
			t.Fatalf("got %q", got)
		}
	})
}

// TestSummaryJSONFallback pins the default case's cleanup: a result that is
// itself a JSON object renders as the one-line key · value display form, so
// an unmatched tool's summary carries facts rather than braces.
func TestSummaryJSONFallback(t *testing.T) {
	got := Summary(nil, "mystery_tool", `{}`, `{"status":"ok","items":3}`)
	want := "status: ok · items: 3"
	if got != want {
		t.Errorf("Summary(json fallback) = %q; want %q", got, want)
	}
}

func TestInlineJSON(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "flat object renders fields in document order",
			in:   `{"role":"developer","description":"parser work","prompt":"rewrite"}`,
			want: "role: developer · description: parser work · prompt: rewrite",
		},
		{
			name: "scalars keep their own form",
			in:   `{"count":3,"ok":true,"ratio":1.5,"note":null}`,
			want: "count: 3 · ok: true · ratio: 1.5 · note: null",
		},
		{
			name: "escaped quotes unquote",
			in:   `{"text":"a \"quoted\" word"}`,
			want: `text: a "quoted" word`,
		},
		{
			name: "escaped newline and tab flatten to spaces",
			in:   "{\"prompt\":\"line1\\nline2\\tend\"}",
			want: "prompt: line1 line2 end",
		},
		{
			name: "whitespace around the object tolerates",
			in:   `  {"command":"ls -la"}  `,
			want: "command: ls -la",
		},
		{
			name: "nested array value elides to its size",
			in:   `{"questions":[{"header":"h"},{"header":"i"}]}`,
			want: "questions: [2 items]",
		},
		{
			name: "nested object value elides to its size",
			in:   `{"opts":{"a":1,"b":2}}`,
			want: "opts: {2 fields}",
		},
		{
			name: "empty nested values stay compact",
			in:   `{"urls":[],"opts":{}}`,
			want: "urls: [] · opts: {}",
		},
		{
			name: "scalars render alongside elisions",
			in:   `{"url":"https://a","urls":["https://a","https://b"],"n":2}`,
			want: "url: https://a · urls: [2 items] · n: 2",
		},
		{
			name: "truncated json falls back unchanged",
			in:   `{"command":"echo hi",`,
			want: `{"command":"echo hi",`,
		},
		{
			name: "plain text falls back unchanged",
			in:   "first line",
			want: "first line",
		},
		{
			name: "top-level array falls back unchanged",
			in:   `["a","b"]`,
			want: `["a","b"]`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := InlineJSON(tt.in); got != tt.want {
				t.Errorf("InlineJSON(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestSummaryDelegateEnvelopeStatus pins the settled row's envelope facts:
// the collapsed delegate summary carries the dispatch's status, proposal
// identity, and warnings in the envelope's own vocabulary, so what settled
// stays visible without expanding the block.
func TestSummaryDelegateEnvelopeStatus(t *testing.T) {
	args := `{"role":"reviewer","description":"audit"}`

	t.Run("report with a supervision warning", func(t *testing.T) {
		got := Summary(nil, "delegate", args, `{"status":"report","warnings":["supervisor steered the run: budget"]}`)
		want := "sub-agent: reviewer · audit — report — ⚠ supervisor steered the run: budget"
		if got != want {
			t.Errorf("Summary(delegate report) = %q, want %q", got, want)
		}
	})

	t.Run("proposal names its id", func(t *testing.T) {
		got := Summary(nil, "delegate", args, `{"status":"proposal","proposal_id":"p-7"}`)
		want := "sub-agent: reviewer · audit — proposal p-7"
		if got != want {
			t.Errorf("Summary(delegate proposal) = %q, want %q", got, want)
		}
	})

	t.Run("raw report text adds nothing", func(t *testing.T) {
		got := Summary(nil, "delegate", args, "the report text")
		want := "sub-agent: reviewer · audit"
		if got != want {
			t.Errorf("Summary(delegate raw) = %q, want %q", got, want)
		}
	})

	t.Run("envelope error text flattens to one line", func(t *testing.T) {
		got := Summary(nil, "delegate", args, `{"status":"error","error":"timed out\nwaiting"}`)
		want := "sub-agent: reviewer · audit — dispatch failed: timed out waiting"
		if got != want {
			t.Errorf("Summary(delegate error) = %q, want %q", got, want)
		}
	})
}
