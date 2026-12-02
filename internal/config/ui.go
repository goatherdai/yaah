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
	"errors"
	"fmt"
	"io/fs"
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
// value outside 0..4 clamps back into range on the next startup read anyway. So
// the file keeps the number it was handed; clamping is a READ-side concern.
//
// The write is a read-modify-write of the whole document, so two yaah instances
// writing this file concurrently resolve last-writer-wins: the later commit
// carries its own view of every other key, and an edit the other instance made
// in between is lost. That is acceptable for a display preference written on a
// keypress — this is not a general-purpose config editor, and it is no
// substitute for editing the file by hand.
func SetUIZoom(path string, zoom int) error {
	doc, err := readConfigNode(path)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}

	mapping := doc.Content[0]
	if mapping.Kind != yaml.MappingNode {
		return fmt.Errorf("write config: the config root is not a mapping")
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
		return fmt.Errorf("write config: the config key `ui` is not a mapping")
	}

	setIntKey(ui, "zoom", zoom)
	// One prefix for everything this function refuses or fails with: the status
	// line the TUI paints reads "zoom 3 full — not saved: write config: <why>",
	// so a shape refusal and an I/O failure must not arrive spelled differently.
	if err := writeConfigNodeAtomic(path, doc); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// writeConfigNodeAtomic marshals doc and replaces path with it atomically: a
// temp file in the same directory, synced and renamed over the target, so an
// interrupted write never leaves a truncated config — the file holds either the
// old bytes or the complete new ones. That is CONTENT atomicity, not crash
// durability: the rename is not followed by a directory fsync, so a crash in
// that window can still leave the temp file orphaned beside the target (the gap
// is in internal/atomicfile and filed as a follow-up).
//
// The write preserves the target's IDENTITY instead of replacing it:
//
//   - A symlinked config.yaml is written THROUGH the link. Renaming over the
//     link path would put a regular file where the link was, quietly unhooking
//     a dotfiles setup on the first zoom keypress; mcp.go's os.WriteFile already
//     writes through a link, so this path must not regress it.
//   - An existing file keeps its permission bits. A config carrying provider
//     credentials is routinely 0600, and handing back a 0644 inode on every
//     keypress would loosen it; 0644 applies only when the file is created
//     fresh (CreateTemp's own 0600 would be too tight for the shared case).
//
// It is the writeConfigNode mcp.go should be using; that file still writes in
// place (the migration is a separate follow-up, so its behaviour is unchanged
// here).
func writeConfigNodeAtomic(path string, doc *yaml.Node) error {
	target, err := resolveWriteTarget(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	// The mode the committed file should carry: its own when it already exists,
	// else the 0644 every other file yaah writes gets.
	mode := fs.FileMode(0o644)
	if fi, statErr := os.Stat(target); statErr == nil {
		mode = fi.Mode().Perm()
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(target)+".tmp*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	// Cleanup is explicit rather than deferred: once the replace is attempted
	// the temp file is the only copy of the new bytes, so a failed replace must
	// not delete the write (atomicfile.ReplaceError names the path). Every
	// failure before that point removes it — nothing has been delivered yet.
	// A Close failure belongs here too (closing twice is harmless): the file is
	// caught mid-flight, so its bytes were never delivered.
	discard := func(err error) error {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := f.Write(out); err != nil {
		return discard(err)
	}
	// Sync before the rename: without it a crash can leave the renamed file
	// present but empty, which content atomicity against interruption does not
	// cover.
	if err := f.Sync(); err != nil {
		return discard(err)
	}
	if err := f.Chmod(mode); err != nil {
		return discard(err)
	}
	if err := f.Close(); err != nil {
		return discard(err)
	}
	// Not discarded on failure: at that point the temp file is the only copy of
	// the new bytes, and atomicfile.ReplaceError names it for recovery.
	return atomicfile.Replace(tmp, target)
}

// maxWriteTargetHops bounds the dangling-chain walk in resolveDanglingChain.
// 40 is the kernel's ELOOP convention (MAXSYMLINKS on the BSDs): a chain longer
// than that is treated as a cycle instead of followed forever.
const maxWriteTargetHops = 40

// resolveWriteTarget follows path through any symlink, so the write lands in the
// file the link points at and the link itself survives.
//
// filepath.EvalSymlinks fails on a path that does not exist, so the create-fresh
// case falls back to the literal path. A DANGLING link is the one shape where
// that fallback would destroy something: the rename would put a regular file
// where the link was. Its destination is read instead — that is where the link
// is meant to point, and writing it leaves the link intact and usable.
//
// That destination is the END of the chain, not one hop away. A dotfiles setup
// regularly points config.yaml at a tracked config.yaml that is ITSELF a link
// (to the per-machine file, say): resolving a single hop returns the
// intermediate link, and the rename then replaces that link with a regular file
// — the same identity loss, one link later. So the walk keeps reading links
// until the path is no longer one, or until its parent directory does not exist
// (which is the file the write is meant to create).
func resolveWriteTarget(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		// A link loop or an unreadable component: a rename here would either
		// fail or land somewhere unexpected, so refuse rather than guess.
		return "", err
	}
	return resolveDanglingChain(path)
}

// resolveDanglingChain walks a symlink chain whose end (or whose middle) does
// not exist — EvalSymlinks already refused the live case — and returns the first
// path in it that is not a symlink. That path may not exist either: then it is
// the file the write creates, and writeConfigNodeAtomic's MkdirAll supplies its
// parents.
//
// Relative link targets resolve against the LINK's own directory
// (filepath.Join(filepath.Dir(link), target)), which is what the kernel does and
// what a one-hop fallback already had to do.
//
// The walk is bounded and cycle-aware: revisiting a path, or exceeding
// maxWriteTargetHops, is an error rather than an infinite loop — and nothing has
// been written by then, so a refused chain leaves the filesystem untouched.
func resolveDanglingChain(path string) (string, error) {
	seen := make(map[string]bool, 4)
	current := path
	for hop := 0; hop <= maxWriteTargetHops; hop++ {
		current = filepath.Clean(current)
		if seen[current] {
			return "", fmt.Errorf("resolve %s: symlink cycle through %s", path, current)
		}
		seen[current] = true

		fi, err := os.Lstat(current)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			// Not a link — or a link under a parent that is missing, which
			// cannot be represented as a symlink either. This is the path the
			// write creates.
			return current, nil
		case err != nil:
			// An unreadable component: refuse rather than guess, exactly as
			// the EvalSymlinks failure above does.
			return "", err
		case fi.Mode()&os.ModeSymlink == 0:
			// The chain ends in something that exists and is not a link.
			return current, nil
		}

		dest, err := os.Readlink(current)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(filepath.Dir(current), dest)
		}
		current = dest
	}
	return "", fmt.Errorf("resolve %s: more than %d symlink hops (link cycle?)", path, maxWriteTargetHops)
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
