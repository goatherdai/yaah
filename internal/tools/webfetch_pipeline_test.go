package tools

// webfetch_pipeline_test.go pins the rendering pipeline behind yaah-ga0o.3:
// readability main-content extraction over a real DOM, html-to-markdown
// conversion preserving document structure, and the plain-text walk.

import (
	"strings"
	"testing"
	"time"
)

const pipelineArticleHTML = `<!DOCTYPE html>
<html>
<head>
	<title>Go 1.26 Release Notes</title>
	<meta property="article:published_time" content="2026-01-15T10:00:00Z">
</head>
<body>
	<nav><a href="/products">Products</a> <a href="/pricing">Pricing</a></nav>
	<article>
		<h1>Go 1.26 Release Notes</h1>
		<p>Go 1.26 introduces several <a href="/blog/changes">language changes</a> to the toolchain.</p>
		<h2>What changed</h2>
		<ul><li>Faster builds</li><li>New map functions</li></ul>
		<pre><code>go get go1.26</code></pre>
		<table>
			<tr><th>Feature</th><th>Status</th></tr>
			<tr><td>maps</td><td>stable</td></tr>
		</table>
	</article>
	<footer>Copyright The Go Authors</footer>
</body>
</html>`

// TestRenderWebMarkdown_PreservesStructure pins the reason the regex
// stripper was replaced: headings, links, lists, code blocks, and tables
// survive conversion, and links become absolute.
func TestRenderWebMarkdown_PreservesStructure(t *testing.T) {
	md := renderWebMarkdown([]byte(pipelineArticleHTML), "text/html", "https://example.com/blog/go-1-26")

	// The h1 is the page title: readability moves it into the metadata
	// line, so the heading check uses an inner heading.
	if !strings.Contains(md, "## What changed") {
		t.Errorf("markdown lost the heading:\n%s", md)
	}
	if !strings.Contains(md, "[language changes](https://example.com/blog/changes)") {
		t.Errorf("markdown lost the absolute link:\n%s", md)
	}
	if !strings.Contains(md, "- Faster builds") {
		t.Errorf("markdown lost the list:\n%s", md)
	}
	if !strings.Contains(md, "go get go1.26") {
		t.Errorf("markdown lost the code block:\n%s", md)
	}
	if !strings.Contains(md, "| Feature |") || !strings.Contains(md, "|---") {
		t.Errorf("markdown lost the table:\n%s", md)
	}
}

// TestRenderWebMarkdown_ExtractsMainContent pins readability's role: nav
// and footer boilerplate stay out of the article output, and the page
// metadata prefixes it.
func TestRenderWebMarkdown_ExtractsMainContent(t *testing.T) {
	md := renderWebMarkdown([]byte(pipelineArticleHTML), "text/html", "https://example.com/blog/go-1-26")

	for _, junk := range []string{"Pricing", "Copyright The Go Authors"} {
		if strings.Contains(md, junk) {
			t.Errorf("main-content extraction kept boilerplate %q:\n%s", junk, md)
		}
	}
	if !strings.Contains(md, "**Go 1.26 Release Notes**") {
		t.Errorf("metadata header lost the title:\n%s", md)
	}
	if !strings.Contains(md, "published 2026-01-15") {
		t.Errorf("metadata header lost the publication date:\n%s", md)
	}
}

// TestRenderWebText_NoMarkup pins the text format: same content
// selection, no markdown syntax.
func TestRenderWebText_NoMarkup(t *testing.T) {
	text := renderWebText([]byte(pipelineArticleHTML), "text/html", "https://example.com/blog/go-1-26")

	if !strings.Contains(text, "Go 1.26 introduces several language changes") {
		t.Errorf("text lost the paragraph:\n%s", text)
	}
	for _, marker := range []string{"**", "](", "- ", "#"} {
		if strings.Contains(text, marker) {
			t.Errorf("text format leaked markdown syntax %q:\n%s", marker, text)
		}
	}
}

// TestRenderWebMarkdown_FallbackFullPage pins the non-article route: a
// page readability cannot extract still renders, converted whole with
// absolute links.
func TestRenderWebMarkdown_FallbackFullPage(t *testing.T) {
	page := `<html><head><title>Console</title></head><body>
	<form><input name="query"><button>Search</button></form>
	<p>See <a href="/docs/api">the API docs</a> for details.</p>
	</body></html>`
	md := renderWebMarkdown([]byte(page), "text/html", "https://example.com/console")

	if !strings.Contains(md, "[the API docs](https://example.com/docs/api)") {
		t.Errorf("fallback conversion lost the absolute link:\n%s", md)
	}
}

// TestDomPlainText_HidesNonDisplayed pins the plain-text walk: script and
// style subtrees never reach the output, block elements end lines.
func TestDomPlainText_HidesNonDisplayed(t *testing.T) {
	page := `<html><head><script>var hidden = "cookie";</script><style>.x{color:red}</style></head>
	<body><p>Visible words</p><div>More words</div></body></html>`
	text := domPlainText([]byte(page))

	if strings.Contains(text, "cookie") || strings.Contains(text, "color:red") {
		t.Errorf("script/style content leaked into text:\n%s", text)
	}
	if !strings.Contains(text, "Visible words") || !strings.Contains(text, "More words") {
		t.Errorf("visible text lost:\n%s", text)
	}
}

