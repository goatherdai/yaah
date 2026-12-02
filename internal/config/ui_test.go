package config

// ui_test.go — the `ui:` stanza (yaah-t1m8): the persisted zoom level's
// decode, the node-splice writer that keeps the rest of the file intact, and
// the atomic commit that keeps a half-written config off the disk.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestLoad_UIZoom pins the decode: the shipped default when the key is absent
// (0 is the real "output" rung, so it cannot double as "unset"), every rung
// spelled explicitly, and the two edge shapes a hand-edited file produces — an
// empty `ui:` stanza, and a value that is not a number.
func TestLoad_UIZoom(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		want    int
		wantErr bool
	}{
		{"no file keys takes the shipped default", "editor: vim\n", 1, false},
		{"empty file takes the shipped default", "", 1, false},
		{"empty ui stanza keeps the default", "ui:\n", 1, false},
		{"output rung", "ui:\n  zoom: 0\n", 0, false},
		{"summary rung", "ui:\n  zoom: 1\n", 1, false},
		{"detail rung", "ui:\n  zoom: 2\n", 2, false},
		{"full rung", "ui:\n  zoom: 3\n", 3, false},
		// The retired fifth rung (yaah-fhot): a file written by a build that
		// still offered "everything" decodes to the ladder's top instead of
		// carrying a level the TUI cannot name.
		{"a retired rung opens at the top", "ui:\n  zoom: 4\n", 3, false},
		// Out of range clamps on READ (ClampUIZoom), so a hand-edited number
		// becomes a level the TUI can paint rather than an error — a display
		// preference never fails a session. The TUI's resolver clamps the same
		// bounds again (colors.ClampLevel); tui_zoom_test.go pins that the two
		// agree.
		{"above the ladder clamps to the top", "ui:\n  zoom: 9\n", 3, false},
		{"below the ladder clamps to the bottom", "ui:\n  zoom: -1\n", 0, false},
		// A mistyped integer is a parse error like any other in this file
		// (agents.default.max_iterations: lots behaves the same), not a
		// silently ignored display preference.
		{"a non-integer is a parse error", "ui:\n  zoom: lots\n", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("YAAH_HOME", home)
			if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(tt.file), 0o644); err != nil {
				t.Fatalf("write config: %v", err)
			}

			cfg, err := Load()
			if tt.wantErr {
				if err == nil {
					t.Fatal("Load of a non-integer ui.zoom should error, not silently ignore the key")
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.UI.Zoom != tt.want {
				t.Errorf("UI.Zoom = %d, want %d", cfg.UI.Zoom, tt.want)
			}
		})
	}
}

// uiWriterFixture is a config file holding every shape the writer must not
// disturb: a leading comment, comments beside keys, a comment beside the very
// value being replaced, a nested section, and an unrelated top-level key after
// `ui:`.
const uiWriterFixture = `# leading comment — keep me
providers:
  ollama:
    name: Ollama    # local endpoint
    base_url: http://localhost:11434/v1
agents:
  default:
    model: ollama/llama3
ui:
  zoom: 1           # transcript detail
theme: light
`

