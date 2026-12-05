package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/goatherdai/yaah/internal/prompts"
	"golang.org/x/net/html/charset"
)

// webFetchTimeout is the max time for a single fetch, including the
// bounded 429 retry.
const webFetchTimeout = 30 * time.Second

// webFetchMaxBody caps the response body size.
const webFetchMaxBody = 2 << 20 // 2 MiB

// webFetchMaxConverted caps the CONVERTED output webfetch returns on
// success. It is a documented exception to the toolResultMaxBytes policy
// (internal/tools/result.go): webfetch exists to pull whole external
// documents into the run, and capping its output at toolResultMaxBytes
// discarded everything past 8 KiB before the agent loop's spill ever saw
// the result — so the loop's paging route (spill file + read offset/limit)
// had nothing to page (yaah-ga0o.4). At this bound the loop cap
// (DefaultTruncateMaxBytes / DefaultTruncateMaxLines) is the real cutter
// for any page worth paging, and the spill file it writes — when the run
// configures a spill directory; a sandboxed session has none (see
// build_loop.go) — holds the full converted document. Only a page whose
// converted output exceeds this bound loses bytes outright, and the
// dropped marker says so.
const webFetchMaxConverted = 512 << 10 // 512 KiB

// webFetchRetryAfterMax bounds the Retry-After wait honored before the
// single 429 retry. A server asking for more than this gets its 429
// returned as-is: the caller can refetch later, but a tool call must not
// sit parked on a remote's say-so.
const webFetchRetryAfterMax = 10 * time.Second

// WebFetchTool fetches content from a URL and converts it to markdown or text.
type WebFetchTool struct{}

func (t *WebFetchTool) Name() string { return "webfetch" }
func (t *WebFetchTool) Description() string {
	return prompts.ToolDescription("webfetch")
}

