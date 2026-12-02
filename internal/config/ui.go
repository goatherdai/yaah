package config

// ui.go owns the `ui:` stanza — the terminal UI's persisted display
// preferences — and its writer.
//
// The transcript zoom level is the first of them, and it is written by the TUI
// itself every time the user changes it (yaah-t1m8): a display preference that
// resets on restart is the dead-knob class yaah-ukqp retired, one launch later.
// The write is a read-modify-write of the config file through yaml.Node, the
// splice internal/config/mcp.go already does for mcp_servers, so every other
// key, comment and section survives; unlike mcp.go's plain os.WriteFile it
// commits through a temp file and a rename (internal/atomicfile), because a
// config truncated by an interrupted write breaks every command, not just the
// TUI.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/goatherdai/yaah/internal/atomicfile"
	"gopkg.in/yaml.v3"
)

// UIConfig holds the TUI's persisted display preferences (`ui:` in config.yaml).
type UIConfig struct {
	// Zoom is the transcript zoom level the TUI opens at: 0 output, 1 summary,
	// 2 detail, 3 full, 4 everything (internal/tui/colors owns the ladder and
	// clamps the value on the way in).
	//
	// The zero value is a REAL rung (0, output), not "unset" — which is why
	// Load seeds the shipped default (1) from defaultConfig rather than relying
	// on the zero value: a config file that omits the key still reads 1. A
	// Config built by hand (tests, embedders) must therefore set Zoom
	// explicitly; nothing here can tell "absent" from "deliberately 0".
	// Spelled as a number because internal/config must not import the TUI's
	// colours package.
	Zoom int `yaml:"zoom"`
}

// SetUIZoom writes the transcript zoom level into the config file at path,
// preserving every other key, comment and the rest of the file's formatting.
//
// The value is written as given: the ladder's bounds belong to the TUI
// (colors.ClampLevel), which is where every caller gets the level from, and a
// value outside 0..4 clamps back into range on the next startup read anyway.
func SetUIZoom(path string, zoom int) error {
	doc, err := readConfigNode(path)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}

	mapping := doc.Content[0]
	if mapping.Kind != yaml.MappingNode {
		return fmt.Errorf("config root is not a mapping")
	}

	ui := findValueByKey(mapping, "ui")
	switch {
	case ui == nil:
		ui = &yaml.Node{Kind: yaml.MappingNode}
		mapping.Content = append(mapping.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "ui"},
			ui,
		)
	case isNullNode(ui):
		// `ui:` with nothing under it is an empty mapping, not an error: the
		// decoder reads it as "no preferences set".
		toMapping(ui)
	case ui.Kind != yaml.MappingNode:
		return fmt.Errorf("config key `ui` is not a mapping")
	}

	setIntKey(ui, "zoom", zoom)
	return writeConfigNodeAtomic(path, doc)
}

// writeConfigNodeAtomic marshals doc and replaces path with it atomically: a
// temp file in the same directory, synced and renamed over the target, so an
// interrupted write leaves either the old file or the complete new one and
// never a truncated config.
//
// It is the writeConfigNode mcp.go should be using; that file still writes in
// place (the migration is a separate follow-up, so its behaviour is unchanged
// here).
func writeConfigNodeAtomic(path string, doc *yaml.Node) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	tmp := f.Name()
	// Cleanup is explicit rather than deferred: once the replace is attempted
	// the temp file is the only copy of the new bytes, so a failed replace must
	// not delete the write (atomicfile.ReplaceError names the path). Every
	// failure before that point removes it — nothing has been delivered yet.
	discard := func(err error) error {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := f.Write(out); err != nil {
		return discard(fmt.Errorf("write config: %w", err))
	}
	// Sync before the rename: without it a crash can leave the renamed file
	// present but empty, which atomicity against interruption does not cover.
	if err := f.Sync(); err != nil {
		return discard(fmt.Errorf("write config: %w", err))
	}
	// CreateTemp makes the file 0600; the config file is user-readable like
	// every other file yaah writes.
	if err := f.Chmod(0o644); err != nil {
		return discard(fmt.Errorf("write config: %w", err))
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := atomicfile.Replace(tmp, path); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// setIntKey sets mapping[key] to the integer n. An existing pair is mutated in
// place so the key keeps its position and its comments (a value's trailing
// comment included); a missing key is appended, which keeps the surrounding
// mapping's order and comments intact.
func setIntKey(mapping *yaml.Node, key string, n int) {
	value := strconv.Itoa(n)
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		v := mapping.Content[i+1]
		// Mutate rather than swap in a fresh node: the node carries whatever
		// comment the user put beside the value. Reset the shape fields a
		// scalar does not use, so replacing a mapping/sequence with a number
		// cannot leave stale content behind.
		v.Kind = yaml.ScalarNode
		v.Tag = "!!int"
		v.Style = 0
		v.Value = value
		v.Content = nil
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: value},
	)
}

// isNullNode reports whether n is YAML's null: `ui:` with no value.
func isNullNode(n *yaml.Node) bool {
	return n.Kind == 0 || n.Tag == "!!null" || (n.Kind == yaml.ScalarNode && n.Value == "")
}

// toMapping turns a null node into an empty mapping in place, keeping any
// comment attached to the key.
func toMapping(n *yaml.Node) {
	n.Kind = yaml.MappingNode
	n.Tag = "!!map"
	n.Value = ""
	n.Style = 0
	n.Content = nil
}