// TestSetUIZoom_PreservesTheRestOfTheFile is the node-splice property: writing
// one leaf key rewrites nothing else — not the other keys, not their order, and
// not the comments (including the one attached to the very value being
// replaced).
func TestSetUIZoom_PreservesTheRestOfTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(uiWriterFixture), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if err := SetUIZoom(path, 3); err != nil {
		t.Fatalf("SetUIZoom: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	got := string(data)
	for _, want := range []string{
		"# leading comment — keep me",
		"# local endpoint",
		"base_url: http://localhost:11434/v1",
		"model: ollama/llama3",
		"theme: light",
		"zoom: 3",
		"# transcript detail",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("written config lost %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "zoom: 1") {
		t.Errorf("written config still carries the old level:\n%s", got)
	}

	// ORDER, not just presence: a splice that moved a key would satisfy every
	// substring above while rewriting the file's shape. Compare where the
	// landmarks sit in the document.
	order := []string{"# leading comment — keep me", "providers:", "agents:", "ui:", "zoom: 3", "theme: light"}
	prev, prevName := -1, ""
	for _, landmark := range order {
		i := strings.Index(got, landmark)
		if i < 0 {
			t.Fatalf("written config lost %q:\n%s", landmark, got)
		}
		if i < prev {
			t.Fatalf("%q moved ahead of %q in the written config:\n%s", landmark, prevName, got)
		}
		prev, prevName = i, landmark
	}

	// Round trip through the loader: the file the writer produced is the file
	// the next launch reads.
	t.Setenv("YAAH_HOME", dir)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load of the written config: %v", err)
	}
	if cfg.UI.Zoom != 3 {
		t.Errorf("reloaded UI.Zoom = %d, want 3", cfg.UI.Zoom)
	}

	// Writing the same level again must not drift the file: the splice mutates
	// the existing node, so a repeated save is byte-identical.
	if err := SetUIZoom(path, 3); err != nil {
		t.Fatalf("second SetUIZoom: %v", err)
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config again: %v", err)
	}
	if string(again) != got {
		t.Errorf("a repeated save rewrote the file:\nfirst:\n%s\nsecond:\n%s", got, again)
	}
}

func TestSetUIZoom_CreatesTheStanza(t *testing.T) {
	t.Run("no ui stanza", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(path, []byte("editor: vim   # keep\n"), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		if err := SetUIZoom(path, 2); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		data, _ := os.ReadFile(path)
		got := string(data)
		if !strings.Contains(got, "ui:") || !strings.Contains(got, "zoom: 2") {
			t.Errorf("writer did not create the ui stanza:\n%s", got)
		}
		if !strings.Contains(got, "# keep") {
			t.Errorf("writer dropped an unrelated comment:\n%s", got)
		}
	})

	t.Run("empty ui stanza", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(path, []byte("ui: {}\n"), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		if err := SetUIZoom(path, 2); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		t.Setenv("YAAH_HOME", dir)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.UI.Zoom != 2 {
			t.Errorf("UI.Zoom = %d, want 2", cfg.UI.Zoom)
		}
	})

	t.Run("null ui stanza", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(path, []byte("ui:            # display prefs\n"), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		if err := SetUIZoom(path, 0); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		data, _ := os.ReadFile(path)
		got := string(data)
		if !strings.Contains(got, "# display prefs") {
			t.Errorf("writer dropped the ui key's comment:\n%s", got)
		}
		t.Setenv("YAAH_HOME", dir)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.UI.Zoom != 0 {
			t.Errorf("UI.Zoom = %d, want 0", cfg.UI.Zoom)
		}
	})

	t.Run("file does not exist", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "fresh")
		path := filepath.Join(dir, "config.yaml")
		if err := SetUIZoom(path, 4); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		t.Setenv("YAAH_HOME", dir)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		// The writer stores what it was handed (4, the retired rung), and the READ
		// folds it into the ladder: a file written by a build that still offered
		// "everything" opens at the top NAMED rung instead of carrying a level the
		// TUI cannot paint (yaah-fhot).
		if cfg.UI.Zoom != 3 {
			t.Errorf("UI.Zoom = %d, want the ladder's top 3", cfg.UI.Zoom)
		}
	})

	// The scaffold is the file every user starts from, so it is the one the
	// writer meets in practice: it carries a COMMENTED `ui:` sample that is
	// documentation, not configuration. The writer must append a live stanza
	// beside it rather than resurrect or eat the sample, and the result must
	// still decode.
	t.Run("the scaffold keeps its commented sample", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("YAAH_HOME", home)
		if err := CreateDefault(); err != nil {
			t.Fatalf("CreateDefault: %v", err)
		}
		path, err := ConfigPath()
		if err != nil {
			t.Fatalf("ConfigPath: %v", err)
		}

		if err := SetUIZoom(path, 3); err != nil {
			t.Fatalf("SetUIZoom on the scaffold: %v", err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		got := string(data)
		for _, want := range []string{
			"# ui:",
			"#   zoom: 1                   # transcript detail on launch",
			"zoom: 3",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("the written scaffold lost %q:\n%s", want, got)
			}
		}

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load of the written scaffold: %v", err)
		}
		if cfg.UI.Zoom != 3 {
			t.Errorf("UI.Zoom = %d, want the written 3", cfg.UI.Zoom)
		}
	})
}

