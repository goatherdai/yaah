//go:build !windows

package services

import "os/exec"

// hideWindow is a no-op outside Windows: only Windows flashes a console
// window for spawned children (ADR-001 section 5).
func hideWindow(cmd *exec.Cmd) {}
