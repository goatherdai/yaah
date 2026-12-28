package dispatch

import (
	"strings"
	"sync"
)

// PendingScopeIDs lists the scope IDs of open proposals awaiting
// settlement. The scope reaper's live set includes them: an open proposal
// keeps its scope active on purpose, so the reaper must not treat it as
// an orphan (yaah-95ri.4).
func (r *ProposalRegistry) PendingScopeIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.byID))
	for _, p := range r.byID {
		ids = append(ids, p.scopeID)
	}
	return ids
}

// PendingProposalScopeIDs exposes the open proposals' scope IDs for the
// scope reaper's live set (yaah-95ri.4).
func (rt *RetainedRuntime) PendingProposalScopeIDs() []string {
	if rt.Proposals == nil {
		return nil
	}
	return rt.Proposals.PendingScopeIDs()
}

// inFlightScopes is the shared live set of container/worktree dispatch
// scopes currently between fork and teardown/seal. RetainedRuntime holds
// it behind a pointer so its pass-by-value copies share one set.
type inFlightScopes struct {
	mu  sync.Mutex
	ids map[string]struct{}
}

func newInFlightScopes() *inFlightScopes {
	return &inFlightScopes{ids: make(map[string]struct{})}
}

func (f *inFlightScopes) begin(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids[id] = struct{}{}
}

func (f *inFlightScopes) end(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.ids, id)
}

func (f *inFlightScopes) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := make([]string, 0, len(f.ids))
	for id := range f.ids {
		ids = append(ids, id)
	}
	return ids
}

// EnsureInFlight initializes the shared in-flight live set. Call once at
// construction, before the runtime is copied into the dispatch paths
// (yaah-95ri.6).
func (rt *RetainedRuntime) EnsureInFlight() {
	if rt.inFlight == nil {
		rt.inFlight = newInFlightScopes()
	}
}

// dispatchScopeKey normalizes an owner id to the kernel scope-ID form
// ("scope:<id>") — the form scope.ID() reports, the reaper compares
// against, and Begin/End must therefore agree on (yaah-95ri.6 review).
func dispatchScopeKey(id string) string {
	if strings.HasPrefix(id, "scope:") {
		return id
	}
	return "scope:" + id
}

// BeginDispatchScope marks a container or worktree dispatch scope as in
// flight so the scope reaper spares it for as long as the dispatch runs
// (yaah-95ri.6). Accepts either the raw owner id or the kernel scope-ID
// form.
func (rt *RetainedRuntime) BeginDispatchScope(id string) {
	if rt.inFlight == nil {
		return
	}
	rt.inFlight.begin(dispatchScopeKey(id))
}

// EndDispatchScope clears a dispatch scope's in-flight mark. Accepts
// either form; see dispatchScopeKey.
func (rt *RetainedRuntime) EndDispatchScope(id string) {
	if rt.inFlight == nil {
		return
	}
	rt.inFlight.end(dispatchScopeKey(id))
}

// InFlightDispatchScopeIDs returns the in-flight dispatch scope IDs
// unioned with pending retained-proposal scope IDs — the scope reaper's
// live-set complement: these scopes are mid-dispatch or awaiting
// settlement and must never be reaped, however long the dispatch runs
// (yaah-95ri.6).
func (rt *RetainedRuntime) InFlightDispatchScopeIDs() []string {
	var ids []string
	if rt.inFlight != nil {
		ids = rt.inFlight.list()
	}
	// Pending proposals are spared regardless of in-flight bookkeeping —
	// a runtime without an initialized live set must not silently stop
	// protecting unsettled proposals (yaah-95ri.6 review).
	return append(ids, rt.PendingProposalScopeIDs()...)
}
