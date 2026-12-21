package tools

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/goatherdai/yaah/internal/commandgate"
	"github.com/goatherdai/yaah/internal/process"
	"github.com/goatherdai/yaah/internal/toolcontract"
)

type commandGateWorkspace struct {
	Workspace
	mu       sync.Mutex
	requests []ExecRequest
}

func (w *commandGateWorkspace) Shell() (string, string) { return "sh", "-c" }

func (w *commandGateWorkspace) Exec(_ context.Context, req ExecRequest) (ExecResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.requests = append(w.requests, req)
	return ExecResult{Stdout: "ok\n"}, nil
}

func (w *commandGateWorkspace) callCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.requests)
}

func commandGateArgs(t *testing.T, command string) string {
	t.Helper()
	args, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	return string(args)
}

func approvedCommandContext(callID, name, args string) context.Context {
	ctx := toolcontract.WithToolCallID(context.Background(), callID)
	return toolcontract.WithApprovedCall(ctx, toolcontract.CallGrant{
		CallID: callID,
		Name:   name,
		Args:   args,
	})
}

func TestBashToolExecutionCommandGate(t *testing.T) {
	for _, tc := range []struct {
		name        string
		command     string
		grantArgs   string
		wantExec    bool
		wantErrPart string
	}{
		{name: "confident safe command needs no grant", command: "echo hi", wantExec: true},
		{name: "confident AST drops raw fallback false positive", command: "(grep halt internal/)", wantExec: true},
		{name: "uncertain command fails closed without grant", command: "echo $(id)", wantErrPart: "human approval"},
		{name: "uncertain command rejects different raw args", command: "echo $(id)", grantArgs: commandGateArgs(t, "echo $(uname)"), wantErrPart: "human approval"},
		{name: "uncertain command runs with exact grant", command: "echo $(id)", grantArgs: commandGateArgs(t, "echo $(id)"), wantExec: true},
		{name: "ungrouped remote power verb fails closed without grant", command: "ssh buildhost shutdown", wantErrPart: "human approval"},
		{name: "ungrouped remote power verb runs with exact grant", command: "ssh buildhost shutdown", grantArgs: commandGateArgs(t, "ssh buildhost shutdown"), wantExec: true},
		{name: "certain deny stays terminal with exact grant", command: "rm -rf /", grantArgs: commandGateArgs(t, "rm -rf /"), wantErrPart: "dangerous pattern"},
		{name: "certain deny wins over earlier power ambiguity", command: "(ssh host shutdown; docker exec c1 rm -rf /)", grantArgs: commandGateArgs(t, "(ssh host shutdown; docker exec c1 rm -rf /)"), wantErrPart: "dangerous pattern"},
		{name: "grouped remote executor stays terminal with exact grant", command: "(ssh buildhost 'rm -rf /')", grantArgs: commandGateArgs(t, "(ssh buildhost 'rm -rf /')"), wantErrPart: "dangerous pattern"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := &commandGateWorkspace{}
			tool := &BashTool{WS: ws}
			args := commandGateArgs(t, tc.command)
			ctx := context.Background()
			if tc.grantArgs != "" {
				ctx = approvedCommandContext("call-1", "bash", tc.grantArgs)
			}
			_, err := tool.Execute(ctx, args)
			if tc.wantExec && err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !tc.wantExec {
				if err == nil || !strings.Contains(err.Error(), tc.wantErrPart) {
					t.Fatalf("error = %v, want substring %q", err, tc.wantErrPart)
				}
			}
			if got := ws.callCount(); (got == 1) != tc.wantExec {
				t.Errorf("workspace executions = %d, wantExec %v", got, tc.wantExec)
			}
		})
	}
}

