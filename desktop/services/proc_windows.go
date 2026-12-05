//go:build windows

package services

import (
	"os/exec"
	"syscall"
)

// hideWindow suppresses the console window Windows would otherwise flash
// for every spawned sidecar (ADR-001 section 5). Unix builds have nothing
// to hide; see proc_other.go.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
