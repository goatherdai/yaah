package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveYaahBinary_envOverride(t *testing.T) {
	fake := filepath.Join(t.TempDir(), "yaah")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write fake bin: %v", err)
	}
	t.Setenv("YAAH_BIN", fake)
	got, err := ResolveYaahBinary()
	if err != nil {
		t.Fatalf("ResolveYaahBinary: %v", err)
	}
	if got != fake {
		t.Fatalf("got %q, want %q", got, fake)
	}
}

func TestResolveYaahBinary_envOverrideMissing(t *testing.T) {
	t.Setenv("YAAH_BIN", filepath.Join(t.TempDir(), "nope"))
	if _, err := ResolveYaahBinary(); err == nil {
		t.Fatal("missing YAAH_BIN override resolved successfully")
	}
}

func TestResolveYaahBinary_missingEverywhere(t *testing.T) {
	t.Setenv("YAAH_BIN", "")
	// A PATH without yaah and no binary beside the test executable.
	t.Setenv("PATH", t.TempDir())
	if _, err := ResolveYaahBinary(); err == nil {
		t.Fatal("expected error when yaah is nowhere to be found")
	}
}

func TestResolveYaahBinary_pathLookup(t *testing.T) {
	binDir := t.TempDir()
	fake := filepath.Join(binDir, "yaah")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write fake bin: %v", err)
	}
	t.Setenv("YAAH_BIN", "")
	t.Setenv("PATH", binDir)
	got, err := ResolveYaahBinary()
	if err != nil {
		t.Fatalf("ResolveYaahBinary: %v", err)
	}
	if got != fake {
		t.Fatalf("got %q, want %q", got, fake)
	}
}

func TestResolveYaahBinary_besideApp(t *testing.T) {
	appDir := t.TempDir()
	fake := filepath.Join(appDir, "yaah")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write fake bin: %v", err)
	}
	t.Setenv("YAAH_BIN", "")
	t.Setenv("PATH", t.TempDir())
	defer func(old func() (string, error)) { executable = old }(executable)
	executable = func() (string, error) { return filepath.Join(appDir, "yaah-desktop"), nil }
	got, err := ResolveYaahBinary()
	if err != nil {
		t.Fatalf("ResolveYaahBinary: %v", err)
	}
	if got != fake {
		t.Fatalf("got %q, want %q", got, fake)
	}
}