// TestDomPlainText_PreAndTableContent pins the two regressions the old
// tag stripper never had: preformatted content keeps its own line breaks
// and interior whitespace (the global trailing-space/blank-line cleanup
// never touches it), and table cells never concatenate into one line.
func TestDomPlainText_PreAndTableContent(t *testing.T) {
	page := `<html><body>
<pre>line one
line two   three</pre>
<table><tr><th>Name</th><th>Value</th></tr><tr><td>a</td><td>1</td></tr></table>
</body></html>`
	text := domPlainText([]byte(page))

	if !strings.Contains(text, "line one\nline two   three") {
		t.Errorf("pre content must keep its newlines and spacing:\n%q", text)
	}
	if strings.Contains(text, "NameValue") || strings.Contains(text, "a1") {
		t.Errorf("adjacent table cells must not concatenate:\n%q", text)
	}

	// Interior pre whitespace: trailing spaces before newlines and runs
	// of blank lines inside <pre> are content, not noise to clean up.
	// (Interpreted string literal: the fixture's trailing spaces are the
	// point of the test, so they must not sit at a source line's end.)
	prePage := "<html><body><pre>keep   \n   \n   \ngaps</pre><p>after</p></body></html>"
	pre := domPlainText([]byte(prePage))
	if !strings.Contains(pre, "keep   \n   \n   \ngaps") {
		t.Errorf("interior pre whitespace must survive the cleanup:\n%q", pre)
	}
	if !strings.Contains(pre, "after") {
		t.Errorf("text after pre lost:\n%q", pre)
	}
}

// TestDomPlainText_HeaderlessHTML pins the absent-Content-Type path: a
// page served without a header still gets rendered, while a JSON body
// with no header stays verbatim — and an explicit non-HTML type wins
// over the sniff, so HTML served as text/plain is returned as-is.
func TestDomPlainText_HeaderlessHTML(t *testing.T) {
	page := []byte("<html><body><p>plain page</p></body></html>")
	for name, render := range map[string]func([]byte, string, string) string{
		"markdown": renderWebMarkdown,
		"text":     renderWebText,
	} {
		if out := render(page, "", "https://example.com/x"); strings.Contains(out, "<p>") {
			t.Errorf("%s rendering passed headerless HTML through raw: %q", name, out)
		}
	}
	fragment := []byte("<body><p>fragment page</p></body>")
	if out := renderWebText(fragment, "", "https://example.com/x"); strings.Contains(out, "<p>") {
		t.Errorf("headerless body fragment passed through raw: %q", out)
	}
	// A marker prefix of a different word is not a page: <htmlx must not
	// sniff as HTML, while <html> and <html lang="en"> must.
	for body, wantHTML := range map[string]bool{
		"<htmlx is a word I made up":                        false,
		"<html><body><p>page</p></body></html>":             true,
		"<html lang=\"en\"><body><p>page</p></body></html>": true,
		"<body class='x'><p>page</p></body>":                true,
	} {
		if got := isHTMLBody("", []byte(body)); got != wantHTML {
			t.Errorf("isHTMLBody(\"\", %q) = %v, want %v", body, got, wantHTML)
		}
	}
	json := []byte(`{"items": [1, 2]}`)
	for name, render := range map[string]func([]byte, string, string) string{
		"markdown": renderWebMarkdown,
		"text":     renderWebText,
	} {
		if out := render(json, "", "https://api.example.com/v1"); out != string(json) {
			t.Errorf("%s rendering mangled a headerless JSON body: %q", name, out)
		}
		// An explicit Content-Type is the server's word about the bytes;
		// the sniff never overrides it.
		if out := render(page, "text/plain", "https://example.com/x"); out != string(page) {
			t.Errorf("%s rendering overrode an explicit text/plain type: %q", name, out)
		}
	}
}

// TestRenderWeb_NonHTMLVerbatim pins content-type routing: JSON and
// friends are returned byte-for-byte by both rendering formats.
func TestRenderWeb_NonHTMLVerbatim(t *testing.T) {
	json := []byte(`{"items": [1, 2], "next": null}`)
	for name, render := range map[string]func([]byte, string, string) string{
		"markdown": renderWebMarkdown,
		"text":     renderWebText,
	} {
		if out := render(json, "application/json", "https://api.example.com/v1"); out != string(json) {
			t.Errorf("%s rendering mangled a JSON body: %q", name, out)
		}
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 6, 4, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		header string
		want   time.Duration
		ok     bool
	}{
		{"", 0, false},
		{"2", 2 * time.Second, true},
		{"0", 0, true},
		{"-1", 0, false},
		{"junk", 0, false},
		{"Fri, 04 Jun 2026 12:00:05 GMT", 5 * time.Second, true},
		{"Fri, 04 Jun 2026 11:00:00 GMT", 0, true},
		// The seconds value is bounded before the time.Duration multiply:
		// a near-MaxInt64 value must not wrap negative or small and bypass
		// the caller's too-long check. (64-bit platforms; Atoi on 32-bit
		// rejects the value outright and no retry happens either way.)
		{"11", 11 * time.Second, true},
		{"9223372036854775807", webFetchRetryAfterMax + time.Second, true},
	}
	for _, tt := range tests {
		got, ok := parseRetryAfter(tt.header, now)
		if ok != tt.ok || got != tt.want {
			t.Errorf("parseRetryAfter(%q) = %v, %v; want %v, %v", tt.header, got, ok, tt.want, tt.ok)
		}
	}
}

func TestIsTextualContent(t *testing.T) {
	tests := []struct {
		contentType string
		want        bool
	}{
		{"", true},
		{"text/html; charset=utf-8", true},
		{"application/json", true},
		{"application/xml", true},
		{"application/javascript", true},
		{"application/pdf", false},
		{"image/png", false},
	}
	for _, tt := range tests {
		if got := isTextualContent(tt.contentType); got != tt.want {
			t.Errorf("isTextualContent(%q) = %v; want %v", tt.contentType, got, tt.want)
		}
	}
}
