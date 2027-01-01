package supervision

import (
	"sort"
	"sync"
)

// RootScopes is the set of scope IDs that are anchors, not agents: a
// session's own root and the root of every work unit. Anchors are never batch
// members, reaped, or steered. Keeping them as a value passed into the
// supervision components avoids a process-global registry — several roots can
// coexist in one process without leaking into each other's supervision.
//
// The set is safe for concurrent use: wiring registers work-unit roots while
// the supervisor service's drain loop may already be reading it.
type RootScopes struct {
	mu  sync.RWMutex
	ids map[string]struct{}
}

// NewRootScopes returns a set containing ids.
func NewRootScopes(ids ...string) *RootScopes {
	r := &RootScopes{ids: make(map[string]struct{}, len(ids))}
	r.Add(ids...)
	return r
}

// Add adds ids to the set. Empty ids are ignored.
func (r *RootScopes) Add(ids ...string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ids == nil {
		r.ids = make(map[string]struct{}, len(ids))
	}
	for _, id := range ids {
		if id != "" {
			r.ids[id] = struct{}{}
		}
	}
}

// Contains reports whether id is protected. A nil set protects nothing.
func (r *RootScopes) Contains(id string) bool {
	if r == nil || id == "" {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.ids[id]
	return ok
}

// IDs returns the protected scope IDs in sorted order.
func (r *RootScopes) IDs() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.ids))
	for id := range r.ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
