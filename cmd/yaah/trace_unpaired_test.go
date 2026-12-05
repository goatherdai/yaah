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

// openSeedStore opens the trace store the profile and show commands read.
func openSeedStore(t *testing.T, dir string) *kerneltrace.SQLiteTraceStore {
	t.Helper()
	store, err := kerneltrace.NewSQLiteTraceStore(filepath.Join(dir, "trace.sqlite"))
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { store.Close(context.Background()) })
	return store
}

// appendSeedFact appends one fact the way the trace middleware would and
// returns its fact ids, so a fixture can parent later facts to it.
func appendSeedFact(t *testing.T, store *kerneltrace.SQLiteTraceStore, owner, intent string, parents []string, mode kerneltrace.RecordMode, schema, kind string, payload map[string]any) []string {
	t.Helper()
	receipt, err := store.Append(context.Background(), kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		AppendIntentID: intent,
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  owner,
			CausalParents: parents,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      mode,
				SchemaRef: schema,
				KindLabel: kind,
				Payload:   payload,
			}},
		}},
	})
	if err != nil {
		t.Fatalf("append %s: %v", intent, err)
	}
	return receipt.FactIDs
}

// seedTurnAndOKCall writes the turn pair and one call that returned — the
// skeleton every fixture below shares.
func seedTurnAndOKCall(t *testing.T, store *kerneltrace.SQLiteTraceStore, owner string) {
	t.Helper()
	turn := appendSeedFact(t, store, owner, owner+":turn:0", nil, kerneltrace.Declaration, "yaah.execution.created.v1", "turn:created",
		map[string]any{"turn": float64(0), "model": "test", "prompt": "run the tools"})
	appendSeedFact(t, store, owner, owner+":turn:0:done", turn, kerneltrace.Capture, "yaah.execution.completed.v1", "turn:completed",
		map[string]any{"turn": float64(0), "success": true, "prompt_tokens": float64(100), "completion_tokens": float64(10)})
	decl := appendSeedFact(t, store, owner, owner+":tool:1", nil, kerneltrace.Declaration, "yaah.tool.read.v1", "read",
		map[string]any{"tool": "read", "args": `{"filePath":"a.go"}`})
	appendSeedFact(t, store, owner, owner+":result:1", decl, kerneltrace.Capture, "yaah.tool.read.v1.applied", "read:result",
		map[string]any{"tool": "read", "success": true, "duration": "1ms"})
}

// seedUnpairedTraceStore writes one session with a turn, one call that returned,
// and one call that declared itself and never returned — the shape a call that
// is still in flight (or was killed) has, now that the declaration is written
// when the call starts (yaah-4nsi).
func seedUnpairedTraceStore(t *testing.T, dir string) string {
	t.Helper()
	owner := "sess-unpaired"
	store := openSeedStore(t, dir)
	seedTurnAndOKCall(t, store, owner)

	// A call that declared itself and never returned.
	appendSeedFact(t, store, owner, owner+":tool:2", nil, kerneltrace.Declaration, "yaah.tool.bash.v1", "bash",
		map[string]any{"tool": "bash", "args": `{"command":"go build"}`})

	return owner
}

// seedCancelledTraceStore writes a turn, one call that returned, and one call
// the run cancelled: its capture carries outcome=cancelled and the engine's
// explanation as error text, with no success field at all (yaah-77f1.3).
func seedCancelledTraceStore(t *testing.T, dir string) string {
	t.Helper()
	owner := "sess-cancelled"
	store := openSeedStore(t, dir)
	seedTurnAndOKCall(t, store, owner)

	decl := appendSeedFact(t, store, owner, owner+":tool:2", nil, kerneltrace.Declaration, "yaah.tool.bash.v1", "bash",
		map[string]any{"tool": "bash", "args": `{"command":"go test"}`})
	appendSeedFact(t, store, owner, owner+":result:2", decl, kerneltrace.Capture, "yaah.tool.bash.v1.applied", "bash:result",
		map[string]any{"tool": "bash", "outcome": "cancelled", "duration": "2ms", "error": "context canceled"})

	return owner
}

// seedOutOfTurnTraceStore writes a tool declaration BEFORE any turn:created —
// a fact the profile's per-turn grouping has no home for.
func seedOutOfTurnTraceStore(t *testing.T, dir string) string {
	t.Helper()
	owner := "sess-out-of-turn"
	store := openSeedStore(t, dir)

	appendSeedFact(t, store, owner, owner+":tool:0", nil, kerneltrace.Declaration, "yaah.tool.glob.v1", "glob",
		map[string]any{"tool": "glob", "args": `{"pattern":"*.go"}`})
	seedTurnAndOKCall(t, store, owner)

	return owner
}

// TestTraceShow_UnpairedCallIsNoResult pins the `trace show` status column: a
// declaration with no capture has no result, and claiming "pending" (a state a
// completed run never leaves) was the old lie (yaah-4nsi).
func TestTraceShow_UnpairedCallIsNoResult(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	dir := filepath.Join(home, "traces")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	setTestTraceConfig(t, home, dir)
	owner := seedUnpairedTraceStore(t, dir)

	var buf bytes.Buffer
	cmd := newGoatherdTraceShowCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{owner})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "no-result") {
		t.Errorf("show should label the unpaired call no-result; got:\n%s", output)
	}
	if strings.Contains(output, "pending") {
		t.Errorf("show still claims a call is pending; an unpaired declaration means no result was observed; got:\n%s", output)
	}
	if !strings.Contains(output, "ok") {
		t.Errorf("show should still report the returned call as ok; got:\n%s", output)
	}
}

