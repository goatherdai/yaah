package services

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// executable is the os.Executable seam; tests override it to cover the
// shipped-beside-the-app fallback without moving the test binary.
var executable = os.Executable

// ResolveYaahBinary finds the yaah engine binary the sidecars spawn
// (ADR-001 section 5): the YAAH_BIN override first, then PATH, then a
// binary shipped alongside the desktop app itself (appending .exe on
// Windows).
func ResolveYaahBinary() (string, error) {
	if bin := os.Getenv("YAAH_BIN"); bin != "" {
		if _, err := os.Stat(bin); err == nil {
			return bin, nil
		}
		return "", errors.New("YAAH_BIN points at a missing binary: " + bin)
	}
	if bin, err := exec.LookPath("yaah"); err == nil {
		return bin, nil
	}
	if exe, err := executable(); err == nil {
		name := "yaah"
		if runtime.GOOS == "windows" {
			name = "yaah.exe"
		}
		candidate := filepath.Join(filepath.Dir(exe), name)
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", errors.New("yaah binary not found: set YAAH_BIN, install yaah on PATH, or ship it beside the app")
}
