package dispatch

import (
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
)

// proposalSeq disambiguates proposal ids minted within the same nanosecond
// (parallel dispatches are invited), so ids — and their worktree paths — never
// collide.
var proposalSeq atomic.Uint64

// ProposalRegistry is one session's registry of open proposals. A proposal
// outlives the dispatch call that sealed it — the orchestrator settles it later
// — but it never leaves the session that owns it: under `web` or `acp-serve`,
// one session's tool must not list, show (which prints the diff), or settle
// another session's work (yaah-yox).
type ProposalRegistry struct {
	mu            sync.Mutex
	byID          map[string]*retainedProposal
	conflictFacts map[string]bool
	// reservations marks a proposal that an in-flight operation holds, keyed by
	// id with the operation kind as its value: one settlement (select, apply,
	// release, discard) or one continue/fork at a time. Both are reservations
	// rather than two maps so the pair that must exclude each other — settling a
	// proposal and continuing it — is decided by one lookup and cannot both hold
	// the same proposal (yaah-km2s; see settlement_reservation.go).
	reservations map[string]string
	// settleLocks serializes settlements that write the same parent tree, so a
	// three-way apply's write loop cannot interleave with another settlement of
	// that tree. Keyed by settlementTreeKey. Entries are session-lifetime by
	// design: the key space is bounded by the distinct parent trees (scopes or
	// repos) this session settles into, one mutex each; reclaiming a lock while
	// a waiter still holds it would race its re-creation (Robin #653 r2).
	settleLocks map[string]*sync.Mutex
	// transcripts reserves a durable report transcript for one in-flight
	// continue_from, and consumedTranscripts marks the ones a continuation has
	// already spent (yaah-szyp). Both live here because this registry is already
	// the session's consume-once authority for re-run artifacts; the claim is
	// in-process only, so a restarted session forgets it (increment 2 owns
	// durable cross-restart consumption).
	transcripts         map[string]bool
	consumedTranscripts map[string]bool
}

// NewProposalRegistry returns an empty registry for one session.
func NewProposalRegistry() *ProposalRegistry {
	return &ProposalRegistry{
		byID:          make(map[string]*retainedProposal),
		conflictFacts: make(map[string]bool),
	}
}

// add records a sealed proposal as open.
func (r *ProposalRegistry) add(p *retainedProposal) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byID == nil {
		r.byID = make(map[string]*retainedProposal)
	}
	r.byID[p.id] = p
}

// get returns an open proposal, or an error naming the id it could not find.
// Has reports whether the registry owns a proposal ID without consuming or
// otherwise touching it. Used by the work-unit manager to route settlement.
func (r *ProposalRegistry) Has(id string) bool {
	if r == nil {
		return false
	}
	_, err := r.get(id)
	return err == nil
}

// ReviewDiff returns one sealed proposal's reviewable diff and the files it
// changes (yaah-rkmw). It is the exported seam for a caller that must read the
// change without holding the proposal: the workflow host door's `include_diff`
// appends this text to a report-lane sub-agent's prompt, because that lane runs
// in a clean world with no proposal tool and cannot reach the worktree.
//
// The diff is the FULL sealed text, the same text `proposal show` pages from —
// not a display clip. Bounding a diff is a DISPLAY concern the envelopes own
// (they page it and name a retrieval route, yaah-9w01); this seam is the door's
// content read, so it must not silently drop bytes a reviewer was asked to
// judge. An unknown or already-settled id is an error naming the id: a caller
// that dispatches on a diff it could not read would be reviewing nothing.
func (r *ProposalRegistry) ReviewDiff(id string) (string, []string, error) {
	if r == nil {
		return "", nil, fmt.Errorf("proposal %q not found — no proposal registry is configured", id)
	}
	p, err := r.get(id)
	if err != nil {
		return "", nil, err
	}
	return p.reviewDiff(), p.changedFiles(), nil
}

