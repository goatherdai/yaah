package parity

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestNoInternalToolsBackEdges pins the package-family boundary the
// architecture review flagged. The engine (the loop and its pipeline) and the
// built-in tool surface are wired together by the composition root, not by
// importing each other:
//
//   - internal/tools must not import internal/agent (Stage 2); budget,
//     errorclassify, recovery and subagent were promoted out of internal/agent
//     to top-level internal/ (yaah-1098), so importing one of them is no
//     longer an agent-family violation and is governed by the layer matrix;
//     supervision was promoted the same way (yaah-z89y) but tools must still
//     not import the engine — the deny case below pins that, and tools reach
//     the engine's vocabulary through internal/supervisionapi;
//   - the loop and its middleware pipeline must not import internal/tools
//     (Stage 3);
//   - internal/observability must not import internal/providers (audit P7f):
//     telemetry is a leaf, and the stream wire shape it names lives in
//     internal/types;
//   - internal/memory must not import internal/observability (audit P7f):
//     storage never reaches up into telemetry — embed-failure counts cross
//     through the memory-owned EmbedFailureRecorder port the composition
//     root binds;
//   - the control plane must not import internal/tools either: the question
//     input shape lives in internal/toolcontract (yaah-jft9);
//   - the pipeline must not import internal/config: it is engine code and
//     takes its settings as values; the intent-loop defaults it applies are
//     its own (yaah-jft9);
//   - workflow/discover must not import internal/config: it needs only the
//     yaah home, which internal/yaahhome resolves (yaah-jft9);
//   - internal/config must not import internal/budget: it mirrors the
//     one number it needs, the iteration ceiling, under a test that keeps
//     the copies equal (yaah-jft9).
//   - internal/yaahhome must not import any internal package: it is the
//     stdlib-only owner of home-directory resolution;
//   - internal/config must not import internal/tracestore: config resolves
//     the trace backend and DSN as plain strings; callers build the store's
//     Config with tracestore.ConfigFrom (yaah-jft9);
//   - the pipeline must not import internal/tracestore: it is engine code
//     and must not open the trace store; the composition root opens it and
//     injects the sink (yaah-jft9);
//   - internal/agent/runner must not import internal/tracestore: the
//     composition root opens the store and injects the profile reader, so
//     the runner reads traces through that seam and never opens a store of
//     its own (yaah-jft9).
//
// internal/agent/runner is deliberately exempt from the package-family rules
// above: it is the composition layer that actually constructs the concrete
// built-in tools. Test files are exempt on both sides — they may use the real
// registry and role/service fixtures.
func TestNoInternalToolsBackEdges(t *testing.T) {
	prefix := "github.com/goatherdai/yaah/internal/"
	cases := []struct {
		glob   string
		banned string
		why    string
	}{
		{"../../internal/tools/*.go", prefix + "agent", "tools must not import the agent family"},
		{"../../internal/tools/*.go", prefix + "supervision", "tools must not import the supervision engine; the shared vocabulary (Firing, ErrBatchBusy, etc.) lives in internal/supervisionapi"},
		{"../../internal/agent/*.go", prefix + "tools", "the loop must not import the tool surface"},
		{"../../internal/agent/pipeline/*.go", prefix + "tools", "the pipeline must not import the tool surface"},
		{"../../internal/observability/*.go", prefix + "providers", "observability is a leaf tracing layer and must not depend on the provider clients; stream wire shapes come from internal/types"},
		{"../../internal/memory/*.go", prefix + "observability", "storage must not reach up into telemetry; embed-failure counts go through the memory-owned EmbedFailureRecorder port"},
		{"../../internal/yaahhome/*.go", prefix[:len(prefix)-1], "yaahhome is the stdlib-only owner of home resolution and must not import any internal package"},
		{"../../internal/control/*.go", prefix + "tools", "the control plane must not import the tool surface; the question input shape lives in internal/toolcontract"},
		{"../../internal/agent/pipeline/*.go", prefix + "config", "the pipeline is engine code and must not depend on the config shape; it takes its settings as values"},
		{"../../internal/workflow/discover/*.go", prefix + "config", "workflow discovery needs only the yaah home, which internal/yaahhome resolves"},
		{"../../internal/config/*.go", prefix + "budget", "config must not import internal/budget; the iteration ceiling it mirrors is pinned to budget.SchemaMaxIterations by test"},
		{"../../internal/config/*.go", prefix + "tracestore", "config resolves the trace backend and DSN as plain strings; callers build the store's Config with tracestore.ConfigFrom"},
		{"../../internal/agent/pipeline/*.go", prefix + "tracestore", "the pipeline is engine code and must not open the trace store; the composition root opens it and injects the sink (yaah-jft9)"},
		{"../../internal/agent/runner/*.go", prefix + "tracestore", "the runner must not open the trace store; the composition root injects the profile reader alongside the sink (yaah-jft9)"},
	}
	for _, tc := range cases {
		files, err := filepath.Glob(tc.glob)
		if err != nil {
			t.Fatalf("list %s: %v", tc.glob, err)
		}
		if len(files) == 0 {
			t.Fatalf("no files matched %s", tc.glob)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", name, err)
			}
			for _, imp := range f.Imports {
				path, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatalf("unquote import in %s: %v", name, err)
				}
				if path == tc.banned || strings.HasPrefix(path, tc.banned+"/") {
					t.Errorf("%s imports %s; %s", name, path, tc.why)
				}
			}
		}
	}
}
