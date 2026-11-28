package yaah

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
)

// setTestTraceConfig points the trace-store config key at
// <traceDir>/trace.sqlite. The key is a file path, not a directory.
func setTestTraceConfig(t *testing.T, home, traceDir string) {
	t.Helper()
	configContent := `
agents:
  default:
    model: test/model
    goatherd_trace_path: ` + filepath.Join(traceDir, "trace.sqlite") + `
`
	os.WriteFile(filepath.Join(home, "config.yaml"), []byte(configContent), 0o644)
}

func seedTestTraceStore(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "trace.sqlite")
	store, err := kerneltrace.NewSQLiteTraceStore(path)
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	defer store.Close(context.Background())

	owner := "sess-123"

	// Turn start marker
	turnIntent := owner + ":turn:0"
	turnReceipt, _ := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: turnIntent,
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID: owner,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Declaration,
				SchemaRef: "yaah.execution.created.v1",
				KindLabel: "turn:created",
				Payload:   map[string]any{"turn": float64(0), "model": "test", "prompt": "run the tools"},
			}},
		}},
	})

	// Session context and assistant content are captured facts (yaah-o86).
	store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: owner + ":context",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  owner,
			CausalParents: turnReceipt.FactIDs,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: "yaah.session.context.v1",
				KindLabel: "session:context",
				Payload:   map[string]any{"system_prompt": "seed system", "cwd": "/tmp/seed", "model": "test", "config_digest": "sha256:seed"},
			}},
		}},
	})
	store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: owner + ":assistant",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  owner,
			CausalParents: turnReceipt.FactIDs,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: "yaah.message.assistant.v1",
				KindLabel: "assistant:message",
				Payload: map[string]any{
					"content":    "I will inspect the files.",
					"tool_calls": []map[string]any{{"id": "call-1", "type": "function", "function": map[string]any{"name": "ls", "arguments": "{}"}}},
				},
			}},
		}},
	})

	tools := []string{"ls", "read", "edit"}
	var lastFactIDs []string
	for i, name := range tools {
		intent := owner + ":tool:" + string(rune('a'+i))
		declReceipt, _ := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
			AppendIntentID: intent,
			Groups: []kerneltrace.AppendGroup{{
				TraceOwnerID:  owner,
				CausalParents: lastFactIDs,
				FactDrafts: []kerneltrace.RecordDraft{{
					Mode:      kerneltrace.Declaration,
					SchemaRef: "yaah.tool." + name + ".v1",
					KindLabel: name,
					Payload:   map[string]any{"tool": name, "args": `{}`},
				}},
			}},
		})
		capturePayload := map[string]any{"success": true, "duration": "1ms"}
		if i == 0 {
			capturePayload["tool_call_id"] = "call-1"
			capturePayload["output"] = "file one\n"
		}
		capture := owner + ":result:" + string(rune('a'+i))
		captReceipt, _ := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
			AppendIntentID: capture,
			Groups: []kerneltrace.AppendGroup{{
				TraceOwnerID:  owner,
				CausalParents: declReceipt.FactIDs,
				FactDrafts: []kerneltrace.RecordDraft{{
					Mode:      kerneltrace.Capture,
					SchemaRef: "yaah.tool." + name + ".v1.applied",
					KindLabel: name + ":result",
					Payload:   capturePayload,
				}},
			}},
		})
		lastFactIDs = captReceipt.FactIDs
	}

	// Turn complete marker — chain from the turn start, as the middleware
	// does (EndTurn cites the turn:created fact as its causal parent; the
	// profile resolves a turn's tokens through exactly that link).
	store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: owner + ":turn:0:done",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  owner,
			CausalParents: turnReceipt.FactIDs,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: "yaah.execution.completed.v1",
				KindLabel: "turn:completed",
				Payload:   map[string]any{"turn": float64(0), "success": true, "prompt_tokens": float64(5000), "completion_tokens": float64(200)},
			}},
		}},
	})

	// Also add a sub-agent trace
	subOwner := "sub-developer-sess-123-456"
	store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: "sub:tool:a",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID: subOwner,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Declaration,
				SchemaRef: "yaah.tool.read.v1",
				KindLabel: "read",
				Payload:   map[string]any{"tool": "read", "args": `{}`},
			}},
		}},
	})

	return path
}

