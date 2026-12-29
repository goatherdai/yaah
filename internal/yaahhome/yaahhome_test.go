package yaahhome

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDir(t *testing.T) {
	userHome := t.TempDir()
	relocatedHome := t.TempDir()
	tests := []struct {
		name        string
		yaahHome    string
		wantDir     string
		wantUserDir string
	}{
		{
			name:        "YAAH_HOME set is returned verbatim",
			yaahHome:    "relative/../yaah-home/",
			wantDir:     "relative/../yaah-home/",
			wantUserDir: userHome,
		},
		{
			name:        "empty YAAH_HOME falls back to the user home",
			yaahHome:    "",
			wantDir:     filepath.Join(userHome, ".yaah"),
			wantUserDir: userHome,
		},
		{
			name:        "UserDir ignores YAAH_HOME",
			yaahHome:    relocatedHome,
			wantDir:     relocatedHome,
			wantUserDir: userHome,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("YAAH_HOME", tc.yaahHome)
			t.Setenv("HOME", userHome)
			t.Setenv("USERPROFILE", userHome)

			got, err := Dir()
			if err != nil {
				t.Fatalf("Dir() error: %v", err)
			}
			if got != tc.wantDir {
				t.Errorf("Dir() = %q, want %q", got, tc.wantDir)
			}
			if got := DirOrEmpty(); got != tc.wantDir {
				t.Errorf("DirOrEmpty() = %q, want %q", got, tc.wantDir)
			}

			gotUser, err := UserDir()
			if err != nil {
				t.Fatalf("UserDir() error: %v", err)
			}
			if gotUser != tc.wantUserDir {
				t.Errorf("UserDir() = %q, want %q", gotUser, tc.wantUserDir)
			}
		})
	}

	t.Run("unresolvable home", func(t *testing.T) {
		t.Setenv("YAAH_HOME", "")
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		_, lookupErr := os.UserHomeDir()
		if lookupErr == nil {
			t.Skip("os.UserHomeDir still resolves with HOME and USERPROFILE empty")
		}

		_, err := Dir()
		if err == nil {
			t.Fatal("Dir() error = nil, want the home lookup failure")
		}
		unwrapped := errors.Unwrap(err)
		if unwrapped == nil || unwrapped.Error() != lookupErr.Error() {
			t.Errorf("Dir() error = %v, want it to wrap %v", err, lookupErr)
		}
		if got := DirOrEmpty(); got != "" {
			t.Errorf("DirOrEmpty() = %q, want empty on resolution failure", got)
		}
	})
}
