package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/jail"
)

func TestMain(m *testing.M) {
	// A confined exec (Workspace.Exec on a jailed workspace) re-enters this test
	// binary with a trampoline sentinel as argv[1]; handle it before the test
	// framework runs, exactly as main.go does for the yaah binary.
	// jail.MaybeRunTrampoline also refuses a nested trampoline.
	if code, handled := jail.MaybeRunTrampoline(os.Args); handled {
		os.Exit(code)
	}
	ssrfGuardEnabled = false
	os.Exit(m.Run())
}

func TestHTTPTool_Get(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/api/items" {
			t.Errorf("expected /api/items, got %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`/api/items"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !strings.Contains(result, "HTTP 200") {
		t.Errorf("expected HTTP 200, got: %s", result)
	}
	// JSON bodies are pretty-printed (yaah-ga0o.5), so the assertion is on
	// the indented form.
	if !strings.Contains(result, "\"ok\": true") {
		t.Errorf("expected pretty-printed body, got: %s", result)
	}
}

func TestHTTPTool_DefaultMethodIsGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
}

func TestHTTPTool_Post(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("expected Content-Type application/json, got %s", ct)
		}
		body := make([]byte, 100)
		n, _ := r.Body.Read(body)
		if string(body[:n]) != `{"name":"test"}` {
			t.Errorf("unexpected body: %s", string(body[:n]))
		}
		w.WriteHeader(201)
		w.Write([]byte(`{"id":1,"name":"test"}`))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{
		"method": "POST",
		"url": "`+srv.URL+`",
		"headers": {"Content-Type": "application/json"},
		"body": "{\"name\":\"test\"}"
	}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !strings.Contains(result, "HTTP 201") {
		t.Errorf("expected HTTP 201, got: %s", result)
	}
	if !strings.Contains(result, `"name":"test"`) {
		t.Errorf("expected response body, got: %s", result)
	}
}

func TestHTTPTool_Put(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" {
			t.Errorf("expected PUT, got %s", r.Method)
		}
		w.WriteHeader(200)
		w.Write([]byte(`{"updated":true}`))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{"method":"PUT","url":"`+srv.URL+`","body":"x"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
}

func TestHTTPTool_Patch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PATCH" {
			t.Errorf("expected PATCH, got %s", r.Method)
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{"method":"PATCH","url":"`+srv.URL+`","body":"x"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
}

func TestHTTPTool_Delete(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "DELETE" {
			t.Errorf("expected DELETE, got %s", r.Method)
		}
		w.WriteHeader(204)
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{"method":"DELETE","url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !strings.Contains(result, "HTTP 204") {
		t.Errorf("expected HTTP 204, got: %s", result)
	}
}

func TestHTTPTool_CustomHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Custom") != "hello" {
			t.Errorf("expected X-Custom: hello, got %s", r.Header.Get("X-Custom"))
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("expected Authorization header")
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{
		"url": "`+srv.URL+`",
		"headers": {"X-Custom": "hello", "Authorization": "Bearer secret"}
	}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
}

func TestHTTPTool_UserAgentHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The UA must be browser-shaped (CDN bot checks match on that)
		// and still carry the yaah token for provenance.
		ua := r.Header.Get("User-Agent")
		if !strings.HasPrefix(ua, "Mozilla/5.0") {
			t.Errorf("expected browser-shaped User-Agent, got %s", ua)
		}
		if !strings.Contains(ua, "yaah") {
			t.Errorf("User-Agent must carry the yaah token, got %s", ua)
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
}

func TestHTTPTool_ResponseHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Rate-Limit", "100")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !strings.Contains(result, "X-Rate-Limit: 100") {
		t.Errorf("expected X-Rate-Limit header in output, got: %s", result)
	}
	if !strings.Contains(result, "Content-Type: application/json") {
		t.Errorf("expected Content-Type header in output, got: %s", result)
	}
}

func TestHTTPTool_ErrorResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		w.Write([]byte(`{"error":"not found"}`))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !strings.Contains(result, "HTTP 404") {
		t.Errorf("expected HTTP 404, got: %s", result)
	}
}

