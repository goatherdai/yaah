package jsonobject

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestFirstObjectScanLivesHere pins the point of this package: the bounded
// first-object scan over model text must be owned here so the historical
// byte-identical copies in the workflow engine and the supervision decider
// cannot drift apart (the decider cannot import the engine, which is why a
// leaf package owns the scan).
//
// The marker is the suffix-decode idiom json.NewDecoder(<reader>(x[i:])) with
// any variable names, over a strings or bytes reader — the shape a pasted
// copy of the scan has; the historical drift was byte-identical duplication.
// It is a tripwire, not a full match: a copy that rewrites the slice
// expression (s[i+1:], s[i:len(s)], []byte(s)[i:]) or hides the reader
// behind a helper escapes it — the same accepted scope as the textclip
// guard's literal marker. The walk covers the live tree, untracked files
// included, so a matching scratch file fails on purpose. A first-JSON-value
// reader over a whole document (validate/valueshape.go, spec decoding) is a
// different contract and does not match.
// suffixScanRe matches a decoder reading a shrinking suffix — the scan shape
// itself, independent of variable naming or the strings/bytes reader choice.
var suffixScanRe = regexp.MustCompile(`json\.NewDecoder\((?:strings|bytes)\.NewReader\(\w+\[\w+:\]\)\)`)

func TestFirstObjectScanLivesHere(t *testing.T) {
	allowed := map[string]string{
		"internal/jsonobject/jsonobject.go": "the owner",
	}
	skipDirs := map[string]bool{
		".git": true, ".yaah": true, ".beads": true, ".dolt": true,
		".scratch": true, ".claude": true, ".ghost": true, ".qwen": true,
		".hermes": true, ".kilo": true, ".serena": true, ".entire": true,
		"dist": true, "node_modules": true, "worktrees": true,
	}

	root := filepath.Clean(filepath.Join("..", ".."))
	var offenders []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if skipDirs[info.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(info.Name(), ".go") || strings.HasSuffix(info.Name(), "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil // an unreadable file cannot be checked; a real copy elsewhere is still caught
		}
		if !suffixScanRe.Match(data) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if reason, ok := allowed[rel]; ok {
			t.Logf("%s: allowed (%s)", rel, reason)
			return nil
		}
		offenders = append(offenders, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(offenders) > 0 {
		t.Fatalf("first-object suffix scans outside jsonobject: %v; delegate to internal/jsonobject instead", offenders)
	}
}