// TestTraceProfile_UnpairedCallLeavesTheRate pins the per-turn view: the
// unpaired row says no-result, the count states how many returned nothing, and
// the success rate's denominator counts verdict calls only so the percentage and
// the rows agree (yaah-4nsi).
func TestTraceProfile_UnpairedCallLeavesTheRate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	dir := filepath.Join(home, "traces")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	setTestTraceConfig(t, home, dir)
	owner := seedUnpairedTraceStore(t, dir)

	var buf bytes.Buffer
	cmd := newGoatherdTraceProfileCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{owner})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	output := buf.String()
	// Painted columns are padded cells, so collapse the whitespace before
	// matching: a row is a sequence of cells, not a string.
	collapsed := strings.Join(strings.Fields(output), " ")
	for _, want := range []string{
		"no-result",
		"Tools: 2 (1 returned no result)",
		"1/1 (100%)",
	} {
		if !strings.Contains(collapsed, want) {
			t.Errorf("profile is missing %q; got:\n%s", want, output)
		}
	}
	// One Tools row: the no-result caveat is folded into it rather than
	// repeated on a second row carrying the same total (yaah-4nsi review).
	if got := strings.Count(collapsed, "Tools: "); got != 1 {
		t.Errorf("profile has %d Tools rows, want one:\n%s", got, output)
	}
	// The per-tool table counts every call, so its CALLS column sums to the
	// header's total: the no-result bash call is a row, not a silent omission.
	for _, want := range []string{
		"TOOL CALLS NO RESULT CANCELLED SUCCESS AVG DUR",
		"bash 1 1 0",
		"read 1 0 0 100% 1ms",
	} {
		if !strings.Contains(collapsed, want) {
			t.Errorf("per-tool table is missing %q; got:\n%s", want, output)
		}
	}
	for _, forbidden := range []string{"1/2", "0/1"} {
		if strings.Contains(collapsed, forbidden) {
			t.Errorf("profile counts the no-result call in the success rate (%q); got:\n%s", forbidden, output)
		}
	}
}

// TestTraceProfile_CancelledCallIsCancelled pins the cancelled arm the profile
// was missing: a cancelled call renders "cancelled" instead of reporting the
// engine's explanation as an error, and it leaves the success rate's
// denominator the way `trace show` and the failed-dispatch profile already do
// (yaah-77f1.3).
func TestTraceProfile_CancelledCallIsCancelled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	dir := filepath.Join(home, "traces")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	setTestTraceConfig(t, home, dir)
	owner := seedCancelledTraceStore(t, dir)

	var buf bytes.Buffer
	cmd := newGoatherdTraceProfileCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{owner})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}

	output := buf.String()
	collapsed := strings.Join(strings.Fields(output), " ")
	if !strings.Contains(collapsed, "2ms cancelled") {
		t.Errorf("the profile should render the cancelled call as cancelled; got:\n%s", output)
	}
	if strings.Contains(collapsed, "error:") {
		t.Errorf("the cancelled call's explanation was reported as an error; got:\n%s", output)
	}
	if !strings.Contains(collapsed, "1/1 (100%)") {
		t.Errorf("the cancelled call should leave the rate's denominator; got:\n%s", output)
	}
	for _, forbidden := range []string{"1/2", "0/2"} {
		if strings.Contains(collapsed, forbidden) {
			t.Errorf("the cancelled call is counted in the success rate (%q); got:\n%s", forbidden, output)
		}
	}
	if !strings.Contains(collapsed, "Tools: 2 (1 cancelled)") {
		t.Errorf("the header should state the cancelled call beside the total; got:\n%s", output)
	}
	if !strings.Contains(collapsed, "bash 1 0 1") {
		t.Errorf("the per-tool table should count the cancelled call apart; got:\n%s", output)
	}
}

// TestTraceProfile_OutOfTurnDeclarationDropped pins the grouping contract: a
// tool declaration written before any turn:created has no turn to belong to, so
// the reader drops it without error rather than inventing a turn for it or
// failing the read (yaah-4nsi).
func TestTraceProfile_OutOfTurnDeclarationDropped(t *testing.T) {
	home := t.TempDir()
	t.Setenv("YAAH_HOME", home)
	dir := filepath.Join(home, "traces")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	setTestTraceConfig(t, home, dir)
	owner := seedOutOfTurnTraceStore(t, dir)

	var buf bytes.Buffer
	cmd := newGoatherdTraceProfileCmd()
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{owner})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() must not fail over an out-of-turn declaration: %v", err)
	}

	output := buf.String()
	collapsed := strings.Join(strings.Fields(output), " ")
	if strings.Contains(collapsed, "glob") {
		t.Errorf("an out-of-turn declaration was attributed to a turn; got:\n%s", output)
	}
	if !strings.Contains(collapsed, "Tools: 1") {
		t.Errorf("the in-turn call should still be counted; got:\n%s", output)
	}
}