func TestHTTPTool_UrlRequired(t *testing.T) {
	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{}`)
	if err == nil {
		t.Fatal("expected error for empty url")
	}
	if !strings.Contains(err.Error(), "url is required") {
		t.Errorf("expected 'url is required', got: %v", err)
	}
}

func TestHTTPTool_UnsupportedMethod(t *testing.T) {
	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{"method":"CONNECT","url":"http://example.com"}`)
	if err == nil {
		t.Fatal("expected error for unsupported method")
	}
}

func TestHTTPTool_InvalidJSON(t *testing.T) {
	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `not json`)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestHTTPTool_InvalidURL(t *testing.T) {
	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{"url":"not-a-valid-url"}`)
	if err == nil {
		t.Fatal("expected error for invalid URL")
	}
}

func TestHTTPTool_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Sleep longer than the timeout.
		<-r.Context().Done()
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`","timeout":1}`)
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestHTTPTool_IsDangerous(t *testing.T) {
	ht := &HTTPTool{}
	tests := []struct {
		args      string
		dangerous bool
	}{
		{`{"method":"GET"}`, false},
		{`{"method":"get"}`, false},
		{`{"method":"HEAD"}`, false},
		{`{"method":"OPTIONS"}`, false},
		{`{"method":"POST"}`, true},
		{`{"method":"PUT"}`, true},
		{`{"method":"PATCH"}`, true},
		{`{"method":"DELETE"}`, true},
		{`{}`, true},                   // no method → default GET, but IsDangerous doesn't default
		{`{"method":"CONNECT"}`, true}, // unknown → dangerous
		{`not json`, false},            // invalid JSON
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			if got := ht.IsDangerous(tt.args); got != tt.dangerous {
				t.Errorf("IsDangerous(%s) = %v, want %v", tt.args, got, tt.dangerous)
			}
		})
	}
}

func TestHTTPTool_NilBodyIsFine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{"method":"GET","url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
}

func TestHTTPTool_LowercaseMethod(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		w.WriteHeader(201)
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	_, err := ht.Execute(context.Background(), `{"method":"post","url":"`+srv.URL+`","body":"data"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
}

func TestHTTPTool_NameDescriptionSchema(t *testing.T) {
	ht := &HTTPTool{}
	if ht.Name() != "http" {
		t.Errorf("Name() = %q, want %q", ht.Name(), "http")
	}
	if ht.Description() == "" {
		t.Error("Description() is empty")
	}
	schema := ht.Schema()
	var s map[string]any
	if err := json.Unmarshal(schema, &s); err != nil {
		t.Fatalf("Schema() is not valid JSON: %v", err)
	}
	if _, ok := s["properties"]; !ok {
		t.Error("Schema() missing properties")
	}
}

// TestFormatHTTPResponse_StatusIsNotDuplicated pins yaah-7s3j: resp.Status
// already contains the code, so the rendered first line must be "HTTP 200 OK",
// not "HTTP 200 200 OK".
func TestFormatHTTPResponse_StatusIsNotDuplicated(t *testing.T) {
	resp := &http.Response{
		StatusCode: 200,
		Status:     "200 OK",
		Header:     http.Header{},
	}
	out := formatHTTPResponse(resp, []byte("body"))
	firstLine := strings.SplitN(out, "\n", 2)[0]
	if firstLine != "HTTP 200 OK" {
		t.Errorf("status line = %q, want %q", firstLine, "HTTP 200 OK")
	}
	if strings.Count(firstLine, "200") != 1 {
		t.Errorf("status code repeated: %q", firstLine)
	}
}

// TestHTTPTool_CharsetTranscoding pins yaah-ga0o.5: a latin-1 response
// body arrives in the result as UTF-8, the same normalization webfetch
// applies.
func TestHTTPTool_CharsetTranscoding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=ISO-8859-1")
		w.Write([]byte("caf\xe9 au lait"))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !strings.Contains(result, "café au lait") {
		t.Errorf("latin-1 body was not transcoded to UTF-8: %s", result)
	}
}

// TestHTTPTool_JSONPrettyPrinted pins yaah-ga0o.5: a JSON response body
// comes back indented, which is far easier for a model to read than one
// minified line.
func TestHTTPTool_JSONPrettyPrinted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"items":[1,2],"next":null}`))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !strings.Contains(result, "\"items\": [\n    1,\n    2\n  ]") {
		t.Errorf("JSON body was not pretty-printed: %s", result)
	}
}