func TestSetUIZoom_RefusesAShapeItCannotWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	fixture := "ui: 5\n"
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	err := SetUIZoom(path, 2)
	if err == nil {
		t.Fatal("SetUIZoom of a scalar `ui` should error, not overwrite the user's key")
	}
	if !strings.Contains(err.Error(), "not a mapping") {
		t.Errorf("error = %v, want it to name the mapping shape", err)
	}
	// The status line the TUI paints is "zoom N <name> — not saved: <err>", so
	// a shape refusal has to arrive with the same prefix as an I/O failure.
	if !strings.HasPrefix(err.Error(), "write config: ") {
		t.Errorf("error = %v, want the `write config:` prefix the write failures carry", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != fixture {
		t.Errorf("a refused write changed the file:\n%s", data)
	}
}

// TestSetUIZoom_PreservesTheFileMode pins the permission half of "replace the
// contents, not the file". A config holding provider credentials is routinely
// 0600, and CreateTemp+rename hands back a NEW inode: a hardcoded 0644 there
// would loosen the user's file on every zoom keypress, while CreateTemp's own
// 0600 would tighten a fresh file the other way. So the mode is carried over
// from the file being replaced, and only a fresh file gets 0644.
func TestSetUIZoom_PreservesTheFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows has no unix permission bits: chmod only toggles the read-only flag")
	}

	t.Run("an existing 0600 file stays 0600", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(path, []byte("ui:\n  zoom: 1\n"), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		// Chmod explicitly: os.WriteFile's mode is filtered by the umask.
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatalf("chmod config: %v", err)
		}

		if err := SetUIZoom(path, 3); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}

		fi, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat config: %v", err)
		}
		if got := fi.Mode().Perm(); got != 0o600 {
			t.Errorf("mode = %04o after the write, want the file's own 0600", got)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		if !strings.Contains(string(data), "zoom: 3") {
			t.Errorf("the write did not land:\n%s", data)
		}
	})

	t.Run("a fresh file is 0644", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := SetUIZoom(path, 2); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat config: %v", err)
		}
		if got := fi.Mode().Perm(); got != 0o644 {
			t.Errorf("mode = %04o for a fresh config, want 0644", got)
		}
	})
}

// physicalTempDir is t.TempDir() with every symlink in its path resolved.
//
// The dangling walk resolves symlink COMPONENTS the way the kernel does, so the
// path it returns is the physical one. On macOS t.TempDir() lives under /var,
// which is itself a symlink to private/var, so a bare t.TempDir() names the
// logical spelling and every want/beside/sentinel built from it would disagree
// with the walker. Starting the fixture at the physical spelling makes both
// sides agree on every platform; on Linux /var is a real directory and
// EvalSymlinks is a no-op.
func physicalTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return dir
}

