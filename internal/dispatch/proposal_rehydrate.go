package dispatch

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/goatherd-runtime/sandbox"
)

// LoadProposalRegistry rebuilds the container-proposal registry from the
// durable artifacts under <repo>/.yaah/proposals. It is scoped to one session
// by the durable session id recorded at seal (the old parent scope id is the
// fallback for artifacts written before that field existed), so two sessions in
// the same repository never see each other's proposals. The rehydrated
// proposal is bound to the *current* root scope, because a restart gives the
// session a new one while the host basis is persisted with the manifest.
//
// Bad artifacts are reported and skipped, never applied: a manifest without a
// matching basis, a digest mismatch, or an interrupted-settlement marker is a
// reason to stop and inspect, not to guess. A proposal that was already settled
// (settled marker present, or its directory removed after the host write) is
// consumed rather than resurrected.
func LoadProposalRegistry(repoPath string, mgr *goatherd.ScopeManager, rootScopeID, sessionID string, workUnitID ...string) (*ProposalRegistry, []string) {
	reg := NewProposalRegistry()
	var warnings []string

	// Container proposals: durable artifacts under <repo>/.yaah/proposals.
	switch {
	case strings.TrimSpace(repoPath) == "":
		warnings = append(warnings, "proposal rehydrate: no repository path — container proposals are not visible")
	case rootScopeID == "":
		warnings = append(warnings, "proposal rehydrate: no root scope — container proposals are not visible")
	default:
		root := filepath.Join(repoPath, ".yaah", "proposals")
		entries, err := os.ReadDir(root)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			warnings = append(warnings, fmt.Sprintf("proposal rehydrate: read %s: %v", root, err))
		default:
			for _, entry := range entries {
				if !entry.IsDir() {
					continue
				}
				dir := filepath.Join(root, entry.Name())
				p, warn, err := loadGitDeltaProposal(dir, repoPath, mgr, rootScopeID, sessionID)
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("proposal rehydrate: %s: %v", dir, err))
					continue
				}
				if p == nil {
					if warn != "" {
						warnings = append(warnings, warn)
					}
					continue
				}
				reg.add(p)
			}
		}
	}

	// Worktree proposals: the kernel recovered the scopes and sealed outputs
	// from the trace; the sealed output carries the proposal state itself.
	warnings = append(warnings, loadWorktreeProposals(reg, mgr, repoPath, rootScopeID, sessionID, workUnitID...)...)

	// Failed-seal artifacts are open proposals too: the runtime kept their
	// worktree and transcript, so a host can recover or discard them.
	warnings = append(warnings, loadFailedSealProposals(reg, mgr, RetainedRuntime{
		RepoPath:    repoPath,
		RootScopeID: rootScopeID,
		SessionID:   sessionID,
	})...)

	return reg, warnings
}

// loadWorktreeProposals rebuilds the worktree lane's open proposals from the
// recovered scope tree. A scope that is active and owns a re-adopted worktree
// sandbox, with an unconsumed sealed output, is an open proposal; the sealed
// output's metadata supplies the id, result, and continuation params, its
// snapshot supplies the conversation, and its retained diff is the review
// text. Recovery also rebuilds the proposal half of the review pair, so the
// decision can still be recorded after a restart.
// recordedRepoPath resolves the repository a rehydrated proposal settles
// into. The seal's path wins: a work-unit proposal was cut from its root
// worktree, not from the repo this process happened to start in. A missing
// recorded path is a hard refusal, never a silent re-binding.
func recordedRepoPath(metaRepo, fallback string) (string, error) {
	if metaRepo == "" {
		return fallback, nil
	}
	if _, err := os.Stat(metaRepo); err != nil {
		return "", fmt.Errorf("recorded repo %s unavailable: %w", metaRepo, err)
	}
	return metaRepo, nil
}

// proposalBelongsToUnit decides whether a sealed proposal may enter a
// work unit's registry. An empty unitID keeps the single-unit behavior.
func proposalBelongsToUnit(meta retainedProposalMeta, rootScopeID, unitID string) bool {
	if unitID == "" {
		return true
	}
	if meta.WorkUnitID != "" {
		return meta.WorkUnitID == unitID
	}
	return meta.ParentScopeID == rootScopeID
}

