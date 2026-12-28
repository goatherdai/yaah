package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/goatherdai/yaah/internal/textclip"
	"github.com/goatherdai/yaah/internal/tools/substrate"

	"github.com/goatherdai/goatherd-runtime/effect"
)

// captureContainerDelta produces the settlement manifest for a finished body.
//
// It asks the backend for the typed change set between the container's baseline
// state and its current workspace — the same change set apply-out consumes —
// then reads each added or modified file's post-image through ReadFile. No git
// is involved: the container does not have to be a repository, and the manifest
// is the snapshot differ's answer rather than a second opinion computed by
// staging the tree.
//
// Two kinds of path are left out of the manifest:
//
//   - directories, which carry no post-image (git never tracked them either);
//   - repository/proposal bookkeeping: anything under a `.git` directory, and
//     yaah's own `.yaah/proposals` and `.yaah/proposal-releases` trees. The
//     bootstrap copies the repository's git metadata into the container so the
//     agent can use git, and any git command then changes index/log/object
//     files. Those are bookkeeping, not workspace content, and settling them
//     would either fail the path guard or carry megabytes of objects to the
//     host. The proposal trees are excluded for the same reason the host
//     excludes them from git: a proposal must not settle its own registry.
//
// Everything else the change set reports is included, including files a
// `.gitignore` would hide. The seal and apply-out both drop the same
// bookkeeping and deny-policy paths, so proposals and accepts agree on what
// "the workspace changed" means. The content cap still bounds the manifest.
//
// The review is the snapshot diff against the same baseline, capped for
// display. It is not the settlement artifact: the manifest is.
func captureContainerDelta(ctx context.Context, ss *substrate.SessionSandbox) (*GitDelta, string, error) {
	baseline := ss.Baseline()
	if baseline == nil {
		return nil, "", errors.New("git delta: the container has no baseline state to measure against")
	}
	changes, err := ss.EffectChanges(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("git delta: read the container change set: %w", err)
	}
	delta := &GitDelta{BasisRevision: baseline.Revision, Changes: make([]DeltaChange, 0, len(changes))}
	total := 0
	filtered := false
	for _, c := range changes {
		// Validate before filtering: a malformed backend path must fail the
		// seal even when it happens to look like bookkeeping or a denied path.
		rel, err := manifestPath(ss, c.Path)
		if err != nil {
			return nil, "", err
		}
		if !filepath.IsLocal(filepath.FromSlash(rel)) {
			return nil, "", fmt.Errorf("git delta: change path %q escapes the workspace root", c.Path)
		}
		if excludedFromManifest(rel) || deniedBy(ss.DenyPatterns(), rel) != "" {
			filtered = true
			continue
		}
		if c.IsDir {
			continue
		}
		if len(delta.Changes) >= gitDeltaMaxFiles {
			return nil, "", fmt.Errorf("git delta: changed files exceed the %d-file cap", gitDeltaMaxFiles)
		}
		change, err := manifestChange(ctx, ss, c, gitDeltaMaxContentBytes-total)
		if err != nil {
			return nil, "", err
		}
		total += len(change.Content)
		if total > gitDeltaMaxContentBytes {
			return nil, "", fmt.Errorf("git delta: post-image content exceeds the %d-byte cap; refusing to truncate", gitDeltaMaxContentBytes)
		}
		delta.Changes = append(delta.Changes, change)
	}
	sort.Slice(delta.Changes, func(i, j int) bool { return delta.Changes[i].Path < delta.Changes[j].Path })
	if err := validateDelta(delta); err != nil {
		return nil, "", err
	}
	review := delta.RenderDiff()
	if !filtered {
		// The snapshot diff is the useful review: it shows what changed, not
		// just the post-image. It is display-only and can mention bookkeeping
		// or denied paths, so fall back to the filtered manifest view when any
		// such path was present (the manifest remains the settlement artifact).
		if diff, _, diffErr := ss.DiffSinceBaseline(ctx, 0); diffErr == nil {
			review = diff
		}
	}
	return delta, clipDeltaReview(review), nil
}