// proposalNotFoundError is the ONE message both proposal lookups return for a
// missing id. Both lookups are registry membership, so "already settled"
// (settlement is consume-once) and "never opened in this session" are
// indistinguishable, and the message says both. It names the durable route a
// SETTLED proposal leaves — the settlement's trace fact (recorded on the parent
// scope) and the settlement envelope answered at settle time — and states the
// one exception instead of promising a route that may not exist: a discarded
// failed-seal artifact records no settle fact (its discard path appends none),
// so its discard envelope is the only record of what it was.
func proposalNotFoundError(id string) error {
	return fmt.Errorf("proposal %q not found — it may already have been settled (settlement is consume-once) or never opened in this session. A settled proposal's durable record is the settlement's trace fact and the envelope it answered at settle time — except a discarded failed-seal artifact, which records no settle fact, so its discard envelope is the only record; re-read those rather than re-querying the registry", id)
}

func (r *ProposalRegistry) get(id string) (*retainedProposal, error) {
	r.mu.Lock()
	p, ok := r.byID[id]
	r.mu.Unlock()
	if !ok {
		return nil, proposalNotFoundError(id)
	}
	return p, nil
}

// remove consumes a settled proposal: settlement is exactly once. Any terminal
// verb also dismisses a partial-apply merge journal: a consumed proposal must
// not leave a marker that reads as an interrupted merge forever (yaah-km2s).
func (r *ProposalRegistry) remove(id string) {
	r.mu.Lock()
	p := r.byID[id]
	delete(r.byID, id)
	r.mu.Unlock()
	// Best effort, outside the registry lock: the journal only exists on the
	// worktree lane, a missing one is success, and a cleanup failure must not
	// fail an otherwise complete settlement.
	if p != nil && p.repoPath != "" {
		_ = clearSettlementJournal(proposalSettlementJournalPath(p.repoPath, id))
	}
}

// claimContinue reserves a proposal for one continue/fork. It reports false
// when another operation already holds id — a second continue/fork, or a
// settlement of the same proposal — which is what keeps two callers from both
// seeding a continuation from the same sealed output, and from reading a
// proposal that a settlement is consuming (yaah-km2s).
func (r *ProposalRegistry) claimContinue(id string) bool {
	_, ok := r.reserve(id, reservationContinue)
	return ok
}

// releaseContinue clears a claimContinue reservation (deferred by the continue
// path, including on refusal/failure).
func (r *ProposalRegistry) releaseContinue(id string) {
	r.releaseReservation(id, reservationContinue)
}

// claimTranscript reserves a durable report transcript for one continue_from
// (yaah-szyp), so two callers cannot reseed the same conversation at once and
// both produce a report from it.
func (r *ProposalRegistry) claimTranscript(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.transcripts == nil {
		r.transcripts = make(map[string]bool)
	}
	if r.transcripts[id] {
		return false
	}
	r.transcripts[id] = true
	return true
}

// releaseTranscript clears a claimTranscript reservation (deferred by the
// continue_from path, including on refusal/failure).
func (r *ProposalRegistry) releaseTranscript(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.transcripts, id)
}

// consumeTranscript marks a transcript as spent: the continuation that used it
// produced a report, so the same conversation is not replayed a second time.
func (r *ProposalRegistry) consumeTranscript(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.consumedTranscripts == nil {
		r.consumedTranscripts = make(map[string]bool)
	}
	r.consumedTranscripts[id] = true
}

// transcriptConsumed reports whether a continuation already spent id.
func (r *ProposalRegistry) transcriptConsumed(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.consumedTranscripts[id]
}

// all returns the open proposals, ordered by id so a listing is stable.
func (r *ProposalRegistry) all() []*retainedProposal {
	r.mu.Lock()
	ps := make([]*retainedProposal, 0, len(r.byID))
	for _, p := range r.byID {
		ps = append(ps, p)
	}
	r.mu.Unlock()
	sort.Slice(ps, func(i, j int) bool { return ps[i].id < ps[j].id })
	return ps
}
