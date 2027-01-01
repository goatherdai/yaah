package yaah

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"

	"github.com/goatherdai/yaah/internal/tracestore"
)

// openTraceProfileStore opens a real trace store on a temp file — the same
// opener the composition root uses — for the profile tests in this package.
// The store stays open for the test and is closed by cleanup: the profile
// reader borrows the store the composition root opened and must never close
// it itself.
func openTraceProfileStore(t *testing.T) *kerneltrace.SQLiteTraceStore {
	t.Helper()
	store, err := tracestore.Open(tracestore.Config{DSN: filepath.Join(t.TempDir(), "trace.sqlite")})
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close(context.Background()) })
	return store
}

// TestSubagentTraceProfile pins the profile a failed dispatch is diagnosed
// with: one line per declared tool call, an "ok" line for a successful call,
// and the capture's error text when the call failed. Moved here from
// internal/agent/runner with the reader itself (yaah-jft9 part 5b).
func TestSubagentTraceProfile(t *testing.T) {
	store := openTraceProfileStore(t)

	owner := "sub-tester-sess-1"
	// Record declaration + capture pairs
	for i, name := range []string{"read", "edit", "bash"} {
		intent := owner + ":tool:" + string(rune('a'+i))
		declReceipt, _ := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
			AppendIntentID: intent,
			Groups: []kerneltrace.AppendGroup{{
				TraceOwnerID: owner,
				FactDrafts: []kerneltrace.RecordDraft{{
					Mode:      kerneltrace.Declaration,
					SchemaRef: "yaah.tool." + name + ".v1",
					KindLabel: name,
					Payload:   map[string]any{"tool": name, "args": `{"file":"test.go"}`},
				}},
			}},
		})
		captureIntent := owner + ":result:" + string(rune('a'+i))
		success := true
		errMsg := ""
		if name == "bash" {
			success = false
			errMsg = "permission denied"
		}
		store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
			AppendIntentID: captureIntent,
			Groups: []kerneltrace.AppendGroup{{
				TraceOwnerID:  owner,
				CausalParents: declReceipt.FactIDs,
				FactDrafts: []kerneltrace.RecordDraft{{
					Mode:      kerneltrace.Capture,
					SchemaRef: "yaah.tool." + name + ".v1.applied",
					KindLabel: name + ":result",
					Payload:   map[string]any{"success": success, "error": errMsg},
				}},
			}},
		})
	}

	profile := subagentTraceProfile(context.Background(), store, owner)
	if profile == "" {
		t.Fatal("profile should not be empty")
	}
	if !strings.Contains(profile, "read") {
		t.Error("profile should mention read")
	}
	if !strings.Contains(profile, "edit") {
		t.Error("profile should mention edit")
	}
	if !strings.Contains(profile, "bash") {
		t.Error("profile should mention bash")
	}
	if !strings.Contains(profile, "tool calls") {
		t.Error("profile should include tool count")
	}
	if !strings.Contains(profile, "error: permission denied") {
		t.Errorf("profile should include error message, got:\n%s", profile)
	}
}

// TestSubagentTraceProfile_CancelledCallIsNotAnError pins the profile line
// for a call that never ran: the capture carries the engine's explanation as
// error text, but the outcome wins, so the line reads "cancelled" instead of
// "error: context canceled" (yaah-77f1.3).
func TestSubagentTraceProfile_CancelledCallIsNotAnError(t *testing.T) {
	store := openTraceProfileStore(t)

	owner := "sub-tester-cancel"
	decl, err := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: owner + ":tool:1",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID: owner,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Declaration,
				SchemaRef: "yaah.tool.bash.v1",
				KindLabel: "bash",
				Payload:   map[string]any{"tool": "bash", "args": `{"command":"ls"}`},
			}},
		}},
	})
	if err != nil {
		t.Fatalf("append declaration: %v", err)
	}
	if _, err := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: owner + ":result:1",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  owner,
			CausalParents: decl.FactIDs,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: "yaah.tool.bash.v1.applied",
				KindLabel: "bash:result",
				Payload:   map[string]any{"tool": "bash", "outcome": "cancelled", "error": "context canceled"},
			}},
		}},
	}); err != nil {
		t.Fatalf("append capture: %v", err)
	}

	profile := subagentTraceProfile(context.Background(), store, owner)
	if !strings.Contains(profile, "cancelled") {
		t.Errorf("profile should read cancelled, got:\n%s", profile)
	}
	if strings.Contains(profile, "error: ") {
		t.Errorf("a cancelled call must not read as an error, got:\n%s", profile)
	}
}

func TestSubagentTraceProfile_NonexistentSession(t *testing.T) {
	store := openTraceProfileStore(t)

	profile := subagentTraceProfile(context.Background(), store, "nonexistent")
	if profile != "" {
		t.Errorf("profile for nonexistent session should be empty, got %q", profile)
	}
}

