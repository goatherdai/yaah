package dispatch

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestStrandedWorkdirDistinguishesAbsenceFromOtherErrors pins review finding
// L1: strandedWorkdir must return "" only for a CONFIRMED absence
// (fs.ErrNotExist). A permission or transient stat error must preserve the path
// so the residue is reported rather than silently skipped.
func TestStrandedWorkdirDistinguishesAbsenceFromOtherErrors(t *testing.T) {
	dir := t.TempDir()
	// An existing path is preserved.
	if got := strandedWorkdir(dir); got != dir {
		t.Errorf("strandedWorkdir(existing) = %q, want %q", got, dir)
	}
	// A confirmed absence is not residue.
	missing := filepath.Join(dir, "does-not-exist")
	if got := strandedWorkdir(missing); got != "" {
		t.Errorf("strandedWorkdir(missing) = %q, want empty", got)
	}
	// A non-ENOENT stat error preserves the path. A path with an embedded NUL
	// is invalid on every platform and fails with a non-ENOENT error.
	invalid := "x\x00y"
	if _, err := os.Stat(invalid); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Skipf("platform reports the NUL path as not-exist (%v); cannot exercise the non-ENOENT branch", err)
	}
	if got := strandedWorkdir(invalid); got != invalid {
		t.Errorf("strandedWorkdir(%q) = %q, want the path preserved on a non-ENOENT stat error", invalid, got)
	}
}
