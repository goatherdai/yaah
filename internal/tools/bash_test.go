package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/types"
)

// TestShellTool_RunsInValidatorWorkDir pins the change that makes isolated
// sub-agents work: the shell tool executes in the validator's WorkDir rather
// than the process cwd.
func TestShellTool_RunsInValidatorWorkDir(t *testing.T) {
	dir := t.TempDir()
	pv := &PathValidator{WorkDir: dir}

	var (
		result string
		err    error
	)
	if runtime.GOOS == "windows" {
		result, err = (&PowerShellTool{PV: pv}).Execute(context.Background(), `{"command":"(Get-Location).Path"}`)
	} else {
		result, err = (&BashTool{PV: pv}).Execute(context.Background(), `{"command":"pwd"}`)
	}
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	got := strings.TrimSpace(result)
	gotReal, errA := filepath.EvalSymlinks(got)
	wantReal, errB := filepath.EvalSymlinks(dir)
	if errA == nil && errB == nil {
		if !strings.EqualFold(gotReal, wantReal) {
			t.Errorf("shell cwd = %q, want %q", gotReal, wantReal)
		}
		return
	}
	if !strings.EqualFold(filepath.Clean(got), filepath.Clean(dir)) {
		t.Errorf("shell cwd = %q, want %q", got, dir)
	}
}

// TestShellTool_NoWorkDirUsesProcessCwd pins the default: with no WorkDir the
// shell runs in the process working directory, preserving existing behaviour.
func TestShellTool_NoWorkDirUsesProcessCwd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sh")
	}
	bt := &BashTool{}
	result, err := bt.Execute(context.Background(), `{"command":"pwd"}`)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Skipf("cannot determine cwd: %v", err)
	}
	gotReal, errA := filepath.EvalSymlinks(strings.TrimSpace(result))
	wantReal, errB := filepath.EvalSymlinks(wd)
	if errA == nil && errB == nil && gotReal != wantReal {
		t.Errorf("shell cwd = %q, want process cwd %q", gotReal, wantReal)
	}
}

