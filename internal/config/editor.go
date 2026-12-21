package config

// editor.go holds the small exported seams the desktop config editor needs from
// the config package: a data-oriented load (config.Load reads ConfigPath and
// cannot be pointed at a candidate), and the atomic node writer that ui.go
// already uses internally.

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// LoadFromBytes parses configuration data entirely in memory with the same
// defaults, decoding, load-time validation and normalization as Load. Empty
// data yields the built-in defaults, matching Load's missing-file branch.
//
// Advisory unknown/retired/legacy-key warnings are omitted: a config editor
// validating a candidate before replacing the live file should not narrate
// them to stderr. The decode and validation pipeline itself is shared with
// Load, so future startup checks automatically apply to editor candidates.
// This function never reads or writes the live config file.
func LoadFromBytes(data []byte) (*Config, error) {
	cfg, err := decodeConfig(data, false)
	if err != nil {
		return nil, fmt.Errorf("cannot parse config: %w", err)
	}
	return cfg, nil
}

// WriteConfigNodeAtomic marshals doc and replaces path with it atomically,
// preserving an existing file's permission bits and writing through symlinks.
// It is the exported seam over writeConfigNodeAtomic for callers outside the
// config package (the desktop config editor).
func WriteConfigNodeAtomic(path string, doc *yaml.Node) error {
	return writeConfigNodeAtomic(path, doc)
}