func TestTraceList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)

	dir := filepath.Join(home, "traces")
	os.MkdirAll(dir, 0o755)
	setTestTraceConfig(t, home, dir)
	seedTestTraceStore(t, dir)

	var buf bytes.Buffer
	cmd := newGoatherdTraceListCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "sess-123") {
		t.Error("list should show sess-123")
	}
	if !strings.Contains(output, "sub-developer") {
		t.Error("list should show sub-developer session")
	}
}

func TestTraceShow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)

	dir := filepath.Join(home, "traces")
	os.MkdirAll(dir, 0o755)
	setTestTraceConfig(t, home, dir)
	seedTestTraceStore(t, dir)

	var buf bytes.Buffer
	cmd := newGoatherdTraceShowCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{"sess-123"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "sess-123") {
		t.Fatal("show should display session ID")
	}
	if !strings.Contains(output, "ls") {
		t.Error("show should display ls tool")
	}
	if !strings.Contains(output, "read") {
		t.Error("show should display read tool")
	}
	if !strings.Contains(output, "edit") {
		t.Error("show should display edit tool")
	}
	if !strings.Contains(output, "ok") {
		t.Error("show should display ok status")
	}
	if !strings.Contains(output, "assistant:") || !strings.Contains(output, "I will inspect the files.") {
		t.Errorf("show should display assistant content; got:\n%s", output)
	}
	if !strings.Contains(output, "output:") || !strings.Contains(output, "file one") {
		t.Errorf("show should display tool output bodies; got:\n%s", output)
	}
	if !strings.Contains(output, "Context:") || !strings.Contains(output, "/tmp/seed") {
		t.Errorf("show should display session context; got:\n%s", output)
	}
}

func TestTraceProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)

	dir := filepath.Join(home, "traces")
	os.MkdirAll(dir, 0o755)
	setTestTraceConfig(t, home, dir)
	seedTestTraceStore(t, dir)

	var buf bytes.Buffer
	cmd := newGoatherdTraceProfileCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{"sess-123"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "sess-123") {
		t.Fatal("profile should display session ID")
	}
	if !strings.Contains(output, "Tools:") {
		t.Error("profile should show tool count")
	}
	// The seeded turn:completed carries prompt_tokens=5000 and
	// completion_tokens=200, which the store canonicalizes to json.Number on
	// the way back out. Assert the rendered numbers so a reader that fails
	// to decode the canonical encoding (and silently reads zero) fails here,
	// not in a user's profile.
	if !strings.Contains(output, "5.0k + 200 tokens") {
		t.Errorf("profile should show the seeded token counts; got:\n%s", output)
	}
	if !strings.Contains(output, "SUCCESS") {
		t.Error("profile should show tool stats")
	}
	if !strings.Contains(output, "assistant") || !strings.Contains(output, "I will inspect the files.") {
		t.Errorf("profile should display assistant content; got:\n%s", output)
	}
	if !strings.Contains(output, "out") || !strings.Contains(output, "file one") {
		t.Errorf("profile should display tool output bodies; got:\n%s", output)
	}
}

func TestTraceProfileNoSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)

	dir := filepath.Join(home, "traces")
	os.MkdirAll(dir, 0o755)
	setTestTraceConfig(t, home, dir)

	store, err := kerneltrace.NewSQLiteTraceStore(filepath.Join(dir, "trace.sqlite"))
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	store.Close(context.Background())

	var buf bytes.Buffer
	cmd := newGoatherdTraceProfileCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "No trace sessions found") {
		t.Errorf("expected 'No trace sessions found', got %q", output)
	}
}

func TestTraceShowLatest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)

	dir := filepath.Join(home, "traces")
	os.MkdirAll(dir, 0o755)
	setTestTraceConfig(t, home, dir)
	seedTestTraceStore(t, dir)

	var buf bytes.Buffer
	cmd := newGoatherdTraceShowCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{"--latest"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "sess-123") {
		t.Fatal("show --latest should display session ID")
	}
}

func TestOpenGoatherdTraceStore_UsesConfigPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)

	// Write config with custom trace dir
	configContent := `
agents:
  default:
    model: test/model
    goatherd_trace_path: ` + filepath.Join(home, "custom-traces", "trace.sqlite") + `
`
	os.WriteFile(filepath.Join(home, "config.yaml"), []byte(configContent), 0o644)

	dir := filepath.Join(home, "custom-traces")
	os.MkdirAll(dir, 0o755)
	seedTestTraceStore(t, dir)

	store, err := openGoatherdTraceStore()
	if err != nil {
		t.Fatalf("openGoatherdTraceStore() error: %v", err)
	}
	defer store.Close(context.Background())

	// Verify we can read from it
	slice, err := store.ReadOwnerPrefix(context.Background(), kerneltrace.TrustedReadContext, "sess-123", 999, kerneltrace.ModeDeclarationsOnly)
	if err != nil {
		t.Fatalf("read error: %v", err)
	}
	if len(slice.OwnerPaths) == 0 {
		t.Error("should find sess-123 in custom trace dir")
	}
}