// TestSetUIZoom_WritesThroughASymlink pins the other half of "replace the
// contents, not the file": a dotfiles user points ~/.yaah/config.yaml at a
// tracked file, and a rename over the LINK path would put a regular file where
// the link was — unhooking the dotfiles repo, and with it every later edit it
// makes. mcp.go's os.WriteFile already writes through a link; the atomic path
// must not regress that.
func TestSetUIZoom_WritesThroughASymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs elevation on windows")
	}

	const fixture = "# dotfiles — keep me\neditor: vim\nui:\n  zoom: 1   # transcript detail\n"

	t.Run("a live link stays a link", func(t *testing.T) {
		dir := physicalTempDir(t)
		dots := filepath.Join(dir, "dotfiles")
		if err := os.MkdirAll(dots, 0o755); err != nil {
			t.Fatalf("mkdir dotfiles: %v", err)
		}
		real := filepath.Join(dots, "config.yaml")
		if err := os.WriteFile(real, []byte(fixture), 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}
		link := filepath.Join(dir, "config.yaml")
		if err := os.Symlink(real, link); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}

		if err := SetUIZoom(link, 3); err != nil {
			t.Fatalf("SetUIZoom through a symlink: %v", err)
		}

		fi, err := os.Lstat(link)
		if err != nil {
			t.Fatalf("lstat link: %v", err)
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("the write replaced the symlink with a regular file (mode %v)", fi.Mode())
		}
		dest, err := os.Readlink(link)
		if err != nil {
			t.Fatalf("readlink: %v", err)
		}
		if dest != real {
			t.Errorf("link now points at %q, want %q", dest, real)
		}

		data, err := os.ReadFile(real)
		if err != nil {
			t.Fatalf("read target: %v", err)
		}
		for _, want := range []string{"zoom: 3", "# dotfiles — keep me", "editor: vim", "# transcript detail"} {
			if !strings.Contains(string(data), want) {
				t.Errorf("the write through the link lost %q:\n%s", want, data)
			}
		}
		if strings.Contains(string(data), "zoom: 1") {
			t.Errorf("the write through the link left the old level:\n%s", data)
		}

		// The link is still the config the next launch reads.
		t.Setenv("YAAH_HOME", dir)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load through the link: %v", err)
		}
		if cfg.UI.Zoom != 3 {
			t.Errorf("UI.Zoom = %d through the link, want 3", cfg.UI.Zoom)
		}
	})

	t.Run("a dangling link is written through too", func(t *testing.T) {
		dir := physicalTempDir(t)
		target := filepath.Join(dir, "dotfiles", "config.yaml")
		link := filepath.Join(dir, "config.yaml")
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}

		if err := SetUIZoom(link, 2); err != nil {
			t.Fatalf("SetUIZoom through a dangling symlink: %v", err)
		}
		fi, err := os.Lstat(link)
		if err != nil {
			t.Fatalf("lstat link: %v", err)
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("the write replaced the dangling symlink with a regular file (mode %v)", fi.Mode())
		}
		data, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("the write did not create the link's target: %v", err)
		}
		if !strings.Contains(string(data), "zoom: 2") {
			t.Errorf("the target does not carry the level:\n%s", data)
		}
	})
}

