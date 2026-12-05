package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/prompts"
)

// httpDefaultTimeout is the max time for a single HTTP call.
const (
	httpDefaultTimeout    = 30 * time.Second
	httpMaxTimeoutSeconds = 300
)

// toolHTTPClient is the shared client for tool-issued requests. It is
// deliberately NOT http.DefaultClient: sharing the default client would
// let tool traffic mutate global transport state. No client-level
// Timeout is set because every request already carries a per-call
// context deadline (httpDefaultTimeout or the caller's Timeout param),
// which must remain able to exceed any fixed ceiling. The client is
// SSRF-guarded: redirect targets are re-validated and the dialer only
// connects to IPs that pass the blocked-range check (see urlguard.go).
var toolHTTPClient = newGuardedHTTPClient()

// httpMaxResponseBody caps the response body size.
const httpMaxResponseBody = 2 << 20 // 2 MiB

// toolUserAgent is the User-Agent tool-issued requests identify with. A
// bare "yaah/1.0" is turned away on sight by CDN front doors — their bot
// checks match on browser-shaped UA strings — so requests carry a
// Chrome-shaped UA with the yaah token appended for provenance.
const toolUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/132.0.0.0 Safari/537.36 yaah"

// allowedHTTPMethods defines the whitelist of HTTP methods the tool supports.
// GET, HEAD, and OPTIONS are safe; mutating methods are dangerous.
var allowedHTTPMethods = map[string]struct {
	verb      string
	dangerous bool
}{
	"GET":     {"GET", false},
	"HEAD":    {"HEAD", false},
	"OPTIONS": {"OPTIONS", false},
	"POST":    {"POST", true},
	"PUT":     {"PUT", true},
	"PATCH":   {"PATCH", true},
	"DELETE":  {"DELETE", true},
}

// HTTPTool makes generic HTTP requests to interact with REST APIs.
// GET, HEAD, and OPTIONS are safe (IsDangerous returns false).
// POST, PUT, PATCH, and DELETE are dangerous and require approval.
type HTTPTool struct{}

func (t *HTTPTool) Name() string { return "http" }
func (t *HTTPTool) Description() string {
	return prompts.ToolDescription("http")
}

func (t *HTTPTool) Schema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"method": {
				"type": "string",
				"enum": ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"],
				"description": "HTTP method (default: GET)"
			},
			"url": {
				"type": "string",
				"description": "The URL to send the request to"
			},
			"headers": {
				"type": "object",
				"description": "HTTP headers as key-value pairs (e.g. {\"Authorization\": \"Bearer token\"})"
			},
			"body": {
				"type": "string",
				"description": "Request body as a string (for POST, PUT, PATCH)"
			},
			"timeout": {
				"type": "integer",
				"minimum": 1,
				"maximum": 300,
				"description": "Timeout in seconds (default: 30; values above 300 are clamped)"
			}
		},
		"required": ["url"]
	}`)
}

func (t *HTTPTool) IsDangerous(argsJSON string) bool {
	var params struct {
		Method string `json:"method"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &params); err != nil {
		return false
	}
	if info, ok := allowedHTTPMethods[strings.ToUpper(params.Method)]; ok {
		return info.dangerous
	}
	// Unknown method — treat as dangerous (conservative default).
	return true
}

func (t *HTTPTool) Execute(ctx context.Context, args string) (string, error) {
	var params struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
		Timeout int               `json:"timeout"`
	}
	if err := StrictToolArgs("http", t.Schema(), args, &params); err != nil {
		return "", err
	}
	if params.URL == "" {
		return "", fmt.Errorf("http: url is required")
	}
	if err := validateURL(params.URL); err != nil {
		return "", fmt.Errorf("http: %w", err)
	}

	method := strings.ToUpper(params.Method)
	if method == "" {
		method = "GET"
	}

	if _, ok := allowedHTTPMethods[method]; !ok {
		return "", fmt.Errorf("http: unsupported method %q — allowed: GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS", method)
	}

	timeout := httpDefaultTimeout
	if params.Timeout > 0 {
		timeout = time.Duration(clampPositiveInt(params.Timeout, httpMaxTimeoutSeconds)) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var bodyReader io.Reader
	if params.Body != "" {
		bodyReader = bytes.NewReader([]byte(params.Body))
	}

	req, err := http.NewRequestWithContext(ctx, method, params.URL, bodyReader)
	if err != nil {
		return "", fmt.Errorf("http: invalid url: %w", err)
	}

	req.Header.Set("User-Agent", toolUserAgent)
	for k, v := range params.Headers {
		req.Header.Set(k, v)
	}

	resp, err := toolHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("http: %w", err)
	}
	defer resp.Body.Close()

	rawBody, err := readBodyTranscoded(resp, int64(httpMaxResponseBody))
	if err != nil {
		return "", fmt.Errorf("http: %w", err)
	}

	return formatHTTPResponse(resp, rawBody), nil
}

// formatHTTPResponse builds a human-readable response string from an
// HTTP response, including status line, sorted headers, and body.
func formatHTTPResponse(resp *http.Response, body []byte) string {
	var buf bytes.Buffer

	// Status line. resp.Status already includes the code ("200 OK"), so
	// prefixing the numeric code again produced "HTTP 200 200 OK".
	status := resp.Status
	if status == "" {
		status = strings.TrimSpace(fmt.Sprintf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode)))
	}
	buf.WriteString("HTTP " + status + "\n")

	// Sorted headers (skip Transfer-Encoding, it's noise).
	keys := make([]string, 0, len(resp.Header))
	for k := range resp.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.EqualFold(k, "Transfer-Encoding") {
			continue
		}
		for _, v := range resp.Header[k] {
			buf.WriteString(fmt.Sprintf("%s: %s\n", k, v))
		}
	}

	// Blank line separator, then body. A JSON response body is
	// pretty-printed (yaah-ga0o.5): indented JSON is far easier for a
	// model to read than one minified line, and truncateResult still
	// bounds the rendered text.
	buf.WriteByte('\n')
	bodyText := string(body)
	if isJSONContentType(resp.Header.Get("Content-Type")) {
		if pretty, ok := indentJSON(body); ok {
			bodyText = pretty
		}
	}
	buf.WriteString(truncateResult(bodyText))

	return strings.TrimSpace(buf.String())
}

// isJSONContentType reports whether a Content-Type header names JSON.
func isJSONContentType(contentType string) bool {
	return strings.Contains(contentTypeRoot(contentType), "json")
}

// indentJSON pretty-prints a well-formed JSON document with two-space
// indentation, reporting ok=false for anything json.Indent rejects —
// malformed, empty, or truncated bodies — so the caller keeps the
// original bytes verbatim.
func indentJSON(b []byte) (string, bool) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, b, "", "  "); err != nil {
		return "", false
	}
	return buf.String(), true
}
