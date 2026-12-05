package runner

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"

	"github.com/goatherdai/yaah/internal/tracestore"
)

// TestSubagentTraceProfile_UnpairedCallIsNoResult pins the profile a failed
// dispatch is diagnosed with (yaah-4nsi). The declaration is written when the
// call starts, so a call with no capture is a call whose result was never
// observed — in flight, killed, or its capture lost. The profile must say
// "no-result" rather than "ok" (the old default claimed success for a call that
// never returned) and must state the count beside a truthful total.
func TestSubagentTraceProfile_UnpairedCallIsNoResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.sqlite")
	store, err := kerneltrace.NewSQLiteTraceStore(path)
	if err != nil {
		t.Fatalf("open trace store: %v", err)
	}
	defer store.Close(context.Background())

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

	profile := subagentTraceProfile(context.Background(), tracestore.Config{DSN: path}, owner)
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