func (t *WebFetchTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"url": {"type": "string", "description": "The URL to fetch content from"},
			"format": {"type": "string", "enum": ["markdown", "text", "html"], "description": "Output format (default markdown)"}
		},
		"required": ["url"]
	}`)
}

type webFetchParams struct {
	URL    string `json:"url"`
	Format string `json:"format"`
}

func (t *WebFetchTool) Execute(ctx context.Context, args string) (string, error) {
	var params webFetchParams
	if err := StrictToolArgs("webfetch", t.Schema(), args, &params); err != nil {
		return "", err
	}
	if params.URL == "" {
		return "", fmt.Errorf("webfetch: url is required")
	}
	if err := validateURL(params.URL); err != nil {
		return "", fmt.Errorf("webfetch: %w", err)
	}
	if params.Format == "" {
		params.Format = "markdown"
	}

	ctx, cancel := context.WithTimeout(ctx, webFetchTimeout)
	defer cancel()

	resp, body, err := webFetch(ctx, params.URL)
	if err != nil {
		return "", fmt.Errorf("webfetch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		// A 403/404 body usually explains itself (auth message, API error
		// JSON, route listing). Returning the status alone hides that and
		// makes wrong-URL and WAF-blocked indistinguishable.
		detail := strings.TrimSpace(truncateResult(string(body)))
		if detail == "" {
			return "", fmt.Errorf("webfetch: HTTP %s (empty response body)", resp.Status)
		}
		return "", fmt.Errorf("webfetch: HTTP %s\n%s", resp.Status, detail)
	}

	contentType := resp.Header.Get("Content-Type")
	// Success output is bounded at webFetchMaxConverted, not
	// toolResultMaxBytes: the loop's spill file must hold the full
	// converted document for the read tool to page (yaah-ga0o.4).
	switch params.Format {
	case "html":
		return truncateAt(string(body), webFetchMaxConverted), nil
	case "text":
		return truncateAt(renderWebText(body, contentType, params.URL), webFetchMaxConverted), nil
	default:
		return truncateAt(renderWebMarkdown(body, contentType, params.URL), webFetchMaxConverted), nil
	}
}

// webFetch performs the GET for the webfetch tool through the shared
// guarded client: browser-shaped UA, charset-normalized body, and one
// Retry-After-honoring retry on 429.
func webFetch(ctx context.Context, rawURL string) (*http.Response, []byte, error) {
	resp, body, err := webFetchOnce(ctx, rawURL)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		return resp, body, nil
	}

	wait, ok := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
	resp.Body.Close()
	if !ok || wait > webFetchRetryAfterMax {
		return resp, body, nil
	}
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-time.After(wait):
	}
	return webFetchOnce(ctx, rawURL)
}

// webFetchOnce issues one GET and returns the response with its body
// fully read through readBodyTranscoded: textual bodies are transcoded
// to UTF-8 (a declared charset, or bytes that read as UTF-8 text);
// everything else passes through as received.
func webFetchOnce(ctx context.Context, rawURL string) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid url: %w", err)
	}
	req.Header.Set("User-Agent", toolUserAgent)

	resp, err := toolHTTPClient.Do(req)
	if err != nil {
		return nil, nil, err
	}

	body, err := readBodyTranscoded(resp, int64(webFetchMaxBody))
	if err != nil {
		resp.Body.Close()
		return nil, nil, err
	}
	return resp, body, nil
}

// readBodyTranscoded reads up to maxBytes of resp.Body and returns it.
// Textual bodies are transcoded to UTF-8; everything else passes
// through as received. Shared by the webfetch and http tools
// (yaah-ga0o.5): both fetch remote bodies through toolHTTPClient, so
// both normalize charsets the same way.
func readBodyTranscoded(resp *http.Response, maxBytes int64) ([]byte, error) {
	br := bufio.NewReader(io.LimitReader(resp.Body, maxBytes))
	contentType := resp.Header.Get("Content-Type")
	reader := io.Reader(br)
	if isTextualContent(contentType) && transcodeableText(br, contentType) {
		// NewReader sniffs the charset from the Content-Type header and,
		// for HTML, from a <meta> tag in the first 1024 bytes; an
		// undetectable charset falls back to UTF-8 passthrough.
		if normalized, err := charset.NewReader(br, contentType); err == nil {
			reader = normalized
		}
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	return body, nil
}

// transcodeableText reports whether a textual-candidate body should go
// through charset normalization. A declared charset is authoritative —
// the server said what the bytes are. Without one, the leading bytes
// must read as valid UTF-8: x/net's encoding fallback for
// undeclared-content is windows-1252, and letting it decode binary
// bytes served without a Content-Type silently rewrites them
// (Robin r2). The price is that undeclared non-UTF-8 text (a latin-1
// page with no header and no meta) passes through raw — a lost accent,
// not a corrupted download.
func transcodeableText(reader *bufio.Reader, contentType string) bool {
	if strings.Contains(strings.ToLower(contentType), "charset=") {
		return true
	}
	prefix, _ := reader.Peek(512)
	// Back off to a rune boundary: a multi-byte rune split at the peek
	// boundary would read as invalid UTF-8 even when the body is valid.
	p := prefix
	for n := 0; n < utf8.UTFMax && len(p) > 0 && !utf8.Valid(p); n++ {
		p = p[:len(p)-1]
	}
	return utf8.Valid(p)
}

// contentTypeRoot reduces a Content-Type header to its lowercased media
// type, dropping parameters ("text/html; charset=utf-8" -> "text/html").
func contentTypeRoot(contentType string) string {
	return strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
}

// isTextualContent reports whether a response body is textual — the
// candidates for charset transcoding. An absent Content-Type is treated
// as textual: the sniffer decides from the bytes.
func isTextualContent(contentType string) bool {
	ct := contentTypeRoot(contentType)
	if ct == "" {
		return true
	}
	if strings.HasPrefix(ct, "text/") {
		return true
	}
	return strings.Contains(ct, "json") || strings.Contains(ct, "xml") ||
		strings.Contains(ct, "javascript")
}

// parseRetryAfter interprets a Retry-After header as delay-seconds or an
// HTTP-date, returned as a duration from now. ok=false means the header
// was absent or unparseable and no retry should happen.
func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0, false
		}
		// Bound before multiplying: a seconds value near the int64 range
		// overflows time.Duration and can wrap negative or small,
		// bypassing the caller's too-long check.
		if int64(secs) > int64((webFetchRetryAfterMax+time.Second)/time.Second) {
			return webFetchRetryAfterMax + time.Second, true
		}
		return time.Duration(secs) * time.Second, true
	}
	if date, err := http.ParseTime(v); err == nil {
		if d := date.Sub(now); d > 0 {
			return d, true
		}
		return 0, true
	}
	return 0, false
}