// TestSetUIZoom_FollowsTheDanglingChain pins the END of a dangling chain as the
// write target. A dotfiles setup routinely points one link at another (the
// tracked file), and that second link at the per-machine file; resolving a
// SINGLE hop returns the intermediate LINK, and the rename then replaces that
// link with a regular file — the identity loss the live-link test above forbids,
// one link later.
func TestSetUIZoom_FollowsTheDanglingChain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs elevation on windows")
	}

	t.Run("a multi-hop chain writes the final destination", func(t *testing.T) {
		dir := physicalTempDir(t)
		// config.yaml -> dotfiles/config.yaml -> machine/config.yaml (missing)
		link := filepath.Join(dir, "config.yaml")
		middle := filepath.Join(dir, "dotfiles", "config.yaml")
		final := filepath.Join(dir, "machine", "config.yaml")
		if err := os.MkdirAll(filepath.Dir(middle), 0o755); err != nil {
			t.Fatalf("mkdir dotfiles: %v", err)
		}
		if err := os.Symlink(final, middle); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}
		if err := os.Symlink(middle, link); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}

		target, err := resolveWriteTarget(link)
		if err != nil {
			t.Fatalf("resolveWriteTarget: %v", err)
		}
		if target != final {
			t.Fatalf("resolveWriteTarget(%q) = %q, want the chain's end %q", link, target, final)
		}

		if err := SetUIZoom(link, 3); err != nil {
			t.Fatalf("SetUIZoom through a dangling chain: %v", err)
		}

		// Every link in the chain survives, still pointing where it did.
		for _, l := range []struct{ path, want string }{
			{link, middle},
			{middle, final},
		} {
			fi, err := os.Lstat(l.path)
			if err != nil {
				t.Fatalf("lstat %s: %v", l.path, err)
			}
			if fi.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("the write replaced %s with a regular file (mode %v)", l.path, fi.Mode())
			}
			dest, err := os.Readlink(l.path)
			if err != nil {
				t.Fatalf("readlink %s: %v", l.path, err)
			}
			if dest != l.want {
				t.Errorf("%s points at %q, want %q", l.path, dest, l.want)
			}
		}

		data, err := os.ReadFile(final)
		if err != nil {
			t.Fatalf("the write did not create the chain's final destination: %v", err)
		}
		if !strings.Contains(string(data), "zoom: 3") {
			t.Errorf("the final destination does not carry the level:\n%s", data)
		}

		// The chain is still the config the next launch reads.
		t.Setenv("YAAH_HOME", dir)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load through the chain: %v", err)
		}
		if cfg.UI.Zoom != 3 {
			t.Errorf("UI.Zoom = %d through the chain, want 3", cfg.UI.Zoom)
		}
	})

	t.Run("relative targets resolve against the link's own directory", func(t *testing.T) {
		dir := physicalTempDir(t)
		if err := os.MkdirAll(filepath.Join(dir, "dotfiles"), 0o755); err != nil {
			t.Fatalf("mkdir dotfiles: %v", err)
		}
		// config.yaml -> dotfiles/config.yaml -> ../machine.yaml, both relative,
		// so each hop has to be joined against the LINK's directory (the second
		// one would land in dotfiles/../machine.yaml, not next to the first).
		link := filepath.Join(dir, "config.yaml")
		middle := filepath.Join(dir, "dotfiles", "config.yaml")
		final := filepath.Join(dir, "machine.yaml")
		if err := os.Symlink("../machine.yaml", middle); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}
		if err := os.Symlink(filepath.Join("dotfiles", "config.yaml"), link); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}

		target, err := resolveWriteTarget(link)
		if err != nil {
			t.Fatalf("resolveWriteTarget: %v", err)
		}
		if target != final {
			t.Fatalf("resolveWriteTarget(%q) = %q, want %q", link, target, final)
		}

		if err := SetUIZoom(link, 2); err != nil {
			t.Fatalf("SetUIZoom through relative links: %v", err)
		}
		data, err := os.ReadFile(final)
		if err != nil {
			t.Fatalf("the write did not create %s: %v", final, err)
		}
		if !strings.Contains(string(data), "zoom: 2") {
			t.Errorf("the final destination does not carry the level:\n%s", data)
		}
		fi, err := os.Lstat(middle)
		if err != nil {
			t.Fatalf("lstat %s: %v", middle, err)
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("the write replaced the intermediate link %s (mode %v)", middle, fi.Mode())
		}
	})

	t.Run("a cycle is refused and nothing is written", func(t *testing.T) {
		dir := physicalTempDir(t)
		a := filepath.Join(dir, "config.yaml")
		b := filepath.Join(dir, "other.yaml")
		if err := os.Symlink(b, a); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}
		if err := os.Symlink(a, b); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}

		if _, err := resolveWriteTarget(a); err == nil {
			t.Fatal("resolveWriteTarget followed a link cycle instead of refusing it")
		}
		// The dangling walker's own guard: a cycle is refused when the symlink
		// BUDGET runs out, not when a path is seen twice — the kernel's rule,
		// and the reason an absolute link target may walk /var again. a -> b ->
		// a therefore burns all 40 hops and reports a cycle.
		if _, err := resolveDanglingChain(a); err == nil {
			t.Fatal("resolveDanglingChain followed a link cycle instead of refusing it")
		} else if !strings.Contains(err.Error(), "cycle") {
			t.Errorf("error = %v, want it to name the cycle", err)
		}
		if err := SetUIZoom(a, 3); err == nil {
			t.Fatal("SetUIZoom behind a link cycle should error, not write")
		}

		for _, p := range []string{a, b} {
			fi, err := os.Lstat(p)
			if err != nil {
				t.Fatalf("lstat %s: %v", p, err)
			}
			if fi.Mode()&os.ModeSymlink == 0 {
				t.Errorf("the refused write replaced the link %s (mode %v)", p, fi.Mode())
			}
		}
		assertNoTempFiles(t, dir)
	})
}

// assertNoTempFiles checks that a failed write cleaned up after itself: the
// `.<name>.tmp*` drafts live beside the config, so a leak on a failure path is
// residue that accumulates one file per failed zoom keypress.
func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") && strings.Contains(e.Name(), ".tmp") {
			t.Errorf("the failed write left the temp file %q behind", e.Name())
		}
	}
}

