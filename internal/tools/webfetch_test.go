package tools

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// TestWebFetch_ErrorStatusIncludesBody pins yaah-pi21: a 404 page explains
// itself, so the status alone is not enough to tell a wrong URL from a WAF
// block or a missing route.
func TestWebFetch_ErrorStatusIncludesBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("route /missing does not exist"))
	}))
	defer srv.Close()

	_, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`/missing"}`)
	if err == nil {
		t.Fatal("a 404 must be an error")
	}
	for _, want := range []string{"404", "route /missing does not exist"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestWebFetch_ErrorStatusEmptyBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	_, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`/private"}`)
	if err == nil {
		t.Fatal("a 403 must be an error")
	}
	if !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "empty response body") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestWebFetch_UserAgent pins the browser-shaped UA (yaah-ga0o.1): a bare
// "yaah/1.0" is turned away on sight by CDN bot checks.
func TestWebFetch_UserAgent(t *testing.T) {
	// The handler runs on the server goroutine; a channel (not a shared
	// variable) hands the observed header to the test goroutine.
	ua := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua <- r.Header.Get("User-Agent")
		w.Write([]byte("<html><body><p>hi</p></body></html>"))
	}))
	defer srv.Close()

	if _, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`"}`); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	got := <-ua
	if !strings.HasPrefix(got, "Mozilla/5.0") || !strings.Contains(got, "yaah") {
		t.Errorf("unexpected User-Agent %q", got)
	}
}

// TestWebFetch_CharsetTranscoding pins the charset normalization
// (yaah-ga0o.1): a latin-1 page arrives as UTF-8.
func TestWebFetch_CharsetTranscoding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=ISO-8859-1")
		w.Write([]byte("<html><body><p>caf\xe9</p></body></html>"))
	}))
	defer srv.Close()

	out, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !strings.Contains(out, "café") {
		t.Errorf("latin-1 body was not transcoded to UTF-8: %q", out)
	}
}

// TestWebFetch_RateLimitRetries pins the single Retry-After-honoring
// retry (yaah-ga0o.1): a 429 that asks for a bounded wait is retried
// once and the retried response is the result.
func TestWebFetch_RateLimitRetries(t *testing.T) {
	// The handler runs on the server goroutine, so the call count is an
	// atomic, not a plain counter the test goroutine reads afterwards.
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte("slow down"))
			return
		}
		w.Write([]byte("<html><body><p>finally</p></body></html>"))
	}))
	defer srv.Close()

	out, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("expected exactly one retry, got %d calls", n)
	}
	if !strings.Contains(out, "finally") {
		t.Errorf("result did not come from the retried request: %q", out)
	}
}

// TestWebFetch_RateLimitTooLong pins the bound on the retry: a 429 whose
// Retry-After exceeds the tool's patience is returned as the error, not
// parked on.
func TestWebFetch_RateLimitTooLong(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "9999")
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte("slow down"))
	}))
	defer srv.Close()

	_, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err == nil {
		t.Fatal("a 429 beyond the retry bound must be an error")
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("a long Retry-After must not be retried, got %d calls", n)
	}
	if !strings.Contains(err.Error(), "429") || !strings.Contains(err.Error(), "slow down") {
		t.Errorf("error must explain itself with status and body: %v", err)
	}
}

// TestWebFetch_NonHTMLVerbatim pins the content-type routing
// (yaah-ga0o.3): a JSON body is returned byte-for-byte by the text
// format, not tag-stripped.
func TestWebFetch_NonHTMLVerbatim(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"items": [1, 2], "next": null}`))
	}))
	defer srv.Close()

	out, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`","format":"text"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if strings.TrimSpace(out) != `{"items": [1, 2], "next": null}` {
		t.Errorf("JSON body was not returned verbatim: %q", out)
	}
}

