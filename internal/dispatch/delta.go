package dispatch

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	// gitDeltaMaxContentBytes caps the total post-image content a proposal may
	// carry (32 MiB). Exceeding it fails the seal with a clear message; the
	// manifest is never truncated, because a truncated post-image would apply
	// silently corrupted content.
	gitDeltaMaxContentBytes = 32 << 20

	// gitDeltaMaxFiles caps the file count for the same reason. A manifest
	// large enough to hit this is not reviewable anyway.
	gitDeltaMaxFiles = 10000

	// gitDeltaMaxReviewBytes bounds the display-only unified diff persisted
	// beside the manifest. Settlement never reads it; it exists so `show` can
	// render git's own review after the container is gone.
	gitDeltaMaxReviewBytes = 4 << 20
)

// Delta change kinds. These are the only kinds a manifest may carry; a
// typechange (regular file ↔ symlink/submodule) is refused at seal because
// the manifest cannot represent it faithfully.
const (
	deltaKindAdd    = "add"
	deltaKindModify = "modify"
	deltaKindDelete = "delete"
)

// GitDelta is a container proposal's settlement artifact: the baseline state's
// revision it was measured against, and one whole-path post-image per changed
// path.
//
// The name is historical: the artifact was once produced by git plumbing inside
// the container. It is now the snapshot differ's change set, and the JSON field
// is basis_revision; nothing about producing or settling it requires a
// repository.
type GitDelta struct {
	// BasisRevision is the container baseline's state revision (croft's snapshot
	// key). The manifest's changes are the difference between that state and the
	// workspace at seal time.
	BasisRevision string        `json:"basis_revision"`
	Changes       []DeltaChange `json:"changes"`
}

// DeltaChange is one changed path in a GitDelta. Content is the post-image and
// is empty for a delete.
type DeltaChange struct {
	// Path is slash-separated and repo-relative.
	Path string `json:"path"`
	// Kind is "add", "modify", or "delete".
	Kind string `json:"kind"`
	// Mode is the post-image permission bits (the pre-image mode for a delete;
	// it is ignored on apply). The manifest carries regular files only.
	Mode fs.FileMode `json:"mode"`
	// Content is the post-image bytes; empty for a delete.
	Content []byte `json:"content,omitempty"`
}

// Paths returns the manifest's changed paths, sorted and deduplicated. The
// producer emits them sorted, but a manifest read from disk or built by a
// caller is not assumed to be.
func (d *GitDelta) Paths() []string {
	if d == nil || len(d.Changes) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(d.Changes))
	paths := make([]string, 0, len(d.Changes))
	for _, c := range d.Changes {
		if seen[c.Path] {
			continue
		}
		seen[c.Path] = true
		paths = append(paths, c.Path)
	}
	sort.Strings(paths)
	return paths
}

// RenderDiff renders the manifest as a per-file review. It is the fallback when
// the seal-time unified diff was not persisted (or is unavailable). The review
// is honest about what it is: the post-image content, not a reconstruction of
// the pre-image.
func (d *GitDelta) RenderDiff() string {
	if d == nil || len(d.Changes) == 0 {
		return ""
	}
	var b strings.Builder
	for i, c := range d.Changes {
		if i > 0 {
			b.WriteByte('\n')
		}
		switch c.Kind {
		case deltaKindAdd:
			fmt.Fprintf(&b, "--- /dev/null\n+++ b/%s\n", c.Path)
		case deltaKindDelete:
			fmt.Fprintf(&b, "--- a/%s\n+++ /dev/null\n(deleted)\n", c.Path)
			continue
		default:
			fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n", c.Path, c.Path)
		}
		if isBinaryContent(c.Content) {
			fmt.Fprintf(&b, "Binary file %s (%d bytes) — content is in the manifest, not in this review\n", c.Path, len(c.Content))
			continue
		}
		b.WriteString(renderContent(c.Content))
	}
	return b.String()
}

