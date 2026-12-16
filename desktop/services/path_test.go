package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExpandHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		in   string
		want string
	}{
		{"~/Code/yaah", filepath.Join(home, "Code", "yaah")},
		{"  ~/Code/yaah  ", filepath.Join(home, "Code", "yaah")},
		{"~", home},
		{"/tmp/project", "/tmp/project"},
		{"relative/path", "relative/path"},
		{"", ""},
	}
	for _, tc := range tests {
		got, err := ExpandHome(tc.in)
		if err != nil {
			t.Fatalf("ExpandHome(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("ExpandHome(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
