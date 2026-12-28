package dispatch

import (
	kerneltrace "github.com/goatherdai/goatherd-kernel"
)

// persistGitDelta writes the manifest durably under the repository. Failure
// fails the seal: a proposal the orchestrator cannot settle is worse than a
// failed dispatch.
// proposalBasis is the host workspace state a container proposal was measured
// against. Persisting it is what lets select re-check the premise after a
// restart: the in-memory proposal cannot carry it across processes.
type proposalBasis struct {
	State  kerneltrace.WorkspaceState `json:"state"`
	Digest string                     `json:"digest"`
}

// proposalMeta is the small, restart-surviving record beside the manifest. The
// id is stored because the directory name is sanitized; the parent scope keeps
// one session's proposals out of another's registry.
type proposalMeta struct {
	ID             string `json:"id"`
	SessionID      string `json:"session_id"`
	ParentScopeID  string `json:"parent_scope_id"`
	WorkUnitID     string `json:"work_unit_id,omitempty"`
	RepoPath       string `json:"repo_path,omitempty"`
	World          string `json:"world"`
	Target         string `json:"target"`
	Result         string `json:"result,omitempty"`
	RunErr         string `json:"run_err,omitempty"`
	ManifestDigest string `json:"manifest_digest"`
	// AuthorityPlanDigest is the digest of the permission plan the dispatch
	// world was built to enforce — the same digest the jail lane recorded. It
	// is persisted so a proposal rehydrated in a later process still cites the
	// declaration it is being settled against, instead of a guess.
	AuthorityPlanDigest string `json:"authority_plan_digest,omitempty"`
	// Basis is the resolved host workspace state the manifest is measured
	// against (yaah-witj increment A). basis.json holds the FULL state, and is
	// what settlement verifies against — this directory refusing to rehydrate
	// without a digest-verified basis is what keeps select fail-closed. The
	// record is the legible identity of that same state: the backend and the
	// commit/tree, small enough to read and to cite, and the answer an envelope
	// falls back to when the state itself is no longer readable. The directory
	// is removed on settlement, so the post-settlement record is the settle fact
	// in the trace, which names the same basis.
	Basis *proposalBasisRecord `json:"basis,omitempty"`
}

const (
	proposalDeltaFile  = "delta.json"
	proposalBasisFile  = "basis.json"
	proposalMetaFile   = "meta.json"
	proposalReviewFile = "review.diff"
	// ProposalApplying and ProposalSettled are the settlement marker files.
	// Exported so internal/janitor reads the same literals rather than
	// duplicating them and silently desyncing (yaah-8esy review, F6).
	ProposalApplying = "applying.json"
	ProposalSettled  = "settled.json"
)

// Runtime-level proposal facts (not kernel ABI): the manifest is a world
// artifact, but its seal and settlement must still be legible in the causal
// record. The digest in the fact names exactly which bytes were persisted.
const (
	SchemaProposalSealed  = "yaah.proposal.sealed.v1"
	SchemaProposalSettled = "yaah.proposal.settled.v1"
)
