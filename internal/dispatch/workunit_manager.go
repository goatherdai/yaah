package dispatch

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// ManagedWorkUnit is one registered work unit and everything bound to it:
// its root scope, proposal registry, and the retained runtime a delegate
// dispatch uses. The runtime is optional at registration time because the
// runner builds it after the manager is created; Lookup resolves registered
// units by ID and runtime presence is enforced by DelegateTool.selectWorkUnit.
type ManagedWorkUnit struct {
	UnitID      string
	Unit        WorkUnit
	RootScopeID string
	Proposals   *ProposalRegistry
	Retained    *RetainedRuntime
}

// WorkUnitManager holds the session's work units. An empty lookup ID means
// the session default, so existing single-unit sessions keep working while
// a dispatch can name a different root explicitly.
type WorkUnitManager struct {
	mu        sync.RWMutex
	units     map[string]*ManagedWorkUnit
	order     []string
	defaultID string
}

func NewWorkUnitManager() *WorkUnitManager {
	return &WorkUnitManager{units: make(map[string]*ManagedWorkUnit)}
}

// Register adds a work unit. Registering the first unit makes it the default.
func (m *WorkUnitManager) Register(unitID, rootScopeID string, proposals *ProposalRegistry, retained *RetainedRuntime) error {
	if !strings.HasPrefix(unitID, "wu:") {
		return fmt.Errorf("invalid work unit ID %q: want wu:<name>", unitID)
	}
	if rootScopeID == "" {
		return fmt.Errorf("work unit %s has no root scope", unitID)
	}
	if proposals == nil {
		return fmt.Errorf("work unit %s has no proposal registry", unitID)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.units[unitID]; exists {
		return fmt.Errorf("work unit %s is already registered", unitID)
	}
	m.units[unitID] = &ManagedWorkUnit{
		UnitID:      unitID,
		RootScopeID: rootScopeID,
		Proposals:   proposals,
		Retained:    retained,
	}
	m.order = append(m.order, unitID)
	if m.defaultID == "" {
		m.defaultID = unitID
	}
	return nil
}

// SetUnitInfo attaches the provisioned work-unit record (paths, bootstrap)
// so the runner can build a runtime for each unit.
func (m *WorkUnitManager) SetUnitInfo(unitID string, unit WorkUnit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.units[unitID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrWorkUnitNotFound, unitID)
	}
	entry.Unit = unit
	return nil
}

// SetRuntime attaches the runner-built retained runtime after registration.
func (m *WorkUnitManager) SetRuntime(unitID string, retained *RetainedRuntime) error {
	if retained == nil {
		return fmt.Errorf("nil retained runtime for %s", unitID)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	unit, ok := m.units[unitID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrWorkUnitNotFound, unitID)
	}
	unit.Retained = retained
	return nil
}

// SetDefault selects the unit used when a dispatch names none.
func (m *WorkUnitManager) SetDefault(unitID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.units[unitID]; !ok {
		return fmt.Errorf("%w: %s", ErrWorkUnitNotFound, unitID)
	}
	m.defaultID = unitID
	return nil
}

// DefaultID returns the current default, or empty when no unit is registered.
func (m *WorkUnitManager) DefaultID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.defaultID
}

// Lookup resolves a unit ID, mapping the empty ID to the session default.
// An unknown ID is an error, never a silent fallback to the default.
func (m *WorkUnitManager) Lookup(unitID string) (*ManagedWorkUnit, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id := unitID
	if id == "" {
		id = m.defaultID
	}
	if id == "" {
		return nil, fmt.Errorf("no work unit is registered (pass -w or enable work_units)")
	}
	unit, ok := m.units[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrWorkUnitNotFound, id)
	}
	return unit, nil
}

// List returns units in registration order, with a value copy of each
// ManagedWorkUnit so callers cannot mutate manager state.
func (m *WorkUnitManager) List() []ManagedWorkUnit {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]ManagedWorkUnit, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, *m.units[id])
	}
	return out
}

// FindProposal locates the unit that owns a proposal ID, across all units.
// Settlement and status tools use it instead of a single ambient registry.
func (m *WorkUnitManager) FindProposal(proposalID string) (*ManagedWorkUnit, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, id := range m.order {
		unit := m.units[id]
		if unit.Proposals != nil && unit.Proposals.Has(proposalID) {
			return unit, nil
		}
	}
	return nil, fmt.Errorf("proposal %s not found in any work unit", proposalID)
}

// SortedIDs returns unit IDs sorted for stable display and tests.
func (m *WorkUnitManager) SortedIDs() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]string, 0, len(m.units))
	for id := range m.units {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