// TestHTTPTool_MalformedJSONPassedThrough pins the fallback half of the
// pretty-print (yaah-ga0o.5): a body that does not parse as JSON under a
// JSON content type is returned verbatim, not an error.
func TestHTTPTool_MalformedJSONPassedThrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"broken": `))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	// formatHTTPResponse trims surrounding whitespace, so the assertion
	// is on the trimmed form.
	if !strings.Contains(result, `{"broken":`) {
		t.Errorf("malformed JSON body must pass through verbatim: %s", result)
	}
}

// TestHTTPTool_DeepJSONNotIndented pins the pretty-print bounds (Robin r1
// on yaah-ga0o.5): a small but deeply nested JSON body passes through
// raw, because json.Indent output grows with nesting depth and
// indenting untrusted content of unbounded depth is a memory hazard.
func TestHTTPTool_DeepJSONNotIndented(t *testing.T) {
	var deep strings.Builder
	for i := 0; i < 200; i++ {
		deep.WriteString("[")
	}
	deep.WriteString("1")
	for i := 0; i < 200; i++ {
		deep.WriteString("]")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(deep.String()))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if strings.Contains(result, "\n  [") {
		t.Errorf("a body nested 200 deep must not be indented: %s", result)
	}
	// The body is everything past the blank line separating it from the
	// headers; passed through raw it is byte-for-byte the sent JSON on a
	// single line.
	body := result[strings.LastIndex(result, "\n\n")+2:]
	if body != deep.String() {
		t.Errorf("deep body must pass through raw, got: %s", body)
	}
}

// TestHTTPTool_LargeJSONNotIndented pins the size half of the pretty-print
// bounds (Robin r1 on yaah-ga0o.5): a JSON body above
// jsonPrettyPrintMaxBytes is returned as received — the rendered result
// is capped at toolResultMaxBytes anyway, so indenting it is wasted work.
func TestHTTPTool_LargeJSONNotIndented(t *testing.T) {
	item := `{"id":1,"name":"aa","tags":["x","y"]},`
	body := "[" + strings.Repeat(item, 2000) + `{"id":2}]` // ~70 KiB
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !strings.Contains(result, `{"id":1,"name":"aa"`) {
		t.Errorf("large JSON body must pass through raw: %s", result)
	}
}

// binaryFixture is a payload whose leading bytes cannot read as UTF-8
// (the PNG magic) and which windows-1252 would rewrite: 0x89 maps to
// U+2030. It pins the charset gate (Robin r2): binary served without a
// Content-Type must round-trip byte-for-byte, not be transcoded by the
// undeclared-charset fallback.
var binaryFixture = append([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A},
	0x00, 0x00, 0x00, 0x0D, 'I', 'H', 'D', 'R', 0x80, 0x91, 0xA6, 0xFC, 0xFF)

// TestHTTPTool_BinaryBodyRoundTrips pins the passthrough half of the
// shared charset gate (Robin r2): binary bodies — declared
// application/octet-stream, or served with no Content-Type at all —
// reach the rendered result byte-for-byte.
func TestHTTPTool_BinaryBodyRoundTrips(t *testing.T) {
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

			ht := &HTTPTool{}
			result, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
			if err != nil {
				t.Fatalf("Execute() error: %v", err)
			}
			body := result[strings.LastIndex(result, "\n\n")+2:]
			if body != string(binaryFixture) {
				t.Errorf("binary body was rewritten:\n got %q\nwant %q", body, string(binaryFixture))
			}
		})
	}
}

// TestHTTPTool_UTF8WithoutCharsetUnchanged pins the windows-1252
// fallback bug (Robin r3): a textual body with no charset parameter and
// non-ASCII UTF-8 content must reach the result as the original UTF-8
// bytes. Handing undeclared bodies to charset.NewReader makes x/net's
// fallback decode them as windows-1252, turning "café" into "café"
// mojibake.
func TestHTTPTool_UTF8WithoutCharsetUnchanged(t *testing.T) {
	const payload = `{"name":"café","city":"Zürich"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(payload))
	}))
	defer srv.Close()

	ht := &HTTPTool{}
	result, err := ht.Execute(context.Background(), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	body := result[strings.LastIndex(result, "\n\n")+2:]
	if !strings.Contains(body, `"name": "café"`) || !strings.Contains(body, `"city": "Zürich"`) {
		t.Errorf("valid UTF-8 without a declared charset was rewritten:\n%s", body)
	}
}
