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
	"strings"

	"github.com/goatherdai/yaah/internal/atomicfile"
	"gopkg.in/yaml.v3"
)

// UIConfig holds the TUI's persisted display preferences (`ui:` in config.yaml).
type UIConfig struct {
	// Zoom is the transcript zoom level the TUI opens at: 0 output, 1 summary,
	// 2 detail, 3 full. Four rungs; the fifth ("everything", full tool results
	// read from the spill file) was retired in yaah-fhot, so a file written by
	// an older build can hold a 4 that no longer names a rung — ClampUIZoom
	// folds it to the top on read, which is also what the TUI does.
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

// The ladder's bounds, spelled as data: internal/config is a leaf the TUI
// imports, so it cannot name colors.MaxLevel, and the TUI's resolver clamps
// with the same numbers (colors.ClampLevel). A test pins the two against each
// other (cmd/yaah/tui_zoom_test.go), because duplicated bounds drift silently
// — the config layer would keep honouring a rung the ladder had already
// retired.
const (
	minUIZoom = 0
	maxUIZoom = 3
)

// ClampUIZoom folds n into the ladder's bounds (0..3). Read-side only: a
// hand-edited `zoom: 9` or a file written by a build that still had the fifth
// rung decodes into a level the TUI can paint, instead of being refused — a
// display preference never fails a session (unlike `theme:`).
func ClampUIZoom(n int) int {
	switch {
	case n < minUIZoom:
		return minUIZoom
	case n > maxUIZoom:
		return maxUIZoom
	}
	return n
}

// SetUIZoom writes the transcript zoom level into the config file at path,
// preserving every other key, comment and the rest of the file's formatting.
//
// The value is written as given: the ladder's bounds belong to the TUI
// (colors.ClampLevel), which is where every caller gets the level from, and a
// value outside 0..3 clamps back into range on the next startup read anyway
// (ClampUIZoom here, colors.ClampLevel again in the resolver). So the file
// keeps the number it was handed; clamping is a READ-side concern.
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

// maxWriteTargetHops bounds the symlink budget of the dangling walk in
// resolveDanglingChain. 40 is the kernel's ELOOP convention (MAXSYMLINKS on the
// BSDs): a chain longer than that is treated as a cycle instead of followed
// forever. The budget covers the WHOLE component walk, not one hop per
// iteration of a link-to-link chase.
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

// resolveDanglingChain resolves a path whose end — or one of whose middle
// components — does not exist (EvalSymlinks already refused the live case), and
// returns the path the write should land on. That path need not exist: then it
// is the file the write creates, and writeConfigNodeAtomic's MkdirAll supplies
// its parents.
//
// The resolution is COMPONENT-WISE, left to right, the way the kernel performs a
// lookup: `resolved` is a fully-resolved prefix, and each component is appended
// to it only after the filesystem has been asked about it. Two consequences are
// load-bearing, and both were wrong in a previous single-chase implementation:
//
//   - A component that IS a symlink is replaced by its target: the target's
//     components are spliced in front of the remaining ones, so the walk
//     continues through the link instead of past it. A relative target is
//     relative to the link's own (resolved) directory, and an absolute one
//     restarts the walk at its own root — both exactly as the kernel does.
//   - `..` pops the RESOLVED prefix. That is the whole point of the walk: the
//     kernel applies `..` after resolving the components to its left, so for a
//     config.yaml -> "alias/../machine.yaml" with alias -> dotfiles/nested the
//     parent is dotfiles, not the directory holding the link. A lexical join
//     (filepath.Join(filepath.Dir(link), target)) reads the same text as
//     "machine.yaml beside the link" and would rename over whatever unrelated
//     file lives there.
//
// The first component that does not exist ends the walk: nothing below a missing
// component can be a symlink, so the rest is appended lexically (`..` pops, `.`
// is dropped) rather than looked up.
//
// The walk is bounded by a symlink BUDGET, not by a set of visited paths: once
// maxWriteTargetHops symlink resolutions have happened the chain is refused,
// exactly as the kernel bounds a lookup (MAXSYMLINKS/ELOOP is a COUNT of
// resolutions, not a visited set). A genuine cycle therefore exhausts the
// budget and is reported as one. Remembering revisited paths instead refuses a
// legitimate walk: an ABSOLUTE link target restarts the lookup at its own root,
// so the walk passes through / a second time and re-reads every symlinked
// component on the way — macOS's /var -> private/var made every absolute link
// under a temp dir look like a cycle through /var. Nothing has been written by
// then, so a refused chain leaves the filesystem untouched.
func resolveDanglingChain(path string) (string, error) {
	resolved, err := seedWalk(path)
	if err != nil {
		return "", err
	}
	_, pending := splitRoot(path)

	hops := 0
	for len(pending) > 0 {
		comp := pending[0]
		pending = pending[1:]

		switch comp {
		case ".":
			continue
		case "..":
			// Pop the RESOLVED prefix: every component in it has been looked
			// up and any symlink among them already spliced away, so this is
			// the kernel's parent directory. At the root, `..` stays put.
			if len(resolved) > 1 {
				resolved = resolved[:len(resolved)-1]
			}
			continue
		}

		candidate := filepath.Join(append(resolved[:len(resolved):len(resolved)], comp)...)
		fi, err := os.Lstat(candidate)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			// The first missing component. Nothing below it can be a symlink,
			// so the rest of the path is arithmetic (see appendLexical).
			return filepath.Join(appendLexical(resolved, append([]string{comp}, pending...))...), nil
		case err != nil:
			// An unreadable component: refuse rather than guess, exactly as
			// the EvalSymlinks failure above does.
			return "", fmt.Errorf("resolve %s: %w", path, err)
		case fi.Mode()&os.ModeSymlink == 0:
			resolved = append(resolved, comp)
			continue
		}

		// A symlink: splice its target into the walk. The budget below is the
		// only bound — see the doc comment for why a visited-path set is wrong.
		if hops++; hops > maxWriteTargetHops {
			return "", fmt.Errorf("resolve %s: more than %d symlink hops (link cycle?)", path, maxWriteTargetHops)
		}
		dest, err := os.Readlink(candidate)
		if err != nil {
			return "", fmt.Errorf("resolve %s: %w", path, err)
		}
		root, parts := splitRoot(dest)
		if root != "" {
			// An absolute target restarts the lookup at its own root.
			resolved = []string{root}
		}
		pending = append(parts, pending...)
	}
	return filepath.Join(resolved...), nil
}

