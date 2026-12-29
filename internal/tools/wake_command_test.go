package tools

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/commandgate"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/wake"
)

func TestWakeAssessCommand(t *testing.T) {
	wait := &WaitForTool{}
	watch := &WatchTool{}
	for _, tc := range []struct {
		name  string
		args  string
		watch bool
		want  commandgate.Verdict
	}{
		{name: "wait safe", args: `{"on":"command:echo hi"}`, want: commandgate.Allow},
		{name: "wait uncertain", args: `{"on":"command:echo $(id)"}`, want: commandgate.Ask},
		{name: "wait deny", args: `{"on":"command:rm -rf /"}`, want: commandgate.Deny},
		{name: "wait file", args: `{"on":"file:ci/green"}`, want: commandgate.Allow},
		{name: "wait malformed", args: `not-json`, want: commandgate.Ask},
		{name: "wait missing", args: `{}`, want: commandgate.Ask},
		{name: "watch safe", args: `{"action":"arm","on":"command:echo hi"}`, watch: true, want: commandgate.Allow},
		{name: "watch uncertain", args: `{"action":"arm","on":"command:echo $(id)"}`, watch: true, want: commandgate.Ask},
		{name: "watch deny", args: `{"action":"arm","on":"command:rm -rf /"}`, watch: true, want: commandgate.Deny},
		{name: "watch list", args: `{"action":"list"}`, watch: true, want: commandgate.Allow},
		{name: "watch cancel", args: `{"action":"cancel","id":"w1"}`, watch: true, want: commandgate.Allow},
		{name: "watch unknown", args: `{"action":"bogus"}`, watch: true, want: commandgate.Ask},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assessment := wait.AssessCommand(tc.args)
			if tc.watch {
				assessment = watch.AssessCommand(tc.args)
			}
			if assessment.Verdict != tc.want {
				t.Fatalf("verdict = %v, want %v (%+v)", assessment.Verdict, tc.want, assessment)
			}
		})
	}
}

func TestWaitForAssessCommandHandleResume(t *testing.T) {
	tool := &WaitForTool{}
	handle := wakeTestHandle(t, "command:echo $(id)")
	args, _ := json.Marshal(map[string]string{"handle": handle})
	if got := tool.AssessCommand(string(args)).Verdict; got != commandgate.Ask {
		t.Fatalf("handle resume verdict = %v, want Ask", got)
	}
	resource, ok := tool.PermissionResource(string(args))
	if !ok || resource != "echo $(id)" {
		t.Fatalf("handle resource = %q, %v; want exact command", resource, ok)
	}

	mismatched, _ := json.Marshal(map[string]string{"handle": handle, "on": "command:echo hi"})
	if got := tool.AssessCommand(string(mismatched)).Verdict; got != commandgate.Ask {
		t.Fatalf("mismatched handle verdict = %v, want Ask", got)
	}
}

func wakeTestHandle(t *testing.T, on string) string {
	t.Helper()
	m := wake.NewManager(wake.Options{Deps: wake.Deps{
		Now: time.Now,
		Exec: func(context.Context, string) (wake.ExecResult, error) {
			return wake.ExecResult{ExitCode: 1}, nil
		},
	}})
	defer m.Close()
	res, err := m.Wait(context.Background(), wake.WaitRequest{On: on, Timeout: time.Millisecond, Interval: time.Millisecond})
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if res.Handle == "" {
		t.Fatal("wait produced no handle")
	}
	return res.Handle
}

func TestWakePermissionResource(t *testing.T) {
	watch := &WatchTool{}
	wait := &WaitForTool{}
	if got, ok := watch.PermissionResource(`{"action":"arm","on":"command:git status --short"}`); !ok || got != "git status --short" {
		t.Fatalf("watch resource = %q, %v", got, ok)
	}
	if got, ok := watch.PermissionResource(`{"action":"list"}`); ok || got != "" {
		t.Fatalf("watch list resource = %q, %v; want name-only", got, ok)
	}
	if got, ok := wait.PermissionResource(`{"on":"file:ci/green"}`); ok || got != "" {
		t.Fatalf("file resource = %q, %v; want name-only", got, ok)
	}
}

type wakeCountingWorkspace struct {
	Workspace
	mu    sync.Mutex
	calls int
}

func (w *wakeCountingWorkspace) Shell() (string, string) { return "sh", "-c" }
func (w *wakeCountingWorkspace) Exec(context.Context, ExecRequest) (ExecResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls++
	return ExecResult{Stdout: "ok"}, nil
}
func (w *wakeCountingWorkspace) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.calls
}

