package host

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveArtifact(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "tmp", "artifacts")
	t.Run("nested local path", func(t *testing.T) {
		got, err := resolveArtifact(root, "out/note.md")
		if err != nil {
			t.Fatalf("resolveArtifact: %v", err)
		}
		if want := filepath.Join(root, "out", "note.md"); got != want {
			t.Errorf("path = %q, want %q", got, want)
		}
	})
	t.Run("parent traversal refused", func(t *testing.T) {
		_, err := resolveArtifact(root, "../escape.md")
		if err == nil || !strings.Contains(err.Error(), "escapes the artifact root") {
			t.Errorf("err = %v, want the escape named", err)
		}
	})
	t.Run("nested parent traversal refused", func(t *testing.T) {
		_, err := resolveArtifact(root, "out/../../escape.md")
		if err == nil || !strings.Contains(err.Error(), "escapes the artifact root") {
			t.Errorf("err = %v, want the escape named", err)
		}
	})
	t.Run("absolute path refused", func(t *testing.T) {
		abs := "/etc/passwd"
		if runtime.GOOS == "windows" {
			abs = `C:\etc\passwd`
		}
		_, err := resolveArtifact(root, abs)
		if err == nil || !strings.Contains(err.Error(), "is absolute") {
			t.Errorf("err = %v, want the absolute path named", err)
		}
	})
	t.Run("empty path refused", func(t *testing.T) {
		if _, err := resolveArtifact(root, ""); err == nil {
			t.Error("empty artifact path accepted")
		}
	})
}

// TestDefaultArtifactRoot pins the default root a run uses when no
// --artifact-root was configured (yaah-f1ml): the workspace's
// .yaah/workflow-artifacts/<run-id>/ directory.
func TestDefaultArtifactRoot(t *testing.T) {
	ws := t.TempDir()
	t.Run("workspace and minted run id", func(t *testing.T) {
		// 'workflow:' is the prefix exec mints an unlabelled run id with; ':'
		// is not a legal filename character on every platform, so the segment
		// is sanitised rather than joined raw — and because sanitizing changed
		// the id, a digest of the ORIGINAL rides the segment (collision-proof).
		sum := sha256.Sum256([]byte("workflow:feature-kickoff"))
		got := defaultArtifactRoot(ws, "workflow:feature-kickoff")
		want := filepath.Join(ws, ".yaah", "workflow-artifacts", "workflow-feature-kickoff-"+hex.EncodeToString(sum[:])[:8])
		if got != want {
			t.Errorf("root = %q, want %q", got, want)
		}
	})
	t.Run("child run id keeps its frame separator", func(t *testing.T) {
		got := defaultArtifactRoot(ws, "parent!steps.child")
		want := filepath.Join(ws, ".yaah", "workflow-artifacts", "parent!steps.child")
		if got != want {
			t.Errorf("root = %q, want %q", got, want)
		}
	})
	t.Run("empty workspace means the process working directory", func(t *testing.T) {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		got := defaultArtifactRoot("", "run")
		want := filepath.Join(cwd, ".yaah", "workflow-artifacts", "run")
		if got != want {
			t.Errorf("root = %q, want %q", got, want)
		}
	})
	t.Run("unnameable run id has no default", func(t *testing.T) {
		for _, id := range []string{"", ".", ".."} {
			if got := defaultArtifactRoot(ws, id); got != "" {
				t.Errorf("root for run id %q = %q, want no default", id, got)
			}
		}
	})
}

// TestArtifactRunSegmentStaysOneSegment pins that a caller-written run id can
// never steer the default root out of the .yaah state tree: separators and
// traversal are reduced to '-' before the join, so the segment is always one
// path element.
func TestArtifactRunSegmentStaysOneSegment(t *testing.T) {
	for _, id := range []string{"../../etc/passwd", `C:\\windows\\system32`, "/abs/run", "a/b"} {
		seg, ok := artifactRunSegment(id)
		if !ok {
			t.Fatalf("segment for %q was refused; sanitising should keep it nameable", id)
		}
		if strings.ContainsAny(seg, `/\\:`) {
			t.Errorf("segment %q for run id %q still holds a path character", seg, id)
		}
		if !filepath.IsLocal(seg) {
			t.Errorf("segment %q for run id %q is not a local path element", seg, id)
		}
	}
}

// TestArtifactRunSegmentCollisionProof pins that sanitizing never merges two
// distinct run ids into one artifact directory (Robin on PR #590): "a/b" and
// "a-b" sanitize alike, and two long ids can share a 120-byte prefix, so a
// changed id carries a digest of the original. An unchanged id keeps its
// exact segment, and the mapping stays deterministic.
func TestArtifactRunSegmentCollisionProof(t *testing.T) {
	a, ok := artifactRunSegment("a/b")
	if !ok {
		t.Fatal("a/b refused")
	}
	b, ok := artifactRunSegment("a-b")
	if !ok {
		t.Fatal("a-b refused")
	}
	if a == b {
		t.Errorf("distinct run ids a/b and a-b share the artifact segment %q", a)
	}
	if b != "a-b" {
		t.Errorf("an unchanged id grew a suffix: %q", b)
	}
	if again, _ := artifactRunSegment("a/b"); again != a {
		t.Errorf("segment for a/b is not deterministic: %q then %q", a, again)
	}
	long1 := strings.Repeat("x", 130) + "1"
	long2 := strings.Repeat("x", 130) + "2"
	s1, ok1 := artifactRunSegment(long1)
	s2, ok2 := artifactRunSegment(long2)
	if !ok1 || !ok2 {
		t.Fatal("long ids refused")
	}
	if s1 == s2 {
		t.Errorf("two long ids with one prefix share the artifact segment %q", s1)
	}
	if len(s1) > 120 || len(s2) > 120 {
		t.Errorf("segment over the 120-byte cap: %d / %d", len(s1), len(s2))
	}
}

// TestArtifactRunSegmentTrailingDotCollision pins that the Windows trailing-dot
// trim is part of the change detection: ids differing only by trailing dots
// ("a." vs "a" vs "a..") sanitize alike after the trim, so each changed id must
// still carry its own digest (Robin round 2 on PR #590).
func TestArtifactRunSegmentTrailingDotCollision(t *testing.T) {
	plain, ok := artifactRunSegment("a")
	if !ok || plain != "a" {
		t.Fatalf("unchanged id a = %q (ok=%v), want the exact segment", plain, ok)
	}
	one, ok := artifactRunSegment("a.")
	if !ok {
		t.Fatal("a. refused")
	}
	two, ok := artifactRunSegment("a..")
	if !ok {
		t.Fatal("a.. refused")
	}
	if one == plain || two == plain || one == two {
		t.Errorf("trailing-dot ids collide: a=%q a.=%q a..=%q", plain, one, two)
	}
	// The unnameable forms stay unnameable after the trim reordering.
	for _, id := range []string{"", ".", ".."} {
		if got, ok := artifactRunSegment(id); ok || got != "" {
			t.Errorf("unnameable id %q produced segment %q", id, got)
		}
	}
}