func TestBackgroundProcessAssessRestartUsesStoredCommand(t *testing.T) {
	mgr := process.NewManager()
	info, err := mgr.Start("echo $(id)", "planted")
	if err != nil {
		t.Fatalf("plant process: %v", err)
	}
	t.Cleanup(func() {
		_ = mgr.Stop(info.ID)
		_ = mgr.Close(context.Background())
	})
	tool := &BackgroundProcessTool{Manager: mgr}
	assessment := tool.AssessCommand(`{"action":"restart","id":"` + info.ID + `"}`)
	if assessment.Verdict != commandgate.Ask || !assessment.HumanOnly {
		t.Fatalf("restart assessment = %+v, want human-only ask for stored command", assessment)
	}
	var consent map[string]string
	if err := json.Unmarshal([]byte(assessment.ConsentArgs), &consent); err != nil {
		t.Fatalf("restart consent is not a JSON display payload: %v", err)
	}
	if consent["action"] != "restart" || consent["id"] != info.ID || consent["stored_command"] != "echo $(id)" {
		t.Fatalf("restart consent = %+v, want original call and stored command", consent)
	}
	if assessment := tool.AssessCommand(`{"action":"list"}`); assessment.Verdict != commandgate.Allow {
		t.Fatalf("list assessment = %+v, want allow", assessment)
	}
}

func TestBackgroundProcessCleanRestartConsentIsHumanOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test command uses POSIX sleep")
	}
	mgr := process.NewManager()
	info, err := mgr.Start("sleep 30", "clean-restart")
	if err != nil {
		t.Fatalf("plant process: %v", err)
	}
	t.Cleanup(func() { stopCommandGateProcesses(mgr) })
	tool := &BackgroundProcessTool{Manager: mgr}
	assessment := tool.AssessCommand(`{"action":"restart","id":"` + info.ID + `"}`)
	if assessment.Verdict != commandgate.Allow || !assessment.HumanOnly {
		t.Fatalf("clean restart assessment = %+v, want Allow with human-only consent", assessment)
	}
	var consent map[string]string
	if err := json.Unmarshal([]byte(assessment.ConsentArgs), &consent); err != nil {
		t.Fatalf("clean restart consent is not JSON: %v", err)
	}
	if consent["stored_command"] != "sleep 30" {
		t.Fatalf("clean restart consent = %+v, want stored sleep command", consent)
	}
}

func TestBackgroundProcessRestartGrant(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test commands use POSIX shell syntax")
	}

	t.Run("uncertain stored command needs exact grant and refusal does not stop", func(t *testing.T) {
		mgr := process.NewManager()
		info, err := mgr.Start("sleep 30; echo $(id)", "planted")
		if err != nil {
			t.Fatalf("plant process: %v", err)
		}
		t.Cleanup(func() { stopCommandGateProcesses(mgr) })
		tool := &BackgroundProcessTool{Manager: mgr}
		args := `{"action":"restart","id":"` + info.ID + `"}`

		if _, err := tool.Execute(context.Background(), args); err == nil || !strings.Contains(err.Error(), "human approval") {
			t.Fatalf("restart without grant error = %v, want human-approval refusal", err)
		}
		if got := mgr.Get(info.ID); got == nil || got.Status() != "running" {
			t.Fatalf("refused restart changed original process: %+v", got)
		}

		result, err := tool.Execute(approvedCommandContext("call-restart", "background_process", args), args)
		if err != nil {
			t.Fatalf("restart with exact grant: %v", err)
		}
		if !strings.Contains(result, "Process restarted as") {
			t.Fatalf("restart result = %q", result)
		}
		if got := mgr.Get(info.ID); got == nil || got.Status() != "stopped" {
			t.Fatalf("approved restart did not stop original process: %+v", got)
		}
	})

	t.Run("certain stored deny stays terminal with exact grant", func(t *testing.T) {
		mgr := process.NewManager()
		info, err := mgr.Start("sleep 30; mkfs", "planted")
		if err != nil {
			t.Fatalf("plant process: %v", err)
		}
		t.Cleanup(func() { stopCommandGateProcesses(mgr) })
		tool := &BackgroundProcessTool{Manager: mgr}
		args := `{"action":"restart","id":"` + info.ID + `"}`
		ctx := approvedCommandContext("call-restart", "background_process", args)
		if _, err := tool.Execute(ctx, args); err == nil || !strings.Contains(err.Error(), "dangerous pattern") {
			t.Fatalf("certain deny with grant error = %v", err)
		}
		if got := mgr.Get(info.ID); got == nil || got.Status() != "running" {
			t.Fatalf("denied restart changed original process: %+v", got)
		}
	})
}

func stopCommandGateProcesses(mgr *process.Manager) {
	for _, info := range mgr.List() {
		_ = mgr.Stop(info.ID)
	}
	_ = mgr.Close(context.Background())
}