func loadWorktreeProposals(reg *ProposalRegistry, mgr *goatherd.ScopeManager, repoPath, rootScopeID, sessionID string, workUnitID ...string) []string {
	var unitID string
	if len(workUnitID) > 0 {
		unitID = workUnitID[0]
	}
	if mgr == nil {
		return nil
	}
	var warnings []string
	for _, scope := range mgr.AllScopes() {
		if scope.State() != goatherd.ScopeActive {
			continue
		}
		addr, ok := scope.Sandbox().(sandbox.Addressed)
		if !ok || addr.Address() == "" {
			continue
		}
		workdir := addr.Address()
		for _, out := range mgr.OutputsForScope(scope.ID()) {
			if out.State() != goatherd.OutputUnconsumed {
				continue
			}
			meta, transcript, err := proposalMetaFromOutput(out)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("proposal rehydrate: %s: %v", workdir, err))
				continue
			}
			// Scope by session: the durable session id is the key, and the
			// recorded parent scope is the fallback for old seals. Anything
			// that cannot prove it belongs to this session is skipped, never
			// surfaced.
			switch {
			case sessionID != "" && meta.SessionID != "":
				if meta.SessionID != sessionID {
					continue
				}
			case sessionID == "" && meta.SessionID != "" && meta.ParentScopeID != rootScopeID:
				warnings = append(warnings, fmt.Sprintf("proposal %s: session id unavailable and the root scope differs; not rehydrated", meta.ID))
				continue
			case meta.SessionID == "" && meta.ParentScopeID != rootScopeID:
				// A seal from another session (or one that cannot prove its
				// session): not ours to settle.
				continue
			}
			// Work units share one ScopeManager and session id. A proposal
			// must additionally belong to this unit, or every unit registry
			// would contain every unit's proposals and FindProposal could
			// settle one against the wrong root.
			if !proposalBelongsToUnit(meta, rootScopeID, unitID) {
				continue
			}
			id := meta.ID
			if id == "" {
				// proposalSealOptions always writes the id; a missing one is a
				// malformed seal, not a reason to invent an opaque id.
				warnings = append(warnings, fmt.Sprintf("proposal rehydrate: %s: sealed proposal metadata has no id", workdir))
				continue
			}
			parent := rootScopeID
			if parent == "" && scope.Parent() != nil {
				parent = scope.Parent().ID()
			}
			// The seal's repo path is authoritative: a work-unit proposal
			// was cut from its root worktree W, not from the canonical repo
			// this process was launched in. Re-binding it to the latter
			// would make drift checks and release exports read/write the
			// wrong tree. An unavailable recorded repo is a hard skip.
			propRepo, rerr := recordedRepoPath(meta.RepoPath, repoPath)
			if rerr != nil {
				warnings = append(warnings, fmt.Sprintf("proposal %s: %v; not rehydrated", meta.ID, rerr))
				continue
			}
			// Rebuild the review pair. A decided proposal is left without a
			// fact id so settlement does not record a second decision.
			var reviewProposal *goatherd.MergeProposal
			reviewFactID := ""
			if review, ok := mgr.MergeReview(scope.ID()); ok && review.Decision == nil {
				reviewProposal = review.Proposal
				reviewFactID = review.ProposedFactID
			}
			reg.add(&retainedProposal{
				id:             id,
				scopeID:        scope.ID(),
				workdir:        workdir,
				output:         out,
				result:         meta.Result,
				runErr:         meta.RunErr,
				transcript:     transcript,
				params:         meta.Params,
				timeout:        time.Duration(meta.TimeoutMS) * time.Millisecond,
				stopReason:     meta.StopReason,
				parentID:       parent,
				mgr:            mgr,
				repoPath:       propRepo,
				workUnitID:     meta.WorkUnitID,
				reviewProposal: reviewProposal,
				reviewFactID:   reviewFactID,
				// A rehydrated worktree proposal cites the same declaration the
				// seal did, so its settlement fact names the plan the world
				// enforced instead of a digest this process cannot know. An empty
				// value is a seal from before the citation existed: settlement
				// records no citation rather than inventing one.
				authorityPlanDigest: meta.AuthorityPlanDigest,
				world:               "worktree",
				// The seal's own legible basis record. The output's baseline is
				// the state and answers first; this is what the envelope still
				// reports if a recovered output no longer carries one, which is
				// the whole reason the seal persisted it (yaah-witj A).
				sealBasisRecord: meta.Basis,
			})
		}
	}
	return warnings
}

