// Package config loads and manages the yaah configuration file at
// ~/.yaah/config.yaml (or $YAAH_HOME/config.yaml if the env var is set).
//
// The config is intentionally minimal: providers, default model settings,
// and a few display preferences. Everything else lives in ~/.agents/ or
// the project's .agents/ directory.
package config

import (
	"path/filepath"

	"github.com/goatherdai/yaah/internal/yaahhome"
)

// ConfigPath returns the path to the yaah config file.
//
// Resolution order:
//  1. $YAAH_HOME/config.yaml (if YAAH_HOME is set and non-empty)
//  2. $HOME/.yaah/config.yaml (default)
func ConfigPath() (string, error) {
	dir, err := yaahhome.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yaml"), nil
}
