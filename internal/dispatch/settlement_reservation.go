package dispatch

// settlement_reservation.go owns the two guarantees that make a yaah-mediated
// settlement exclusive (yaah-km2s): one in-flight reservation per proposal, and
// one lock per parent tree.
//
// Both exist because settlement is not one atomic step at this layer. The
// kernel's own Settle takes its parent settle lock around ITS write, but the
// worktree lane's three-way apply writes the parent tree itself, before the
// sealed output is consumed, and the container lane writes whole-path
// post-images. Two settlements of one proposal could therefore both pass the
// "is this output unconsumed" check and both write, and a discard could race an
// in-flight continue that is reading the same sealed output.
//
// The guarantee provided, and its edge:
//
//   - Per proposal: a settlement (select, apply in either strategy, release,
//     discard) and a continue/fork are mutually exclusive for one proposal id,
//     in this session's registry. A refused verb performs no parent-tree write.
//     The reservation is in-process only, so it does not span processes; the
//     worktree lane's kernel-side output lock (ErrOutputConsumed) is what
//     survives a restart, and the container lane's manifest removal is
//     eventually consistent rather than atomic across processes.
//   - Per parent tree: settlements of a proposal that share a parent scope
//     serialize, so a three-way apply cannot interleave its writes with another
//     settlement's write of the same tree. The kernel's unexported
//     lockParentSettle is not reachable from this layer, so this lock is the
//     yaah-side equivalent; it is always taken OUTSIDE the kernel call, which
//     keeps the acquisition order one-way and gives the kernel's own parent lock
//     nothing to contend with.
//
// Everything beyond that stays advisory: the kernel's path_disjoint overlap
// check, and yaah's driftedApplyPaths precheck, remain pre-write refusals rather
// than mutual exclusion.

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Reservation kinds. One map carries both, so the two operations that must
// exclude each other are decided by a single lookup and cannot both hold a
// proposal.
const (
	reservationSettlement = "settlement"
	reservationContinue   = "continue"
)

// ErrSettlementInFlight reports that a settlement verb was refused because the
// proposal is already held by another operation. It is a refusal, not a
// failure: nothing was written to the parent tree, and the same call can be
// retried once the holder finishes.
var ErrSettlementInFlight = errors.New("settlement in flight")

// reserve claims id for one in-flight operation. It reports the current holder
// and false when another operation already holds the proposal.
func (r *ProposalRegistry) reserve(id, kind string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reservations == nil {
		r.reservations = make(map[string]string)
	}
	if holder, ok := r.reservations[id]; ok {
		return holder, false
	}
	r.reservations[id] = kind
	return "", true
}

// releaseReservation clears a reservation the caller owns. The kind is checked
// before the delete so a deferred release that runs after the next operation
// already claimed the proposal cannot free that newer reservation.
func (r *ProposalRegistry) releaseReservation(id, kind string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reservations[id] == kind {
		delete(r.reservations, id)
	}
}

// reservationHolder reports which operation currently holds id.
func (r *ProposalRegistry) reservationHolder(id string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	holder, ok := r.reservations[id]
	return holder, ok
}

// claimSettlement reserves a proposal for one in-flight settlement, and reports
// the current holder when it is refused. Every settlement verb goes through it,
// on both lanes, which is what keeps two concurrent settles from both writing
// the parent tree and both consuming the sealed output.
func (r *ProposalRegistry) claimSettlement(id string) (string, bool) {
	return r.reserve(id, reservationSettlement)
}

// releaseSettlement clears a claimSettlement reservation (deferred by the
// settlement path, including on refusal/failure).
func (r *ProposalRegistry) releaseSettlement(id string) {
	r.releaseReservation(id, reservationSettlement)
}

// beginSettlement takes both guarantees a settlement needs before it touches
// anything: the proposal's own reservation (so a concurrent settle or continue
// is refused rather than interleaved) and the parent-tree lock (so two
// settlements of one tree serialize their writes). The returned func releases
// them in reverse order and is safe to call once, deferred by the caller.
func (r *ProposalRegistry) beginSettlement(p *retainedProposal) (func(), error) {
	if p == nil {
		return nil, errors.New("proposal: no proposal record to settle")
	}
	if holder, ok := r.claimSettlement(p.id); !ok {
		return nil, inFlightRefusal(p.id, holder)
	}
	unlock := r.lockParentTree(p.settlementTreeKey())
	return func() {
		unlock()
		r.releaseSettlement(p.id)
	}, nil
}

// settleClaimed settles a proposal whose reservation the caller ALREADY holds
// — continue's consume-original discard runs under the continue claim. It
// takes the parent-tree lock but never claims or releases the reservation:
// releasing the continue claim before the nested discard would let a second
// continue seed from the still-unconsumed source (Robin #653 r2). The caller's
// deferred release frees the reservation once the source is consumed.
func (r *ProposalRegistry) settleClaimed(ctx context.Context, p *retainedProposal, action string) (Settlement, error) {
	if p == nil {
		return Settlement{}, errors.New("proposal: no proposal record to settle")
	}
	unlock := r.lockParentTree(p.settlementTreeKey())
	defer unlock()
	return r.settleRetainedProposalDefault(ctx, p.id, action)
}

// lockParentTree acquires the settle lock for one parent tree and returns its
// release function. An empty key serializes nothing, which is the honest
// answer for a proposal that names neither a parent scope nor a repository.
func (r *ProposalRegistry) lockParentTree(key string) func() {
	if key == "" {
		return func() {}
	}
	r.mu.Lock()
	if r.settleLocks == nil {
		r.settleLocks = make(map[string]*sync.Mutex)
	}
	lock, ok := r.settleLocks[key]
	if !ok {
		lock = &sync.Mutex{}
		r.settleLocks[key] = lock
	}
	r.mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

// settlementTreeKey names the tree a settlement writes into. Settlements that
// share a parent scope serialize; a proposal with no parent scope falls back to
// the repository it settles into.
func (p *retainedProposal) settlementTreeKey() string {
	if p == nil {
		return ""
	}
	if p.parentID != "" {
		return "scope:" + p.parentID
	}
	return "repo:" + p.repoPath
}

// inFlightRefusal renders the refusal for a proposal another operation holds,
// naming the operation so the caller knows whether to wait for a settlement or
// for a continue/fork.
func inFlightRefusal(id, holder string) error {
	what := "another settlement (select, apply, release, or discard)"
	if holder == reservationContinue {
		what = "a continue/fork of this proposal"
	}
	return fmt.Errorf("proposal %q: %s is in progress, so this request was refused before any parent-tree write: %w", id, what, ErrSettlementInFlight)
}