// seedWalk is the component walk's starting point: a fully-resolved prefix for
// the components path is relative to.
//
// An absolute path starts at its own root. A relative one starts at the process
// working directory — resolved first, because the kernel's parent of the cwd is
// the PHYSICAL parent, not the one spelled by the text (a cwd reached through a
// symlink would otherwise give `..` a different answer than the kernel's). The
// returned slice's first element is the root ("/", "C:\\", "\\\\host\\share\\");
// the rest are components.
func seedWalk(path string) ([]string, error) {
	if root, _ := splitRoot(path); root != "" {
		// An absolute path contributes nothing but its root: its components
		// are still pending, to be looked up one at a time.
		return []string{root}, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", path, err)
	}
	if physical, evalErr := filepath.EvalSymlinks(wd); evalErr == nil {
		wd = physical
	}
	root, parts := splitRoot(wd)
	if root == "" {
		return nil, fmt.Errorf("resolve %s: working directory %q is not absolute", path, wd)
	}
	return append([]string{root}, parts...), nil
}

// splitRoot splits p into its root element and its remaining components.
//
// The root is the volume plus one separator for an absolute path ("/",
// "C:\\", "\\\\host\\share\\"), and empty for a relative one — including a
// drive-relative "C:foo", which names no root the walk can pop towards.
func splitRoot(p string) (string, []string) {
	vol := filepath.VolumeName(p)
	rest := p[len(vol):]
	if !filepath.IsAbs(p) {
		return "", splitComponents(rest)
	}
	root := vol
	if len(rest) > 0 && (rest[0] == '/' || rest[0] == os.PathSeparator) {
		root += string(os.PathSeparator)
		rest = rest[1:]
	}
	return root, splitComponents(rest)
}

// splitComponents breaks a path tail into its components, dropping the empty
// runs a doubled separator leaves behind. Both separators are accepted so a
// windows path written with forward slashes splits the same way.
func splitComponents(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == os.PathSeparator })
}

// appendLexical applies comps to base by path arithmetic alone: `.` is dropped
// and `..` pops the last element (never the root). It is only ever used BELOW
// the first missing component, where nothing on disk is left to look up — the
// kernel would fail there, and the write is creating the path instead.
func appendLexical(base []string, comps []string) []string {
	for _, comp := range comps {
		switch comp {
		case ".":
		case "..":
			if len(base) > 1 {
				base = base[:len(base)-1]
			}
		default:
			base = append(base, comp)
		}
	}
	return base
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
