package dispatch

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
)

// persistGitDelta writes the manifest and everything settlement needs to
// survive a restart: the host basis and a small metadata record beside it. The
// manifest digest is returned so the seal fact and later verification can name
// exactly what was persisted. Failure fails the seal: a proposal the
// orchestrator cannot settle is worse than a failed dispatch.
//
// authorityPlanDigest is the compiled permission plan the dispatch world
// enforced. Persisting it is what keeps one declaration covering both lanes
// across a restart: the seal and the settlement each cite the digest the jail
// lane recorded, so a reader can tell whether the world and its settlement
// enforced the same declaration. An empty digest records no citation (a
// proposal sealed by a caller that declares no authority).
func persistGitDelta(
	ctx context.Context,
	repoPath, id string,
	delta *GitDelta,
	review, result, runErr, sessionID, parentScopeID, target string,
	basis kerneltrace.WorkspaceState,
	basisDigest string,
	authorityPlanDigest string,
) (dir, digest string, err error) {
	if err := validateDelta(delta); err != nil {
		return "", "", err
	}
	if basisDigest == "" {
		return "", "", errors.New("persist delta: the host basis digest is required")
	}
	computed, derr := basis.Digest()
	if derr != nil {
		return "", "", fmt.Errorf("persist delta: digest host basis: %w", derr)
	}
	if computed != basisDigest {
		return "", "", fmt.Errorf("persist delta: host basis digest %s does not match the state (%s)", basisDigest, computed)
	}
	if err := ensureProposalPathsExcluded(ctx, repoPath); err != nil {
		return "", "", fmt.Errorf("exclude proposal path from git: %w", err)
	}
	dir = proposalArtifactDir(repoPath, id)
	// The directory name is a sanitized id; two raw ids must never share one
	// artifact directory and silently overwrite each other's metadata.
	if existing, rerr := os.ReadFile(filepath.Join(dir, proposalMetaFile)); rerr == nil {
		var meta proposalMeta
		if json.Unmarshal(existing, &meta) == nil && meta.ID != "" && meta.ID != id {
			return "", "", fmt.Errorf("proposal artifact directory %s already belongs to %s", dir, meta.ID)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", fmt.Errorf("create proposal dir %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(delta, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("marshal delta: %w", err)
	}
	sum := sha256.Sum256(data)
	digest = fmt.Sprintf("%x", sum)
	basisData, err := json.MarshalIndent(proposalBasis{State: basis, Digest: basisDigest}, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("marshal basis: %w", err)
	}
	metaData, err := json.MarshalIndent(proposalMeta{
		ID:                  id,
		SessionID:           sessionID,
		ParentScopeID:       parentScopeID,
		RepoPath:            repoPath,
		World:               "container",
		Target:              target,
		Result:              result,
		RunErr:              runErr,
		ManifestDigest:      digest,
		AuthorityPlanDigest: authorityPlanDigest,
		Basis:               basisRecord(basis),
	}, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("marshal proposal meta: %w", err)
	}

	written := []struct {
		name string
		data []byte
	}{
		{proposalDeltaFile, data},
		{proposalBasisFile, basisData},
		{proposalMetaFile, metaData},
	}
	if review != "" {
		written = append(written, struct {
			name string
			data []byte
		}{proposalReviewFile, []byte(review)})
	}
	for _, f := range written {
		p := filepath.Join(dir, f.name)
		if err := atomicWriteFile(p, f.data, 0o600); err != nil {
			return "", "", fmt.Errorf("write %s: %w", p, err)
		}
	}
	// A crash after the seal must leave a readable manifest, so sync the files
	// and (best-effort) the directory. Directory fsync is not portable; its
	// failure cannot make the manifest unreadable, so it is not fatal.
	for _, f := range written {
		if err := syncFile(filepath.Join(dir, f.name)); err != nil {
			return "", "", fmt.Errorf("sync %s: %w", filepath.Join(dir, f.name), err)
		}
	}
	_ = syncDir(dir)
	return dir, digest, nil
}

// syncFile flushes one file's contents to stable storage. The handle is opened
// read-write because Windows' FlushFileBuffers requires GENERIC_WRITE; a
// read-only handle fails with "Access is denied".
func syncFile(p string) error {
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// syncDir flushes a directory entry (best-effort: not every platform allows
// opening a directory for sync).
func syncDir(dir string) error {
	// Directory fsync is a POSIX durability primitive. Windows does not
	// support Sync on a directory handle (it fails with "Access is denied"),
	// and NTFS journals its metadata, so the rename/remove durability this
	// protects is already guaranteed there (yaah-km2s, CI windows).
	if runtime.GOOS == "windows" {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// exportGitDelta copies a released proposal's artifact directory to a retention
// path. The proposal directory itself is removed when the release consumes it,
// so the copy is what makes the release honest.
func exportGitDelta(ctx context.Context, p *retainedProposal) (string, error) {
	if p.artifactDir == "" {
		return "", errors.New("no proposal artifact directory to export")
	}
	if err := ensureProposalPathsExcluded(ctx, p.repoPath); err != nil {
		return "", fmt.Errorf("exclude release path from git: %w", err)
	}
	dst := filepath.Join(proposalReleaseRoot(p.repoPath), sanitizeRetainedID(p.id))
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return "", err
	}
	for _, name := range []string{proposalDeltaFile, proposalBasisFile, proposalMetaFile, proposalReviewFile} {
		src := filepath.Join(p.artifactDir, name)
		data, err := os.ReadFile(src)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if err := atomicWriteFile(filepath.Join(dst, name), data, 0o600); err != nil {
			return "", err
		}
	}
	return dst, nil
}