// renderContent emits content as review lines. A post-image has no base to
// compare against, so add and modify both render their lines with a leading '+'
// marker: the reader sees exactly what will land.
func renderContent(content []byte) string {
	if len(content) == 0 {
		return ""
	}
	s := string(content)
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	var b strings.Builder
	for _, line := range lines {
		b.WriteByte('+')
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// isBinaryContent reports whether content is not reviewable as text. The check
// is conservative — invalid UTF-8 or a NUL byte is binary.
func isBinaryContent(content []byte) bool {
	if len(content) == 0 {
		return false
	}
	if bytesIndexByte(content, 0) >= 0 {
		return true
	}
	return !utf8.Valid(content)
}

func bytesIndexByte(b []byte, c byte) int {
	for i := range b {
		if b[i] == c {
			return i
		}
	}
	return -1
}

// safeDeltaPath validates and normalizes a manifest path. The result is the
// cleaned slash-separated relative path. Absolute paths, traversal, NUL,
// backslashes, Windows volume paths, and anything under `.git` are refused.
func safeDeltaPath(p string) (string, error) {
	if p == "" {
		return "", errors.New("git delta: empty path")
	}
	if strings.ContainsRune(p, 0) {
		return "", fmt.Errorf("git delta: path %q contains a NUL byte", p)
	}
	if strings.Contains(p, `\`) {
		return "", fmt.Errorf("git delta: path %q contains a backslash; manifest paths are slash-separated", p)
	}
	if strings.HasPrefix(p, "/") || drivePath(p) {
		return "", fmt.Errorf("git delta: path %q is absolute", p)
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("git delta: path %q escapes the repository root", p)
	}
	if !filepath.IsLocal(filepath.FromSlash(clean)) {
		return "", fmt.Errorf("git delta: path %q is not a local relative path", p)
	}
	for _, comp := range strings.Split(clean, "/") {
		if strings.EqualFold(comp, ".git") {
			return "", fmt.Errorf("git delta: path %q touches git metadata", p)
		}
	}
	return clean, nil
}

// PathKey is the comparability key for a manifest path on this host. Windows
// and macOS volume defaults fold case, so two spellings that the host would
// treat as one file must compare equal — a path-disjoint check that missed
// that would let apply overwrite the host's own change.
func PathKey(p string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(p)
	}
	return p
}

// validateDelta checks a manifest without touching the host: every path safe,
// every kind known, the content and file caps respected. It is shared by the
// producer's caller and the host writer so both refuse the same manifests.
func validateDelta(d *GitDelta) error {
	if d == nil {
		return errors.New("git delta: no manifest")
	}
	if len(d.Changes) > gitDeltaMaxFiles {
		return fmt.Errorf("git delta: %d changed files exceeds the %d-file cap", len(d.Changes), gitDeltaMaxFiles)
	}
	seen := make(map[string]bool, len(d.Changes))
	total := 0
	for _, c := range d.Changes {
		p, err := safeDeltaPath(c.Path)
		if err != nil {
			return err
		}
		if p != c.Path {
			return fmt.Errorf("git delta: path %q is not normalized (want %q)", c.Path, p)
		}
		if key := PathKey(p); seen[key] {
			return fmt.Errorf("git delta: duplicate path %q on this host's filesystem", p)
		} else {
			seen[key] = true
		}
		switch c.Kind {
		case deltaKindAdd, deltaKindModify:
			// The manifest writes regular files only: whole-path post-images
			// cannot reproduce a symlink target or a device. Any type bit is
			// refused, including the symlink bit a change set may carry.
			if c.Mode&fs.ModeType != 0 {
				return fmt.Errorf("git delta: %s: mode %04o is not a regular-file mode", c.Path, c.Mode)
			}
		case deltaKindDelete:
			if len(c.Content) != 0 {
				return fmt.Errorf("git delta: %s: a delete carries no content", c.Path)
			}
		default:
			return fmt.Errorf("git delta: %s: unknown change kind %q", c.Path, c.Kind)
		}
		total += len(c.Content)
		if total > gitDeltaMaxContentBytes {
			return fmt.Errorf("git delta: content exceeds the %d-byte cap (refusing to truncate)", gitDeltaMaxContentBytes)
		}
	}
	return nil
}
