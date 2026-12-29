package services

import (
	"path/filepath"
	"strings"

	"github.com/goatherdai/yaah/internal/yaahhome"
)

// ExpandHome trims surrounding whitespace and expands a leading "~" or "~/"
// to the user's home directory. Other paths are returned unchanged.
func ExpandHome(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" || (p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`)) {
		return p, nil
	}
	home, err := yaahhome.UserDir()
	if err != nil {
		return "", err
	}
	if p == "~" {
		return home, nil
	}
	return filepath.Join(home, p[2:]), nil
}