// TestSetUIZoom_NoPartialFile pins the atomic-commit property at THIS layer: a
// failure on either side of the marshal leaves the previous file exactly as it
// was (never truncated), and a failure before the temp file is even created
// leaves no stray config behind.
func TestSetUIZoom_NoPartialFile(t *testing.T) {
	t.Run("unparseable config is left untouched", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		broken := []byte("providers: [oops\n")
		if err := os.WriteFile(path, broken, 0o644); err != nil {
			t.Fatalf("write config: %v", err)
		}

		if err := SetUIZoom(path, 2); err == nil {
			t.Fatal("SetUIZoom of an unparseable config should error")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		if string(data) != string(broken) {
			t.Errorf("the failed write touched the file:\n%s", data)
		}
		assertNoTempFiles(t, dir)
	})

	t.Run("an unreachable path leaves nothing behind", func(t *testing.T) {
		// The parent "directory" is a regular file, so the write cannot even
		// create its temp file: the target must not appear.
		dir := t.TempDir()
		blocker := filepath.Join(dir, "blocker")
		if err := os.WriteFile(blocker, []byte("not a directory\n"), 0o644); err != nil {
			t.Fatalf("write blocker: %v", err)
		}
		path := filepath.Join(blocker, "config.yaml")

		if err := SetUIZoom(path, 2); err == nil {
			t.Fatal("SetUIZoom below a regular file should error")
		} else if !strings.HasPrefix(err.Error(), "write config: ") && !strings.HasPrefix(err.Error(), "read config: ") {
			// Every error out of SetUIZoom names its phase, so the TUI's status
			// line ("… not saved: <err>") has one shape. This path fails while
			// READING the file it was asked to splice.
			t.Errorf("error = %v, want a `read config:` or `write config:` prefix", err)
		}
		if _, err := os.Stat(path); err == nil {
			t.Errorf("a failed write left %s behind", path)
		}
		data, err := os.ReadFile(blocker)
		if err != nil {
			t.Fatalf("read blocker: %v", err)
		}
		if string(data) != "not a directory\n" {
			t.Errorf("the failed write modified the blocking file: %q", data)
		}
		assertNoTempFiles(t, dir)
	})

	t.Run("no temp files survive a successful write", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		if err := SetUIZoom(path, 2); err != nil {
			t.Fatalf("SetUIZoom: %v", err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir: %v", err)
		}
		for _, e := range entries {
			if e.Name() != "config.yaml" {
				t.Errorf("the atomic write left %q behind", e.Name())
			}
		}
	})
}