func TestWakeDepsCommandGate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		command  string
		ctx      func(args string) context.Context
		wantCall bool
		wantErr  string
	}{
		{name: "safe needs no proof", command: "echo hi", wantCall: true},
		{name: "deny never reaches workspace", command: "rm -rf /", wantErr: "dangerous pattern"},
		{name: "uncertain needs proof", command: "echo $(id)", wantErr: "human approval"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := &wakeCountingWorkspace{}
			deps := NewWakeDeps(ws, nil, nil)
			_, err := deps.Exec(context.Background(), tc.command)
			if tc.wantErr == "" && err != nil {
				t.Fatalf("Exec: %v", err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
			if got := ws.count(); (got == 1) != tc.wantCall {
				t.Fatalf("workspace calls = %d, wantCall %v", got, tc.wantCall)
			}
		})
	}

	t.Run("exact wait grant", func(t *testing.T) {
		ws := &wakeCountingWorkspace{}
		args := `{"on":"command:echo $(id)"}`
		ctx := approvedCommandContext("call-wait", "wait_for", args)
		ctx = withWakeExecCall(ctx, "call-wait", "wait_for", args)
		if _, err := NewWakeDeps(ws, nil, nil).Exec(ctx, "echo $(id)"); err != nil {
			t.Fatalf("Exec with exact grant: %v", err)
		}
		if ws.count() != 1 {
			t.Fatalf("workspace calls = %d, want 1", ws.count())
		}
	})

	t.Run("watch digest is command bound", func(t *testing.T) {
		ws := &wakeCountingWorkspace{}
		deps := NewWakeDeps(ws, nil, nil)
		ctx := wake.WithWatchCommandApproval(context.Background(), wake.CommandDigest("echo $(id)"))
		if _, err := deps.Exec(ctx, "echo $(uname)"); err == nil {
			t.Fatal("mismatched watch digest executed a different command")
		}
		if _, err := deps.Exec(ctx, "echo $(id)"); err != nil {
			t.Fatalf("matching watch digest: %v", err)
		}
		if ws.count() != 1 {
			t.Fatalf("workspace calls = %d, want only matching command", ws.count())
		}
	})
}

func TestWakeToolsExecuteCommandGate(t *testing.T) {
	t.Run("watch deny is refused before arm", func(t *testing.T) {
		tool := &WatchTool{Manager: testWakeManager(t)}
		if _, err := tool.Execute(context.Background(), `{"action":"arm","on":"command:rm -rf /"}`); err == nil || !strings.Contains(err.Error(), "dangerous pattern") {
			t.Fatalf("error = %v, want terminal deny", err)
		}
		if got := len(tool.Manager.List()); got != 0 {
			t.Fatalf("armed watches = %d, want 0", got)
		}
	})

	t.Run("wait uncertain needs exact grant", func(t *testing.T) {
		tool := &WaitForTool{Manager: testWakeManager(t)}
		args := `{"on":"command:echo $(id)","timeout_seconds":1}`
		if _, err := tool.Execute(context.Background(), args); err == nil || !strings.Contains(err.Error(), "human approval") {
			t.Fatalf("error = %v, want approval refusal", err)
		}
		ctx := approvedCommandContext("call-wait-tool", "wait_for", args)
		if _, err := tool.Execute(ctx, args); err != nil {
			t.Fatalf("Execute with exact grant: %v", err)
		}
	})

	t.Run("watch uncertain grant is persisted", func(t *testing.T) {
		tool := &WatchTool{Manager: testWakeManager(t)}
		args := `{"action":"arm","on":"command:echo $(id)","id":"approved"}`
		if _, err := tool.Execute(context.Background(), args); err == nil {
			t.Fatal("watch armed without grant")
		}
		ctx := approvedCommandContext("call-watch-tool", "watch", args)
		if _, err := tool.Execute(ctx, args); err != nil {
			t.Fatalf("Execute with exact grant: %v", err)
		}
	})
}

func TestWakeLegacyAndNonCommandCompatibility(t *testing.T) {
	t.Run("legacy uncertain watch has no approval", func(t *testing.T) {
		ws := &wakeCountingWorkspace{}
		deps := NewWakeDeps(ws, nil, nil)
		if _, err := deps.Exec(context.Background(), "echo $(id)"); err == nil {
			t.Fatal("legacy unapproved uncertain command executed")
		}
		if ws.count() != 0 {
			t.Fatal("refused legacy command reached workspace")
		}
	})

	t.Run("non-command watch needs no command proof", func(t *testing.T) {
		tool := &WatchTool{Manager: testWakeManager(t)}
		if _, err := tool.Execute(context.Background(), `{"action":"arm","on":"file:*","id":"file-watch"}`); err != nil {
			t.Fatalf("file watch refused: %v", err)
		}
	})
}

func TestRecordingToolForwardsWakeResource(t *testing.T) {
	inner := &WaitForTool{}
	wrapped := NewRecordingTool(inner, nil)
	args := `{"on":"command:git status"}`
	resource, matched, hasExtractor := wrapped.ResourceExtractor(args)
	if !hasExtractor || !matched || resource != "git status" {
		t.Fatalf("forwarded resource = %q, matched %v, hasExtractor %v", resource, matched, hasExtractor)
	}
	var _ toolcontract.ResourceExtractorProvider = wrapped
}