// manifestChange turns one typed change into a whole-path manifest change.
//
// Every non-regular add or modify is refused before the post-image read: the
// manifest writes regular files only, so recording a symlink or a special file
// would either silently replace a link with its target text or block on a FIFO.
// A deleted symlink is representable as a plain delete and stays allowed.
func manifestChange(ctx context.Context, ss *substrate.SessionSandbox, c effect.Change, remaining int) (DeltaChange, error) {
	rel, err := manifestPath(ss, c.Path)
	if err != nil {
		return DeltaChange{}, err
	}
	p, err := safeDeltaPath(rel)
	if err != nil {
		return DeltaChange{}, err
	}
	switch c.Kind {
	case effect.KindDeleted:
		return DeltaChange{Path: p, Kind: deltaKindDelete}, nil
	case effect.KindCreated, effect.KindPatched:
	default:
		return DeltaChange{}, fmt.Errorf("git delta: %s: unknown change kind %q", c.Path, c.Kind)
	}
	if c.Mode&fs.ModeSymlink != 0 {
		return DeltaChange{}, fmt.Errorf("git delta: %s: a symlink cannot be represented as a whole-path file post-image", c.Path)
	}
	if c.Mode&fs.ModeType != 0 {
		return DeltaChange{}, fmt.Errorf("git delta: %s: mode %04o is not a regular-file post-image", c.Path, c.Mode)
	}
	if c.Size > int64(remaining) {
		return DeltaChange{}, fmt.Errorf("git delta: post-image content exceeds the %d-byte cap; refusing to truncate", gitDeltaMaxContentBytes)
	}
	// Read the path that was validated, not the backend's raw spelling: a
	// backend may report an absolute path or a relative one, but both resolve
	// to the same workspace-relative p after the guard above.
	data, err := ss.Sandbox().ReadFile(ctx, path.Join(ss.Root(), p))
	if err != nil {
		return DeltaChange{}, fmt.Errorf("git delta: %s: read post-image: %w", c.Path, err)
	}
	if int64(len(data)) != c.Size {
		return DeltaChange{}, fmt.Errorf("git delta: %s: read %d bytes, change set reported %d", c.Path, len(data), c.Size)
	}
	kind := deltaKindModify
	if c.Kind == effect.KindCreated {
		kind = deltaKindAdd
	}
	return DeltaChange{Path: p, Kind: kind, Mode: c.Mode.Perm(), Content: data}, nil
}

// manifestPath normalizes a change-set path to a workspace-relative one and
// refuses an absolute path outside the workspace root. A backend reporting such
// a path is misbehaving; trimming it to a relative path would silently settle a
// file from elsewhere in the container.
func manifestPath(ss *substrate.SessionSandbox, p string) (string, error) {
	if strings.HasPrefix(p, "/") && ss.Root() != "/" {
		prefix := strings.TrimSuffix(ss.Root(), "/") + "/"
		if !strings.HasPrefix(p, prefix) {
			return "", fmt.Errorf("git delta: change path %q is outside the workspace root %q", p, ss.Root())
		}
	}
	return ss.RootRel(p), nil
}

// excludedFromManifest reports whether a workspace-relative path is
// bookkeeping rather than proposable content: git metadata (copied in for the
// agent's use) or yaah's own state tree (excluded from host git for the same
// reason). The whole .yaah tree is excluded, not only the proposal registry:
// worktrees, scratch files, and future state are bookkeeping, not proposal
// content.
//
// The rule lives in the workspace substrate, because the seal and apply-out
// must agree on what counts as workspace content.
func excludedFromManifest(p string) bool { return substrate.ExcludedFromManifest(p) }

// clipDeltaReview bounds the display-only diff. The manifest is never clipped.
func clipDeltaReview(review string) string {
	review = strings.TrimRight(review, "\n")
	return textclip.Head(review, gitDeltaMaxReviewBytes, "\n...[review truncated; the manifest is complete]")
}

// proposalArtifactDir is where a container proposal's manifest lives. It is
// repo-local so a crash leaves the proposal durable without keeping the
// container alive.
func proposalArtifactDir(repoPath, id string) string {
	return filepath.Join(repoPath, ".yaah", "proposals", sanitizeRetainedID(id))
}

// proposalReleaseRoot is where `release` exports a manifest before the
// proposal is consumed.
func proposalReleaseRoot(repoPath string) string {
	return filepath.Join(repoPath, ".yaah", "proposal-releases")
}

// ensureProposalPathsExcluded hides yaah's proposal bookkeeping from the target
// repo's git status. This is not cosmetic: the select precondition re-captures
// the host tree, and the git backend's capture stages untracked files. Without
// the exclusion, writing the manifest would itself move the host basis and make
// every select fail. It must therefore run before the dispatch basis is
// captured.
func ensureProposalPathsExcluded(ctx context.Context, repoPath string) error {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return err
	}
	for _, rel := range []string{".yaah/proposals", ".yaah/proposal-releases"} {
		if err := appendGitInfoExclude(ctx, abs, rel); err != nil {
			return err
		}
	}
	// The settlement journal dir is best-effort here: a secondary exclude
	// failure must not fail an unrelated container settlement. The three_way
	// path appends it itself (also best-effort) before writing its journal.
	_ = appendGitInfoExclude(ctx, abs, proposalSettlementJournalDir)
	return nil
}