// TestSetUIZoom_DotDotResolvesTheWayTheKernelDoes pins the one resolution rule a
// lexical join gets wrong: `..` applies to the RESOLVED directory, not to the
// text.
//
// The kernel resolves a lookup left to right, so a symlink's target is woven in
// BEFORE any `..` to its right is applied. Reading `alias/../machine.yaml` as
// text — filepath.Join of the link's own directory and the target, whose Clean
// eats the `..` — picks the directory BESIDE the link instead, and the rename
// then overwrites whatever unrelated file lives there while reporting success.
// Both regressions below fail on that implementation, and each plants an
// unrelated file at the lexical-wrong location and asserts it is untouched.
func TestSetUIZoom_DotDotResolvesTheWayTheKernelDoes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs elevation on windows")
	}

	const sentinel = "# unrelated file — keep me\neditor: vim\n"

	t.Run("a directory symlink inside the relative target", func(t *testing.T) {
		dir := physicalTempDir(t)
		// dir/config.yaml -> "alias/../machine.yaml", and dir/alias is a
		// directory symlink to dir/dotfiles/nested. Resolved, the target is
		// dotfiles/nested and `..` is dotfiles, so the write belongs at
		// dir/dotfiles/machine.yaml.
		if err := os.MkdirAll(filepath.Join(dir, "dotfiles", "nested"), 0o755); err != nil {
			t.Fatalf("mkdir dotfiles/nested: %v", err)
		}
		if err := os.Symlink(filepath.Join("dotfiles", "nested"), filepath.Join(dir, "alias")); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}
		link := filepath.Join(dir, "config.yaml")
		// The target is written as TEXT on purpose: filepath.Join would clean
		// the `..` away before the link ever existed, which is the very bug
		// this test is about.
		if err := os.Symlink("alias/../machine.yaml", link); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}

		// The lexical reading of the same target is dir/machine.yaml, beside
		// the link. That file belongs to somebody else.
		beside := filepath.Join(dir, "machine.yaml")
		if err := os.WriteFile(beside, []byte(sentinel), 0o644); err != nil {
			t.Fatalf("write the unrelated file: %v", err)
		}

		want := filepath.Join(dir, "dotfiles", "machine.yaml")
		got, err := resolveWriteTarget(link)
		if err != nil {
			t.Fatalf("resolveWriteTarget: %v", err)
		}
		if got != want {
			t.Fatalf("resolveWriteTarget(%q) = %q, want the kernel's %q — a lexical `..` picks the file beside the link", link, got, want)
		}

		if err := SetUIZoom(link, 2); err != nil {
			t.Fatalf("SetUIZoom through the relative target: %v", err)
		}
		data, err := os.ReadFile(want)
		if err != nil {
			t.Fatalf("the write did not land at %s: %v", want, err)
		}
		if !strings.Contains(string(data), "zoom: 2") {
			t.Errorf("the kernel-resolved destination does not carry the level:\n%s", data)
		}
		kept, err := os.ReadFile(beside)
		if err != nil {
			t.Fatalf("read the unrelated file: %v", err)
		}
		if string(kept) != sentinel {
			t.Errorf("the write overwrote the unrelated file beside the link:\n%s", kept)
		}
		// The link itself survives, still pointing where it did.
		fi, err := os.Lstat(link)
		if err != nil {
			t.Fatalf("lstat link: %v", err)
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("the write replaced the link with a regular file (mode %v)", fi.Mode())
		}
	})

	t.Run("a `..` under a symlinked config directory", func(t *testing.T) {
		dir := physicalTempDir(t)
		// The directory HOLDING the config is itself a symlink:
		// dir/confdir -> dir/real/dots, and dir/confdir/config.yaml points at
		// "../machine/config.yaml". Resolved, the link's directory is
		// dir/real/dots, so `..` is dir/real — not dir.
		if err := os.MkdirAll(filepath.Join(dir, "real", "dots"), 0o755); err != nil {
			t.Fatalf("mkdir real/dots: %v", err)
		}
		if err := os.Symlink(filepath.Join(dir, "real", "dots"), filepath.Join(dir, "confdir")); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}
		link := filepath.Join(dir, "confdir", "config.yaml")
		if err := os.Symlink(filepath.Join("..", "machine", "config.yaml"), link); err != nil {
			t.Skipf("cannot create symlink on this platform: %v", err)
		}

		// The lexical reading: dir/confdir/../machine/config.yaml is dir/machine,
		// which is a different, existing file.
		beside := filepath.Join(dir, "machine", "config.yaml")
		if err := os.MkdirAll(filepath.Dir(beside), 0o755); err != nil {
			t.Fatalf("mkdir the unrelated dir: %v", err)
		}
		if err := os.WriteFile(beside, []byte(sentinel), 0o644); err != nil {
			t.Fatalf("write the unrelated file: %v", err)
		}

		want := filepath.Join(dir, "real", "machine", "config.yaml")
		got, err := resolveWriteTarget(link)
		if err != nil {
			t.Fatalf("resolveWriteTarget: %v", err)
		}
		if got != want {
			t.Fatalf("resolveWriteTarget(%q) = %q, want the kernel's %q — `..` must resolve against the symlinked directory's target", link, got, want)
		}

		if err := SetUIZoom(link, 3); err != nil {
			t.Fatalf("SetUIZoom below a symlinked config directory: %v", err)
		}
		data, err := os.ReadFile(want)
		if err != nil {
			t.Fatalf("the write did not land at %s: %v", want, err)
		}
		if !strings.Contains(string(data), "zoom: 3") {
			t.Errorf("the kernel-resolved destination does not carry the level:\n%s", data)
		}
		kept, err := os.ReadFile(beside)
		if err != nil {
			t.Fatalf("read the unrelated file: %v", err)
		}
		if string(kept) != sentinel {
			t.Errorf("the write overwrote the unrelated file a lexical `..` picks:\n%s", kept)
		}
	})
}