// loadGitDeltaProposal rehydrates one artifact directory. A nil proposal with
// no error means the directory was intentionally consumed (settled marker) and
// is not a problem; a nil proposal with a warning means it was quarantined.
func loadGitDeltaProposal(dir, repoPath string, mgr *goatherd.ScopeManager, rootScopeID, sessionID string) (*retainedProposal, string, error) {
	var meta proposalMeta
	if err := readJSON(filepath.Join(dir, proposalMetaFile), &meta); err != nil {
		return nil, "", fmt.Errorf("read metadata: %w", err)
	}
	if meta.ID == "" {
		return nil, "", errors.New("metadata has no proposal id")
	}
	if meta.World != "container" {
		return nil, fmt.Sprintf("proposal %s: world %q is not a container proposal — not rehydrated", meta.ID, meta.World), nil
	}
	// A proposal belongs to the session that sealed it. The parent scope id
	// changes across a restart, so the durable session id is the key; the old
	// parent id is the fallback for artifacts sealed before this field existed.
	switch {
	case sessionID != "" && meta.SessionID != "":
		if meta.SessionID != sessionID {
			return nil, "", nil
		}
	case sessionID == "" && meta.SessionID != "" && meta.ParentScopeID != rootScopeID:
		return nil, fmt.Sprintf("proposal %s: session id unavailable and the root scope differs; not rehydrated", meta.ID), nil
	case meta.SessionID == "" && meta.ParentScopeID != rootScopeID:
		// A legacy artifact from another session: not ours to settle.
		return nil, "", nil
	}
	if want := proposalArtifactDir(repoPath, meta.ID); filepath.Clean(want) != filepath.Clean(dir) {
		return nil, "", fmt.Errorf("metadata id %q does not match its directory name", meta.ID)
	}

	if _, err := os.Stat(filepath.Join(dir, proposalSettled)); err == nil {
		// The host write already happened; the crash happened between the
		// marker and the removal. Consume the leftovers instead of
		// resurrecting a proposal that could be applied twice.
		if rerr := os.RemoveAll(dir); rerr != nil {
			return nil, fmt.Sprintf("proposal %s: settled marker found but cleanup failed: %v", meta.ID, rerr), nil
		}
		return nil, "", nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, "", fmt.Errorf("check settled marker: %w", err)
	}
	if _, err := os.Stat(filepath.Join(dir, proposalApplying)); err == nil {
		return nil, fmt.Sprintf("proposal %s: interrupted settlement marker present at %s — inspect the host tree and remove the artifact manually; not rehydrated", meta.ID, dir), nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, "", fmt.Errorf("check applying marker: %w", err)
	}
	if meta.Target == "session" {
		return nil, fmt.Sprintf("proposal %s: session-target proposals are session-lifetime (the container they settle into is gone) — not rehydrated", meta.ID), nil
	}

	deltaData, err := os.ReadFile(filepath.Join(dir, proposalDeltaFile))
	if err != nil {
		return nil, "", fmt.Errorf("read manifest: %w", err)
	}
	sum := sha256.Sum256(deltaData)
	if meta.ManifestDigest == "" || fmt.Sprintf("%x", sum) != meta.ManifestDigest {
		return nil, "", fmt.Errorf("manifest digest does not match metadata (persisted %s, computed %x)", meta.ManifestDigest, sum)
	}
	var delta GitDelta
	if err := json.Unmarshal(deltaData, &delta); err != nil {
		return nil, "", fmt.Errorf("parse manifest: %w", err)
	}
	if err := validateDelta(&delta); err != nil {
		return nil, "", fmt.Errorf("validate manifest: %w", err)
	}

	var basis proposalBasis
	if err := readJSON(filepath.Join(dir, proposalBasisFile), &basis); err != nil {
		return nil, "", fmt.Errorf("read host basis: %w", err)
	}
	if basis.State.Backend != "git" {
		return nil, "", fmt.Errorf("host basis backend is %q; container settlement needs the git host root", basis.State.Backend)
	}
	computed, derr := basis.State.Digest()
	if derr != nil {
		return nil, "", fmt.Errorf("digest host basis: %w", derr)
	}
	if basis.Digest == "" || computed != basis.Digest {
		return nil, "", fmt.Errorf("host basis digest %s does not match the persisted state (%s)", basis.Digest, computed)
	}

	review := ""
	if data, err := os.ReadFile(filepath.Join(dir, proposalReviewFile)); err == nil {
		review = string(data)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, "", fmt.Errorf("read review: %w", err)
	}

	propRepo, rerr := recordedRepoPath(meta.RepoPath, repoPath)
	if rerr != nil {
		return nil, "", fmt.Errorf("proposal %s: %w", meta.ID, rerr)
	}

	return &retainedProposal{
		id:          meta.ID,
		delta:       &delta,
		review:      review,
		result:      meta.Result,
		runErr:      meta.RunErr,
		parentID:    rootScopeID,
		mgr:         mgr,
		repoPath:    propRepo,
		workUnitID:  meta.WorkUnitID,
		basisState:  basis.State,
		basisDigest: basis.Digest,
		artifactDir: dir,
		deltaDigest: meta.ManifestDigest,
		// A rehydrated proposal cites the same declaration the seal did, so
		// its settlement fact names the plan the world enforced rather than a
		// digest this process cannot know.
		authorityPlanDigest: meta.AuthorityPlanDigest,
		world:               "container",
		// The seal's legible basis record, kept as the reporting fallback.
		// basis.json above stays authoritative: this path refuses to rehydrate
		// at all without a digest-verified state, so the record never stands in
		// for a verification it cannot support (yaah-witj increment A).
		sealBasisRecord: meta.Basis,
	}, "", nil
}

func readJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}