func TestCaptureStatus(t *testing.T) {
	tests := []struct {
		name    string
		success bool
		outcome string
		errMsg  string
		want    string
	}{
		{"ok", true, "", "", "ok"},
		{"error", false, "", "failed", "error"},
		{"pending_no_success", false, "", "", "pending"},
		// A cancelled call never ran: no success field, and an error text
		// that must not be read as the status (yaah-77f1.3).
		{"cancelled", false, "cancelled", "context canceled", "cancelled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Can't easily construct VisibleRecord, so test via the profile helper
			// which exercises captureStatus internally
			home := t.TempDir()
			t.Setenv("YAAH_HOME", home)
			dir := filepath.Join(home, "traces")
			os.MkdirAll(dir, 0o755)

			path := filepath.Join(dir, "trace.sqlite")
			store, _ := kerneltrace.NewSQLiteTraceStore(path)
			defer store.Close(context.Background())

			payload := map[string]any{"success": tt.success}
			if tt.outcome != "" {
				payload["outcome"] = tt.outcome
				if tt.outcome == "cancelled" {
					delete(payload, "success")
				}
			}
			if tt.errMsg != "" {
				payload["error"] = tt.errMsg
			}

			store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
				AppendIntentID: "test:decl:" + tt.name,
				Groups: []kerneltrace.AppendGroup{{
					TraceOwnerID: "owner",
					FactDrafts: []kerneltrace.RecordDraft{{
						Mode:      kerneltrace.Declaration,
						SchemaRef: "yaah.test.v1",
						KindLabel: "test",
						Payload:   map[string]any{},
					}},
				}},
			})
			store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
				AppendIntentID: "test:cap:" + tt.name,
				Groups: []kerneltrace.AppendGroup{{
					TraceOwnerID: "owner",
					FactDrafts: []kerneltrace.RecordDraft{{
						Mode:      kerneltrace.Capture,
						SchemaRef: "yaah.test.v1.applied",
						KindLabel: "test:result",
						Payload:   payload,
					}},
				}},
			})

			slice, _ := store.ReadOwnerPrefix(context.Background(), kerneltrace.TrustedReadContext, "owner", 999, kerneltrace.ModeBoth)
			for _, factID := range slice.FactIDs() {
				fact := slice.FactsByID[factID]
				if fact.GetEnvelope().Mode == kerneltrace.Capture {
					got := captureStatus(fact)
					if got != tt.want {
						t.Errorf("captureStatus = %q, want %q", got, tt.want)
					}
					break
				}
			}
		})
	}
}

func TestSortedKeys(t *testing.T) {
	m := map[string]bool{"c": true, "a": true, "b": true}
	got := sortedKeys(m)
	if len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Errorf("sortedKeys = %v, want [a b c]", got)
	}
}

func TestTruncateString(t *testing.T) {
	if got := truncateString("hello world", 5); got != "he..." {
		t.Errorf("truncateString = %q, want %q", got, "he...")
	}
	if got := truncateString("hi", 5); got != "hi" {
		t.Errorf("truncateString = %q, want %q", got, "hi")
	}
}

func TestFormatNum(t *testing.T) {
	tests := []struct {
		n    int
		want string
	}{
		{0, "0"},
		{42, "42"},
		{999, "999"},
		{1000, "1.0k"},
		{1500, "1.5k"},
		{10000, "10.0k"},
	}
	for _, tt := range tests {
		got := formatNum(tt.n)
		if got != tt.want {
			t.Errorf("formatNum(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestTraceRebuild(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	dir := filepath.Join(home, "traces")
	os.MkdirAll(dir, 0o755)
	setTestTraceConfig(t, home, dir)
	seedTestTraceStore(t, dir)

	var buf bytes.Buffer
	cmd := newGoatherdTraceRebuildCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{"sess-123"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	out := buf.String()
	for _, want := range []string{`"system_prompt": "seed system"`, `"role": "user"`, `"run the tools"`, `"role": "assistant"`, `"I will inspect the files."`, `"tool_call_id": "call-1"`, `"file one\n"`} {
		if !strings.Contains(out, want) {
			t.Errorf("rebuild missing %q; got:\n%s", want, out)
		}
	}
}
