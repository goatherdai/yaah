package tools

// supervise_scope.go is the supervise tool's membership boundary (yaah-fy28,
// design §4.7): the batch binds to the LIVE DESCENDANTS of the calling scope,
// and the root scope is never in it.
//
// The kernel scope tree is the only place the parent relation exists — the run
// registry knows scope IDs and run metadata, not who forked whom — so the
// filter is a read of the session's ScopeManager joined onto the snapshot the
// Snapshotter already produces. Filtering the SNAPSHOT SOURCE (rather than the
// decisions) is what makes the boundary airtight: a non-descendant never
// appears in the text the model reads, so naming one cannot resolve to a scope
// the batch would act on, and the arbiter reports it as a stale name instead of
// an intervention on a worker this loop does not own.

import (
	goatherd "github.com/goatherdai/goatherd-runtime"

	"github.com/goatherdai/yaah/internal/supervisionapi"
)

// The parent walk is bounded by supervisionapi.MaxScopeDepth — a scope tree is
// finite by construction, and the bound only stops a corrupted parent pointer
// from spinning a snapshot read, which is a poll on the model's turn path. The
// constant is shared with the reaper's depth sweep (the other parent walk in
// the tree) because both read the same tree: it lives in supervisionapi, the
// one package on both sides of the boundary, since this package must not import
// the agent family back.

// DescendantSnapshot restricts a snapshot source to one scope's descendants:
// a source that says which scopes the calling loop may supervise.
//
// It keeps FINISHED descendants as well as live ones. A finished worker's
// facts are the last thing a supervisor reads — "what did it actually do" — and
// the batch's own membership rule (live, non-root) is what stops it being a
// target.
type DescendantSnapshot struct {
	// Source is the session's snapshot source (the Snapshotter, normally).
	// Nil yields an empty snapshot.
	Source supervisionapi.SnapshotSource

	// Scopes is the session's scope tree — the parent relation. A
	// DescendantSnapshot cannot prove any scope is a descendant without it, so
	// a nil tree yields an EMPTY snapshot: the conservative failure. Reporting
	// "no workers" makes a batch report Done immediately, which is visible to
	// the caller; reporting "every worker" would hand one loop another loop's
	// workers, which is not.
	Scopes *goatherd.ScopeManager

	// Caller is the calling scope whose strict descendants are kept. Empty
	// yields an empty snapshot: nothing is a descendant of nothing.
	Caller string
}

// Snapshot reads the source and keeps the calling scope's descendants.
func (d *DescendantSnapshot) Snapshot() supervisionapi.Snapshot {
	if d == nil || d.Source == nil {
		return supervisionapi.Snapshot{}
	}
	snap := d.Source.Snapshot()
	descendants := d.descendants()
	if len(descendants) == 0 {
		// Nothing is provably this caller's: report an empty batch rather
		// than the whole session's workers.
		snap.Agents = nil
		return snap
	}
	kept := make([]supervisionapi.AgentSnapshot, 0, len(snap.Agents))
	for _, agent := range snap.Agents {
		if !descendants[agent.ScopeID] {
			continue
		}
		kept = append(kept, agent)
	}
	snap.Agents = kept
	// Dropped stays as the source reported it: it counts agents the BUILDER
	// could not fit, which is a different fact from what this filter removed.
	return snap
}

// ScopeSet reports the scope IDs this filter keeps — the caller's descendants —
// without building the snapshot: the same parent walk Snapshot takes, and
// nothing else. It is what makes the batch's auto-release trigger cheap
// (yaah-e5ef, supervisionapi.ScopeSetSource): the batch intersects this set with
// the run registry's live runs instead of paying a snapshot's per-agent trace
// reads on a worker's teardown goroutine.
//
// The set is the filter's own decision, so it holds FINISHED descendants as well
// as live ones (see the type comment); a caller that also reads the registry
// gets the live member set, which is the batch's membership rule. The second
// return is about the tree, not the set: a caller with no scope tree and no
// caller can name no descendants, and reporting that as "unknown" rather than as
// an empty set keeps the two reads distinguishable — the same nil-input cases
// Snapshot answers with an empty membership.
func (d *DescendantSnapshot) ScopeSet() (map[string]bool, bool) {
	if d == nil || d.Source == nil {
		// Snapshot describes nothing at all without a source; the same answer
		// here keeps the two reads from disagreeing.
		return nil, true
	}
	if d.Scopes == nil || d.Caller == "" {
		// No tree or no caller names no descendant — that is "I cannot say",
		// not an authoritative empty set. Reporting it as an empty set would
		// let the batch's auto-release fire over live workers it merely could
		// not see; ok=false keeps it on the full-snapshot fallback instead.
		return nil, false
	}
	return d.descendants(), true
}

// descendants is the set of scope IDs strictly below the caller. Recomputed
// per read on purpose: a worker dispatched while the loop is running joins its
// caller's subtree, and the loop should see it on the next tick without
// re-binding (the binding is the batch and its caller, not a frozen list).
func (d *DescendantSnapshot) descendants() map[string]bool {
	if d == nil || d.Scopes == nil || d.Caller == "" {
		return nil
	}
	out := make(map[string]bool, 8)
	for _, scope := range d.Scopes.AllScopes() {
		id := scope.ID()
		if id == d.Caller {
			continue
		}
		for parent, depth := scope.Parent(), 0; parent != nil && depth < supervisionapi.MaxScopeDepth; parent, depth = parent.Parent(), depth+1 {
			if parent.ID() == d.Caller {
				out[id] = true
				break
			}
		}
	}
	return out
}
