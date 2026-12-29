// Package yaahhome is the single owner of home-directory resolution. It
// imports only the standard library; every other package resolves the home
// through it, keeping this leaf free of dependency cycles.
package yaahhome

import (
	"fmt"
	"os"
	"path/filepath"
)

// Dir returns the yaah home directory: $YAAH_HOME when it is set and
// non-empty, otherwise <user home>/.yaah.
func Dir() (string, error) {
	if home := os.Getenv("YAAH_HOME"); home != "" {
		return home, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".yaah"), nil
}

// UserDir returns the user's real home directory. It is never overridden
// by $YAAH_HOME: the cross-tool ~/.agents directories stay in the real
// home even when the yaah home is relocated for a test or a sandbox.
func UserDir() (string, error) {
	return os.UserHomeDir()
}

// DirOrEmpty returns Dir() when it resolves, or "" when it does not.
// It is for OPTIONAL lookups (a themes directory, user context, discovered
// workflows or skills): a caller that cannot resolve the home skips that
// directory rather than falling back to a relative path in the working
// directory, and never fails the session for a missing optional feature.
// Callers that write state must call Dir and surface the error instead.
func DirOrEmpty() string {
	dir, err := Dir()
	if err != nil {
		return ""
	}
	return dir
}
