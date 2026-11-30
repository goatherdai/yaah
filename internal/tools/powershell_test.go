package tools

import (
	"context"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

// TestPowerShellTool_schemaDeclaresDefault pins the shared shell default and
// cap on the Windows tool too: bash and powershell share shellDefaultTimeout,
// so a change must not leave one schema stale (yaah-waxn.6 review).
func TestPowerShellTool_schemaDeclaresDefault(t *testing.T) {
	assertTimeoutDescription(t, (&PowerShellTool{}).Schema(),
		"default "+strconv.Itoa(int(shellDefaultTimeout/time.Second)),
		strconv.Itoa(shellMaxTimeoutSeconds))
}

func TestPowerShellTool_runsSimpleCommand(t *testing.T) {
	if psExecutable() == "" {
		t.Skip("no PowerShell available")
	}
	pt := &PowerShellTool{}
	result, err := pt.Execute(context.Background(), `{"command":"Write-Output hello"}`)
	if err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if !contains(result, "hello") {
		t.Errorf("expected 'hello' in result, got %q", result)
	}
}

func TestPowerShellTool_returnsErrorForEmptyCommand(t *testing.T) {
	pt := &PowerShellTool{}
	_, err := pt.Execute(context.Background(), `{"command":""}`)
	if err == nil {
		t.Fatal("expected error for empty command")
	}
}

func TestPowerShellTool_returnsErrorForInvalidJSON(t *testing.T) {
	pt := &PowerShellTool{}
	_, err := pt.Execute(context.Background(), `bad json`)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestPowerShellTool_isDangerous(t *testing.T) {
	pt := &PowerShellTool{}
	if !pt.IsDangerous(`{}`) {
		t.Error("PowerShellTool should be dangerous")
	}
}

// TestPsExecutable_neverReturnsMissingBinary guards the regression where
// psExecutable returned "powershell" unconditionally when pwsh was absent,
// causing TestPowerShellTool_runsSimpleCommand to fail instead of skip on
// machines without any PowerShell installed.
func TestPsExecutable_neverReturnsMissingBinary(t *testing.T) {
	got := psExecutable()
	if got == "" {
		return // neither binary installed; empty is correct
	}
	if _, err := exec.LookPath(got); err != nil {
		t.Errorf("psExecutable() = %q, but it is not on PATH: %v", got, err)
	}
}