// TestWebFetch_HTMLMarkdownConversion pins the end-to-end pipeline
// (yaah-ga0o.3): a fetched HTML page comes back as markdown.
func TestWebFetch_HTMLMarkdownConversion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html><body><h1>Title</h1><p>A <b>bold</b> paragraph.</p></body></html>"))
	}))
	defer srv.Close()

	out, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`/page"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	for _, want := range []string{"# Title", "**bold**"} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown output lost %q:\n%s", want, out)
		}
	}
}

// TestWebFetch_LargePageReturnsFullOutput pins yaah-ga0o.4: a page whose
// converted output exceeds the agent loop's tool-result cap (20 KiB) is
// returned whole, not cut to the old 8 KiB tool cap. Only then does the
// loop's spill file hold the full document for the read tool to page.
func TestWebFetch_LargePageReturnsFullOutput(t *testing.T) {
	var page strings.Builder
	page.WriteString("<html><body>")
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&page, "<p>Paragraph %d: the quick brown fox jumps over the lazy dog again and again.</p>\n", i)
	}
	page.WriteString("</body></html>")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(page.String()))
	}))
	defer srv.Close()

	out, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if len(out) <= 20*1024 {
		t.Errorf("a %d-byte page was cut to %d bytes at the tool level; the loop spill needs the full output", page.Len(), len(out))
	}
	if !strings.Contains(out, "Paragraph 299") {
		t.Errorf("tail of the converted output was lost:\n%s", tailForDebug(out))
	}
	if strings.Contains(out, "remainder was dropped") {
		t.Errorf("output under webFetchMaxConverted must not carry the dropped marker:\n%s", tailForDebug(out))
	}
}

// TestWebFetch_ConvertedOutputCap pins the webFetchMaxConverted bound
// (yaah-ga0o.4): a page whose converted output exceeds 512 KiB is cut at
// the cap with the dropped marker naming that the bytes are gone.
func TestWebFetch_ConvertedOutputCap(t *testing.T) {
	var page strings.Builder
	page.WriteString("<html><body>")
	for i := 0; i < 8000; i++ {
		fmt.Fprintf(&page, "<p>Paragraph %d: the quick brown fox jumps over the lazy dog again and again.</p>\n", i)
	}
	page.WriteString("</body></html>")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(page.String()))
	}))
	defer srv.Close()

	out, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !strings.Contains(out, "remainder was dropped") {
		t.Errorf("output past webFetchMaxConverted must carry the dropped marker, got %d bytes", len(out))
	}
	if len(out) > webFetchMaxConverted+1024 {
		t.Errorf("capped output is %d bytes, well past the %d-byte cap", len(out), webFetchMaxConverted)
	}
	if !strings.Contains(out, "Paragraph 0") {
		t.Errorf("the head of the output was lost:\n%s", tailForDebug(out))
	}
	if strings.Contains(out, "Paragraph 7999") {
		t.Errorf("the tail past the cap must be dropped, not kept")
	}
}

// tailForDebug returns the last 400 bytes of s for a test failure
// message, so a long output does not flood the log.
func tailForDebug(s string) string {
	if len(s) <= 400 {
		return s
	}
	return "...[" + s[len(s)-400:] + "]"
}

// TestWebFetch_MediaWikiTransclusionAttributesHidden pins yaah-gpgl: a
// MediaWiki page carries template invocations as data-mw JSON on empty
// transclusion paragraphs (typeof="mw:Transclusion"). The smoke test that
// reported template JSON leaking into the text could not reproduce it
// against the current pipeline; this fixture pins the structure so a
// regression in attribute handling fails loudly.
func TestWebFetch_MediaWikiTransclusionAttributesHidden(t *testing.T) {
	page := `<html><head><title>Raccoon</title></head><body>` +
		`<p>The raccoon is a medium-sized mammal native to North America.</p>` +
		`<p typeof="mw:Transclusion" class="mw-empty-elt" data-mw='{"parts":[{"template":{"target":{"wt":"Taxobox","href":"./Template:Taxobox"},"params":{"genus":{"wt":"Procyon"},"familia":{"wt":"Procyonidae"}}},"i":0}}]}'></p>` +
		`<p>It is known for its dexterous front paws and facial mask.</p>` +
		`</body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(page))
	}))
	defer srv.Close()

	out, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	for _, want := range []string{"medium-sized mammal", "dexterous front paws"} {
		if !strings.Contains(out, want) {
			t.Errorf("visible text %q was lost:\n%s", want, out)
		}
	}
	for _, leak := range []string{"data-mw", "mw:Transclusion", "Taxobox", "Procyon", `"parts"`, `"wt"`} {
		if strings.Contains(out, leak) {
			t.Errorf("template attribute JSON leaked into the output (%q):\n%s", leak, out)
		}
	}
}

// TestWebFetch_BinaryBodyRoundTrips pins the passthrough half of the
// shared charset gate (Robin r2): a binary body served without a
// Content-Type is not rewritten by the undeclared-charset fallback —
// it is returned verbatim, like every other non-HTML body.
func TestWebFetch_BinaryBodyRoundTrips(t *testing.T) {
	for _, tc := range []struct {
		name        string
		contentType string
	}{
		{"declared octet-stream", "application/octet-stream"},
		{"no content type", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.contentType != "" {
					w.Header().Set("Content-Type", tc.contentType)
				}
				w.Write(binaryFixture)
			}))
			defer srv.Close()

			out, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`","format":"text"}`)
			if err != nil {
				t.Fatalf("Execute() error: %v", err)
			}
			if out != string(binaryFixture) {
				t.Errorf("binary body was rewritten:\n got %q\nwant %q", out, string(binaryFixture))
			}
		})
	}
}

// TestWebFetch_UTF8WithoutCharsetUnchanged pins the windows-1252 fallback
// bug (Robin r3) on the webfetch side of the shared reader: a non-HTML
// body with no charset parameter and non-ASCII UTF-8 content is returned
// verbatim, not decoded as windows-1252.
func TestWebFetch_UTF8WithoutCharsetUnchanged(t *testing.T) {
	const payload = `{"name":"café","city":"Zürich"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(payload))
	}))
	defer srv.Close()

	out, err := (&WebFetchTool{}).Execute(context.Background(), `{"url":"`+srv.URL+`","format":"text"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if strings.TrimSpace(out) != payload {
		t.Errorf("valid UTF-8 without a declared charset was rewritten:\n got %q\nwant %q", out, payload)
	}
}