func TestBashTool_runsSimpleCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sh")
	}
	bt := &BashTool{}
	result, err := bt.Execute(context.Background(), `{"command":"echo hello"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if result != "hello\n" {
		t.Errorf("result = %q, want %q", result, "hello\n")
	}
}

func TestBashTool_rejectsDangerousCommands(t *testing.T) {
	bt := &BashTool{}
	for _, cmd := range []string{
		`{"command":"rm -rf /"}`,
		`{"command":"shutdown"}`,
		`{"command":"reboot"}`,
		`{"command":"mkfs"}`,
		`{"command":"dd if=/dev/zero"}`,
	} {
		t.Run(cmd, func(t *testing.T) {
			_, err := bt.Execute(context.Background(), cmd)
			if err == nil {
				t.Errorf("expected error for dangerous command: %s", cmd)
			}
		})
	}
}

// TestBashTool_runsReadOnlyDataThatLooksDangerous is yaah-0lx8's headline: the
// vocabulary of a read-only command's arguments is data, so the command runs
// instead of being refused for containing deny-list words.
func TestBashTool_runsReadOnlyDataThatLooksDangerous(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sh")
	}
	bt := &BashTool{}
	const payload = "rm -rf /; mkfs -t ext4 /dev/sda; shutdown -h now; halt"
	result, err := bt.Execute(context.Background(), `{"command":"echo '`+payload+`'"}`)
	if err != nil {
		t.Fatalf("Execute() of a read-only command with scary arguments: %v", err)
	}
	if strings.TrimSpace(result) != payload {
		t.Errorf("result = %q, want %q", result, payload)
	}

	// Print-only sed is a read: reading a file is not editing it.
	if _, err := bt.Execute(context.Background(), `{"command":"sed -n 's|halt|x|p' /dev/null"}`); err != nil {
		t.Fatalf("Execute() of print-only sed: %v", err)
	}
}

func TestBashTool_returnsErrorForEmptyCommand(t *testing.T) {
	bt := &BashTool{}
	_, err := bt.Execute(context.Background(), `{"command":""}`)
	if err == nil {
		t.Fatal("expected error for empty command")
	}
}

func TestBashTool_returnsErrorForInvalidJSON(t *testing.T) {
	bt := &BashTool{}
	_, err := bt.Execute(context.Background(), `not json`)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestBashTool_isDangerous(t *testing.T) {
	bt := &BashTool{}
	if !bt.IsDangerous(`{}`) {
		t.Error("BashTool should be dangerous")
	}
}

// TestBashTool_defaultTimeoutCoversGates pins yaah-waxn.6: the old 30s
// default killed go build/test gates that p95 at 69s in the 2026-11-29 trace
// audit.
func TestBashTool_defaultTimeoutCoversGates(t *testing.T) {
	if shellDefaultTimeout < 120*time.Second {
		t.Fatalf("shellDefaultTimeout = %s, want at least 120s", shellDefaultTimeout)
	}
}

// TestBashTool_schemaDeclaresDefault keeps the schema text in step with the
// constants above, so the model is told the real default and cap.
func TestBashTool_schemaDeclaresDefault(t *testing.T) {
	assertTimeoutDescription(t, (&BashTool{}).Schema(),
		"default "+strconv.Itoa(int(shellDefaultTimeout/time.Second)),
		strconv.Itoa(shellMaxTimeoutSeconds))
}

// TestResolveShellTimeout pins the shared default and clamp, including the
// oversized request that would wrap negative if multiplied before clamping.
func TestResolveShellTimeout(t *testing.T) {
	tests := []struct {
		name      string
		requested int
		want      time.Duration
	}{
		{"unset uses default", 0, shellDefaultTimeout},
		{"negative uses default", -5, shellDefaultTimeout},
		{"explicit seconds", 1, time.Second},
		{"above cap clamps", 900, shellMaxTimeoutSeconds * time.Second},
		{"max int clamps without wrapping", int(^uint(0) >> 1), shellMaxTimeoutSeconds * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveShellTimeout(tt.requested); got != tt.want {
				t.Errorf("resolveShellTimeout(%d) = %s, want %s", tt.requested, got, tt.want)
			}
		})
	}
}

// assertTimeoutDescription checks the timeout field's schema text. Bash and
// powershell share shellDefaultTimeout, so both schemas must be pinned.
func assertTimeoutDescription(t *testing.T, raw json.RawMessage, want ...string) {
	t.Helper()
	var schema struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	desc := schema.Properties["timeout"].Description
	for _, fragment := range want {
		if !strings.Contains(desc, fragment) {
			t.Errorf("timeout description = %q, want it to contain %q", desc, fragment)
		}
	}
}

// TestShellTimeoutError_omitsHintAtCap pins the at-cap case: when the caller
// already used the 600s maximum there is nothing to extend to, so the error
// must not tell the model to retry with a larger timeout.
func TestShellTimeoutError_omitsHintAtCap(t *testing.T) {
	below := shellTimeoutError("bash", time.Second)
	if below.MaxSeconds != shellMaxTimeoutSeconds || below.AtCap {
		t.Fatalf("below cap = %+v, want MaxSeconds %d and AtCap false", below, shellMaxTimeoutSeconds)
	}
	if !strings.Contains(below.Error(), "retry with timeout=<seconds>") {
		t.Errorf("below cap error = %q, want the retry hint", below.Error())
	}

	atCap := shellTimeoutError("powershell", shellMaxTimeoutSeconds*time.Second)
	if atCap.MaxSeconds != shellMaxTimeoutSeconds || !atCap.AtCap {
		t.Fatalf("at cap = %+v, want MaxSeconds %d and AtCap true", atCap, shellMaxTimeoutSeconds)
	}
	if strings.Contains(atCap.Error(), "retry with timeout") {
		t.Errorf("at cap error = %q, must not offer an impossible extension", atCap.Error())
	}
	if got, want := atCap.Error(), "powershell: timed out after 10m0s (max 600 seconds)"; got != want {
		t.Errorf("at cap error = %q, want %q", got, want)
	}
}

// TestBashTool_timeoutNamesOverride checks the error path a model hits when a
// gate runs long: it must name the limit and the way to extend it.
//
// The command uses `exec` so the shell is replaced by sleep and the deadline
// kills the process directly. A shell that spawns a child is a separate
// process-group problem (see the follow-up filed from yaah-waxn.6).
func TestBashTool_timeoutNamesOverride(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sh")
	}
	bt := &BashTool{}
	start := time.Now()
	_, err := bt.Execute(context.Background(), `{"command":"exec sleep 5","timeout":1}`)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("timeout returned after %s, want the direct child killed near 1s", elapsed)
	}
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if !errors.Is(err, ToolTimeoutError{}) {
		t.Fatalf("error = %v, want ToolTimeoutError", err)
	}
	msg := err.Error()
	for _, want := range []string{"timed out after 1s", "retry with timeout=<seconds>", "max 600"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error = %q, want it to contain %q", msg, want)
		}
	}
}

// TestBashTool_timeoutKillsShellChildren pins yaah-waxn.7 at the tool seam:
// the shell forks sleep instead of exec'ing it, so the old direct-child kill
// left sleep holding the output pipe and Execute returned ~5s for a 1s limit.
func TestBashTool_timeoutKillsShellChildren(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sh")
	}
	bt := &BashTool{}
	start := time.Now()
	_, err := bt.Execute(context.Background(), `{"command":"sleep 5 & wait","timeout":1}`)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("Execute returned after %s, want the process group killed near 1s", elapsed)
	}
	if !errors.Is(err, ToolTimeoutError{}) {
		t.Fatalf("error = %v, want ToolTimeoutError", err)
	}
}

// TestBashTool_ReportsShellMutationFact pins yaah-0sev: the shell tool reports
// whether its command may have changed the workspace, so the intent-loop can
// count shell-driven work without treating every bash call as progress.
func TestShellMutationClassification(t *testing.T) {
	for _, tc := range []struct {
		command string
		want    bool
	}{
		{"rm -f x.go", true},
		{"git add -A && git commit -m x", true},
		{"git push origin main", true},
		{"sed -i 's/a/b/' x.go", true},
		{"gh pr view 597 --json comments", false},
		{"git status --porcelain", false},
	} {
		t.Run(tc.command, func(t *testing.T) {
			args, err := json.Marshal(map[string]any{"command": tc.command})
			if err != nil {
				t.Fatal(err)
			}
			if got := shellMayMutate(string(args)); got != tc.want {
				t.Errorf("shellMayMutate(%q) = %v, want %v", tc.command, got, tc.want)
			}
		})
	}
}

// metaOnlyWorkspace refuses every execution: the supervision-fact test must
// never run a real shell command on the developer's machine.
type metaOnlyWorkspace struct{ Workspace }

func (metaOnlyWorkspace) Shell() (string, string) { return "sh", "-c" }

func (metaOnlyWorkspace) Exec(context.Context, ExecRequest) (ExecResult, error) {
	return ExecResult{ExitCode: -1}, errors.New("exec disabled in test")
}

// TestBashTool_ReportsShellMutationFact pins the seam from the tool to the
// intent-loop without executing anything: BashTool.Execute sets the fact on
// the supervision sink before handing the command to the workspace.
func TestBashTool_ReportsShellMutationFact(t *testing.T) {
	for _, tc := range []struct {
		command string
		want    bool
	}{
		{"rm -f x.go", true},
		{"git status --porcelain", false},
	} {
		t.Run(tc.command, func(t *testing.T) {
			meta := map[string]any{}
			ctx := WithSupervisionMeta(context.Background(), &meta)
			bt := &BashTool{WS: metaOnlyWorkspace{}}
			args, err := json.Marshal(map[string]any{"command": tc.command, "timeout": 1})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := bt.Execute(ctx, string(args)); err == nil {
				t.Fatal("the stub workspace was expected to refuse execution")
			}
			got, ok := meta[types.SupervisionKeyShellMayMutate].(bool)
			if !ok || got != tc.want {
				t.Errorf("shell_may_mutate = %v (present %v), want %v", got, ok, tc.want)
			}
		})
	}
}

// TestPowerShellMutationClassification pins native PowerShell write cmdlets,
// which the POSIX shell classifier does not recognize.
func TestPowerShellMutationClassification(t *testing.T) {
	for _, tc := range []struct {
		command string
		want    bool
	}{
		{"Set-Content -Path x.go -Value 'a'", true},
		{"Remove-Item -Recurse .scratch", true},
		{"Get-Content x.go", false},
	} {
		t.Run(tc.command, func(t *testing.T) {
			if got := powershellMayMutate(tc.command); got != tc.want {
				t.Errorf("powershellMayMutate(%q) = %v, want %v", tc.command, got, tc.want)
			}
		})
	}
}
