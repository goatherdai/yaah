//go:build !windows

package services

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTerminalServiceCreateWriteOutputClose(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	dataCh := make(chan string, 64)
	exitCh := make(chan int, 1)
	svc := NewTerminalService(func(_ string, data string) {
		select {
		case dataCh <- data:
		default:
		}
	}, func(_ string, code int) {
		select {
		case exitCh <- code:
		default:
		}
	})
	t.Cleanup(svc.CloseAll)

	id, err := svc.Create(t.TempDir(), 80, 24)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := svc.Write(id, "echo hello_terminal\n"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	deadline := time.After(5 * time.Second)
	var out strings.Builder
	for !strings.Contains(out.String(), "hello_terminal") {
		select {
		case chunk := <-dataCh:
			out.WriteString(chunk)
		case <-deadline:
			t.Fatalf("timed out waiting for terminal output; got %q", out.String())
		}
	}
	if err := svc.Resize(id, 100, 30); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if err := svc.Close(id); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case <-exitCh:
	case <-time.After(5 * time.Second):
		t.Fatal("terminal did not exit after Close")
	}
	if err := svc.Write(id, "x"); err == nil {
		t.Fatal("Write after Close succeeded, want error")
	}
}

func TestTerminalServiceCloseForWorkspace(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	svc := NewTerminalService(nil, nil)
	t.Cleanup(svc.CloseAll)

	dirA := t.TempDir()
	dirB := t.TempDir()
	idA, err := svc.Create(filepath.Join(dirA, "."), 80, 24)
	if err != nil {
		t.Fatalf("Create A: %v", err)
	}
	idB, err := svc.Create(dirB, 80, 24)
	if err != nil {
		t.Fatalf("Create B: %v", err)
	}
	svc.CloseForWorkspace(dirA)
	if err := svc.Write(idA, "x"); err == nil {
		t.Fatal("Write to workspace A terminal succeeded after CloseForWorkspace")
	}
	if err := svc.Write(idB, "echo still_alive\n"); err != nil {
		t.Fatalf("Write to workspace B terminal failed: %v", err)
	}
}