// TestSubagentTraceProfile_NilStore pins the tracing-off answer: the
// composition root passes the session store, which is nil when tracing never
// opened one, and a nil store yields no profile. The old file-existence probe
// went with the runner's own open — a missing store is no longer a file this
// layer stats, it is the nil the composition root hands over.
func TestSubagentTraceProfile_NilStore(t *testing.T) {
	profile := subagentTraceProfile(context.Background(), nil, "any")
	if profile != "" {
		t.Errorf("profile for a nil store should be empty, got %q", profile)
	}
}

// TestSubagentTraceProfile_UnpairedCallIsNoResult pins the profile a failed
// dispatch is diagnosed with (yaah-4nsi). The declaration is written when the
// call starts, so a call with no capture is a call whose result was never
// observed — in flight, killed, or its capture lost. The profile must say
// "no-result" rather than "ok" (the old default claimed success for a call that
// never returned) and must state the count beside a truthful total. Moved
// here from internal/agent/runner with the reader itself (yaah-jft9 part 5b).
func TestSubagentTraceProfile_UnpairedCallIsNoResult(t *testing.T) {
	store := openTraceProfileStore(t)

	owner := "sub-profile-1"
	// A call that returned.
	decl, err := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: owner + ":tool:1",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID: owner,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Declaration,
				SchemaRef: "yaah.tool.read.v1",
				KindLabel: "read",
				Payload:   map[string]any{"tool": "read", "args": `{"filePath":"a.go"}`},
			}},
		}},
	})
	if err != nil {
		t.Fatalf("append declaration: %v", err)
	}
	if _, err := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: owner + ":result:1",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  owner,
			CausalParents: decl.FactIDs,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: "yaah.tool.read.v1.applied",
				KindLabel: "read:result",
				Payload:   map[string]any{"tool": "read", "success": true, "duration": "1ms"},
			}},
		}},
	}); err != nil {
		t.Fatalf("append capture: %v", err)
	}
	// A call that declared itself and never returned.
	if _, err := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: owner + ":tool:2",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID: owner,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Declaration,
				SchemaRef: "yaah.tool.bash.v1",
				KindLabel: "bash",
				Payload:   map[string]any{"tool": "bash", "args": `{"command":"go build"}`},
			}},
		}},
	}); err != nil {
		t.Fatalf("append declaration: %v", err)
	}

	// A steering note the supervisor injected into this owner: a DECLARATION
	// that is not a tool call. Counting it would report a tool call the child
	// never made (kaah-4nsi), so the profile must ignore it.
	if _, err := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: owner + ":inject:1",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID: owner,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Declaration,
				SchemaRef: goatherd.SchemaSupervisorInject,
				KindLabel: "supervisor:inject",
				Payload:   map[string]any{"guidance": "watch your step"},
			}},
		}},
	}); err != nil {
		t.Fatalf("append supervisor inject: %v", err)
	}

	profile := subagentTraceProfile(context.Background(), store, owner)
	if profile == "" {
		t.Fatal("profile is empty; the trace exists and has tool calls")
	}
	for _, want := range []string{
		"2 tool calls, 1 with no result",
		"  T1 read  ok",
		"  T2 bash  no-result",
	} {
		if !strings.Contains(profile, want) {
			t.Errorf("profile is missing %q:\n%s", want, profile)
		}
	}
	if strings.Contains(profile, "  T2 bash  ok") {
		t.Errorf("an unpaired declaration reported as ok:\n%s", profile)
	}
	if strings.Contains(profile, "supervisor") {
		t.Errorf("a supervisor:inject declaration was counted as a tool call:\n%s", profile)
	}
}

// TestSubagentTraceProfile_LeavesStoreOpen pins the ownership contract: the
// store belongs to the composition root, which closes it with the session, so
// rendering a profile must not close it. The second profile is read from the
// same store; a reader that closed it would get a closed database and answer
// "".
func TestSubagentTraceProfile_LeavesStoreOpen(t *testing.T) {
	store := openTraceProfileStore(t)

	owner := "sub-profile-reuse"
	if _, err := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: owner + ":tool:1",
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID: owner,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Declaration,
				SchemaRef: "yaah.tool.read.v1",
				KindLabel: "read",
				Payload:   map[string]any{"tool": "read", "args": `{"filePath":"a.go"}`},
			}},
		}},
	}); err != nil {
		t.Fatalf("append declaration: %v", err)
	}

	first := subagentTraceProfile(context.Background(), store, owner)
	if first == "" {
		t.Fatal("first profile is empty; the trace exists and has a tool call")
	}
	second := subagentTraceProfile(context.Background(), store, owner)
	if second != first {
		t.Errorf("second profile = %q, want the same profile as the first (%q); the reader closed the borrowed store", second, first)
	}
}
